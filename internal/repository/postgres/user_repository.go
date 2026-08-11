package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kumarpramodlohar/user-management-service/internal/domain"
)

// pgUniqueViolation is the PostgreSQL error code for a unique-constraint
// violation (23505), used to translate a driver-level error into
// domain.ErrEmailTaken. See:
// https://www.postgresql.org/docs/current/errcodes-appendix.html
const pgUniqueViolation = "23505"

// defaultListLimit and maxListLimit bound UserRepository.List when the
// caller passes an unset or excessive limit. Real validation belongs at the
// handler/service boundary (F7) — these exist purely as a safety net so a
// programming error one layer up cannot turn into an unbounded table scan.
const (
	defaultListLimit = 20
	maxListLimit     = 100
)

// UserRepository implements domain.UserRepository against PostgreSQL.
type UserRepository struct {
	db *DB
}

// NewUserRepository constructs a UserRepository. db must be non-nil and
// already connected (see New in db.go).
func NewUserRepository(db *DB) *UserRepository {
	return &UserRepository{db: db}
}

// Compile-time assertion that UserRepository satisfies the port it exists
// to implement. This fails the build the moment the two drift apart,
// rather than failing only when internal/app tries to wire them together.
var _ domain.UserRepository = (*UserRepository)(nil)

// isUniqueViolation reports whether err is a PostgreSQL unique-constraint
// violation, regardless of which constraint or index triggered it. Today
// there is exactly one unique index on this table (users_email_active_idx),
// so any violation here means "email already taken" — if a second unique
// constraint is ever added, this helper would need to inspect pgErr.
// ConstraintName to disambiguate.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation
}

// normalizeEmail applies the same normalization the migration's partial
// index uses (LOWER(email)), so a lookup and the row it should match are
// never out of sync due to casing or incidental whitespace.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (r *UserRepository) Create(ctx context.Context, u *domain.User) error {
	// A zero ID/CreatedAt means the caller (service.UserService, in F6)
	// left entity construction to us. Both are defensive defaults, not the
	// primary contract — service code is expected to set these itself.
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	u.UpdatedAt = now

	m := fromDomain(u)
	m.Email = normalizeEmail(m.Email)

	const query = `
		INSERT INTO users (id, email, password_hash, first_name, last_name, role, is_active, created_at, updated_at)
		VALUES (:id, :email, :password_hash, :first_name, :last_name, :role, :is_active, :created_at, :updated_at)`

	if _, err := r.db.NamedExecContext(ctx, query, m); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrEmailTaken
		}
		return fmt.Errorf("postgres: create user: %w", err)
	}

	u.Email = m.Email
	return nil
}

func (r *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	const query = `
		SELECT id, email, password_hash, first_name, last_name, role, is_active, created_at, updated_at
		FROM users
		WHERE id = $1 AND is_active = true`

	var m userModel
	if err := r.db.GetContext(ctx, &m, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("postgres: get user by id: %w", err)
	}
	return m.toDomain(), nil
}

func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	const query = `
		SELECT id, email, password_hash, first_name, last_name, role, is_active, created_at, updated_at
		FROM users
		WHERE LOWER(email) = $1 AND is_active = true`

	var m userModel
	if err := r.db.GetContext(ctx, &m, query, normalizeEmail(email)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("postgres: get user by email: %w", err)
	}
	return m.toDomain(), nil
}

func (r *UserRepository) Update(ctx context.Context, u *domain.User) error {
	now := time.Now().UTC()
	u.UpdatedAt = now

	m := fromDomain(u)
	m.Email = normalizeEmail(m.Email)

	const query = `
		UPDATE users
		SET email = :email,
		    password_hash = :password_hash,
		    first_name = :first_name,
		    last_name = :last_name,
		    role = :role,
		    is_active = :is_active,
		    updated_at = :updated_at
		WHERE id = :id`

	result, err := r.db.NamedExecContext(ctx, query, m)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.ErrEmailTaken
		}
		return fmt.Errorf("postgres: update user: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("postgres: update user: rows affected: %w", err)
	}
	if rows == 0 {
		return domain.ErrUserNotFound
	}

	u.Email = m.Email
	return nil
}

func (r *UserRepository) SoftDelete(ctx context.Context, id uuid.UUID) error {
	const query = `
		UPDATE users
		SET is_active = false, updated_at = now()
		WHERE id = $1 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("postgres: soft delete user: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("postgres: soft delete user: rows affected: %w", err)
	}
	// Zero rows affected means either the ID doesn't exist, or it was
	// already inactive — both are indistinguishable from "not found" from
	// the caller's point of view, and both should return the same error.
	if rows == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

func (r *UserRepository) List(ctx context.Context, params domain.ListUsersParams) (*domain.ListUsersResult, error) {
	limit := params.Limit
	switch {
	case limit <= 0:
		limit = defaultListLimit
	case limit > maxListLimit:
		limit = maxListLimit
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}

	// Two round trips (count, then page) rather than a single query with a
	// COUNT(*) OVER() window function: the window-function version returns
	// zero rows — and therefore no count at all — when the requested page
	// is past the end of the result set, which would make "page 5 of an
	// empty table" indistinguishable from "page 5 of a 200-row table with
	// nothing left." Correctness here matters more than saving one query.
	var total int
	if err := r.db.GetContext(ctx, &total, `SELECT count(*) FROM users WHERE is_active = true`); err != nil {
		return nil, fmt.Errorf("postgres: count users: %w", err)
	}

	result := &domain.ListUsersResult{Users: []*domain.User{}, Total: total}
	if total == 0 {
		return result, nil
	}

	const query = `
		SELECT id, email, password_hash, first_name, last_name, role, is_active, created_at, updated_at
		FROM users
		WHERE is_active = true
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2`

	var models []userModel
	if err := r.db.SelectContext(ctx, &models, query, limit, offset); err != nil {
		return nil, fmt.Errorf("postgres: list users: %w", err)
	}

	for i := range models {
		result.Users = append(result.Users, models[i].toDomain())
	}
	return result, nil
}
