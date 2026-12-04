package config

import (
	"testing"
	"time"
)

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"10GB": 10e9, "10 gb": 10e9, "500MB": 500e6, "2GiB": 2 << 30, "1.5KB": 1500, "42": 42, "7B": 7,
	} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseSize("lots"); err == nil {
		t.Error("ParseSize(lots) succeeded")
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"24h": 24 * time.Hour, "30d": 720 * time.Hour, "0.5d": 12 * time.Hour, "90m": 90 * time.Minute} {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
}

func TestLoad(t *testing.T) {
	env := map[string]string{"PIDROP_PUBLIC_URL": "https://drop.example.com/", "PIDROP_MIN_FREE": "15%"}
	c, err := Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicURL.String() != "https://drop.example.com" || !c.SecureCookies() || c.MinFreePercent != 15 || c.MaxFile != 10e9 || c.Retention != 24*time.Hour {
		t.Fatalf("Load = %+v", c)
	}

	env = map[string]string{"PIDROP_PUBLIC_URL": "drop.example.com", "PIDROP_RETENTION": "soon", "PIDROP_MIN_FREE": "120%"}
	if _, err := Load(func(k string) string { return env[k] }); err == nil {
		t.Fatal("Load accepted a URL without a scheme, a bad duration and a bad percentage")
	}
}
