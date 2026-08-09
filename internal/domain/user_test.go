package domain

import "testing"

func TestRole_IsValid(t *testing.T) {
	tests := []struct {
		role Role
		want bool
	}{
		{RoleUser, true},
		{RoleAdmin, true},
		{Role("superuser"), false},
		{Role(""), false},
	}

	for _, tt := range tests {
		t.Run(string(tt.role), func(t *testing.T) {
			if got := tt.role.IsValid(); got != tt.want {
				t.Errorf("Role(%q).IsValid() = %v, want %v", tt.role, got, tt.want)
			}
		})
	}
}

func TestUser_FullName(t *testing.T) {
	tests := []struct {
		name      string
		firstName string
		lastName  string
		want      string
	}{
		{"both present", "Pramod", "Kumar", "Pramod Kumar"},
		{"last name only", "", "Kumar", "Kumar"},
		{"first name only", "Pramod", "", "Pramod"},
		{"neither present", "", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := &User{FirstName: tt.firstName, LastName: tt.lastName}
			if got := u.FullName(); got != tt.want {
				t.Errorf("FullName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUser_IsAdmin(t *testing.T) {
	admin := &User{Role: RoleAdmin}
	if !admin.IsAdmin() {
		t.Error("IsAdmin() = false for RoleAdmin, want true")
	}

	regular := &User{Role: RoleUser}
	if regular.IsAdmin() {
		t.Error("IsAdmin() = true for RoleUser, want false")
	}
}

func TestUser_CanAuthenticate(t *testing.T) {
	active := &User{IsActive: true}
	if !active.CanAuthenticate() {
		t.Error("CanAuthenticate() = false for an active user, want true")
	}

	inactive := &User{IsActive: false}
	if inactive.CanAuthenticate() {
		t.Error("CanAuthenticate() = true for an inactive user, want false")
	}
}
