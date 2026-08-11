package redis

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/pramodlohar/user-management-service/internal/domain"
	"github.com/pramodlohar/user-management-service/pkg/logger"
)

const (
	defaultUserCacheTTL = 5 * time.Minute
	userIDKeyPrefix     = "user:id:"
	userEmailKeyPrefix  = "user:email:"
)

// CachedUserRepository decorates a domain.UserRepository with a Redis
// read-through cache, and itself implements domain.UserRepository. That is
// the whole point: service.UserService is constructed with this type
// wrapping the real postgres.UserRepository, and never knows caching
// exists — see the "caching is a decorator" rule in docs/ARCHITECTURE.md.
//
// Cached entries store the full domain.User, including PasswordHash. That
// is deliberate, not an oversight: this same UserRepository interface
// serves both profile-lookup callers (service.UserService) and
// credential-verification callers (service.AuthService, added in F6) via
// the same GetByEmail method — stripping the hash here would silently
// break login the moment it read from a warm cache. Redis is treated as
// living under the same trust boundary as PostgreSQL (internal network,
// not internet-facing), and the short default TTL bounds how long a stale
// or, in the worst case, compromised entry could matter.
type CachedUserRepository struct {
	next  domain.UserRepository
	cache *Client
	ttl   time.Duration
}

// NewCachedUserRepository wraps next with a Redis cache. ttl <= 0 falls
// back to a 5-minute default.
func NewCachedUserRepository(next domain.UserRepository, cache *Client, ttl time.Duration) *CachedUserRepository {
	if ttl <= 0 {
		ttl = defaultUserCacheTTL
	}
	return &CachedUserRepository{next: next, cache: cache, ttl: ttl}
}

var _ domain.UserRepository = (*CachedUserRepository)(nil)

func userIDKey(id uuid.UUID) string    { return userIDKeyPrefix + id.String() }
func userEmailKey(email string) string { return userEmailKeyPrefix + email }

// normalizeEmail mirrors postgres.normalizeEmail. It is duplicated here
// rather than imported from that package on purpose: repository/postgres
// and repository/redis are sibling adapters and should not depend on each
// other. Promote this into a shared pkg/ only if a third caller ever needs
// it — two call sites doing the same two-line transform is cheaper than
// the coupling.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// Create passes straight through. Nothing is cached yet for a brand-new
// user, and priming the cache here would be speculating about whether the
// very next read even is for this user.
func (r *CachedUserRepository) Create(ctx context.Context, u *domain.User) error {
	return r.next.Create(ctx, u)
}

func (r *CachedUserRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if u, ok := r.getCachedUser(ctx, userIDKey(id)); ok {
		return u, nil
	}

	u, err := r.next.GetByID(ctx, id)
	if err != nil {
		// Includes domain.ErrUserNotFound. Not-found results are never
		// cached — see the package-level reasoning: caching a negative
		// result would make a user invisible to reads for up to a full TTL
		// immediately after their account is created.
		return nil, err
	}

	r.store(ctx, u)
	return u, nil
}

func (r *CachedUserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	normalized := normalizeEmail(email)

	// The email index stores only an ID; resolving through the same
	// user:id: entry GetByID uses is what lets invalidate (below) touch a
	// single key instead of two.
	if idStr, ok := r.getCachedString(ctx, userEmailKey(normalized)); ok {
		if id, err := uuid.Parse(idStr); err == nil {
			if u, ok := r.getCachedUser(ctx, userIDKey(id)); ok {
				return u, nil
			}
		}
	}

	u, err := r.next.GetByEmail(ctx, email)
	if err != nil {
		return nil, err
	}

	r.store(ctx, u)
	return u, nil
}

func (r *CachedUserRepository) Update(ctx context.Context, u *domain.User) error {
	if err := r.next.Update(ctx, u); err != nil {
		return err
	}
	r.invalidate(ctx, u.ID)
	return nil
}

func (r *CachedUserRepository) SoftDelete(ctx context.Context, id uuid.UUID) error {
	if err := r.next.SoftDelete(ctx, id); err != nil {
		return err
	}
	r.invalidate(ctx, id)
	return nil
}

// List is never cached. Pagination would make the cache key depend on
// offset/limit, and any write anywhere would need to invalidate every page
// — meaningfully more complexity than the read-heavy, single-record
// lookups above justify. See docs/ARCHITECTURE.md.
func (r *CachedUserRepository) List(ctx context.Context, params domain.ListUsersParams) (*domain.ListUsersResult, error) {
	return r.next.List(ctx, params)
}

// ---------------------------------------------------------------- //
// cache plumbing                                                     //
// ---------------------------------------------------------------- //

// store writes u under its ID key and its email index key. Cache-write
// failures are logged, never returned: the caller already has a correct
// result from the wrapped repository, and a failure to cache it must not
// turn an otherwise-successful read into a failed one.
func (r *CachedUserRepository) store(ctx context.Context, u *domain.User) {
	log := logger.FromContext(ctx)

	data, err := json.Marshal(u)
	if err != nil {
		log.Warn("redis: marshal user for cache", "error", err)
		return
	}

	if err := r.cache.Set(ctx, userIDKey(u.ID), data, r.ttl).Err(); err != nil {
		log.Warn("redis: cache user by id", "error", err)
	}
	if err := r.cache.Set(ctx, userEmailKey(u.Email), u.ID.String(), r.ttl).Err(); err != nil {
		log.Warn("redis: cache user by email", "error", err)
	}
}

// invalidate removes the ID-keyed cache entry for id.
//
// It deliberately does not also delete the email index key. If an update
// changed the user's email, the old email key still points at this ID —
// but since this method just deleted that ID's cached object, a lookup by
// the old email will miss on the ID key and fall through to the wrapped
// repository, which correctly returns ErrUserNotFound for an email that is
// no longer current (the partial unique index in migration 000001 only
// matches the *current* email). The stale index entry is harmless and
// expires on its own TTL; it costs one extra round trip to the database
// for anyone still querying by a superseded email, bounded by the same TTL
// as everything else in this cache.
func (r *CachedUserRepository) invalidate(ctx context.Context, id uuid.UUID) {
	if err := r.cache.Del(ctx, userIDKey(id)).Err(); err != nil {
		logger.FromContext(ctx).Warn("redis: invalidate cached user", "error", err)
	}
}

// getCachedUser reads and unmarshals a cached domain.User. A miss, a
// connection error, and a corrupt entry are all treated identically: fall
// through to the wrapped repository. That fail-open behavior is exactly
// what "Redis failures degrade gracefully" means in docs/ARCHITECTURE.md —
// this decorator never turns a Redis outage into a request failure.
func (r *CachedUserRepository) getCachedUser(ctx context.Context, key string) (*domain.User, bool) {
	data, err := r.cache.Get(ctx, key).Bytes()
	if err != nil {
		if !errors.Is(err, goredis.Nil) {
			logger.FromContext(ctx).Warn("redis: get cached user", "error", err)
		}
		return nil, false
	}

	var u domain.User
	if err := json.Unmarshal(data, &u); err != nil {
		logger.FromContext(ctx).Warn("redis: unmarshal cached user", "error", err)
		return nil, false
	}
	return &u, true
}

func (r *CachedUserRepository) getCachedString(ctx context.Context, key string) (string, bool) {
	val, err := r.cache.Get(ctx, key).Result()
	if err != nil {
		if !errors.Is(err, goredis.Nil) {
			logger.FromContext(ctx).Warn("redis: get cached value", "error", err)
		}
		return "", false
	}
	return val, true
}
