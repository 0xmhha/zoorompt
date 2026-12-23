import { z } from "zod";
import {
  AuditEntryDTOSchema,
  AuthExchangeRequestDTOSchema,
  AuthExchangeResponseSchema,
  BlindPairDTOSchema,
  BlindVoteRequestDTOSchema,
  CaseDTOSchema,
  CatalogPluginDTOSchema,
  ErrorEnvelopeSchema,
  ExperimentSummaryDTOSchema,
  HealthResponseSchema,
  HistorySearchItemDTOSchema,
  InstalledPluginDTOSchema,
  PluginScanReportDTOSchema,
  ProjectDTOSchema,
  ReleaseDTOSchema,
  RuleEvidenceSummaryDTOSchema,
  RunContextLedgerDTOSchema,
  RunTimelineDTOSchema,
  RunnerInfoDTOSchema,
  ScenarioDTOSchema,
  SecretsStatusResponseSchema,
  SyncedDiffBundleDTOSchema,
  VersionDTOSchema,
  WSTicketResponseSchema,
  WorkshopDTOSchema,
  makePaginatedSchema,
  type AuthExchangeResponse,
  type BlindPairDTO,
  type BlindVoteRequestDTO,
  type DataClass,
  type ErrorCode,
  type HealthResponse,
  type PluginScanReportDTO,
  type ProjectDTO,
  type RuleEvidenceSummaryDTO,
  type RunContextLedgerDTO,
  type RunTimelineDTO,
  type SyncedDiffBundleDTO,
  type VersionDTO,
  type WSTicketResponse,
} from "./schemas";

export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode | "NETWORK_ERROR" | "SCHEMA_MISMATCH";
  readonly details?: Record<string, unknown>;
  readonly requestId?: string;

  constructor(params: {
    status: number;
    code: ErrorCode | "NETWORK_ERROR" | "SCHEMA_MISMATCH";
    message: string;
    details?: Record<string, unknown>;
    requestId?: string;
  }) {
    super(params.message);
    this.name = "ApiError";
    this.status = params.status;
    this.code = params.code;
    this.details = params.details;
    this.requestId = params.requestId;
  }

  get isConflict(): boolean {
    return this.status === 409;
  }

  get isForbidden(): boolean {
    return this.status === 403;
  }

  get isAuthFailure(): boolean {
    return this.status === 401;
  }
}

export interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "DELETE";
  body?: unknown;
  signal?: AbortSignal;
}

const GenericAckSchema = z.object({ ok: z.boolean().optional() }).passthrough();

export class ZooromptClient {
  private readonly baseUrl: string;
  private readonly fetchFn: typeof fetch;

  constructor(baseUrl = "", fetchFn?: typeof fetch) {
    this.baseUrl = baseUrl.replace(/\/+$/, "");
    this.fetchFn = fetchFn ?? ((input, init) => globalThis.fetch(input, init));
  }

  private async request<T>(
    path: string,
    schema: z.ZodType<T>,
    options: RequestOptions = {},
  ): Promise<T> {
    const method = options.method ?? "GET";
    const headers: Record<string, string> = {
      Accept: "application/json",
    };
    let bodyStr: string | undefined;
    if (options.body !== undefined) {
      headers["Content-Type"] = "application/json";
      bodyStr = JSON.stringify(options.body);
    }

    let response: Response;
    try {
      response = await this.fetchFn(`${this.baseUrl}${path}`, {
        method,
        headers,
        body: bodyStr,
        credentials: "same-origin",
        cache: "no-store",
        referrerPolicy: "no-referrer",
        signal: options.signal,
      });
    } catch (err) {
      throw new ApiError({
        status: 0,
        code: "NETWORK_ERROR",
        message: err instanceof Error ? err.message : "Local server unreachable",
      });
    }

    const rawText = await response.text();
    let parsedJson: unknown = null;
    if (rawText.length > 0) {
      try {
        parsedJson = JSON.parse(rawText);
      } catch {
        throw new ApiError({
          status: response.status,
          code: "SCHEMA_MISMATCH",
          message: `Expected JSON response from ${path} (HTTP ${response.status})`,
        });
      }
    }

    if (!response.ok) {
      const env = ErrorEnvelopeSchema.safeParse(parsedJson);
      if (env.success) {
        throw new ApiError({
          status: response.status,
          code: env.data.error.code,
          message: env.data.error.message,
          details: env.data.error.details,
          requestId: env.data.error.requestId,
        });
      }
      throw new ApiError({
        status: response.status,
        code: response.status === 401 ? "AUTH_REQUIRED" : "INTERNAL_ERROR",
        message: `HTTP ${response.status} on ${method} ${path}`,
      });
    }

    const validated = schema.safeParse(parsedJson);
    if (!validated.success) {
      throw new ApiError({
        status: response.status,
        code: "SCHEMA_MISMATCH",
        message: `Contract mismatch on ${path}: ${validated.error.issues
          .map((i) => `${i.path.join(".")}: ${i.message}`)
          .join("; ")}`,
      });
    }
    return validated.data;
  }

  // ---- Auth & System ----

  exchangeAuthCode(code: string): Promise<AuthExchangeResponse> {
    const payload = AuthExchangeRequestDTOSchema.parse({ code });
    return this.request("/api/auth/exchange", AuthExchangeResponseSchema, {
      method: "POST",
      body: payload,
    });
  }

  requestWSTicket(): Promise<WSTicketResponse> {
    return this.request("/api/auth/ws-ticket", WSTicketResponseSchema, {
      method: "POST",
      body: {},
    });
  }

  getHealth(): Promise<HealthResponse> {
    return this.request("/api/health", HealthResponseSchema);
  }

  listRunners() {
    return this.request("/api/runners", makePaginatedSchema(RunnerInfoDTOSchema));
  }

  getSecretsStatus() {
    return this.request("/api/secrets/status", SecretsStatusResponseSchema);
  }

  setSecret(provider: string, value: string) {
    return this.request(
      `/api/secrets/${encodeURIComponent(provider)}`,
      GenericAckSchema,
      { method: "PUT", body: { value } },
    );
  }

  deleteSecret(provider: string) {
    return this.request(
      `/api/secrets/${encodeURIComponent(provider)}`,
      GenericAckSchema,
      { method: "DELETE" },
    );
  }

  listAudit(limit = 50) {
    return this.request(
      `/api/audit?limit=${encodeURIComponent(String(limit))}`,
      makePaginatedSchema(AuditEntryDTOSchema),
    );
  }

  // ---- Projects & Versions ----

  listProjects() {
    return this.request("/api/projects", makePaginatedSchema(ProjectDTOSchema));
  }

  createProject(input: {
    name: string;
    dataClass: DataClass;
    confirmRemoteBackup?: boolean;
  }): Promise<ProjectDTO> {
    return this.request("/api/projects", ProjectDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  listVersions(projectId: string) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/versions`,
      makePaginatedSchema(VersionDTOSchema),
    );
  }

  saveVersion(
    projectId: string,
    input: {
      parentVersionId: string | null;
      label: string;
      originKind: "edit" | "fix" | "suggestion" | "import" | "tutorial";
      originId?: string;
      files: { path: string; content: string }[];
    },
  ): Promise<VersionDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/versions`,
      VersionDTOSchema,
      { method: "POST", body: input },
    );
  }

  // ---- Diffs, Timeline & Context Ledger ----

  getSyncedDiff(params: {
    aVersionId: string;
    bVersionId: string;
    experimentId?: string;
  }): Promise<SyncedDiffBundleDTO> {
    const qs = new URLSearchParams({
      a: params.aVersionId,
      b: params.bVersionId,
    });
    if (params.experimentId) {
      qs.set("experimentId", params.experimentId);
    }
    return this.request(`/api/diffs/synchronized?${qs.toString()}`, SyncedDiffBundleDTOSchema);
  }

  getRunTimeline(runId: string): Promise<RunTimelineDTO> {
    return this.request(
      `/api/runs/${encodeURIComponent(runId)}/timeline`,
      RunTimelineDTOSchema,
    );
  }

  getRunContext(runId: string): Promise<RunContextLedgerDTO> {
    return this.request(
      `/api/runs/${encodeURIComponent(runId)}/context`,
      RunContextLedgerDTOSchema,
    );
  }

  // ---- Cases, Scenarios, Playground & Experiments ----

  listCases(projectId: string) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/cases`,
      makePaginatedSchema(CaseDTOSchema),
    );
  }

  createCase(
    projectId: string,
    input: { name: string; message?: string; scenarioId?: string },
  ) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/cases`,
      CaseDTOSchema,
      { method: "POST", body: input },
    );
  }

  listScenarios(projectId: string) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/scenarios`,
      makePaginatedSchema(ScenarioDTOSchema),
    );
  }

  saveScenario(
    projectId: string,
    input: { name: string; turns: { role: string; content: string }[] },
  ) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/scenarios`,
      ScenarioDTOSchema,
      { method: "POST", body: input },
    );
  }

  runPlayground(input: {
    projectId: string;
    versionId: string;
    runner: string;
    model: string;
    message?: string;
    scenarioId?: string;
    costCap: number;
    confirmProvider: boolean;
  }) {
    return this.request("/api/playground/runs", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  listExperiments(projectId: string) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/experiments`,
      makePaginatedSchema(ExperimentSummaryDTOSchema),
    );
  }

  createExperiment(input: {
    projectId: string;
    name: string;
    aVersionId: string;
    bVersionId: string;
    runner: string;
    model: string;
    repeats: number;
    costCap: number;
    criteria: string;
  }) {
    return this.request("/api/experiments", ExperimentSummaryDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  startExperiment(expId: string) {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/start`,
      GenericAckSchema,
      { method: "POST", body: {} },
    );
  }

  cancelExperiment(expId: string) {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/cancel`,
      GenericAckSchema,
      { method: "POST", body: {} },
    );
  }

  emergencyStopAll() {
    return this.request("/api/runs/emergency-stop", GenericAckSchema, {
      method: "POST",
      body: {},
    });
  }

  // ---- Blind Pairwise Voting (F-13) ----

  getNextBlindPair(expId: string): Promise<BlindPairDTO> {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/blind-pairs/next`,
      BlindPairDTOSchema,
    );
  }

  submitBlindVote(expId: string, vote: BlindVoteRequestDTO) {
    const validated = BlindVoteRequestDTOSchema.parse(vote);
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/blind-votes`,
      GenericAckSchema,
      { method: "POST", body: validated },
    );
  }

  // ---- Sentence History Search (F-24) ----

  searchHistory(query: string, includeTutorials = false) {
    const qs = new URLSearchParams({
      q: query,
      includeTutorials: String(includeTutorials),
    });
    return this.request(
      `/api/search/history?${qs.toString()}`,
      makePaginatedSchema(HistorySearchItemDTOSchema),
    );
  }

  // ---- Plugins, Guard & Rule Evidence ----

  listPlugins() {
    return this.request("/api/plugins", makePaginatedSchema(InstalledPluginDTOSchema));
  }

  listPluginCatalog() {
    return this.request(
      "/api/plugins/catalog",
      makePaginatedSchema(CatalogPluginDTOSchema),
    );
  }

  scanPlugin(source: { localPath?: string; gitUrl?: string; commitSha?: string }): Promise<PluginScanReportDTO> {
    return this.request("/api/plugins/scan", PluginScanReportDTOSchema, {
      method: "POST",
      body: source,
    });
  }

  installPlugin(input: {
    treeSha256: string;
    approvedChecklist: boolean;
    trustTier: "official-signed" | "reviewed-local";
  }) {
    return this.request("/api/plugins/install", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  transitionPlugin(
    installId: string,
    action: "disable" | "reenable" | "revoke",
  ) {
    return this.request(
      `/api/plugins/${encodeURIComponent(installId)}/${action}`,
      GenericAckSchema,
      { method: "POST", body: {} },
    );
  }

  getRuleEvidence(pluginId: string, ruleId: string): Promise<RuleEvidenceSummaryDTO> {
    const qs = new URLSearchParams({ pluginId, ruleId });
    return this.request(`/api/rule-evidence?${qs.toString()}`, RuleEvidenceSummaryDTOSchema);
  }

  // ---- Publish, Tutorials, Backup, Sync ----

  listReleases(projectId: string) {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/releases`,
      makePaginatedSchema(ReleaseDTOSchema),
    );
  }

  packageBundle(input: {
    projectId: string;
    versionId: string;
    target: "claude-plugin" | "codex-skill" | "agy-plugin";
  }) {
    return this.request("/api/publish/package", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  publishGitHub(input: {
    projectId: string;
    versionId: string;
    mode: "pr" | "tag" | "release";
    tag: string;
    confirmShareable: boolean;
  }) {
    return this.request("/api/publish/github", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  installLiveClient(input: {
    projectId: string;
    versionId: string;
    client: "claude-code" | "codex" | "agy";
    confirmCommand: boolean;
  }) {
    return this.request("/api/publish/live-client", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  listTutorials() {
    return this.request("/api/tutorials", makePaginatedSchema(WorkshopDTOSchema));
  }

  importTutorial(input: { gitUrl?: string; commitSha?: string; localPath?: string }) {
    return this.request("/api/tutorials/import", WorkshopDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  checkTutorialStep(
    workshopId: string,
    stepId: string,
    input: { content: string; approveAllowedTools: boolean },
  ) {
    return this.request(
      `/api/tutorials/${encodeURIComponent(workshopId)}/steps/${encodeURIComponent(stepId)}/check`,
      GenericAckSchema,
      { method: "POST", body: input },
    );
  }

  exportExperimentToTutorial(input: { experimentId: string; title: string }) {
    return this.request("/api/tutorials/export-step", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  runBackup(verifyOnly = false) {
    return this.request(
      verifyOnly ? "/api/backup/verify" : "/api/backup/run",
      GenericAckSchema,
      { method: "POST", body: {} },
    );
  }

  runCloudSync() {
    return this.request("/api/sync/run", GenericAckSchema, {
      method: "POST",
      body: {},
    });
  }
}

export const apiClient = new ZooromptClient();
