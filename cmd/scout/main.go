// Command scout runs the Scout server.
//
// Usage:
//
//	scout                 serve the API and the web interface
//	scout healthcheck     exit 0 when the local server is ready
//	scout hash-password   read a password from stdin and print its bcrypt hash
package main

import (
	"bufio"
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

	"github.com/jfxdev/scout/internal/api"
	"github.com/jfxdev/scout/internal/app"
	"github.com/jfxdev/scout/internal/auth"
	"github.com/jfxdev/scout/internal/config"
	"github.com/jfxdev/scout/internal/freshrss"
	"github.com/jfxdev/scout/internal/gardarr"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	var err error
	switch command := strings.Join(os.Args[1:], " "); command {
	case "", "serve":
		err = serve()
	case "healthcheck":
		err = healthcheck()
	case "hash-password":
		err = hashPassword()
	default:
		err = fmt.Errorf("unknown command %q", command)
	}
	if err != nil {
		slog.Error("scout stopped", "error", err)
		os.Exit(1)
	}
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := app.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close()
	service := &app.Service{
		DB:       db,
		Feed:     freshrss.New(cfg.FreshRSSURL, cfg.FreshRSSUser, cfg.FreshRSSPassword),
		Torrents: gardarr.New(cfg.GardarrURL, cfg.GardarrToken),
	}
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.New(cfg, service, auth.New(cfg, db), api.Static(cfg.StaticDir)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		// Processing a feed and adding a torrent wait for other services.
		WriteTimeout: 3 * time.Minute,
		IdleTimeout:  2 * time.Minute,
	}
	if cfg.SyncInterval > 0 && cfg.FreshRSSConfigured() {
		go syncFeeds(ctx, service, cfg.SyncInterval)
	}

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("scout listening", "address", cfg.Addr, "auth", cfg.AuthMode,
		"freshrss", cfg.FreshRSSConfigured(), "gardarr", cfg.GardarrConfigured())
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// syncFeeds processes linked feeds periodically. It never adds torrents.
func syncFeeds(ctx context.Context, service *app.Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := service.SyncAll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("feed processing failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func healthcheck() error {
	addr := os.Getenv("SCOUT_ADDR")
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
	client := &http.Client{Timeout: 4 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/readyz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: status %d", res.StatusCode)
	}
	return nil
}

func hashPassword() error {
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Fprintln(os.Stderr, "Senha (mínimo 12 caracteres), seguida de Enter:")
	if !scanner.Scan() {
		return errors.New("no password read")
	}
	password := scanner.Text()
	if len(password) < 12 || len(password) > 72 {
		return errors.New("the password must have 12 to 72 bytes (accented letters count as two)")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	fmt.Println(string(hash))
	return nil
}
