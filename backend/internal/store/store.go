package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Store struct {
	db *sql.DB
}

type Credential struct {
	ID        int64
	Token     string
	BaseURL   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Run struct {
	ID                   int64     `json:"id"`
	SourceWorkspace      string    `json:"source_workspace"`
	DestinationWorkspace string    `json:"destination_workspace"`
	SourceSolutions      []string  `json:"source_solutions"`
	Status               string    `json:"status"`
	Error                string    `json:"error,omitempty"`
	StartedAt            time.Time `json:"started_at,omitempty"`
	FinishedAt           time.Time `json:"finished_at,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
}

type CreateRunInput struct {
	SourceWorkspace      string
	DestinationWorkspace string
	SourceSolutions      []string
}

type RunResult struct {
	RunID               int64          `json:"run_id"`
	SourceSnapshot      map[string]any `json:"source_snapshot"`
	DestinationSnapshot map[string]any `json:"destination_snapshot"`
	Manifest            map[string]any `json:"manifest"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

type VersionPackage struct {
	ID                    int64     `json:"id"`
	PackageName           string    `json:"package_name"`
	SourceWorkspaceSlug   string    `json:"source_workspace_slug"`
	SourceWorkspaceName   string    `json:"source_workspace_name"`
	SelectedSolutionIDs   []string  `json:"selected_solution_ids"`
	SelectedSolutionNames []string  `json:"selected_solution_names"`
	IdentityHash          string    `json:"identity_hash"`
	CreatedAt             time.Time `json:"created_at"`
}

type CreateVersionPackageInput struct {
	PackageName           string
	SourceWorkspaceSlug   string
	SourceWorkspaceName   string
	SelectedSolutionIDs   []string
	SelectedSolutionNames []string
}

type PackageVersion struct {
	ID            int64          `json:"id"`
	PackageID     int64          `json:"package_id"`
	VersionNumber int            `json:"version_number"`
	VersionSemver string         `json:"version_semver"`
	Snapshot      map[string]any `json:"snapshot"`
	DiffFromPrior map[string]any `json:"diff_from_prior"`
	CreatedAt     time.Time      `json:"created_at"`
}

type CreatePackageVersionInput struct {
	PackageID     int64
	Snapshot      map[string]any
	DiffFromPrior map[string]any
}

type VersionCompareRun struct {
	ID                       int64          `json:"id"`
	PackageVersionID         int64          `json:"package_version_id"`
	TargetWorkspaceSlug      string         `json:"target_workspace_slug"`
	TargetWorkspaceName      string         `json:"target_workspace_name"`
	TargetSnapshot           map[string]any `json:"target_snapshot"`
	Diff                     map[string]any `json:"diff"`
	SelectionState           map[string]any `json:"selection_state"`
	ExcludeKnownSystemFields bool           `json:"exclude_known_system_fields"`
	IgnorePropertyKeys       []string       `json:"ignore_property_keys"`
	Status                   string         `json:"status"`
	Error                    string         `json:"error,omitempty"`
	CreatedAt                time.Time      `json:"created_at"`
	UpdatedAt                time.Time      `json:"updated_at"`
}

type CreateVersionCompareRunInput struct {
	PackageVersionID         int64
	TargetWorkspaceSlug      string
	TargetWorkspaceName      string
	ExcludeKnownSystemFields bool
	IgnorePropertyKeys       []string
	TargetSnapshot           map[string]any
	Diff                     map[string]any
	SelectionState           map[string]any
	Status                   string
	Error                    string
}

type InstructionSet struct {
	ID           int64     `json:"id"`
	CompareRunID int64     `json:"compare_run_id"`
	Format       string    `json:"format"`
	Content      string    `json:"content"`
	CreatedAt    time.Time `json:"created_at"`
}

type ApplyPayloadPreview struct {
	ID           int64          `json:"id"`
	CompareRunID int64          `json:"compare_run_id"`
	Payload      map[string]any `json:"payload"`
	Status       string         `json:"status"`
	CreatedAt    time.Time      `json:"created_at"`
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) SaveCredential(ctx context.Context, token, baseURL string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("token is required")
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO credentials (token, base_url, created_at, updated_at)
         VALUES ($1, $2, NOW(), NOW())`,
		token,
		strings.TrimSpace(baseURL),
	)
	return err
}

func (s *Store) LatestCredential(ctx context.Context) (Credential, error) {
	var credential Credential
	err := s.db.QueryRowContext(ctx,
		`SELECT id, token, base_url, created_at, updated_at
         FROM credentials
         ORDER BY id DESC
         LIMIT 1`,
	).Scan(&credential.ID, &credential.Token, &credential.BaseURL, &credential.CreatedAt, &credential.UpdatedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return Credential{}, fmt.Errorf("no credential stored")
	}
	if err != nil {
		return Credential{}, err
	}

	return credential, nil
}

func (s *Store) UpsertWorkspaces(ctx context.Context, workspaces []string) error {
	for _, workspace := range workspaces {
		slug := strings.TrimSpace(workspace)
		if slug == "" {
			continue
		}

		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO workspaces (account_slug, created_at, last_seen_at)
             VALUES ($1, NOW(), NOW())
             ON CONFLICT (account_slug)
             DO UPDATE SET last_seen_at = NOW()`,
			slug,
		); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) ListWorkspaces(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT account_slug FROM workspaces ORDER BY account_slug ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]string, 0)
	for rows.Next() {
		var slug string
		if scanErr := rows.Scan(&slug); scanErr != nil {
			return nil, scanErr
		}
		result = append(result, slug)
	}

	return result, rows.Err()
}

func (s *Store) CreateRun(ctx context.Context, input CreateRunInput) (Run, error) {
	if strings.TrimSpace(input.SourceWorkspace) == "" || strings.TrimSpace(input.DestinationWorkspace) == "" {
		return Run{}, fmt.Errorf("source and destination workspaces are required")
	}

	cleanSolutions := normalizeSolutions(input.SourceSolutions)
	payload, err := json.Marshal(cleanSolutions)
	if err != nil {
		return Run{}, err
	}

	var row struct {
		run             Run
		sourceSolutions []byte
	}

	err = s.db.QueryRowContext(ctx,
		`INSERT INTO runs (source_workspace, destination_workspace, source_solutions, status, created_at)
         VALUES ($1, $2, $3::jsonb, 'queued', NOW())
         RETURNING id, source_workspace, destination_workspace, source_solutions, status, created_at`,
		strings.TrimSpace(input.SourceWorkspace),
		strings.TrimSpace(input.DestinationWorkspace),
		string(payload),
	).Scan(
		&row.run.ID,
		&row.run.SourceWorkspace,
		&row.run.DestinationWorkspace,
		&row.sourceSolutions,
		&row.run.Status,
		&row.run.CreatedAt,
	)
	if err != nil {
		return Run{}, err
	}

	if err = json.Unmarshal(row.sourceSolutions, &row.run.SourceSolutions); err != nil {
		return Run{}, err
	}

	return row.run, nil
}

func (s *Store) GetRun(ctx context.Context, id int64) (Run, error) {
	var row struct {
		run             Run
		sourceSolutions []byte
	}

	err := s.db.QueryRowContext(ctx,
		`SELECT id, source_workspace, destination_workspace, source_solutions, status, COALESCE(error, ''), COALESCE(started_at, to_timestamp(0)), COALESCE(finished_at, to_timestamp(0)), created_at
         FROM runs
         WHERE id = $1`,
		id,
	).Scan(
		&row.run.ID,
		&row.run.SourceWorkspace,
		&row.run.DestinationWorkspace,
		&row.sourceSolutions,
		&row.run.Status,
		&row.run.Error,
		&row.run.StartedAt,
		&row.run.FinishedAt,
		&row.run.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, fmt.Errorf("run %d not found", id)
	}
	if err != nil {
		return Run{}, err
	}

	if err = json.Unmarshal(row.sourceSolutions, &row.run.SourceSolutions); err != nil {
		return Run{}, err
	}

	return row.run, nil
}

func (s *Store) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, source_workspace, destination_workspace, source_solutions, status, COALESCE(error, ''), COALESCE(started_at, to_timestamp(0)), COALESCE(finished_at, to_timestamp(0)), created_at
         FROM runs
         ORDER BY id DESC
         LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	runs := make([]Run, 0)
	for rows.Next() {
		var run Run
		var sourceSolutions []byte
		if scanErr := rows.Scan(&run.ID, &run.SourceWorkspace, &run.DestinationWorkspace, &sourceSolutions, &run.Status, &run.Error, &run.StartedAt, &run.FinishedAt, &run.CreatedAt); scanErr != nil {
			return nil, scanErr
		}

		if unmarshalErr := json.Unmarshal(sourceSolutions, &run.SourceSolutions); unmarshalErr != nil {
			return nil, unmarshalErr
		}
		runs = append(runs, run)
	}

	return runs, rows.Err()
}

func (s *Store) UpdateRunStatus(ctx context.Context, runID int64, status string, errText string) error {
	status = strings.TrimSpace(status)
	if status == "" {
		return fmt.Errorf("status is required")
	}

	var startedAtExpr string
	var finishedAtExpr string
	switch status {
	case "running":
		startedAtExpr = "COALESCE(started_at, NOW())"
		finishedAtExpr = "finished_at"
	case "succeeded", "failed":
		startedAtExpr = "COALESCE(started_at, NOW())"
		finishedAtExpr = "NOW()"
	default:
		startedAtExpr = "started_at"
		finishedAtExpr = "finished_at"
	}

	query := fmt.Sprintf(
		`UPDATE runs SET status = $1, error = $2, started_at = %s, finished_at = %s WHERE id = $3`,
		startedAtExpr,
		finishedAtExpr,
	)
	_, err := s.db.ExecContext(ctx, query, status, strings.TrimSpace(errText), runID)
	return err
}

func (s *Store) SaveRunResult(ctx context.Context, runID int64, sourceSnapshot map[string]any, destinationSnapshot map[string]any, manifest map[string]any) error {
	sourceJSON, err := json.Marshal(sourceSnapshot)
	if err != nil {
		return err
	}
	destinationJSON, err := json.Marshal(destinationSnapshot)
	if err != nil {
		return err
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO run_results (run_id, source_snapshot, destination_snapshot, manifest_json, created_at, updated_at)
         VALUES ($1, $2::jsonb, $3::jsonb, $4::jsonb, NOW(), NOW())
         ON CONFLICT (run_id)
         DO UPDATE SET source_snapshot = EXCLUDED.source_snapshot,
                       destination_snapshot = EXCLUDED.destination_snapshot,
                       manifest_json = EXCLUDED.manifest_json,
                       updated_at = NOW()`,
		runID,
		string(sourceJSON),
		string(destinationJSON),
		string(manifestJSON),
	)
	return err
}

func (s *Store) GetRunResult(ctx context.Context, runID int64) (RunResult, error) {
	var result RunResult
	var sourceRaw []byte
	var destinationRaw []byte
	var manifestRaw []byte

	err := s.db.QueryRowContext(ctx,
		`SELECT run_id, source_snapshot, destination_snapshot, manifest_json, updated_at
         FROM run_results
         WHERE run_id = $1`,
		runID,
	).Scan(&result.RunID, &sourceRaw, &destinationRaw, &manifestRaw, &result.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RunResult{}, fmt.Errorf("run result for %d not found", runID)
	}
	if err != nil {
		return RunResult{}, err
	}

	if err = json.Unmarshal(sourceRaw, &result.SourceSnapshot); err != nil {
		return RunResult{}, err
	}
	if err = json.Unmarshal(destinationRaw, &result.DestinationSnapshot); err != nil {
		return RunResult{}, err
	}
	if err = json.Unmarshal(manifestRaw, &result.Manifest); err != nil {
		return RunResult{}, err
	}

	return result, nil
}

func (s *Store) CreateVersionPackage(ctx context.Context, input CreateVersionPackageInput) (VersionPackage, error) {
	name := strings.TrimSpace(input.PackageName)
	sourceSlug := strings.TrimSpace(input.SourceWorkspaceSlug)
	if name == "" {
		return VersionPackage{}, fmt.Errorf("package name is required")
	}
	if sourceSlug == "" {
		return VersionPackage{}, fmt.Errorf("source workspace is required")
	}

	solutionIDs := normalizeSolutions(input.SelectedSolutionIDs)
	if len(solutionIDs) == 0 {
		return VersionPackage{}, fmt.Errorf("at least one solution id is required")
	}
	solutionNames := normalizeSolutions(input.SelectedSolutionNames)
	identityHash := versionPackageIdentityHash(sourceSlug, name, solutionIDs)

	idsJSON, err := json.Marshal(solutionIDs)
	if err != nil {
		return VersionPackage{}, err
	}
	namesJSON, err := json.Marshal(solutionNames)
	if err != nil {
		return VersionPackage{}, err
	}

	var pkg VersionPackage
	var idsRaw []byte
	var namesRaw []byte
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO version_packages (
            package_name,
            source_workspace_slug,
            source_workspace_name,
            selected_solution_ids_json,
            selected_solution_names_json,
            identity_hash,
            created_at
         ) VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, NOW())
         RETURNING id, package_name, source_workspace_slug, source_workspace_name, selected_solution_ids_json, selected_solution_names_json, identity_hash, created_at`,
		name,
		sourceSlug,
		strings.TrimSpace(input.SourceWorkspaceName),
		string(idsJSON),
		string(namesJSON),
		identityHash,
	).Scan(
		&pkg.ID,
		&pkg.PackageName,
		&pkg.SourceWorkspaceSlug,
		&pkg.SourceWorkspaceName,
		&idsRaw,
		&namesRaw,
		&pkg.IdentityHash,
		&pkg.CreatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "idx_version_packages_identity_hash") ||
			strings.Contains(strings.ToLower(err.Error()), "duplicate key") {
			return VersionPackage{}, fmt.Errorf("package already exists for this workspace + selected solutions + package name")
		}
		return VersionPackage{}, err
	}

	if err = json.Unmarshal(idsRaw, &pkg.SelectedSolutionIDs); err != nil {
		return VersionPackage{}, err
	}
	if err = json.Unmarshal(namesRaw, &pkg.SelectedSolutionNames); err != nil {
		return VersionPackage{}, err
	}
	return pkg, nil
}

func (s *Store) ListVersionPackages(ctx context.Context) ([]VersionPackage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, package_name, source_workspace_slug, source_workspace_name, selected_solution_ids_json, selected_solution_names_json, identity_hash, created_at
         FROM version_packages
         ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]VersionPackage, 0)
	for rows.Next() {
		var pkg VersionPackage
		var idsRaw []byte
		var namesRaw []byte
		if err = rows.Scan(
			&pkg.ID,
			&pkg.PackageName,
			&pkg.SourceWorkspaceSlug,
			&pkg.SourceWorkspaceName,
			&idsRaw,
			&namesRaw,
			&pkg.IdentityHash,
			&pkg.CreatedAt,
		); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(idsRaw, &pkg.SelectedSolutionIDs); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(namesRaw, &pkg.SelectedSolutionNames); err != nil {
			return nil, err
		}
		out = append(out, pkg)
	}
	return out, rows.Err()
}

func (s *Store) GetVersionPackage(ctx context.Context, packageID int64) (VersionPackage, error) {
	var pkg VersionPackage
	var idsRaw []byte
	var namesRaw []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT id, package_name, source_workspace_slug, source_workspace_name, selected_solution_ids_json, selected_solution_names_json, identity_hash, created_at
         FROM version_packages
         WHERE id = $1`,
		packageID,
	).Scan(
		&pkg.ID,
		&pkg.PackageName,
		&pkg.SourceWorkspaceSlug,
		&pkg.SourceWorkspaceName,
		&idsRaw,
		&namesRaw,
		&pkg.IdentityHash,
		&pkg.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return VersionPackage{}, fmt.Errorf("package %d not found", packageID)
	}
	if err != nil {
		return VersionPackage{}, err
	}
	if err = json.Unmarshal(idsRaw, &pkg.SelectedSolutionIDs); err != nil {
		return VersionPackage{}, err
	}
	if err = json.Unmarshal(namesRaw, &pkg.SelectedSolutionNames); err != nil {
		return VersionPackage{}, err
	}
	return pkg, nil
}

func (s *Store) CreatePackageVersion(ctx context.Context, input CreatePackageVersionInput) (PackageVersion, error) {
	if input.PackageID <= 0 {
		return PackageVersion{}, fmt.Errorf("package id is required")
	}
	if input.Snapshot == nil {
		input.Snapshot = map[string]any{}
	}
	if input.DiffFromPrior == nil {
		input.DiffFromPrior = map[string]any{}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PackageVersion{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var nextNumber int
	err = tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version_number), 0) + 1
         FROM package_versions
         WHERE package_id = $1`,
		input.PackageID,
	).Scan(&nextNumber)
	if err != nil {
		return PackageVersion{}, err
	}
	semver := fmt.Sprintf("1.0.%d", nextNumber-1)

	snapshotJSON, err := json.Marshal(input.Snapshot)
	if err != nil {
		return PackageVersion{}, err
	}
	diffJSON, err := json.Marshal(input.DiffFromPrior)
	if err != nil {
		return PackageVersion{}, err
	}

	var out PackageVersion
	var snapshotRaw []byte
	var diffRaw []byte
	err = tx.QueryRowContext(ctx,
		`INSERT INTO package_versions (
            package_id,
            version_number,
            version_semver,
            snapshot_json,
            diff_from_prior_json,
            created_at
         ) VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, NOW())
         RETURNING id, package_id, version_number, version_semver, snapshot_json, diff_from_prior_json, created_at`,
		input.PackageID,
		nextNumber,
		semver,
		string(snapshotJSON),
		string(diffJSON),
	).Scan(
		&out.ID,
		&out.PackageID,
		&out.VersionNumber,
		&out.VersionSemver,
		&snapshotRaw,
		&diffRaw,
		&out.CreatedAt,
	)
	if err != nil {
		return PackageVersion{}, err
	}

	if err = tx.Commit(); err != nil {
		return PackageVersion{}, err
	}

	if err = json.Unmarshal(snapshotRaw, &out.Snapshot); err != nil {
		return PackageVersion{}, err
	}
	if err = json.Unmarshal(diffRaw, &out.DiffFromPrior); err != nil {
		return PackageVersion{}, err
	}
	return out, nil
}

func (s *Store) ListPackageVersions(ctx context.Context, packageID int64) ([]PackageVersion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, package_id, version_number, version_semver, snapshot_json, diff_from_prior_json, created_at
         FROM package_versions
         WHERE package_id = $1
         ORDER BY version_number DESC`,
		packageID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PackageVersion, 0)
	for rows.Next() {
		var item PackageVersion
		var snapshotRaw []byte
		var diffRaw []byte
		if err = rows.Scan(
			&item.ID,
			&item.PackageID,
			&item.VersionNumber,
			&item.VersionSemver,
			&snapshotRaw,
			&diffRaw,
			&item.CreatedAt,
		); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(snapshotRaw, &item.Snapshot); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(diffRaw, &item.DiffFromPrior); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) GetPackageVersion(ctx context.Context, versionID int64) (PackageVersion, error) {
	var out PackageVersion
	var snapshotRaw []byte
	var diffRaw []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT id, package_id, version_number, version_semver, snapshot_json, diff_from_prior_json, created_at
         FROM package_versions
         WHERE id = $1`,
		versionID,
	).Scan(
		&out.ID,
		&out.PackageID,
		&out.VersionNumber,
		&out.VersionSemver,
		&snapshotRaw,
		&diffRaw,
		&out.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return PackageVersion{}, fmt.Errorf("package version %d not found", versionID)
	}
	if err != nil {
		return PackageVersion{}, err
	}
	if err = json.Unmarshal(snapshotRaw, &out.Snapshot); err != nil {
		return PackageVersion{}, err
	}
	if err = json.Unmarshal(diffRaw, &out.DiffFromPrior); err != nil {
		return PackageVersion{}, err
	}
	return out, nil
}

func (s *Store) CreateVersionCompareRun(ctx context.Context, input CreateVersionCompareRunInput) (VersionCompareRun, error) {
	if input.PackageVersionID <= 0 {
		return VersionCompareRun{}, fmt.Errorf("package version id is required")
	}
	if strings.TrimSpace(input.TargetWorkspaceSlug) == "" {
		return VersionCompareRun{}, fmt.Errorf("target workspace is required")
	}
	if strings.TrimSpace(input.Status) == "" {
		input.Status = "queued"
	}
	if input.TargetSnapshot == nil {
		input.TargetSnapshot = map[string]any{}
	}
	if input.Diff == nil {
		input.Diff = map[string]any{}
	}
	if input.SelectionState == nil {
		input.SelectionState = map[string]any{}
	}
	if input.IgnorePropertyKeys == nil {
		input.IgnorePropertyKeys = []string{}
	}

	targetSnapshotJSON, err := json.Marshal(input.TargetSnapshot)
	if err != nil {
		return VersionCompareRun{}, err
	}
	diffJSON, err := json.Marshal(input.Diff)
	if err != nil {
		return VersionCompareRun{}, err
	}
	selectionJSON, err := json.Marshal(input.SelectionState)
	if err != nil {
		return VersionCompareRun{}, err
	}
	ignorePropertyKeysJSON, err := json.Marshal(input.IgnorePropertyKeys)
	if err != nil {
		return VersionCompareRun{}, err
	}

	var out VersionCompareRun
	var targetRaw []byte
	var diffRaw []byte
	var selectionRaw []byte
	var ignorePropertyKeysRaw []byte
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO version_compare_runs (
            package_version_id,
            target_workspace_slug,
            target_workspace_name,
            target_snapshot_json,
            diff_json,
            selection_state_json,
            exclude_known_system_fields,
            ignore_property_keys_json,
            status,
            error,
            created_at,
            updated_at
         ) VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6::jsonb, $7, $8::jsonb, $9, $10, NOW(), NOW())
         RETURNING id, package_version_id, target_workspace_slug, target_workspace_name, target_snapshot_json, diff_json, selection_state_json, exclude_known_system_fields, ignore_property_keys_json, status, COALESCE(error, ''), created_at, updated_at`,
		input.PackageVersionID,
		strings.TrimSpace(input.TargetWorkspaceSlug),
		strings.TrimSpace(input.TargetWorkspaceName),
		string(targetSnapshotJSON),
		string(diffJSON),
		string(selectionJSON),
		input.ExcludeKnownSystemFields,
		string(ignorePropertyKeysJSON),
		strings.TrimSpace(input.Status),
		strings.TrimSpace(input.Error),
	).Scan(
		&out.ID,
		&out.PackageVersionID,
		&out.TargetWorkspaceSlug,
		&out.TargetWorkspaceName,
		&targetRaw,
		&diffRaw,
		&selectionRaw,
		&out.ExcludeKnownSystemFields,
		&ignorePropertyKeysRaw,
		&out.Status,
		&out.Error,
		&out.CreatedAt,
		&out.UpdatedAt,
	)
	if err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(targetRaw, &out.TargetSnapshot); err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(diffRaw, &out.Diff); err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(selectionRaw, &out.SelectionState); err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(ignorePropertyKeysRaw, &out.IgnorePropertyKeys); err != nil {
		return VersionCompareRun{}, err
	}
	return out, nil
}

func (s *Store) UpdateVersionCompareRun(ctx context.Context, runID int64, targetSnapshot map[string]any, diff map[string]any, selectionState map[string]any, status string, errText string) error {
	if runID <= 0 {
		return fmt.Errorf("run id is required")
	}
	if strings.TrimSpace(status) == "" {
		return fmt.Errorf("status is required")
	}
	if targetSnapshot == nil {
		targetSnapshot = map[string]any{}
	}
	if diff == nil {
		diff = map[string]any{}
	}
	if selectionState == nil {
		selectionState = map[string]any{}
	}

	targetSnapshotJSON, err := json.Marshal(targetSnapshot)
	if err != nil {
		return err
	}
	diffJSON, err := json.Marshal(diff)
	if err != nil {
		return err
	}
	selectionJSON, err := json.Marshal(selectionState)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`UPDATE version_compare_runs
         SET target_snapshot_json = $1::jsonb,
             diff_json = $2::jsonb,
             selection_state_json = $3::jsonb,
             status = $4,
             error = $5,
             updated_at = NOW()
         WHERE id = $6`,
		string(targetSnapshotJSON),
		string(diffJSON),
		string(selectionJSON),
		strings.TrimSpace(status),
		strings.TrimSpace(errText),
		runID,
	)
	return err
}

func (s *Store) GetVersionCompareRun(ctx context.Context, runID int64) (VersionCompareRun, error) {
	var out VersionCompareRun
	var targetRaw []byte
	var diffRaw []byte
	var selectionRaw []byte
	var ignorePropertyKeysRaw []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT id, package_version_id, target_workspace_slug, target_workspace_name, target_snapshot_json, diff_json, selection_state_json, exclude_known_system_fields, ignore_property_keys_json, status, COALESCE(error, ''), created_at, updated_at
         FROM version_compare_runs
         WHERE id = $1`,
		runID,
	).Scan(
		&out.ID,
		&out.PackageVersionID,
		&out.TargetWorkspaceSlug,
		&out.TargetWorkspaceName,
		&targetRaw,
		&diffRaw,
		&selectionRaw,
		&out.ExcludeKnownSystemFields,
		&ignorePropertyKeysRaw,
		&out.Status,
		&out.Error,
		&out.CreatedAt,
		&out.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return VersionCompareRun{}, fmt.Errorf("compare run %d not found", runID)
	}
	if err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(targetRaw, &out.TargetSnapshot); err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(diffRaw, &out.Diff); err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(selectionRaw, &out.SelectionState); err != nil {
		return VersionCompareRun{}, err
	}
	if err = json.Unmarshal(ignorePropertyKeysRaw, &out.IgnorePropertyKeys); err != nil {
		return VersionCompareRun{}, err
	}
	return out, nil
}

func (s *Store) ListVersionCompareRunsByVersion(ctx context.Context, packageVersionID int64) ([]VersionCompareRun, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, package_version_id, target_workspace_slug, target_workspace_name, target_snapshot_json, diff_json, selection_state_json, exclude_known_system_fields, ignore_property_keys_json, status, COALESCE(error, ''), created_at, updated_at
         FROM version_compare_runs
         WHERE package_version_id = $1
         ORDER BY id DESC`,
		packageVersionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]VersionCompareRun, 0)
	for rows.Next() {
		var item VersionCompareRun
		var targetRaw []byte
		var diffRaw []byte
		var selectionRaw []byte
		var ignorePropertyKeysRaw []byte
		if err = rows.Scan(
			&item.ID,
			&item.PackageVersionID,
			&item.TargetWorkspaceSlug,
			&item.TargetWorkspaceName,
			&targetRaw,
			&diffRaw,
			&selectionRaw,
			&item.ExcludeKnownSystemFields,
			&ignorePropertyKeysRaw,
			&item.Status,
			&item.Error,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(targetRaw, &item.TargetSnapshot); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(diffRaw, &item.Diff); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(selectionRaw, &item.SelectionState); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(ignorePropertyKeysRaw, &item.IgnorePropertyKeys); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) SaveInstructionSet(ctx context.Context, compareRunID int64, format string, content string) (InstructionSet, error) {
	compareRunID = int64(compareRunID)
	format = strings.TrimSpace(strings.ToLower(format))
	if compareRunID <= 0 {
		return InstructionSet{}, fmt.Errorf("compare run id is required")
	}
	if format == "" {
		return InstructionSet{}, fmt.Errorf("format is required")
	}
	if strings.TrimSpace(content) == "" {
		return InstructionSet{}, fmt.Errorf("content is required")
	}

	var out InstructionSet
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO instruction_sets (compare_run_id, format, content, created_at)
         VALUES ($1, $2, $3, NOW())
         RETURNING id, compare_run_id, format, content, created_at`,
		compareRunID,
		format,
		content,
	).Scan(&out.ID, &out.CompareRunID, &out.Format, &out.Content, &out.CreatedAt)
	if err != nil {
		return InstructionSet{}, err
	}
	return out, nil
}

func (s *Store) CreateApplyPayloadPreview(ctx context.Context, compareRunID int64, payload map[string]any, status string) (ApplyPayloadPreview, error) {
	if compareRunID <= 0 {
		return ApplyPayloadPreview{}, fmt.Errorf("compare run id is required")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if strings.TrimSpace(status) == "" {
		status = "stubbed"
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return ApplyPayloadPreview{}, err
	}

	var out ApplyPayloadPreview
	var payloadRaw []byte
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO apply_payload_previews (compare_run_id, payload_json, status, created_at)
         VALUES ($1, $2::jsonb, $3, NOW())
         RETURNING id, compare_run_id, payload_json, status, created_at`,
		compareRunID,
		string(payloadJSON),
		strings.TrimSpace(status),
	).Scan(&out.ID, &out.CompareRunID, &payloadRaw, &out.Status, &out.CreatedAt)
	if err != nil {
		return ApplyPayloadPreview{}, err
	}
	if err = json.Unmarshal(payloadRaw, &out.Payload); err != nil {
		return ApplyPayloadPreview{}, err
	}
	return out, nil
}

func normalizeSolutions(values []string) []string {
	set := make(map[string]struct{})
	out := make([]string, 0, len(values))
	for _, value := range values {
		normalized := strings.TrimSpace(value)
		if normalized == "" {
			continue
		}
		if _, ok := set[normalized]; ok {
			continue
		}
		set[normalized] = struct{}{}
		out = append(out, normalized)
	}

	sort.Strings(out)
	return out
}

func versionPackageIdentityHash(sourceWorkspaceSlug string, packageName string, selectedSolutionIDs []string) string {
	normalizedIDs := normalizeSolutions(selectedSolutionIDs)
	base := strings.ToLower(strings.TrimSpace(sourceWorkspaceSlug)) + "|" + strings.ToLower(strings.TrimSpace(packageName)) + "|" + strings.Join(normalizedIDs, ",")
	digest := sha256.Sum256([]byte(base))
	return hex.EncodeToString(digest[:])
}
