<div align="center">

# User Management Microservice

A production-grade user management service built in Go — hexagonal architecture, PostgreSQL, Redis, JWT auth, and a CI/CD pipeline from day one.

[![CI](https://github.com/pramodlohar/user-management-service/actions/workflows/ci.yml/badge.svg)](https://github.com/pramodlohar/user-management-service/actions/workflows/ci.yml)
![Go Version](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)
![License](https://img.shields.io/badge/license-MIT-blue)

[Architecture](docs/ARCHITECTURE.md) · [Backlog](docs/BACKLOG.md) · [Decision Records](docs/DECISIONS.md) · [Local Setup](docs/SETUP.md)

</div>

---

## What this is

A REST API for account management — registration, login, profile CRUD, and session handling — built the way a real backend team would build it: clear layer boundaries, tests at every layer, a CI pipeline that actually gates merges, and every non-trivial technical choice written down with the alternatives that were considered and rejected.

It's deliberately over-engineered relative to what "just make a CRUD API" requires, on purpose — the goal is to demonstrate production practices (dependency inversion, structured config validation, security hardening, observability, documented trade-offs) in a codebase small enough to read end to end.

## Status

Actively being built, feature by feature, in the open. Current state:

| # | Feature | Status |
|---|---|---|
| F1 | Foundation & Configuration | ✅ Done |
| F2 | Domain Layer (Entities & Ports) | ✅ Done |
| F3 | PostgreSQL Persistence | ✅ Done |
| F4 | Redis Caching & Token Store | ⏳ Planned |
| F5 | JWT Token Utilities | ⏳ Planned |
| F6 | Business Logic Services | ⏳ Planned |
| F7 | HTTP API Layer | ⏳ Planned |
| F8 | Observability (Health & Metrics) | ⏳ Planned |
| F9 | Application Wiring & Bootstrap | ⏳ Planned |
| F10 | Containerization & Dev Tooling | 🟡 Partial (CI, Dockerfile, dev-only compose done) |
| F11 | API Documentation | ⏳ Planned |
| F12 | Testing, Mocks & Quality Gates | ⏳ Planned |
| F13 | Production Hardening | ⏳ Planned |

Full breakdown with individual tasks: [`docs/BACKLOG.md`](docs/BACKLOG.md).

## Tech stack

| Layer | Choice |
|---|---|
| Language | Go 1.26 |
| HTTP framework | [Gin](https://github.com/gin-gonic/gin) |
| Database | PostgreSQL (`pgx`/`sqlx`) |
| Migrations | `golang-migrate` |
| Cache & session store | Redis |
| Auth | JWT access + refresh tokens, bcrypt password hashing |
| Config | Stdlib, env-based, fail-fast validation |
| Logging | `log/slog`, JSON, request-ID correlated |
| Validation | `go-playground/validator` |
| Testing | stdlib `testing`, `testcontainers-go` for integration tests |
| CI/CD | GitHub Actions — lint, test, coverage gate, vulnerability scan, image build |
| Containers | Docker (multi-stage, distroless runtime) |

Every choice above — including the ones *not* made (an ORM instead of raw SQL, `zap` instead of `slog`, delegating auth to an external IdP) — is written up with reasoning and alternatives in [`docs/DECISIONS.md`](docs/DECISIONS.md).

## Architecture

Hexagonal / ports-and-adapters. Business logic depends only on interfaces it defines itself; nothing in the core imports Gin, `pgx`, or Redis directly.

```
domain/        entities + ports (interfaces) — the application core, zero framework imports
  ↑
service/       business logic — implements the driving ports, depends only on domain interfaces
  ↑
handler/       HTTP adapter (Gin) — implements nothing, calls service through its interface
repository/    persistence adapters (Postgres, Redis) — implement the driven ports
```

Full write-up, including the three rules that keep this real rather than nominal (interface-only wiring, cache-as-decorator, explicit DB-model mapping): [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Project layout

```
user-management-service/
├── cmd/server/            # entry point (main.go — lands in F9)
├── internal/
│   ├── app/                # dependency wiring
│   ├── config/              # env-based config, validated at startup      ✅
│   ├── domain/               # entities + repository/service interfaces   ✅
│   ├── handler/               # HTTP handlers, DTOs, middleware (Gin)
│   ├── service/                 # business logic / use cases
│   └── repository/                # Postgres + Redis adapters
├── pkg/
│   ├── logger/              # slog wrapper, request-ID correlation        ✅
│   ├── validator/            # request validation wrapper                ✅
│   └── jwtutil/                # JWT sign/verify
├── db/migrations/          # versioned SQL migrations (golang-migrate)
├── build/                  # Dockerfile, docker-compose.yml               🟡
├── .github/workflows/      # CI pipeline                                  ✅
└── docs/                   # architecture, backlog, decisions, setup
```

## Getting started

Prerequisites and full install steps (Go, PostgreSQL, Redis, CLI tools): [`docs/SETUP.md`](docs/SETUP.md).

```bash
git clone https://github.com/pramodlohar/user-management-service.git
cd user-management-service

cp .env.example .env
make tidy

# Postgres + Redis via Docker (recommended)
make docker-up

make test
```

`cmd/server` doesn't exist yet (that's F9), so there's no `make run` target that does anything meaningful yet — what you can build and test today is `internal/config`, `internal/domain`, `internal/repository/postgres`, `pkg/logger`, and `pkg/validator`. Apply migrations against the running Postgres container with `docker compose -f build/docker-compose.yml --profile tools run --rm migrate`.

## Common commands

```bash
make help              # list every available target
make test              # unit tests, race detector, coverage profile
make test-coverage     # tests + HTML coverage report
make lint              # golangci-lint
make check             # fmt + vet + lint + test — what CI runs, locally
make docker-up          # start Postgres + Redis
make migrate-up        # apply DB migrations (once db/migrations has any — F3)
```

## API (planned)

Once F7 lands, the service exposes:

| Method | Path | Description |
|---|---|---|
| POST | `/api/v1/auth/register` | Create an account |
| POST | `/api/v1/auth/login` | Exchange credentials for a token pair |
| POST | `/api/v1/auth/refresh` | Rotate a refresh token |
| POST | `/api/v1/auth/logout` | Revoke a refresh token |
| GET | `/api/v1/users/me` | Current user's profile |
| GET | `/api/v1/users/:id` | Get a user by ID |
| GET | `/api/v1/users` | List users (paginated) |
| PUT | `/api/v1/users/:id` | Update a profile |
| PATCH | `/api/v1/users/:id/password` | Change password |
| DELETE | `/api/v1/users/:id` | Deactivate an account |
| GET | `/healthz` | Liveness/readiness |
| GET | `/metrics` | Prometheus metrics |

Full contract, once written: `api/openapi.yaml` (F11).

## Documentation

| Doc | What's in it |
|---|---|
| [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) | Full architecture, directory layout, layering rules, auth/caching design |
| [`docs/BACKLOG.md`](docs/BACKLOG.md) | Every feature broken into stories and tasks, with progress checkboxes |
| [`docs/DECISIONS.md`](docs/DECISIONS.md) | ADR-style record of every technology choice, with alternatives considered and rejected |
| [`docs/SETUP.md`](docs/SETUP.md) | Local environment setup: Go, PostgreSQL, Redis, CLI tools |

## License

MIT — see [`LICENSE`](LICENSE).

## Author

**Pramod** — built as a hands-on demonstration of production Go service design.
