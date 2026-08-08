package validator

import (
	"errors"
	"strings"
	"testing"
)

type registerRequest struct {
	Email     string `json:"email"     validate:"required,email"`
	Password  string `json:"password"  validate:"required,min=8"`
	FirstName string `json:"first_name" validate:"required,max=50"`
	Role      string `json:"role"      validate:"omitempty,oneof=user admin"`
	Age       int    `json:"age"       validate:"omitempty,gte=18"`
}

// fieldMessages flattens a ValidationErrors into field -> message.
func fieldMessages(t *testing.T, err error) map[string]string {
	t.Helper()
	var ve *ValidationErrors
	if !errors.As(err, &ve) {
		t.Fatalf("error is not *ValidationErrors: %T (%v)", err, err)
	}
	out := make(map[string]string, len(ve.Errors))
	for _, fe := range ve.Errors {
		out[fe.Field] = fe.Message
	}
	return out
}

func TestStruct_ValidPayload(t *testing.T) {
	v := New()

	err := v.Struct(registerRequest{
		Email:     "pramod@example.com",
		Password:  "correct-horse",
		FirstName: "Pramod",
		Role:      "admin",
		Age:       30,
	})
	if err != nil {
		t.Fatalf("Struct() = %v, want nil", err)
	}
}

func TestStruct_ReportsJSONFieldNames(t *testing.T) {
	v := New()

	// FirstName is missing; the error must name it "first_name" (the wire
	// name) rather than "FirstName" (the Go name).
	err := v.Struct(registerRequest{
		Email:    "pramod@example.com",
		Password: "correct-horse",
	})
	if err == nil {
		t.Fatal("Struct() = nil, want validation error")
	}

	msgs := fieldMessages(t, err)
	if _, ok := msgs["first_name"]; !ok {
		t.Errorf("expected error keyed by JSON name \"first_name\", got fields: %v", keys(msgs))
	}
	if _, ok := msgs["FirstName"]; ok {
		t.Error("error used the Go field name \"FirstName\"; want the JSON name")
	}
}

func TestStruct_ReportsAllFailedFields(t *testing.T) {
	v := New()

	err := v.Struct(registerRequest{}) // everything required is empty
	if err == nil {
		t.Fatal("Struct() = nil, want validation error")
	}

	msgs := fieldMessages(t, err)
	for _, want := range []string{"email", "password", "first_name"} {
		if _, ok := msgs[want]; !ok {
			t.Errorf("missing error for %q; got fields: %v", want, keys(msgs))
		}
	}
}

func TestStruct_MessagesAreHumanReadable(t *testing.T) {
	v := New()

	err := v.Struct(registerRequest{
		Email:     "not-an-email",
		Password:  "short",
		FirstName: "Pramod",
		Role:      "superuser",
		Age:       12,
	})
	if err == nil {
		t.Fatal("Struct() = nil, want validation error")
	}

	msgs := fieldMessages(t, err)

	tests := []struct {
		field    string
		contains string
	}{
		{"email", "valid email address"},
		{"password", "at least 8 characters"},
		{"role", "must be one of"},
		{"age", "greater than or equal to 18"},
	}

	for _, tt := range tests {
		got, ok := msgs[tt.field]
		if !ok {
			t.Errorf("no error reported for %q", tt.field)
			continue
		}
		if !strings.Contains(got, tt.contains) {
			t.Errorf("%s message = %q, want it to contain %q", tt.field, got, tt.contains)
		}
	}
}

func TestStruct_MessagesNeverEchoSubmittedValue(t *testing.T) {
	v := New()

	const secret = "hunter2"
	err := v.Struct(registerRequest{
		Email:     "not-an-email",
		Password:  secret, // too short, so it will fail
		FirstName: "Pramod",
	})
	if err == nil {
		t.Fatal("Struct() = nil, want validation error")
	}

	// The whole error string is checked, not just the password field: a
	// leak anywhere in the response is still a leak.
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error echoed the submitted password: %v", err)
	}
}

func TestStruct_OmitemptySkipsUnsetOptionalFields(t *testing.T) {
	v := New()

	// Role and Age are optional; leaving them zero must not fail.
	err := v.Struct(registerRequest{
		Email:     "pramod@example.com",
		Password:  "correct-horse",
		FirstName: "Pramod",
	})
	if err != nil {
		t.Fatalf("Struct() = %v, want nil for unset optional fields", err)
	}
}

func TestStruct_ErrorStringListsEveryField(t *testing.T) {
	v := New()

	err := v.Struct(registerRequest{})
	if err == nil {
		t.Fatal("Struct() = nil, want validation error")
	}

	msg := err.Error()
	if !strings.HasPrefix(msg, "validation failed") {
		t.Errorf("Error() = %q, want it to start with \"validation failed\"", msg)
	}
	for _, want := range []string{"email", "password", "first_name"} {
		if !strings.Contains(msg, want) {
			t.Errorf("Error() = %q, want it to mention %q", msg, want)
		}
	}
}

func TestStruct_NonStructInputIsNotAValidationError(t *testing.T) {
	v := New()

	// Passing a non-struct is a programming bug. It must not be reported as
	// a client-facing validation failure, or a handler would return 400 for
	// what is actually a 500.
	err := v.Struct("just a string")
	if err == nil {
		t.Fatal("Struct(non-struct) = nil, want error")
	}

	var ve *ValidationErrors
	if errors.As(err, &ve) {
		t.Errorf("non-struct input produced *ValidationErrors: %v", err)
	}
}

func TestVar(t *testing.T) {
	v := New()

	if err := v.Var("3f2504e0-4f89-11d3-9a0c-0305e82c3301", "required,uuid"); err != nil {
		t.Errorf("Var(valid uuid) = %v, want nil", err)
	}

	err := v.Var("not-a-uuid", "required,uuid")
	if err == nil {
		t.Fatal("Var(invalid uuid) = nil, want error")
	}

	var ve *ValidationErrors
	if !errors.As(err, &ve) {
		t.Fatalf("Var() error is not *ValidationErrors: %T", err)
	}
	if len(ve.Errors) != 1 {
		t.Fatalf("len(Errors) = %d, want 1", len(ve.Errors))
	}
	if !strings.Contains(ve.Errors[0].Message, "valid UUID") {
		t.Errorf("message = %q, want it to mention a valid UUID", ve.Errors[0].Message)
	}
}

func TestEngine_IsShared(t *testing.T) {
	v := New()
	if v.Engine() == nil {
		t.Fatal("Engine() = nil, want the underlying *validator.Validate")
	}
	// Same instance on every call — Gin binds against this, and a fresh
	// engine per call would discard the struct-reflection cache.
	if v.Engine() != v.Engine() {
		t.Error("Engine() returned different instances on successive calls")
	}
}

func TestValidationErrors_EmptyErrorString(t *testing.T) {
	ve := &ValidationErrors{}
	if got := ve.Error(); got != "validation failed" {
		t.Errorf("Error() = %q, want %q", got, "validation failed")
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
