// Command notulen runs one of three processes from the same image, picked by
// NOTULEN_PROCESS or the first argument: api (HTTP server), worker (River
// background jobs) or migrate (database migrations, then exit).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/buildinfo"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/db"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/emailx"
	"github.com/kugie-app/notulen/apps/api/internal/httpx"
	"github.com/kugie-app/notulen/apps/api/internal/integrations/infobip"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/logger"
	"github.com/kugie-app/notulen/apps/api/internal/mcp"
	_ "github.com/kugie-app/notulen/apps/api/internal/modules"
	"github.com/kugie-app/notulen/apps/api/internal/storage"
)

func main() {
	_ = godotenv.Load(".env", "../../.env")
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}
	process := cfg.Process
	if len(os.Args) > 1 {
		process = os.Args[1]
	}
	log := logger.New(cfg.Env, cfg.LogLevel).With("service", "notulen-"+process, "env", cfg.Env, "version", buildinfo.Version)
	for _, w := range cfg.Warnings {
		log.Warn("config", "warning", w)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, process, cfg, log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, process string, cfg *config.Config, log *slog.Logger) error {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if process == "api" && cfg.MigrateOnStart {
		if err := db.Migrate(ctx, pool, db.MigrateUp); err != nil {
			return fmt.Errorf("migrate on start: %w", err)
		}
		if err := jobs.Migrate(ctx, pool); err != nil {
			return fmt.Errorf("migrate river on start: %w", err)
		}
	}
	switch process {
	case "migrate":
		if err := db.Migrate(ctx, pool, db.MigrateUp); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		if err := jobs.Migrate(ctx, pool); err != nil {
			return fmt.Errorf("migrate river: %w", err)
		}
		log.Info("migrations applied")
		return nil
	case "api", "worker":
	default:
		return fmt.Errorf("unknown process %q (want api, worker or migrate)", process)
	}

	d := &app.Deps{Pool: pool, Log: log, Cfg: cfg}
	if cfg.StorageConfigured() {
		files, err := storage.New(ctx, storage.Config{Endpoint: cfg.S3EndpointHost(), AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey, Bucket: cfg.S3Bucket, Region: cfg.S3Region, UseSSL: cfg.S3UseSSL()})
		if err != nil {
			log.Warn("object storage unavailable; uploads disabled", "err", err)
		} else {
			d.Files = files
		}
	}

	if process == "worker" {
		mailer, err := newMailer(cfg, log)
		if err != nil {
			return err
		}
		jobs.Register(&jobs.SendEmailWorker{Mailer: mailer, Files: d.Files, Log: emailx.Logger{Pool: pool}})
		app.RegisterWorkers(d)
		c, err := jobs.NewWorker(pool, log)
		if err != nil {
			return err
		}
		d.Jobs = c
		if err := c.Start(ctx); err != nil {
			return err
		}
		log.Info("worker started")
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return c.Stop(sctx)
	}

	inserter, err := jobs.NewInserter(pool, log)
	if err != nil {
		return err
	}
	d.Jobs = inserter
	sessions := auth.NewSessionManager(pool, cfg.IsProduction())
	mcpHandler, oauthHandler := mcp.Handlers(d, sessions)
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           httpx.NewRouter(d, sessions, httpx.Extra{MCP: mcpHandler, MCPOAuth: oauthHandler}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("api listening", "port", cfg.Port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newMailer(cfg *config.Config, log *slog.Logger) (*email.Service, error) {
	var t email.Transport
	if cfg.InfobipConfigured() {
		c, err := infobip.New(infobip.Config{BaseURL: cfg.InfobipBaseURL, APIKey: cfg.InfobipAPIKey, Logger: log})
		if err != nil {
			return nil, err
		}
		t = c
	} else {
		log.Info("infobip not configured; sending mail over SMTP", "host", cfg.SMTPHost, "port", cfg.SMTPPort)
		t = email.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Pass: cfg.SMTPPass}
	}
	return email.New(t,
		email.FromAddress{Email: cfg.InfobipFromAuthEmail, Name: cfg.InfobipFromAuthName},
		email.FromAddress{Email: cfg.InfobipFromNotificationsEmail, Name: cfg.InfobipFromNotificationsName})
}
