package postgres

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/kumarpramodlohar/user-management-service/internal/domain"
)

// newMockRepo returns a UserRepository backed by go-sqlmock instead of a
// real database.
//
// The driver name passed to sqlx.NewDb is "postgres" — not the mock
// driver's own registered name. sqlx picks its placeholder-rebinding style
// (DOLLAR vs QUESTION vs ...) purely from this string; it never has to be a
// driver that's actually usable. "postgres" and "pgx" both resolve to
// DOLLAR-style ($1, $2, ...) in sqlx, so this exercises exactly the same
// rebinding path the real pgx-backed DB does in production.
//
// Every test's mock expectations are verified automatically on cleanup, so
// an unexpected or missing query fails the test even if nothing else does.
func newMockRepo(t *testing.T) (*UserRepository, sqlmock.Sqlmock) {
	t.Helper()

	mockDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet sqlmock expectations: %v", err)
		}
		_ = mockDB.Close()
	})

	sqlxDB := sqlx.NewDb(mockDB, "postgres")
	return NewUserRepository(&DB{DB: sqlxDB}), mock
}

func sampleUser() *domain.User {
	return &domain.User{
		ID:           uuid.New(),
		Email:        "Pramod@Example.com", // mixed case, deliberately: exercises normalization
		PasswordHash: "bcrypt-hash",
		FirstName:    "Pramod",
		LastName:     "Kumar",
		Role:         domain.RoleUser,
		IsActive:     true,
	}
}

var userColumns = []string{
	"id", "email", "password_hash", "first_name", "last_name",
	"role", "is_active", "created_at", "updated_at",
}

func addUserRow(rows *sqlmock.Rows, u *domain.User) *sqlmock.Rows {
	return rows.AddRow(
		u.ID, u.Email, u.PasswordHash, u.FirstName, u.LastName,
		string(u.Role), u.IsActive, u.CreatedAt, u.UpdatedAt,
	)
}

const selectUserColumnsSQL = "SELECT id, email, password_hash, first_name, last_name, role, is_active, created_at, updated_at"

// duplicateEmailErr simulates what pgx returns for a violation of
// users_email_active_idx.
func duplicateEmailErr() *pgconn.PgError {
	return &pgconn.PgError{
		Code:    pgUniqueViolation,
		Message: `duplicate key value violates unique constraint "users_email_active_idx"`,
	}
}

// ---------------------------------------------------------------- //
// Create                                                             //
// ---------------------------------------------------------------- //

func TestUserRepository_Create_Success(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO users")).
		WithArgs(
			u.ID, "pramod@example.com", u.PasswordHash, u.FirstName, u.LastName,
			string(u.Role), u.IsActive, sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if u.Email != "pramod@example.com" {
		t.Errorf("Create() left Email = %q, want it normalized to lowercase", u.Email)
	}
	if u.CreatedAt.IsZero() || u.UpdatedAt.IsZero() {
		t.Error("Create() did not populate CreatedAt/UpdatedAt")
	}
}

func TestUserRepository_Create_GeneratesIDWhenUnset(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()
	u.ID = uuid.Nil

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO users")).
		WithArgs(
			sqlmock.AnyArg(), "pramod@example.com", u.PasswordHash, u.FirstName, u.LastName,
			string(u.Role), u.IsActive, sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if u.ID == uuid.Nil {
		t.Error("Create() left ID as uuid.Nil, want a generated ID")
	}
}

func TestUserRepository_Create_DuplicateEmail(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO users")).
		WithArgs(
			u.ID, "pramod@example.com", u.PasswordHash, u.FirstName, u.LastName,
			string(u.Role), u.IsActive, sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnError(duplicateEmailErr())

	err := repo.Create(context.Background(), u)
	if !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("Create() error = %v, want domain.ErrEmailTaken", err)
	}
}

// ---------------------------------------------------------------- //
// GetByID                                                            //
// ---------------------------------------------------------------- //

func TestUserRepository_GetByID_Found(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()
	u.Email = normalizeEmail(u.Email)
	now := time.Now().UTC().Truncate(time.Microsecond)
	u.CreatedAt, u.UpdatedAt = now, now

	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs(u.ID).
		WillReturnRows(addUserRow(sqlmock.NewRows(userColumns), u))

	got, err := repo.GetByID(context.Background(), u.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.ID != u.ID || got.Email != u.Email {
		t.Errorf("GetByID() = %+v, want ID/Email matching %+v", got, u)
	}
}

func TestUserRepository_GetByID_NotFound(t *testing.T) {
	repo, mock := newMockRepo(t)
	id := uuid.New()

	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs(id).
		WillReturnRows(sqlmock.NewRows(userColumns)) // no rows

	_, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("GetByID() error = %v, want domain.ErrUserNotFound", err)
	}
}

// ---------------------------------------------------------------- //
// GetByEmail                                                         //
// ---------------------------------------------------------------- //

func TestUserRepository_GetByEmail_Found(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()
	u.Email = normalizeEmail(u.Email)
	now := time.Now().UTC().Truncate(time.Microsecond)
	u.CreatedAt, u.UpdatedAt = now, now

	// The caller passes a mixed-case email; the query must receive the
	// normalized (lowercase) form as its argument.
	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs("pramod@example.com").
		WillReturnRows(addUserRow(sqlmock.NewRows(userColumns), u))

	got, err := repo.GetByEmail(context.Background(), "Pramod@Example.com")
	if err != nil {
		t.Fatalf("GetByEmail() error = %v", err)
	}
	if got.Email != u.Email {
		t.Errorf("Email = %q, want %q", got.Email, u.Email)
	}
}

func TestUserRepository_GetByEmail_NotFound(t *testing.T) {
	repo, mock := newMockRepo(t)

	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs("missing@example.com").
		WillReturnRows(sqlmock.NewRows(userColumns))

	_, err := repo.GetByEmail(context.Background(), "missing@example.com")
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("GetByEmail() error = %v, want domain.ErrUserNotFound", err)
	}
}

// ---------------------------------------------------------------- //
// Update                                                              //
// ---------------------------------------------------------------- //

func TestUserRepository_Update_Success(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()

	mock.ExpectExec(regexp.QuoteMeta("UPDATE users")).
		WithArgs(
			"pramod@example.com", u.PasswordHash, u.FirstName, u.LastName,
			string(u.Role), u.IsActive, sqlmock.AnyArg(), u.ID,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := repo.Update(context.Background(), u); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
}

func TestUserRepository_Update_NotFound(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()

	mock.ExpectExec(regexp.QuoteMeta("UPDATE users")).
		WithArgs(
			"pramod@example.com", u.PasswordHash, u.FirstName, u.LastName,
			string(u.Role), u.IsActive, sqlmock.AnyArg(), u.ID,
		).
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := repo.Update(context.Background(), u)
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("Update() error = %v, want domain.ErrUserNotFound", err)
	}
}

func TestUserRepository_Update_DuplicateEmail(t *testing.T) {
	repo, mock := newMockRepo(t)
	u := sampleUser()

	mock.ExpectExec(regexp.QuoteMeta("UPDATE users")).
		WithArgs(
			"pramod@example.com", u.PasswordHash, u.FirstName, u.LastName,
			string(u.Role), u.IsActive, sqlmock.AnyArg(), u.ID,
		).
		WillReturnError(duplicateEmailErr())

	err := repo.Update(context.Background(), u)
	if !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("Update() error = %v, want domain.ErrEmailTaken", err)
	}
}

// ---------------------------------------------------------------- //
// SoftDelete                                                          //
// ---------------------------------------------------------------- //

func TestUserRepository_SoftDelete_Success(t *testing.T) {
	repo, mock := newMockRepo(t)
	id := uuid.New()

	mock.ExpectExec(regexp.QuoteMeta("UPDATE users")).
		WithArgs(id).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := repo.SoftDelete(context.Background(), id); err != nil {
		t.Fatalf("SoftDelete() error = %v", err)
	}
}

func TestUserRepository_SoftDelete_NotFound(t *testing.T) {
	repo, mock := newMockRepo(t)
	id := uuid.New()

	mock.ExpectExec(regexp.QuoteMeta("UPDATE users")).
		WithArgs(id).
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := repo.SoftDelete(context.Background(), id)
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("SoftDelete() error = %v, want domain.ErrUserNotFound", err)
	}
}

// ---------------------------------------------------------------- //
// List                                                                //
// ---------------------------------------------------------------- //

func TestUserRepository_List_WithResults(t *testing.T) {
	repo, mock := newMockRepo(t)

	now := time.Now().UTC().Truncate(time.Microsecond)
	u1, u2 := sampleUser(), sampleUser()
	for _, u := range []*domain.User{u1, u2} {
		u.Email = normalizeEmail(u.Email)
		u.CreatedAt, u.UpdatedAt = now, now
	}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT count(*) FROM users")).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))

	rows := sqlmock.NewRows(userColumns)
	addUserRow(rows, u1)
	addUserRow(rows, u2)
	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs(defaultListLimit, 0).
		WillReturnRows(rows)

	result, err := repo.List(context.Background(), domain.ListUsersParams{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if result.Total != 2 {
		t.Errorf("Total = %d, want 2", result.Total)
	}
	if len(result.Users) != 2 {
		t.Fatalf("len(Users) = %d, want 2", len(result.Users))
	}
}

func TestUserRepository_List_Empty(t *testing.T) {
	repo, mock := newMockRepo(t)

	// Total is 0: List must return immediately without issuing the second
	// (page) query at all.
	mock.ExpectQuery(regexp.QuoteMeta("SELECT count(*) FROM users")).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	result, err := repo.List(context.Background(), domain.ListUsersParams{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if result.Total != 0 || len(result.Users) != 0 {
		t.Errorf("List() = %+v, want an empty result", result)
	}
}

func TestUserRepository_List_ClampsLimit(t *testing.T) {
	repo, mock := newMockRepo(t)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT count(*) FROM users")).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	rows := addUserRow(sqlmock.NewRows(userColumns), sampleUser())
	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs(maxListLimit, 0). // requested 500, must be clamped to maxListLimit
		WillReturnRows(rows)

	if _, err := repo.List(context.Background(), domain.ListUsersParams{Limit: 500}); err != nil {
		t.Fatalf("List() error = %v", err)
	}
}

func TestUserRepository_List_DefaultsNegativeOffset(t *testing.T) {
	repo, mock := newMockRepo(t)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT count(*) FROM users")).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	rows := addUserRow(sqlmock.NewRows(userColumns), sampleUser())
	mock.ExpectQuery(regexp.QuoteMeta(selectUserColumnsSQL)).
		WithArgs(defaultListLimit, 0). // requested -5, must clamp to 0
		WillReturnRows(rows)

	if _, err := repo.List(context.Background(), domain.ListUsersParams{Offset: -5}); err != nil {
		t.Fatalf("List() error = %v", err)
	}
}

// ---------------------------------------------------------------- //
// Small helpers                                                      //
// ---------------------------------------------------------------- //

func TestIsUniqueViolation(t *testing.T) {
	if !isUniqueViolation(duplicateEmailErr()) {
		t.Error("isUniqueViolation(23505) = false, want true")
	}
	if isUniqueViolation(&pgconn.PgError{Code: "23503"}) { // foreign_key_violation
		t.Error("isUniqueViolation(23503) = true, want false")
	}
	if isUniqueViolation(errors.New("boom")) {
		t.Error("isUniqueViolation(plain error) = true, want false")
	}
}

func TestNormalizeEmail(t *testing.T) {
	tests := map[string]string{
		"Pramod@Example.com":  "pramod@example.com",
		"  spaced@ex.com  ":   "spaced@ex.com",
		"already@lower.com":   "already@lower.com",
	}
	for input, want := range tests {
		if got := normalizeEmail(input); got != want {
			t.Errorf("normalizeEmail(%q) = %q, want %q", input, got, want)
		}
	}
}
