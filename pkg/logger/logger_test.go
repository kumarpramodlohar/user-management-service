package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// newTestLogger returns a JSON logger writing into buf, plus the buffer.
func newTestLogger(t *testing.T, cfg Config) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	cfg.Output = buf
	cfg.JSON = true
	return New(cfg), buf
}

// decode parses the single JSON log line written to buf.
func decode(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("no log output was written")
	}
	// Guard against tests that accidentally emit more than one line.
	if strings.Count(line, "\n") > 0 {
		t.Fatalf("expected exactly one log line, got:\n%s", line)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatalf("log line is not valid JSON: %v\nline: %s", err, line)
	}
	return entry
}

func TestParseLevel(t *testing.T) {
	tests := []struct {
		input string
		want  slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"DEBUG", slog.LevelDebug},
		{"  info  ", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"warning", slog.LevelWarn},
		{"error", slog.LevelError},
		{"", slog.LevelInfo},
		{"nonsense", slog.LevelInfo},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := ParseLevel(tt.input); got != tt.want {
				t.Errorf("ParseLevel(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestNew_JSONOutputIncludesBaseAttributes(t *testing.T) {
	log, buf := newTestLogger(t, Config{
		Level:   "info",
		Service: "user-management-service",
		Version: "1.2.3",
	})

	log.Info("service started")

	entry := decode(t, buf)
	if entry["msg"] != "service started" {
		t.Errorf("msg = %v, want %q", entry["msg"], "service started")
	}
	if entry["service"] != "user-management-service" {
		t.Errorf("service = %v, want user-management-service", entry["service"])
	}
	if entry["version"] != "1.2.3" {
		t.Errorf("version = %v, want 1.2.3", entry["version"])
	}
	if entry["level"] != "INFO" {
		t.Errorf("level = %v, want INFO", entry["level"])
	}
}

func TestNew_RespectsLevelThreshold(t *testing.T) {
	log, buf := newTestLogger(t, Config{Level: "warn"})

	log.Debug("should be dropped")
	log.Info("should be dropped")
	if buf.Len() != 0 {
		t.Fatalf("expected no output below warn, got: %s", buf.String())
	}

	log.Warn("should be kept")
	if buf.Len() == 0 {
		t.Fatal("expected warn-level output, got nothing")
	}
}

func TestNew_TextHandlerWhenJSONDisabled(t *testing.T) {
	buf := &bytes.Buffer{}
	log := New(Config{Level: "info", JSON: false, Output: buf})

	log.Info("plain text line")

	out := buf.String()
	if json.Valid([]byte(strings.TrimSpace(out))) {
		t.Errorf("expected non-JSON text output, got JSON: %s", out)
	}
	if !strings.Contains(out, "plain text line") {
		t.Errorf("output = %q, want it to contain the message", out)
	}
}

func TestNew_DefaultsToStdoutWithoutPanicking(t *testing.T) {
	// A nil Output must not panic; it should fall back to os.Stdout.
	log := New(Config{Level: "error"})
	if log == nil {
		t.Fatal("New() = nil, want a usable logger")
	}
}

func TestRequestIDRoundTrip(t *testing.T) {
	ctx := WithRequestID(context.Background(), "req-abc-123")

	id, ok := RequestIDFromContext(ctx)
	if !ok {
		t.Fatal("RequestIDFromContext() ok = false, want true")
	}
	if id != "req-abc-123" {
		t.Errorf("id = %q, want req-abc-123", id)
	}
}

func TestRequestIDFromContext_Absent(t *testing.T) {
	if id, ok := RequestIDFromContext(context.Background()); ok || id != "" {
		t.Errorf("RequestIDFromContext(empty) = (%q, %v), want (\"\", false)", id, ok)
	}
}

func TestRequestIDFromContext_EmptyStringTreatedAsAbsent(t *testing.T) {
	// An empty ID is indistinguishable from no ID for logging purposes, and
	// stamping request_id="" on every line would be actively misleading.
	ctx := WithRequestID(context.Background(), "")
	if _, ok := RequestIDFromContext(ctx); ok {
		t.Error("RequestIDFromContext(empty id) ok = true, want false")
	}
}

func TestFromContext_StampsRequestID(t *testing.T) {
	log, buf := newTestLogger(t, Config{Level: "info"})

	ctx := WithLogger(context.Background(), log)
	ctx = WithRequestID(ctx, "req-xyz-789")

	FromContext(ctx).Info("handling request")

	entry := decode(t, buf)
	if entry[RequestIDField] != "req-xyz-789" {
		t.Errorf("%s = %v, want req-xyz-789", RequestIDField, entry[RequestIDField])
	}
}

func TestFromContext_NoRequestIDOmitsField(t *testing.T) {
	log, buf := newTestLogger(t, Config{Level: "info"})
	ctx := WithLogger(context.Background(), log)

	FromContext(ctx).Info("background job")

	entry := decode(t, buf)
	if _, present := entry[RequestIDField]; present {
		t.Errorf("%s should be absent when no request ID is set; got entry: %v",
			RequestIDField, entry)
	}
}

func TestFromContext_FallsBackToDefault(t *testing.T) {
	// No logger on the context: must still return something usable rather
	// than nil, otherwise every call site would need a nil check.
	if got := FromContext(context.Background()); got == nil {
		t.Fatal("FromContext(empty) = nil, want slog.Default()")
	}
}

func TestWithLogger_RoundTrip(t *testing.T) {
	log, buf := newTestLogger(t, Config{Level: "info", Service: "svc"})
	ctx := WithLogger(context.Background(), log)

	FromContext(ctx).Info("hello")

	entry := decode(t, buf)
	if entry["service"] != "svc" {
		t.Errorf("service = %v, want svc — the stored logger was not reused",
			entry["service"])
	}
}
