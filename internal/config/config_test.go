package config

import (
	"strings"
	"testing"
	"time"
)

// baseEnv is the minimum set of variables required for a successful Load.
func baseEnv() map[string]string {
	return map[string]string{
		"DB_USER":            "postgres",
		"DB_PASSWORD":        "postgres",
		"DB_NAME":            "user_management",
		"JWT_ACCESS_SECRET":  "dev-access-secret",
		"JWT_REFRESH_SECRET": "dev-refresh-secret",
	}
}

// setEnv applies env for the duration of the test. t.Setenv restores the
// previous values automatically and prevents the test running in parallel,
// which is what we want given the global process environment.
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for k, v := range env {
		t.Setenv(k, v)
	}
}

func TestLoad_DefaultsApplied(t *testing.T) {
	setEnv(t, baseEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.App.Env != EnvDevelopment {
		t.Errorf("App.Env = %q, want %q", cfg.App.Env, EnvDevelopment)
	}
	if cfg.App.LogLevel != "info" {
		t.Errorf("App.LogLevel = %q, want %q", cfg.App.LogLevel, "info")
	}
	if cfg.HTTP.Port != 8080 {
		t.Errorf("HTTP.Port = %d, want 8080", cfg.HTTP.Port)
	}
	if cfg.DB.Port != 5432 {
		t.Errorf("DB.Port = %d, want 5432", cfg.DB.Port)
	}
	if cfg.Redis.Port != 6379 {
		t.Errorf("Redis.Port = %d, want 6379", cfg.Redis.Port)
	}
	if cfg.JWT.AccessTTL != 15*time.Minute {
		t.Errorf("JWT.AccessTTL = %s, want 15m", cfg.JWT.AccessTTL)
	}
	if cfg.JWT.RefreshTTL != 168*time.Hour {
		t.Errorf("JWT.RefreshTTL = %s, want 168h", cfg.JWT.RefreshTTL)
	}
	// Issuer defaults to the app name when not explicitly set.
	if cfg.JWT.Issuer != cfg.App.Name {
		t.Errorf("JWT.Issuer = %q, want %q", cfg.JWT.Issuer, cfg.App.Name)
	}
}

func TestLoad_OverridesApplied(t *testing.T) {
	env := baseEnv()
	env["APP_ENV"] = "staging"
	env["LOG_LEVEL"] = "debug"
	env["HTTP_PORT"] = "9090"
	env["DB_HOST"] = "db.internal"
	env["DB_SSLMODE"] = "require"
	env["REDIS_HOST"] = "cache.internal"
	env["REDIS_DB"] = "3"
	env["JWT_ACCESS_TTL"] = "5m"
	env["JWT_REFRESH_TTL"] = "48h"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.App.Env != EnvStaging {
		t.Errorf("App.Env = %q, want staging", cfg.App.Env)
	}
	if cfg.HTTP.Port != 9090 {
		t.Errorf("HTTP.Port = %d, want 9090", cfg.HTTP.Port)
	}
	if cfg.DB.Host != "db.internal" {
		t.Errorf("DB.Host = %q, want db.internal", cfg.DB.Host)
	}
	if cfg.Redis.DB != 3 {
		t.Errorf("Redis.DB = %d, want 3", cfg.Redis.DB)
	}
	if cfg.JWT.AccessTTL != 5*time.Minute {
		t.Errorf("JWT.AccessTTL = %s, want 5m", cfg.JWT.AccessTTL)
	}
}

func TestLoad_MissingRequiredVars(t *testing.T) {
	// Deliberately set nothing: every required variable should be reported.
	setEnv(t, map[string]string{
		"DB_USER":            "",
		"DB_PASSWORD":        "",
		"DB_NAME":            "",
		"JWT_ACCESS_SECRET":  "",
		"JWT_REFRESH_SECRET": "",
	})

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want error listing missing variables")
	}

	// The aggregate error must name every missing variable, not just the
	// first — that is the whole point of collecting errors.
	for _, want := range []string{
		"DB_USER", "DB_PASSWORD", "DB_NAME",
		"JWT_ACCESS_SECRET", "JWT_REFRESH_SECRET",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error message missing %q; got:\n%v", want, err)
		}
	}
}

func TestLoad_InvalidTypes(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{"non-numeric port", "HTTP_PORT", "not-a-number", "not a valid integer"},
		{"non-numeric db port", "DB_PORT", "5432x", "not a valid integer"},
		{"bad duration", "JWT_ACCESS_TTL", "15 minutes", "not a valid duration"},
		{"bad redis db", "REDIS_DB", "abc", "not a valid integer"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := baseEnv()
			env[tt.key] = tt.value
			setEnv(t, env)

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() = nil error, want error for %s=%q", tt.key, tt.value)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.key) {
				t.Errorf("error = %v, want it to name %q", err, tt.key)
			}
		})
	}
}

func TestLoad_ValidationRules(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "unknown app env",
			env:     map[string]string{"APP_ENV": "qa"},
			wantErr: "APP_ENV",
		},
		{
			name:    "unknown log level",
			env:     map[string]string{"LOG_LEVEL": "verbose"},
			wantErr: "LOG_LEVEL",
		},
		{
			name:    "port out of range",
			env:     map[string]string{"HTTP_PORT": "70000"},
			wantErr: "outside 1-65535",
		},
		{
			name:    "invalid sslmode",
			env:     map[string]string{"DB_SSLMODE": "maybe"},
			wantErr: "DB_SSLMODE",
		},
		{
			name:    "idle pool larger than open pool",
			env:     map[string]string{"DB_MAX_OPEN_CONNS": "5", "DB_MAX_IDLE_CONNS": "10"},
			wantErr: "must not exceed",
		},
		{
			name:    "redis db out of range",
			env:     map[string]string{"REDIS_DB": "99"},
			wantErr: "outside 0-15",
		},
		{
			name:    "refresh ttl shorter than access ttl",
			env:     map[string]string{"JWT_ACCESS_TTL": "24h", "JWT_REFRESH_TTL": "1h"},
			wantErr: "must be longer than",
		},
		{
			name: "identical jwt secrets",
			env: map[string]string{
				"JWT_ACCESS_SECRET":  "same-secret",
				"JWT_REFRESH_SECRET": "same-secret",
			},
			wantErr: "must differ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := baseEnv()
			for k, v := range tt.env {
				env[k] = v
			}
			setEnv(t, env)

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() = nil error, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoad_ProductionRules(t *testing.T) {
	t.Run("rejects short secrets and plaintext db", func(t *testing.T) {
		env := baseEnv()
		env["APP_ENV"] = "production"
		env["DB_SSLMODE"] = "disable"
		setEnv(t, env)

		_, err := Load()
		if err == nil {
			t.Fatal("Load() = nil error, want production validation failures")
		}
		for _, want := range []string{"JWT_ACCESS_SECRET", "JWT_REFRESH_SECRET", "DB_SSLMODE"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error missing %q; got:\n%v", want, err)
			}
		}
	})

	t.Run("accepts strong secrets and tls", func(t *testing.T) {
		env := baseEnv()
		env["APP_ENV"] = "production"
		env["DB_SSLMODE"] = "require"
		env["JWT_ACCESS_SECRET"] = strings.Repeat("a", minSecretLength)
		env["JWT_REFRESH_SECRET"] = strings.Repeat("b", minSecretLength)
		setEnv(t, env)

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned unexpected error: %v", err)
		}
		if !cfg.App.Env.IsProduction() {
			t.Error("App.Env.IsProduction() = false, want true")
		}
	})

	t.Run("development tolerates weak secrets", func(t *testing.T) {
		// The same short secrets that fail in production must pass locally,
		// otherwise local setup becomes needlessly painful.
		setEnv(t, baseEnv())

		if _, err := Load(); err != nil {
			t.Fatalf("Load() returned unexpected error in development: %v", err)
		}
	})
}

func TestDBConfig_DSN(t *testing.T) {
	db := DBConfig{
		Host:     "localhost",
		Port:     5432,
		User:     "postgres",
		Password: "postgres",
		Name:     "user_management",
		SSLMode:  "disable",
	}

	want := "postgres://postgres:postgres@localhost:5432/user_management?sslmode=disable"
	if got := db.DSN(); got != want {
		t.Errorf("DSN() = %q, want %q", got, want)
	}
}

func TestDBConfig_DSN_EscapesCredentials(t *testing.T) {
	// Generated passwords routinely contain characters that would otherwise
	// terminate the DSN early or be parsed as delimiters.
	db := DBConfig{
		Host:     "localhost",
		Port:     5432,
		User:     "user@corp",
		Password: "p@ss:w/rd?",
		Name:     "user_management",
		SSLMode:  "require",
	}

	got := db.DSN()
	if strings.Contains(got, "p@ss:w/rd?") {
		t.Errorf("DSN() = %q, want the password to be URL-encoded", got)
	}
	if !strings.Contains(got, "sslmode=require") {
		t.Errorf("DSN() = %q, want it to preserve sslmode", got)
	}
}

func TestHTTPConfig_Addr(t *testing.T) {
	if got := (HTTPConfig{Port: 8080}).Addr(); got != ":8080" {
		t.Errorf("Addr() = %q, want :8080", got)
	}
}

func TestRedisConfig_Addr(t *testing.T) {
	r := RedisConfig{Host: "cache.internal", Port: 6379}
	if got := r.Addr(); got != "cache.internal:6379" {
		t.Errorf("Addr() = %q, want cache.internal:6379", got)
	}
}
