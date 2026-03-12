const API_BASE_URL = import.meta.env.VITE_API_BASE_URL ?? "http://localhost:8080";

type CredentialsTestResult = {
  authenticated: boolean;
  workspace_count: number;
};

export type CredentialsStatus = {
  configured: boolean;
  token?: string;
  base_url?: string;
  saved_at?: string;
};

export type WorkspaceOption = {
  id: string;
  name: string;
  display: string;
};

export type SolutionOption = {
  id: string;
  name: string;
  display: string;
};

type WorkspaceResponse = {
  workspaces: WorkspaceOption[];
};

type SourceSolutionsResponse = {
  workspace: string;
  solutions: SolutionOption[];
};

type RunRecord = {
  id: number;
  source_workspace: string;
  destination_workspace: string;
  source_solutions: string[];
  status: string;
  error?: string;
  created_at: string;
};

type RunsResponse = {
  runs: RunRecord[];
};

export type VersionPackage = {
  id: number;
  package_name: string;
  source_workspace_slug: string;
  source_workspace_name: string;
  selected_solution_ids: string[];
  selected_solution_names: string[];
  identity_hash: string;
  created_at: string;
};

export type PackageVersion = {
  id: number;
  package_id: number;
  version_number: number;
  version_semver: string;
  snapshot: Record<string, unknown>;
  diff_from_prior: Record<string, unknown>;
  created_at: string;
};

export type VersionCompareRun = {
  id: number;
  package_version_id: number;
  target_workspace_slug: string;
  target_workspace_name: string;
  target_snapshot: Record<string, unknown>;
  diff: Record<string, unknown>;
  selection_state: Record<string, unknown>;
  exclude_known_system_fields: boolean;
  ignore_property_keys: string[];
  status: string;
  error?: string;
  created_at: string;
  updated_at: string;
};

export type RunResult = {
  run_id: number;
  source_snapshot: {
    workspace: string;
    solutions: Array<{ id: string; name: string; display: string }>;
  };
  destination_snapshot: {
    workspace: string;
    solutions: Array<{ id: string; name: string; display: string }>;
  };
  manifest: {
    summary?: {
      source_selected?: number;
      destination_all?: number;
      destination_scoped?: number;
      destination_ignored?: number;
      adds?: number;
      deletes?: number;
      matches?: number;
      modifies?: number;
      tables_adds?: number;
      tables_deletes?: number;
      tables_modifies?: number;
      tables_matches?: number;
      fields_adds?: number;
      fields_deletes?: number;
      fields_matches?: number;
      fields_modifies?: number;
    };
    solutions?: {
      adds?: Array<{ name: string; destination_id: string }>;
      deletes?: Array<{ name: string; source_id: string }>;
      matches?: Array<{ name: string; source_id: string; destination_id: string }>;
      modifies?: Array<{
        name: string;
        source_id: string;
        destination_id: string;
        changed?: string[];
        metadata_changes?: Array<{
          path?: string;
          change_type?: "add" | "delete" | "modify";
          source?: unknown;
          destination?: unknown;
        }>;
      }>;
    };
    details?: {
      solutions?: Array<{
        name: string;
        source_id: string;
        destination_id: string;
        solution?: {
          changed?: string[];
          metadata_changes?: Array<{
            path?: string;
            change_type?: "add" | "delete" | "modify";
            source?: unknown;
            destination?: unknown;
          }>;
        };
        tables?: {
          adds?: number;
          deletes?: number;
          modifies?: number;
          matches?: number;
          details?: {
            adds?: Array<{ name: string; source_id?: string }>;
            deletes?: Array<{ name: string; destination_id?: string }>;
            modifies?: Array<{
              name: string;
              source_id?: string;
              destination_id?: string;
              changed?: string[];
              metadata_changes?: Array<{
                path?: string;
                change_type?: "add" | "delete" | "modify";
                source?: unknown;
                destination?: unknown;
              }>;
              fields?: {
                adds?: Array<{ slug?: string; name?: string; type?: string; properties?: Record<string, unknown> }>;
                deletes?: Array<{ slug?: string; name?: string; type?: string; properties?: Record<string, unknown> }>;
                matches?: number;
                modifies?: Array<{
                  change_type?: "rename_only" | "type_only" | "name_and_type" | "properties_only" | "composite" | string;
                  slug?: string;
                  source?: { slug?: string; name?: string; type?: string; properties?: Record<string, unknown> };
                  destination?: { slug?: string; name?: string; type?: string; properties?: Record<string, unknown> };
                  changed?: string[];
                  metadata_changes?: Array<{
                    path?: string;
                    change_type?: "add" | "delete" | "modify";
                    source?: unknown;
                    destination?: unknown;
                  }>;
                }>;
              };
            }>;
            matches?: Array<{
              name: string;
              source_id?: string;
              destination_id?: string;
              fields?: {
                adds?: Array<{ slug?: string; name?: string; type?: string }>;
                deletes?: Array<{ slug?: string; name?: string; type?: string }>;
                matches?: number;
                modifies?: Array<{
                  change_type?: "rename_only" | "type_only" | "name_and_type";
                  slug?: string;
                  source?: { slug?: string; name?: string; type?: string };
                  destination?: { slug?: string; name?: string; type?: string };
                  changed?: string[];
                }>;
              };
            }>;
          };
        };
      }>;
    };
    warnings?: string[];
  };
  updated_at: string;
};

export async function testCredentials(token: string, baseURL?: string): Promise<CredentialsTestResult> {
  const response = await fetch(`${API_BASE_URL}/api/credentials/test`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token, base_url: baseURL ?? "" }),
  });

  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  return response.json();
}

export async function saveCredentials(token: string, baseURL?: string): Promise<void> {
  const response = await fetch(`${API_BASE_URL}/api/credentials`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token, base_url: baseURL ?? "" }),
  });

  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
}

export async function getCredentialsStatus(): Promise<CredentialsStatus> {
  const response = await fetch(`${API_BASE_URL}/api/credentials/status`);
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  return response.json();
}

export async function getWorkspaces(baseURL?: string): Promise<WorkspaceOption[]> {
  const url = new URL(`${API_BASE_URL}/api/workspaces`);
  if (baseURL) {
    url.searchParams.set("base_url", baseURL);
  }

  const response = await fetch(url.toString());

  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  const payload = (await response.json()) as WorkspaceResponse;
  return payload.workspaces;
}

export async function getSourceSolutions(workspace: string, baseURL?: string): Promise<SolutionOption[]> {
  const url = new URL(`${API_BASE_URL}/api/source-solutions`);
  url.searchParams.set("workspace", workspace);
  if (baseURL) {
    url.searchParams.set("base_url", baseURL);
  }

  const response = await fetch(url.toString());
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  const payload = (await response.json()) as SourceSolutionsResponse;
  return payload.solutions;
}

export async function createRun(payload: {
  source_workspace: string;
  destination_workspace: string;
  source_solutions: string[];
}): Promise<RunRecord> {
  const response = await fetch(`${API_BASE_URL}/api/runs`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  return response.json();
}

export async function listRuns(limit = 20): Promise<RunRecord[]> {
  const response = await fetch(`${API_BASE_URL}/api/runs?limit=${limit}`);

  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  const payload = (await response.json()) as RunsResponse;
  return payload.runs;
}

export async function getRunResult(runID: number): Promise<RunResult> {
  const response = await fetch(`${API_BASE_URL}/api/runs/${runID}/result`);
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }

  return response.json();
}

export async function createVersionPackage(payload: {
  package_name: string;
  source_workspace_slug: string;
  source_workspace_name: string;
  selected_solution_ids: string[];
  selected_solution_names: string[];
}): Promise<VersionPackage> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/packages`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  return response.json();
}

export async function listVersionPackages(): Promise<VersionPackage[]> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/packages`);
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  const payload = (await response.json()) as { packages: VersionPackage[] };
  return payload.packages;
}

export async function createPackageVersion(packageID: number): Promise<PackageVersion> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/packages/${packageID}/versions`, {
    method: "POST",
  });
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  return response.json();
}

export async function listPackageVersions(packageID: number): Promise<PackageVersion[]> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/packages/${packageID}/versions`);
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  const payload = (await response.json()) as { versions: PackageVersion[] };
  return payload.versions;
}

export async function createVersionCompareRun(payload: {
  version_id: number;
  target_workspace_slug: string;
  target_workspace_name?: string;
  exclude_known_system_fields?: boolean;
  ignore_property_keys?: string[];
}): Promise<VersionCompareRun> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/versions/${payload.version_id}/compare`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      target_workspace_slug: payload.target_workspace_slug,
      target_workspace_name: payload.target_workspace_name ?? "",
      exclude_known_system_fields: payload.exclude_known_system_fields ?? true,
      ignore_property_keys: payload.ignore_property_keys ?? [],
    }),
  });
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  return response.json();
}

export async function listVersionCompareRuns(versionID: number): Promise<VersionCompareRun[]> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/versions/${versionID}/compare-runs`);
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  const payload = (await response.json()) as { runs: VersionCompareRun[] };
  return payload.runs;
}

export async function generateInstructionSets(compareRunID: number, payload?: { modifications_only?: boolean }): Promise<{
  instruction_sets: Array<{ id: number; compare_run_id: number; format: string; content: string; created_at: string }>;
}> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/compare-runs/${compareRunID}/instructions`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      modifications_only: payload?.modifications_only ?? true,
    }),
  });
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  return response.json();
}

export async function createApplyPreview(compareRunID: number): Promise<{
  id: number;
  compare_run_id: number;
  payload: Record<string, unknown>;
  status: string;
  created_at: string;
}> {
  const response = await fetch(`${API_BASE_URL}/api/versioning/compare-runs/${compareRunID}/apply-preview`, {
    method: "POST",
  });
  if (!response.ok) {
    const body = await safeJson(response);
    throw new Error(body.error ?? `request failed (${response.status})`);
  }
  return response.json();
}

async function safeJson(response: Response): Promise<{ error?: string }> {
  try {
    return (await response.json()) as { error?: string };
  } catch {
    return {};
  }
}
