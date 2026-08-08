// Package logger provides the application's structured logger and the
// request-scoped correlation helpers that sit alongside it.
//
// It wraps log/slog rather than exposing it directly so that the rest of the
// codebase depends on this package's narrow surface. Swapping the underlying
// implementation later is then a change in one file.
//
// Correlation works by carrying a request ID on the context. Middleware calls
// WithRequestID once per request; every layer below then calls FromContext and
// gets a logger that automatically stamps request_id on every line, so a
// single request can be traced across handler, service, and repository
// without threading a logger parameter through every function signature.
package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

// ctxKey is unexported so no other package can collide with our context keys.
type ctxKey int

const (
	requestIDKey ctxKey = iota
	loggerKey
)

// RequestIDField is the structured-log attribute name used for correlation.
// Keep it stable: log aggregation queries are written against this key.
const RequestIDField = "request_id"

// Config controls logger construction. It mirrors the relevant parts of
// config.AppConfig without importing it, keeping pkg/ free of dependencies
// on internal/ (internal packages cannot be imported externally, and pkg/ is
// meant to be importable).
type Config struct {
	// Level is one of debug, info, warn, error. Unknown values fall back to
	// info rather than failing, since a logger that refuses to construct
	// leaves the process with no way to report why.
	Level string

	// JSON selects the JSON handler over the human-readable text handler.
	// Production should always be true so logs are machine-parseable.
	JSON bool

	// Service is attached to every line, which matters once logs from
	// several services land in the same index.
	Service string

	// Version is attached to every line so a log can be tied back to the
	// exact build that produced it.
	Version string

	// Output defaults to os.Stdout when nil. Tests inject a buffer here.
	Output io.Writer

	// AddSource includes the file and line that produced the entry. Useful
	// in development, noisy and mildly expensive in production.
	AddSource bool
}

// New builds a *slog.Logger from cfg. It never returns an error: an
// unrecognised level degrades to info instead of preventing startup.
func New(cfg Config) *slog.Logger {
	out := cfg.Output
	if out == nil {
		out = os.Stdout
	}

	opts := &slog.HandlerOptions{
		Level:     ParseLevel(cfg.Level),
		AddSource: cfg.AddSource,
	}

	var handler slog.Handler
	if cfg.JSON {
		handler = slog.NewJSONHandler(out, opts)
	} else {
		handler = slog.NewTextHandler(out, opts)
	}

	log := slog.New(handler)

	// Attach process-level attributes once rather than at every call site.
	var attrs []any
	if cfg.Service != "" {
		attrs = append(attrs, slog.String("service", cfg.Service))
	}
	if cfg.Version != "" {
		attrs = append(attrs, slog.String("version", cfg.Version))
	}
	if len(attrs) > 0 {
		log = log.With(attrs...)
	}

	return log
}

// ParseLevel converts a level name to a slog.Level, defaulting to info for
// anything unrecognised.
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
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

// ---------------------------------------------------------------- //
// context helpers                                                   //
// ---------------------------------------------------------------- //

// WithRequestID returns a context carrying id. Middleware calls this once per
// request, before any handler runs.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestIDFromContext returns the request ID stored on ctx, or "" when
// absent. The boolean reports whether one was present, which lets callers
// distinguish "no ID" from "empty ID".
func RequestIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(requestIDKey).(string)
	return id, ok && id != ""
}

// WithLogger returns a context carrying log, so that downstream layers can
// retrieve a logger already enriched with request-scoped attributes.
func WithLogger(ctx context.Context, log *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, log)
}

// FromContext returns the logger stored on ctx, falling back to slog.Default.
// When a request ID is present but the stored logger does not already carry
// it, the ID is attached before returning, so callers cannot forget to
// include it.
func FromContext(ctx context.Context) *slog.Logger {
	log, ok := ctx.Value(loggerKey).(*slog.Logger)
	if !ok || log == nil {
		log = slog.Default()
	}
	if id, found := RequestIDFromContext(ctx); found {
		log = log.With(slog.String(RequestIDField, id))
	}
	return log
}
