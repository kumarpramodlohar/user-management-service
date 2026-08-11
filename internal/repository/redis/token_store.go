package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/pramodlohar/user-management-service/internal/domain"
)

const (
	refreshTokenKeyPrefix = "refresh_token:"          // refresh_token:{id} -> JSON domain.RefreshToken
	userTokensKeyPrefix   = "refresh_tokens_by_user:" // refresh_tokens_by_user:{userID} -> Redis SET of token IDs
)

func refreshTokenKey(id uuid.UUID) string   { return refreshTokenKeyPrefix + id.String() }
func userTokensKey(userID uuid.UUID) string { return userTokensKeyPrefix + userID.String() }

// TokenStore implements domain.TokenRepository against Redis.
//
// domain.TokenRepository.Get takes only a token ID — the client never
// presents its own user ID alongside a refresh token — so the primary key
// is refresh_token:{id} alone, letting Get do a single direct lookup.
// RevokeAllForUser then needs the reverse direction (all token IDs for a
// user), which a single-key-per-token scheme can't answer without a scan;
// userTokensKey maintains that as an explicit Redis SET, updated on every
// Save and Revoke.
type TokenStore struct {
	client *Client
}

// NewTokenStore constructs a TokenStore. client must be non-nil and
// already connected.
func NewTokenStore(client *Client) *TokenStore {
	return &TokenStore{client: client}
}

var _ domain.TokenRepository = (*TokenStore)(nil)

func (s *TokenStore) Save(ctx context.Context, token *domain.RefreshToken) error {
	ttl := time.Until(token.ExpiresAt)
	if ttl <= 0 {
		return fmt.Errorf("redis: save refresh token: already expired (expires_at=%s)", token.ExpiresAt)
	}

	data, err := json.Marshal(token)
	if err != nil {
		return fmt.Errorf("redis: save refresh token: marshal: %w", err)
	}

	// Every token issued for a given service configuration shares the same
	// RefreshTTL (config.JWTConfig.RefreshTTL), so a token created *now*
	// always has the longest remaining TTL of any token currently in this
	// user's set — earlier tokens were created earlier and are that much
	// closer to their own expiry. Re-Expiring the index to match the new
	// token's TTL on every Save therefore never cuts an existing member's
	// window short; it only ever extends or matches it. If tokens were
	// ever issued with per-call custom TTLs, this invariant would need
	// revisiting.
	pipe := s.client.TxPipeline()
	pipe.Set(ctx, refreshTokenKey(token.ID), data, ttl)
	pipe.SAdd(ctx, userTokensKey(token.UserID), token.ID.String())
	pipe.Expire(ctx, userTokensKey(token.UserID), ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis: save refresh token: %w", err)
	}
	return nil
}

func (s *TokenStore) Get(ctx context.Context, id uuid.UUID) (*domain.RefreshToken, error) {
	data, err := s.client.Get(ctx, refreshTokenKey(id)).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, domain.ErrTokenNotFound
		}
		return nil, fmt.Errorf("redis: get refresh token: %w", err)
	}

	var token domain.RefreshToken
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, fmt.Errorf("redis: get refresh token: unmarshal: %w", err)
	}
	return &token, nil
}

// Revoke marks the token revoked in place, preserving its remaining TTL
// (a revoked token still self-expires at its original ExpiresAt rather
// than lingering forever). Per the domain.TokenRepository contract, this
// is idempotent: revoking an already-revoked or already-gone token is not
// an error, because the caller's desired end state — "this token cannot be
// used" — already holds either way.
func (s *TokenStore) Revoke(ctx context.Context, id uuid.UUID) error {
	key := refreshTokenKey(id)

	data, err := s.client.Get(ctx, key).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil
		}
		return fmt.Errorf("redis: revoke refresh token: %w", err)
	}

	var token domain.RefreshToken
	if err := json.Unmarshal(data, &token); err != nil {
		return fmt.Errorf("redis: revoke refresh token: unmarshal: %w", err)
	}
	if token.Revoked {
		return nil
	}
	token.Revoked = true

	// Preserve the remaining TTL rather than resetting it — a revoked
	// token must not outlive the expiry it was originally issued with.
	ttl := s.client.TTL(ctx, key).Val()
	if ttl <= 0 {
		// Expired between the GET above and here (or, defensively, had no
		// TTL at all). Either way, do not resurrect it with a fresh one.
		return nil
	}

	updated, err := json.Marshal(&token)
	if err != nil {
		return fmt.Errorf("redis: revoke refresh token: marshal: %w", err)
	}
	if err := s.client.Set(ctx, key, updated, ttl).Err(); err != nil {
		return fmt.Errorf("redis: revoke refresh token: %w", err)
	}

	// Best-effort: removing this ID from the user's index is a courtesy
	// that keeps RevokeAllForUser fast, not a correctness requirement. If
	// this SREM fails or is skipped, the stale ID simply gets visited (and
	// no-oped, since Revoked is already true) the next time
	// RevokeAllForUser runs.
	_ = s.client.SRem(ctx, userTokensKey(token.UserID), id.String()).Err()
	return nil
}

func (s *TokenStore) RevokeAllForUser(ctx context.Context, userID uuid.UUID) error {
	key := userTokensKey(userID)

	ids, err := s.client.SMembers(ctx, key).Result()
	if err != nil {
		return fmt.Errorf("redis: revoke all tokens for user: %w", err)
	}

	for _, idStr := range ids {
		id, err := uuid.Parse(idStr)
		if err != nil {
			// A corrupt index entry must not abort revoking every other
			// valid token for this user.
			continue
		}
		if err := s.Revoke(ctx, id); err != nil {
			return fmt.Errorf("redis: revoke all tokens for user: revoke %s: %w", id, err)
		}
	}

	if err := s.client.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("redis: revoke all tokens for user: %w", err)
	}
	return nil
}
