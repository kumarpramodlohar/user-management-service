package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Role identifies what a User is permitted to do. It is a plain field on
// User today; internal/domain/permissions.go (added in F13) will define the
// role → permission mapping that middleware enforces. Keeping the type here
// now means the field exists from the start, so the F13 addition is
// additive rather than a breaking schema/API change.
type Role string 

const (
	// RoleUser is the default role granted on registration.
	RoleUser Role = "user"
	// RoleAdmin can act on any user's resources, not only their own.
	RoleAdmin Role = "admin"
)

func (r Role) IsValid() bool {
	switch r {
	case RoleUser, RoleAdmin:
		return true
	default:
	return false
	}

}

// User is the core entity of this service.
//
// It carries no struct tags: json tags belong on internal/handler/dto types,
// db tags belong on internal/repository/postgres.userModel — mapping between
// those and this entity is explicit, in each adapter, per ADR-004/ADR in
// docs/DECISIONS.md. That keeps a persistence or wire-format change from
// ever touching this file.

type User struct {
	ID				uuid.UUID
	Email			string
	PasswordHash	string
	FirstName		string
	LastName		string
	Role			Role
	IsActive		bool
	CreatedAt		time.Time
	UpdatedAt		time.Time
}

func (u *User) FullName() string {
	switch {
	case u.FirstName == "" && u.LastName == "":
		return ""
	case u.LastName == "":
		return u.FirstName
	case u.FirstName == "":
		return u.LastName
	default:
		return u.FirstName + " " + u.LastName
	}
}

func (u *User) IsAdmin() bool { return u.Role == RoleAdmin}

func (u *User) CanAuthenticate() bool { return u.IsActive}

type ListUsersParams struct {
	Offset		int
	Limit		int
}

type ListUsersResult struct {
	Users		[]*User
	Total		int
}

type UserRepository interface {
	Create(ctx context.Context, u *User) error
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	Update(ctx context.Context, u *User) error
	SoftDelete(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, params ListUsersParams) (*ListUsersResult, error)
}

type RegisterUserInput struct {
	Email		string
	Password	string
	FirstName	string
	LastName	string
}

type UpdateUserInput struct {
	Email 		string
	Password 	string
	FirstName	string
}

type ChangePasswordInput struct {
	OldPassword 	string
	NewPassword		string
}

type UserService interface {
	// Register creates a new account. Returns ErrEmailTaken if the email
	// is already registered.
	Register(ctx context.Context, input RegisterUserInput) (*User, error)
	// GetByID returns a single user. Returns ErrUserNotFound if none
	// matches.
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	// GetByEmail returns a single user by email. Returns ErrUserNotFound if
	// none matches.
	GetByEmail(ctx context.Context, email string) (*User, error)
	// Update applies a partial profile update. Returns ErrUserNotFound if
	// the user does not exist.
	Update(ctx context.Context, id uuid.UUID, input UpdateUserInput) (*User, error)
	// ChangePassword verifies the old password and, on success, replaces
	// the stored hash with a hash of the new password. Returns
	// ErrInvalidCredentials if OldPassword does not match.
	ChangePassword(ctx context.Context, id uuid.UUID, input ChangePasswordInput) error
	// List returns a page of users.
	List(ctx context.Context, params ListUsersParams) (*ListUsersResult, error)
	// Delete deactivates a user's account. Returns ErrUserNotFound if the
	// user does not exist.
	Delete(ctx context.Context, id uuid.UUID) error
}