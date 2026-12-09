// Command server runs Talent-Bridge: the JSON API and the built frontend.
//
// Settings come from environment variables:
//
//	PORT          port to listen on (Cloud Run sets it; default 8080)
//	DATABASE_URL  Postgres connection string (Neon in production)
//	STATIC_DIR    the Vite build output (default web/dist)
//
// Sign-in (internal/auth, LoadConfig) also reads GOOGLE_CLIENT_ID,
// GOOGLE_CLIENT_SECRET, PUBLIC_URL, ADMIN_EMAILS and, for local development
// only, GOOGLE_ISSUER. Sign-in is off without a database or a Google client.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/v1d1tt/talent-bridge/internal/analysis"
	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/blob"
	"github.com/v1d1tt/talent-bridge/internal/coach"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/health"
	"github.com/v1d1tt/talent-bridge/internal/history"
	"github.com/v1d1tt/talent-bridge/internal/moderation"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/reference"
	"github.com/v1d1tt/talent-bridge/internal/scouting"
	"github.com/v1d1tt/talent-bridge/internal/server"
)

// version is set at build time: go build -ldflags "-X main.version=<git sha>".
var version = "dev"

func main() {
	// JSON logs. Cloud Logging reads "severity" and "message", so rename slog's keys.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.LevelKey:
				a.Key = "severity"
				if a.Value.Any() == slog.LevelWarn {
					a.Value = slog.StringValue("WARNING") // Cloud Logging's name for it
				}
			case slog.MessageKey:
				a.Key = "message"
			}
			return a
		},
	})))
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var probe health.Probe = database.NotConfigured{}
	var signIn *auth.Service
	var analyses *analysis.Service
	var references *reference.Service
	var profiles *profile.Service
	var coaches *coach.Service
	var hist *history.Service
	var scout *scouting.Service
	var mod *moderation.Service
	var blobOrigin string
	if url := os.Getenv("DATABASE_URL"); url != "" {
		db, err := database.Open(ctx, url)
		if err != nil {
			return err
		}
		defer db.Close()
		probe = db
		switch cfg, err := auth.LoadConfig(os.Getenv); {
		case errors.Is(err, auth.ErrNotConfigured):
			slog.Warn("sign-in is off: " + err.Error())
		case err != nil:
			return err // a wrong sign-in setting must stop the start, not be ignored
		default:
			signIn = auth.New(cfg, db.Queries)
			// SIGN_IN_PER_MINUTE raises the per-IP sign-in limit (default
			// 20 requests a minute) for test servers that sign in many users
			// from one address. Only a positive number is accepted, so a
			// setting cannot switch the limit off.
			if raw := os.Getenv("SIGN_IN_PER_MINUTE"); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 {
					return fmt.Errorf("SIGN_IN_PER_MINUTE must be a positive whole number, not %q", raw)
				}
				signIn.SetSignInLimit(n)
			}
			slog.Info("sign-in is on", "issuer", cfg.Issuer, "public_url", cfg.PublicURL, "admins", len(cfg.AdminEmails))
		}
		var store *blob.Store
		switch cfg, err := blob.LoadConfig(os.Getenv, os.Getenv("PUBLIC_URL")); {
		case errors.Is(err, blob.ErrNotConfigured):
			slog.Warn("key frames are off: " + err.Error())
		case err != nil:
			return err
		default:
			if store, err = blob.New(cfg); err != nil {
				return err
			}
			blobOrigin = store.Origin()
			slog.Info("key frames are on", "storage", blobOrigin, "container", cfg.Container)
		}
		references = reference.New(db)
		analyses = analysis.New(db, store, references)
		profiles = profile.New(db, store)
		agent, on, err := coach.FromEnv(ctx, os.Getenv)
		if err != nil {
			return err
		}
		if on {
			slog.Info("coach agent is on", "model", agent.Model.Name())
		} else {
			slog.Warn("coach agent is off (GEMINI_API_KEY or COACH_MODEL not set): every analysis gets the template note")
		}
		coaches = coach.NewService(db, agent)
		if coaches.DailyRunCap, err = coach.DailyRunCapFromEnv(os.Getenv); err != nil {
			return err
		}
		hist = history.New(db)
		scout = scouting.New(db, profiles, scouting.DefaultLimits)
		mod = moderation.New(db, profiles, moderation.DefaultLimits)
		// Settle key frames whose upload URLs expired (deletes junk and leftovers).
		go analyses.RunSweeper(ctx, 5*time.Minute)
		// Migrate in the background, so the first visitor does not wait for it.
		// Then rerun the leave-one-pro-out test of every scored shot gate, so
		// a change to the scoring code is checked against the live
		// references before athletes are scored with it.
		go func() {
			if _, err := db.Probe(ctx); err != nil {
				slog.Warn("startup database probe failed; the next health check retries", "err", err)
				return
			}
			if err := references.RefreshGates(ctx); err != nil {
				slog.Error("startup shot gate check failed", "err", err)
			}
		}()
	} else {
		slog.Warn("DATABASE_URL is not set; the health check reports the database as down")
	}

	srv := &http.Server{
		Addr:              ":" + cmp.Or(os.Getenv("PORT"), "8080"),
		Handler:           server.New(server.Config{StaticDir: cmp.Or(os.Getenv("STATIC_DIR"), "web/dist"), Probe: probe, Version: version, Auth: signIn, Analyses: analyses, References: references, Profiles: profiles, Coach: coaches, History: hist, Scouting: scout, Moderation: mod, BlobOrigin: blobOrigin}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", srv.Addr, "version", version)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		// Cloud Run sends SIGTERM and allows 10 s before it kills the container.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
