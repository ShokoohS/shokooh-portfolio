package logger

import (
	"log/slog"
	"os"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
)

func New(cfg config.Log, appName string, env config.Environment) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level:       parseLevel(cfg.Level),
		AddSource:   cfg.Level == "debug",
		ReplaceAttr: redactSensitive,
	}

	var handler slog.Handler
	if cfg.Format == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}

	return slog.New(handler).With(
		slog.String("service", appName),
		slog.String("env", string(env)),
	)
}

func parseLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

var sensitiveKeys = map[string]struct{}{
	"password":      {},
	"passwordhash":  {},
	"password_hash": {},
	"token":         {},
	"access_token":  {},
	"secret":        {},
	"authorization": {},
	"cookie":        {},
	"set-cookie":    {},
	"csrf":          {},
	"dsn":           {},
	"database_url":  {},
}

func redactSensitive(_ []string, a slog.Attr) slog.Attr {
	if _, found := sensitiveKeys[a.Key]; found {
		return slog.String(a.Key, "[redacted]")
	}
	return a
}
