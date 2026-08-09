package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func newToken(t *testing.T, expiresAt time.Time, revoked bool) *RefreshToken {
	t.Helper()
	return &RefreshToken{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		ExpiresAt: expiresAt,
		Revoked:   revoked,
		CreatedAt: time.Now().Add(-time.Hour),
	}
}

func TestRefreshToken_IsExpired(t *testing.T) {
	future := newToken(t, time.Now().Add(time.Hour), false)
	if future.IsExpired() {
		t.Error("IsExpired() = true for a token expiring in the future, want false")
	}

	past := newToken(t, time.Now().Add(-time.Hour), false)
	if !past.IsExpired() {
		t.Error("IsExpired() = false for a token that already expired, want true")
	}
}

func TestRefreshToken_IsValid(t *testing.T) {
	tests := []struct {
		name      string
		expiresAt time.Time
		revoked   bool
		want      bool
	}{
		{"active, not expired", time.Now().Add(time.Hour), false, true},
		{"active, expired", time.Now().Add(-time.Hour), false, false},
		{"revoked, not expired", time.Now().Add(time.Hour), true, false},
		{"revoked and expired", time.Now().Add(-time.Hour), true, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tok := newToken(t, tt.expiresAt, tt.revoked)
			if got := tok.IsValid(); got != tt.want {
				t.Errorf("IsValid() = %v, want %v", got, tt.want)
			}
		})
	}
}
