// Command pidrop is the PiDrop server.
//
//	pidrop serve        run the server (the default)
//	pidrop setup-link   print a fresh one-time link that makes a device an owner
//	pidrop vapid-keys   print a new key pair for Web Push notifications
//	pidrop healthcheck  exit 0 if the local server is healthy (for Docker)
//	pidrop version      print the version
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/RavanaDevs/pidrop/internal/app"
	"github.com/RavanaDevs/pidrop/internal/config"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/push"
	"github.com/RavanaDevs/pidrop/web"
)

// version is set at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "setup-link":
		err = setupLink()
	case "vapid-keys":
		err = vapidKeys()
	case "healthcheck":
		err = healthcheck()
	case "version", "--version", "-v":
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, "usage: pidrop [serve | setup-link | vapid-keys | healthcheck | version]\n")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "pidrop: %v\n", err)
		os.Exit(1)
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

func serve() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	log := newLogger(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer database.Close()

	a, err := app.New(cfg, database, log, version, web.FS(), app.Options{})
	if err != nil {
		return err
	}
	if !a.Push.Enabled() {
		log.Info("notifications are off: set PIDROP_VAPID_PUBLIC and PIDROP_VAPID_PRIVATE (see `pidrop vapid-keys`)")
	}
	if link, issued, err := a.Pairing.SetupLinkIfUnclaimed(ctx); err != nil {
		return err
	} else if issued {
		log.Info("PiDrop is not set up yet: open the setup link on your first device", "setup_link", link)
		fmt.Fprintf(os.Stderr, "\n  PiDrop setup link (one use, valid 24 hours):\n  %s\n\n", link)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No read or write timeout: multi-GB uploads and downloads take a while.
	}
	go a.RunBackground(ctx)

	errc := make(chan error, 1)
	go func() {
		log.Info("PiDrop listening", "addr", cfg.Addr, "public_url", cfg.PublicURL.String(), "version", version)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	a.Hub.CloseAll()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return srv.Close()
	}
	a.Push.Wait()
	return nil
}

func vapidKeys() error {
	public, private, err := push.GenerateKeys()
	if err != nil {
		return err
	}
	fmt.Println("# Add these to deploy/.env, once. Changing them later breaks every")
	fmt.Println("# device's notifications until it turns them on again.")
	fmt.Println("VAPID_PUBLIC=" + public)
	fmt.Println("VAPID_PRIVATE=" + private)
	return nil
}

func setupLink() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer database.Close()
	a, err := app.New(cfg, database, slog.New(slog.DiscardHandler), version, web.FS(), app.Options{})
	if err != nil {
		return err
	}
	link, err := a.Pairing.IssueSetupLink(ctx)
	if err != nil {
		return err
	}
	fmt.Println("Open this link on the device that should become an owner device.")
	fmt.Println("It works once and expires in 24 hours. Any earlier setup link stops working.")
	fmt.Println()
	fmt.Println(link)
	return nil
}

func healthcheck() error {
	addr := os.Getenv("PIDROP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	// The address is this server's own listen address, not user input.
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz") //nolint:gosec,noctx // local health probe
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("unhealthy: " + strings.ToLower(resp.Status))
	}
	return nil
}
