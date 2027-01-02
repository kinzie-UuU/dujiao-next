# UuUAiGC

UuUAiGC is a digital goods e-commerce platform. This repository contains the Go backend,
the customer storefront, and the admin panel.

## Tech Stack

| Layer | Stack |
| --- | --- |
| Backend | Go 1.26 · Gin · GORM · SQLite / PostgreSQL |
| Auth | JWT (separate admin / user realms) · Casbin RBAC · TOTP 2FA |
| Async | asynq on Redis (optional — the server runs without it) |
| Config | Viper (`config.yml`) |
| Frontend | Vue 3 · Vite · TypeScript · Tailwind CSS v4 · pnpm 10 |
| Admin UI | shadcn-vue / reka-ui |

## Repository Layout

```
.
├── cmd/server/               # entry point; also hosts the `admin` operator subcommands
├── internal/
│   ├── app/                  # composition root
│   │   ├── container/        # dependency-injection container
│   │   ├── httpserver/       # Gin router, route groups, middleware
│   │   └── jobs/             # asynq worker service and consumers
│   ├── bootstrap/            # per-module wiring (adapters.go + wiring.go)
│   ├── modules/              # business modules, organized by domain
│   ├── workflows/            # use cases that span several modules
│   ├── platform/             # framework-facing infrastructure
│   │   ├── database/gormdb/  # connection, auto-migration
│   │   └── http/             # response envelope, Gin helpers
│   ├── shared/               # dependency-free primitives (money, jsonmap, serial …)
│   ├── authz/                # Casbin RBAC: policy model, built-in role seeds
│   ├── web/                  # SPA embedding and mounting (build-tag gated)
│   ├── architecture/         # architecture guard tests — no production code
│   ├── cache/ config/ constants/ crypto/ i18n/ logger/ queue/ version/
│   └── admincmd/ htmltext/ persistence/ telegramidentity/ testkit/ upstream/
├── frontend/
│   ├── admin/                # admin panel SPA        (dev :5174)
│   └── user/                 # customer storefront SPA (dev :5173)
├── config.yml.example
├── Dockerfile                # API image with worker support
└── .goreleaser.yaml
```

Runtime directories created on first start: `db/` (SQLite), `uploads/`, `logs/`.

## Architecture

A modular monolith. Each domain under `internal/modules/<name>/` is a vertical slice with its
own layers:

| Layer | Holds | May import |
| --- | --- | --- |
| `domain/` | entities, value objects, business invariants | nothing from the other layers |
| `application/` | use cases, port interfaces | `domain`, `contract` |
| `infrastructure/` | GORM stores, gateways, queue adapters | `domain`, `application` ports |
| `transport/` | HTTP handlers, presenters | `application` contracts |
| `contract/` | port interfaces the application layer depends on, and the module's public surface for other modules | — |

Tests in `internal/architecture/` check the following import rules.

- `domain` must not reach into `application`, `infrastructure`, or `transport`
- `application` must not import Gin or asynq — no transport libraries in use cases
- only a module's `infrastructure/gormstore` adapter may import GORM
- `transport` depends on application contracts, never on concrete stores
- `internal/shared` stays free of modules, GORM, Gin, and asynq
- `internal/platform` must not depend on business modules

Run these checks with `go test ./internal/architecture/...`.

Modules never import each other's internals — they talk through `contract/`, and the wiring
lives in `internal/bootstrap/<module>/`.

### RBAC

Every `/api/v1/admin/...` route passes through Casbin. The permission catalog is generated
from the live route table, but the **built-in roles are hand-maintained** in
`internal/authz/bootstrap.go`. Adding an admin route without adding it to a role seed leaves
that route reachable only by the super admin. `internal/app/httpserver/rbac_coverage_test.go`
checks that every registered route is covered.

### Signed integration headers

For upstream requests and fulfillment callbacks, send `UuUAiGC-Api-Key`,
`UuUAiGC-Timestamp` and `UuUAiGC-Signature`. Channels use `UuUAiGC-Channel-Key`,
`UuUAiGC-Channel-Timestamp` and `UuUAiGC-Channel-Signature`. Send one complete set.
Mixed, incomplete, retired and repeated fields are rejected. Signature computation,
the timestamp window and replay protection are unchanged. Each outbound request
uses the current headers without negotiation or fallback. Remove the obsolete
header-origin environment settings and verify both directions with each peer
before upgrading, including pending callbacks. Other providers retain their own
authentication formats.

### Upgrading existing installations

Back up and verify the database before upgrading. With writes stopped, check
stored connection protocols and the SQL column default. Migrate a retired
standard connection to `uuuaigc` only after the peer supports the current
headers. Keep unverified connections offline. Startup preserves existing SQL
defaults. New standard connections use `uuuaigc`.

Set `database.dsn` or `DATABASE_DSN` to the verified database path. On an
unconfigured SQLite installation the server allows a fresh directory or a
nonempty regular `./db/uuuaigc.db` with its SQLite sidecar files. An ambiguous
directory stops startup. Restore older backups offline, including the matching
SQLite journal files, and verify the selected path before starting any writer.
Set `app.totp_issuer` to `UuUAiGC` for the new default, preserving custom issuers.

## Build Tags

| Tag | Effect |
| --- | --- |
| *(none)* | API only. No SPAs mounted — the default for local development. |
| `fullstack` | Embeds `internal/web/dist/{admin,user}` into the binary via `go:embed`. |
| `release` | Production behavior for outbound URL building. |

`go:embed all:dist/admin all:dist/user` requires **both** directories to exist, so a
`fullstack` build fails outright if the frontends were not built first. A plain `go build`
does not compile `embed_fullstack.go` — after touching `internal/web/`, verify with
`go build -tags release,fullstack ./cmd/server`.

## Run Modes

```bash
./uuuaigc                 # all    — HTTP server + background worker (default)
./uuuaigc -mode api       # HTTP server only
./uuuaigc -mode worker    # background worker only
```

Operator subcommands ship in the same binary, so a container needs no extra tooling:

```bash
./uuuaigc admin list-admins
./uuuaigc admin reset-password
./uuuaigc admin reset-2fa
```

## Frontend Notes

Build the two Vite SPAs separately. The following mount rules apply to optional builds with the `fullstack` tag.

**Mount points.** The storefront is served at `/`; the admin panel at `web.admin_path`
(default `/admin`). `/api`, `/uploads`, and `/health` are reserved prefixes — an unmatched
path under them returns 404 instead of falling through to the SPA shell. Adding a new
top-level backend prefix means updating `reservedPaths` in `internal/web/handler.go`.

**Admin base path.** The full-stack build injects a base URL placeholder that the server
rewrites on startup using `web.admin_path`. Follow these rules for navigation.

- native `<a href>` and `window.location` navigation must go through `adminUrl()` in
  `src/utils/adminBase.ts`
- `<router-link :to>` and `router.push()` must **not** — vue-router already carries the base,
  and prefixing again yields `/admin/admin/...`

**Storefront templates.** The customer frontend ships more than one look, selected by the
`storefront_template` site setting (`classic`, `vault`). Template pages live in
`src/templates/<name>/` and fall back to `src/views/` when a page has no template-specific
version; see `src/templates/registry.ts`. Append `?template=vault` to preview one locally.

**i18n.** Both frontends and all API responses are localized — Simplified Chinese, Traditional
Chinese, and English. Do not hard-code user-facing strings on either side.

## Local Development

Use the Go version in [go.mod](go.mod), Node.js 24 and Corepack. Run the commands from the
repository root. Each frontend pins its own pnpm version in `package.json`.

### Configure a local instance

Start with [config.yml.example](config.yml.example). Keep existing configuration files
and credentials private.

```bash
test -e config.yml || cp config.yml.example config.yml
```

Before the first launch, set `app.secret_key`, `jwt.secret`, and `user_jwt.secret` to three
distinct random values. Run `openssl rand -hex 32` separately for each one. The server
rejects weak, duplicate, or placeholder secrets. Keep the encryption key stable for an
existing database.

Use `server.host: 127.0.0.1` for local development. The example uses SQLite and enables
Redis for caching and background jobs. If developing without Redis, set both
`redis.enabled` and `queue.enabled` to `false` and use API mode. To create a local admin
on first launch, set `bootstrap.default_admin_username` and `bootstrap.default_admin_password`.
A blank password skips admin creation.

### Install dependencies

```bash
go mod download
(cd frontend/user && corepack pnpm install --frozen-lockfile)
(cd frontend/admin && corepack pnpm install --frozen-lockfile)
```

### Start the development servers

Run each command in its own terminal. Both frontends proxy `/api` and `/uploads` to
`localhost:8080`. The storefront also proxies `/sitemap.xml` and `/robots.txt`.

```bash
go run ./cmd/server -mode api              # backend on port 8080
(cd frontend/user && corepack pnpm run dev)   # storefront on port 5173
(cd frontend/admin && corepack pnpm run dev)  # admin on port 5174
```

Check the running API with `GET /health`.

## Building the API

Docker and GoReleaser build the API with the `release` tag. Deploy the storefront and
admin panel separately. Route API requests, uploads, health checks, and any backend
endpoints such as the sitemap to the Go server. Check both frontends through the proxy
before switching traffic. Keep the default run mode for a combined HTTP and worker process.

```bash
CGO_ENABLED=0 go build -trimpath -tags release -o uuuaigc ./cmd/server
```

## Optional Full-Stack Build

Install the dependencies above, then run the following in a clean checkout. Start with an
empty `internal/web/dist` directory to avoid embedding stale bundles. The admin build needs
`build:fullstack` so that custom `web.admin_path` settings work.

```bash
(
  set -e
  (cd frontend/admin && corepack pnpm run build:fullstack)
  (cd frontend/user && corepack pnpm run build)
  mkdir -p internal/web/dist
  cp -R frontend/admin/dist internal/web/dist/admin
  cp -R frontend/user/dist internal/web/dist/user
  go build -tags release,fullstack -o uuuaigc ./cmd/server
)
```

Use the configuration above and choose a [run mode](#run-modes).

## Testing

```bash
go test ./...
go test ./internal/architecture/...
go test ./internal/modules/order/...
(cd frontend/user && corepack pnpm run test)
(cd frontend/admin && corepack pnpm run test)
```

## Notes on Data Access

SQLite runs with `MaxOpenConns=1`. A store opens a transaction through
`WithinTransaction(func(tx contract.Transaction) error)`, and every query inside the closure
must go through that `tx` handle or a store bound to it via `WithTx(tx)`. Reaching for the
global DB handle instead asks for a second connection that will never be granted, deadlocking
the process — including indirectly, by calling a service that queries on its own. Read any
settings you need *before* opening the transaction, and keep outbound HTTP calls (payment
gateways and the like) outside it.

## License and Attribution

See the [original authors and contributors](testsupport/retired/NOTICE.md) for attribution.
See [LICENSE](LICENSE) for the GNU General Public License, version 3.
