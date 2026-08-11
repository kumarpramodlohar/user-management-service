// Package redis is the Redis secondary adapter: a read-through cache
// decorator over domain.UserRepository (cached_user_repository.go) and the
// refresh-token store implementing domain.TokenRepository (token_store.go).
//
// Nothing outside this package should import go-redis directly — service
// and handler code depends only on the domain interfaces this package
// implements.
//
// The import below is aliased to goredis specifically because this
// package's own name is also "redis" — Go allows the collision (an
// unqualified name inside a package never needs its own package's
// qualifier), but leaving the import unaliased would make every call site
// read "redis.NewClient" with no visual cue about which "redis" is meant.
package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Options configures the Redis client.
//
// Like postgres.Options, this is a plain struct of scalar values rather
// than config.RedisConfig: this package should not depend on
// internal/config, which is an application-wiring concern. internal/app
// (F9) is the only place that reads config.RedisConfig and translates it
// into this.
type Options struct {
	Addr        string
	Password    string
	DB          int
	PoolSize    int
	DialTimeout time.Duration
}

// Client wraps *goredis.Client so this package can attach its own behavior
// (HealthCheck) without extending go-redis's own type.
type Client struct {
	*goredis.Client
}

// New connects to Redis and verifies connectivity via PING before
// returning, so a misconfigured address or unreachable instance fails at
// startup rather than on the first cache read.
func New(ctx context.Context, opts Options) (*Client, error) {
	dialTimeout := opts.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = 5 * time.Second
	}

	rdb := goredis.NewClient(&goredis.Options{
		Addr:        opts.Addr,
		Password:    opts.Password,
		DB:          opts.DB,
		PoolSize:    opts.PoolSize,
		DialTimeout: dialTimeout,
	})

	pingCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("redis: ping: %w", err)
	}

	return &Client{Client: rdb}, nil
}

// HealthCheck reports whether Redis is reachable. Bounded so GET /healthz
// (F8) cannot hang on a degraded network.
func (c *Client) HealthCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return c.Ping(ctx).Err()
}
