package db

import (
	"context"
	"database/sql"
)

func EnsureSchema(ctx context.Context, conn *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS credentials (
            id BIGSERIAL PRIMARY KEY,
            token TEXT NOT NULL,
            base_url TEXT NOT NULL DEFAULT '',
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE TABLE IF NOT EXISTS workspaces (
            account_slug TEXT PRIMARY KEY,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE TABLE IF NOT EXISTS runs (
            id BIGSERIAL PRIMARY KEY,
            source_workspace TEXT NOT NULL,
            destination_workspace TEXT NOT NULL,
            source_solutions JSONB NOT NULL DEFAULT '[]'::jsonb,
            status TEXT NOT NULL DEFAULT 'queued',
            started_at TIMESTAMPTZ,
            finished_at TIMESTAMPTZ,
            error TEXT,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE TABLE IF NOT EXISTS run_results (
            run_id BIGINT PRIMARY KEY REFERENCES runs(id) ON DELETE CASCADE,
            source_snapshot JSONB NOT NULL,
            destination_snapshot JSONB NOT NULL,
            manifest_json JSONB NOT NULL,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE TABLE IF NOT EXISTS version_packages (
            id BIGSERIAL PRIMARY KEY,
            package_name TEXT NOT NULL,
            source_workspace_slug TEXT NOT NULL,
            source_workspace_name TEXT NOT NULL DEFAULT '',
            selected_solution_ids_json JSONB NOT NULL DEFAULT '[]'::jsonb,
            selected_solution_names_json JSONB NOT NULL DEFAULT '[]'::jsonb,
            identity_hash TEXT NOT NULL,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_version_packages_identity_hash ON version_packages (identity_hash);`,
		`CREATE TABLE IF NOT EXISTS package_versions (
            id BIGSERIAL PRIMARY KEY,
            package_id BIGINT NOT NULL REFERENCES version_packages(id) ON DELETE CASCADE,
            version_number INTEGER NOT NULL,
            version_semver TEXT NOT NULL,
            snapshot_json JSONB NOT NULL,
            diff_from_prior_json JSONB NOT NULL DEFAULT '{}'::jsonb,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            UNIQUE (package_id, version_number),
            UNIQUE (package_id, version_semver)
        );`,
		`CREATE TABLE IF NOT EXISTS version_compare_runs (
            id BIGSERIAL PRIMARY KEY,
            package_version_id BIGINT NOT NULL REFERENCES package_versions(id) ON DELETE CASCADE,
            target_workspace_slug TEXT NOT NULL,
            target_workspace_name TEXT NOT NULL DEFAULT '',
            target_snapshot_json JSONB NOT NULL DEFAULT '{}'::jsonb,
            diff_json JSONB NOT NULL DEFAULT '{}'::jsonb,
            selection_state_json JSONB NOT NULL DEFAULT '{}'::jsonb,
            exclude_known_system_fields BOOLEAN NOT NULL DEFAULT TRUE,
            ignore_property_keys_json JSONB NOT NULL DEFAULT '[]'::jsonb,
            status TEXT NOT NULL DEFAULT 'queued',
            error TEXT,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
            updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE INDEX IF NOT EXISTS idx_version_compare_runs_package_version ON version_compare_runs (package_version_id, id DESC);`,
		`CREATE TABLE IF NOT EXISTS instruction_sets (
            id BIGSERIAL PRIMARY KEY,
            compare_run_id BIGINT NOT NULL REFERENCES version_compare_runs(id) ON DELETE CASCADE,
            format TEXT NOT NULL,
            content TEXT NOT NULL,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_sets_compare_run ON instruction_sets (compare_run_id, format);`,
		`CREATE TABLE IF NOT EXISTS apply_payload_previews (
            id BIGSERIAL PRIMARY KEY,
            compare_run_id BIGINT NOT NULL REFERENCES version_compare_runs(id) ON DELETE CASCADE,
            payload_json JSONB NOT NULL,
            status TEXT NOT NULL DEFAULT 'stubbed',
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE INDEX IF NOT EXISTS idx_apply_payload_previews_compare_run ON apply_payload_previews (compare_run_id, id DESC);`,
		`ALTER TABLE runs ADD COLUMN IF NOT EXISTS source_solutions JSONB NOT NULL DEFAULT '[]'::jsonb;`,
		`ALTER TABLE version_compare_runs ADD COLUMN IF NOT EXISTS ignore_property_keys_json JSONB NOT NULL DEFAULT '[]'::jsonb;`,
	}

	for _, statement := range statements {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
