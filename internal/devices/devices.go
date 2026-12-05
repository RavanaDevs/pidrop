// Package devices lists, renames and revokes devices, and validates the
// names and platforms devices report about themselves.
package devices

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/db"
)

// Platforms a device can report.
var platforms = map[string]bool{"windows": true, "macos": true, "android": true, "ios": true, "other": true}

// ErrBadName is returned for an empty or overlong device name.
var ErrBadName = errors.New("give this device a name of up to 40 characters")

// CleanName trims a device name and checks its length.
func CleanName(name string) (string, error) {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || utf8.RuneCountInString(name) > 40 {
		return "", ErrBadName
	}
	return name, nil
}

// CleanPlatform maps anything unknown to "other".
func CleanPlatform(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "linux" || !platforms[p] {
		return "other"
	}
	return p
}

// Hub is the part of the WebSocket hub this package needs.
type Hub interface {
	Online() map[string]bool
	Disconnect(deviceID string)
}

// View is a device as the API shows it.
type View struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Platform   string `json:"platform"`
	Role       string `json:"role"`
	Online     bool   `json:"online"`
	LastSeenAt int64  `json:"lastSeenAt,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	// HasShortcut, HasPush and ExpiresAt are only filled in for the
	// device's own view of itself.
	HasShortcut bool  `json:"hasShortcut,omitempty"`
	HasPush     bool  `json:"hasPush,omitempty"`
	ExpiresAt   int64 `json:"expiresAt,omitempty"`
}

// NewView builds the API view of a device.
func NewView(d *db.Device, online bool) View {
	return View{
		ID: d.ID, Name: d.Name, Platform: d.Platform, Role: d.Role,
		Online: online, LastSeenAt: d.LastSeenAt, CreatedAt: d.CreatedAt,
	}
}

// Service manages devices.
type Service struct {
	DB  *db.DB
	Hub Hub
	Now func() time.Time
	// OnChange is called after a device is renamed or revoked, so presence
	// can be broadcast again.
	OnChange func()
}

// List returns every active device with its online state.
func (s *Service) List(ctx context.Context) ([]View, error) {
	return s.ListFor(ctx, "owner")
}

// ListFor returns the devices a viewer with the given role may see: owner
// devices see everyone, a guest sees only the owner's own devices.
func (s *Service) ListFor(ctx context.Context, role string) ([]View, error) {
	ds, err := s.DB.Read().ActiveDevices(ctx, s.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	online := s.Hub.Online()
	out := make([]View, 0, len(ds))
	for i := range ds {
		if role == "guest" && ds[i].Role != "owner" {
			continue
		}
		out = append(out, NewView(&ds[i], online[ds[i].ID]))
	}
	return out, nil
}

// Update renames a device and sets its platform.
func (s *Service) Update(ctx context.Context, d *db.Device, name, platform string) (*db.Device, error) {
	name, err := CleanName(name)
	if err != nil {
		return nil, err
	}
	if platform == "" {
		platform = d.Platform
	}
	platform = CleanPlatform(platform)
	if err := s.DB.Write().UpdateDevice(ctx, d.ID, name, platform); err != nil {
		return nil, err
	}
	updated := *d
	updated.Name, updated.Platform = name, platform
	s.changed()
	return &updated, nil
}

// IssueShortcut creates a new Shortcut token for the device, replacing any
// earlier one. Only its hash is stored, so the token is shown once.
func (s *Service) IssueShortcut(ctx context.Context, d *db.Device) (string, error) {
	raw, hash := auth.NewToken()
	if err := s.DB.Write().SetShortcutHash(ctx, d.ID, hash); err != nil {
		return "", err
	}
	return raw, nil
}

// RevokeShortcut stops the device's Shortcut token from working.
func (s *Service) RevokeShortcut(ctx context.Context, d *db.Device) error {
	return s.DB.Write().SetShortcutHash(ctx, d.ID, nil)
}

// Revoke revokes a device and closes its connections at once.
func (s *Service) Revoke(ctx context.Context, id string) error {
	ok, err := s.DB.Write().RevokeDevice(ctx, id, s.Now().UnixMilli())
	if err != nil {
		return err
	}
	if !ok {
		return db.ErrNotFound
	}
	s.Hub.Disconnect(id)
	s.changed()
	return nil
}

func (s *Service) changed() {
	if s.OnChange != nil {
		s.OnChange()
	}
}
