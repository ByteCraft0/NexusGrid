package observability

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

const (
	EnvLogLevel  = "NEXUSGRID_LOG_LEVEL"
	EnvLogFormat = "NEXUSGRID_LOG_FORMAT"
)

// NewLogger constructs a structured slog.Logger with the requested level and format ("text" or "json").
func NewLogger(w io.Writer, levelStr, formatStr string) *slog.Logger {
	if w == nil {
		w = os.Stderr
	}
	level := ParseLevel(levelStr)
	opts := &slog.HandlerOptions{Level: level}
	switch strings.ToLower(strings.TrimSpace(formatStr)) {
	case "json":
		return slog.New(slog.NewJSONHandler(w, opts))
	default:
		return slog.New(slog.NewTextHandler(w, opts))
	}
}

// ConfigureDefaultLogger configures slog.SetDefault from NEXUSGRID_LOG_LEVEL and NEXUSGRID_LOG_FORMAT.
func ConfigureDefaultLogger(w io.Writer) *slog.Logger {
	l := NewLogger(w, os.Getenv(EnvLogLevel), os.Getenv(EnvLogFormat))
	slog.SetDefault(l)
	return l
}

// ParseLevel maps a string log level to slog.Level, defaulting to slog.LevelInfo.
func ParseLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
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
