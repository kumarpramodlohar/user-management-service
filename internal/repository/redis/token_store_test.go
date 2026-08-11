package redis

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/pramodlohar/user-management-service/internal/domain"
)

// newTestTokenStore mirrors newTestCache in cached_user_repository_test.go
// but also hands back the *miniredis.Miniredis, since several tests here
// need to inspect key-level TTLs directly rather than only observing
// TokenStore's return values.
func newTestTokenStore(t *testing.T) (*TokenStore, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewTokenStore(&Client{Client: rdb}), mr
}

func sampleToken(userID uuid.UUID, ttl time.Duration) *domain.RefreshToken {
	return &domain.RefreshToken{
		ID:        uuid.New(),
		UserID:    userID,
		ExpiresAt: time.Now().Add(ttl),
		Revoked:   false,
		CreatedAt: time.Now(),
	}
}

func mustSaveToken(t *testing.T, store *TokenStore, tok *domain.RefreshToken) {
	t.Helper()
	if err := store.Save(context.Background(), tok); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
}

// ---------------------------------------------------------------- //
// Save / Get                                                          //
// ---------------------------------------------------------------- //

func TestTokenStore_SaveAndGet(t *testing.T) {
	store, _ := newTestTokenStore(t)
	userID := uuid.New()
	tok := sampleToken(userID, time.Hour)
	mustSaveToken(t, store, tok)

	got, err := store.Get(context.Background(), tok.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.ID != tok.ID || got.UserID != tok.UserID {
		t.Errorf("Get() = %+v, want ID/UserID matching %+v", got, tok)
	}
	if got.Revoked {
		t.Error("Get() Revoked = true, want false for a freshly saved token")
	}
}

func TestTokenStore_Get_NotFound(t *testing.T) {
	store, _ := newTestTokenStore(t)

	_, err := store.Get(context.Background(), uuid.New())
	if !errors.Is(err, domain.ErrTokenNotFound) {
		t.Fatalf("Get() error = %v, want domain.ErrTokenNotFound", err)
	}
}

func TestTokenStore_Save_RejectsAlreadyExpiredToken(t *testing.T) {
	store, _ := newTestTokenStore(t)
	tok := sampleToken(uuid.New(), -time.Hour) // ExpiresAt already in the past

	if err := store.Save(context.Background(), tok); err == nil {
		t.Fatal("Save() error = nil, want an error for an already-expired token")
	}

	// Confirm it truly never reached Redis, not just that Save reported an
	// error while still writing something.
	if _, err := store.Get(context.Background(), tok.ID); !errors.Is(err, domain.ErrTokenNotFound) {
		t.Errorf("Get() after rejected Save error = %v, want domain.ErrTokenNotFound", err)
	}
}

func TestTokenStore_TTLMatchesExpiry(t *testing.T) {
	store, mr := newTestTokenStore(t)
	tok := sampleToken(uuid.New(), time.Hour)
	mustSaveToken(t, store, tok)

	ttl := mr.TTL(refreshTokenKey(tok.ID))
	if ttl <= 0 || ttl > time.Hour {
		t.Errorf("stored key TTL = %s, want (0, 1h]", ttl)
	}
}

// ---------------------------------------------------------------- //
// Revoke                                                              //
// ---------------------------------------------------------------- //

func TestTokenStore_Revoke_MarksRevokedAndPreservesOtherFields(t *testing.T) {
	store, _ := newTestTokenStore(t)
	userID := uuid.New()
	tok := sampleToken(userID, time.Hour)
	mustSaveToken(t, store, tok)

	if err := store.Revoke(context.Background(), tok.ID); err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}

	got, err := store.Get(context.Background(), tok.ID)
	if err != nil {
		t.Fatalf("Get() after revoke error = %v", err)
	}
	if !got.Revoked {
		t.Error("Revoked = false after Revoke(), want true")
	}
	if got.UserID != userID {
		t.Errorf("UserID = %v, want %v (Revoke must not corrupt other fields)", got.UserID, userID)
	}
}

func TestTokenStore_Revoke_NonexistentTokenIsNoop(t *testing.T) {
	store, _ := newTestTokenStore(t)

	if err := store.Revoke(context.Background(), uuid.New()); err != nil {
		t.Fatalf("Revoke(unknown id) error = %v, want nil (idempotent)", err)
	}
}

func TestTokenStore_Revoke_AlreadyRevokedIsNoop(t *testing.T) {
	store, _ := newTestTokenStore(t)
	tok := sampleToken(uuid.New(), time.Hour)
	mustSaveToken(t, store, tok)

	if err := store.Revoke(context.Background(), tok.ID); err != nil {
		t.Fatalf("first Revoke() error = %v", err)
	}
	if err := store.Revoke(context.Background(), tok.ID); err != nil {
		t.Fatalf("second Revoke() error = %v, want nil (idempotent)", err)
	}

	got, err := store.Get(context.Background(), tok.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !got.Revoked {
		t.Error("Revoked = false after two Revoke() calls, want true")
	}
}

// ---------------------------------------------------------------- //
// RevokeAllForUser                                                    //
// ---------------------------------------------------------------- //

func TestTokenStore_RevokeAllForUser(t *testing.T) {
	store, _ := newTestTokenStore(t)
	userA, userB := uuid.New(), uuid.New()

	a1 := sampleToken(userA, time.Hour)
	a2 := sampleToken(userA, time.Hour)
	b1 := sampleToken(userB, time.Hour)
	for _, tok := range []*domain.RefreshToken{a1, a2, b1} {
		mustSaveToken(t, store, tok)
	}

	if err := store.RevokeAllForUser(context.Background(), userA); err != nil {
		t.Fatalf("RevokeAllForUser() error = %v", err)
	}

	for _, id := range []uuid.UUID{a1.ID, a2.ID} {
		got, err := store.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("Get(%s) error = %v", id, err)
		}
		if !got.Revoked {
			t.Errorf("token %s Revoked = false, want true after RevokeAllForUser(userA)", id)
		}
	}

	gotB, err := store.Get(context.Background(), b1.ID)
	if err != nil {
		t.Fatalf("Get(userB's token) error = %v", err)
	}
	if gotB.Revoked {
		t.Error("userB's token was revoked by a RevokeAllForUser(userA) call — index is not scoped per user")
	}
}

func TestTokenStore_RevokeAllForUser_NoTokensIsNoop(t *testing.T) {
	store, _ := newTestTokenStore(t)

	if err := store.RevokeAllForUser(context.Background(), uuid.New()); err != nil {
		t.Fatalf("RevokeAllForUser(user with no tokens) error = %v, want nil", err)
	}
}
