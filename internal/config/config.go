// Package config loads and validates application configuration from the
// environment. It is the only place in the codebase that reads os.Getenv,
// so every other package receives already-validated, strongly-typed values.
//
// Loading is fail-fast: Load reports *all* configuration problems at once
// rather than stopping at the first, so a misconfigured deployment surfaces
// every issue in a single startup log line instead of one per restart.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment identifies which deployment the service is running in.
type Environment string

const (
	EnvDevelopment Environment = "development"
	EnvStaging     Environment = "staging"
	EnvProduction  Environment = "production"
)

// IsProduction reports whether the service is running in production, which
// callers use to decide on stricter defaults (JSON logs, no stack traces in
// responses, TLS required, and so on).
func (e Environment) IsProduction() bool { return e == EnvProduction }

// IsDevelopment reports whether the service is running locally.
func (e Environment) IsDevelopment() bool { return e == EnvDevelopment }

// Config is the fully-resolved application configuration.
type Config struct {
	App   AppConfig
	HTTP  HTTPConfig
	DB    DBConfig
	Redis RedisConfig
	JWT   JWTConfig
}

// AppConfig holds process-level settings.
type AppConfig struct {
	Env      Environment
	Name     string
	LogLevel string
}

// HTTPConfig holds the HTTP server settings.
type HTTPConfig struct {
	Port            int
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

// Addr returns the listen address for the HTTP server.
func (h HTTPConfig) Addr() string { return fmt.Sprintf(":%d", h.Port) }

// DBConfig holds PostgreSQL connection settings.
type DBConfig struct {
	Host            string
	Port            int
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// DSN builds a PostgreSQL connection string. The password is URL-encoded so
// that special characters in generated credentials do not corrupt the DSN.
func (d DBConfig) DSN() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=%s",
		url.QueryEscape(d.User),
		url.QueryEscape(d.Password),
		d.Host,
		d.Port,
		d.Name,
		d.SSLMode,
	)
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	Host     string
	Port     int
	Password string
	DB       int
	PoolSize int
}

// Addr returns the host:port Redis endpoint.
func (r RedisConfig) Addr() string { return fmt.Sprintf("%s:%d", r.Host, r.Port) }

// JWTConfig holds token signing settings.
type JWTConfig struct {
	AccessSecret  string
	RefreshSecret string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
	Issuer        string
}

// minSecretLength is the shortest signing secret accepted outside development.
// HS256 keys shorter than the 256-bit hash output weaken the signature, so
// 32 bytes is the floor.
const minSecretLength = 32

// validSSLModes are the sslmode values libpq accepts.
var validSSLModes = map[string]bool{
	"disable": true, "allow": true, "prefer": true,
	"require": true, "verify-ca": true, "verify-full": true,
}

var validLogLevels = map[string]bool{
	"debug": true, "info": true, "warn": true, "error": true,
}

// Load reads configuration from the environment, applies defaults, validates
// the result, and returns it. All validation failures are aggregated into a
// single error so that operators see every problem at once.
func Load() (*Config, error) {
	var errs []error
	collect := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}

	env := Environment(strings.ToLower(getString("APP_ENV", string(EnvDevelopment))))
	isProd := env.IsProduction()

	cfg := &Config{
		App: AppConfig{
			Env:      env,
			Name:     getString("APP_NAME", "user-management-service"),
			LogLevel: strings.ToLower(getString("LOG_LEVEL", "info")),
		},
	}

	// ---- HTTP ----
	port, err := getInt("HTTP_PORT", 8080)
	collect(err)
	readTimeout, err := getDuration("HTTP_READ_TIMEOUT", 10*time.Second)
	collect(err)
	writeTimeout, err := getDuration("HTTP_WRITE_TIMEOUT", 10*time.Second)
	collect(err)
	idleTimeout, err := getDuration("HTTP_IDLE_TIMEOUT", 60*time.Second)
	collect(err)
	shutdownTimeout, err := getDuration("HTTP_SHUTDOWN_TIMEOUT", 15*time.Second)
	collect(err)

	cfg.HTTP = HTTPConfig{
		Port:            port,
		ReadTimeout:     readTimeout,
		WriteTimeout:    writeTimeout,
		IdleTimeout:     idleTimeout,
		ShutdownTimeout: shutdownTimeout,
	}

	// ---- Database ----
	dbPort, err := getInt("DB_PORT", 5432)
	collect(err)
	maxOpen, err := getInt("DB_MAX_OPEN_CONNS", 25)
	collect(err)
	maxIdle, err := getInt("DB_MAX_IDLE_CONNS", 5)
	collect(err)
	connMaxLifetime, err := getDuration("DB_CONN_MAX_LIFETIME", 5*time.Minute)
	collect(err)
	dbUser, err := requireString("DB_USER")
	collect(err)
	dbPassword, err := requireString("DB_PASSWORD")
	collect(err)
	dbName, err := requireString("DB_NAME")
	collect(err)

	cfg.DB = DBConfig{
		Host:            getString("DB_HOST", "localhost"),
		Port:            dbPort,
		User:            dbUser,
		Password:        dbPassword,
		Name:            dbName,
		SSLMode:         getString("DB_SSLMODE", "disable"),
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    maxIdle,
		ConnMaxLifetime: connMaxLifetime,
	}

	// ---- Redis ----
	redisPort, err := getInt("REDIS_PORT", 6379)
	collect(err)
	redisDB, err := getInt("REDIS_DB", 0)
	collect(err)
	redisPoolSize, err := getInt("REDIS_POOL_SIZE", 10)
	collect(err)

	cfg.Redis = RedisConfig{
		Host:     getString("REDIS_HOST", "localhost"),
		Port:     redisPort,
		Password: os.Getenv("REDIS_PASSWORD"), // legitimately empty locally
		DB:       redisDB,
		PoolSize: redisPoolSize,
	}

	// ---- JWT ----
	accessSecret, err := requireString("JWT_ACCESS_SECRET")
	collect(err)
	refreshSecret, err := requireString("JWT_REFRESH_SECRET")
	collect(err)
	accessTTL, err := getDuration("JWT_ACCESS_TTL", 15*time.Minute)
	collect(err)
	refreshTTL, err := getDuration("JWT_REFRESH_TTL", 168*time.Hour)
	collect(err)

	cfg.JWT = JWTConfig{
		AccessSecret:  accessSecret,
		RefreshSecret: refreshSecret,
		AccessTTL:     accessTTL,
		RefreshTTL:    refreshTTL,
		Issuer:        getString("JWT_ISSUER", cfg.App.Name),
	}

	if err := cfg.validate(isProd); err != nil {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

// validate enforces cross-field and environment-specific rules that cannot be
// expressed while parsing individual variables.
func (c *Config) validate(isProd bool) error {
	var errs []error

	switch c.App.Env {
	case EnvDevelopment, EnvStaging, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf(
			"APP_ENV: %q is not one of development, staging, production", c.App.Env))
	}

	if !validLogLevels[c.App.LogLevel] {
		errs = append(errs, fmt.Errorf(
			"LOG_LEVEL: %q is not one of debug, info, warn, error", c.App.LogLevel))
	}

	if c.HTTP.Port < 1 || c.HTTP.Port > 65535 {
		errs = append(errs, fmt.Errorf("HTTP_PORT: %d is outside 1-65535", c.HTTP.Port))
	}

	if !validSSLModes[c.DB.SSLMode] {
		errs = append(errs, fmt.Errorf("DB_SSLMODE: %q is not a valid libpq sslmode", c.DB.SSLMode))
	}

	if c.DB.MaxOpenConns < 1 {
		errs = append(errs, fmt.Errorf("DB_MAX_OPEN_CONNS: must be at least 1, got %d", c.DB.MaxOpenConns))
	}

	// An idle pool larger than the open pool is always a misconfiguration:
	// the extra idle connections can never be established.
	if c.DB.MaxIdleConns > c.DB.MaxOpenConns {
		errs = append(errs, fmt.Errorf(
			"DB_MAX_IDLE_CONNS (%d) must not exceed DB_MAX_OPEN_CONNS (%d)",
			c.DB.MaxIdleConns, c.DB.MaxOpenConns))
	}

	if c.Redis.DB < 0 || c.Redis.DB > 15 {
		errs = append(errs, fmt.Errorf("REDIS_DB: %d is outside 0-15", c.Redis.DB))
	}

	if c.JWT.AccessTTL <= 0 {
		errs = append(errs, errors.New("JWT_ACCESS_TTL: must be greater than zero"))
	}
	if c.JWT.RefreshTTL <= 0 {
		errs = append(errs, errors.New("JWT_REFRESH_TTL: must be greater than zero"))
	}

	// A refresh token that expires before the access token it renews is
	// useless — the session would end at the access token's expiry anyway.
	if c.JWT.RefreshTTL <= c.JWT.AccessTTL {
		errs = append(errs, fmt.Errorf(
			"JWT_REFRESH_TTL (%s) must be longer than JWT_ACCESS_TTL (%s)",
			c.JWT.RefreshTTL, c.JWT.AccessTTL))
	}

	if c.JWT.AccessSecret != "" && c.JWT.AccessSecret == c.JWT.RefreshSecret {
		errs = append(errs, errors.New(
			"JWT_ACCESS_SECRET and JWT_REFRESH_SECRET must differ, otherwise a " +
				"refresh token is accepted wherever an access token is"))
	}

	// Production-only rules. Development keeps short secrets and plaintext
	// database connections workable so local setup stays frictionless.
	if isProd {
		if len(c.JWT.AccessSecret) < minSecretLength {
			errs = append(errs, fmt.Errorf(
				"JWT_ACCESS_SECRET: must be at least %d characters in production", minSecretLength))
		}
		if len(c.JWT.RefreshSecret) < minSecretLength {
			errs = append(errs, fmt.Errorf(
				"JWT_REFRESH_SECRET: must be at least %d characters in production", minSecretLength))
		}
		if c.DB.SSLMode == "disable" {
			errs = append(errs, errors.New(
				"DB_SSLMODE: must not be \"disable\" in production"))
		}
	}

	return errors.Join(errs...)
}

// ---------------------------------------------------------------- //
// env helpers                                                       //
// ---------------------------------------------------------------- //

// getString returns the trimmed value of key, or def when unset or blank.
func getString(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// requireString returns the trimmed value of key, or an error when missing.
func requireString(key string) (string, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return "", fmt.Errorf("%s: is required but not set", key)
	}
	return v, nil
}

// getInt parses key as an integer, falling back to def when unset.
func getInt(key string, def int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def, fmt.Errorf("%s: %q is not a valid integer", key, raw)
	}
	return v, nil
}

// getDuration parses key as a Go duration (for example "15m", "168h"),
// falling back to def when unset.
func getDuration(key string, def time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return def, fmt.Errorf("%s: %q is not a valid duration (want e.g. 30s, 15m, 168h)", key, raw)
	}
	return v, nil
}
