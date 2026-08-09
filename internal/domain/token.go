package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// RefreshToken represents a server-side record of an issued refresh token.
//
// Per ADR-007 (docs/DECISIONS.md), the access token is a stateless JWT that
// is never persisted; only the refresh token is tracked, which is what
// makes logout and revocation possible without a DB/Redis hit on every
// authenticated request. ID doubles as the token's jti (JWT ID) claim and as
// the opaque value handed to the client — there is no separate "token
// string" field, because the ID *is* the token.
type RefreshToken struct {
	ID        uuid.UUID // jti; also the value the client presents to /auth/refresh
	UserID    uuid.UUID
	ExpiresAt time.Time
	Revoked   bool
	CreatedAt time.Time
}

// IsExpired reports whether the token's expiry has passed.
func (t *RefreshToken) IsExpired() bool {
	return time.Now().After(t.ExpiresAt)
}

// IsValid reports whether the token may still be used to obtain a new
// access token: neither revoked nor expired.
func (t *RefreshToken) IsValid() bool {
	return !t.Revoked && !t.IsExpired()
}

// TokenPair is what a successful login, refresh, or (implicitly) the token
// half of registration returns to the client.
type TokenPair struct {
	AccessToken      string
	RefreshToken     string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
}

// ---------------------------------------------------------------- //
// TokenRepository — driven port, implemented in internal/repository/redis. //
// ---------------------------------------------------------------- //

// TokenRepository is the persistence port for refresh tokens. The intended
// implementation is Redis, with a TTL matching ExpiresAt so expired tokens
// are reaped automatically rather than accumulating — but service.AuthService
// depends only on this interface, so the storage choice is not visible above
// this boundary.
type TokenRepository interface {
	// Save persists a new refresh token record.
	Save(ctx context.Context, token *RefreshToken) error

	// Get returns the refresh token with the given ID. Returns
	// ErrTokenNotFound if it does not exist (never issued, already expired
	// and reaped, or already deleted by Revoke).
	Get(ctx context.Context, id uuid.UUID) (*RefreshToken, error)

	// Revoke invalidates a single refresh token, used on logout and on
	// rotation (the old token is revoked the moment a new one is issued).
	// Revoking an already-revoked or nonexistent token is not an error —
	// the end state the caller wants is already true.
	Revoke(ctx context.Context, id uuid.UUID) error

	// RevokeAllForUser invalidates every refresh token belonging to a user,
	// used for "log out of all devices" and forced-invalidation on a
	// password change or security event.
	RevokeAllForUser(ctx context.Context, userID uuid.UUID) error
}

// ---------------------------------------------------------------- //
// AuthService — driving port, implemented in internal/service and         //
// consumed by internal/handler/http.                                      //
// ---------------------------------------------------------------- //

// AuthService is the use-case port for authentication: exchanging
// credentials for tokens, rotating a refresh token for a fresh pair, and
// revoking a session. It depends on UserRepository (to verify credentials)
// and TokenRepository (to track refresh tokens) — never on pkg/jwtutil's
// concrete signing details beyond calling it, and never on Gin.
type AuthService interface {
	// Login verifies email/password and, on success, issues a new
	// TokenPair. Returns ErrInvalidCredentials if the email is unknown or
	// the password does not match, and ErrInactiveUser if the account is
	// deactivated. Both invalid-password and unknown-email cases return the
	// same ErrInvalidCredentials, deliberately, to avoid letting a caller
	// enumerate registered emails through the error alone.
	Login(ctx context.Context, email, password string) (*TokenPair, error)

	// Refresh exchanges a valid refresh token for a new TokenPair. The
	// presented refresh token is revoked as part of a successful call
	// (rotation) so it cannot be replayed. Returns ErrTokenNotFound,
	// ErrTokenExpired, or ErrTokenRevoked as appropriate.
	Refresh(ctx context.Context, refreshToken string) (*TokenPair, error)

	// Logout revokes the given refresh token. Idempotent: logging out
	// twice, or logging out a token that already expired, is not an error.
	Logout(ctx context.Context, refreshToken string) error
}
