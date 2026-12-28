// Package config loads runtime configuration from environment variables and
// fails fast at boot when production is misconfigured.
package config

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/kelseyhightower/envconfig"

	"github.com/kugie-app/notulen/apps/api/internal/turnstile"
)

// Config is the typed view over the process environment.
type Config struct {
	Env      string `envconfig:"ENV" default:"development"`
	Port     int    `envconfig:"PORT" default:"8080"`
	LogLevel string `envconfig:"LOG_LEVEL" default:"debug"`
	// MigrateOnStart applies database and River migrations before the API
	// serves traffic (goose holds a Postgres lock, so replicas are safe).
	MigrateOnStart bool `envconfig:"MIGRATE_ON_START" default:"true"`
	// Process picks what the single image runs: api, worker or migrate.
	Process string `envconfig:"NOTULEN_PROCESS" default:"api"`

	AppBaseURL string `envconfig:"APP_BASE_URL" default:"http://localhost:5180"`
	APIBaseURL string `envconfig:"API_BASE_URL" default:"http://localhost:8080"`
	// CORSOrigins defaults to AppBaseURL.
	CORSOrigins []string `envconfig:"CORS_ORIGINS"`

	DatabaseURL string `envconfig:"DATABASE_URL" default:"postgres://notulen:notulen@localhost:5441/notulen?sslmode=disable"`
	// ElectricURL is the internal ElectricSQL service. Never exposed publicly.
	ElectricURL    string `envconfig:"ELECTRIC_URL" default:"http://localhost:3010"`
	ElectricSecret string `envconfig:"ELECTRIC_SECRET"`

	// SessionSecret signs the tokens the free document tools hand out.
	SessionSecret string `envconfig:"SESSION_SECRET" default:"dev-only-secret-change-me-dev-only-secret"`

	// Infobip: auth mail from auth.notulen.id, everything else from notifications.notulen.id.
	InfobipBaseURL                string `envconfig:"INFOBIP_BASE_URL"`
	InfobipAPIKey                 string `envconfig:"INFOBIP_API_KEY"`
	InfobipFromAuthEmail          string `envconfig:"INFOBIP_FROM_AUTH_EMAIL" default:"noreply@auth.notulen.id"`
	InfobipFromAuthName           string `envconfig:"INFOBIP_FROM_AUTH_NAME" default:"Notulen"`
	InfobipFromNotificationsEmail string `envconfig:"INFOBIP_FROM_NOTIFICATIONS_EMAIL" default:"halo@notifications.notulen.id"`
	InfobipFromNotificationsName  string `envconfig:"INFOBIP_FROM_NOTIFICATIONS_NAME" default:"Notulen"`
	// SMTP is the fallback mailer for self-hosters and local Mailpit.
	SMTPHost string `envconfig:"SMTP_HOST" default:"localhost"`
	SMTPPort int    `envconfig:"SMTP_PORT" default:"1026"`
	SMTPUser string `envconfig:"SMTP_USER"`
	SMTPPass string `envconfig:"SMTP_PASS"`

	// Object storage: Cloudflare R2 in production, MinIO locally.
	S3Endpoint  string `envconfig:"S3_ENDPOINT" default:"http://localhost:9010"`
	S3AccessKey string `envconfig:"S3_ACCESS_KEY" default:"notulen"`
	S3SecretKey string `envconfig:"S3_SECRET_KEY" default:"notulen-secret"`
	S3Bucket    string `envconfig:"S3_BUCKET" default:"notulen"`
	S3Region    string `envconfig:"S3_REGION" default:"auto"`

	// Nightly platform backup (pg_dump of the whole database to object
	// storage, 14 daily + 8 weekly kept). Off by default.
	BackupEnabled bool   `envconfig:"BACKUP_ENABLED" default:"false"`
	BackupPrefix  string `envconfig:"BACKUP_PREFIX" default:"platform-backups"`
	PgDumpPath    string `envconfig:"PG_DUMP_PATH" default:"pg_dump"`

	// AdminEmails can switch businesses to Pro and see the admin console.
	AdminEmails []string `envconfig:"ADMIN_EMAILS"`

	// Free document tools on the marketing site (internal/toolleads). In
	// production they are on only when TurnstileSecretKey is set.
	TurnstileSecretKey string   `envconfig:"TURNSTILE_SECRET_KEY"`
	TurnstileHostnames []string `envconfig:"TURNSTILE_HOSTNAMES" default:"notulen.id"`
	// SiteBaseURL is the marketing site; unsubscribe links in emails open there.
	SiteBaseURL string `envconfig:"SITE_BASE_URL" default:"https://notulen.id"`

	// Plan limits.
	FreeStorageBytes int64 `envconfig:"FREE_STORAGE_BYTES" default:"1073741824"`
	ProStorageBytes  int64 `envconfig:"PRO_STORAGE_BYTES" default:"21474836480"`

	// Warnings are non-fatal misconfigurations, logged at boot.
	Warnings []string `ignored:"true"`
}

// Load reads and validates the configuration.
func Load() (*Config, error) {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		return nil, fmt.Errorf("envconfig: %w", err)
	}
	cfg.Env = strings.ToLower(cfg.Env)
	cfg.LogLevel = strings.ToLower(cfg.LogLevel)
	if len(cfg.CORSOrigins) == 0 {
		cfg.CORSOrigins = []string{cfg.AppBaseURL}
	}
	cfg.TurnstileSecretKey = strings.TrimSpace(cfg.TurnstileSecretKey)
	cfg.SiteBaseURL = strings.TrimRight(cfg.SiteBaseURL, "/")
	if cfg.IsProduction() {
		for name, v := range map[string]string{"APP_BASE_URL": cfg.AppBaseURL, "API_BASE_URL": cfg.APIBaseURL, "SITE_BASE_URL": cfg.SiteBaseURL} {
			if !secureOrigin(v) {
				return nil, fmt.Errorf("%s must be an https origin", name)
			}
		}
		if len(cfg.SessionSecret) < 32 || strings.HasPrefix(cfg.SessionSecret, "dev-only") {
			return nil, fmt.Errorf("SESSION_SECRET must be set to at least 32 random characters in production")
		}
		// Missing email or storage credentials don't stop the API from booting
		// (sign-in by password and the ledger still work); they are reported
		// as warnings at startup and surface as failed jobs or upload errors.
		if !cfg.InfobipConfigured() && cfg.SMTPUser == "" {
			cfg.Warnings = append(cfg.Warnings, "email is not configured: set INFOBIP_BASE_URL and INFOBIP_API_KEY")
		}
		if strings.Contains(cfg.S3Endpoint, "localhost") {
			cfg.Warnings = append(cfg.Warnings, "object storage is not configured: set S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET (Cloudflare R2)")
		}
		if turnstile.IsTestSecret(cfg.TurnstileSecretKey) {
			cfg.Warnings = append(cfg.Warnings, "TURNSTILE_SECRET_KEY is a Cloudflare test secret: the free document tools stay off")
		}
	}
	return &cfg, nil
}

// IsProduction reports whether ENV=production.
func (c *Config) IsProduction() bool { return c.Env == "production" }

// IsDevelopment reports whether ENV=development.
func (c *Config) IsDevelopment() bool { return c.Env == "development" }

// InfobipConfigured reports whether Infobip can send.
func (c *Config) InfobipConfigured() bool { return c.InfobipBaseURL != "" && c.InfobipAPIKey != "" }

// StorageConfigured reports whether object storage is set.
func (c *Config) StorageConfigured() bool {
	return c.S3Endpoint != "" && c.S3AccessKey != "" && c.S3SecretKey != "" && c.S3Bucket != ""
}

// S3EndpointHost strips the scheme (minio-go wants host:port).
func (c *Config) S3EndpointHost() string {
	h := strings.TrimPrefix(strings.TrimPrefix(c.S3Endpoint, "https://"), "http://")
	return strings.TrimSuffix(h, "/")
}

// S3UseSSL is true for https endpoints.
func (c *Config) S3UseSSL() bool { return strings.HasPrefix(c.S3Endpoint, "https://") }

// IsAdmin reports whether email belongs to a Kugie admin.
func (c *Config) IsAdmin(email string) bool {
	for _, a := range c.AdminEmails {
		if strings.EqualFold(strings.TrimSpace(a), email) {
			return true
		}
	}
	return false
}

func secureOrigin(v string) bool {
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/")
}
