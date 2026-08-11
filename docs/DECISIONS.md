# Architecture & Technology Decisions

ADR-style record of every major choice made for the User Management Microservice: what was picked, why, and — per your ask — at least two market alternatives that were deliberately **not** picked at this stage, with the reasoning, so you can defend the choices (and show awareness of the trade space) in an interview.

Format per entry: **Decision** → **Why** → **Alternatives considered but not chosen**.

---

## ADR-001: Architecture style — Hexagonal / Clean Architecture

**Decision:** Ports-and-adapters layering (`domain` → `service` → `handler`/`repository`), dependency rule enforced inward.

**Why:** Business logic (`service`) is testable with zero DB/HTTP/Redis in the loop; swapping Postgres for another store, or Gin for another framework, touches only the adapter layer. For a service that's explicitly meant to look "production-grade" in review, demonstrating DIP discipline is the single highest-leverage architectural choice.

**Alternatives considered:**
1. **Traditional layered/N-tier (Controller → Service → DAO, no interfaces at the boundary)** — simpler to write initially, less boilerplate (no interface + struct per component), but couples business logic directly to `*sql.DB`/ORM types, making unit tests require a real or heavily-mocked DB. Common in smaller CRUD services where the extra abstraction doesn't pay for itself.
2. **Vertical Slice Architecture (feature-folder, e.g. `features/register/`, `features/login/`, each owning its own handler+logic+query)** — optimizes for changing one feature without touching shared layers, popular in .NET/MediatR-style codebases. Rejected here because a single-entity service (User) doesn't have enough feature divergence to justify per-slice duplication; the payoff grows with feature count, not entity count.

---

## ADR-002: Web framework — Gin

**Decision:** Gin for HTTP routing/middleware.

**Why:** Explicitly requested; also the most widely adopted Go web framework, large middleware ecosystem, minimal performance overhead over stdlib `net/http`.

**Alternatives considered:**
1. **Echo** — near-identical feature set and performance to Gin, arguably cleaner middleware signature and built-in request binding/validation. Not chosen because Gin has a larger community/job-market footprint, which matters for a "portfolio-grade" project meant to be broadly legible.
2. **Fiber** — built on `fasthttp` instead of `net/http`, faster in benchmarks, Express.js-like API. Rejected because `fasthttp` breaks compatibility with some standard-library-based middleware (e.g. `net/http`-based OpenTelemetry instrumentation, `context.Context` request lifecycle assumptions), which matters once tracing/observability tooling is added.
3. **Standard library `net/http` + `chi` router** — zero framework lock-in, `chi` is a thin, idiomatic router that composes well with stdlib middleware and is often preferred in "boring is good" production shops. A legitimate alternative to Gin for exactly this kind of service; not chosen only because the brief specified Gin.

---

## ADR-003: Primary datastore — PostgreSQL

**Decision:** PostgreSQL for user records, refresh tokens (backup), audit logs.

**Why:** User data is inherently relational (uniqueness constraints on email, foreign keys from audit/tokens to users), needs strong consistency for auth-critical writes, and Postgres gives ACID transactions, mature migration tooling, and JSONB if semi-structured fields are ever needed.

**Alternatives considered:**
1. **MySQL/MariaDB** — equally viable relational option, slightly larger installed base in some shops. Not chosen because Postgres has stronger native support for the JSONB/array types likely useful for audit metadata, and generally richer constraint/CHECK support out of the box.
2. **MongoDB (document store)** — schema flexibility, easy horizontal sharding. Rejected because user-management data is exactly the case relational integrity was built for (unique email constraint, foreign-keyed audit trail, referential integrity between users and tokens) — modeling that in Mongo means re-implementing constraints in application code that Postgres gives for free.

---

## ADR-004: DB access — `pgx`/`sqlx` (raw SQL) over an ORM

**Decision:** Hand-written SQL via `sqlx`/`pgx`, mapped through `models.go`.

**Why:** Full control over generated queries (important for auth-path performance and index usage), no N+1 surprises, migrations stay explicit and reviewable in `db/migrations/`.

**Alternatives considered:**
1. **GORM** — fastest to prototype with, auto-migration, large community. Not chosen because ORMs tend to obscure the actual SQL being run (a real cost when optimizing the login/lookup hot path), and auto-migrate is generally considered unsafe for production schema changes compared to versioned migration files.
2. **sqlc (SQL-in, typed-Go-out code generation)** — arguably the best of both worlds: you write real SQL, it generates type-safe Go. Seriously worth considering as a follow-up; not chosen for the initial architecture only to keep the toolchain surface smaller for a first production pass — but this is the alternative most likely to be adopted if the team decided raw `sqlx` boilerplate becomes a maintenance drag.

---

## ADR-005: Migration tool — `golang-migrate`

**Decision:** `golang-migrate/migrate`, versioned `.up.sql`/`.down.sql` pairs.

**Why:** Database-agnostic, CLI + library usage, plays well with the `db/migrations/` layout, widely used so onboarding cost is low.

**Alternatives considered:**
1. **goose** — simpler CLI, supports Go-based migrations (not just SQL) for cases needing procedural logic during migration. Not chosen because pure-SQL migrations are more portable and easier to review in PRs than Go-code migrations.
2. **Atlas** — declarative schema-as-code (define desired end state, it diffs and generates migrations), increasingly popular, strong drift-detection. Not chosen for v1 to keep the mental model simple (imperative up/down scripts are what most engineers already know), but it's a credible upgrade path once schema changes become frequent enough that hand-writing diffs gets tedious.

---

## ADR-006: Cache & session store — Redis

**Decision:** Redis for user read-cache (decorator pattern) and refresh-token store.

**Why:** Sub-millisecond reads, native TTL (fits both cache expiry and token expiry semantics), atomic operations for token rotation, and it lets the service stay horizontally scalable (no in-memory session state pinned to one instance).

**Alternatives considered:**
1. **Memcached** — simpler, slightly lower memory overhead for pure key-value caching. Not chosen because it lacks Redis's data structures (needed for things like sorted sets if rate-limiting windows get more sophisticated) and has no built-in persistence, which matters for the refresh-token store (losing it on restart forces every user to re-login).
2. **In-process cache (e.g. `ristretto`/`sync.Map` with TTL)** — zero network hop, fastest possible reads. Rejected because it breaks the moment you run more than one service replica — each instance would have its own cache/token view, defeating the purpose of centralized logout/revocation. Only viable for single-instance deployments.

---

## ADR-007: Authentication mechanism — Stateless JWT (access + refresh) with Redis-backed revocation

**Decision:** Self-issued JWT access tokens (15 min) + opaque refresh tokens tracked in Redis (7 day, rotated on use).

**Why:** Stateless access-token verification (no DB hit per request), while still supporting logout/revocation via the refresh-token side — a common middle ground between pure stateless JWT (can't revoke) and pure server-side sessions (DB/Redis hit on every request).

**Alternatives considered:**
1. **Server-side sessions with an HTTP-only cookie + session store (Redis/DB)** — simpler mental model, instantly revocable, no token-expiry edge cases. Rejected as the default because it requires a store lookup on every authenticated request (higher latency at scale) and is more awkward for non-browser clients (mobile apps, service-to-service calls) than a bearer token.
2. **PASETO tokens instead of JWT** — same stateless-token idea, but avoids JWT's well-documented footguns (`alg: none`, algorithm-confusion attacks) by design. A genuinely stronger choice from a pure security standpoint; not chosen because JWT's ecosystem/tooling/library maturity in Go is still ahead of PASETO's, and the footguns are avoidable with correct library usage (fixed algorithm, no `alg` trust from the token itself).
3. **Delegate entirely to an external IdP (Auth0/Keycloak/Okta) as OAuth2/OIDC — this service becomes a resource server only** — removes password storage/hashing and login/register logic from this codebase entirely, offloads MFA/social login/breach-password-detection to a specialist product. This is genuinely the more "enterprise production-grade" answer for a greenfield company; not chosen here because the goal was to build and demonstrate the auth logic itself (this being a portfolio/interview-prep project), and it introduces an external dependency. Worth naming explicitly in an interview as the trade-off you're aware of.

---

## ADR-008: Password hashing — bcrypt

**Decision:** bcrypt, cost factor 12.

**Why:** Battle-tested, built into `golang.org/x/crypto`, adaptive cost, no config footguns.

**Alternatives considered:**
1. **argon2id** — winner of the Password Hashing Competition, generally considered the current best practice, resistant to GPU/ASIC cracking via tunable memory-hardness. Arguably the stronger technical choice; not chosen as the default only because it requires tuning three parameters (memory, iterations, parallelism) correctly for your hardware, whereas bcrypt's single cost factor is harder to misconfigure. A reasonable answer to "what would you change" in an interview is "swap to argon2id."
2. **scrypt** — also memory-hard, predates argon2. Rejected in favor of argon2id/bcrypt because it's seen less recent cryptographic scrutiny and has fewer well-maintained Go libraries than either alternative.

---

## ADR-009: Logging — `log/slog` (stdlib)

> **Revised during F1 implementation.** Originally specified `zap`; switched to `log/slog` before any code was written. Rationale below.

**Decision:** Go's standard-library `log/slog`, wrapped in `pkg/logger`, with request-ID correlation carried on `context.Context`.

**Why:** Structured JSON logging with zero external dependencies. Since the project targets Go 1.26, `slog` is fully mature, and keeping the logging package dependency-free means `pkg/logger` can be imported by anything without pulling a transitive tree along. Performance is more than adequate for a service whose bottleneck is Postgres round-trips, not log encoding. The wrapper design means swapping to `zap` later is a change in one file — the rest of the codebase only sees `*slog.Logger`.

**Alternatives considered:**
1. **Uber's `zap`** — the original choice, and still the fastest structured logger in Go, with a richer ecosystem (sampling, custom encoders). Not chosen because the allocation advantage is irrelevant at this service's log volume, and it costs a dependency in a package meant to be broadly importable. Worth revisiting if log volume ever becomes a measured bottleneck.
2. **`zerolog`** — comparable performance to `zap`, arguably a cleaner API, zero-allocation JSON encoding. Not chosen for the same reason as `zap`: no measurable benefit here to justify a dependency over the stdlib.

---

## ADR-010b: Config loading — stdlib, no library

> **Revised during F1 implementation.** Originally specified `envconfig`/`viper`; implemented dependency-free. Supersedes the choice in ADR-010 below, which is retained for the alternatives discussion.

**Decision:** Hand-rolled loader in `internal/config` using `os.Getenv` plus typed helpers, aggregating every validation failure via `errors.Join`.

**Why:** The service reads roughly twenty environment variables from exactly one source. A config library's value is in multi-source precedence (files, flags, remote, env) and automatic struct binding — neither of which is needed here. Going dependency-free bought two things a library would not have given: every configuration problem is reported in a single startup error rather than one per restart, and cross-field rules that no tag syntax expresses cleanly (refresh TTL must exceed access TTL; the two JWT secrets must differ; idle pool must not exceed open pool; production forbids `sslmode=disable` and short secrets). Total cost is about 120 lines, fully unit-tested.

**Alternatives considered:**
1. **`viper`** — the default reach in the Go ecosystem, handles files/env/flags/remote with precedence. Not chosen because it is a large dependency for a single-source use case, and its `Get*` API returns zero values for missing keys rather than errors, which pushes required-field validation back onto you anyway. The right choice the moment config needs to come from a YAML file or Consul as well as the environment.
2. **`kelseyhightower/envconfig` / `caarlos0/env`** — small, tag-driven struct binding, much lighter than `viper`. Genuinely close to the right answer here; not chosen because tag-driven binding covers per-field parsing but not the cross-field and environment-conditional rules above, so the validation code would have been written regardless — leaving the library responsible only for the easy half.

---

## ADR-010: Configuration — env-var struct binding (`envconfig`/`viper`)

**Decision:** Typed config struct populated from environment variables, validated at startup.

**Why:** 12-factor-app compliant, trivial to override per environment (local/staging/prod/CI) without code changes, works identically in Docker/K8s.

**Alternatives considered:**
1. **`koanf`** — more modular than `viper` (pull in only the parsers/providers you need), lighter dependency footprint, growing adoption as a `viper` alternative. Not chosen because `viper`'s ubiquity means more examples/Stack Overflow coverage for a project meant to be broadly reviewable.
2. **Plain `os.Getenv` + manual parsing, no library** — zero dependencies, full control. Rejected because it pushes validation/defaulting logic to be hand-rolled and easy to get subtly wrong (e.g., forgetting to validate a required var), which a config-library pattern handles uniformly.

---

## ADR-011: Request validation — `go-playground/validator`

**Decision:** Struct-tag-based validation wrapped in `pkg/validator`.

**Why:** De facto standard in the Gin ecosystem (Gin's own binding uses it under the hood), declarative, low boilerplate per DTO.

**Alternatives considered:**
1. **`ozzo-validation`** — code-based (not tag-based) validation rules, arguably more readable for complex cross-field validation logic, avoids struct-tag string-parsing overhead. Not chosen because tag-based validation is more concise for the mostly-simple field rules (`required`, `email`, `min=8`) this service needs.
2. **Hand-written validation functions per DTO** — maximum control, zero magic. Rejected as the default because it doesn't scale well past a handful of fields and duplicates logic that a validation library centralizes — but it's a reasonable choice to point to for one or two fields with genuinely unusual business rules that don't fit tag syntax.

---

## ADR-012: Testing/mocking — testify + mockery-generated mocks

**Decision:** `testify` (`assert`/`require`/`mock`) plus `mockery`-generated mocks of `domain` interfaces.

**Why:** Generated mocks stay in sync with interface changes automatically (`make mocks`), `testify` assertions read close to plain English, minimal hand-written boilerplate per test.

**Alternatives considered:**
1. **`gomock` (`go.uber.org/mock`)** — comparable code-gen approach, arguably stricter call-order/expectation semantics. Not chosen because `mockery`'s generated mocks integrate slightly more naturally with `testify`'s `mock.Mock` embedding, avoiding a second assertion-style dependency in the same test files.
2. **Hand-written fakes (manually implement each interface with a struct, no code-gen)** — no code-gen step, full control, sometimes preferred in small codebases. Rejected as the default because every interface change requires manually updating every fake; not worth it once the interface surface (4+ ports) is as large as it is here.

---

## ADR-013: Metrics — Prometheus

**Decision:** Prometheus client library, `/metrics` exposition endpoint.

**Why:** Industry-standard pull-based metrics, pairs directly with Grafana, zero-cost if nothing scrapes the endpoint, no external metrics backend dependency to run the service locally.

**Alternatives considered:**
1. **OpenTelemetry Metrics (OTLP push to a collector)** — unifies metrics with the tracing setup already planned (ADR on tracing below) under one SDK/exporter, push-based so it works even without something scraping you. Genuinely a strong "do it once, do it right" alternative; not chosen as the initial default because Prometheus's pull model + `/metrics` endpoint is simpler to demo/verify locally with zero extra infrastructure (`curl localhost:8080/metrics` vs. standing up a collector).
2. **StatsD/Datadog agent (push-based, vendor SDK)** — turnkey if the company already runs Datadog, rich out-of-the-box dashboards. Rejected as a default because it couples the service to a specific paid vendor; Prometheus's format is the more portable/vendor-neutral baseline.

---

## ADR-014: Containerization — Docker

**Decision:** Multi-stage Dockerfile, `docker-compose` for local app+Postgres+Redis.

**Why:** Universal tooling, every CI/CD platform and cloud runtime supports Docker images natively, `docker-compose` gives a one-command local environment matching production topology closely enough.

**Alternatives considered:**
1. **Buildpacks (Cloud Native Buildpacks / `pack build`) or `ko` (Go-specific, no Dockerfile at all)** — `ko` in particular is popular in the Go community: it builds a minimal, reproducible container directly from `go build` output with no Dockerfile to maintain and typically smaller/more secure images (no shell, no package manager). A legitimate "more Go-idiomatic" alternative; not chosen because a plain Dockerfile is more universally understood in interviews/code review and easier to customize (entrypoint script running migrations before start).
2. **Podman** — daemonless, rootless-by-default, drop-in CLI-compatible with Docker. Rejected as the default only because Docker's ecosystem (Compose, Desktop, CI runner support) is still more universally available; Podman is a reasonable security-motivated substitution with near-zero workflow change.

---

## ADR-015: Rate limiting — in-app Redis token-bucket middleware

**Decision:** Rate limiting implemented as Gin middleware, backed by Redis, scoped to `/auth/*`.

**Why:** No extra infrastructure component required beyond Redis (already in the stack for caching/tokens); limits are enforceable per-email as well as per-IP, which a network-edge limiter typically can't do (it doesn't see the request body).

**Alternatives considered:**
1. **API Gateway / edge rate limiting (Kong, Envoy, NGINX `limit_req`, or a cloud load balancer's built-in limiter)** — offloads the concern entirely from application code, scales independently of the app, protects against volumetric abuse before it even reaches the service. The more "enterprise" answer; not chosen as the sole mechanism because edge limiters typically only see IP/path, not payload fields like `email`, so app-level limiting is still needed for credential-stuffing specifically — in a real production rollout you'd likely run both, layered.
2. **Cloudflare / managed WAF rate limiting** — turnkey, handles distributed attacks the app-level limiter can't (limiting is per-instance unless coordinated, though Redis-backed here does coordinate across replicas). Not chosen as a dependency for this project since it requires being fronted by that specific vendor; the Redis-backed approach stays infrastructure-agnostic.

---

## ADR-016: RBAC enforcement — custom middleware + role field (not a policy engine)

**Decision:** `Role` field on `User`, checked via `RequireRole(...)`/`RequireSelfOrRole(...)` Gin middleware.

**Why:** Two to three roles (`user`, `admin`) don't justify the operational overhead of a full policy engine; middleware checks are simple to read, test, and reason about.

**Alternatives considered:**
1. **Casbin** — mature Go policy-engine library, supports RBAC/ABAC/ACL models declaratively via policy files, scales cleanly if the permission model grows complex (resource-level permissions, hierarchical roles). Not chosen initially because it's meaningful added complexity/dependency for a two-role system; the natural point to switch is when you need more than "is this user an admin or is this their own resource."
2. **Open Policy Agent (OPA/Rego)** — decouples authorization policy from application code entirely (policies live and are tested/versioned separately, can be shared across multiple services). The strongest choice for a multi-service org with a central policy team; not chosen here because it's a whole extra system to run (OPA server or embedded WASM eval) for a single service with a simple role model — clear overkill at this scale, but the right answer to name if asked "how would this evolve in a microservices org."

---

## ADR-017: OIDC / OAuth2 — deferred, not integrated in this phase

**Decision:** Not integrated yet. Current design keeps self-issued JWT via email+password. This was an open question you flagged; documenting the trade-off explicitly rather than silently deciding.

**Why (for keeping it out of scope now):** Building auth from first principles (password hashing, JWT issuance, refresh rotation, revocation) is the part of this project most worth demonstrating hands-on for a portfolio/interview context. Delegating identity entirely to a third party would remove that code from the project.

**Alternatives considered (i.e., what you'd actually pick in a real company, and when):**
1. **OAuth2/OIDC client for social login (Login with Google/GitHub/Microsoft), layered on top of the existing email/password flow** — lowest-friction addition: this service still issues its own session JWT after the external provider confirms identity via the authorization-code+PKCE flow. The natural next step if you want to demonstrate OIDC without ripping out existing auth — worth a follow-up ADR the moment you're ready to build it.
2. **Full delegation to an external IdP (Auth0, Okta, Keycloak) — this service becomes a resource server, validating tokens via JWKS** — the standard "real production company" answer once you have more than one internal service needing auth, or need SSO/MFA/compliance features you don't want to build yourself. Not chosen here because it removes the auth implementation from this codebase; the right call to make once user-management stops being a standalone learning project and starts being one of several services behind a shared identity boundary.
3. **(Considered and explicitly ruled out, not just deferred) Building this service itself into a full OIDC Authorization Server** — issuing ID tokens, running an authorization-code/PKCE flow, `/.well-known/openid-configuration`, consent screens. This is a substantial, security-critical undertaking (correctly implementing the OIDC spec is its own multi-month project) that in virtually every real company is solved by adopting a dedicated product (Keycloak, Ory Hydra, Zitadel) rather than hand-rolling — good to state plainly in an interview that you know *not* building this yourself is the correct call, not a shortcut.

---

## ADR-018: Redis client library — `redis/go-redis/v9`

**Decision:** `github.com/redis/go-redis/v9`, wrapped in `internal/repository/redis.Client`.

**Why:** The de facto standard Go Redis client — actively maintained (now under the official Redis org, having absorbed the original community project), full command coverage including the pipelining used in `TokenStore.Save`, native `context.Context` support throughout, and a `Nil` sentinel error that maps cleanly onto `domain.ErrUserNotFound`/`domain.ErrTokenNotFound` the same way `sql.ErrNoRows` does for Postgres.

**Alternatives considered:**
1. **`gomodule/redigo`** — the older, longer-established Go Redis client, still widely used in existing codebases. Not chosen for new code: its API predates `context.Context` (timeouts are handled via connection-level deadlines rather than per-call contexts), and command calls are stringly-typed (`conn.Do("SET", key, val)`) rather than method calls with compile-time-checked signatures. `go-redis` catches a mistyped command at compile time; `redigo` catches it at runtime.
2. **Direct RESP protocol implementation** — write a minimal Redis client by hand, since this service only actually uses `GET`/`SET`/`DEL`/`SADD`/`SMEMBERS`/`SREM`/`EXPIRE`/`TTL` and a pipeline. Rejected as needless reinvention: `go-redis` correctly handles the parts a hand-rolled client would get wrong first — connection pooling, pipelining edge cases, RESP2/RESP3 protocol negotiation, reconnection — for a service where Redis is infrastructure, not the product being built.

---

## ADR-019: Redis test double — `miniredis`, not a live container

**Decision:** `github.com/alicebob/miniredis/v2`, an in-process fake Redis server, for `cached_user_repository_test.go` and `token_store_test.go`. `go-sqlmock` (ADR referenced under F3) plays the same role for Postgres.

**Why:** These are unit tests of *this package's logic* — cache-key construction, invalidation-on-write, TTL handling, the reverse-index bookkeeping in `TokenStore` — not tests of Redis itself. `miniredis` implements the real RESP protocol in-process, so `go-redis` talks to it exactly as it would a real server (including `SADD`/`TTL`/pipelining semantics), but a test suite run needs no Docker daemon, no network, and finishes in milliseconds rather than however long container startup takes. `miniredis.RunT(t)` also ties the fake server's lifecycle to the test via `t.Cleanup`, so there's no server to forget to tear down.

**Alternatives considered:**
1. **A real Redis container via `testcontainers-go`** — genuinely the *more* correct choice for catching version-specific Redis behavior a fake might not replicate exactly. This is why `docs/BACKLOG.md`'s F12 (Testing, Mocks & Quality Gates) already scopes a separate `test/integration` suite using `testcontainers-go` for true end-to-end coverage — the two are complementary, not competing: fast in-process fakes for unit-level logic here, real containers for integration-level confidence later. Using only containers for every test would make the everyday `make test` loop slow enough to change how people actually run it.
2. **Hand-rolled in-memory fake behind a narrower interface** (e.g., a `map[string]string` with a bespoke `Get`/`Set`) — avoids the `miniredis` dependency entirely. Rejected because `TokenStore` specifically depends on Redis-native behaviors (`SADD`/`SMEMBERS` as a set, `TTL` returning actual remaining expiry, `Expire` resetting it) that a bespoke map-based fake would have to reimplement piece by piece, arriving at a worse, less-trustworthy version of exactly what `miniredis` already is.

---

## How to use this in an interview

For each decision, the strongest answer format is: "I chose X because [constraint/goal]. I considered Y and Z; I'd revisit toward Y if [condition changes, e.g. scale, team size, compliance requirement]." That shows the choice was reasoned against trade-offs, not just "what I already knew."
