# Progress

## Completed

### Infrastructure
- Project structure for backend (Go), frontend (React/TypeScript), Docker, and docs.
- Go API runtime wiring with graceful shutdown (SIGINT/SIGTERM).
- Schema bootstrap on startup via `db.EnsureSchema` (idempotent `CREATE TABLE IF NOT EXISTS`).
- Docker Compose for local Postgres.
- Makefile targets: `backend`, `frontend`, `db-up`, `db-down`.

### Database Schema
- `credentials` — token + optional base URL storage.
- `workspaces` — account slug registry with upsert-on-seen.
- `runs` — comparison job tracking (status, started_at, finished_at, error, source_solutions JSONB).
- `run_results` — persisted source/destination/manifest snapshots per run.
- `version_packages` — named versioning packages (source workspace + selected solutions + identity hash).
- `package_versions` — sequential snapshots of a package (semver 1.0.x, snapshot JSONB, diff_from_prior JSONB).
- `version_compare_runs` — comparisons of a package version snapshot vs a target workspace, with selection state and filter options.
- `instruction_sets` — generated text instructions derived from a compare run diff.
- `apply_payload_previews` — stubbed apply payload previews from a compare run.
- Migration files present for schema bootstrap (migrations 000001, 000002).

### SmartSuite API Client (`internal/smartsuite`)
- `CheckAuth` — validate token via `/users/check_auth/`.
- `ListAccounts` — enumerate accessible workspaces/accounts.
- `ListSolutions` — retrieve solutions with multi-candidate path/query fallback strategy.
- `GetSolutionBundle` — retrieve full solution metadata including tables and fields.
  - Multi-path fallback: `/applications/{id}/`, `/solutions/{id}/`.
  - `listTablesForSolution` fallback for tenants without solution-detail endpoints.
  - `hydrateMissingTableFields` — per-table field hydration when fields not included in list responses.
  - `fetchTableDetails` — individual table field retrieval.
- Robust response parsing: handles root arrays, paginated wrappers (`results`, `data`, `items`), and variant key names across field/table/solution objects.

### Backend API Endpoints (`internal/httpapi`)
**Credentials**
- `POST /api/credentials/test` — live auth check against SmartSuite.
- `POST /api/credentials` — persist token + base URL.
- `GET /api/credentials/status` — retrieve latest saved credential.

**Discovery**
- `GET /api/workspaces` — list accounts, upsert to DB, return sorted display options.
- `GET /api/source-solutions` — list solutions for a given workspace slug.

**Runs (Phase 1 comparison)**
- `POST /api/runs` — create run, execute synchronous comparison, persist result.
- `GET /api/runs` — list recent runs (configurable limit).
- `GET /api/runs/{id}` — get single run.
- `GET /api/runs/{id}/result` — get stored source/destination/manifest snapshot.

**Versioning**
- `POST /api/versioning/packages` — create a named version package (identity-hashed, deduplicated).
- `GET /api/versioning/packages` — list all version packages.
- `GET /api/versioning/packages/{id}` — get single package.
- `POST /api/versioning/packages/{id}/versions` — capture a live snapshot of source solutions, compute diff vs prior version.
- `GET /api/versioning/packages/{id}/versions` — list versions for a package.
- `GET /api/versioning/versions/{id}` — get single version.
- `POST /api/versioning/versions/{id}/compare` — compare version snapshot against a target workspace (live fetch + diff).
- `GET /api/versioning/versions/{id}/compare-runs` — list compare runs for a version.
- `GET /api/versioning/compare-runs/{id}` — get a compare run with full diff + selection state.
- `PATCH /api/versioning/compare-runs/{id}/selection` — toggle node inclusion in diff selection.
- `POST /api/versioning/compare-runs/{id}/instructions` — generate text instruction sets from diff.
- `POST /api/versioning/compare-runs/{id}/apply-preview` — generate apply payload preview (stubbed).

### Diff & Comparison Engine (inside `router.go`)
- Solution-level diff: adds / deletes / matches / modifies by normalized name.
- Table-level diff: adds / deletes / matches / modifies per solution.
- Field-level diff: adds / deletes / matches / modifies per table; classifies changes as `rename_only`, `type_only`, `name_and_type`, `properties_only`, or `composite`.
- Properties diff: key-level add/delete/modify with source+destination values.
- Exclusion filters: configurable system-field exclusion (`hidden`, `is_migrating`, `system`, `valid`) and arbitrary property-key ignore list.
- Selection state tracking: per-node include/exclude toggles persisted to DB.
- Instruction generation from filtered diff (modifications-only toggle).

### Frontend (`frontend/src`)
- React + TypeScript + Vite scaffold.
- `lib/api.ts` — typed fetch wrappers for all backend endpoints.
- `App.tsx` — multi-step wizard UI:
  - **Step 1 – Credentials**: token + optional base URL, test and save, prefills from stored status on reload.
  - **Step 2 – Discovery**: load workspaces, select source + destination, load and select source solutions, create run, view recent runs, view run result summary (solution adds/deletes/matches/modifies).
  - **Step 3 – Versioning**: create version package, capture versions, run comparisons against a target workspace, view diff with per-solution/table/field breakdown, selection state toggle, generate instructions, apply payload preview.
  - **Step 4 – Run Detail**: expandable diff viewer for solution/table/field changes with metadata property change display.
- Full TypeScript types for all API payloads: `VersionPackage`, `PackageVersion`, `VersionCompareRun`, `RunResult`, `SolutionOption`, `WorkspaceOption`.

## Next

- Apply payload: move from stubbed preview to live SmartSuite write operations (field/table create, update, rename).
- Instruction set UI: render generated instructions as formatted Markdown or copyable text.
- Async runs: move comparison execution off the HTTP request thread (background worker / polling).
- Token security: encrypt credentials at rest in Postgres.
- Multi-credential support: allow switching between SmartSuite accounts.
- Export: JSON/CSV export of manifests and snapshots.
- Tests: unit tests for diff engine and SmartSuite client parsing logic.

## Environment Constraints Observed
- `go` is not installed in this shell environment.
- `npm` is not installed in this shell environment.
- Runtime execution and build verification could not be performed here.
