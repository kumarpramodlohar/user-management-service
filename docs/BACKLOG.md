# User Management Microservice — Backlog (Feature → Story → Task)

ID scheme: `F#` feature, `F#.S#` story, `F#.S#.T#` task. Order roughly matches build order in ARCHITECTURE.md §9. Check off tasks as they're implemented.

---

## F1 — Project Foundation & Configuration

**F1.S1** — As a developer, I want project scaffolding and env-based config so the service starts predictably in any environment.
*AC: `go run cmd/server` fails fast with a clear error if required env vars are missing.*
- [x] F1.S1.T1 — Init `go.mod`, create full directory tree per ARCHITECTURE.md
- [x] F1.S1.T2 — `internal/config/config.go`: struct + env parsing (`envconfig`/`viper`) with defaults/validation
- [x] F1.S1.T3 — `config_test.go`: missing var, invalid type, defaults applied
- [x] F1.S1.T4 — `.env.example` with all documented variables

**F1.S2** — As a developer, I want structured, correlated logging so I can trace a request across layers.
*AC: every log line in a request carries the same request-ID.*
- [x] F1.S2.T1 — `pkg/logger/logger.go`: zap wrapper, level from config, JSON output
- [x] F1.S2.T2 — Request-ID generator + context helper
- [x] F1.S2.T3 — `logger_test.go`

**F1.S3** — As a developer, I want a shared validation helper so every DTO is validated the same way.
*AC: invalid payload returns field-level error messages, not a generic 400.*
- [x] F1.S3.T1 — `pkg/validator/validator.go`: wraps `go-playground/validator`, formats field errors
- [x] F1.S3.T2 — `validator_test.go`

---

## F2 — Domain Layer (Entities & Ports)

**F2.S1** — As the system, I need a `User` entity and its ports defined so all other layers can depend on stable interfaces.
*AC: `domain` package compiles with zero external imports besides stdlib/uuid.*
- [x] F2.S1.T1 — `domain/user.go`: `User` struct, `UserRepository` interface, `UserService` interface
- [x] F2.S1.T2 — `domain/errors.go`: sentinel errors (`ErrUserNotFound`, `ErrEmailTaken`, `ErrInvalidCredentials`, `ErrInactiveUser`)

**F2.S2** — As the system, I need a `RefreshToken` entity and auth ports so token lifecycle is decoupled from Redis specifics.
- [x] F2.S2.T1 — `domain/token.go`: `RefreshToken` struct, `TokenRepository` interface
- [x] F2.S2.T2 — `AuthService` interface (`Login`, `Refresh`, `Logout`)

---

## F3 — PostgreSQL Persistence

**F3.S1** — As the system, I need a users table so accounts can be persisted durably.
- [x] F3.S1.T1 — `000001_create_users_table.up/down.sql` (id, email unique idx, password_hash, first/last name, is_active, role, timestamps)
- [x] F3.S1.T2 — `db/seeds/seed_admin_user.sql`

**F3.S2** — As the system, I need a refresh_tokens table as an audit/fallback record alongside Redis.
- [x] F3.S2.T1 — `000002_create_refresh_tokens_table.up/down.sql`

**F3.S3** — As a developer, I want a managed connection pool so the service handles load without exhausting DB connections.
- [x] F3.S3.T1 — `repository/postgres/db.go`: pgx pool, max open/idle from config, ping-based health check

**F3.S4** — As the system, I need a `UserRepository` implementation so use cases can persist/query users without knowing SQL.
*AC: `user_repository_test.go` passes against `sqlmock` with no live DB.*
- [x] F3.S4.T1 — `repository/postgres/models.go`: db-tagged struct + `toDomain()`/`fromDomain()`
- [x] F3.S4.T2 — `repository/postgres/user_repository.go`: `Create`, `GetByID`, `GetByEmail`, `Update`, `SoftDelete`, `List` (paginated)
- [x] F3.S4.T3 — `user_repository_test.go` (sqlmock: happy path + not-found + duplicate-email constraint)

---

## F4 — Redis Caching & Token Store

**F4.S1** — As a developer, I want a Redis client with health checks so cache/token failures are observable, not silent.
- [ ] F4.S1.T1 — Redis client setup (in `cached_user_repository.go` or shared `client.go`), ping-based health check

**F4.S2** — As the system, I want user reads cached transparently so the service layer stays storage-agnostic.
*AC: `service.UserService` has no Redis import; caching lives entirely behind `domain.UserRepository`.*
- [ ] F4.S2.T1 — `repository/redis/cached_user_repository.go`: decorator around `postgres.UserRepository`, implements `domain.UserRepository` (read-through `GetByID`/`GetByEmail`, invalidate on `Update`/`SoftDelete`)
- [ ] F4.S2.T2 — `cached_user_repository_test.go` (miniredis: cache hit, cache miss falls through, invalidation on write)

**F4.S3** — As the system, I need refresh tokens stored server-side so logout can actually revoke access.
- [ ] F4.S3.T1 — `repository/redis/token_store.go`: `Save`, `Get`, `Revoke`, implements `domain.TokenRepository`, TTL matches token expiry
- [ ] F4.S3.T2 — `token_store_test.go` (miniredis: save/get/revoke/expired)

---

## F5 — JWT Token Utilities

**F5.S1** — As the system, I need to sign and verify JWTs so authentication is stateless and tamper-proof.
*AC: tampered or expired tokens are rejected with a specific error, not a panic.*
- [ ] F5.S1.T1 — `pkg/jwtutil/jwtutil.go`: `GenerateAccessToken`, `GenerateRefreshToken` (jti), `ParseAndValidate`
- [ ] F5.S1.T2 — `jwtutil_test.go` (valid, expired, wrong signature, malformed)

---

## F6 — Business Logic Services

**F6.S1** — As a user, I want to register, view, and update my profile so I can manage my account.
*AC: passwords are never returned in any response; duplicate email registration is rejected.*
- [ ] F6.S1.T1 — `service/user_service.go`: `Register` (bcrypt hash), `GetByID`, `GetByEmail`, `Update`, `ChangePassword`, `List`, `Delete`
- [ ] F6.S1.T2 — `user_service_test.go` (mocked `domain.UserRepository` — no DB, no Redis)

**F6.S2** — As a user, I want to log in, refresh my session, and log out so I can control my access securely.
*AC: refresh rotates the token (old one invalidated); logout revokes the refresh token immediately.*
- [ ] F6.S2.T1 — `service/auth_service.go`: `Login` (verify bcrypt + issue tokens), `Refresh` (rotate), `Logout` (revoke)
- [ ] F6.S2.T2 — `auth_service_test.go` (mocked repos + `jwtutil`)

---

## F7 — HTTP API Layer

**F7.S1** — As an API consumer, I want well-defined request/response contracts so integration is predictable.
- [ ] F7.S1.T1 — `handler/dto/user_dto.go`: `RegisterRequest`, `UpdateUserRequest`, `ChangePasswordRequest`, `UserResponse`, `ListUsersResponse` (validation tags)
- [ ] F7.S1.T2 — `handler/dto/auth_dto.go`: `LoginRequest`, `TokenResponse`, `RefreshRequest`

**F7.S2** — As the system, I need auth/logging/recovery middleware so every request is authenticated, traced, and crash-safe.
- [ ] F7.S2.T1 — `handler/http/middleware.go`: JWT auth middleware, request-ID injection, structured request logging, panic recovery, CORS
- [ ] F7.S2.T2 — `middleware_test.go` (missing token, expired token, malformed header)

**F7.S3** — As a user, I want auth endpoints so I can register, log in, refresh, and log out over HTTP.
- [ ] F7.S3.T1 — `handler/http/auth_handler.go`: `POST /auth/register`, `/login`, `/refresh`, `/logout`
- [ ] F7.S3.T2 — `auth_handler_test.go` (httptest + mocked `domain.AuthService`)

**F7.S4** — As a user, I want profile endpoints so I can manage my own account and admins can manage others.
- [ ] F7.S4.T1 — `handler/http/user_handler.go`: `GET /users/me`, `GET /users/:id`, `GET /users`, `PUT /users/:id`, `PATCH /users/:id/password`, `DELETE /users/:id`
- [ ] F7.S4.T2 — `user_handler_test.go` (httptest + mocked `domain.UserService`)

**F7.S5** — As an API consumer, I want consistent error responses so client-side handling is uniform.
- [ ] F7.S5.T1 — `handler/http/errors.go`: maps `domain` sentinel errors → HTTP status + JSON error envelope

**F7.S6** — As the system, I need a router that wires middleware and routes together under a versioned path.
- [ ] F7.S6.T1 — `handler/http/router.go`: `/api/v1` group, public vs. authenticated route groups

---

## F8 — Observability

**F8.S1** — As an operator, I want liveness/readiness checks so orchestrators know when the service is healthy.
- [ ] F8.S1.T1 — `GET /healthz`: pings Postgres pool + Redis client, returns 200/503

**F8.S2** — As an operator, I want request metrics so I can monitor latency and error rate.
- [ ] F8.S2.T1 — Prometheus middleware: request count + latency histogram by route/status
- [ ] F8.S2.T2 — `GET /metrics` exposition endpoint

---

## F9 — Application Wiring & Bootstrap

**F9.S1** — As a developer, I want all components wired behind interfaces in one place so `main.go` stays trivial.
*AC: `app.go` is the only file that imports both `domain` and every concrete adapter.*
- [ ] F9.S1.T1 — `internal/app/app.go`: config → logger → pg pool → redis client → `postgres.UserRepository` → `redis.CachedUserRepository` → `redis.TokenStore` → `service.UserService`/`AuthService` → handlers → router

**F9.S2** — As an operator, I want graceful shutdown so in-flight requests aren't dropped on deploy.
- [ ] F9.S2.T1 — `cmd/server/main.go`: start `http.Server`, listen for SIGTERM/SIGINT, drain with timeout, close DB/Redis

---

## F10 — Containerization & Dev Tooling

**F10.S1** — As a developer, I want a reproducible container build so the service runs the same everywhere.
- [ ] F10.S1.T1 — `build/Dockerfile` (multi-stage: build → distroless/alpine runtime)
- [ ] F10.S1.T2 — `build/docker-compose.yml` (app + postgres + redis, health-check dependencies)
- [ ] F10.S1.T3 — `scripts/entrypoint.sh` (run migrations, then start server)

**F10.S2** — As a developer, I want one-command workflows for common tasks.
- [x] F10.S2.T1 — `Makefile`: `build`, `run`, `test`, `test-coverage`, `test-integration`, `lint`, `migrate-up`, `migrate-down`, `migrate-create`, `mocks`, `docker-up`, `docker-down`

---

## F11 — API Documentation

**F11.S1** — As an API consumer, I want an OpenAPI spec so I can generate clients and understand contracts without reading code.
- [ ] F11.S1.T1 — `api/openapi.yaml`: all endpoints, request/response schemas, JWT bearer security scheme, error envelope schema

---

## F12 — Testing, Mocks & Quality Gates

**F12.S1** — As a developer, I want generated mocks of domain interfaces so service/handler tests stay fast and isolated.
- [ ] F12.S1.T1 — `.mockery.yaml` config
- [ ] F12.S1.T2 — Generate `internal/mocks/*` for `UserRepository`, `TokenRepository`, `UserService`, `AuthService`

**F12.S2** — As a developer, I want true end-to-end coverage so I catch integration bugs unit tests miss.
- [ ] F12.S2.T1 — `test/integration/user_api_test.go` (build tag `integration`, `testcontainers-go` for Postgres+Redis, exercises register→login→CRUD→logout)

**F12.S3** — As a developer, I want linting enforced so code quality stays consistent.
- [ ] F12.S3.T1 — `.golangci.yml` config (staticcheck, errcheck, gofmt, govet at minimum)

---

## F13 — Production Hardening

**F13.S1** — As an operator, I want login/register/refresh rate-limited so credential-stuffing and brute-force attacks are throttled.
*AC: N failed attempts per email/IP within a window returns 429, tracked in Redis with sliding TTL.*
- [ ] F13.S1.T1 — `internal/handler/http/rate_limiter.go`: Redis token-bucket middleware, applied to `/auth/*`
- [ ] F13.S1.T2 — Config knobs for limit/window; test with miniredis

**F13.S2** — As an admin, I want role-based access enforced so non-admins can't manage other users' accounts.
*AC: a non-admin calling `DELETE /users/:id` on someone else's account gets 403.*
- [ ] F13.S2.T1 — `domain/permissions.go`: role → permission mapping
- [ ] F13.S2.T2 — `internal/handler/http/authz_middleware.go`: `RequireRole(...)` / `RequireSelfOrRole(...)`
- [ ] F13.S2.T3 — Apply to admin-only and self-or-admin routes in `router.go`; middleware tests

**F13.S3** — As a compliance/security stakeholder, I want an audit trail of account changes.
*AC: register/update/password-change/delete/role-change each produce one immutable audit row with actor, action, target, timestamp.*
- [ ] F13.S3.T1 — `000003_create_audit_logs_table.up/down.sql`
- [ ] F13.S3.T2 — `domain/audit.go`: `AuditLog` entity + `AuditRepository` port
- [ ] F13.S3.T3 — `repository/postgres/audit_repository.go` + test
- [ ] F13.S3.T4 — Wire audit writes into `user_service.go`/`auth_service.go` mutating methods

**F13.S4** — As a developer, I want CI to catch regressions before merge.
*AC: PRs can't merge if lint, tests, or coverage gate fail.*
- [x] F13.S4.T1 — `.github/workflows/ci.yml`: lint → unit test → coverage gate → `govulncheck` → build → (on tag) image build/push
- [ ] F13.S4.T2 — Branch protection notes in `docs/SECRETS.md` or a `CONTRIBUTING.md`

**F13.S5** — As an operator, I want secrets kept out of source control and rotatable without a redeploy.
- [ ] F13.S5.T1 — `docs/SECRETS.md`: per-environment secrets strategy (dev `.env`, staging/prod via platform secret store)
- [ ] F13.S5.T2 — Confirm `config.go` reads only from env (no hardcoded fallbacks for secrets)

**F13.S6** — As a security-conscious operator, I want standard security headers and a strict CORS policy.
- [ ] F13.S6.T1 — `internal/handler/http/security_headers.go`: HSTS, `X-Frame-Options`, `X-Content-Type-Options`, CORS allowlist from config

**F13.S7** — As a developer, I want known-vulnerable dependencies and images caught automatically.
- [x] F13.S7.T1 — `govulncheck` step in CI (source deps)
- [ ] F13.S7.T2 — `trivy` image scan step in CI (container deps) + `make scan` target

**F13.S8** — As an operator, I want request traces across the service so I can debug latency/failures end to end.
- [ ] F13.S8.T1 — `pkg/tracing/tracing.go`: OpenTelemetry SDK + OTLP exporter, wired in `app.go`
- [ ] F13.S8.T2 — Confirm `context.Context` (already threaded through service/repository) carries span context

---

## Summary

| Feature | Stories | Tasks |
|---|---|---|
| F1 Foundation & Config | 3 | 9 |
| F2 Domain Layer | 2 | 4 |
| F3 PostgreSQL | 4 | 8 |
| F4 Redis | 3 | 5 |
| F5 JWT Utilities | 1 | 2 |
| F6 Business Services | 2 | 4 |
| F7 HTTP API | 6 | 10 |
| F8 Observability | 2 | 3 |
| F9 App Wiring | 2 | 2 |
| F10 Containerization | 2 | 4 |
| F11 API Docs | 1 | 1 |
| F12 Testing & Quality | 3 | 5 |
| F13 Production Hardening | 8 | 15 |
| **Total** | **39** | **72** |

Build order follows F1 → F2 → F3 → F4 → F5 → F6 → F7 → F8 → F9 → F10 → F11 → F12 → F13, matching ARCHITECTURE.md §9–10. Give the go-ahead and I'll work through this list, updating the task tracker as each item lands.
