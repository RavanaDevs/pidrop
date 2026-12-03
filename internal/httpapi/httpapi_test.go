package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestContentDisposition(t *testing.T) {
	for _, c := range []struct{ kind, name, want string }{
		{"attachment", "report.pdf", `attachment; filename="report.pdf"; filename*=UTF-8''report.pdf`},
		{"attachment", "vidéo 1.mp4", `attachment; filename="vid_o 1.mp4"; filename*=UTF-8''vid%C3%A9o%201.mp4`},
		{"inline", `a"b\c%.png`, `inline; filename="a_b_c_.png"; filename*=UTF-8''a%22b%5Cc%25.png`},
	} {
		if got := contentDisposition(c.kind, c.name); got != c.want {
			t.Errorf("contentDisposition(%q, %q)\n got %s\nwant %s", c.kind, c.name, got, c.want)
		}
	}
}

func TestPreviewable(t *testing.T) {
	for mime, want := range map[string]bool{
		"image/jpeg": true, "video/mp4": true, "audio/mpeg": true,
		"image/svg+xml": false, "text/html": false, "application/pdf": false,
	} {
		if got := previewable(mime); got != want {
			t.Errorf("previewable(%q) = %v, want %v", mime, got, want)
		}
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "172.18.0.3:51234" // Caddy, on the Docker network
	r.Header.Set("X-Forwarded-For", "192.168.1.42")
	if got := clientIP(r); got != "192.168.1.42" {
		t.Errorf("behind proxy: %q", got)
	}
	r.RemoteAddr = "203.0.113.9:4000" // a public address cannot vouch for others
	if got := clientIP(r); got != "203.0.113.9" {
		t.Errorf("direct: %q", got)
	}
}

func TestRateLimiter(t *testing.T) {
	l := newRateLimiter(2, time.Minute)
	now := time.Now()
	for i, want := range []bool{true, true, false} {
		if got := l.allow("a", now); got != want {
			t.Fatalf("hit %d: allow = %v, want %v", i+1, got, want)
		}
	}
	if !l.allow("b", now) {
		t.Fatal("limiter mixed up keys")
	}
	if !l.allow("a", now.Add(61*time.Second)) {
		t.Fatal("limiter did not reset after the window")
	}
}
