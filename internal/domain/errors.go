package domain

import "errors"

// Sentinel errors returned by domain ports (UserRepository, UserService,
// TokenRepository, AuthService implementations).
//
// These are compared with errors.Is, never with equality on error strings,
// and they never carry request-specific detail (no email, no ID) — that
// keeps them safe to return all the way up to an HTTP handler without a
// mapping layer accidentally leaking internal state into a response.
// internal/handler/http/errors.go is responsible for translating each of
// these into the appropriate HTTP status code and a client-facing message.
var (
	// ErrUserNotFound is returned when a lookup by ID or email matches no
	// user, or matches a soft-deleted one (soft-deleted users are treated
	// as not found by every read path except explicit admin tooling).
	ErrUserNotFound = errors.New("user not found")

	// ErrEmailTaken is returned on registration, or on a profile update
	// that changes the email, when another user already holds that email.
	ErrEmailTaken = errors.New("email already registered")

	// ErrInvalidCredentials is returned by login and by change-password
	// when the supplied password does not match. It is deliberately the
	// same error for "no such user" and "wrong password" — returning a
	// different error for each would let a caller enumerate valid emails.
	ErrInvalidCredentials = errors.New("invalid email or password")

	// ErrInactiveUser is returned when a soft-deleted or deactivated
	// account attempts to authenticate.
	ErrInactiveUser = errors.New("user account is inactive")

	// ErrTokenNotFound is returned when a refresh token is not present in
	// the token store — either it never existed, or it already expired and
	// was reaped.
	ErrTokenNotFound = errors.New("refresh token not found")

	// ErrTokenExpired is returned when a refresh token exists but its
	// expiry has passed. Kept distinct from ErrTokenNotFound so callers
	// (and logs) can tell "replay of an old token" apart from "token store
	// miss."
	ErrTokenExpired = errors.New("refresh token expired")

	// ErrTokenRevoked is returned when a refresh token was explicitly
	// revoked (logout, rotation, or a security action) before it expired.
	ErrTokenRevoked = errors.New("refresh token revoked")
)
