// Package pairing adds devices: the one-time setup link for the first
// device, request-and-approve with a 4-digit code, and QR invites.
package pairing

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/devices"
	"github.com/RavanaDevs/pidrop/internal/push"
)

const (
	setupHashKey    = "setup_token_hash"
	setupExpiresKey = "setup_token_expires"

	visibleUntilKey = "visible_until"

	setupTTL    = 24 * time.Hour
	requestTTL  = 2 * time.Minute
	claimWindow = 5 * time.Minute // after approval, time for the requester to collect its cookie
	inviteTTL   = 10 * time.Minute
	// VisibleFor is how long "Everyone for 10 minutes" lets guests join.
	VisibleFor = 10 * time.Minute
	// GuestTTL is how long a guest's identity lasts.
	GuestTTL = time.Hour
)

var (
	errLinkUsed = apperr.New(http.StatusGone, "link_expired",
		"This link has expired or was already used. Ask for a new one.")
	errNoOwner = apperr.New(http.StatusConflict, "not_set_up",
		"PiDrop isn't set up yet. Open the setup link from the server's log on your first device.")
	errRequestGone = apperr.New(http.StatusGone, "request_expired",
		"This request has expired. Ask the new device to try again.")
	errNotVisible = apperr.New(http.StatusForbidden, "not_visible",
		"PiDrop isn't open to guests right now. Ask the owner to turn on \"Everyone for 10 minutes\".")
)

// Sender delivers WebSocket messages.
type Sender interface {
	Send(deviceIDs []string, typ string, data any)
}

// Service runs pairing.
type Service struct {
	DB        *db.DB
	Hub       Sender
	PublicURL *url.URL
	Now       func() time.Time
	// OnDeviceAdded is called after a device joins, so presence can be broadcast.
	OnDeviceAdded func()
	// Push tells closed owner devices that someone wants to join. May be nil.
	Push *push.Service
}

// RequestView is a pairing request as owner devices see it.
type RequestView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
}

func viewOf(p *db.PairRequest) RequestView {
	return RequestView{ID: p.ID, Name: p.Name, Platform: p.Platform, Code: p.Code, ExpiresAt: p.ExpiresAt}
}

func (s *Service) newDevice(ctx context.Context, q db.Q, name, platform, role string) (*db.Device, string, error) {
	now := s.Now().UnixMilli()
	d := &db.Device{ID: ulid.Make().String(), Name: name, Platform: platform, Role: role, CreatedAt: now, LastSeenAt: now}
	if role == "guest" {
		d.ExpiresAt = s.Now().Add(GuestTTL).UnixMilli()
	}
	raw, hash := auth.NewToken()
	if err := q.InsertDevice(ctx, d, hash); err != nil {
		return nil, "", err
	}
	return d, raw, nil
}

func (s *Service) added() {
	if s.OnDeviceAdded != nil {
		s.OnDeviceAdded()
	}
}

func (s *Service) link(path, param, raw string) string {
	return s.PublicURL.String() + path + "#" + param + "=" + raw
}

// IssueSetupLink creates a fresh setup link, replacing any earlier one.
// Whoever opens it becomes an owner device, so it is only ever shown in the
// server's log or to someone with a shell on the server.
func (s *Service) IssueSetupLink(ctx context.Context) (string, error) {
	raw, hash := auth.NewToken()
	expires := s.Now().Add(setupTTL).UnixMilli()
	err := s.DB.Tx(ctx, func(q db.Q) error {
		if err := q.SetSetting(ctx, setupHashKey, hex.EncodeToString(hash)); err != nil {
			return err
		}
		return q.SetSetting(ctx, setupExpiresKey, strconv.FormatInt(expires, 10))
	})
	if err != nil {
		return "", err
	}
	return s.link("/setup", "token", raw), nil
}

// SetupLinkIfUnclaimed issues a setup link when no owner device exists yet.
func (s *Service) SetupLinkIfUnclaimed(ctx context.Context) (string, bool, error) {
	n, err := s.DB.Read().CountActiveOwners(ctx)
	if err != nil || n > 0 {
		return "", false, err
	}
	link, err := s.IssueSetupLink(ctx)
	return link, err == nil, err
}

// ClaimSetup turns the device holding a valid setup link into an owner.
// The link stops working.
func (s *Service) ClaimSetup(ctx context.Context, raw, name, platform string) (*db.Device, string, error) {
	name, err := devices.CleanName(name)
	if err != nil {
		return nil, "", apperr.BadRequest(err.Error())
	}
	var dev *db.Device
	var token string
	err = s.DB.Tx(ctx, func(q db.Q) error {
		hashHex, ok, err := q.Setting(ctx, setupHashKey)
		if err != nil {
			return err
		}
		expStr, _, err := q.Setting(ctx, setupExpiresKey)
		if err != nil {
			return err
		}
		want, _ := hex.DecodeString(hashHex)
		exp, _ := strconv.ParseInt(expStr, 10, 64)
		if !ok || subtle.ConstantTimeCompare(want, auth.Hash(raw)) != 1 || s.Now().UnixMilli() > exp {
			return errLinkUsed
		}
		if err := q.DeleteSettings(ctx, setupHashKey, setupExpiresKey); err != nil {
			return err
		}
		dev, token, err = s.newDevice(ctx, q, name, devices.CleanPlatform(platform), "owner")
		return err
	})
	if err != nil {
		return nil, "", err
	}
	s.added()
	return dev, token, nil
}

func randomCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return fmt.Sprintf("%04d", n.Int64())
}

func (s *Service) ownerIDs(ctx context.Context) ([]string, error) {
	ds, err := s.DB.Read().ActiveDevices(ctx, s.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, d := range ds {
		if d.Role == "owner" {
			ids = append(ids, d.ID)
		}
	}
	return ids, nil
}

// CreateRequest records a new device asking to join and shows it on every
// open owner device. The returned secret goes into the requester's cookie;
// only that browser can collect the device token once an owner approves.
func (s *Service) CreateRequest(ctx context.Context, name, platform string) (*db.PairRequest, string, error) {
	name, err := devices.CleanName(name)
	if err != nil {
		return nil, "", apperr.BadRequest(err.Error())
	}
	owners, err := s.ownerIDs(ctx)
	if err != nil {
		return nil, "", err
	}
	if len(owners) == 0 {
		return nil, "", errNoOwner
	}
	secret, secretHash := auth.NewToken()
	now := s.Now()
	p := &db.PairRequest{
		ID: ulid.Make().String(), Code: randomCode(), Name: name, Platform: devices.CleanPlatform(platform),
		SecretHash: secretHash, Status: "pending",
		CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(requestTTL).UnixMilli(),
	}
	if err := s.DB.Write().InsertPairRequest(ctx, p); err != nil {
		return nil, "", err
	}
	s.Hub.Send(owners, "pair.request", viewOf(p))
	s.Push.NotifyOffline(owners, push.Message{
		Title: p.Name + " wants to join PiDrop",
		Body:  "Code " + p.Code + ". Open PiDrop on a paired device to allow it.",
		Tag:   "pair-" + p.ID,
	})
	return p, secret, nil
}

// PollResult is what the requesting device learns when it polls.
type PollResult struct {
	Status string // pending | approved | denied | expired | claimed
	Device *db.Device
	Token  string // set once, when Status is approved
}

// Poll reports a request's state to the device that made it. When an owner
// has approved, it creates the device and returns its token.
func (s *Service) Poll(ctx context.Context, id, secret string) (*PollResult, error) {
	p, err := s.DB.Read().PairRequestByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) || (err == nil && subtle.ConstantTimeCompare(p.SecretHash, auth.Hash(secret)) != 1) {
		return nil, apperr.NotFound
	}
	if err != nil {
		return nil, err
	}
	now := s.Now().UnixMilli()
	if (p.Status == "pending" || p.Status == "approved") && now > p.ExpiresAt {
		return &PollResult{Status: "expired"}, nil
	}
	if p.Status != "approved" {
		return &PollResult{Status: p.Status}, nil
	}
	var res PollResult
	err = s.DB.Tx(ctx, func(q db.Q) error {
		dev, token, err := s.newDevice(ctx, q, p.Name, p.Platform, "owner")
		if err != nil {
			return err
		}
		ok, err := q.ClaimPairRequest(ctx, p.ID, dev.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return errRequestGone
		}
		res = PollResult{Status: "approved", Device: dev, Token: token}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.added()
	return &res, nil
}

// Decide approves or denies a pending request and tells every owner device,
// so approve sheets close everywhere.
func (s *Service) Decide(ctx context.Context, id string, approve bool) error {
	status := "denied"
	if approve {
		status = "approved"
	}
	now := s.Now()
	ok, err := s.DB.Write().DecidePairRequest(ctx, id, status, now.UnixMilli(), now.Add(claimWindow).UnixMilli())
	if err != nil {
		return err
	}
	if !ok {
		return errRequestGone
	}
	if owners, err := s.ownerIDs(ctx); err == nil {
		s.Hub.Send(owners, "pair.resolved", map[string]string{"id": id, "status": status})
	}
	return nil
}

// Pending lists requests waiting for an owner's decision.
func (s *Service) Pending(ctx context.Context) ([]RequestView, error) {
	ps, err := s.DB.Read().PendingPairRequests(ctx, s.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	out := make([]RequestView, 0, len(ps))
	for i := range ps {
		out = append(out, viewOf(&ps[i]))
	}
	return out, nil
}

// CreateInvite returns a single-use QR invite link, valid for 10 minutes.
func (s *Service) CreateInvite(ctx context.Context, by *db.Device) (string, int64, error) {
	raw, hash := auth.NewToken()
	expires := s.Now().Add(inviteTTL).UnixMilli()
	if err := s.DB.Write().InsertInvite(ctx, hash, by.ID, expires); err != nil {
		return "", 0, err
	}
	return s.link("/pair", "invite", raw), expires, nil
}

// ClaimInvite pairs the device holding a valid invite at once.
func (s *Service) ClaimInvite(ctx context.Context, raw, name, platform string) (*db.Device, string, error) {
	name, err := devices.CleanName(name)
	if err != nil {
		return nil, "", apperr.BadRequest(err.Error())
	}
	var dev *db.Device
	var token string
	err = s.DB.Tx(ctx, func(q db.Q) error {
		ok, err := q.UseInvite(ctx, auth.Hash(raw), s.Now().UnixMilli())
		if err != nil {
			return err
		}
		if !ok {
			return errLinkUsed
		}
		dev, token, err = s.newDevice(ctx, q, name, devices.CleanPlatform(platform), "owner")
		return err
	})
	if err != nil {
		return nil, "", err
	}
	s.added()
	return dev, token, nil
}

// VisibleUntil returns when the guest window closes, or 0 if it is closed.
func (s *Service) VisibleUntil(ctx context.Context) (int64, error) {
	v, ok, err := s.DB.Read().Setting(ctx, visibleUntilKey)
	if err != nil || !ok {
		return 0, err
	}
	until, _ := strconv.ParseInt(v, 10, 64)
	if until <= s.Now().UnixMilli() {
		return 0, nil
	}
	return until, nil
}

// SetVisible opens the guest window for VisibleFor, or closes it, and
// tells every owner device so their Settings stay in step.
func (s *Service) SetVisible(ctx context.Context, open bool) (int64, error) {
	var until int64
	if open {
		until = s.Now().Add(VisibleFor).UnixMilli()
	}
	if err := s.DB.Write().SetSetting(ctx, visibleUntilKey, strconv.FormatInt(until, 10)); err != nil {
		return 0, err
	}
	if owners, err := s.ownerIDs(ctx); err == nil {
		s.Hub.Send(owners, "visibility", map[string]int64{"until": until})
	}
	return until, nil
}

// JoinAsGuest gives a device on the Wi-Fi a guest identity for GuestTTL,
// while the guest window is open. Guests see only the owner's devices, and
// every drop they send waits for the receiver to accept it.
func (s *Service) JoinAsGuest(ctx context.Context, name, platform string) (*db.Device, string, error) {
	name, err := devices.CleanName(name)
	if err != nil {
		return nil, "", apperr.BadRequest(err.Error())
	}
	until, err := s.VisibleUntil(ctx)
	if err != nil {
		return nil, "", err
	}
	if until == 0 {
		return nil, "", errNotVisible
	}
	var dev *db.Device
	var token string
	err = s.DB.Tx(ctx, func(q db.Q) error {
		dev, token, err = s.newDevice(ctx, q, name, devices.CleanPlatform(platform), "guest")
		return err
	})
	if err != nil {
		return nil, "", err
	}
	s.added()
	return dev, token, nil
}

// Cleanup removes old requests and invites.
func (s *Service) Cleanup(ctx context.Context) error {
	cutoff := s.Now().Add(-24 * time.Hour).UnixMilli()
	return errors.Join(
		s.DB.Write().DeleteOldPairRequests(ctx, cutoff),
		s.DB.Write().DeleteOldInvites(ctx, cutoff),
	)
}
