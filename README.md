# Relay

**A reliable webhook delivery service.** Ingest an event once; Relay delivers it
to every subscriber with retries, HMAC signatures, back-pressure and full
observability.

[![CI](https://github.com/spacehourse/relay/actions/workflows/ci.yml/badge.svg)](https://github.com/spacehourse/relay/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/spacehourse/relay)](https://goreportcard.com/report/github.com/spacehourse/relay)
[![Go Reference](https://pkg.go.dev/badge/github.com/spacehourse/relay.svg)](https://pkg.go.dev/github.com/spacehourse/relay)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](https://go.dev/doc/devel/release)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](./LICENSE)

---

## What problem does this solve

Every system eventually needs to tell other systems that something happened.
Doing that by hand means re-implementing the same hard problems over and over:

- The receiver is down → you need **retries with exponential backoff and jitter**
- You retried and gave up → you need a **dead letter queue**, not a silent drop
- The receiver needs to trust the payload → you need **HMAC signing**
- The same event arrived twice → you need **idempotency**
- One slow subscriber must not block the others → you need **per-endpoint concurrency control**
- It is 3 a.m. and deliveries are failing → you need **metrics, traces and alerts**

Relay implements all of it behind one HTTP call.

```http
POST /api/v1/events
Content-Type: application/json

{ "type": "invoice.paid", "payload": { "invoice_id": "in_8123" } }
```

```
202 Accepted
X-Request-Id: 7f3c1a9e2b4d4f6a8c0e1b2d3f4a5c6e
```

---

## Status

**Phase 0 of 10 complete** — service skeleton, HTTP lifecycle, CI.
See [ROADMAP.md](./ROADMAP.md) for the full build plan.

| Phase | Scope | Status |
|---|---|---|
| 0 | Service skeleton, config, logging, graceful shutdown, CI | ✅ done |
| 1 | Domain model + REST API (in-memory) | 🔜 next |
| 2 | PostgreSQL, migrations, repository, integration tests | ⬜ |
| 3 | Async delivery, outbox, retries, HMAC signing | ⬜ |
| 4 | Redis: caching, rate limiting, idempotency | ⬜ |
| 5 | Message queue, DLQ, load testing | ⬜ |
| 6 | Prometheus metrics + OpenTelemetry tracing | ⬜ |
| 7 | Auth: API keys, scopes, JWT | ⬜ |
| 8 | gRPC / Connect interface | ⬜ |
| 9 | Docker, CI/CD, OpenAPI | ⬜ |
| 10 | Docs, demo, deployment | ⬜ |

---

## Architecture

```mermaid
flowchart LR
    Client([Producer]) -->|POST /api/v1/events| API[Relay API]

    subgraph API_BOX[Relay API]
        API --> MW[[middleware:<br/>request-id · access log<br/>recoverer · auth · rate limit]]
        MW --> SVC[Service layer]
        SVC -->|same tx| PG[(PostgreSQL<br/>events + outbox)]
        SVC --> RD[(Redis<br/>cache · rate limit<br/>idempotency)]
    end

    PG -->|claim| WK[Delivery workers]
    WK -->|HMAC-signed POST| S1([Subscriber A])
    WK -->|retry, backoff + jitter| S2([Subscriber B])
    WK -->|gave up| DLQ[(Dead letter queue)]

    WK -.->|metrics| PROM[Prometheus]
    API -.->|traces| OTEL[OTel Collector]
    PROM --> GRAF[Grafana]
```

**Design rules the codebase follows:**

1. **`internal/` only.** Nothing is importable from outside the module by accident.
2. **Handlers depend on interfaces, not implementations.** The HTTP layer has no
   idea whether data comes from memory, Postgres or a fixture. This is what let
   Phase 2 swap the storage without touching a single handler.
3. **No framework.** `net/http` with Go 1.22+ method-aware routing. The whole
   dependency tree is currently *zero* third-party modules.
4. **Configuration is one validated struct**, read once at startup. No globals,
   no lazy `os.Getenv` calls scattered through the code.
5. **Every layer takes a `context.Context`** and respects cancellation.

---

## Quickstart

### Prerequisites

- [Go 1.27+](https://go.dev/dl/)
- [Git](https://git-scm.com/downloads)
- Docker (needed from Phase 2 onwards)

### Run it

**Linux / macOS**

```bash
git clone https://github.com/spacehourse/relay.git
cd relay
make run
```

**Windows (PowerShell)**

```powershell
git clone https://github.com/spacehourse/relay.git
cd relay
.\scripts\run.ps1
```

Then, in a second terminal:

```powershell
Invoke-RestMethod http://127.0.0.1:8080/api/v1/info | ConvertTo-Json
```

```bash
curl -s localhost:8080/healthz
```

Or open [`api.http`](./api.http) in VS Code with the *REST Client* extension and
click **Send Request**.

### Verify everything

```powershell
.\scripts\verify.ps1     # Windows: fmt + vet + lint + tidy + test + build
```

```bash
make verify              # Linux / macOS: the same checks
```

```powershell
.\scripts\smoke.ps1      # hits every endpoint of a running instance
```

---

## Configuration

All settings come from environment variables. See [`.env.example`](./.env.example).

| Variable | Default | Description |
|---|---|---|
| `APP_ENV` | `local` | `local`, `staging` or `prod`. Invalid values fail startup |
| `APP_HOST` | `127.0.0.1` | Bind address. Use `0.0.0.0` inside Docker |
| `APP_PORT` | `8080` | TCP port |
| `LOG_LEVEL` | `debug` | `debug`, `info`, `warn`, `error` |
| `LOG_FORMAT` | `text` | `text` for humans, `json` for log aggregation |
| `HTTP_READ_TIMEOUT` | `15s` | Max time to read the whole request |
| `HTTP_WRITE_TIMEOUT` | `30s` | Max time to write the response |
| `HTTP_IDLE_TIMEOUT` | `60s` | Max idle time between keep-alive requests |
| `HTTP_SHUTDOWN_TIMEOUT` | `10s` | Grace period for draining in-flight requests |

Configuration is validated on startup — a typo like `APP_PORT=eighty` fails the
process immediately instead of starting a server nobody expects.

---

## HTTP API

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/healthz` | **Liveness.** Is the process alive? Deliberately does *not* touch the database — a Postgres outage should remove the instance from rotation, not restart it in a loop |
| `GET` | `/readyz` | **Readiness.** Can this instance accept traffic? |
| `GET` | `/api/v1/info` | Build version, uptime, Go version |

Every response carries an `X-Request-Id` header. Send your own and it will be
reused and echoed back — grep your logs for it to see the whole journey of one
request.

```powershell
Invoke-WebRequest http://127.0.0.1:8080/healthz -Headers @{ "X-Request-Id" = "my-trace-001" }
```

### Behaviour worth knowing

- Unknown path → `404`. Known path, wrong method → `405` (free from the Go 1.22 mux).
- A panic in a handler → `500` plus an `ERROR` log with the stack trace and
  request id. **The process survives.** Covered by `TestRecovererCatchesPanic`.
- `Ctrl+C` / `SIGTERM` → stop accepting connections, drain in-flight requests for
  up to `HTTP_SHUTDOWN_TIMEOUT`, exit `0`. Covered by `TestServeDrainsInFlightRequests`.

---

## Development

### Layout

```
relay/
├── cmd/relay/           # main.go — wiring only, no business logic
├── internal/
│   ├── config/          # env parsing + validation
│   ├── httpserver/      # router, middleware, handlers, lifecycle
│   └── logger/          # slog construction
├── scripts/             # PowerShell helpers for Windows
├── .github/workflows/   # CI
├── api.http             # runnable request collection
├── Makefile             # Linux/macOS/CI task runner
└── ROADMAP.md           # the build plan
```

### Useful commands

| Task | Windows (PowerShell) | Linux / macOS |
|---|---|---|
| Run | `.\scripts\run.ps1` | `make run` |
| Run on another port | `.\scripts\run.ps1 -Port 9090` | `APP_PORT=9090 make run` |
| Test | `go test ./... -count=1` | `make test` |
| Test + race detector | `go test ./... -race` *(needs gcc)* | `make test-race` |
| Coverage report | `go tool cover -html=coverage.out` | `make cover-html` |
| Lint | `golangci-lint run ./...` | `make lint` |
| Format | `gofmt -s -w .` | `make fmt` |
| Build | `.\scripts\verify.ps1` | `make build` |

### VS Code

Recommended extensions are declared in [`.vscode/extensions.json`](./.vscode/extensions.json) —
VS Code will offer to install them when you open the folder. Settings, debug
configurations and tasks are committed too, so `F5` starts the service under the
debugger out of the box.

### Notes for Windows contributors

- **Line endings.** [`.gitattributes`](./.gitattributes) forces `eol=lf` for
  source files. Without it, `git config core.autocrlf` rewrites every `.go` file
  to CRLF on checkout and makes each PR diff look like a full rewrite.
- **The race detector needs a C toolchain.** `go test -race` requires
  `CGO_ENABLED=1` and `gcc` on PATH. Install it with:

  ```powershell
  winget install --id BrechtSanders.WinLibs.POSIX.UCRT
  ```

  Then restart the terminal. CI runs the race detector on Linux, so it is
  enforced even if you skip it locally.
- **Running scripts.** If PowerShell refuses to run `.\scripts\*.ps1`, allow
  local scripts once:

  ```powershell
  Set-ExecutionPolicy -Scope CurrentUser -ExecutionPolicy RemoteSigned
  ```

---

## Testing

```
$ go test ./... -covermode=set -coverprofile=coverage.out
ok  github.com/.../internal/config       coverage: 91.4% of statements
ok  github.com/.../internal/httpserver   coverage: 91.1% of statements
ok  github.com/.../internal/logger       coverage: 95.5% of statements
total: (statements) 82.5%
```

The test suite deliberately covers failure paths, not just happy paths —
panics, shutdown deadlines exceeded, malformed configuration, wrong HTTP
methods. Those are the behaviours that break in production.

---

## CI

[`.github/workflows/ci.yml`](./.github/workflows/ci.yml) runs on every push and PR:

1. **Lint** — `golangci-lint v2.16` with the committed config
2. **Test** — `go vet`, `go test -race`, coverage summary posted to the job
3. **Build** — cross-compiles for `linux/amd64`, `linux/arm64`, `windows/amd64`,
   `darwin/arm64`; artifacts uploaded

[Dependabot](./.github/dependabot.yml) opens weekly PRs for Go modules and
Action versions, grouped so you get one PR instead of ten.

---

## License

MIT — see [LICENSE](./LICENSE).
