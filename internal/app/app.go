// Package app wires PiDrop's parts together. The binary and the
// integration tests both build the server through New.
package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/config"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/devices"
	"github.com/RavanaDevs/pidrop/internal/disk"
	"github.com/RavanaDevs/pidrop/internal/httpapi"
	"github.com/RavanaDevs/pidrop/internal/hub"
	"github.com/RavanaDevs/pidrop/internal/pairing"
	"github.com/RavanaDevs/pidrop/internal/push"
	"github.com/RavanaDevs/pidrop/internal/transfers"
	"github.com/RavanaDevs/pidrop/internal/uploads"
)

// CleanupInterval is how often retention cleanup runs.
const CleanupInterval = 10 * time.Minute

// App is a wired PiDrop server.
type App struct {
	Handler   http.Handler
	Hub       *hub.Hub
	Pairing   *pairing.Service
	Transfers *transfers.Service
	Push      *push.Service
	log       *slog.Logger
}

// Options adjust New for tests.
type Options struct {
	Now       func() time.Time                                  // defaults to time.Now
	DiskUsage func(path string) (free, total uint64, err error) // defaults to disk.Usage
	PushSend  push.SendFunc                                     // defaults to real Web Push
}

// New builds the server around an open database.
func New(cfg config.Config, database *db.DB, log *slog.Logger, version string, web fs.FS, opts Options) (*App, error) {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	usage := opts.DiskUsage
	if usage == nil {
		usage = disk.Usage
	}

	h := hub.New(log.With("component", "hub"), cfg.PublicURL.Host)
	broadcast := func() { go h.BroadcastPresence(context.Background()) }

	devs := &devices.Service{DB: database, Hub: h, Now: now, OnChange: broadcast}
	h.Presence = func(ctx context.Context, role string) (any, error) {
		list, err := devs.ListFor(ctx, role)
		return map[string]any{"devices": list}, err
	}
	pusher := &push.Service{
		DB: database, Hub: h, Public: cfg.VAPIDPublic, Private: cfg.VAPIDPrivate, Subject: cfg.VAPIDSubject,
		Log: log.With("component", "push"), Send: opts.PushSend,
	}
	pair := &pairing.Service{DB: database, Hub: h, PublicURL: cfg.PublicURL, Now: now, OnDeviceAdded: broadcast, Push: pusher}
	xfers := &transfers.Service{
		DB: database, Hub: h, Now: now, Log: log.With("component", "transfers"), DiskUsage: usage, Push: pusher,
		Cfg: transfers.Config{
			FilesDir: cfg.FilesDir(), Retention: cfg.Retention, HistoryRetention: cfg.HistoryRetention,
			UploadIdle: cfg.UploadIdle, MaxFile: cfg.MaxFile, MinFreePercent: cfg.MinFreePercent,
		},
	}
	up, err := uploads.New(cfg.FilesDir(), cfg.MaxFile, xfers, log.With("component", "uploads"))
	if err != nil {
		return nil, err
	}

	srv := &httpapi.Server{
		DB:        database,
		Auth:      &auth.Auth{DB: database, Secure: cfg.SecureCookies(), Now: now, Log: log},
		Hub:       h,
		Pairing:   pair,
		Devices:   devs,
		Transfers: xfers,
		Push:      pusher,
		Uploads:   up,
		Web:       web,
		Log:       log,
		Version:   version,
		DataDir:   filepath.Clean(cfg.DataDir),
		MinFree:   cfg.MinFreePercent,
		DiskUsage: usage,
	}
	return &App{Handler: srv.Handler(), Hub: h, Pairing: pair, Transfers: xfers, Push: pusher, log: log}, nil
}

// RunBackground runs retention cleanup until ctx ends.
func (a *App) RunBackground(ctx context.Context) {
	t := time.NewTicker(CleanupInterval)
	defer t.Stop()
	for {
		if err := a.Transfers.Cleanup(ctx); err != nil && ctx.Err() == nil {
			a.log.Error("transfer cleanup", "err", err)
		}
		if err := a.Pairing.Cleanup(ctx); err != nil && ctx.Err() == nil {
			a.log.Error("pairing cleanup", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
