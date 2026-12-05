// Package auth issues device tokens, sets cookies, and identifies the device
// behind each request.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"time"

	"github.com/RavanaDevs/pidrop/internal/db"
)

const (
	// DeviceCookie holds a paired device's token.
	DeviceCookie = "pidrop_device"
	// PairCookie holds the secret a requesting device polls with until approved.
	PairCookie = "pidrop_pair"
	// CSRFHeader must be present, set to "1", on every state-changing request.
	// Browsers will not add a custom header to a cross-site form post, so it
	// blocks cross-site requests on top of the SameSite cookie.
	CSRFHeader = "X-PiDrop"

	deviceCookieAge = 365 * 24 * time.Hour
	renewAfter      = time.Hour
)

// NewToken returns a random 32-byte token and its SHA-256 hash.
// Only the hash is ever stored.
func NewToken() (raw string, hash []byte) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, Hash(raw)
}

// Hash returns the SHA-256 of a token.
func Hash(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// Auth identifies devices from their cookies.
type Auth struct {
	DB     *db.DB
	Secure bool // set the Secure attribute; true when served over HTTPS
	Now    func() time.Time
	Log    *slog.Logger
}

func (a *Auth) cookie(name, value, path string, maxAge time.Duration) *http.Cookie {
	// Secure follows the public URL: on in production (HTTPS), off only for
	// local development over plain http, where browsers would drop it.
	return &http.Cookie{ //nolint:gosec // see above
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   a.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// SetDeviceCookie gives the browser its device token, valid for a year.
func (a *Auth) SetDeviceCookie(w http.ResponseWriter, raw string) {
	a.SetDeviceCookieFor(w, raw, deviceCookieAge)
}

// SetDeviceCookieFor gives the browser a device token that lasts maxAge,
// such as a guest's one hour.
func (a *Auth) SetDeviceCookieFor(w http.ResponseWriter, raw string, maxAge time.Duration) {
	http.SetCookie(w, a.cookie(DeviceCookie, raw, "/", maxAge))
}

// ClearDeviceCookie removes the device token from the browser.
func (a *Auth) ClearDeviceCookie(w http.ResponseWriter) {
	c := a.cookie(DeviceCookie, "", "/", 0) //nolint:gosec // attributes set in cookie()
	c.MaxAge = -1
	http.SetCookie(w, c)
}

// SetPairCookie stores the polling secret for a pairing request.
func (a *Auth) SetPairCookie(w http.ResponseWriter, raw string) {
	http.SetCookie(w, a.cookie(PairCookie, raw, "/api/pair", 15*time.Minute))
}

// ClearPairCookie removes the polling secret.
func (a *Auth) ClearPairCookie(w http.ResponseWriter) {
	c := a.cookie(PairCookie, "", "/api/pair", 0) //nolint:gosec // attributes set in cookie()
	c.MaxAge = -1
	http.SetCookie(w, c)
}

// Middleware attaches the device behind a valid cookie to the request
// context. It records when the device was last seen and renews the cookie
// at most once an hour. Requests without a valid cookie pass through
// without a device.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(DeviceCookie)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		now := a.Now()
		d, err := a.DB.Read().ActiveDeviceByToken(r.Context(), Hash(c.Value), now.UnixMilli())
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		if now.Sub(time.UnixMilli(d.LastSeenAt)) > renewAfter {
			if err := a.DB.Write().TouchDevice(r.Context(), d.ID, now.UnixMilli()); err != nil {
				a.Log.Warn("record last seen", "device", d.ID, "err", err)
			}
			d.LastSeenAt = now.UnixMilli()
			if r.Header.Get("Upgrade") == "" && d.Role != "guest" {
				a.SetDeviceCookie(w, c.Value)
			}
		}
		next.ServeHTTP(w, r.WithContext(WithDevice(r.Context(), d)))
	})
}

type ctxKey struct{}

// WithDevice returns a context carrying the device.
func WithDevice(ctx context.Context, d *db.Device) context.Context {
	return context.WithValue(ctx, ctxKey{}, d)
}

// DeviceFrom returns the device in the context, or nil.
func DeviceFrom(ctx context.Context) *db.Device {
	d, _ := ctx.Value(ctxKey{}).(*db.Device)
	return d
}
