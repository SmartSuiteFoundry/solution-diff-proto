# SmartSuite Manifest Prototype - Implementation Plan

## 1. Scope Definition
1. Build an external Go service + Postgres + React UI.
2. Support end-to-end flow:
   1. Save API token.
   2. Load/select source and destination workspaces.
   3. Select one or more source solutions (package).
   4. Fetch metadata from source and destination.
   5. Compare and generate change manifest.
   6. Display/export full snapshots and diffs (JSON/CSV).
3. Diff entities: `solutions`, `tables`, `fields`.
4. Diff orientation: all changes are **destination-relative**.
   1. `add` means destination-only.
   2. `delete` means source-only.
   3. `modify` means present in both with differing compared attributes.
   4. `unchanged` means present in both with no compared-attribute differences.
5. Identity rules:
   1. `solution` and `table` IDs may change across installs.
   2. Match source/destination solutions by label/name.
   3. Match fields by stable `slug`.

## 2. Proposed Architecture
1. Backend: Go (`chi` or `gin`) with layered design.
2. Storage: Postgres (Docker Compose) + migration tool (`golang-migrate`).
3. Frontend: React + TypeScript (`Vite`).
4. Background execution: async job model for metadata retrieval and comparison.
5. Export subsystem: JSON + CSV generation from persisted snapshots and diff results.

## 3. Backend Modules
1. `auth`:
   1. Store encrypted API token.
   2. Validate with `GET /users/check_auth/`.
2. `workspace`:
   1. Parse `account_members[].account_slug` from check_auth.
   2. Persist selectable workspaces.
3. `metadata_fetcher`:
   1. Fetch source package metadata (selected solutions + tables + fields).
   2. Fetch destination solutions by label/name and pull related tables/fields.
   3. Enforce SmartSuite requirements: trailing slash, auth header.
4. `snapshot`:
   1. Persist normalized snapshot per run (`source`, `destination`).
   2. Store raw JSON payloads for traceability.
5. `diff_engine`:
   1. Produce adds/modifies/deletes for solutions/tables/fields.
   2. Track mapping table (`source_key -> destination_key`) for solution/table.
   3. Include unresolved dependencies/references.
6. `manifest`:
   1. Build change manifest JSON.
   2. Build CSV flattening for UI download.
7. `jobs`:
   1. Start run.
   2. Progress state (`queued/running/succeeded/failed`).
   3. Error details.

## 4. Data Model (Postgres)
1. `credentials` (`id`, `token_encrypted`, `created_at`, `updated_at`).
2. `workspaces` (`id`, `account_slug`, `label`, `last_seen_at`).
3. `runs` (`id`, `source_workspace`, `dest_workspace`, `status`, `started_at`, `finished_at`, `error`).
4. `packages` (`id`, `run_id`, `selected_solution_keys_json`).
5. `snapshots` (`id`, `run_id`, `side`, `snapshot_json`, `created_at`).
6. `entity_index` (`id`, `run_id`, `side`, `entity_type`, `stable_key`, `raw_id`, `name`, `parent_key`).
7. `mappings` (`id`, `run_id`, `entity_type`, `source_stable_key`, `dest_stable_key`, `confidence`).
8. `diff_results` (`id`, `run_id`, `manifest_json`, `summary_json`, `created_at`).

## 5. Matching + Diff Strategy
1. Stable keys:
   1. Solution key: normalized label/name.
   2. Table key: `(solution_key + normalized table name)`.
   3. Field key: `(table_key + field slug)`.
2. Comparison result states:
   1. `add` (in destination only),
   2. `delete` (in source only),
   3. `modify` (in both, but attributes differ),
   4. `unchanged`.
3. Attribute comparison:
   1. Normalize ordering/types before compare.
   2. Ignore known volatile fields (timestamps, internal runtime props).
4. Dependency handling:
   1. Detect cross-solution field references.
   2. Mark dependency status:
      1. in-package resolved,
      2. external unresolved,
      3. destination-missing.

## 6. API Contract (Backend <-> UI)
1. `POST /api/credentials/test`
2. `POST /api/credentials`
3. `GET /api/workspaces`
4. `GET /api/workspaces/{id}/solutions`
5. `POST /api/runs`
6. `GET /api/runs/{id}`
7. `GET /api/runs/{id}/snapshot?side=source|destination&format=json|csv`
8. `GET /api/runs/{id}/manifest?format=json|csv`
9. `GET /api/runs/{id}/diffs?entity=solution|table|field&change=add|modify|delete`

## 7. UI Plan (React)
1. Step 1: Credentials screen (token input, validate, save).
2. Step 2: Workspace selector (source + destination).
3. Step 3: Source solution multi-select (package builder).
4. Step 4: Run screen (start compare, progress, logs/errors).
5. Step 5: Results:
   1. Summary cards (adds/modifies/deletes by entity).
   2. Tabular diff browser with filters.
   3. Raw source/destination snapshot viewer.
   4. Download buttons (manifest/snapshots JSON/CSV).

## 8. Delivery Phases
1. Phase 0: Project bootstrap.
   1. Repo structure, Docker Compose (Postgres), migrations, CI skeleton.
2. Phase 1: API connectivity.
   1. SmartSuite client, auth check, workspace discovery, solution listing.
3. Phase 2: Snapshot ingestion.
   1. Source/destination metadata fetch + persistence.
4. Phase 3: Diff engine + manifest schema.
   1. Stable keys, comparison logic, dependency reporting.
5. Phase 4: UI workflow.
   1. Wizard + run tracking + results pages.
6. Phase 5: Export + polish.
   1. JSON/CSV downloads, empty/error states.
7. Phase 6: Validation.
   1. Test dataset, integration tests, performance pass.

## 9. Testing Strategy
1. Unit tests:
   1. Key normalization, mapping, diff rules.
2. Integration tests:
   1. SmartSuite API client with mocked fixtures.
   2. DB persistence + manifest generation.
3. End-to-end tests:
   1. Token -> run -> result -> export.
4. Regression fixtures:
   1. Known source/destination pairs with expected manifests.

## 10. Risks and Mitigations
1. API response shape drift.
   1. Mitigation: raw JSON archival + tolerant decoding + fixture updates.
2. Name-based matching ambiguity.
   1. Mitigation: confidence scoring + collision warnings in UI.
3. Large metadata payloads.
   1. Mitigation: paged fetch, async jobs, compressed JSON storage.
4. Token security.
   1. Mitigation: encryption at rest + minimal logging + redaction.

## 11. Immediate Next Build Order
1. Define manifest JSON schema and stable-key rules first.
2. Implement SmartSuite client + `check_auth` + workspace/solution fetch.
3. Implement snapshot persistence.
4. Implement diff engine and manifest output.
5. Build UI wizard and results explorer.
6. Add CSV export and full test coverage.

## 12. Phase 2 Scope (Versioning Mode)
1. Add a second UI mode: `Versioning` tab.
2. Support one source workspace per package.
3. Package identity: `(source workspace, selected solution IDs, package name)`.
4. Reject duplicate packages using that identity.
5. Package snapshots are immutable.
6. Version snapshots are immutable and semver patch increments automatically:
   1. Baseline: `1.0.0`.
   2. Next versions: `1.0.1`, `1.0.2`, ...
7. Version diff baseline rule: always compare against the immediate prior version.
8. Compare runs are tied to a specific version and one target workspace at a time.
9. Target snapshot is live at compare time.
10. Reuse existing destination-relative diff semantics.
11. Exclusion toggle defaults on for known system differences:
   1. Start with any diff path containing `first_created`.
12. Excluded paths are removed from:
   1. Diff computation.
   2. Display.
   3. Selection/export payloads.

## 13. Phase 2 Data Model
1. `version_packages`
   1. `id`
   2. `package_name`
   3. `source_workspace_slug`
   4. `source_workspace_name`
   5. `selected_solution_ids_json` (sorted canonical list)
   6. `selected_solution_names_json`
   7. `identity_hash` (workspace + sorted IDs + package name)
   8. `created_at`
2. `package_versions`
   1. `id`
   2. `package_id`
   3. `version_number` (int sequence)
   4. `version_semver` (`1.0.x`)
   5. `snapshot_json` (full source package snapshot)
   6. `diff_from_prior_json`
   7. `created_at`
3. `version_compare_runs`
   1. `id`
   2. `package_version_id`
   3. `target_workspace_slug`
   4. `target_workspace_name`
   5. `target_snapshot_json`
   6. `diff_json`
   7. `selection_state_json`
   8. `exclude_known_system_fields` (bool)
   9. `status` (`running/succeeded/failed`)
   10. `error`
   11. `created_at`
   12. `updated_at`
4. `instruction_sets`
   1. `id`
   2. `compare_run_id`
   3. `format` (`markdown|text|json`)
   4. `content`
   5. `created_at`
5. `apply_payload_previews`
   1. `id`
   2. `compare_run_id`
   3. `payload_json`
   4. `status` (`stubbed`)
   5. `created_at`

## 14. Phase 2 Backend Contracts
1. Packages
   1. `POST /api/versioning/packages`
   2. `GET /api/versioning/packages`
   3. `GET /api/versioning/packages/{id}`
2. Versions
   1. `POST /api/versioning/packages/{id}/versions`
   2. `GET /api/versioning/packages/{id}/versions`
   3. `GET /api/versioning/versions/{id}`
3. Target compare runs
   1. `POST /api/versioning/versions/{id}/compare`
   2. `GET /api/versioning/compare-runs/{id}`
4. Selection
   1. `PATCH /api/versioning/compare-runs/{id}/selection`
5. Outputs
   1. `POST /api/versioning/compare-runs/{id}/instructions`
   2. `POST /api/versioning/compare-runs/{id}/apply-preview`

## 15. Phase 2 Diff and Metadata Rules
1. Keep existing solution/table/field diff engine and metadata property diffs.
2. Add linked-table metadata capture for linked fields:
   1. Raw references (`linked_application`, `linked_field_slug`, `symmetric_field`, etc.).
   2. Resolved display context (workspace/solution/table names when resolvable).
3. Apply global exclusion filter for any path containing `first_created`.
4. Store version-to-prior diffs and version-to-target diffs with full detail.

## 16. Phase 2 Selection Behavior
1. Default: all included (after exclusions).
2. Parent uncheck cascades uncheck to all descendants.
3. Parent check cascades check to all descendants.
4. Persist explicit selection state per compare run.

## 17. Phase 2 Output Behavior
1. Option 1: Generate deterministic instruction sets in all formats:
   1. Markdown
   2. Plain text
   3. JSON
2. Option 2: Auto-apply is a stub:
   1. Build and persist payload preview only.
   2. No mutation to SmartSuite in Phase 2.

## 18. Phase 2 UI Flow
1. Top nav tabs:
   1. Diff Console
   2. Versioning
2. Versioning layout:
   1. Packages list.
   2. Versions list for selected package.
   3. Compare runs list for selected version.
3. Package actions:
   1. Create package from source workspace + selected solutions.
4. Version actions:
   1. Create next version.
   2. View version snapshot.
   3. View diff vs prior version.
5. Compare run actions:
   1. Execute target compare.
   2. Toggle known-system-field exclusion.
   3. Include/exclude changes with cascade.
   4. Generate/download instruction sets.
   5. Generate/download apply payload preview.

## 19. Phase 2 Delivery Order
1. Add migrations and store layer for package/version/compare entities.
2. Implement package creation/listing with duplicate identity rejection.
3. Implement version creation (snapshot + prior diff + semver patch increment).
4. Implement target compare runs with live target snapshot.
5. Implement exclusion filter (`first_created`) in compute + display pipeline.
6. Implement selection state API + cascade semantics.
7. Implement deterministic instruction generators (md/txt/json).
8. Implement apply preview stub endpoint.
9. Build Versioning tab UI and wire all endpoints.
10. Add exports, validations, and regression fixtures.

## 20. Phase 2 Acceptance Criteria
1. Duplicate package identity create requests are rejected.
2. Versions are immutable and auto-increment patch semver.
3. Each version stores a diff against immediate prior version.
4. Compare run stores live target snapshot and diff for a specific version.
5. Paths containing `first_created` are absent from computed and displayed diffs.
6. Parent include toggles cascade to all descendants in both directions.
7. Instruction sets are generated deterministically in markdown/text/json.
8. Apply action creates payload preview record only (`stubbed`).
9. Linked-table refs + resolved display metadata are present in stored snapshots.
10. Existing Diff Console behavior remains functional.
