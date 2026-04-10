# SmartMan

A self-hosted tool for comparing and versioning SmartSuite workspace schemas — solutions, tables, and fields — across accounts.

## What it does

**Diff Console** — one-time comparison between a source and destination workspace. Produces a destination-relative change manifest (adds, modifies, deletes, matches) at the solution, table, and field level, with full property-level diffs. Supports JSON/CSV export.

**Versioning** — version-tracked snapshots of a solution set (a "package"). Each snapshot captures the full schema hierarchy. Versions are immutable and auto-increment (`1.0.0`, `1.0.1`, …). For any version, you can run a comparison against a target workspace, review the diff with per-node include/exclude toggles, and generate a written instruction set describing what changes need to be applied to bring the target in sync.

## Stack

- **Backend**: Go 1.23+, [chi](https://github.com/go-chi/chi) router, `database/sql` + Postgres
- **Frontend**: React + TypeScript + Vite
- **Database**: Postgres via Docker Compose

## Prerequisites

- [Docker Desktop](https://www.docker.com/products/docker-desktop/) (for Postgres)
- Go 1.23+
- Node.js 20+

## Quick start

```bash
# 1. Copy env files
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env

# 2. Start Postgres
docker compose -f deployments/docker/docker-compose.yml up -d

# 3. Run backend (auto-migrates schema on startup)
cd backend && go run ./cmd/api

# 4. Run frontend
cd frontend && npm install && npm run dev
```

Open [http://localhost:5173](http://localhost:5173).

## Usage

1. **Credentials** — enter your SmartSuite API token and save it. The token is validated against the SmartSuite API before persisting.
2. **Diff Console** — select source and destination workspaces, choose source solutions, run the comparison, and review or export the diff.
3. **Versioning** — create a package from a source workspace + solutions, capture versions over time, compare any version against a target workspace, generate instruction sets.

## Diff orientation

All diffs are **destination-relative**:

| Status | Meaning |
|--------|---------|
| `add` | exists in destination, not in source |
| `delete` | exists in source, not in destination |
| `modify` | exists in both, but attributes differ |
| `match` | exists in both, no differences |

Solutions and tables are matched by normalized name (IDs change across installs). Fields are matched by stable `slug`.

## Project layout

```
backend/
  cmd/api/          — entrypoint
  internal/
    app/            — server startup + graceful shutdown
    config/         — env-based config
    db/             — schema bootstrap (idempotent, runs on startup)
    httpapi/        — HTTP handlers + diff engine
    smartsuite/     — SmartSuite API client
    store/          — DB operations
  migrations/       — SQL migration files (reference; schema bootstrap is in db/schema.go)

frontend/
  src/
    App.tsx         — multi-step wizard UI
    lib/api.ts      — typed fetch wrappers

deployments/docker/ — Docker Compose for local Postgres
docs/               — project docs
```

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `SMARTMAN_LISTEN_ADDR` | `:8080` | HTTP listen address |
| `SMARTMAN_DATABASE_URL` | see `.env.example` | Postgres connection string |
| `SMARTMAN_SHUTDOWN_TIMEOUT_SECONDS` | `10` | Graceful shutdown timeout |

Frontend:

| Variable | Default | Description |
|----------|---------|-------------|
| `VITE_API_BASE_URL` | `http://localhost:8080` | Backend base URL |

## Makefile

```bash
make backend    # build Go binary
make frontend   # install deps + build frontend
make db-up      # start Postgres
make db-down    # stop Postgres
```

## Status

Core diff engine and full versioning workflow (packages → versions → compare runs → instruction sets) are complete. The apply (write-back) step is stubbed — payload preview is generated but no mutations are made to SmartSuite.
