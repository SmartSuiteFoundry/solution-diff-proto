package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"smartman/backend/internal/smartsuite"
	"smartman/backend/internal/store"
)

type Server struct {
	store *store.Store
}

var defaultExcludedComparisonPropertyKeys = []string{
	"hidden",
	"is_migrating",
	"system",
	"valid",
}

type credentialsRequest struct {
	Token   string `json:"token"`
	BaseURL string `json:"base_url"`
}

type workspaceOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Display string `json:"display"`
}

type workspaceResponse struct {
	Workspaces []workspaceOption `json:"workspaces"`
}

type solutionOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Display string `json:"display"`
}

type createRunRequest struct {
	SourceWorkspace      string   `json:"source_workspace"`
	DestinationWorkspace string   `json:"destination_workspace"`
	SourceSolutions      []string `json:"source_solutions"`
}

type createVersionPackageRequest struct {
	PackageName           string   `json:"package_name"`
	SourceWorkspaceSlug   string   `json:"source_workspace_slug"`
	SourceWorkspaceName   string   `json:"source_workspace_name"`
	SelectedSolutionIDs   []string `json:"selected_solution_ids"`
	SelectedSolutionNames []string `json:"selected_solution_names"`
}

type createVersionCompareRequest struct {
	TargetWorkspaceSlug      string   `json:"target_workspace_slug"`
	TargetWorkspaceName      string   `json:"target_workspace_name"`
	ExcludeKnownSystemFields *bool    `json:"exclude_known_system_fields,omitempty"`
	IgnorePropertyKeys       []string `json:"ignore_property_keys,omitempty"`
}

type updateSelectionRequest struct {
	NodePath string `json:"node_path"`
	Include  bool   `json:"include"`
}

type generateInstructionRequest struct {
	ModificationsOnly *bool `json:"modifications_only,omitempty"`
}

func NewRouter(db *sql.DB) http.Handler {
	server := &Server{store: store.New(db)}

	r := chi.NewRouter()
	r.Use(corsMiddleware)
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Route("/api", func(api chi.Router) {
		api.Get("/version", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"service": "smartman-api", "phase": "phase-1-db-backed"})
		})

		api.Post("/credentials/test", server.handleCredentialsTest)
		api.Post("/credentials", server.handleCredentialsSave)
		api.Get("/credentials/status", server.handleCredentialsStatus)

		api.Get("/workspaces", server.handleWorkspaces)
		api.Get("/source-solutions", server.handleSourceSolutions)

		api.Post("/runs", server.handleCreateRun)
		api.Get("/runs", server.handleListRuns)
		api.Get("/runs/{id}", server.handleGetRun)
		api.Get("/runs/{id}/result", server.handleGetRunResult)

		api.Route("/versioning", func(v chi.Router) {
			v.Post("/packages", server.handleCreateVersionPackage)
			v.Get("/packages", server.handleListVersionPackages)
			v.Get("/packages/{id}", server.handleGetVersionPackage)
			v.Post("/packages/{id}/versions", server.handleCreatePackageVersion)
			v.Get("/packages/{id}/versions", server.handleListPackageVersions)
			v.Get("/versions/{id}", server.handleGetPackageVersion)
			v.Post("/versions/{id}/compare", server.handleCreateVersionCompareRun)
			v.Get("/versions/{id}/compare-runs", server.handleListVersionCompareRuns)
			v.Get("/compare-runs/{id}", server.handleGetVersionCompareRun)
			v.Patch("/compare-runs/{id}/selection", server.handleUpdateCompareRunSelection)
			v.Post("/compare-runs/{id}/instructions", server.handleGenerateInstructionSets)
			v.Post("/compare-runs/{id}/apply-preview", server.handleCreateApplyPreview)
		})
	})

	return r
}

func (s *Server) handleCredentialsTest(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeCredentialsRequest(w, r)
	if !ok {
		return
	}

	client := smartsuite.NewClient(req.BaseURL, req.Token)
	result, err := client.CheckAuth(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":   result.Authenticated,
		"workspace_count": len(result.User.AccountMembers),
	})
}

func (s *Server) handleCredentialsSave(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeCredentialsRequest(w, r)
	if !ok {
		return
	}

	if err := s.store.SaveCredential(r.Context(), req.Token, req.BaseURL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{"status": "saved"})
}

func (s *Server) handleCredentialsStatus(w http.ResponseWriter, r *http.Request) {
	credential, err := s.store.LatestCredential(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true,
		"token":      credential.Token,
		"base_url":   credential.BaseURL,
		"saved_at":   credential.UpdatedAt,
	})
}

func (s *Server) handleWorkspaces(w http.ResponseWriter, r *http.Request) {
	token, baseURL, err := s.resolveCredentialInputs(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	client := smartsuite.NewClient(baseURL, token)
	accounts, err := client.ListAccounts(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}

	workspaces := make([]workspaceOption, 0, len(accounts))
	workspaceIDs := make([]string, 0, len(accounts))
	seen := make(map[string]struct{})
	for _, account := range accounts {
		slug := strings.TrimSpace(account.Slug)
		if slug == "" {
			continue
		}
		if _, ok := seen[slug]; ok {
			continue
		}
		seen[slug] = struct{}{}

		name := strings.TrimSpace(account.Name)
		if name == "" {
			name = slug
		}
		display := slug
		if !strings.EqualFold(strings.TrimSpace(name), slug) {
			display = fmt.Sprintf("%s (%s)", name, slug)
		}

		workspaces = append(workspaces, workspaceOption{
			ID:      slug,
			Name:    name,
			Display: display,
		})
		workspaceIDs = append(workspaceIDs, slug)
	}
	sort.Slice(workspaces, func(i, j int) bool {
		return workspaces[i].Display < workspaces[j].Display
	})

	if err = s.store.UpsertWorkspaces(r.Context(), workspaceIDs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, workspaceResponse{Workspaces: workspaces})
}

func (s *Server) handleSourceSolutions(w http.ResponseWriter, r *http.Request) {
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if workspace == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "workspace is required"})
		return
	}

	token, baseURL, err := s.resolveCredentialInputs(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	client := smartsuite.NewClient(baseURL, token)
	accounts, err := client.ListAccounts(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}

	var accountID int64
	for _, account := range accounts {
		if strings.EqualFold(strings.TrimSpace(account.Slug), workspace) {
			accountID = account.ID
			break
		}
	}
	if accountID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "selected workspace was not found in accounts list"})
		return
	}

	solutions, err := client.ListSolutions(r.Context(), accountID, workspace)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}

	options := make([]solutionOption, 0, len(solutions))
	for _, solution := range solutions {
		options = append(options, solutionOption{
			ID:      solution.ID,
			Name:    solution.Name,
			Display: solution.Display,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": workspace,
		"solutions": options,
	})
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req createRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	run, err := s.store.CreateRun(r.Context(), store.CreateRunInput{
		SourceWorkspace:      req.SourceWorkspace,
		DestinationWorkspace: req.DestinationWorkspace,
		SourceSolutions:      req.SourceSolutions,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if err = s.store.UpdateRunStatus(r.Context(), run.ID, "running", ""); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if err = s.executeRunComparison(r.Context(), run); err != nil {
		_ = s.store.UpdateRunStatus(r.Context(), run.ID, "failed", err.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  err.Error(),
			"run_id": run.ID,
		})
		return
	}

	if err = s.store.UpdateRunStatus(r.Context(), run.ID, "succeeded", ""); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	latest, err := s.store.GetRun(r.Context(), run.ID)
	if err != nil {
		writeJSON(w, http.StatusAccepted, run)
		return
	}

	writeJSON(w, http.StatusAccepted, latest)
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	limit := 20
	rawLimit := strings.TrimSpace(r.URL.Query().Get("limit"))
	if rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid limit"})
			return
		}
		limit = parsed
	}

	runs, err := s.store.ListRuns(r.Context(), limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid run id"})
		return
	}

	run, err := s.store.GetRun(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleGetRunResult(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid run id"})
		return
	}

	result, err := s.store.GetRunResult(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCreateVersionPackage(w http.ResponseWriter, r *http.Request) {
	var req createVersionPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	created, err := s.store.CreateVersionPackage(r.Context(), store.CreateVersionPackageInput{
		PackageName:           req.PackageName,
		SourceWorkspaceSlug:   req.SourceWorkspaceSlug,
		SourceWorkspaceName:   req.SourceWorkspaceName,
		SelectedSolutionIDs:   req.SelectedSolutionIDs,
		SelectedSolutionNames: req.SelectedSolutionNames,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListVersionPackages(w http.ResponseWriter, r *http.Request) {
	packages, err := s.store.ListVersionPackages(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"packages": packages})
}

func (s *Server) handleGetVersionPackage(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid package id"})
		return
	}

	pkg, err := s.store.GetVersionPackage(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (s *Server) handleCreatePackageVersion(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid package id"})
		return
	}

	pkg, err := s.store.GetVersionPackage(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	token, baseURL, err := s.resolveStoredCredentialInputs(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	client := smartsuite.NewClient(baseURL, token)
	accounts, err := client.ListAccounts(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sourceAccountID := accountIDBySlug(accounts, pkg.SourceWorkspaceSlug)
	if sourceAccountID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "could not resolve source workspace account id"})
		return
	}

	sourceSolutions, err := client.ListSolutions(r.Context(), sourceAccountID, pkg.SourceWorkspaceSlug)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	selectedSource := selectSourceSolutions(sourceSolutions, pkg.SelectedSolutionIDs)
	sourceBundles := make(map[string]smartsuite.SolutionBundle)
	warnings := make([]string, 0)
	for _, solution := range selectedSource {
		bundle, bundleErr := client.GetSolutionBundle(r.Context(), sourceAccountID, solution.ID)
		if bundleErr != nil {
			warnings = append(warnings, fmt.Sprintf("source bundle unavailable for '%s': %v", solution.Name, bundleErr))
			continue
		}
		sourceBundles[solution.ID] = bundle
	}

	snapshot := map[string]any{
		"package":          pkg,
		"workspace":        pkg.SourceWorkspaceSlug,
		"solutions":        selectedSource,
		"solution_bundles": sourceBundles,
		"warnings":         warnings,
		"captured_at":      time.Now().UTC(),
	}

	versions, err := s.store.ListPackageVersions(r.Context(), pkg.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	diffFromPrior := map[string]any{}
	if len(versions) > 0 {
		prior := versions[0]
		priorSnapshot := snapshotSolutionsFromVersionSnapshot(prior.Snapshot)
		currentSnapshot := snapshotSolutionsFromVersionSnapshot(snapshot)
		priorBundles := snapshotBundlesFromVersionSnapshot(prior.Snapshot)
		currentBundles := snapshotBundlesFromVersionSnapshot(snapshot)
		manifest := buildSolutionManifest(priorSnapshot, currentSnapshot, 0)
		defaultExcludedKeys := buildComparisonExcludeKeySet(true, defaultExcludedComparisonPropertyKeys)
		enrichManifestWithSchemaDiff(manifest, priorSnapshot, currentSnapshot, priorBundles, currentBundles, []string{}, defaultExcludedKeys)
		diffFromPrior = manifest
	}

	created, err := s.store.CreatePackageVersion(r.Context(), store.CreatePackageVersionInput{
		PackageID:     pkg.ID,
		Snapshot:      snapshot,
		DiffFromPrior: diffFromPrior,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListPackageVersions(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid package id"})
		return
	}

	versions, err := s.store.ListPackageVersions(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s *Server) handleGetPackageVersion(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid version id"})
		return
	}

	version, err := s.store.GetPackageVersion(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (s *Server) handleCreateVersionCompareRun(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	versionID, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid version id"})
		return
	}

	var req createVersionCompareRequest
	if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	req.TargetWorkspaceSlug = strings.TrimSpace(req.TargetWorkspaceSlug)
	if req.TargetWorkspaceSlug == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "target workspace is required"})
		return
	}
	excludeKnownSystemFields := true
	if req.ExcludeKnownSystemFields != nil {
		excludeKnownSystemFields = *req.ExcludeKnownSystemFields
	}
	ignorePropertyKeys := normalizeIgnorePropertyKeys(req.IgnorePropertyKeys)
	if len(ignorePropertyKeys) == 0 {
		ignorePropertyKeys = append([]string{}, defaultExcludedComparisonPropertyKeys...)
	}
	comparisonExcludeKeys := buildComparisonExcludeKeySet(excludeKnownSystemFields, ignorePropertyKeys)

	version, err := s.store.GetPackageVersion(r.Context(), versionID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	pkg, err := s.store.GetVersionPackage(r.Context(), version.PackageID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	token, baseURL, err := s.resolveStoredCredentialInputs(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	client := smartsuite.NewClient(baseURL, token)
	accounts, err := client.ListAccounts(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	targetAccountID := accountIDBySlug(accounts, req.TargetWorkspaceSlug)
	if targetAccountID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "could not resolve target workspace account id"})
		return
	}

	sourceSolutions := snapshotSolutionsFromVersionSnapshot(version.Snapshot)
	sourceBundles := snapshotBundlesFromVersionSnapshot(version.Snapshot)

	targetSolutionsAll, err := client.ListSolutions(r.Context(), targetAccountID, req.TargetWorkspaceSlug)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	targetSolutionsScoped, ignoredDestination := scopeDestinationToSource(sourceSolutions, targetSolutionsAll)

	targetBundles := make(map[string]smartsuite.SolutionBundle)
	warnings := make([]string, 0)
	for _, solution := range targetSolutionsScoped {
		bundle, bundleErr := client.GetSolutionBundle(r.Context(), targetAccountID, solution.ID)
		if bundleErr != nil {
			warnings = append(warnings, fmt.Sprintf("target bundle unavailable for '%s': %v", solution.Name, bundleErr))
			continue
		}
		targetBundles[solution.ID] = bundle
	}

	// Version compare is action-oriented toward target alignment:
	// package-only entities are "adds" to target.
	manifest := buildSolutionManifest(targetSolutionsScoped, sourceSolutions, ignoredDestination)
	enrichManifestWithSchemaDiff(manifest, targetSolutionsScoped, sourceSolutions, targetBundles, sourceBundles, warnings, comparisonExcludeKeys)
	expandUnmatchedSolutionDetails(manifest, targetSolutionsScoped, sourceSolutions, targetBundles, sourceBundles)
	if excludeKnownSystemFields {
		applyKnownSystemFieldExclusion(manifest, comparisonExcludeKeys)
	}
	selectionState := buildSelectionStateFromManifest(manifest, comparisonExcludeKeys)

	targetSnapshot := map[string]any{
		"package_version_id":      version.ID,
		"package_id":              pkg.ID,
		"workspace":               req.TargetWorkspaceSlug,
		"solutions":               targetSolutionsScoped,
		"ignored_solutions_count": ignoredDestination,
		"solution_bundles":        targetBundles,
		"warnings":                warnings,
		"captured_at":             time.Now().UTC(),
	}

	created, err := s.store.CreateVersionCompareRun(r.Context(), store.CreateVersionCompareRunInput{
		PackageVersionID:         version.ID,
		TargetWorkspaceSlug:      req.TargetWorkspaceSlug,
		TargetWorkspaceName:      strings.TrimSpace(req.TargetWorkspaceName),
		ExcludeKnownSystemFields: excludeKnownSystemFields,
		IgnorePropertyKeys:       ignorePropertyKeys,
		TargetSnapshot:           targetSnapshot,
		Diff:                     manifest,
		SelectionState:           selectionState,
		Status:                   "succeeded",
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListVersionCompareRuns(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	versionID, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid version id"})
		return
	}
	runs, err := s.store.ListVersionCompareRunsByVersion(r.Context(), versionID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleGetVersionCompareRun(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	runID, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid compare run id"})
		return
	}
	run, err := s.store.GetVersionCompareRun(r.Context(), runID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleUpdateCompareRunSelection(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	runID, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid compare run id"})
		return
	}
	var req updateSelectionRequest
	if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	req.NodePath = strings.TrimSpace(req.NodePath)
	if req.NodePath == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "node_path is required"})
		return
	}

	run, err := s.store.GetVersionCompareRun(r.Context(), runID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	updated := applySelectionCascade(run.SelectionState, req.NodePath, req.Include)
	if err = s.store.UpdateVersionCompareRun(
		r.Context(),
		run.ID,
		run.TargetSnapshot,
		run.Diff,
		updated,
		run.Status,
		run.Error,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	run.SelectionState = updated
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleGenerateInstructionSets(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	runID, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid compare run id"})
		return
	}
	run, err := s.store.GetVersionCompareRun(r.Context(), runID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	modificationsOnly := true
	if r.Body != nil {
		var req generateInstructionRequest
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if req.ModificationsOnly != nil {
			modificationsOnly = *req.ModificationsOnly
		}
	}

	comparisonExcludeKeys := buildComparisonExcludeKeySet(run.ExcludeKnownSystemFields, run.IgnorePropertyKeys)
	lines := buildDeterministicInstructionLines(run.Diff, run.SelectionState, comparisonExcludeKeys, modificationsOnly)
	md := buildInstructionMarkdown(lines)
	txt := strings.Join(lines, "\n")
	js, _ := json.MarshalIndent(map[string]any{
		"modifications_only": modificationsOnly,
		"instructions":       lines,
	}, "", "  ")

	created := make([]store.InstructionSet, 0, 3)
	mdSet, err := s.store.SaveInstructionSet(r.Context(), run.ID, "markdown", md)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	created = append(created, mdSet)
	txtSet, err := s.store.SaveInstructionSet(r.Context(), run.ID, "text", txt)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	created = append(created, txtSet)
	jsonSet, err := s.store.SaveInstructionSet(r.Context(), run.ID, "json", string(js))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	created = append(created, jsonSet)

	writeJSON(w, http.StatusCreated, map[string]any{"instruction_sets": created})
}

func (s *Server) handleCreateApplyPreview(w http.ResponseWriter, r *http.Request) {
	idRaw := chi.URLParam(r, "id")
	runID, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid compare run id"})
		return
	}
	run, err := s.store.GetVersionCompareRun(r.Context(), runID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	comparisonExcludeKeys := buildComparisonExcludeKeySet(run.ExcludeKnownSystemFields, run.IgnorePropertyKeys)
	lines := buildDeterministicInstructionLines(run.Diff, run.SelectionState, comparisonExcludeKeys, false)
	payload := map[string]any{
		"compare_run_id": run.ID,
		"status":         "stubbed",
		"generated_at":   time.Now().UTC(),
		"instructions":   lines,
		"target":         run.TargetWorkspaceSlug,
	}
	preview, err := s.store.CreateApplyPayloadPreview(r.Context(), run.ID, payload, "stubbed")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, preview)
}

func (s *Server) executeRunComparison(ctx context.Context, run store.Run) error {
	token, baseURL, err := s.resolveStoredCredentialInputs(ctx)
	if err != nil {
		return err
	}

	client := smartsuite.NewClient(baseURL, token)
	accounts, err := client.ListAccounts(ctx)
	if err != nil {
		return err
	}

	sourceAccountID := accountIDBySlug(accounts, run.SourceWorkspace)
	destinationAccountID := accountIDBySlug(accounts, run.DestinationWorkspace)
	if sourceAccountID == 0 || destinationAccountID == 0 {
		return fmt.Errorf("could not resolve account IDs for source or destination workspace")
	}

	sourceSolutions, err := client.ListSolutions(ctx, sourceAccountID, run.SourceWorkspace)
	if err != nil {
		return err
	}
	destinationSolutions, err := client.ListSolutions(ctx, destinationAccountID, run.DestinationWorkspace)
	if err != nil {
		return err
	}

	selectedSource := selectSourceSolutions(sourceSolutions, run.SourceSolutions)
	scopedDestination, ignoredDestination := scopeDestinationToSource(selectedSource, destinationSolutions)
	manifest := buildSolutionManifest(selectedSource, scopedDestination, ignoredDestination)

	sourceBundles := make(map[string]smartsuite.SolutionBundle)
	destinationBundles := make(map[string]smartsuite.SolutionBundle)
	warnings := make([]string, 0)
	for _, solution := range selectedSource {
		bundle, bundleErr := client.GetSolutionBundle(ctx, sourceAccountID, solution.ID)
		if bundleErr != nil {
			warnings = append(warnings, fmt.Sprintf("source bundle unavailable for '%s': %v", solution.Name, bundleErr))
			continue
		}
		sourceBundles[solution.ID] = bundle
	}
	for _, solution := range scopedDestination {
		bundle, bundleErr := client.GetSolutionBundle(ctx, destinationAccountID, solution.ID)
		if bundleErr != nil {
			warnings = append(warnings, fmt.Sprintf("destination bundle unavailable for '%s': %v", solution.Name, bundleErr))
			continue
		}
		destinationBundles[solution.ID] = bundle
	}
	defaultExcludedKeys := buildComparisonExcludeKeySet(true, defaultExcludedComparisonPropertyKeys)
	enrichManifestWithSchemaDiff(manifest, selectedSource, scopedDestination, sourceBundles, destinationBundles, warnings, defaultExcludedKeys)

	sourceSnapshot := map[string]any{
		"workspace":        run.SourceWorkspace,
		"solutions":        selectedSource,
		"solution_bundles": sourceBundles,
	}
	destinationSnapshot := map[string]any{
		"workspace":               run.DestinationWorkspace,
		"solutions":               scopedDestination,
		"ignored_solutions_count": ignoredDestination,
		"solution_bundles":        destinationBundles,
	}

	return s.store.SaveRunResult(ctx, run.ID, sourceSnapshot, destinationSnapshot, manifest)
}

func accountIDBySlug(accounts []smartsuite.Account, slug string) int64 {
	normalized := strings.TrimSpace(strings.ToLower(slug))
	for _, account := range accounts {
		if strings.TrimSpace(strings.ToLower(account.Slug)) == normalized {
			return account.ID
		}
	}
	return 0
}

func selectSourceSolutions(all []smartsuite.Solution, selectedIDs []string) []smartsuite.Solution {
	selectedSet := make(map[string]struct{})
	for _, id := range selectedIDs {
		normalized := strings.TrimSpace(strings.ToLower(id))
		if normalized == "" {
			continue
		}
		selectedSet[normalized] = struct{}{}
	}

	if len(selectedSet) == 0 {
		return []smartsuite.Solution{}
	}

	out := make([]smartsuite.Solution, 0, len(selectedSet))
	for _, solution := range all {
		if _, ok := selectedSet[strings.TrimSpace(strings.ToLower(solution.ID))]; ok {
			out = append(out, solution)
		}
	}
	return out
}

func buildSolutionManifest(source []smartsuite.Solution, destination []smartsuite.Solution, ignoredDestination int) map[string]any {
	sourceByName := make(map[string]smartsuite.Solution)
	destinationByName := make(map[string]smartsuite.Solution)

	for _, solution := range source {
		sourceByName[normalizeName(solution.Name)] = solution
	}
	for _, solution := range destination {
		destinationByName[normalizeName(solution.Name)] = solution
	}

	adds := make([]map[string]any, 0)
	deletes := make([]map[string]any, 0)
	matches := make([]map[string]any, 0)

	for key, src := range sourceByName {
		dst, ok := destinationByName[key]
		if !ok {
			deletes = append(deletes, map[string]any{
				"name":      src.Name,
				"source_id": src.ID,
			})
			continue
		}
		matches = append(matches, map[string]any{
			"name":           src.Name,
			"source_id":      src.ID,
			"destination_id": dst.ID,
		})
	}

	for key, dst := range destinationByName {
		if _, ok := sourceByName[key]; !ok {
			adds = append(adds, map[string]any{
				"name":           dst.Name,
				"destination_id": dst.ID,
			})
		}
	}

	sort.Slice(adds, func(i, j int) bool { return fmt.Sprint(adds[i]["name"]) < fmt.Sprint(adds[j]["name"]) })
	sort.Slice(deletes, func(i, j int) bool { return fmt.Sprint(deletes[i]["name"]) < fmt.Sprint(deletes[j]["name"]) })
	sort.Slice(matches, func(i, j int) bool { return fmt.Sprint(matches[i]["name"]) < fmt.Sprint(matches[j]["name"]) })

	return map[string]any{
		"generated_at": time.Now().UTC(),
		"summary": map[string]any{
			"source_selected":     len(source),
			"destination_scoped":  len(destination),
			"destination_ignored": ignoredDestination,
			"adds":                len(adds),
			"deletes":             len(deletes),
			"matches":             len(matches),
			"modifies":            0,
			"tables_adds":         0,
			"tables_deletes":      0,
			"tables_modifies":     0,
			"tables_matches":      0,
			"fields_adds":         0,
			"fields_deletes":      0,
			"fields_matches":      0,
			"fields_modifies":     0,
		},
		"solutions": map[string]any{
			"adds":     adds,
			"deletes":  deletes,
			"matches":  matches,
			"modifies": []map[string]any{},
		},
		"details": map[string]any{
			"solutions": []map[string]any{},
		},
		"warnings": []string{},
	}
}

func scopeDestinationToSource(source []smartsuite.Solution, destination []smartsuite.Solution) ([]smartsuite.Solution, int) {
	if len(source) == 0 {
		return []smartsuite.Solution{}, len(destination)
	}

	sourceNames := make(map[string]struct{}, len(source))
	for _, solution := range source {
		sourceNames[normalizeName(solution.Name)] = struct{}{}
	}

	scoped := make([]smartsuite.Solution, 0, len(source))
	for _, solution := range destination {
		if _, ok := sourceNames[normalizeName(solution.Name)]; ok {
			scoped = append(scoped, solution)
		}
	}

	ignored := len(destination) - len(scoped)
	if ignored < 0 {
		ignored = 0
	}
	return scoped, ignored
}

func normalizeName(value string) string {
	return strings.TrimSpace(strings.ToLower(value))
}

func snapshotSolutionsFromVersionSnapshot(snapshot map[string]any) []smartsuite.Solution {
	rawSolutions, ok := snapshot["solutions"]
	if !ok {
		return []smartsuite.Solution{}
	}
	payload, err := json.Marshal(rawSolutions)
	if err != nil {
		return []smartsuite.Solution{}
	}
	var out []smartsuite.Solution
	if err = json.Unmarshal(payload, &out); err != nil {
		return []smartsuite.Solution{}
	}
	return out
}

func snapshotBundlesFromVersionSnapshot(snapshot map[string]any) map[string]smartsuite.SolutionBundle {
	rawBundles, ok := snapshot["solution_bundles"]
	if !ok {
		return map[string]smartsuite.SolutionBundle{}
	}
	payload, err := json.Marshal(rawBundles)
	if err != nil {
		return map[string]smartsuite.SolutionBundle{}
	}
	var out map[string]smartsuite.SolutionBundle
	if err = json.Unmarshal(payload, &out); err != nil {
		return map[string]smartsuite.SolutionBundle{}
	}
	if out == nil {
		return map[string]smartsuite.SolutionBundle{}
	}
	return out
}

func enrichManifestWithSchemaDiff(
	manifest map[string]any,
	sourceSolutions []smartsuite.Solution,
	destinationSolutions []smartsuite.Solution,
	sourceBundles map[string]smartsuite.SolutionBundle,
	destinationBundles map[string]smartsuite.SolutionBundle,
	warnings []string,
	excludedKeys map[string]struct{},
) {
	sourceByName := make(map[string]smartsuite.Solution)
	destinationByName := make(map[string]smartsuite.Solution)
	for _, solution := range sourceSolutions {
		sourceByName[normalizeName(solution.Name)] = solution
	}
	for _, solution := range destinationSolutions {
		destinationByName[normalizeName(solution.Name)] = solution
	}

	tableAdds := 0
	tableDeletes := 0
	tableModifies := 0
	tableMatches := 0
	fieldAdds := 0
	fieldDeletes := 0
	fieldMatches := 0
	fieldModifies := 0
	solutionModifies := 0
	perSolution := make([]map[string]any, 0)
	solutionModifyDetails := make([]map[string]any, 0)

	for key, sourceSolution := range sourceByName {
		destinationSolution, ok := destinationByName[key]
		if !ok {
			continue
		}

		sourceBundle := sourceBundles[sourceSolution.ID]
		destinationBundle := destinationBundles[destinationSolution.ID]
		diff := compareSolutionBundles(sourceBundle, destinationBundle, excludedKeys)
		if len(diff.solutionMetadataChanges) > 0 {
			solutionModifies++
			solutionModifyDetails = append(solutionModifyDetails, map[string]any{
				"name":             sourceSolution.Name,
				"source_id":        sourceSolution.ID,
				"destination_id":   destinationSolution.ID,
				"changed":          []string{"properties"},
				"metadata_changes": diff.solutionMetadataChanges,
			})
		}
		perSolution = append(perSolution, map[string]any{
			"name":           sourceSolution.Name,
			"source_id":      sourceSolution.ID,
			"destination_id": destinationSolution.ID,
			"solution": map[string]any{
				"changed":          mapChangedKeys(len(diff.solutionMetadataChanges) > 0, "properties"),
				"metadata_changes": diff.solutionMetadataChanges,
			},
			"tables": map[string]any{
				"adds":     diff.tableAdds,
				"deletes":  diff.tableDeletes,
				"modifies": diff.tableModifies,
				"matches":  diff.tableMatches,
				"details": map[string]any{
					"adds":     diff.tableAddDetails,
					"deletes":  diff.tableDeleteDetails,
					"modifies": diff.tableModifyDetails,
					"matches":  diff.tableMatchDetails,
				},
			},
			"fields": map[string]any{
				"adds":     diff.fieldAdds,
				"deletes":  diff.fieldDeletes,
				"matches":  diff.fieldMatches,
				"modifies": diff.fieldModifies,
			},
		})
		tableAdds += diff.tableAdds
		tableDeletes += diff.tableDeletes
		tableModifies += diff.tableModifies
		tableMatches += diff.tableMatches
		fieldAdds += diff.fieldAdds
		fieldDeletes += diff.fieldDeletes
		fieldMatches += diff.fieldMatches
		fieldModifies += diff.fieldModifies
	}

	sort.Slice(perSolution, func(i, j int) bool {
		return fmt.Sprint(perSolution[i]["name"]) < fmt.Sprint(perSolution[j]["name"])
	})
	sort.Slice(solutionModifyDetails, func(i, j int) bool {
		return fmt.Sprint(solutionModifyDetails[i]["name"]) < fmt.Sprint(solutionModifyDetails[j]["name"])
	})

	if summaryRaw, ok := manifest["summary"]; ok {
		if summary, ok := summaryRaw.(map[string]any); ok {
			summary["tables_adds"] = tableAdds
			summary["tables_deletes"] = tableDeletes
			summary["tables_modifies"] = tableModifies
			summary["tables_matches"] = tableMatches
			summary["fields_adds"] = fieldAdds
			summary["fields_deletes"] = fieldDeletes
			summary["fields_matches"] = fieldMatches
			summary["fields_modifies"] = fieldModifies
			summary["modifies"] = solutionModifies
		}
	}

	manifest["details"] = map[string]any{"solutions": perSolution}
	if solutionsRaw, ok := manifest["solutions"]; ok {
		if solutions, ok := solutionsRaw.(map[string]any); ok {
			solutions["modifies"] = solutionModifyDetails
		}
	}
	manifest["warnings"] = warnings
}

type bundleDiffSummary struct {
	tableAdds               int
	tableDeletes            int
	tableModifies           int
	tableMatches            int
	fieldAdds               int
	fieldDeletes            int
	fieldMatches            int
	fieldModifies           int
	solutionMetadataChanges []map[string]any
	tableAddDetails         []map[string]any
	tableDeleteDetails      []map[string]any
	tableModifyDetails      []map[string]any
	tableMatchDetails       []map[string]any
}

func compareSolutionBundles(source smartsuite.SolutionBundle, destination smartsuite.SolutionBundle, excludedKeys map[string]struct{}) bundleDiffSummary {
	sourceTables := make(map[string]smartsuite.Table)
	destinationTables := make(map[string]smartsuite.Table)
	for _, table := range source.Tables {
		sourceTables[normalizeName(table.Name)] = table
	}
	for _, table := range destination.Tables {
		destinationTables[normalizeName(table.Name)] = table
	}

	summary := bundleDiffSummary{
		tableAddDetails:         make([]map[string]any, 0),
		tableDeleteDetails:      make([]map[string]any, 0),
		tableModifyDetails:      make([]map[string]any, 0),
		tableMatchDetails:       make([]map[string]any, 0),
		solutionMetadataChanges: diffProperties(source.Properties, destination.Properties, excludedKeys),
	}
	for key, sourceTable := range sourceTables {
		destinationTable, ok := destinationTables[key]
		if !ok {
			summary.tableDeletes++
			summary.tableDeleteDetails = append(summary.tableDeleteDetails, map[string]any{
				"name":       sourceTable.Name,
				"source_id":  sourceTable.ID,
				"properties": sourceTable.Properties,
			})
			continue
		}
		fieldDiff := compareFields(sourceTable.Fields, destinationTable.Fields, excludedKeys)
		summary.fieldAdds += len(fieldDiff.adds)
		summary.fieldDeletes += len(fieldDiff.deletes)
		summary.fieldMatches += fieldDiff.matches
		summary.fieldModifies += len(fieldDiff.modifies)
		tableMetadataChanges := diffProperties(sourceTable.Properties, destinationTable.Properties, excludedKeys)
		tableFieldsPayload := map[string]any{
			"adds":     fieldsToManifestList(fieldDiff.adds),
			"deletes":  fieldsToManifestList(fieldDiff.deletes),
			"matches":  fieldDiff.matches,
			"modifies": fieldDiff.modifies,
		}
		tableHasChanges := len(fieldDiff.adds) > 0 || len(fieldDiff.deletes) > 0 || len(fieldDiff.modifies) > 0 || len(tableMetadataChanges) > 0
		tablePayload := map[string]any{
			"name":             sourceTable.Name,
			"source_id":        sourceTable.ID,
			"destination_id":   destinationTable.ID,
			"changed":          mapChangedKeys(len(tableMetadataChanges) > 0, "properties"),
			"metadata_changes": tableMetadataChanges,
			"fields":           tableFieldsPayload,
		}
		if tableHasChanges {
			summary.tableModifies++
			summary.tableModifyDetails = append(summary.tableModifyDetails, tablePayload)
		} else {
			summary.tableMatches++
			summary.tableMatchDetails = append(summary.tableMatchDetails, tablePayload)
		}
	}
	for key, destinationTable := range destinationTables {
		if _, ok := sourceTables[key]; !ok {
			summary.tableAdds++
			summary.tableAddDetails = append(summary.tableAddDetails, map[string]any{
				"name":           destinationTable.Name,
				"destination_id": destinationTable.ID,
				"properties":     destinationTable.Properties,
			})
		}
	}
	sort.Slice(summary.tableAddDetails, func(i, j int) bool {
		return normalizeName(fmt.Sprint(summary.tableAddDetails[i]["name"])) < normalizeName(fmt.Sprint(summary.tableAddDetails[j]["name"]))
	})
	sort.Slice(summary.tableDeleteDetails, func(i, j int) bool {
		return normalizeName(fmt.Sprint(summary.tableDeleteDetails[i]["name"])) < normalizeName(fmt.Sprint(summary.tableDeleteDetails[j]["name"]))
	})
	sort.Slice(summary.tableModifyDetails, func(i, j int) bool {
		return normalizeName(fmt.Sprint(summary.tableModifyDetails[i]["name"])) < normalizeName(fmt.Sprint(summary.tableModifyDetails[j]["name"]))
	})
	sort.Slice(summary.tableMatchDetails, func(i, j int) bool {
		return normalizeName(fmt.Sprint(summary.tableMatchDetails[i]["name"])) < normalizeName(fmt.Sprint(summary.tableMatchDetails[j]["name"]))
	})
	return summary
}

type fieldDiffSummary struct {
	adds     []smartsuite.Field
	deletes  []smartsuite.Field
	matches  int
	modifies []map[string]any
}

func compareFields(source []smartsuite.Field, destination []smartsuite.Field, excludedKeys map[string]struct{}) fieldDiffSummary {
	sourceFields := make(map[string]smartsuite.Field)
	destinationFields := make(map[string]smartsuite.Field)
	for _, field := range source {
		key := normalizeFieldKey(field)
		if key != "" {
			sourceFields[key] = field
		}
	}
	for _, field := range destination {
		key := normalizeFieldKey(field)
		if key != "" {
			destinationFields[key] = field
		}
	}

	out := fieldDiffSummary{
		adds:     make([]smartsuite.Field, 0),
		deletes:  make([]smartsuite.Field, 0),
		modifies: make([]map[string]any, 0),
	}
	for key, sourceField := range sourceFields {
		destinationField, ok := destinationFields[key]
		if !ok {
			out.deletes = append(out.deletes, sourceField)
			continue
		}
		out.matches++
		changed := make([]string, 0, 2)
		if normalizeName(sourceField.Name) != normalizeName(destinationField.Name) {
			changed = append(changed, "name")
		}
		if normalizeName(sourceField.Type) != normalizeName(destinationField.Type) {
			changed = append(changed, "type")
		}
		metadataChanges := diffProperties(sourceField.Properties, destinationField.Properties, excludedKeys)
		if len(metadataChanges) > 0 {
			changed = append(changed, "properties")
		}
		if len(changed) > 0 {
			changeType := "name_and_type"
			if len(changed) == 1 {
				if changed[0] == "name" {
					changeType = "rename_only"
				} else if changed[0] == "type" {
					changeType = "type_only"
				} else if changed[0] == "properties" {
					changeType = "properties_only"
				}
			} else if !(containsString(changed, "name") && containsString(changed, "type")) {
				changeType = "composite"
			}
			out.modifies = append(out.modifies, map[string]any{
				"change_type":      changeType,
				"slug":             normalizeFieldIdentifier(sourceField, destinationField),
				"source":           fieldToManifestMap(sourceField),
				"destination":      fieldToManifestMap(destinationField),
				"changed":          changed,
				"metadata_changes": metadataChanges,
			})
		}
	}
	for key, destinationField := range destinationFields {
		if _, ok := sourceFields[key]; !ok {
			out.adds = append(out.adds, destinationField)
		}
	}
	sort.Slice(out.modifies, func(i, j int) bool {
		left := normalizeName(fmt.Sprint(out.modifies[i]["slug"]))
		right := normalizeName(fmt.Sprint(out.modifies[j]["slug"]))
		return left < right
	})
	return out
}

func normalizeFieldKey(field smartsuite.Field) string {
	if strings.TrimSpace(field.Slug) != "" {
		return normalizeName(field.Slug)
	}
	return normalizeName(field.Name)
}

func normalizeFieldIdentifier(source smartsuite.Field, destination smartsuite.Field) string {
	if slug := strings.TrimSpace(source.Slug); slug != "" {
		return slug
	}
	if slug := strings.TrimSpace(destination.Slug); slug != "" {
		return slug
	}
	return strings.TrimSpace(source.Name)
}

func fieldToManifestMap(field smartsuite.Field) map[string]any {
	return map[string]any{
		"slug":       strings.TrimSpace(field.Slug),
		"name":       strings.TrimSpace(field.Name),
		"type":       strings.TrimSpace(field.Type),
		"properties": field.Properties,
	}
}

func fieldsToManifestList(fields []smartsuite.Field) []map[string]any {
	if len(fields) == 0 {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		out = append(out, fieldToManifestMap(field))
	}
	sort.Slice(out, func(i, j int) bool {
		left := normalizeName(fmt.Sprint(out[i]["slug"]))
		right := normalizeName(fmt.Sprint(out[j]["slug"]))
		if left == right {
			return normalizeName(fmt.Sprint(out[i]["name"])) < normalizeName(fmt.Sprint(out[j]["name"]))
		}
		return left < right
	})
	return out
}

func mapChangedKeys(include bool, keys ...string) []string {
	if !include {
		return []string{}
	}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func normalizeIgnorePropertyKeys(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		normalized := normalizeName(value)
		if normalized == "" {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		out = append(out, normalized)
	}
	sort.Strings(out)
	return out
}

func buildComparisonExcludeKeySet(enabled bool, keys []string) map[string]struct{} {
	out := make(map[string]struct{})
	if !enabled {
		return out
	}
	for _, key := range normalizeIgnorePropertyKeys(keys) {
		out[key] = struct{}{}
	}
	return out
}

func diffProperties(source map[string]any, destination map[string]any, excludedKeys map[string]struct{}) []map[string]any {
	changes := make([]map[string]any, 0)
	diffAny("$.properties", source, destination, &changes, excludedKeys)
	sort.Slice(changes, func(i, j int) bool {
		return fmt.Sprint(changes[i]["path"]) < fmt.Sprint(changes[j]["path"])
	})
	return changes
}

func diffAny(path string, source any, destination any, changes *[]map[string]any, excludedKeys map[string]struct{}) {
	if valuesEquivalent(source, destination) {
		return
	}

	sourceMap, sourceIsMap := source.(map[string]any)
	destinationMap, destinationIsMap := destination.(map[string]any)
	if sourceIsMap || destinationIsMap {
		diffMap(path, sourceMap, destinationMap, changes, excludedKeys)
		return
	}

	sourceSlice, sourceIsSlice := source.([]any)
	destinationSlice, destinationIsSlice := destination.([]any)
	if sourceIsSlice || destinationIsSlice {
		diffSlice(path, sourceSlice, destinationSlice, changes, excludedKeys)
		return
	}

	*changes = append(*changes, map[string]any{
		"path":        path,
		"change_type": "modify",
		"source":      source,
		"destination": destination,
	})
}

func diffSlice(path string, source []any, destination []any, changes *[]map[string]any, excludedKeys map[string]struct{}) {
	if source == nil {
		source = []any{}
	}
	if destination == nil {
		destination = []any{}
	}
	if reflect.DeepEqual(source, destination) {
		return
	}

	// Prefer semantic diffing for object arrays using stable identifiers
	// so instruction output only includes changed entries.
	sourceByKey, sourceKeys, sourceOK := objectSliceByIdentity(source)
	destinationByKey, destinationKeys, destinationOK := objectSliceByIdentity(destination)
	if sourceOK && destinationOK {
		union := make(map[string]struct{}, len(sourceKeys)+len(destinationKeys))
		for _, key := range sourceKeys {
			union[key] = struct{}{}
		}
		for _, key := range destinationKeys {
			union[key] = struct{}{}
		}
		keys := make([]string, 0, len(union))
		for key := range union {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		for _, key := range keys {
			nextPath := fmt.Sprintf("%s[%s]", path, key)
			sourceItem, sourceExists := sourceByKey[key]
			destinationItem, destinationExists := destinationByKey[key]
			if !sourceExists && destinationExists {
				*changes = append(*changes, map[string]any{
					"path":        nextPath,
					"change_type": "add",
					"destination": destinationItem,
				})
				continue
			}
			if sourceExists && !destinationExists {
				*changes = append(*changes, map[string]any{
					"path":        nextPath,
					"change_type": "delete",
					"source":      sourceItem,
				})
				continue
			}
			diffMap(nextPath, sourceItem, destinationItem, changes, excludedKeys)
		}
		return
	}

	// Fallback: index-level diffing still avoids full-array payloads.
	minLen := len(source)
	if len(destination) < minLen {
		minLen = len(destination)
	}
	for i := 0; i < minLen; i++ {
		diffAny(fmt.Sprintf("%s[%d]", path, i), source[i], destination[i], changes, excludedKeys)
	}
	for i := minLen; i < len(source); i++ {
		*changes = append(*changes, map[string]any{
			"path":        fmt.Sprintf("%s[%d]", path, i),
			"change_type": "delete",
			"source":      source[i],
		})
	}
	for i := minLen; i < len(destination); i++ {
		*changes = append(*changes, map[string]any{
			"path":        fmt.Sprintf("%s[%d]", path, i),
			"change_type": "add",
			"destination": destination[i],
		})
	}
}

func objectSliceByIdentity(values []any) (map[string]map[string]any, []string, bool) {
	out := make(map[string]map[string]any, len(values))
	keys := make([]string, 0, len(values))
	for _, item := range values {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, nil, false
		}
		key, ok := identityFromObject(object)
		if !ok {
			return nil, nil, false
		}
		if _, exists := out[key]; exists {
			return nil, nil, false
		}
		out[key] = object
		keys = append(keys, key)
	}
	return out, keys, true
}

func identityFromObject(item map[string]any) (string, bool) {
	candidates := []string{"id", "value", "slug", "key", "name", "label"}
	for _, candidate := range candidates {
		value, ok := item[candidate]
		if !ok {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			continue
		}
		return fmt.Sprintf("%s=%s", candidate, text), true
	}
	return "", false
}

func diffMap(path string, source map[string]any, destination map[string]any, changes *[]map[string]any, excludedKeys map[string]struct{}) {
	if source == nil {
		source = map[string]any{}
	}
	if destination == nil {
		destination = map[string]any{}
	}

	keys := make(map[string]struct{}, len(source)+len(destination))
	for key := range source {
		keys[key] = struct{}{}
	}
	for key := range destination {
		keys[key] = struct{}{}
	}

	sortedKeys := make([]string, 0, len(keys))
	for key := range keys {
		sortedKeys = append(sortedKeys, key)
	}
	sort.Slice(sortedKeys, func(i, j int) bool { return sortedKeys[i] < sortedKeys[j] })

	for _, key := range sortedKeys {
		nextPath := path + "." + key
		if shouldExcludeComparisonProperty(nextPath, key, excludedKeys) {
			continue
		}
		sourceValue, sourceOK := source[key]
		destinationValue, destinationOK := destination[key]
		if !sourceOK {
			sourceValue = nil
		}
		if !destinationOK {
			destinationValue = nil
		}
		if valuesEquivalent(sourceValue, destinationValue) {
			continue
		}
		if !sourceOK && destinationOK {
			*changes = append(*changes, map[string]any{
				"path":        nextPath,
				"change_type": "add",
				"destination": destinationValue,
			})
			continue
		}
		if sourceOK && !destinationOK {
			*changes = append(*changes, map[string]any{
				"path":        nextPath,
				"change_type": "delete",
				"source":      sourceValue,
			})
			continue
		}
		diffAny(nextPath, sourceValue, destinationValue, changes, excludedKeys)
	}
}

func shouldExcludeComparisonProperty(path string, key string, excludedKeys map[string]struct{}) bool {
	normalizedKey := normalizeName(key)
	if _, excluded := excludedKeys[normalizedKey]; excluded {
		return true
	}
	normalizedPath := normalizeName(path)
	for excludedKey := range excludedKeys {
		if strings.Contains(normalizedPath, "."+excludedKey) {
			return true
		}
	}
	return false
}

func valuesEquivalent(source any, destination any) bool {
	if reflect.DeepEqual(source, destination) {
		return true
	}
	if emptyLike(source) && emptyLike(destination) {
		return true
	}
	return false
}

func emptyLike(value any) bool {
	if value == nil {
		return true
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) == ""
	}
	return false
}

func applyKnownSystemFieldExclusion(manifest map[string]any, excludedKeys map[string]struct{}) {
	solutions, _ := manifest["details"].(map[string]any)["solutions"].([]map[string]any)
	if len(solutions) == 0 {
		// details is likely []any due decoding; handle generic next
		solutionsAny, ok := manifest["details"].(map[string]any)["solutions"].([]any)
		if !ok {
			return
		}
		converted := make([]map[string]any, 0, len(solutionsAny))
		for _, item := range solutionsAny {
			m, ok := item.(map[string]any)
			if ok {
				converted = append(converted, m)
			}
		}
		solutions = converted
	}

	tableAdds := 0
	tableDeletes := 0
	tableModifies := 0
	tableMatches := 0
	fieldAdds := 0
	fieldDeletes := 0
	fieldModifies := 0
	fieldMatches := 0
	solutionModifies := 0

	for _, solution := range solutions {
		solutionFieldAdds := 0
		solutionFieldDeletes := 0
		solutionFieldModifies := 0
		solutionFieldMatches := 0

		solutionMeta := filterMetadataChanges(solutionPathMetadataChanges(solution), excludedKeys)
		solution["solution"] = map[string]any{
			"changed":          mapChangedKeys(len(solutionMeta) > 0, "properties"),
			"metadata_changes": solutionMeta,
		}
		if len(solutionMeta) > 0 {
			solutionModifies++
		}

		tablesRaw, _ := solution["tables"].(map[string]any)
		detailsRaw, _ := tablesRaw["details"].(map[string]any)
		modifies := toMapSlice(detailsRaw["modifies"])
		matches := toMapSlice(detailsRaw["matches"])

		filteredModifies := make([]map[string]any, 0, len(modifies))
		filteredMatches := make([]map[string]any, 0, len(matches))
		for _, table := range modifies {
			fieldsMap, _ := table["fields"].(map[string]any)
			adds := filterFieldList(toMapSlice(fieldsMap["adds"]))
			deletes := filterFieldList(toMapSlice(fieldsMap["deletes"]))
			mods := filterFieldModifies(toMapSlice(fieldsMap["modifies"]), excludedKeys)
			tableMeta := filterMetadataChanges(toMapSlice(table["metadata_changes"]), excludedKeys)
			fieldsMap["adds"] = adds
			fieldsMap["deletes"] = deletes
			fieldsMap["modifies"] = mods
			fieldsMap["matches"] = asInt(fieldsMap["matches"])

			changed := mapChangedKeys(len(tableMeta) > 0, "properties")
			table["changed"] = changed
			table["metadata_changes"] = tableMeta

			solutionFieldAdds += len(adds)
			solutionFieldDeletes += len(deletes)
			solutionFieldModifies += len(mods)
			solutionFieldMatches += asInt(fieldsMap["matches"])

			if len(adds) == 0 && len(deletes) == 0 && len(mods) == 0 && len(tableMeta) == 0 {
				filteredMatches = append(filteredMatches, table)
			} else {
				filteredModifies = append(filteredModifies, table)
			}
		}

		// Re-evaluate existing matches with filtered fields.
		for _, table := range matches {
			fieldsMap, _ := table["fields"].(map[string]any)
			adds := filterFieldList(toMapSlice(fieldsMap["adds"]))
			deletes := filterFieldList(toMapSlice(fieldsMap["deletes"]))
			mods := filterFieldModifies(toMapSlice(fieldsMap["modifies"]), excludedKeys)
			tableMeta := filterMetadataChanges(toMapSlice(table["metadata_changes"]), excludedKeys)
			fieldsMap["adds"] = adds
			fieldsMap["deletes"] = deletes
			fieldsMap["modifies"] = mods
			fieldsMap["matches"] = asInt(fieldsMap["matches"])
			table["changed"] = mapChangedKeys(len(tableMeta) > 0, "properties")
			table["metadata_changes"] = tableMeta
			solutionFieldAdds += len(adds)
			solutionFieldDeletes += len(deletes)
			solutionFieldModifies += len(mods)
			solutionFieldMatches += asInt(fieldsMap["matches"])
			if len(adds) == 0 && len(deletes) == 0 && len(mods) == 0 && len(tableMeta) == 0 {
				filteredMatches = append(filteredMatches, table)
			} else {
				filteredModifies = append(filteredModifies, table)
			}
		}

		addTables := toMapSlice(detailsRaw["adds"])
		deleteTables := toMapSlice(detailsRaw["deletes"])
		tableAdds += len(addTables)
		tableDeletes += len(deleteTables)
		tableModifies += len(filteredModifies)
		tableMatches += len(filteredMatches)

		detailsRaw["modifies"] = filteredModifies
		detailsRaw["matches"] = filteredMatches
		tablesRaw["adds"] = len(addTables)
		tablesRaw["deletes"] = len(deleteTables)
		tablesRaw["modifies"] = len(filteredModifies)
		tablesRaw["matches"] = len(filteredMatches)
		fieldAdds += solutionFieldAdds
		fieldDeletes += solutionFieldDeletes
		fieldModifies += solutionFieldModifies
		fieldMatches += solutionFieldMatches
		solution["fields"] = map[string]any{
			"adds":     solutionFieldAdds,
			"deletes":  solutionFieldDeletes,
			"matches":  solutionFieldMatches,
			"modifies": solutionFieldModifies,
		}
	}

	if summary, ok := manifest["summary"].(map[string]any); ok {
		summary["tables_adds"] = tableAdds
		summary["tables_deletes"] = tableDeletes
		summary["tables_modifies"] = tableModifies
		summary["tables_matches"] = tableMatches
		summary["fields_adds"] = fieldAdds
		summary["fields_deletes"] = fieldDeletes
		summary["fields_modifies"] = fieldModifies
		summary["fields_matches"] = fieldMatches
		summary["modifies"] = solutionModifies
	}
}

func solutionPathMetadataChanges(solution map[string]any) []map[string]any {
	solutionMap, ok := solution["solution"].(map[string]any)
	if !ok {
		return []map[string]any{}
	}
	return toMapSlice(solutionMap["metadata_changes"])
}

func filterMetadataChanges(changes []map[string]any, excludedKeys map[string]struct{}) []map[string]any {
	out := make([]map[string]any, 0, len(changes))
	for _, change := range changes {
		path := normalizeName(fmt.Sprint(change["path"]))
		if strings.Contains(path, "first_created") {
			continue
		}
		if isExcludedPropertyPath(path, excludedKeys) {
			continue
		}
		out = append(out, change)
	}
	return out
}

func filterFieldList(fields []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		key := normalizeName(fmt.Sprint(field["slug"]) + " " + fmt.Sprint(field["name"]))
		if strings.Contains(key, "first_created") {
			continue
		}
		out = append(out, field)
	}
	return out
}

func filterFieldModifies(fields []map[string]any, excludedKeys map[string]struct{}) []map[string]any {
	out := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		key := normalizeName(fmt.Sprint(field["slug"]))
		if strings.Contains(key, "first_created") {
			continue
		}
		field["metadata_changes"] = filterMetadataChanges(toMapSlice(field["metadata_changes"]), excludedKeys)
		out = append(out, field)
	}
	return out
}

func toMapSlice(raw any) []map[string]any {
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return []map[string]any{}
	}
}

func asInt(raw any) int {
	switch typed := raw.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func buildSelectionStateFromManifest(manifest map[string]any, excludedKeys map[string]struct{}) map[string]any {
	state := make(map[string]any)
	for _, line := range buildDeterministicInstructionLines(manifest, map[string]any{}, excludedKeys, false) {
		state[line] = true
	}
	return state
}

func applySelectionCascade(selection map[string]any, nodePath string, include bool) map[string]any {
	if selection == nil {
		selection = map[string]any{}
	}
	updated := make(map[string]any, len(selection)+1)
	for key, value := range selection {
		updated[key] = value
	}
	found := false
	for key := range updated {
		if strings.HasPrefix(key, nodePath) {
			updated[key] = include
			found = true
		}
	}
	if !found {
		updated[nodePath] = include
	}
	return updated
}

func buildDeterministicInstructionLines(manifest map[string]any, selection map[string]any, excludedKeys map[string]struct{}, modificationsOnly bool) []string {
	lines := make([]string, 0)
	seen := make(map[string]struct{})
	appendLine := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		if !isIncluded(selection, line) {
			return
		}
		if _, ok := seen[line]; ok {
			return
		}
		seen[line] = struct{}{}
		lines = append(lines, line)
	}

	solutions := mapOrEmpty(manifest["solutions"])
	if !modificationsOnly {
		for _, solution := range toMapSlice(solutions["adds"]) {
			appendLine(fmt.Sprintf("ADD SOLUTION: %s", strings.TrimSpace(fmt.Sprint(solution["name"]))))
		}
		for _, solution := range toMapSlice(solutions["deletes"]) {
			appendLine(fmt.Sprintf("DELETE SOLUTION: %s", strings.TrimSpace(fmt.Sprint(solution["name"]))))
		}
	}
	for _, solution := range toMapSlice(solutions["modifies"]) {
		appendLine(fmt.Sprintf("MODIFY SOLUTION: %s", strings.TrimSpace(fmt.Sprint(solution["name"]))))
	}

	details, _ := manifest["details"].(map[string]any)
	for _, solution := range toMapSlice(details["solutions"]) {
		solutionName := strings.TrimSpace(fmt.Sprint(solution["name"]))
		tables, _ := solution["tables"].(map[string]any)
		tableDetails, _ := tables["details"].(map[string]any)

		if !modificationsOnly {
			for _, table := range toMapSlice(tableDetails["adds"]) {
				tableName := strings.TrimSpace(fmt.Sprint(table["name"]))
				appendLine(fmt.Sprintf("ADD TABLE: %s -> %s", solutionName, tableName))
				for _, add := range toMapSlice(tablePath(table, "fields", "adds")) {
					fieldRef := fieldRefLabel(add)
					appendLine(fmt.Sprintf("ADD FIELD: %s -> %s -> %s | SET %s", solutionName, tableName, fieldRef, fieldSetPayload(add, excludedKeys)))
				}
			}
			for _, table := range toMapSlice(tableDetails["deletes"]) {
				tableName := strings.TrimSpace(fmt.Sprint(table["name"]))
				appendLine(fmt.Sprintf("DELETE TABLE: %s -> %s", solutionName, tableName))
				for _, del := range toMapSlice(tablePath(table, "fields", "deletes")) {
					fieldRef := fieldRefLabel(del)
					appendLine(fmt.Sprintf("DELETE FIELD: %s -> %s -> %s | CURRENT %s", solutionName, tableName, fieldRef, fieldSetPayload(del, excludedKeys)))
				}
			}
		}
		for _, table := range toMapSlice(tableDetails["modifies"]) {
			tableName := strings.TrimSpace(fmt.Sprint(table["name"]))
			appendLine(fmt.Sprintf("MODIFY TABLE: %s -> %s", solutionName, tableName))
			if !modificationsOnly {
				for _, add := range toMapSlice(tablePath(table, "fields", "adds")) {
					fieldRef := fieldRefLabel(add)
					appendLine(fmt.Sprintf("ADD FIELD: %s -> %s -> %s | SET %s", solutionName, tableName, fieldRef, fieldSetPayload(add, excludedKeys)))
				}
				for _, del := range toMapSlice(tablePath(table, "fields", "deletes")) {
					fieldRef := fieldRefLabel(del)
					appendLine(fmt.Sprintf("DELETE FIELD: %s -> %s -> %s | CURRENT %s", solutionName, tableName, fieldRef, fieldSetPayload(del, excludedKeys)))
				}
			}
			for _, mod := range toMapSlice(tablePath(table, "fields", "modifies")) {
				fieldID := strings.TrimSpace(fmt.Sprint(mod["slug"]))
				source := mapOrEmpty(mod["source"])
				destination := mapOrEmpty(mod["destination"])
				if fieldID == "" {
					fieldID = fieldRefLabel(destination)
				}
				if fieldID == "" {
					fieldID = fieldRefLabel(source)
				}
				changeType := strings.TrimSpace(fmt.Sprint(mod["change_type"]))
				appendLine(fmt.Sprintf(
					"MODIFY FIELD: %s -> %s -> %s (%s) | CHANGES %s",
					solutionName,
					tableName,
					fieldID,
					changeType,
					fieldModifyDeltaPayload(mod, excludedKeys),
				))
			}
		}
	}
	sort.Strings(lines)
	return lines
}

func mapOrEmpty(raw any) map[string]any {
	typed, ok := raw.(map[string]any)
	if !ok || typed == nil {
		return map[string]any{}
	}
	return typed
}

func fieldRefLabel(field map[string]any) string {
	slug := strings.TrimSpace(fmt.Sprint(field["slug"]))
	if slug != "" {
		return slug
	}
	name := strings.TrimSpace(fmt.Sprint(field["name"]))
	if name != "" {
		return name
	}
	return "unknown_field"
}

func fieldSetPayload(field map[string]any, excludedKeys map[string]struct{}) string {
	if field == nil {
		return "{}"
	}
	payload := map[string]any{
		"slug": strings.TrimSpace(fmt.Sprint(field["slug"])),
		"name": strings.TrimSpace(fmt.Sprint(field["name"])),
		"type": strings.TrimSpace(fmt.Sprint(field["type"])),
	}
	if props, ok := field["properties"]; ok {
		payload["properties"] = sanitizeComparableProperties(props, excludedKeys)
	}
	bytes, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(bytes)
}

func fieldModifyDeltaPayload(mod map[string]any, excludedKeys map[string]struct{}) string {
	changed := toStringSlice(mod["changed"])
	source := mapOrEmpty(mod["source"])
	destination := mapOrEmpty(mod["destination"])
	delta := make(map[string]any)

	if containsString(changed, "name") {
		delta["name"] = map[string]any{
			"from": strings.TrimSpace(fmt.Sprint(source["name"])),
			"to":   strings.TrimSpace(fmt.Sprint(destination["name"])),
		}
	}
	if containsString(changed, "type") {
		delta["type"] = map[string]any{
			"from": strings.TrimSpace(fmt.Sprint(source["type"])),
			"to":   strings.TrimSpace(fmt.Sprint(destination["type"])),
		}
	}
	if containsString(changed, "properties") {
		delta["properties"] = filterMetadataChanges(toMapSlice(mod["metadata_changes"]), excludedKeys)
	}

	bytes, err := json.Marshal(delta)
	if err != nil {
		return "{}"
	}
	return string(bytes)
}

func toStringSlice(raw any) []string {
	switch typed := raw.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			text := strings.TrimSpace(fmt.Sprint(item))
			if text != "" {
				out = append(out, text)
			}
		}
		return out
	default:
		return []string{}
	}
}

func tablePath(table map[string]any, parent, child string) any {
	parentMap, _ := table[parent].(map[string]any)
	return parentMap[child]
}

func sanitizeComparableProperties(value any, excludedKeys map[string]struct{}) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if isExcludedComparisonKey(key, excludedKeys) {
				continue
			}
			out[key] = sanitizeComparableProperties(typed[key], excludedKeys)
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, sanitizeComparableProperties(item, excludedKeys))
		}
		return out
	default:
		return value
	}
}

func isExcludedComparisonKey(key string, excludedKeys map[string]struct{}) bool {
	normalized := normalizeName(key)
	if _, excluded := excludedKeys[normalized]; excluded {
		return true
	}
	for excludedKey := range excludedKeys {
		if strings.HasPrefix(normalized, excludedKey+"_") || strings.HasSuffix(normalized, "_"+excludedKey) {
			return true
		}
	}
	return false
}

func isExcludedPropertyPath(path string, excludedKeys map[string]struct{}) bool {
	normalized := normalizeName(path)
	trimmed := strings.TrimPrefix(normalized, "properties_")
	segments := strings.Split(trimmed, "_")
	for _, segment := range segments {
		if _, excluded := excludedKeys[segment]; excluded {
			return true
		}
	}
	return false
}

func isIncluded(selection map[string]any, key string) bool {
	if selection == nil {
		return true
	}
	raw, ok := selection[key]
	if !ok {
		return true
	}
	enabled, ok := raw.(bool)
	if !ok {
		return true
	}
	return enabled
}

func buildInstructionMarkdown(lines []string) string {
	if len(lines) == 0 {
		return "## Change Instructions\n\nNo selected changes.\n"
	}
	var b strings.Builder
	b.WriteString("## Change Instructions\n\n")
	for i, line := range lines {
		b.WriteString(fmt.Sprintf("%d. %s\n", i+1, line))
	}
	return b.String()
}

func expandUnmatchedSolutionDetails(
	manifest map[string]any,
	sourceSolutions []smartsuite.Solution,
	destinationSolutions []smartsuite.Solution,
	sourceBundles map[string]smartsuite.SolutionBundle,
	destinationBundles map[string]smartsuite.SolutionBundle,
) {
	solutionDetails := ensureManifestSolutionDetails(manifest)

	sourceByName := make(map[string]smartsuite.Solution)
	destinationByName := make(map[string]smartsuite.Solution)
	for _, solution := range sourceSolutions {
		sourceByName[normalizeName(solution.Name)] = solution
	}
	for _, solution := range destinationSolutions {
		destinationByName[normalizeName(solution.Name)] = solution
	}

	tableAdds := 0
	tableDeletes := 0
	fieldAdds := 0
	fieldDeletes := 0
	for _, solution := range destinationSolutions {
		if _, ok := sourceByName[normalizeName(solution.Name)]; ok {
			continue
		}
		bundle := destinationBundles[solution.ID]
		tableAddDetails := make([]map[string]any, 0, len(bundle.Tables))
		solutionFieldAdds := 0
		for _, table := range bundle.Tables {
			fieldList := fieldsToManifestList(table.Fields)
			solutionFieldAdds += len(fieldList)
			tableAddDetails = append(tableAddDetails, map[string]any{
				"name":           table.Name,
				"destination_id": table.ID,
				"properties":     table.Properties,
				"fields": map[string]any{
					"adds":     fieldList,
					"deletes":  []map[string]any{},
					"matches":  0,
					"modifies": []map[string]any{},
				},
			})
		}
		tableAdds += len(tableAddDetails)
		fieldAdds += solutionFieldAdds

		solutionDetails = append(solutionDetails, map[string]any{
			"name":           solution.Name,
			"source_id":      "",
			"destination_id": solution.ID,
			"solution": map[string]any{
				"changed":          []string{},
				"metadata_changes": []map[string]any{},
			},
			"tables": map[string]any{
				"adds":     len(tableAddDetails),
				"deletes":  0,
				"modifies": 0,
				"matches":  0,
				"details": map[string]any{
					"adds":     tableAddDetails,
					"deletes":  []map[string]any{},
					"modifies": []map[string]any{},
					"matches":  []map[string]any{},
				},
			},
			"fields": map[string]any{
				"adds":     solutionFieldAdds,
				"deletes":  0,
				"matches":  0,
				"modifies": 0,
			},
		})
	}

	for _, solution := range sourceSolutions {
		if _, ok := destinationByName[normalizeName(solution.Name)]; ok {
			continue
		}
		bundle := sourceBundles[solution.ID]
		tableDeleteDetails := make([]map[string]any, 0, len(bundle.Tables))
		solutionFieldDeletes := 0
		for _, table := range bundle.Tables {
			fieldList := fieldsToManifestList(table.Fields)
			solutionFieldDeletes += len(fieldList)
			tableDeleteDetails = append(tableDeleteDetails, map[string]any{
				"name":       table.Name,
				"source_id":  table.ID,
				"properties": table.Properties,
				"fields": map[string]any{
					"adds":     []map[string]any{},
					"deletes":  fieldList,
					"matches":  0,
					"modifies": []map[string]any{},
				},
			})
		}
		tableDeletes += len(tableDeleteDetails)
		fieldDeletes += solutionFieldDeletes

		solutionDetails = append(solutionDetails, map[string]any{
			"name":           solution.Name,
			"source_id":      solution.ID,
			"destination_id": "",
			"solution": map[string]any{
				"changed":          []string{},
				"metadata_changes": []map[string]any{},
			},
			"tables": map[string]any{
				"adds":     0,
				"deletes":  len(tableDeleteDetails),
				"modifies": 0,
				"matches":  0,
				"details": map[string]any{
					"adds":     []map[string]any{},
					"deletes":  tableDeleteDetails,
					"modifies": []map[string]any{},
					"matches":  []map[string]any{},
				},
			},
			"fields": map[string]any{
				"adds":     0,
				"deletes":  solutionFieldDeletes,
				"matches":  0,
				"modifies": 0,
			},
		})
	}

	sort.Slice(solutionDetails, func(i, j int) bool {
		return normalizeName(fmt.Sprint(solutionDetails[i]["name"])) < normalizeName(fmt.Sprint(solutionDetails[j]["name"]))
	})

	manifest["details"] = map[string]any{"solutions": solutionDetails}
	if summary, ok := manifest["summary"].(map[string]any); ok {
		summary["tables_adds"] = asInt(summary["tables_adds"]) + tableAdds
		summary["tables_deletes"] = asInt(summary["tables_deletes"]) + tableDeletes
		summary["fields_adds"] = asInt(summary["fields_adds"]) + fieldAdds
		summary["fields_deletes"] = asInt(summary["fields_deletes"]) + fieldDeletes
	}
}

func ensureManifestSolutionDetails(manifest map[string]any) []map[string]any {
	details, ok := manifest["details"].(map[string]any)
	if !ok {
		return []map[string]any{}
	}
	return toMapSlice(details["solutions"])
}

func (s *Server) resolveCredentialInputs(r *http.Request) (string, string, error) {
	token := strings.TrimSpace(r.Header.Get("X-SmartMan-Token"))
	baseURL := strings.TrimSpace(r.URL.Query().Get("base_url"))

	if token != "" {
		return token, baseURL, nil
	}

	credential, err := s.store.LatestCredential(r.Context())
	if err != nil {
		return "", "", fmt.Errorf("missing credentials header and no saved credential found")
	}

	if baseURL == "" {
		baseURL = credential.BaseURL
	}

	return credential.Token, baseURL, nil
}

func (s *Server) resolveStoredCredentialInputs(ctx context.Context) (string, string, error) {
	credential, err := s.store.LatestCredential(ctx)
	if err != nil {
		return "", "", fmt.Errorf("no saved credential found")
	}
	return credential.Token, strings.TrimSpace(credential.BaseURL), nil
}

func decodeCredentialsRequest(w http.ResponseWriter, r *http.Request) (credentialsRequest, bool) {
	var req credentialsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return credentialsRequest{}, false
	}

	req.Token = strings.TrimSpace(req.Token)
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	if req.Token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "token is required"})
		return credentialsRequest{}, false
	}

	return req, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-SmartMan-Token")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
