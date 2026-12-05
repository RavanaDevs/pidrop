// Package config reads PiDrop's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting the server needs.
type Config struct {
	Addr      string   // PIDROP_ADDR, where the HTTP server listens
	PublicURL *url.URL // PIDROP_PUBLIC_URL, the address devices open
	DataDir   string   // PIDROP_DATA_DIR, root for the database and files

	Retention        time.Duration // PIDROP_RETENTION: files are deleted this long after Ready
	HistoryRetention time.Duration // PIDROP_HISTORY: transfer rows are kept this long
	UploadIdle       time.Duration // PIDROP_UPLOAD_IDLE: an unfinished upload idle this long is cancelled
	MaxFile          int64         // PIDROP_MAX_FILE: largest accepted file, in bytes
	MinFreePercent   float64       // PIDROP_MIN_FREE: refuse uploads that would leave less free space

	LogLevel  slog.Level // PIDROP_LOG_LEVEL: debug, info, warn, error
	LogFormat string     // PIDROP_LOG_FORMAT: json or text

	// Web Push keys from `pidrop vapid-keys`. Without them, push is off.
	VAPIDPublic  string // PIDROP_VAPID_PUBLIC
	VAPIDPrivate string // PIDROP_VAPID_PRIVATE
	VAPIDSubject string // PIDROP_VAPID_SUBJECT: a mailto: or https: contact for push services
}

// DBPath is the SQLite database file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "db", "pidrop.db") }

// FilesDir holds uploaded files, named by item id.
func (c Config) FilesDir() string { return filepath.Join(c.DataDir, "files") }

// SecureCookies reports whether cookies must carry the Secure attribute.
func (c Config) SecureCookies() bool { return c.PublicURL.Scheme == "https" }

// Load reads the configuration through getenv, usually os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	c := Config{
		Addr:         get("PIDROP_ADDR", ":8080"),
		DataDir:      get("PIDROP_DATA_DIR", "./data"),
		LogFormat:    get("PIDROP_LOG_FORMAT", "json"),
		VAPIDPublic:  get("PIDROP_VAPID_PUBLIC", ""),
		VAPIDPrivate: get("PIDROP_VAPID_PRIVATE", ""),
		VAPIDSubject: get("PIDROP_VAPID_SUBJECT", "mailto:pidrop@localhost"),
	}
	if (c.VAPIDPublic == "") != (c.VAPIDPrivate == "") {
		errs = append(errs, errors.New("set both PIDROP_VAPID_PUBLIC and PIDROP_VAPID_PRIVATE, or neither"))
	}

	u, err := url.Parse(get("PIDROP_PUBLIC_URL", "http://localhost:8080"))
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("PIDROP_PUBLIC_URL: %w", err))
	case u.Scheme != "http" && u.Scheme != "https", u.Host == "":
		errs = append(errs, fmt.Errorf("PIDROP_PUBLIC_URL must look like https://drop.example.com, got %q", u))
	default:
		u.Path = strings.TrimSuffix(u.Path, "/")
		c.PublicURL = u
	}

	duration := func(key, def string, dst *time.Duration) {
		d, err := ParseDuration(get(key, def))
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("%s: want a duration such as 24h or 30d", key))
			return
		}
		*dst = d
	}
	duration("PIDROP_RETENTION", "24h", &c.Retention)
	duration("PIDROP_HISTORY", "30d", &c.HistoryRetention)
	duration("PIDROP_UPLOAD_IDLE", "6h", &c.UploadIdle)

	if c.MaxFile, err = ParseSize(get("PIDROP_MAX_FILE", "10GB")); err != nil || c.MaxFile <= 0 {
		errs = append(errs, errors.New("PIDROP_MAX_FILE: want a size such as 10GB"))
	}
	minFree := strings.TrimSuffix(get("PIDROP_MIN_FREE", "10%"), "%")
	if c.MinFreePercent, err = strconv.ParseFloat(minFree, 64); err != nil || c.MinFreePercent < 0 || c.MinFreePercent >= 100 {
		errs = append(errs, errors.New("PIDROP_MIN_FREE: want a percentage such as 10%"))
	}

	if err := c.LogLevel.UnmarshalText([]byte(get("PIDROP_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("PIDROP_LOG_LEVEL: %w", err))
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		errs = append(errs, errors.New("PIDROP_LOG_FORMAT: want json or text"))
	}
	return c, errors.Join(errs...)
}

// ParseDuration accepts Go durations (90m, 24h) plus whole or fractional days (30d).
func ParseDuration(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.ParseFloat(days, 64)
		if err != nil {
			return 0, err
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(s)
}

// ParseSize parses sizes such as 10GB, 500MB, 2GiB or a plain byte count.
// KB, MB, GB and TB are powers of 1000; KiB, MiB, GiB and TiB are powers of 1024.
func ParseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	units := []struct {
		suffix string
		mult   float64
	}{
		{"TIB", 1 << 40}, {"GIB", 1 << 30}, {"MIB", 1 << 20}, {"KIB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if num, ok := strings.CutSuffix(s, u.suffix); ok {
			n, err := strconv.ParseFloat(num, 64)
			if err != nil {
				return 0, err
			}
			return int64(n * u.mult), nil
		}
	}
	return strconv.ParseInt(s, 10, 64)
}
