# Local Development Setup

Prerequisites for building and running this service on macOS. Two paths are given for Postgres/Redis — pick one. Everything else (Go, migrate CLI, golangci-lint, mockery) is needed regardless of which path you choose.

Where a version is pinned, it matches what `go.mod`, `ci.yml`, or `build/Dockerfile` already expect — install a mismatched version and something will pass locally but fail in CI, or vice versa.

---

## 1. Go toolchain — required

`go.mod` declares `go 1.26`. Install via Homebrew:

```bash
brew install go
go version   # must report go1.26.x
```

If you already have an older Go, `brew upgrade go`. Do not use `brew install go@1.22` or similar — that version is end-of-life (see the earlier discussion on the Dockerfile).

Add `$(go env GOPATH)/bin` to your `PATH` if it isn't already — that's where `go install`-ed tools (migrate, mockery, govulncheck) land:

```bash
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.zshrc
source ~/.zshrc
```

---

## 2. PostgreSQL + Redis — choose one path

### Option A — Docker Compose (recommended)

`build/docker-compose.yml` exists already, built ahead of schedule so local dev isn't blocked waiting for F10. It currently defines `postgres` and `redis` only — the `app` service is added once `cmd/server/main.go` exists (F9), since there's nothing to build into an image before then.

```bash
brew install --cask docker      # Docker Desktop, if not already installed
open -a Docker                  # start the daemon, first run only
docker --version
docker compose version
```

Start the stack from the repo root:

```bash
make docker-up      # docker compose -f build/docker-compose.yml up -d
```

Verify:

```bash
docker exec -it um-postgres psql -U postgres -d user_management -c '\conninfo'
docker exec -it um-redis redis-cli ping   # expect: PONG
```

Stop it with `make docker-down` (this also removes the volumes — use `docker compose -f build/docker-compose.yml stop` instead if you want to keep data between restarts).

Once migrations exist (F3), apply them with the one-shot `migrate` service, which only runs when explicitly asked for via its profile — it never runs on a plain `up`:

```bash
docker compose -f build/docker-compose.yml --profile tools run --rm migrate
```

### Option B — Native Homebrew install

Closer to a traditional local setup; more moving parts to keep updated yourself.

```bash
brew install postgresql@17
brew services start postgresql@17

brew install redis
brew services start redis
```

Create the app database and role:

```bash
createuser -s postgres 2>/dev/null || true   # skip if a postgres role already exists
createdb -O postgres user_management
psql -U postgres -d user_management -c '\conninfo'
```

Verify Redis:

```bash
redis-cli ping   # expect: PONG
```

To stop services later: `brew services stop postgresql@17` / `brew services stop redis`.

---

## 3. golang-migrate CLI — required for F3 onward

Needed for `make migrate-up` / `make migrate-down` / `make migrate-create`.

```bash
brew install golang-migrate
migrate -version
```

---

## 4. golangci-lint — required for `make lint`

Must match (or exceed) what `.golangci.yml` and `ci.yml` expect.

```bash
brew install golangci-lint
golangci-lint version
```

---

## 5. mockery — required from F12 onward (mock generation)

Not needed until the domain interfaces exist (F2) and mocks are generated (F12), but fine to install now.

```bash
brew install mockery
mockery --version
```

---

## 6. govulncheck — optional locally, already wired into `make scan`

No standalone install needed — `make scan` runs it via `go run`, which downloads it on first use. Install a persistent copy if you want it on `PATH`:

```bash
go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck -version
```

---

## 7. Trivy — optional, only needed to reproduce the CI image scan locally

```bash
brew install trivy
trivy --version
```

Run against a locally built image with `make docker-build && trivy image user-management-service:dev`.

---

## Verify everything at once

```bash
go version && \
migrate -version && \
golangci-lint version && \
mockery --version && \
docker --version && \
(pg_isready -h localhost -p 5432 || docker exec um-postgres pg_isready) && \
redis-cli ping
```

Then, from the repo root:

```bash
cp .env.example .env      # adjust DB_/REDIS_ credentials if you changed the defaults above
make tidy
make test
```

`make test` only exercises `internal/config`, `pkg/logger`, `pkg/validator` right now (F1) — none of it touches Postgres or Redis yet. Those become load-bearing starting F3/F4, but there's no harm having them running now so F2 → F13 don't stall on environment setup later.
