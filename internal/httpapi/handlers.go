package httpapi

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/devices"
	"github.com/RavanaDevs/pidrop/internal/transfers"
)

type joinBody struct {
	Token    string `json:"token"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

func (s *Server) paired(w http.ResponseWriter, d *db.Device, token string) {
	s.Auth.SetDeviceCookie(w, token)
	writeJSON(w, http.StatusCreated, map[string]any{"device": devices.NewView(d, false)})
}

// POST /api/setup/claim
func (s *Server) setupClaim(w http.ResponseWriter, r *http.Request) {
	var b joinBody
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	d, token, err := s.Pairing.ClaimSetup(r.Context(), b.Token, b.Name, b.Platform)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("first owner device claimed the setup link", "device", d.ID)
	s.paired(w, d, token)
}

// clientIP is the address of the device. Behind Caddy, the connection
// comes from the proxy and the device's address is in X-Forwarded-For.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return host
}

// POST /api/pair/requests
func (s *Server) pairCreate(w http.ResponseWriter, r *http.Request) {
	if !s.pairLimit.allow(clientIP(r), time.Now()) {
		s.fail(w, errRateLimited)
		return
	}
	var b joinBody
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	p, secret, err := s.Pairing.CreateRequest(r.Context(), b.Name, b.Platform)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Auth.SetPairCookie(w, secret)
	writeJSON(w, http.StatusCreated, map[string]any{"id": p.ID, "code": p.Code, "expiresAt": p.ExpiresAt})
}

// GET /api/pair/requests/{id}, polled by the device asking to join.
func (s *Server) pairPoll(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(auth.PairCookie)
	if err != nil {
		s.fail(w, apperr.NotFound)
		return
	}
	res, err := s.Pairing.Poll(r.Context(), r.PathValue("id"), c.Value)
	if err != nil {
		s.fail(w, err)
		return
	}
	body := map[string]any{"status": res.Status}
	if res.Token != "" {
		s.Auth.SetDeviceCookie(w, res.Token)
		s.Auth.ClearPairCookie(w)
		body["device"] = devices.NewView(res.Device, false)
	}
	writeJSON(w, http.StatusOK, body)
}

// GET /api/pair/requests
func (s *Server) pairPending(w http.ResponseWriter, r *http.Request, _ *db.Device) {
	reqs, err := s.Pairing.Pending(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": reqs})
}

// POST /api/pair/requests/{id}/approve and /deny
func (s *Server) pairDecide(approve bool) deviceHandler {
	return func(w http.ResponseWriter, r *http.Request, d *db.Device) {
		if err := s.Pairing.Decide(r.Context(), r.PathValue("id"), approve); err != nil {
			s.fail(w, err)
			return
		}
		s.Log.Info("pair request decided", "request", r.PathValue("id"), "approved", approve, "by", d.ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /api/pair/invites
func (s *Server) inviteCreate(w http.ResponseWriter, r *http.Request, d *db.Device) {
	url, expires, err := s.Pairing.CreateInvite(r.Context(), d)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"url": url, "expiresAt": expires})
}

// POST /api/pair/invites/claim
func (s *Server) inviteClaim(w http.ResponseWriter, r *http.Request) {
	if !s.pairLimit.allow(clientIP(r), time.Now()) {
		s.fail(w, errRateLimited)
		return
	}
	var b joinBody
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	d, token, err := s.Pairing.ClaimInvite(r.Context(), b.Token, b.Name, b.Platform)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.paired(w, d, token)
}

// GET /api/devices
func (s *Server) devicesList(w http.ResponseWriter, r *http.Request, d *db.Device) {
	list, err := s.Devices.List(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list, "me": d.ID})
}

// GET /api/devices/me
func (s *Server) deviceMe(w http.ResponseWriter, _ *http.Request, d *db.Device) {
	writeJSON(w, http.StatusOK, map[string]any{"device": devices.NewView(d, s.Hub.IsOnline(d.ID))})
}

// PATCH /api/devices/me
func (s *Server) deviceUpdate(w http.ResponseWriter, r *http.Request, d *db.Device) {
	var b struct {
		Name     string `json:"name"`
		Platform string `json:"platform"`
	}
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	if b.Name == "" {
		b.Name = d.Name
	}
	updated, err := s.Devices.Update(r.Context(), d, b.Name, b.Platform)
	if err != nil {
		if err == devices.ErrBadName { //nolint:errorlint // sentinel returned directly
			err = apperr.BadRequest(err.Error())
		}
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": devices.NewView(updated, s.Hub.IsOnline(d.ID))})
}

// DELETE /api/devices/{id}
func (s *Server) deviceRevoke(w http.ResponseWriter, r *http.Request, d *db.Device) {
	id := r.PathValue("id")
	if err := s.Devices.Revoke(r.Context(), id); err != nil {
		if isNotFound(err) {
			err = apperr.NotFound
		}
		s.fail(w, err)
		return
	}
	s.Log.Info("device revoked", "device", id, "by", d.ID)
	if id == d.ID {
		s.Auth.ClearDeviceCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/transfers
func (s *Server) transferCreate(w http.ResponseWriter, r *http.Request, d *db.Device) {
	var b transfers.CreateRequest
	if err := decode(w, r, &b); err != nil {
		s.fail(w, err)
		return
	}
	v, err := s.Transfers.Create(r.Context(), d, b)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"transfer": v})
}

// GET /api/transfers?box=inbox|sent
func (s *Server) transferList(w http.ResponseWriter, r *http.Request, d *db.Device) {
	list, err := s.Transfers.List(r.Context(), d, r.URL.Query().Get("box"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transfers": list})
}

// GET /api/transfers/{id}
func (s *Server) transferGet(w http.ResponseWriter, r *http.Request, d *db.Device) {
	v, err := s.Transfers.Get(r.Context(), d, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transfer": v})
}

// POST /api/transfers/{id}/delivered
func (s *Server) transferDelivered(w http.ResponseWriter, r *http.Request, d *db.Device) {
	if err := s.Transfers.MarkDelivered(r.Context(), d, r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/transfers/{id}
func (s *Server) transferDelete(w http.ResponseWriter, r *http.Request, d *db.Device) {
	if err := s.Transfers.CancelOrHide(r.Context(), d, r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/items/{id}/content, with Range support so downloads resume.
// Files are sent as attachments; only images, video and audio may be shown
// inline (?inline=1), and SVG never is, since it can carry script.
func (s *Server) itemContent(w http.ResponseWriter, r *http.Request, d *db.Device) {
	it, f, err := s.Transfers.OpenItem(r.Context(), d, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" && previewable(it.Mime) {
		disposition = "inline"
	}
	h := w.Header()
	h.Set("Content-Type", it.Mime)
	h.Set("Content-Disposition", contentDisposition(disposition, it.Filename))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'")
	h.Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func previewable(mime string) bool {
	if mime == "image/svg+xml" {
		return false
	}
	return strings.HasPrefix(mime, "image/") || strings.HasPrefix(mime, "video/") || strings.HasPrefix(mime, "audio/")
}

// contentDisposition builds a header with an ASCII fallback name and the
// exact UTF-8 name in filename* (RFC 6266 and RFC 8187).
func contentDisposition(kind, name string) string {
	var ascii, enc strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == '%' {
			ascii.WriteByte('_')
		} else {
			ascii.WriteRune(r)
		}
	}
	for _, b := range []byte(name) {
		if isAttrChar(b) {
			enc.WriteByte(b)
		} else {
			fmt.Fprintf(&enc, "%%%02X", b)
		}
	}
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, kind, ascii.String(), enc.String())
}

func isAttrChar(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", b) >= 0
}

// web serves the built React app. Unknown paths get index.html, so the
// app's own routes (/setup, /pair) load it too.
func (s *Server) web() http.Handler {
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			s.fail(w, errNotGET)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(s.Web, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		page, err := fs.ReadFile(s.Web, "index.html")
		if err != nil {
			page = []byte(placeholderPage)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(page)
	})
}

const placeholderPage = `<!doctype html><meta charset="utf-8"><title>PiDrop</title>
<p style="font-family:system-ui;margin:3rem">The PiDrop server is running, but this build has no web app.
Build it with <code>make web</code>, or use the published image.</p>`
