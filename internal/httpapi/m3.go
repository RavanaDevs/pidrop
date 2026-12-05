package httpapi

import (
	"io"
	"net/http"
	"time"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/devices"
	"github.com/RavanaDevs/pidrop/internal/pairing"
)

// GET /api/visibility: anyone on the Wi-Fi may ask whether guests can join.
func (s *Server) visibilityGet(w http.ResponseWriter, r *http.Request) {
	until, err := s.Pairing.VisibleUntil(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"until": until})
}

// POST /api/visibility {"open": true|false}: "Everyone for 10 minutes".
func (s *Server) visibilitySet(w http.ResponseWriter, r *http.Request, d *db.Device) {
	var b struct {
		Open bool `json:"open"`
	}
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	until, err := s.Pairing.SetVisible(r.Context(), b.Open)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("guest window", "open", b.Open, "by", d.ID)
	writeJSON(w, http.StatusOK, map[string]any{"until": until})
}

// POST /api/guests: join as a guest while the guest window is open.
func (s *Server) guestJoin(w http.ResponseWriter, r *http.Request) {
	if !s.pairLimit.allow(clientIP(r), time.Now()) {
		s.fail(w, errRateLimited)
		return
	}
	var b joinBody
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	d, token, err := s.Pairing.JoinAsGuest(r.Context(), b.Name, b.Platform)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("guest joined", "device", d.ID)
	s.Auth.SetDeviceCookieFor(w, token, pairing.GuestTTL)
	writeJSON(w, http.StatusCreated, map[string]any{"device": s.deviceMeView(d)})
}

// POST /api/transfers/{id}/accept and /decline: the receiver decides on a guest's drop.
func (s *Server) transferDecide(accept bool) deviceHandler {
	return func(w http.ResponseWriter, r *http.Request, d *db.Device) {
		fn := s.Transfers.Decline
		if accept {
			fn = s.Transfers.Accept
		}
		if err := fn(r.Context(), d, r.PathValue("id")); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

var errPushOff = apperr.New(http.StatusNotFound, "push_off", "Notifications aren't set up on this PiDrop server.")

// GET /api/push/key: the VAPID public key the browser subscribes with.
func (s *Server) pushKey(w http.ResponseWriter, _ *http.Request, _ *db.Device) {
	if !s.Push.Enabled() {
		s.fail(w, errPushOff)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": s.Push.Public})
}

// POST /api/push/subscribe: body is PushSubscription.toJSON(). Owner devices
// only: the server will send requests to the address in it.
func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request, d *db.Device) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<10))
	if err != nil {
		s.fail(w, apperr.BadRequest("The request couldn't be read."))
		return
	}
	if err := s.Push.Subscribe(r.Context(), d.ID, raw); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/push/subscribe
func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request, d *db.Device) {
	if err := s.Push.Unsubscribe(r.Context(), d.ID); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deviceMeView is the device's own view, including what only it should see.
func (s *Server) deviceMeView(d *db.Device) devices.View {
	v := devices.NewView(d, s.Hub.IsOnline(d.ID))
	v.HasShortcut = d.HasShortcut
	v.HasPush = d.HasPush
	v.ExpiresAt = d.ExpiresAt
	return v
}
