// Package validator wraps go-playground/validator so the rest of the codebase
// gets field-level, client-safe validation errors instead of the library's
// raw reflection-flavoured output.
//
// Two things matter here. First, field names in errors are the JSON names the
// client actually sent ("first_name"), not the Go struct field names
// ("FirstName") — otherwise error messages leak internal naming and are
// useless to an API consumer. Second, messages never echo the submitted
// value, which keeps passwords out of logs and responses.
package validator

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	pv "github.com/go-playground/validator/v10"
)

// FieldError describes a single failed field, shaped for direct inclusion in
// an HTTP error response.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationErrors is the aggregate returned when one or more fields fail.
// It implements error so it can flow through normal error handling, and
// handlers can use errors.As to recover the per-field detail.
type ValidationErrors struct {
	Errors []FieldError `json:"errors"`
}

// Error implements the error interface.
func (v *ValidationErrors) Error() string {
	if len(v.Errors) == 0 {
		return "validation failed"
	}
	parts := make([]string, 0, len(v.Errors))
	for _, e := range v.Errors {
		parts = append(parts, fmt.Sprintf("%s: %s", e.Field, e.Message))
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Validator validates structs. Construct it once at startup and share it:
// the underlying library caches struct reflection data, so a per-request
// instance would throw that cache away every time.
type Validator struct {
	v *pv.Validate
}

// New returns a Validator configured to report JSON field names.
func New() *Validator {
	v := pv.New()

	// Report the json tag name rather than the Go field name. Fields tagged
	// `json:"-"` fall back to the Go name, since they have no wire name.
	v.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "-" || name == "" {
			return fld.Name
		}
		return name
	})

	return &Validator{v: v}
}

// Struct validates s and returns nil when every rule passes. On failure it
// returns a *ValidationErrors listing each offending field.
func (val *Validator) Struct(s any) error {
	err := val.v.Struct(s)
	if err == nil {
		return nil
	}

	// An InvalidValidationError means the caller passed something that is
	// not a struct — a programming bug, not user input. Surface it as-is
	// rather than dressing it up as a client validation failure.
	var invalid *pv.InvalidValidationError
	if errors.As(err, &invalid) {
		return fmt.Errorf("validator: %w", err)
	}

	var fieldErrs pv.ValidationErrors
	if !errors.As(err, &fieldErrs) {
		return err
	}

	out := &ValidationErrors{Errors: make([]FieldError, 0, len(fieldErrs))}
	for _, fe := range fieldErrs {
		out.Errors = append(out.Errors, FieldError{
			Field:   fe.Field(),
			Message: message(fe),
		})
	}
	return out
}

// Var validates a single value against a rule expression, for the occasional
// check that does not belong to a struct (a path or query parameter).
func (val *Validator) Var(field any, tag string) error {
	err := val.v.Var(field, tag)
	if err == nil {
		return nil
	}

	var fieldErrs pv.ValidationErrors
	if !errors.As(err, &fieldErrs) {
		return err
	}

	out := &ValidationErrors{Errors: make([]FieldError, 0, len(fieldErrs))}
	for _, fe := range fieldErrs {
		out.Errors = append(out.Errors, FieldError{
			Field:   fe.Field(),
			Message: message(fe),
		})
	}
	return out
}

// Engine exposes the underlying validator so callers can register custom
// rules. Gin's binding also needs this to share one instance.
func (val *Validator) Engine() *pv.Validate { return val.v }

// message renders a human-readable message for a failed rule.
//
// It deliberately never includes fe.Value(): echoing the submitted value back
// would put passwords into error responses and logs.
func message(fe pv.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "email":
		return "must be a valid email address"
	case "min":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at least %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at least %s", fe.Param())
	case "max":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at most %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at most %s", fe.Param())
	case "len":
		return fmt.Sprintf("must be exactly %s characters", fe.Param())
	case "uuid", "uuid4":
		return "must be a valid UUID"
	case "oneof":
		return fmt.Sprintf("must be one of: %s", strings.ReplaceAll(fe.Param(), " ", ", "))
	case "gte":
		return fmt.Sprintf("must be greater than or equal to %s", fe.Param())
	case "lte":
		return fmt.Sprintf("must be less than or equal to %s", fe.Param())
	case "gt":
		return fmt.Sprintf("must be greater than %s", fe.Param())
	case "lt":
		return fmt.Sprintf("must be less than %s", fe.Param())
	case "alphanum":
		return "must contain only letters and digits"
	case "eqfield":
		return fmt.Sprintf("must match %s", fe.Param())
	case "nefield":
		return fmt.Sprintf("must not match %s", fe.Param())
	case "url":
		return "must be a valid URL"
	default:
		return fmt.Sprintf("failed the %q rule", fe.Tag())
	}
}
