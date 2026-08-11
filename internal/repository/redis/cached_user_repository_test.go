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

// newTestCache starts an in-process miniredis instance for the duration of
// the test and returns a Client pointed at it, plus the miniredis handle
// itself for tests that need to inspect or break the connection directly
// (TTL checks, simulating an outage).
func newTestCache(t *testing.T) (*Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return &Client{Client: rdb}, mr
}

// fakeUserRepository is a minimal, hand-written stand-in for
// domain.UserRepository, used only to observe how many times
// CachedUserRepository actually reaches through to the wrapped repository.
// F12 will introduce generated mockery mocks for interface-heavy tests
// elsewhere; this file only needs call counts and canned data, which a
// dozen lines of fake do without pulling in a mocking library early.
type fakeUserRepository struct {
	users map[uuid.UUID]*domain.User

	getByIDCalls    int
	getByEmailCalls int
	updateCalls     int
	softDeleteCalls int
	listCalls       int
}

func newFakeUserRepository() *fakeUserRepository {
	return &fakeUserRepository{users: map[uuid.UUID]*domain.User{}}
}

func (f *fakeUserRepository) Create(_ context.Context, u *domain.User) error {
	f.users[u.ID] = u
	return nil
}

func (f *fakeUserRepository) GetByID(_ context.Context, id uuid.UUID) (*domain.User, error) {
	f.getByIDCalls++
	u, ok := f.users[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (f *fakeUserRepository) GetByEmail(_ context.Context, email string) (*domain.User, error) {
	f.getByEmailCalls++
	for _, u := range f.users {
		if u.Email == normalizeEmail(email) {
			cp := *u
			return &cp, nil
		}
	}
	return nil, domain.ErrUserNotFound
}

func (f *fakeUserRepository) Update(_ context.Context, u *domain.User) error {
	f.updateCalls++
	if _, ok := f.users[u.ID]; !ok {
		return domain.ErrUserNotFound
	}
	f.users[u.ID] = u
	return nil
}

func (f *fakeUserRepository) SoftDelete(_ context.Context, id uuid.UUID) error {
	f.softDeleteCalls++
	if _, ok := f.users[id]; !ok {
		return domain.ErrUserNotFound
	}
	delete(f.users, id)
	return nil
}

func (f *fakeUserRepository) List(_ context.Context, _ domain.ListUsersParams) (*domain.ListUsersResult, error) {
	f.listCalls++
	return &domain.ListUsersResult{Users: []*domain.User{}, Total: 0}, nil
}

var _ domain.UserRepository = (*fakeUserRepository)(nil)

func sampleDomainUser() *domain.User {
	now := time.Now().UTC()
	return &domain.User{
		ID:           uuid.New(),
		Email:        "pramod@example.com", // already normalized, as postgres would return it
		PasswordHash: "bcrypt-hash",
		FirstName:    "Pramod",
		LastName:     "Kumar",
		Role:         domain.RoleUser,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

// ---------------------------------------------------------------- //
// GetByID                                                             //
// ---------------------------------------------------------------- //

func TestCachedUserRepository_GetByID_CacheMissThenHit(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	u := sampleDomainUser()
	fake.users[u.ID] = u
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	for i := 0; i < 2; i++ {
		got, err := repo.GetByID(context.Background(), u.ID)
		if err != nil {
			t.Fatalf("call %d: GetByID() error = %v", i, err)
		}
		if got.Email != u.Email {
			t.Errorf("call %d: Email = %q, want %q", i, got.Email, u.Email)
		}
	}

	if fake.getByIDCalls != 1 {
		t.Errorf("fake.getByIDCalls = %d, want 1 (second call should be served from cache)", fake.getByIDCalls)
	}
}

func TestCachedUserRepository_GetByID_NotFoundIsNeverCached(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	repo := NewCachedUserRepository(fake, cache, time.Minute)
	missingID := uuid.New()

	for i := 0; i < 2; i++ {
		_, err := repo.GetByID(context.Background(), missingID)
		if !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatalf("call %d: GetByID() error = %v, want domain.ErrUserNotFound", i, err)
		}
	}

	if fake.getByIDCalls != 2 {
		t.Errorf("fake.getByIDCalls = %d, want 2 (a not-found result must never be cached)", fake.getByIDCalls)
	}
}

// ---------------------------------------------------------------- //
// GetByEmail                                                          //
// ---------------------------------------------------------------- //

func TestCachedUserRepository_GetByEmail_CacheMissThenHit(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	u := sampleDomainUser()
	fake.users[u.ID] = u
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	// Mixed-case input on both calls: the cache key must be built from the
	// normalized form or these would never hit.
	for i := 0; i < 2; i++ {
		got, err := repo.GetByEmail(context.Background(), "Pramod@Example.com")
		if err != nil {
			t.Fatalf("call %d: GetByEmail() error = %v", i, err)
		}
		if got.ID != u.ID {
			t.Errorf("call %d: ID = %v, want %v", i, got.ID, u.ID)
		}
	}

	if fake.getByEmailCalls != 1 {
		t.Errorf("fake.getByEmailCalls = %d, want 1 (second call should be served from cache)", fake.getByEmailCalls)
	}
}

func TestCachedUserRepository_GetByEmail_NotFoundIsNeverCached(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	for i := 0; i < 2; i++ {
		_, err := repo.GetByEmail(context.Background(), "missing@example.com")
		if !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatalf("call %d: GetByEmail() error = %v, want domain.ErrUserNotFound", i, err)
		}
	}

	if fake.getByEmailCalls != 2 {
		t.Errorf("fake.getByEmailCalls = %d, want 2", fake.getByEmailCalls)
	}
}

// ---------------------------------------------------------------- //
// Update / SoftDelete invalidation                                    //
// ---------------------------------------------------------------- //

func TestCachedUserRepository_Update_InvalidatesCache(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	u := sampleDomainUser()
	fake.users[u.ID] = u
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	if _, err := repo.GetByID(context.Background(), u.ID); err != nil {
		t.Fatalf("priming GetByID() error = %v", err)
	}
	if fake.getByIDCalls != 1 {
		t.Fatalf("precondition failed: fake.getByIDCalls = %d, want 1", fake.getByIDCalls)
	}

	updated := *u
	updated.FirstName = "Changed"
	if err := repo.Update(context.Background(), &updated); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	got, err := repo.GetByID(context.Background(), u.ID)
	if err != nil {
		t.Fatalf("GetByID() after update error = %v", err)
	}
	if got.FirstName != "Changed" {
		t.Errorf("FirstName = %q, want %q (stale cache entry was not invalidated)", got.FirstName, "Changed")
	}
	if fake.getByIDCalls != 2 {
		t.Errorf("fake.getByIDCalls = %d, want 2 (Update must invalidate the cache entry)", fake.getByIDCalls)
	}
}

func TestCachedUserRepository_SoftDelete_InvalidatesCache(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	u := sampleDomainUser()
	fake.users[u.ID] = u
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	if _, err := repo.GetByID(context.Background(), u.ID); err != nil {
		t.Fatalf("priming GetByID() error = %v", err)
	}

	if err := repo.SoftDelete(context.Background(), u.ID); err != nil {
		t.Fatalf("SoftDelete() error = %v", err)
	}

	if _, err := repo.GetByID(context.Background(), u.ID); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("GetByID() after delete error = %v, want domain.ErrUserNotFound", err)
	}
	if fake.getByIDCalls != 2 {
		t.Errorf("fake.getByIDCalls = %d, want 2 (SoftDelete must invalidate the cache entry, not just delegate)", fake.getByIDCalls)
	}
}

// ---------------------------------------------------------------- //
// Pass-through methods                                                //
// ---------------------------------------------------------------- //

func TestCachedUserRepository_Create_PassesThrough(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	repo := NewCachedUserRepository(fake, cache, time.Minute)
	u := sampleDomainUser()

	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, ok := fake.users[u.ID]; !ok {
		t.Error("Create() did not reach the wrapped repository")
	}
}

func TestCachedUserRepository_List_PassesThroughAndIsNeverCached(t *testing.T) {
	cache, _ := newTestCache(t)
	fake := newFakeUserRepository()
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	for i := 0; i < 2; i++ {
		if _, err := repo.List(context.Background(), domain.ListUsersParams{}); err != nil {
			t.Fatalf("call %d: List() error = %v", i, err)
		}
	}

	if fake.listCalls != 2 {
		t.Errorf("fake.listCalls = %d, want 2 (List must never be served from cache)", fake.listCalls)
	}
}

// ---------------------------------------------------------------- //
// Fail-open behavior                                                  //
// ---------------------------------------------------------------- //

func TestCachedUserRepository_RedisDown_FallsThroughToNext(t *testing.T) {
	cache, mr := newTestCache(t)
	fake := newFakeUserRepository()
	u := sampleDomainUser()
	fake.users[u.ID] = u
	repo := NewCachedUserRepository(fake, cache, time.Minute)

	mr.Close() // simulate Redis becoming unreachable mid-request

	got, err := repo.GetByID(context.Background(), u.ID)
	if err != nil {
		t.Fatalf("GetByID() with Redis down: error = %v, want a successful fall-through to the wrapped repository", err)
	}
	if got.Email != u.Email {
		t.Errorf("Email = %q, want %q", got.Email, u.Email)
	}
	if fake.getByIDCalls != 1 {
		t.Errorf("fake.getByIDCalls = %d, want 1", fake.getByIDCalls)
	}
}

// ---------------------------------------------------------------- //
// Small helpers                                                       //
// ---------------------------------------------------------------- //

func TestNormalizeEmail(t *testing.T) {
	tests := map[string]string{
		"Pramod@Example.com": "pramod@example.com",
		"  spaced@ex.com  ":  "spaced@ex.com",
		"already@lower.com":  "already@lower.com",
	}
	for input, want := range tests {
		if got := normalizeEmail(input); got != want {
			t.Errorf("normalizeEmail(%q) = %q, want %q", input, got, want)
		}
	}
}
