// Package logging provides a structured JSON logger built on log/slog.
// All services log JSON to stdout so a cluster log agent (Fluent Bit / Loki)
// can parse fields without regex.
package logging

import (
	"log/slog"
	"os"
	"strings"
)

// New returns a JSON slog.Logger tagged with service and environment, at the
// requested level. It is set as the process default logger too.
func New(service, env, level string) *slog.Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLevel(level),
	})
	l := slog.New(h).With(
		slog.String("service", service),
		slog.String("env", env),
	)
	slog.SetDefault(l)
	return l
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
