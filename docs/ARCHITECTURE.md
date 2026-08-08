# User Management Microservice — Architecture

## 1. Tech stack

| Concern | Choice |
|---|---|
| Language | Go 1.26 (current stable; 1.25 and 1.26 are the only supported lines as of Aug 2026) |
| HTTP framework | Gin |
| Database | PostgreSQL (driver: `pgx` via `sqlx`) |
| Migrations | `golang-migrate/migrate` |
| Cache / token store | Redis (`go-redis/v9`) |
| Auth | JWT access + refresh tokens (`golang-jwt/jwt/v5`), bcrypt password hashing |
| Config | `envconfig` / `viper` reading `.env` + real env vars |
| Logging | `zap`, wrapped in `pkg/logger`, with request-ID correlation |
| Validation | `go-playground/validator` wrapped in `pkg/validator` |
| Metrics | Prometheus (`gin-contrib/... ` or custom middleware), exposed at `/metrics` |
| Testing | `testify` (assert/require/mock), `sqlmock` for repo tests, `httptest` for handler tests |
| Containerization | Docker multi-stage build, `docker-compose` (app + postgres + redis) |
| API spec | OpenAPI 3.0 (`api/openapi.yaml`) |

Architecture style: **hexagonal / ports-and-adapters** (Clean Architecture dependency rule enforced at the package level). `domain` is the application core: entities plus the ports (`UserRepository`, `TokenRepository`, `UserService`, `AuthService`). `service` implements the driving ports against the driven ports. `handler` (primary adapter) and `repository` (secondary adapters) depend inward on `domain`; `domain` and `service` import nothing from `handler` or `repository`. Three rules enforced throughout implementation to keep this real rather than nominal:

1. **Wire by interface, not struct.** `internal/app/app.go` injects `domain.UserService` / `domain.AuthService` into handler constructors, and `domain.UserRepository` / `domain.TokenRepository` into service constructors — never the concrete `*service.UserService` or `*postgres.UserRepository` types. Handlers and services hold interface fields only.
2. **Caching is a decorator, not inline logic.** `repository/redis` does not get called from `service`. Instead, `repository/redis/cached_user_repository.go` wraps `repository/postgres/user_repository.go` and itself implements `domain.UserRepository` (read-through on `Get`, invalidate-on-write for `Update`/`Delete`). `app.go` wires `service.NewUserService(cachedRepo, ...)`. The service layer never knows Redis exists.
3. **Persistence models are mapped, not shared.** `repository/postgres/models.go` holds `sqlx`/`db`-tagged structs distinct from `domain.User`, with `toDomain()` / `fromDomain()` converters in the same file. No persistence tag ever appears on a `domain` struct.

## 2. Directory structure (final, with tests added)

```
user-management-service/
├── .github/
│   └── workflows/
│       └── ci.yml                       # lint → test → coverage gate → vuln scan → build/push
├── cmd/
│   └── server/
│       └── main.go
├── internal/
│   ├── app/
│   │   └── app.go                       # manual DI: builds config → db → redis → repos → services → handlers → router
│   ├── config/
│   │   ├── config.go
│   │   └── config_test.go
│   ├── domain/
│   │   ├── user.go                      # User entity + UserRepository & UserService interfaces
│   │   ├── token.go                     # RefreshToken entity + TokenRepository interface
│   │   ├── audit.go                     # AuditLog entity + AuditRepository interface
│   │   ├── permissions.go               # Role → permission mapping (RBAC)
│   │   └── errors.go                    # sentinel domain errors (ErrUserNotFound, ErrEmailTaken, ...)
│   ├── handler/
│   │   ├── http/
│   │   │   ├── user_handler.go
│   │   │   ├── user_handler_test.go
│   │   │   ├── auth_handler.go
│   │   │   ├── auth_handler_test.go
│   │   │   ├── middleware.go            # auth, logging, recovery, request-id, CORS
│   │   │   ├── middleware_test.go
│   │   │   ├── authz_middleware.go      # RBAC: RequireRole(...)
│   │   │   ├── rate_limiter.go          # Redis token-bucket, per-IP + per-email
│   │   │   ├── security_headers.go      # HSTS, X-Frame-Options, X-Content-Type-Options
│   │   │   ├── errors.go                # domain error → HTTP status mapping
│   │   │   └── router.go
│   │   └── dto/
│   │       ├── user_dto.go              # request/response structs + validation tags
│   │       └── auth_dto.go
│   ├── service/
│   │   ├── user_service.go
│   │   ├── user_service_test.go
│   │   ├── auth_service.go              # login, refresh, logout, token issuance
│   │   └── auth_service_test.go
│   ├── repository/
│   │   ├── postgres/
│   │   │   ├── user_repository.go
│   │   │   ├── user_repository_test.go  # sqlmock-based
│   │   │   ├── models.go                # db-tagged structs + toDomain()/fromDomain() mappers
│   │   │   ├── audit_repository.go      # implements domain.AuditRepository
│   │   │   └── db.go                    # connection pool setup
│   │   └── redis/
│   │       ├── cached_user_repository.go   # decorator: wraps postgres.UserRepository, implements domain.UserRepository
│   │       ├── cached_user_repository_test.go  # miniredis-based
│   │       ├── token_store.go           # refresh-token / blacklist store
│   │       └── token_store_test.go
│   └── mocks/                           # mockery-generated mocks of domain interfaces
│       ├── mock_user_repository.go
│       ├── mock_token_repository.go
│       └── mock_user_service.go
├── pkg/
│   ├── logger/
│   │   ├── logger.go
│   │   └── logger_test.go
│   ├── validator/
│   │   ├── validator.go
│   │   └── validator_test.go
│   ├── jwtutil/
│   │   ├── jwtutil.go                   # sign/parse/verify access & refresh tokens
│   │   └── jwtutil_test.go
│   └── tracing/
│       └── tracing.go                   # OpenTelemetry SDK + OTLP exporter setup
├── db/
│   ├── migrations/
│   │   ├── 000001_create_users_table.up.sql
│   │   ├── 000001_create_users_table.down.sql
│   │   ├── 000002_create_refresh_tokens_table.up.sql
│   │   ├── 000002_create_refresh_tokens_table.down.sql
│   │   ├── 000003_create_audit_logs_table.up.sql
│   │   └── 000003_create_audit_logs_table.down.sql
│   └── seeds/
│       └── seed_admin_user.sql
├── test/
│   └── integration/
│       ├── user_api_test.go             # end-to-end against dockertest/testcontainers
│       └── README.md
├── api/
│   └── openapi.yaml
├── docs/
│   ├── SECRETS.md                       # secrets handling per environment (ops notes)
│   └── DECISIONS.md                     # ADR-style tech choice rationale + alternatives
├── scripts/
│   └── entrypoint.sh
├── build/
│   ├── Dockerfile
│   └── docker-compose.yml
├── .env.example
├── .golangci.yml
├── Makefile
├── go.mod
└── go.sum
```

Additions beyond your original tree: `domain/token.go`, `service/auth_service.go`, `repository/redis/token_store.go`, `internal/mocks/`, `pkg/jwtutil/`, `test/integration/`, and a unit test file next to every implementation file. These exist because auth (login/refresh/logout) needs its own service, token entity, and Redis-backed store distinct from the plain user CRUD path.

## 3. Domain model

**User** (`internal/domain/user.go`)
```
ID            uuid.UUID
Email         string    (unique, indexed)
PasswordHash  string
FirstName     string
LastName      string
IsActive      bool
Role          string    (single "user"/"admin" field reserved for future RBAC; not enforced in this phase)
CreatedAt     time.Time
UpdatedAt     time.Time
```

**RefreshToken** (`internal/domain/token.go`)
```
ID         uuid.UUID   (jti)
UserID     uuid.UUID
ExpiresAt  time.Time
Revoked    bool
```

Ports defined in `domain`: `UserRepository`, `TokenRepository`, `UserService`, `AuthService`. Services depend only on these interfaces, never on `pgx` or `redis` types.

## 4. API surface

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/api/v1/auth/register` | none | Create user, hash password |
| POST | `/api/v1/auth/login` | none | Verify credentials, issue access + refresh JWT |
| POST | `/api/v1/auth/refresh` | refresh token | Rotate refresh token, issue new access token |
| POST | `/api/v1/auth/logout` | access token | Revoke refresh token in Redis |
| GET | `/api/v1/users/me` | access token | Current user profile |
| GET | `/api/v1/users/:id` | access token | Get user by ID (cache-aside via Redis) |
| GET | `/api/v1/users` | access token | Paginated list |
| PUT | `/api/v1/users/:id` | access token | Update profile |
| PATCH | `/api/v1/users/:id/password` | access token | Change password |
| DELETE | `/api/v1/users/:id` | access token | Soft delete (`is_active=false`) |
| GET | `/healthz` | none | Liveness/readiness (checks DB + Redis ping) |
| GET | `/metrics` | none | Prometheus exposition |

## 5. Auth & Redis strategy

- **Passwords**: bcrypt, cost 12.
- **Access token**: JWT, 15 min TTL, signed HS256 (or RS256 if you want key rotation later), carries `sub`, `role`, `jti`, `exp`.
- **Refresh token**: opaque UUID, 7 day TTL, stored in Redis as `refresh:{userID}:{jti}` → metadata, TTL matches token expiry. Rotated on every `/auth/refresh` call (old key deleted, new one issued) to limit replay.
- **Logout**: deletes the refresh-token key from Redis; access tokens remain valid until natural expiry (stateless), which is why the TTL is kept short.
- **User cache**: `user:{id}` → serialized user JSON, TTL ~5 min, invalidated on update/delete. Implemented as `repository/redis.CachedUserRepository`, a decorator around `repository/postgres.UserRepository` that implements `domain.UserRepository`. `service.UserService` is constructed with this decorator and has no Redis-specific code or imports — it just calls `Get`/`Update`/`Delete` on the interface.
- Redis failures degrade gracefully: cache miss/error inside the decorator falls through to the wrapped Postgres call; token-store failure on refresh/logout returns a 503 rather than silently trusting an unverifiable token.

## 6. Config & environment (`.env.example`)

```
APP_ENV=development
HTTP_PORT=8080
LOG_LEVEL=info

DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=postgres
DB_NAME=user_management
DB_SSLMODE=disable
DB_MAX_OPEN_CONNS=20
DB_MAX_IDLE_CONNS=5

REDIS_HOST=localhost
REDIS_PORT=6379
REDIS_PASSWORD=
REDIS_DB=0

JWT_ACCESS_SECRET=change-me
JWT_REFRESH_SECRET=change-me-too
JWT_ACCESS_TTL=15m
JWT_REFRESH_TTL=168h
```

## 7. Testing strategy

- **`service/*_test.go`**: business logic against mocked `domain` interfaces (`internal/mocks`, generated with `mockery`). No network, no DB — pure unit tests.
- **`repository/postgres/*_test.go`**: `sqlmock` to verify generated SQL and row scanning without a live database.
- **`repository/redis/*_test.go`**: `miniredis` in-process fake for cache/token-store logic.
- **`handler/http/*_test.go`**: `httptest.NewRecorder()` + Gin test router, mocked service layer, asserts status codes / JSON shape / validation errors.
- **`pkg/*_test.go`**: logger and validator wrapper unit tests.
- **`test/integration/`**: optional, opt-in via build tag (`//go:build integration`), spins up real Postgres/Redis via `testcontainers-go` for true end-to-end coverage; excluded from default `make test`, run via `make test-integration`.
- Target: >80% coverage on `service` and `handler`, enforced via `make test-coverage` and reported in CI.

## 8. Makefile targets (planned)

`build`, `run`, `test`, `test-coverage`, `test-integration`, `lint` (`golangci-lint`), `migrate-up`, `migrate-down`, `migrate-create`, `mocks` (regenerate via `mockery`), `docker-up`, `docker-down`.

## 9. Implementation order (once you say go)

1. `go.mod`, config, logger, validator packages
2. Domain entities + interfaces + sentinel errors
3. Postgres connection + migrations (users, refresh_tokens tables)
4. `repository/postgres` implementations + tests
5. Redis connection + `repository/redis` (`CachedUserRepository` decorator + token store) + tests
6. `service/user_service.go`, `service/auth_service.go` + tests (mocked `domain` interfaces, no Redis/Postgres knowledge)
7. `pkg/jwtutil` + tests
8. `handler/http` (DTOs, handlers depending on `domain.UserService`/`domain.AuthService`, middleware, router) + tests
9. `cmd/server/main.go` + `internal/app/app.go` — wires concrete types behind interfaces (`postgres.UserRepository` → `redis.CachedUserRepository` → `service.UserService` → `http.UserHandler`), graceful shutdown
10. `build/Dockerfile`, `docker-compose.yml`, `Makefile`, `.env.example`
11. `api/openapi.yaml`
12. Wire up `/healthz` and `/metrics`
13. Optional: `test/integration` end-to-end suite

## 10. Production hardening (F13)

Gaps identified against a real "production-grade user-management-service" bar, now folded into scope:

| Concern | Approach | New/changed files |
|---|---|---|
| Rate limiting | Redis-backed token-bucket middleware on `/auth/login`, `/auth/register`, `/auth/refresh` (per-IP + per-email) | `internal/handler/http/rate_limiter.go` |
| RBAC enforcement | `Role` claim checked in a `RequireRole(...)` middleware; policy table for role→permission if it grows past 2-3 roles | `internal/handler/http/authz_middleware.go`, `internal/domain/permissions.go` |
| Audit logging | Every mutating action (register, update, password change, delete, role change) written to an append-only `audit_logs` table with actor, action, target, timestamp | `db/migrations/000003_create_audit_logs_table.*.sql`, `internal/domain/audit.go`, `repository/postgres/audit_repository.go`, `service` calls it post-mutation |
| CI/CD pipeline | GitHub Actions: lint → unit test → coverage gate → build → vuln scan → (on tag) build & push image | `.github/workflows/ci.yml` |
| Secrets management | Local/dev: `.env`. Staging/prod: secrets injected via platform secret store (K8s Secrets / AWS Secrets Manager / Vault), never committed; `config.go` reads from env either way so the app code doesn't change | `docs/SECRETS.md` (operational notes, no code change) |
| Security headers | Middleware setting `X-Content-Type-Options`, `X-Frame-Options`, `Strict-Transport-Security`, restrictive `CORS` allowlist from config | `internal/handler/http/security_headers.go` |
| Vulnerability scanning | `govulncheck` on every CI run; `trivy` image scan before publishing the Docker image | wired into `.github/workflows/ci.yml` + `Makefile` `scan` target |
| Distributed tracing | OpenTelemetry SDK, OTLP exporter, trace context propagated through `service`/`repository` calls via `context.Context` (already threaded everywhere for exactly this reason) | `pkg/tracing/tracing.go` |
| Request resilience | Context timeouts on every DB/Redis call, bounded retry with backoff on transient Redis errors only (not Postgres writes, to avoid double-writes) | `repository/postgres`, `repository/redis` |

These don't change the hexagonal boundaries — rate limiting and security headers are still adapters (middleware), audit logging is a secondary adapter behind a `domain.AuditRepository` port, same as everything else.

Give the word and I'll start at step 1 and work through in order, showing progress via the task list.
