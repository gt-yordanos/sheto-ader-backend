package logger

import (
	"context"
	"log/slog"
	"os"
	"strings"
)

func New(appEnv string, version string, levelName string) *slog.Logger {
	level := parseLevel(levelName)
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(handler).With("app", "sheto-ader", "env", appEnv, "version", version)
}

func WithRequestID(ctx context.Context, logger *slog.Logger, requestID string) *slog.Logger {
	return logger.With("request_id", requestID)
}

func parseLevel(name string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(name)) {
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
