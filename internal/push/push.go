// Package push sends Web Push notifications to devices whose app is
// closed: a drop arrived, a drop was delivered, a device wants to join.
// Only small encrypted pings leave the house; the push service (Apple,
// Google, Microsoft) wakes the device, which then fetches from PiDrop.
package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/db"
)

// Message is the notification payload the service worker shows.
type Message struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	TransferID string `json:"transferId,omitempty"`
	// Tag groups notifications: a newer one with the same tag replaces the old.
	Tag string `json:"tag,omitempty"`
}

// Online reports whether a device has the app open.
type Online interface {
	IsOnline(deviceID string) bool
}

// SendFunc delivers one encrypted push and returns the push service's status.
type SendFunc func(ctx context.Context, payload []byte, sub *webpush.Subscription) (int, error)

// Service stores subscriptions and sends notifications.
type Service struct {
	DB      *db.DB
	Hub     Online
	Public  string
	Private string
	Subject string
	Log     *slog.Logger
	// Send defaults to a real Web Push request; tests replace it.
	Send SendFunc

	wg sync.WaitGroup
}

// Enabled reports whether VAPID keys are configured.
func (s *Service) Enabled() bool { return s != nil && s.Public != "" && s.Private != "" }

var errBadSubscription = apperr.BadRequest("That push subscription isn't valid.")

// Subscribe stores a device's push subscription, as the browser's
// PushSubscription.toJSON() returns it.
func (s *Service) Subscribe(ctx context.Context, deviceID string, raw []byte) error {
	if !s.Enabled() {
		return apperr.New(http.StatusNotFound, "push_off", "Notifications aren't set up on this PiDrop server.")
	}
	var sub webpush.Subscription
	if err := json.Unmarshal(raw, &sub); err != nil || sub.Keys.Auth == "" || sub.Keys.P256dh == "" {
		return errBadSubscription
	}
	// Only real push services: the server will POST to this address.
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(sub.Endpoint) > 2048 {
		return errBadSubscription
	}
	clean, _ := json.Marshal(sub)
	return s.DB.Write().SetPushSub(ctx, deviceID, string(clean))
}

// Unsubscribe forgets a device's push subscription.
func (s *Service) Unsubscribe(ctx context.Context, deviceID string) error {
	return s.DB.Write().SetPushSub(ctx, deviceID, "")
}

// NotifyOffline sends m to each of the devices that has no open app and
// has a subscription. It returns at once; delivery happens in the background.
func (s *Service) NotifyOffline(deviceIDs []string, m Message) {
	if !s.Enabled() {
		return
	}
	for _, id := range deviceIDs {
		if s.Hub != nil && s.Hub.IsOnline(id) {
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.deliver(id, m)
		}()
	}
}

// Wait blocks until notifications in flight are sent; for shutdown and tests.
func (s *Service) Wait() {
	if s != nil {
		s.wg.Wait()
	}
}

func (s *Service) deliver(deviceID string, m Message) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := s.DB.Read().PushSub(ctx, deviceID)
	if err != nil || raw == "" {
		return
	}
	var sub webpush.Subscription
	if json.Unmarshal([]byte(raw), &sub) != nil {
		return
	}
	payload, _ := json.Marshal(m)
	send := s.Send
	if send == nil {
		send = s.sendWebPush
	}
	status, err := send(ctx, payload, &sub)
	switch {
	case err != nil:
		s.Log.Warn("push failed", "device", deviceID, "err", err)
	case status == http.StatusNotFound || status == http.StatusGone:
		// The browser dropped this subscription; stop using it.
		if err := s.DB.Write().SetPushSub(ctx, deviceID, ""); err != nil {
			s.Log.Warn("forget expired push subscription", "device", deviceID, "err", err)
		}
		s.Log.Info("push subscription expired", "device", deviceID)
	case status >= 400:
		s.Log.Warn("push rejected", "device", deviceID, "status", status)
	}
}

func (s *Service) sendWebPush(ctx context.Context, payload []byte, sub *webpush.Subscription) (int, error) {
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub, &webpush.Options{
		Subscriber:      strings.TrimPrefix(s.Subject, "mailto:"),
		VAPIDPublicKey:  s.Public,
		VAPIDPrivateKey: s.Private,
		TTL:             24 * 60 * 60, // a drop waits on the Pi for 24 hours
		Urgency:         webpush.UrgencyHigh,
	})
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// GenerateKeys returns a new VAPID key pair for `pidrop vapid-keys`.
func GenerateKeys() (public, private string, err error) {
	private, public, err = webpush.GenerateVAPIDKeys()
	if err != nil {
		return "", "", errors.New("generate VAPID keys: " + err.Error())
	}
	return public, private, nil
}
