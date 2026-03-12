import { useEffect, useMemo, useState } from "react";
import {
  createApplyPreview,
  createPackageVersion,
  createRun,
  createVersionCompareRun,
  createVersionPackage,
  generateInstructionSets,
  getCredentialsStatus,
  getRunResult,
  getSourceSolutions,
  getWorkspaces,
  listPackageVersions,
  listRuns,
  listVersionCompareRuns,
  listVersionPackages,
  saveCredentials,
  testCredentials,
} from "./lib/api";
import type { PackageVersion, RunResult, SolutionOption, VersionCompareRun, VersionPackage, WorkspaceOption } from "./lib/api";

type Step = 1 | 2 | 3 | 4;

type RunRecord = {
  id: number;
  source_workspace: string;
  destination_workspace: string;
  source_solutions: string[];
  status: string;
  created_at: string;
};

type FieldShape = { slug?: string; name?: string; type?: string; properties?: Record<string, unknown> };
type MetadataChangeShape = {
  path?: string;
  change_type?: "add" | "delete" | "modify";
  source?: unknown;
  destination?: unknown;
};
type FieldModifyShape = {
  change_type?: "rename_only" | "type_only" | "name_and_type" | "properties_only" | "composite" | string;
  slug?: string;
  source?: FieldShape;
  destination?: FieldShape;
  changed?: string[];
  metadata_changes?: MetadataChangeShape[];
};
type TableDetailShape = {
  name: string;
  source_id?: string;
  destination_id?: string;
  changed?: string[];
  metadata_changes?: MetadataChangeShape[];
  fields?: {
    adds?: FieldShape[];
    deletes?: FieldShape[];
    matches?: number;
    modifies?: FieldModifyShape[];
  };
};
type SolutionDetailShape = {
  name: string;
  source_id: string;
  destination_id: string;
  solution?: {
    changed?: string[];
    metadata_changes?: MetadataChangeShape[];
  };
  tables?: {
    details?: {
      adds?: Array<{ name: string; source_id?: string; destination_id?: string }>;
      deletes?: Array<{ name: string; source_id?: string; destination_id?: string }>;
      modifies?: TableDetailShape[];
      matches?: TableDetailShape[];
    };
  };
};

type FieldDiffCsvRow = {
  solution: string;
  table: string;
  change_kind: "add" | "delete" | "modify";
  change_type: string;
  slug: string;
  source_name: string;
  source_type: string;
  destination_name: string;
  destination_type: string;
  changed: string;
};

type SelectOption = {
  value: string;
  label: string;
};

function SearchableSelect(props: {
  value: string;
  options: SelectOption[];
  placeholder?: string;
  onChange: (value: string) => void;
  threshold?: number;
}) {
  const { value, options, placeholder = "Select value", onChange, threshold = 10 } = props;
  const useSearch = options.length > threshold;
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const selected = useMemo(() => options.find((o) => o.value === value), [options, value]);

  useEffect(() => {
    setQuery(selected?.label ?? "");
  }, [selected]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (q === "") {
      return options.slice(0, 100);
    }
    return options.filter((o) => o.label.toLowerCase().includes(q)).slice(0, 100);
  }, [options, query]);

  if (!useSearch) {
    return (
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{placeholder}</option>
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
    );
  }

  return (
    <div
      className="search-select"
      onBlur={() => {
        window.setTimeout(() => setOpen(false), 120);
      }}
    >
      <input
        value={query}
        onFocus={() => setOpen(true)}
        onChange={(e) => {
          setQuery(e.target.value);
          setOpen(true);
        }}
        placeholder={placeholder}
      />
      {open ? (
        <div className="search-select-menu">
          {filtered.length === 0 ? <div className="search-select-empty">No matches</div> : null}
          {filtered.map((option) => (
            <button
              key={option.value}
              type="button"
              className={`search-select-item ${option.value === value ? "active" : ""}`}
              onMouseDown={() => {
                onChange(option.value);
                setQuery(option.label);
                setOpen(false);
              }}
            >
              {option.label}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}

const STORAGE_KEYS = {
  sourceWorkspace: "smartman:last:sourceWorkspace",
  destinationWorkspace: "smartman:last:destinationWorkspace",
  sourceSolutions: "smartman:last:selectedSourceSolutions",
  versionCompareExcludeEnabled: "smartman:versioning:excludeEnabled",
  versionCompareIgnoreKeys: "smartman:versioning:ignorePropertyKeys",
};

const DEFAULT_IGNORED_PROPERTY_KEYS = ["hidden", "is_migrating", "system", "valid"];

function normalizeIgnorePropertyKeys(values: string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  values.forEach((value) => {
    const normalized = value.trim().toLowerCase().replace(/\s+/g, "_");
    if (normalized === "" || seen.has(normalized)) {
      return;
    }
    seen.add(normalized);
    out.push(normalized);
  });
  return out.sort();
}

export function App() {
  const [mode, setMode] = useState<"diff" | "versioning">("diff");
  const [step, setStep] = useState<Step>(1);
  const [token, setToken] = useState("");
  const [baseURL, setBaseURL] = useState("https://app.smartsuite.com/api/v1");

  const [workspaces, setWorkspaces] = useState<WorkspaceOption[]>([]);
  const [sourceWorkspace, setSourceWorkspace] = useState("");
  const [destinationWorkspace, setDestinationWorkspace] = useState("");
  const [sourceSolutions, setSourceSolutions] = useState<SolutionOption[]>([]);
  const [selectedSourceSolutionIDs, setSelectedSourceSolutionIDs] = useState<string[]>([]);

  const [runs, setRuns] = useState<RunRecord[]>([]);
  const [runID, setRunID] = useState<number | null>(null);
  const [runResult, setRunResult] = useState<RunResult | null>(null);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [isComparing, setIsComparing] = useState(false);
  const [compareProgress, setCompareProgress] = useState(0);

  const [showAdds, setShowAdds] = useState(true);
  const [showDeletes, setShowDeletes] = useState(true);
  const [showModifies, setShowModifies] = useState(true);
  const [excludeRenameOnly, setExcludeRenameOnly] = useState(false);
  const [searchText, setSearchText] = useState("");

  const [packageName, setPackageName] = useState("");
  const [versionPackages, setVersionPackages] = useState<VersionPackage[]>([]);
  const [selectedPackageID, setSelectedPackageID] = useState<number | null>(null);
  const [packageVersions, setPackageVersions] = useState<PackageVersion[]>([]);
  const [selectedVersionID, setSelectedVersionID] = useState<number | null>(null);
  const [compareTargetWorkspace, setCompareTargetWorkspace] = useState("");
  const [versionCompareRuns, setVersionCompareRuns] = useState<VersionCompareRun[]>([]);
  const [versionCompareResult, setVersionCompareResult] = useState<Record<string, unknown> | null>(null);
  const [instructionArtifacts, setInstructionArtifacts] = useState<
    Array<{ id: number; compare_run_id: number; format: string; content: string; created_at: string }>
  >([]);
  const [applyPreviewPayload, setApplyPreviewPayload] = useState<Record<string, unknown> | null>(null);
  const [authSectionOpen, setAuthSectionOpen] = useState(true);
  const [expandedPackageIDs, setExpandedPackageIDs] = useState<Record<number, boolean>>({});
  const [isVersionComparing, setIsVersionComparing] = useState(false);
  const [versionCompareProgress, setVersionCompareProgress] = useState(0);
  const [excludeCompareProperties, setExcludeCompareProperties] = useState(true);
  const [ignorePropertyKeys, setIgnorePropertyKeys] = useState<string[]>(DEFAULT_IGNORED_PROPERTY_KEYS);
  const [showIgnoreListEditor, setShowIgnoreListEditor] = useState(false);
  const [ignoreListDraft, setIgnoreListDraft] = useState(DEFAULT_IGNORED_PROPERTY_KEYS.join("\n"));
  const [instructionModificationsOnly, setInstructionModificationsOnly] = useState(true);

  const solutionDiffDetails = (runResult?.manifest?.details?.solutions ?? []) as SolutionDetailShape[];
  const workspaceOptions = useMemo<SelectOption[]>(
    () => workspaces.map((workspace) => ({ value: workspace.id, label: workspace.display })),
    [workspaces]
  );
  const packageOptions = useMemo<SelectOption[]>(
    () =>
      versionPackages.map((pkg) => ({
        value: String(pkg.id),
        label: `${pkg.package_name} (${pkg.source_workspace_slug})`,
      })),
    [versionPackages]
  );
  const versionOptions = useMemo<SelectOption[]>(
    () => packageVersions.map((version) => ({ value: String(version.id), label: version.version_semver })),
    [packageVersions]
  );

  const canCreateRun = useMemo(
    () =>
      sourceWorkspace !== "" &&
      destinationWorkspace !== "" &&
      sourceWorkspace !== destinationWorkspace &&
      selectedSourceSolutionIDs.length > 0,
    [destinationWorkspace, selectedSourceSolutionIDs.length, sourceWorkspace]
  );

  useEffect(() => {
    let active = true;
    async function loadSavedCredentials() {
      try {
        const saved = await getCredentialsStatus();
        if (!active || !saved.configured) {
          return;
        }
        if (typeof saved.token === "string" && saved.token.trim() !== "") {
          setToken(saved.token);
          setAuthSectionOpen(false);
          setStep(2);
        }
        if (typeof saved.base_url === "string" && saved.base_url.trim() !== "") {
          setBaseURL(saved.base_url);
        }
      } catch {
        // Ignore on first load.
      }
    }
    loadSavedCredentials();
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    const savedEnabled = window.localStorage.getItem(STORAGE_KEYS.versionCompareExcludeEnabled);
    if (savedEnabled !== null) {
      setExcludeCompareProperties(savedEnabled === "true");
    }
    const savedIgnoreKeys = window.localStorage.getItem(STORAGE_KEYS.versionCompareIgnoreKeys);
    if (savedIgnoreKeys) {
      try {
        const parsed = JSON.parse(savedIgnoreKeys) as unknown;
        if (Array.isArray(parsed)) {
          const normalized = normalizeIgnorePropertyKeys(parsed.filter((v): v is string => typeof v === "string"));
          if (normalized.length > 0) {
            setIgnorePropertyKeys(normalized);
            setIgnoreListDraft(normalized.join("\n"));
          }
        }
      } catch {
        // Ignore malformed local storage values.
      }
    }
  }, []);

  useEffect(() => {
    window.localStorage.setItem(STORAGE_KEYS.versionCompareExcludeEnabled, String(excludeCompareProperties));
  }, [excludeCompareProperties]);

  useEffect(() => {
    window.localStorage.setItem(STORAGE_KEYS.versionCompareIgnoreKeys, JSON.stringify(ignorePropertyKeys));
  }, [ignorePropertyKeys]);

  useEffect(() => {
    if (!isComparing) {
      return;
    }

    const timer = window.setInterval(() => {
      setCompareProgress((current) => {
        if (current >= 92) {
          return current;
        }
        const remaining = 92 - current;
        const step = Math.max(1, Math.ceil(remaining * 0.08));
        return Math.min(92, current + step);
      });
    }, 350);

    return () => window.clearInterval(timer);
  }, [isComparing]);

  useEffect(() => {
    if (!isVersionComparing) {
      return;
    }
    const timer = window.setInterval(() => {
      setVersionCompareProgress((current) => {
        if (current >= 92) {
          return current;
        }
        const remaining = 92 - current;
        const step = Math.max(1, Math.ceil(remaining * 0.08));
        return Math.min(92, current + step);
      });
    }, 320);
    return () => window.clearInterval(timer);
  }, [isVersionComparing]);

  useEffect(() => {
    if (sourceWorkspace) {
      localStorage.setItem(STORAGE_KEYS.sourceWorkspace, sourceWorkspace);
    }
  }, [sourceWorkspace]);

  useEffect(() => {
    if (destinationWorkspace) {
      localStorage.setItem(STORAGE_KEYS.destinationWorkspace, destinationWorkspace);
    }
  }, [destinationWorkspace]);

  useEffect(() => {
    localStorage.setItem(STORAGE_KEYS.sourceSolutions, JSON.stringify(selectedSourceSolutionIDs));
  }, [selectedSourceSolutionIDs]);

  useEffect(() => {
    if (mode === "versioning") {
      void refreshVersionPackages();
    }
  }, [mode]);

  useEffect(() => {
    if (selectedPackageID !== null) {
      void refreshPackageVersions(selectedPackageID);
    }
  }, [selectedPackageID]);

  useEffect(() => {
    if (selectedVersionID !== null) {
      void refreshVersionCompareRuns(selectedVersionID);
    }
  }, [selectedVersionID]);

  async function refreshRuns() {
    try {
      const rows = await listRuns(20);
      setRuns(rows);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load run history");
    }
  }

  async function refreshVersionPackages() {
    try {
      const rows = await listVersionPackages();
      setVersionPackages(rows);
      const expanded: Record<number, boolean> = {};
      for (const item of rows) {
        expanded[item.id] = expandedPackageIDs[item.id] ?? false;
      }
      setExpandedPackageIDs(expanded);
      if (rows.length > 0 && selectedPackageID === null) {
        setSelectedPackageID(rows[0].id);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load version packages");
    }
  }

  async function refreshPackageVersions(packageID: number) {
    try {
      const rows = await listPackageVersions(packageID);
      setPackageVersions(rows);
      if (rows.length > 0 && selectedVersionID === null) {
        setSelectedVersionID(rows[0].id);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load package versions");
    }
  }

  async function refreshVersionCompareRuns(versionID: number) {
    try {
      const rows = await listVersionCompareRuns(versionID);
      setVersionCompareRuns(rows);
      if (rows.length > 0) {
        setVersionCompareResult(rows[0].diff);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load compare runs");
    }
  }

  async function handleTestAndSaveCredentials() {
    setError("");
    setStatus("");
    setRunResult(null);
    setLoading(true);
    try {
      const result = await testCredentials(token, baseURL);
      await saveCredentials(token, baseURL);
      setStatus(`Authenticated: ${result.authenticated}. Workspaces: ${result.workspace_count}.`);
      setStep(2);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Credential test failed");
    } finally {
      setLoading(false);
    }
  }

  async function handleLoadWorkspaces() {
    setError("");
    setStatus("");
    setLoading(true);
    try {
      const list = await getWorkspaces(baseURL);
      setWorkspaces(list);

      const savedSource = localStorage.getItem(STORAGE_KEYS.sourceWorkspace) ?? "";
      const savedDestination = localStorage.getItem(STORAGE_KEYS.destinationWorkspace) ?? "";
      const hasSource = list.some((w) => w.id === savedSource);
      const hasDestination = list.some((w) => w.id === savedDestination);

      const defaultSource = list[0]?.id ?? "";
      const defaultDestination = list.find((w) => w.id !== defaultSource)?.id ?? "";

      setSourceWorkspace(hasSource ? savedSource : defaultSource);
      setDestinationWorkspace(hasDestination ? savedDestination : defaultDestination);
      setSourceSolutions([]);
      setSelectedSourceSolutionIDs([]);
      setStatus(`Loaded ${list.length} workspace(s).`);
      setStep(3);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Workspace load failed");
    } finally {
      setLoading(false);
    }
  }

  async function handleLoadSourceSolutions() {
    if (sourceWorkspace.trim() === "") {
      setError("Select a source workspace first.");
      return;
    }

    setError("");
    setStatus("");
    setLoading(true);
    try {
      const solutions = await getSourceSolutions(sourceWorkspace, baseURL);
      setSourceSolutions(solutions);

      const savedRaw = localStorage.getItem(STORAGE_KEYS.sourceSolutions);
      const saved = savedRaw ? safeJsonArray(savedRaw) : [];
      const solutionIDs = new Set(solutions.map((s) => s.id));
      const filtered = saved.filter((id) => solutionIDs.has(id));
      setSelectedSourceSolutionIDs(filtered);

      setStatus(`Loaded ${solutions.length} source solution(s).`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Source solution load failed");
    } finally {
      setLoading(false);
    }
  }

  function safeJsonArray(raw: string): string[] {
    try {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed)) {
        return parsed.filter((v): v is string => typeof v === "string");
      }
      return [];
    } catch {
      return [];
    }
  }

  function toggleSolution(id: string) {
    setSelectedSourceSolutionIDs((current) =>
      current.includes(id) ? current.filter((value) => value !== id) : [...current, id]
    );
  }

  async function handleCreateRun() {
    if (!canCreateRun) {
      setError("Select different source/destination workspaces and at least one source solution.");
      return;
    }

    setError("");
    setStatus("");
    setLoading(true);
    setIsComparing(true);
    setCompareProgress(8);
    try {
      const run = await createRun({
        source_workspace: sourceWorkspace,
        destination_workspace: destinationWorkspace,
        source_solutions: selectedSourceSolutionIDs,
      });
      setRunID(run.id);
      setStatus(`Run ${run.id} completed with status '${run.status}'.`);
      try {
        const result = await getRunResult(run.id);
        setRunResult(result);
      } catch {
        setRunResult(null);
      }
      setCompareProgress(100);
      window.setTimeout(() => {
        setIsComparing(false);
      }, 400);
      setStep(4);
      await refreshRuns();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Run creation failed");
      setIsComparing(false);
      setCompareProgress(0);
    } finally {
      setLoading(false);
    }
  }

  async function handleCreateVersionPackage() {
    if (packageName.trim() === "" || sourceWorkspace.trim() === "" || selectedSourceSolutionIDs.length === 0) {
      setError("Set package name, source workspace, and selected source solutions.");
      return;
    }
    setError("");
    setStatus("");
    setLoading(true);
    try {
      const selectedByID = new Set(selectedSourceSolutionIDs);
      const selectedNames = sourceSolutions.filter((s) => selectedByID.has(s.id)).map((s) => s.name);
      const created = await createVersionPackage({
        package_name: packageName.trim(),
        source_workspace_slug: sourceWorkspace,
        source_workspace_name: workspaces.find((w) => w.id === sourceWorkspace)?.name ?? sourceWorkspace,
        selected_solution_ids: selectedSourceSolutionIDs,
        selected_solution_names: selectedNames,
      });
      setSelectedPackageID(created.id);
      setPackageName("");
      setStatus(`Created package ${created.package_name}.`);
      await refreshVersionPackages();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create package");
    } finally {
      setLoading(false);
    }
  }

  async function handleCreatePackageVersion(packageID?: number) {
    const resolvedPackageID = packageID ?? selectedPackageID;
    if (resolvedPackageID === null) {
      setError("Select a package first.");
      return;
    }
    setError("");
    setStatus("");
    setLoading(true);
    try {
      const created = await createPackageVersion(resolvedPackageID);
      setSelectedVersionID(created.id);
      setStatus(`Created version ${created.version_semver}.`);
      await refreshPackageVersions(resolvedPackageID);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create package version");
    } finally {
      setLoading(false);
    }
  }

  function togglePackageExpanded(packageID: number) {
    setExpandedPackageIDs((current) => ({ ...current, [packageID]: !current[packageID] }));
  }

  function openIgnoreListEditor() {
    setIgnoreListDraft(ignorePropertyKeys.join("\n"));
    setShowIgnoreListEditor(true);
  }

  function saveIgnoreListEditor() {
    const parsed = normalizeIgnorePropertyKeys(ignoreListDraft.split(/[\n,]+/));
    if (parsed.length === 0) {
      setError("Ignore list cannot be empty.");
      return;
    }
    setIgnorePropertyKeys(parsed);
    setShowIgnoreListEditor(false);
    setStatus("Updated compare ignore list.");
  }

  async function handleCreateVersionCompare() {
    if (selectedVersionID === null || compareTargetWorkspace.trim() === "") {
      setError("Select a version and target workspace.");
      return;
    }
    setError("");
    setStatus("");
    setLoading(true);
    setIsVersionComparing(true);
    setVersionCompareProgress(8);
    try {
      const created = await createVersionCompareRun({
        version_id: selectedVersionID,
        target_workspace_slug: compareTargetWorkspace.trim(),
        target_workspace_name: workspaces.find((w) => w.id === compareTargetWorkspace)?.name ?? compareTargetWorkspace,
        exclude_known_system_fields: excludeCompareProperties,
        ignore_property_keys: ignorePropertyKeys,
      });
      setVersionCompareResult(created.diff);
      setStatus(`Compare run ${created.id} completed.`);
      setVersionCompareProgress(100);
      window.setTimeout(() => setIsVersionComparing(false), 350);
      await refreshVersionCompareRuns(selectedVersionID);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create compare run");
      setIsVersionComparing(false);
      setVersionCompareProgress(0);
    } finally {
      setLoading(false);
    }
  }

  async function handleGenerateInstructions() {
    if (versionCompareRuns.length === 0) {
      setError("No compare run selected.");
      return;
    }
    setError("");
    setLoading(true);
    try {
      const result = await generateInstructionSets(versionCompareRuns[0].id, {
        modifications_only: instructionModificationsOnly,
      });
      setInstructionArtifacts(result.instruction_sets);
      setStatus(`Instruction sets generated (${instructionModificationsOnly ? "modifications-only" : "full"} mode).`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not generate instruction sets");
    } finally {
      setLoading(false);
    }
  }

  async function handleCreateApplyPreview() {
    if (versionCompareRuns.length === 0) {
      setError("No compare run selected.");
      return;
    }
    setError("");
    setLoading(true);
    try {
      const result = await createApplyPreview(versionCompareRuns[0].id);
      setApplyPreviewPayload(result.payload);
      setStatus("Apply payload preview generated.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not generate apply preview");
    } finally {
      setLoading(false);
    }
  }

  function getInstructionContent(format: string) {
    return instructionArtifacts.find((item) => item.format === format)?.content ?? "";
  }

  function handleDownloadInstructionsCsv() {
    const text = getInstructionContent("text");
    if (text.trim() === "") {
      setError("Generate instruction artifacts first.");
      return;
    }
    const lines = text
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter((line) => line !== "");
    const rows = ["step,instruction"];
    lines.forEach((line, idx) => {
      rows.push(`${csvEscape(String(idx + 1))},${csvEscape(line)}`);
    });
    const blob = new Blob([rows.join("\n")], { type: "text/csv;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `instructions-run-${versionCompareRuns[0]?.id ?? "unknown"}.csv`;
    document.body.appendChild(anchor);
    anchor.click();
    document.body.removeChild(anchor);
    URL.revokeObjectURL(url);
  }

  function markdownToHtml(markdown: string) {
    const lines = markdown.split(/\r?\n/);
    const out: string[] = [];
    let inList = false;

    const closeList = () => {
      if (inList) {
        out.push("</ol>");
        inList = false;
      }
    };

    for (const line of lines) {
      const trimmed = line.trim();
      if (trimmed.startsWith("### ")) {
        closeList();
        out.push(`<h3>${escapeHtml(trimmed.slice(4))}</h3>`);
        continue;
      }
      if (trimmed.startsWith("## ")) {
        closeList();
        out.push(`<h2>${escapeHtml(trimmed.slice(3))}</h2>`);
        continue;
      }
      if (trimmed.startsWith("# ")) {
        closeList();
        out.push(`<h1>${escapeHtml(trimmed.slice(2))}</h1>`);
        continue;
      }
      if (/^\d+\.\s+/.test(trimmed)) {
        if (!inList) {
          out.push("<ol>");
          inList = true;
        }
        out.push(renderInstructionListItem(trimmed.replace(/^\d+\.\s+/, "")));
        continue;
      }
      if (trimmed === "") {
        closeList();
        out.push("<p></p>");
        continue;
      }
      closeList();
      out.push(`<p>${escapeHtml(trimmed)}</p>`);
    }

    closeList();
    return out.join("\n");
  }

  function renderInstructionListItem(content: string) {
    const parts = content.split("|").map((p) => p.trim()).filter((p) => p !== "");
    if (parts.length === 0) {
      return "<li></li>";
    }

    let html = `<li><div class="instruction-main">${escapeHtml(parts[0])}</div>`;
    for (const part of parts.slice(1)) {
      const spaceIdx = part.indexOf(" ");
      if (spaceIdx <= 0) {
        html += `<div>${escapeHtml(part)}</div>`;
        continue;
      }
      const label = part.slice(0, spaceIdx).trim();
      const rawValue = part.slice(spaceIdx + 1).trim();
      const maybeJson = parseJsonObject(rawValue);
      if (maybeJson !== null) {
        html += `<div class="instruction-block"><strong>${escapeHtml(label)}</strong>${jsonToBulletHtml(maybeJson)}</div>`;
      } else {
        html += `<div class="instruction-block"><strong>${escapeHtml(label)}</strong>: ${escapeHtml(rawValue)}</div>`;
      }
    }
    html += "</li>";
    return html;
  }

  function parseJsonObject(raw: string): unknown | null {
    if (!(raw.startsWith("{") || raw.startsWith("["))) {
      return null;
    }
    try {
      return JSON.parse(raw);
    } catch {
      return null;
    }
  }

  function jsonToBulletHtml(value: unknown): string {
    if (Array.isArray(value)) {
      if (value.length === 0) {
        return "<ul><li>empty array</li></ul>";
      }
      return `<ul>${value.map((item) => `<li>${jsonValueHtml(item)}</li>`).join("")}</ul>`;
    }
    if (value !== null && typeof value === "object") {
      const entries = Object.entries(value as Record<string, unknown>);
      if (entries.length === 0) {
        return "<ul><li>empty object</li></ul>";
      }
      return `<ul>${entries
        .map(([key, val]) => {
          if (val !== null && typeof val === "object") {
            return `<li><strong>${escapeHtml(key)}</strong>${jsonToBulletHtml(val)}</li>`;
          }
          return `<li><strong>${escapeHtml(key)}</strong>: ${escapeHtml(String(val))}</li>`;
        })
        .join("")}</ul>`;
    }
    return `<ul><li>${escapeHtml(String(value))}</li></ul>`;
  }

  function jsonValueHtml(value: unknown): string {
    if (value !== null && typeof value === "object") {
      return jsonToBulletHtml(value);
    }
    return escapeHtml(String(value));
  }

  function escapeHtml(value: string) {
    return value
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#039;");
  }

  function handleDownloadInstructionsPdf() {
    const markdown = getInstructionContent("markdown");
    if (markdown.trim() === "") {
      setError("Generate instruction artifacts first.");
      return;
    }
    const html = markdownToHtml(markdown);
    const htmlDoc = `
      <!doctype html>
      <html>
        <head>
          <meta charset="utf-8" />
          <title>Instruction Set</title>
          <style>
            body { font-family: "Segoe UI", Arial, sans-serif; margin: 28px; color: #1f2a40; line-height: 1.45; }
            h1, h2, h3 { margin: 0.6rem 0 0.4rem; }
            p { margin: 0.35rem 0; }
            ol { margin: 0.45rem 0 0.6rem 1.1rem; }
            li { margin: 0.2rem 0; }
          </style>
        </head>
        <body>
          ${html}
        </body>
      </html>
    `;
    const blob = new Blob([htmlDoc], { type: "text/html;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const popup = window.open(url, "_blank");
    if (!popup) {
      setError("Could not open print window. Please allow popups.");
      URL.revokeObjectURL(url);
      return;
    }
    popup.addEventListener("load", () => {
      popup.focus();
      window.setTimeout(() => popup.print(), 300);
    });
    window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
  }

  const renameOnlyModifyCount = useMemo(() => {
    let count = 0;
    for (const solution of solutionDiffDetails) {
      for (const table of solution.tables?.details?.modifies ?? []) {
        for (const modify of table.fields?.modifies ?? []) {
          if (modify.change_type === "rename_only") {
            count++;
          }
        }
      }
    }
    return count;
  }, [solutionDiffDetails]);

  const filteredDiffView = useMemo(() => {
    const query = searchText.trim().toLowerCase();
    return solutionDiffDetails
      .map((solution) => {
        const solutionMetadataChanges = solution.solution?.metadata_changes ?? [];
        const tableAdds = (showAdds ? solution.tables?.details?.adds ?? [] : [])
          .filter((table) => {
            const searchable = `${solution.name} ${table.name} add`.toLowerCase();
            return query === "" || searchable.includes(query);
          });
        const tableDeletes = (showDeletes ? solution.tables?.details?.deletes ?? [] : [])
          .filter((table) => {
            const searchable = `${solution.name} ${table.name} delete`.toLowerCase();
            return query === "" || searchable.includes(query);
          });
        const tableModifies = (solution.tables?.details?.modifies ?? [])
          .map((table) => {
            const adds = showAdds ? table.fields?.adds ?? [] : [];
            const deletes = showDeletes ? table.fields?.deletes ?? [] : [];
            const modifies = showModifies
              ? (table.fields?.modifies ?? []).filter(
                  (modify) => !excludeRenameOnly || modify.change_type !== "rename_only"
                )
              : [];
            const tableMetadataChanges = table.metadata_changes ?? [];
            const searchable = `${solution.name} ${table.name} ${JSON.stringify(tableMetadataChanges)} ${JSON.stringify(
              adds
            )} ${JSON.stringify(deletes)} ${JSON.stringify(modifies)}`.toLowerCase();
            const hasSearchHit = query === "" || searchable.includes(query);
            return {
              table,
              adds,
              deletes,
              modifies,
              tableMetadataChanges,
              visible:
                hasSearchHit &&
                (adds.length > 0 || deletes.length > 0 || modifies.length > 0 || tableMetadataChanges.length > 0),
            };
          })
          .filter((t) => t.visible);
        const solutionSearchable = `${solution.name} ${JSON.stringify(solutionMetadataChanges)}`.toLowerCase();
        const solutionHasSearchHit = query === "" || solutionSearchable.includes(query);
        return { solution, tableAdds, tableDeletes, tableModifies, solutionMetadataChanges, solutionHasSearchHit };
      })
      .filter(
        (s) =>
          s.tableAdds.length > 0 ||
          s.tableDeletes.length > 0 ||
          s.tableModifies.length > 0 ||
          (s.solutionHasSearchHit && s.solutionMetadataChanges.length > 0)
      );
  }, [solutionDiffDetails, showAdds, showDeletes, showModifies, excludeRenameOnly, searchText]);

  function csvEscape(value: string) {
    return `"${value.replace(/"/g, "\"\"")}"`;
  }

  function buildFieldDiffCsvRows(): FieldDiffCsvRow[] {
    const rows: FieldDiffCsvRow[] = [];
    for (const item of filteredDiffView) {
      for (const t of item.tableModifies) {
        for (const add of t.adds) {
          rows.push({
            solution: item.solution.name,
            table: t.table.name,
            change_kind: "add",
            change_type: "add",
            slug: add.slug ?? "",
            source_name: "",
            source_type: "",
            destination_name: add.name ?? "",
            destination_type: add.type ?? "",
            changed: "",
          });
        }
        for (const del of t.deletes) {
          rows.push({
            solution: item.solution.name,
            table: t.table.name,
            change_kind: "delete",
            change_type: "delete",
            slug: del.slug ?? "",
            source_name: del.name ?? "",
            source_type: del.type ?? "",
            destination_name: "",
            destination_type: "",
            changed: "",
          });
        }
        for (const modify of t.modifies) {
          rows.push({
            solution: item.solution.name,
            table: t.table.name,
            change_kind: "modify",
            change_type: modify.change_type ?? "modify",
            slug: modify.slug ?? "",
            source_name: modify.source?.name ?? "",
            source_type: modify.source?.type ?? "",
            destination_name: modify.destination?.name ?? "",
            destination_type: modify.destination?.type ?? "",
            changed: (modify.changed ?? []).join("|"),
          });
        }
      }
    }
    return rows;
  }

  function downloadJson(filename: string, payload: unknown) {
    const json = JSON.stringify(payload, null, 2);
    const blob = new Blob([json], { type: "application/json;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    document.body.removeChild(anchor);
    URL.revokeObjectURL(url);
  }

  function handleExportSourceManifestJson() {
    if (runResult) {
      downloadJson(`source-manifest-run-${runID ?? "unknown"}.json`, runResult.source_snapshot);
    }
  }

  function handleExportDestinationManifestJson() {
    if (runResult) {
      downloadJson(`destination-manifest-run-${runID ?? "unknown"}.json`, runResult.destination_snapshot);
    }
  }

  function handleExportFullManifestJson() {
    if (runResult) {
      downloadJson(`full-manifest-run-${runID ?? "unknown"}.json`, {
        run_id: runResult.run_id,
        source_snapshot: runResult.source_snapshot,
        destination_snapshot: runResult.destination_snapshot,
        manifest: runResult.manifest,
        updated_at: runResult.updated_at,
      });
    }
  }

  function handleExportFieldDiffCsv() {
    const rows = buildFieldDiffCsvRows();
    const headers = [
      "solution",
      "table",
      "change_kind",
      "change_type",
      "slug",
      "source_name",
      "source_type",
      "destination_name",
      "destination_type",
      "changed",
    ];
    const lines = [headers.map(csvEscape).join(",")];
    for (const row of rows) {
      lines.push(
        [
          row.solution,
          row.table,
          row.change_kind,
          row.change_type,
          row.slug,
          row.source_name,
          row.source_type,
          row.destination_name,
          row.destination_type,
          row.changed,
        ]
          .map(csvEscape)
          .join(",")
      );
    }
    const blob = new Blob([lines.join("\n")], { type: "text/csv;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `field-diff-run-${runID ?? "unknown"}.csv`;
    document.body.appendChild(anchor);
    anchor.click();
    document.body.removeChild(anchor);
    URL.revokeObjectURL(url);
  }

  return (
    <main className="app-shell">
      <header className="topbar">
        <div className="brand">
          <span className="brand-mark">SM</span>
          <div>
            <strong>SmartMan</strong>
            <small>Metadata Diff Portal</small>
          </div>
        </div>
        <nav className="topnav">
          <button className={`tab ${mode === "diff" ? "active" : ""}`} onClick={() => setMode("diff")}>
            Diff Console
          </button>
          <button className={`tab ${mode === "versioning" ? "active" : ""}`} onClick={() => setMode("versioning")}>
            Versioning
          </button>
        </nav>
        <div className="topbar-run">Run {runID ?? "N/A"}</div>
      </header>

      <div className="workspace-shell">
        <aside className="sidebar">
          <section className="sidebar-panel">
            <h2>Setup</h2>
            <div className="stepper">
              <div className={`step-pill ${step >= 1 ? "active" : ""}`}>Credentials</div>
              <div className={`step-pill ${step >= 2 ? "active" : ""}`}>Workspaces</div>
              <div className={`step-pill ${step >= 3 ? "active" : ""}`}>Package</div>
              <div className={`step-pill ${step >= 4 ? "active" : ""}`}>Results</div>
            </div>
          </section>

          <section className="sidebar-panel">
            <div className="panel-header-row">
              <h2>Authorization</h2>
              <button className="icon-btn" onClick={() => setAuthSectionOpen((v) => !v)}>
                {authSectionOpen ? "−" : "+"}
              </button>
            </div>
            {authSectionOpen ? (
              <>
                <label>
                  API Token
                  <input value={token} onChange={(e) => setToken(e.target.value)} placeholder="SmartSuite API token" />
                </label>
                <label>
                  API Base URL
                  <input value={baseURL} onChange={(e) => setBaseURL(e.target.value)} />
                </label>
                <button className="primary" onClick={handleTestAndSaveCredentials} disabled={loading || token.trim() === ""}>
                  Test + Save
                </button>
              </>
            ) : null}
          </section>

          {mode === "diff" ? (
            <section className="sidebar-panel">
              <h2>Step 2</h2>
              <button className="primary" onClick={handleLoadWorkspaces} disabled={loading || step < 2}>
                Load Workspaces
              </button>
              <p className="hint">Selections are remembered between runs.</p>
              {workspaces.length > 0 ? (
                <>
                  <label>
                    Source Workspace
                    <select
                      value={sourceWorkspace}
                      onChange={(e) => {
                        setSourceWorkspace(e.target.value);
                        setSourceSolutions([]);
                        setSelectedSourceSolutionIDs([]);
                      }}
                    >
                      {workspaces.map((workspace) => (
                        <option key={`src-${workspace.id}`} value={workspace.id}>
                          {workspace.display}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Destination Workspace
                    <select value={destinationWorkspace} onChange={(e) => setDestinationWorkspace(e.target.value)}>
                      <option value="">Select workspace</option>
                      {workspaces.map((workspace) => (
                        <option key={`dest-${workspace.id}`} value={workspace.id}>
                          {workspace.display}
                        </option>
                      ))}
                    </select>
                  </label>
                </>
              ) : null}
            </section>
          ) : (
            <section className="sidebar-panel">
              <div className="panel-header-row">
                <h2>Packages</h2>
                <button className="icon-btn" title="Add Package" onClick={() => void handleCreateVersionPackage()} disabled={loading}>
                  +
                </button>
              </div>
              {versionPackages.length === 0 ? <p className="hint">No packages yet.</p> : null}
              <div className="package-tree">
                {versionPackages.map((pkg) => (
                  <div key={pkg.id} className={`tree-node ${selectedPackageID === pkg.id ? "active" : ""}`}>
                    <div className="tree-row">
                      <button className="tree-toggle" onClick={() => togglePackageExpanded(pkg.id)}>
                        {expandedPackageIDs[pkg.id] ? "▾" : "▸"}
                      </button>
                      <button className="tree-label" onClick={() => setSelectedPackageID(pkg.id)}>
                        {pkg.package_name}
                      </button>
                      <button
                        className="icon-btn"
                        title="Add Version"
                        onClick={() => {
                          setSelectedPackageID(pkg.id);
                          void handleCreatePackageVersion(pkg.id);
                        }}
                        disabled={loading}
                      >
                        +
                      </button>
                    </div>
                    {expandedPackageIDs[pkg.id] && selectedPackageID === pkg.id ? (
                      <div className="tree-children">
                        {packageVersions.length === 0 ? <div className="hint">No versions yet</div> : null}
                        {packageVersions.map((version) => (
                          <button
                            key={version.id}
                            className={`tree-child ${selectedVersionID === version.id ? "active" : ""}`}
                            onClick={() => setSelectedVersionID(version.id)}
                          >
                            {version.version_semver}
                          </button>
                        ))}
                      </div>
                    ) : null}
                  </div>
                ))}
              </div>
            </section>
          )}

          {mode === "diff" ? (
            <section className="sidebar-panel">
              <h2>Step 3</h2>
              <div className="actions-row">
                <button className="primary" onClick={handleLoadSourceSolutions} disabled={loading || sourceWorkspace.trim() === ""}>
                  Load Source Solutions
                </button>
                <button className="primary" onClick={handleCreateRun} disabled={loading || step < 3 || !canCreateRun}>
                  Run Compare
                </button>
              </div>
              <p className="hint">Selected solutions: {selectedSourceSolutionIDs.length}</p>
              {isComparing ? (
                <div className="progress-wrap">
                  <div className="progress-label">
                    <span>Comparing metadata...</span>
                    <span>{compareProgress}%</span>
                  </div>
                  <div className="progress-track" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={compareProgress}>
                    <div className="progress-fill" style={{ width: `${compareProgress}%` }} />
                  </div>
                </div>
              ) : null}
              {sourceSolutions.length > 0 ? (
                <div className="solution-list">
                  {sourceSolutions.map((solution) => (
                    <label key={solution.id} className="solution-option">
                      <input
                        type="checkbox"
                        checked={selectedSourceSolutionIDs.includes(solution.id)}
                        onChange={() => toggleSolution(solution.id)}
                      />
                      <span>{solution.display}</span>
                    </label>
                  ))}
                </div>
              ) : (
                <p className="hint">No source solutions loaded yet.</p>
              )}
            </section>
          ) : null}

          {mode === "diff" ? (
            <section className="sidebar-panel">
              <h2>Recent Runs</h2>
              <button onClick={refreshRuns} disabled={loading}>
                Refresh
              </button>
              {runs.length === 0 ? <p className="hint">No runs yet.</p> : null}
              {runs.length > 0 ? (
                <div className="run-grid">
                  {runs.map((run) => (
                    <article className="run-card" key={run.id}>
                      <strong>Run {run.id}</strong>
                      <span>{run.status}</span>
                      <small>{run.source_workspace} → {run.destination_workspace}</small>
                    </article>
                  ))}
                </div>
              ) : null}
            </section>
          ) : null}
        </aside>

        <section className="content-canvas">
          <section className="panel main-panel">
            <h2>{mode === "diff" ? "Diff Results" : "Versioning"}</h2>
            {status ? <p className="status">{status}</p> : null}
            {error ? <p className="error">{error}</p> : null}

            {mode === "diff" ? (
              <details className="help-panel" open>
                <summary>How to use Diff Console</summary>
                <div className="help-panel-body">
                  <p>
                    Diff Console generates a <strong>direct, one-time comparison</strong> between two SmartSuite workspaces.
                    Select a source workspace and the solutions you want to scope, then run against a destination workspace.
                    The run captures source and destination schema snapshots and produces a solution/table/field-level diff immediately.
                    Use this for ad-hoc checks or when you need a quick picture of what has diverged between two accounts.
                  </p>
                  <ol className="help-steps">
                    <li className="help-step"><span className="help-step-num">1</span><span>Authorize with your SmartSuite API token in the sidebar.</span></li>
                    <li className="help-step"><span className="help-step-num">2</span><span>Click <strong>Load Workspaces</strong> and select a source and destination workspace.</span></li>
                    <li className="help-step"><span className="help-step-num">3</span><span>Click <strong>Load Source Solutions</strong>, then check the solutions to include in the diff.</span></li>
                    <li className="help-step"><span className="help-step-num">4</span><span>Click <strong>Run Compare</strong> — results appear below once the comparison completes.</span></li>
                    <li className="help-step"><span className="help-step-num">5</span><span>Browse diffs by solution and table. Use filters to focus on adds, deletes, or modifications. Rename-only changes can be excluded separately.</span></li>
                    <li className="help-step"><span className="help-step-num">6</span><span>Export the full manifest or a filtered field diff as JSON or CSV.</span></li>
                  </ol>
                </div>
              </details>
            ) : (
              <details className="help-panel" open>
                <summary>How to use Versioning</summary>
                <div className="help-panel-body">
                  <p>
                    Versioning stores <strong>named, point-in-time snapshots</strong> of solution sets from a source workspace.
                    Each package tracks a fixed set of solutions across multiple versions, letting you capture how a schema evolves over time.
                    Any version can be compared against a target workspace to produce a structured diff, from which human-readable
                    instruction sets can be generated and exported for applying changes.
                  </p>
                  <ol className="help-steps">
                    <li className="help-step"><span className="help-step-num">1</span><span>Load your source workspace and select the solutions you want to track.</span></li>
                    <li className="help-step"><span className="help-step-num">2</span><span>Enter a <strong>Package Name</strong> and click <strong>Create Package</strong> — packages are deduplicated by workspace + solution set.</span></li>
                    <li className="help-step"><span className="help-step-num">3</span><span>Click <strong>Create Next Version</strong> to capture the current schema (solutions, tables, fields) as a new semver snapshot. Run this whenever the source schema changes.</span></li>
                    <li className="help-step"><span className="help-step-num">4</span><span>Select a version, pick a target workspace, and click <strong>Compare to Target</strong> to generate a live diff against that workspace.</span></li>
                    <li className="help-step"><span className="help-step-num">5</span><span>Review the diff — the system classifies each field change as add, delete, rename, type change, or property modification. Use the property exclusion filter to suppress noise.</span></li>
                    <li className="help-step"><span className="help-step-num">6</span><span>Click <strong>Generate Instructions</strong> to produce a step-by-step markdown/text/JSON guide for applying the changes in the target workspace.</span></li>
                    <li className="help-step"><span className="help-step-num">7</span><span>Download the diff as JSON or the instructions as CSV or PDF for review and distribution.</span></li>
                  </ol>
                </div>
              </details>
            )}

            {mode === "versioning" ? (
              <>
                <div className="controls">
                  <h3>Source Configuration</h3>
                  <div className="inline-form-row source-config-row">
                    <button className="primary" onClick={handleLoadWorkspaces} disabled={loading}>
                      Load Workspaces
                    </button>
                    <label>
                      Source Workspace
                      <SearchableSelect
                        value={sourceWorkspace}
                        onChange={(nextValue) => {
                          setSourceWorkspace(nextValue);
                          setSourceSolutions([]);
                          setSelectedSourceSolutionIDs([]);
                        }}
                        options={workspaceOptions}
                        placeholder="Select source workspace"
                      />
                    </label>
                    <button className="primary" onClick={handleLoadSourceSolutions} disabled={loading || sourceWorkspace.trim() === ""}>
                      Load Source Solutions
                    </button>
                  </div>
                  <div className="solution-list">
                    {sourceSolutions.length === 0 ? <p className="hint">No source solutions loaded yet.</p> : null}
                    {sourceSolutions.map((solution) => (
                      <label key={`vsol-${solution.id}`} className="solution-option">
                        <input
                          type="checkbox"
                          checked={selectedSourceSolutionIDs.includes(solution.id)}
                          onChange={() => toggleSolution(solution.id)}
                        />
                        <span>{solution.display}</span>
                      </label>
                    ))}
                  </div>
                </div>

                <div className="controls">
                  <h3>Create Package</h3>
                  <div className="inline-form-row create-package-row">
                    <label>
                      Package Name
                      <input value={packageName} onChange={(e) => setPackageName(e.target.value)} placeholder="e.g. Policy Core" />
                    </label>
                    <button className="primary" onClick={handleCreateVersionPackage} disabled={loading}>
                      Create Package
                    </button>
                    <button onClick={refreshVersionPackages} disabled={loading}>
                      Refresh Packages
                    </button>
                  </div>
                </div>

                <div className="summary-grid">
                  <article className="metric-card">
                    <span>Packages</span>
                    <strong>{versionPackages.length}</strong>
                  </article>
                  <article className="metric-card">
                    <span>Versions (Selected Package)</span>
                    <strong>{packageVersions.length}</strong>
                  </article>
                  <article className="metric-card">
                    <span>Compare Runs (Selected Version)</span>
                    <strong>{versionCompareRuns.length}</strong>
                  </article>
                  <article className="metric-card">
                    <span>Selected Version</span>
                    <strong>{selectedVersionID ?? "N/A"}</strong>
                  </article>
                </div>

                <div className="diff-explorer">
                  <article className="solution-card">
                    <h3>Packages</h3>
                    <div className="actions-row">
                      <SearchableSelect
                        value={selectedPackageID ? String(selectedPackageID) : ""}
                        onChange={(nextValue) => setSelectedPackageID(nextValue ? Number(nextValue) : null)}
                        options={packageOptions}
                        placeholder="Select package"
                      />
                      <button className="primary" onClick={() => void handleCreatePackageVersion()} disabled={loading || selectedPackageID === null}>
                        Create Next Version
                      </button>
                    </div>
                  </article>

                  <article className="solution-card">
                    <h3>Versions</h3>
                    <div className="actions-row">
                      <SearchableSelect
                        value={selectedVersionID ? String(selectedVersionID) : ""}
                        onChange={(nextValue) => setSelectedVersionID(nextValue ? Number(nextValue) : null)}
                        options={versionOptions}
                        placeholder="Select version"
                      />
                      <SearchableSelect
                        value={compareTargetWorkspace}
                        onChange={setCompareTargetWorkspace}
                        options={workspaceOptions}
                        placeholder="Target workspace"
                      />
                      <button className="primary" onClick={handleCreateVersionCompare} disabled={loading || selectedVersionID === null}>
                        Compare to Target
                      </button>
                    </div>
                    <div className="compare-filter-row">
                      <label className="toggle">
                        <input
                          type="checkbox"
                          checked={excludeCompareProperties}
                          onChange={(e) => setExcludeCompareProperties(e.target.checked)}
                        />
                        <span>Enable property exclusion filter</span>
                      </label>
                      <button type="button" onClick={openIgnoreListEditor} disabled={!excludeCompareProperties}>
                        Edit Ignore List ({ignorePropertyKeys.length})
                      </button>
                    </div>
                    <div className="ignore-pills">
                      {ignorePropertyKeys.map((key) => (
                        <span key={key} className="pill mod">
                          {key}
                        </span>
                      ))}
                    </div>
                    {isVersionComparing ? (
                      <div className="progress-wrap">
                        <div className="progress-label">
                          <span>Comparing selected version to target...</span>
                          <span>{versionCompareProgress}%</span>
                        </div>
                        <div
                          className="progress-track"
                          role="progressbar"
                          aria-valuemin={0}
                          aria-valuemax={100}
                          aria-valuenow={versionCompareProgress}
                        >
                          <div className="progress-fill" style={{ width: `${versionCompareProgress}%` }} />
                        </div>
                      </div>
                    ) : null}
                    {selectedVersionID !== null ? (
                      <>
                        {packageVersions.find((v) => v.id === selectedVersionID)?.snapshot ? (
                          <details className="table-detail">
                            <summary>Current Package Contents (Selected Version)</summary>
                            <pre>{JSON.stringify(packageVersions.find((v) => v.id === selectedVersionID)?.snapshot, null, 2)}</pre>
                          </details>
                        ) : null}
                        {packageVersions.find((v) => v.id === selectedVersionID)?.diff_from_prior &&
                        Object.keys(packageVersions.find((v) => v.id === selectedVersionID)?.diff_from_prior ?? {}).length > 0 ? (
                          <details className="table-detail">
                            <summary>Diff vs Prior Version</summary>
                            <pre>{JSON.stringify(packageVersions.find((v) => v.id === selectedVersionID)?.diff_from_prior, null, 2)}</pre>
                          </details>
                        ) : (
                          <p className="hint">No prior-version diff available yet.</p>
                        )}
                      </>
                    ) : null}
                  </article>

                  <article className="solution-card">
                    <h3>Outputs</h3>
                    <div className="compare-filter-row">
                      <label className="toggle">
                        <input
                          type="checkbox"
                          checked={instructionModificationsOnly}
                          onChange={(e) => setInstructionModificationsOnly(e.target.checked)}
                        />
                        <span>Display modifications only</span>
                      </label>
                    </div>
                    <div className="actions-row">
                      <button onClick={handleGenerateInstructions} disabled={loading || versionCompareRuns.length === 0}>
                        Generate Instructions (md/txt/json)
                      </button>
                      <button onClick={handleCreateApplyPreview} disabled={loading || versionCompareRuns.length === 0}>
                        Generate Apply Preview
                      </button>
                      <button
                        className="primary"
                        onClick={() =>
                          versionCompareResult
                            ? downloadJson(`version-compare-diff-run-${versionCompareRuns[0]?.id ?? "unknown"}.json`, versionCompareResult)
                            : setError("No compare diff available to download.")
                        }
                        disabled={loading || !versionCompareResult}
                      >
                        Download Diff JSON
                      </button>
                    </div>
                    {instructionArtifacts.length > 0 ? (
                      <details className="table-detail">
                        <summary>
                          <span>Instruction Artifacts ({instructionArtifacts.length})</span>
                          <span className="summary-actions">
                            <button
                              type="button"
                              onClick={(e) => {
                                e.preventDefault();
                                e.stopPropagation();
                                handleDownloadInstructionsCsv();
                              }}
                            >
                              Download as CSV
                            </button>
                            <button
                              type="button"
                              className="primary"
                              onClick={(e) => {
                                e.preventDefault();
                                e.stopPropagation();
                                handleDownloadInstructionsPdf();
                              }}
                            >
                              Download as PDF
                            </button>
                          </span>
                        </summary>
                        <pre>{JSON.stringify(instructionArtifacts, null, 2)}</pre>
                      </details>
                    ) : null}
                    {versionCompareResult ? (
                      <details className="table-detail">
                        <summary>Latest Compare Diff</summary>
                        <pre>{JSON.stringify(versionCompareResult, null, 2)}</pre>
                      </details>
                    ) : null}
                    {applyPreviewPayload ? (
                      <details className="table-detail">
                        <summary>Apply Payload Preview</summary>
                        <pre>{JSON.stringify(applyPreviewPayload, null, 2)}</pre>
                      </details>
                    ) : null}
                  </article>
                </div>
              </>
            ) : runResult?.manifest?.summary ? (
              <>
                <div className="summary-grid">
                  <article className="metric-card">
                    <span>Solutions M / A / D / ~</span>
                    <strong>
                      {runResult.manifest.summary.matches ?? 0}/
                      {runResult.manifest.summary.adds ?? 0}/
                      {runResult.manifest.summary.deletes ?? 0}/
                      {runResult.manifest.summary.modifies ?? 0}
                    </strong>
                  </article>
                  <article className="metric-card">
                    <span>Tables A / D / M</span>
                    <strong>
                      {runResult.manifest.summary.tables_adds ?? 0}/
                      {runResult.manifest.summary.tables_deletes ?? 0}/
                      {runResult.manifest.summary.tables_modifies ?? 0}
                    </strong>
                  </article>
                  <article className="metric-card">
                    <span>Fields A / D / M</span>
                    <strong>
                      {runResult.manifest.summary.fields_adds ?? 0}/
                      {runResult.manifest.summary.fields_deletes ?? 0}/
                      {runResult.manifest.summary.fields_modifies ?? 0}
                    </strong>
                  </article>
                  <article className="metric-card">
                    <span>Rename-only</span>
                    <strong>{renameOnlyModifyCount}</strong>
                  </article>
                </div>

                <div className="controls">
                  <h3>Explore Diffs</h3>
                  <div className="controls-grid">
                    <label className="toggle">
                      <input type="checkbox" checked={showAdds} onChange={(e) => setShowAdds(e.target.checked)} />
                      <span>Show Adds</span>
                    </label>
                    <label className="toggle">
                      <input type="checkbox" checked={showDeletes} onChange={(e) => setShowDeletes(e.target.checked)} />
                      <span>Show Deletes</span>
                    </label>
                    <label className="toggle">
                      <input type="checkbox" checked={showModifies} onChange={(e) => setShowModifies(e.target.checked)} />
                      <span>Show Modifies</span>
                    </label>
                    <label className="toggle">
                      <input
                        type="checkbox"
                        checked={excludeRenameOnly}
                        onChange={(e) => setExcludeRenameOnly(e.target.checked)}
                      />
                      <span>Exclude Rename-only</span>
                    </label>
                    <label>
                      Search
                      <input
                        value={searchText}
                        onChange={(e) => setSearchText(e.target.value)}
                        placeholder="Solution, table, slug, field name..."
                      />
                    </label>
                  </div>

                  <div className="actions-row">
                    <button onClick={handleExportSourceManifestJson}>Source Manifest JSON</button>
                    <button onClick={handleExportDestinationManifestJson}>Destination Manifest JSON</button>
                    <button onClick={handleExportFullManifestJson}>Full Manifest JSON</button>
                    <button className="primary" onClick={handleExportFieldDiffCsv}>
                      Diffs CSV
                    </button>
                  </div>
                </div>

                <div className="diff-explorer">
                  {filteredDiffView.length === 0 ? <p className="hint">No diffs match current filters.</p> : null}
                  {filteredDiffView.map((item) => (
                    <article key={`solution-${item.solution.source_id}-${item.solution.destination_id}`} className="solution-card">
                      <h3>{item.solution.name}</h3>
                      {item.solutionMetadataChanges.length > 0 ? (
                        <details className="table-detail">
                          <summary>
                            <span>Solution Metadata</span>
                            <span
                              className="pill mod"
                              title="Solution metadata property differences between Source and Destination."
                            >
                              ~{item.solutionMetadataChanges.length}
                            </span>
                          </summary>
                          <pre>{JSON.stringify(item.solutionMetadataChanges, null, 2)}</pre>
                        </details>
                      ) : null}
                      {item.tableAdds.length > 0 ? (
                        <div className="table-line">
                          <span
                            className="pill add"
                            title="Tables that exist in Destination but do not exist in Source."
                          >
                            Table Adds: {item.tableAdds.length}
                          </span>
                          <small>{item.tableAdds.map((t) => t.name).join(", ")}</small>
                        </div>
                      ) : null}
                      {item.tableDeletes.length > 0 ? (
                        <div className="table-line">
                          <span
                            className="pill del"
                            title="Tables that exist in Source but do not exist in Destination."
                          >
                            Table Deletes: {item.tableDeletes.length}
                          </span>
                          <small>{item.tableDeletes.map((t) => t.name).join(", ")}</small>
                        </div>
                      ) : null}
                      {item.tableModifies.map((row) => (
                        <details
                          key={`table-${item.solution.source_id}-${row.table.source_id}-${row.table.destination_id}`}
                          className="table-detail"
                        >
                          <summary>
                            <span>{row.table.name}</span>
                            <span
                              className="pill add"
                              title="Field adds: fields in Destination that do not exist in Source."
                            >
                              +{row.adds.length}
                            </span>
                            <span
                              className="pill del"
                              title="Field deletes: fields in Source that do not exist in Destination."
                            >
                              -{row.deletes.length}
                            </span>
                            <span
                              className="pill mod"
                              title="Table property changes: metadata differences for this table."
                            >
                              p:{row.tableMetadataChanges.length}
                            </span>
                            <span
                              className="pill mod"
                              title="Field modifies: matched fields with changed name, type, and/or properties."
                            >
                              ~{row.modifies.length}
                            </span>
                          </summary>
                          {row.tableMetadataChanges.length > 0 ? <pre>{JSON.stringify(row.tableMetadataChanges, null, 2)}</pre> : null}
                          {row.adds.length > 0 ? <pre>{JSON.stringify(row.adds, null, 2)}</pre> : null}
                          {row.deletes.length > 0 ? <pre>{JSON.stringify(row.deletes, null, 2)}</pre> : null}
                          {row.modifies.length > 0 ? <pre>{JSON.stringify(row.modifies, null, 2)}</pre> : null}
                        </details>
                      ))}
                    </article>
                  ))}
                </div>
              </>
            ) : (
              <p className="hint">Run a compare to view manifest diffs.</p>
            )}
          </section>
        </section>
      </div>
      {showIgnoreListEditor ? (
        <div className="modal-overlay" role="dialog" aria-modal="true">
          <div className="modal-card">
            <h3>Edit Ignored Property Keys</h3>
            <p className="hint">Enter one property key per line. These keys will be excluded from compare and instruction output.</p>
            <textarea
              className="ignore-editor"
              value={ignoreListDraft}
              onChange={(e) => setIgnoreListDraft(e.target.value)}
              placeholder="hidden&#10;is_migrating&#10;system&#10;valid"
            />
            <div className="actions-row">
              <button type="button" onClick={() => setShowIgnoreListEditor(false)}>
                Cancel
              </button>
              <button type="button" className="primary" onClick={saveIgnoreListEditor}>
                Save Ignore List
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </main>
  );
}
