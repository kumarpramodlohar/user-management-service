package postgres

import (
	"time"

	"github.com/google/uuid"

	"github.com/kumarpramodlohar/user-management-service/internal/domain"
)

// userModel mirrors the users table column-for-column via `db` struct tags.
// It exists specifically so no persistence tag ever appears on domain.User —
// see ADR-004/ADR-006 rationale in docs/DECISIONS.md. toDomain/fromDomain
// are the only places a users-table row and a domain.User ever convert
// between each other.
type userModel struct {
	ID           uuid.UUID `db:"id"`
	Email        string    `db:"email"`
	PasswordHash string    `db:"password_hash"`
	FirstName    string    `db:"first_name"`
	LastName     string    `db:"last_name"`
	Role         string    `db:"role"`
	IsActive     bool      `db:"is_active"`
	CreatedAt    time.Time `db:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"`
}

// toDomain converts a persisted row into the domain entity.
func (m *userModel) toDomain() *domain.User {
	return &domain.User{
		ID:           m.ID,
		Email:        m.Email,
		PasswordHash: m.PasswordHash,
		FirstName:    m.FirstName,
		LastName:     m.LastName,
		Role:         domain.Role(m.Role),
		IsActive:     m.IsActive,
		CreatedAt:    m.CreatedAt,
	}
}

// fromDomain converts a domain entity into its persisted-row shape. Callers
// are expected to normalize fields that have storage-level rules (email
// lower-casing, in particular) themselves — this function only reshapes
// data, it does not apply business rules.
func fromDomain(u *domain.User) *userModel {
	return &userModel{
		ID:           u.ID,
		Email:        u.Email,
		PasswordHash: u.PasswordHash,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		Role:         string(u.Role),
		IsActive:     u.IsActive,
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    time.Now(),
	}
}
