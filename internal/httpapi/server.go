// Package httpapi routes HTTP requests: the JSON API, tus uploads, the
// WebSocket, downloads, and the embedded web app.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/devices"
	"github.com/RavanaDevs/pidrop/internal/hub"
	"github.com/RavanaDevs/pidrop/internal/pairing"
	"github.com/RavanaDevs/pidrop/internal/push"
	"github.com/RavanaDevs/pidrop/internal/transfers"
)

// Server holds everything the handlers need.
type Server struct {
	DB        *db.DB
	Auth      *auth.Auth
	Hub       *hub.Hub
	Pairing   *pairing.Service
	Devices   *devices.Service
	Transfers *transfers.Service
	Push      *push.Service
	Uploads   http.Handler
	Web       fs.FS // the built web app; may hold only a placeholder
	Log       *slog.Logger
	Version   string
	DataDir   string
	MinFree   float64
	DiskUsage func(path string) (free, total uint64, err error)

	pairLimit *rateLimiter
}

func init() {
	// Go does not know the web app manifest's type; browsers expect it.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// Handler returns the root handler with all middleware applied.
func (s *Server) Handler() http.Handler {
	s.pairLimit = newRateLimiter(5, time.Minute)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.healthz)

	mux.HandleFunc("POST /api/setup/claim", s.setupClaim)
	mux.HandleFunc("POST /api/pair/requests", s.pairCreate)
	mux.HandleFunc("GET /api/pair/requests", s.owner(s.pairPending))
	mux.HandleFunc("GET /api/pair/requests/{id}", s.pairPoll)
	mux.HandleFunc("POST /api/pair/requests/{id}/approve", s.owner(s.pairDecide(true)))
	mux.HandleFunc("POST /api/pair/requests/{id}/deny", s.owner(s.pairDecide(false)))
	mux.HandleFunc("POST /api/pair/invites", s.owner(s.inviteCreate))
	mux.HandleFunc("POST /api/pair/invites/claim", s.inviteClaim)

	mux.HandleFunc("GET /api/devices", s.device(s.devicesList))
	mux.HandleFunc("GET /api/devices/me", s.device(s.deviceMe))
	mux.HandleFunc("PATCH /api/devices/me", s.device(s.deviceUpdate))
	mux.HandleFunc("DELETE /api/devices/{id}", s.owner(s.deviceRevoke))
	mux.HandleFunc("POST /api/devices/me/shortcut", s.owner(s.shortcutIssue))
	mux.HandleFunc("DELETE /api/devices/me/shortcut", s.owner(s.shortcutRevoke))

	mux.HandleFunc("GET /api/visibility", s.visibilityGet)
	mux.HandleFunc("POST /api/visibility", s.owner(s.visibilitySet))
	mux.HandleFunc("POST /api/guests", s.guestJoin)

	mux.HandleFunc("GET /api/push/key", s.device(s.pushKey))
	mux.HandleFunc("POST /api/push/subscribe", s.owner(s.pushSubscribe))
	mux.HandleFunc("DELETE /api/push/subscribe", s.owner(s.pushUnsubscribe))

	mux.HandleFunc("GET /api/quick/targets", s.quickTargetsList)
	mux.HandleFunc("POST /api/quick/send", s.quickSend)

	mux.HandleFunc("POST /api/transfers", s.device(s.transferCreate))
	mux.HandleFunc("GET /api/transfers", s.device(s.transferList))
	mux.HandleFunc("GET /api/transfers/{id}", s.device(s.transferGet))
	mux.HandleFunc("POST /api/transfers/{id}/delivered", s.device(s.transferDelivered))
	mux.HandleFunc("POST /api/transfers/{id}/accept", s.device(s.transferDecide(true)))
	mux.HandleFunc("POST /api/transfers/{id}/decline", s.device(s.transferDecide(false)))
	mux.HandleFunc("DELETE /api/transfers/{id}", s.device(s.transferDelete))
	mux.HandleFunc("GET /api/items/{id}/content", s.device(s.itemContent))
	mux.Handle("/api/uploads/", s.Uploads)

	mux.HandleFunc("GET /ws", s.device(func(w http.ResponseWriter, r *http.Request, d *db.Device) {
		s.Hub.Serve(w, r, d.ID, d.Role)
	}))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { s.fail(w, apperr.NotFound) })
	// The share menu posts here. The service worker normally answers; this
	// only runs if it is not active yet, so the app can explain.
	mux.HandleFunc("POST /share", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/?share=unavailable", http.StatusSeeOther)
	})
	mux.Handle("/", s.web())

	return s.recoverPanics(s.logRequests(securityHeaders(s.requireAppHeader(s.Auth.Middleware(mux)))))
}

type deviceHandler func(http.ResponseWriter, *http.Request, *db.Device)

// device requires a paired device (or guest).
func (s *Server) device(h deviceHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d := auth.DeviceFrom(r.Context())
		if d == nil {
			s.fail(w, apperr.Unauthorized)
			return
		}
		h(w, r, d)
	}
}

// owner requires one of the owner's own devices, not a guest.
func (s *Server) owner(h deviceHandler) http.HandlerFunc {
	return s.device(func(w http.ResponseWriter, r *http.Request, d *db.Device) {
		if d.Role != "owner" {
			s.fail(w, apperr.Forbidden)
			return
		}
		h(w, r, d)
	})
}

func (s *Server) fail(w http.ResponseWriter, err error) { apperr.Write(w, s.Log, err) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return apperr.BadRequest("The request couldn't be read.")
	}
	return nil
}

// requireAppHeader blocks state-changing requests that lack X-PiDrop: 1.
// The Shortcut endpoints under /api/quick/ are exempt: they accept only a
// Bearer token, which a browser never attaches to a cross-site request.
func (s *Server) requireAppHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet, r.Method == http.MethodHead, r.Method == http.MethodOptions:
		case strings.HasPrefix(r.URL.Path, "/api/quick/"), r.URL.Path == "/share":
		default:
			if r.Header.Get(auth.CSRFHeader) != "1" {
				s.fail(w, apperr.New(http.StatusForbidden, "missing_header",
					"This request was blocked because it didn't come from the PiDrop app."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // sentinel compared as net/http does
					panic(v)
				}
				s.Log.Error("panic", "path", r.URL.Path, "panic", v)
				s.fail(w, apperr.Internal)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelInfo
		if r.URL.Path == "/healthz" || r.URL.Path == "/ws" || (r.Method == http.MethodGet && rec.status < 400 && !isAPI(r.URL.Path)) {
			level = slog.LevelDebug
		}
		s.Log.Log(r.Context(), level, "request",
			"method", r.Method, "path", r.URL.Path, "status", rec.status,
			"bytes", rec.bytes, "ms", time.Since(start).Milliseconds())
	})
}

func isAPI(p string) bool { return len(p) >= 5 && p[:5] == "/api/" }

// recorder captures the status and size of a response. Unwrap lets
// WebSockets hijack the connection and tus set read deadlines through it.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the kernel's sendfile path for downloads.
func (r *recorder) ReadFrom(src io.Reader) (int64, error) {
	var n int64
	var err error
	if rf, ok := r.ResponseWriter.(io.ReaderFrom); ok {
		n, err = rf.ReadFrom(src)
	} else {
		n, err = io.Copy(r.ResponseWriter, src)
	}
	r.bytes += n
	return n, err
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) Flush() {
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	status, dbState := http.StatusOK, "ok"
	if err := s.DB.Ping(r.Context()); err != nil {
		status, dbState = http.StatusServiceUnavailable, "error"
		s.Log.Error("health check: database", "err", err)
	}
	body := map[string]any{
		"status":           map[bool]string{true: "ok", false: "error"}[status == http.StatusOK],
		"version":          s.Version,
		"db":               dbState,
		"connectedDevices": s.Hub.Count(),
	}
	if s.DiskUsage != nil {
		if free, total, err := s.DiskUsage(s.DataDir); err == nil && total > 0 {
			pct := float64(free) / float64(total) * 100
			body["disk"] = map[string]any{
				"freeBytes": free, "totalBytes": total,
				"freePercent": float64(int(pct*10)) / 10, "low": pct < s.MinFree,
			}
		}
	}
	writeJSON(w, status, body)
}

var errNotGET = apperr.New(http.StatusMethodNotAllowed, "method_not_allowed", "That isn't supported.")

// rateLimiter allows n events per window for each key.
type rateLimiter struct {
	n      int
	window time.Duration
	hits   map[string][]time.Time
	mu     chan struct{}
}

func newRateLimiter(n int, window time.Duration) *rateLimiter {
	return &rateLimiter{n: n, window: window, hits: map[string][]time.Time{}, mu: make(chan struct{}, 1)}
}

func (l *rateLimiter) allow(key string, now time.Time) bool {
	l.mu <- struct{}{}
	defer func() { <-l.mu }()
	if len(l.hits) > 10000 {
		l.hits = map[string][]time.Time{}
	}
	recent := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.n {
		l.hits[key] = recent
		return false
	}
	l.hits[key] = append(recent, now)
	return true
}

var errRateLimited = apperr.New(http.StatusTooManyRequests, "rate_limited",
	"Too many tries from this device. Wait a minute and try again.")

func isNotFound(err error) bool { return errors.Is(err, db.ErrNotFound) }
