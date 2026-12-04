package transfers

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanFilename(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg":             "photo.jpg",
		"../../etc/passwd":      "passwd",
		`C:\Users\me\notes.txt`: "notes.txt",
		"  spaced  ":            "spaced",
		"bad\x00\nname.txt":     "badname.txt",
		"..":                    "file",
		"":                      "file",
		"dir/":                  "file",
	} {
		if got := CleanFilename(in); got != want {
			t.Errorf("CleanFilename(%q) = %q, want %q", in, got, want)
		}
	}
	long := CleanFilename(strings.Repeat("é", 300) + ".tar.gz")
	if utf8.RuneCountInString(long) != maxNameRunes || !strings.HasSuffix(long, ".gz") {
		t.Errorf("long name kept %d runes, suffix %q", utf8.RuneCountInString(long), long[len(long)-3:])
	}
}

func TestCleanMime(t *testing.T) {
	for _, c := range []struct{ mime, name, want string }{
		{"image/jpeg", "a.jpg", "image/jpeg"},
		{"text/plain; charset=utf-8", "a.txt", "text/plain"},
		{"", "clip.mp4", "video/mp4"},
		{"not a mime", "x", "application/octet-stream"},
	} {
		if got := cleanMime(c.mime, c.name); got != c.want {
			t.Errorf("cleanMime(%q, %q) = %q, want %q", c.mime, c.name, got, c.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{512: "512 bytes", 10e9: "10 GB", 1500: "1.5 kB", 2_500_000: "2.5 MB"} {
		if got := FormatBytes(n); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
