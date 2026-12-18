// Package logger constructs the application's structured logger.
//
// In development the logger uses a human-readable text handler; in staging
// and production it emits JSON suitable for log aggregation.
package logger

import (
	"log/slog"
	"os"
	"strings"
)

// New returns a slog.Logger configured for the given environment.
func New(env, level string) *slog.Logger {
	lvl := parseLevel(level)
	opts := &slog.HandlerOptions{Level: lvl}

	var handler slog.Handler
	if strings.ToLower(env) == "development" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}

	return slog.New(handler)
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
