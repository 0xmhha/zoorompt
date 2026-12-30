import { z } from "zod";
import {
  AcademyCheckResultDTOSchema,
  AcademyTracksResponseDTOSchema,
  ActiveThemeConfigDTOSchema,
  AgentConfigDTOSchema,
  AgentConnectionTestResultDTOSchema,
  AgentProviderListResponseDTOSchema,
  AnalysisDTOSchema,
  ArenaAttemptListResponseDTOSchema,
  ArenaOverviewDTOSchema,
  ArenaSampleRunResultDTOSchema,
  ArenaSubmissionResultDTOSchema,
  AttestationReceiptDTOSchema,
  AttestationReceiptListResponseDTOSchema,
  AuditEntryDTOSchema,
  AuthExchangeRequestDTOSchema,
  AuthExchangeResponseSchema,
  BackupConfigDTOSchema,
  BackupRunResponseDTOSchema,
  BlindPairDTOSchema,
  BlindVoteRequestDTOSchema,
  CaseDTOSchema,
  CatalogPluginDTOSchema,
  ChangeUnitDTOSchema,
  ClaimDTOSchema,
  ClaimEventDTOSchema,
  ContributionPreviewDTOSchema,
  ContributionReceiptDTOSchema,
  ContributionReceiptListResponseDTOSchema,
  DeploymentSmokeTestDTOSchema,
  DivergenceReportDTOSchema,
  EnvironmentDTOSchema,
  ErrorEnvelopeSchema,
  EstimateResultDTOSchema,
  ExperimentDetailDTOSchema,
  ExperimentSummaryDTOSchema,
  GuideComposeResponseDTOSchema,
  GuideEntryDTOSchema,
  HealthResponseSchema,
  HistorySearchItemDTOSchema,
  ImportVersionResponseDTOSchema,
  InstalledPluginDTOSchema,
  LensDefinitionDTOSchema,
  LensRecordDTOSchema,
  LiveClientPlanDTOSchema,
  LiveClientStatusDTOSchema,
  MerkleBatchDTOSchema,
  PackageReportDTOSchema,
  PlacementSweepDTOSchema,
  PlacementSweepListResponseDTOSchema,
  PlaygroundRunResponseDTOSchema,
  PlaybookNoteDTOSchema,
  PluginScanReportDTOSchema,
  PreviewPlacementVariantsResponseDTOSchema,
  PrivacyConfigDTOSchema,
  ProjectDTOSchema,
  ProjectPlaybookDTOSchema,
  PromptASTDTOSchema,
  PromptChangedResponseDTOSchema,
  QuickCompareResponseDTOSchema,
  RecommendationBundleResponseDTOSchema,
  RecommendationMatchReportDTOSchema,
  ReleaseDTOSchema,
  ReleaseRecordDTOSchema,
  RestoreResultDTOSchema,
  ReviewDTOSchema,
  RuleEvidenceRecordDTOSchema,
  RuleEvidenceSummaryDTOSchema,
  RunArtifactDTOSchema,
  RunContextLedgerDTOSchema,
  RunDetailDTOSchema,
  RunTimelineDTOSchema,
  RunnerConfigDTOSchema,
  RunnerDetailsListResponseSchema,
  RunnerInfoDTOSchema,
  RunnerTestResultDTOSchema,
  OptimizeVersionResponseDTOSchema,
  ScenarioDTOSchema,
  SecretsStatusResponseSchema,
  SigningIdentityDTOSchema,
  StepCheckResultDTOSchema,
  SyncConfigDTOSchema,
  SyncReportDTOSchema,
  SyncedDiffBundleDTOSchema,
  ThemeListResponseDTOSchema,
  VerificationReportDTOSchema,
  VerifyReportDTOSchema,
  VersionDTOSchema,
  WSTicketResponseSchema,
  WorkshopDTOSchema,
  WorkspaceCheckResultDTOSchema,
  makePaginatedSchema,
  type AcademyCheckResultDTO,
  type AcademyTracksResponseDTO,
  type ActiveThemeConfigDTO,
  type AgentCategory,
  type AgentConfigDTO,
  type AgentConnectionTestResultDTO,
  type AgentProviderListResponseDTO,
  type AgentTestConnectionRequest,
  type AgentWorkspaceCheckRequest,
  type AnalysisDTO,
  type ArenaAttemptListResponseDTO,
  type ArenaOverviewDTO,
  type ArenaRunnerKind,
  type ArenaSampleRunResultDTO,
  type ArenaSubmissionResultDTO,
  type ArenaTier,
  type AttestationReceiptDTO,
  type AttestationReceiptListResponseDTO,
  type AuthExchangeResponse,
  type BackupConfigDTO,
  type BackupRunResponseDTO,
  type BlindPairDTO,
  type BlindVoteRequestDTO,
  type BuildAttestationMerkleBatchRequest,
  type CaseDTO,
  type ClaimEventDTO,
  type ContributionPreviewDTO,
  type ContributionReceiptDTO,
  type ContributionReceiptListResponseDTO,
  type DataClass,
  type DeploymentSmokeTestDTO,
  type DivergenceReportDTO,
  type ErrorCode,
  type EstimateResultDTO,
  type ExperimentDetailDTO,
  type ExperimentSummaryDTO,
  type GuideComposeResponseDTO,
  type GuideEntryDTO,
  type HealthResponse,
  type ImportVersionResponseDTO,
  type IssueAttestationReceiptRequest,
  type LensDefinitionDTO,
  type LiveClientPlanDTO,
  type LiveClientStatusDTO,
  type MerkleBatchDTO,
  type OptimizeVersionResponseDTO,
  type PackageReportDTO,
  type PlacementSweepDTO,
  type PlacementSweepListResponseDTO,
  type PlaybookNoteCategory,
  type PlaybookNoteDTO,
  type PlaygroundRunResponseDTO,
  type PluginScanReportDTO,
  type PreviewPlacementVariantsResponseDTO,
  type PrivacyConfigDTO,
  type ProjectDTO,
  type ProjectPlaybookDTO,
  type PromptASTDTO,
  type PromptChangedResponseDTO,
  type QuickCompareResponseDTO,
  type RecommendationBundleResponseDTO,
  type RecommendationMatchReportDTO,
  type ReleaseRecordDTO,
  type RestoreResultDTO,
  type ReviewDTO,
  type RuleEvidenceSummaryDTO,
  type RunArtifactDTO,
  type RunContextLedgerDTO,
  type RunDetailDTO,
  type RunTimelineDTO,
  type RunnerConfigDTO,
  type RunnerDetailDTO,
  type RunnerTestResultDTO,
  type ScenarioDTO,
  type SigningIdentityDTO,
  type StepCheckResultDTO,
  type SubmitAttestationRequest,
  type SyncConfigDTO,
  type SyncReportDTO,
  type SyncedDiffBundleDTO,
  type ThemeListResponseDTO,
  type VerificationReportDTO,
  type VerifyAttestationRequest,
  type VerifyReportDTO,
  type VersionDTO,
  type WSTicketResponse,
  type WorkshopDTO,
  type WorkspaceCheckResultDTO,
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

export interface PaginationParams {
  cursor?: string;
  limit?: number;
}

export interface GraderSpecInput {
  id: string;
  kind: "file" | "regex" | "behaviour" | "llm" | "plugin";
  config: Record<string, unknown>;
}

const GenericAckSchema = z.object({ ok: z.boolean().optional() }).passthrough();

const SecretMutationResponseSchema = z
  .object({
    ok: z.boolean(),
    provider: z.string(),
    configured: z.boolean(),
  })
  .strict();

const EmergencyStopResponseSchema = z
  .object({
    ok: z.boolean(),
    stoppedCount: z.number().int().min(0),
  })
  .strict();

const ComputeChangesResponseSchema = z
  .object({
    changeId: z.string(),
    aVersionId: z.string(),
    bVersionId: z.string(),
    createdAt: z.string(),
    changeUnits: z.array(ChangeUnitDTOSchema),
  })
  .strict();

const ExperimentActionResponseSchema = z
  .object({
    ok: z.boolean(),
    experimentId: z.string(),
    status: z.string(),
    costCap: z.number().optional(),
  })
  .strict();

const RunArtifactsResponseSchema = z
  .object({
    runId: z.string(),
    artifacts: z.array(RunArtifactDTOSchema),
  })
  .strict();

const BlindVoteResponseSchema = z
  .object({
    ok: z.boolean(),
    voteId: z.string(),
  })
  .strict();

const GuidePackImportResponseSchema = z
  .object({
    ok: z.boolean(),
    importedCount: z.number().int().min(0),
    entries: z.array(GuideEntryDTOSchema),
  })
  .strict();

const RegisterLensResponseSchema = z
  .object({
    lens: LensRecordDTOSchema,
    definition: LensDefinitionDTOSchema,
  })
  .strict();

const PostRuleEvidenceResponseSchema = z.union([
  z
    .object({
      evidence: RuleEvidenceRecordDTOSchema,
      summary: RuleEvidenceSummaryDTOSchema,
    })
    .strict(),
  RuleEvidenceRecordDTOSchema,
]);

const InstallPluginResponseSchema = z
  .object({
    ok: z.boolean(),
    plugin: InstalledPluginDTOSchema,
    report: PluginScanReportDTOSchema,
  })
  .strict();

const PluginTransitionResponseSchema = z
  .object({
    ok: z.boolean(),
    installId: z.string(),
    status: z.string(),
  })
  .strict();

const PackageReleaseResponseSchema = z
  .object({
    ok: z.boolean(),
    report: PackageReportDTOSchema,
    release: ReleaseRecordDTOSchema.optional(),
  })
  .strict();

const PublishGitHubResponseSchema = z
  .object({
    ok: z.boolean(),
    release: ReleaseRecordDTOSchema,
  })
  .strict();

const InstallLiveClientResponseSchema = z
  .object({
    ok: z.boolean(),
    smokeTest: DeploymentSmokeTestDTOSchema,
  })
  .strict();

const CheckTutorialStepResponseSchema = z
  .object({
    ok: z.boolean(),
    result: StepCheckResultDTOSchema,
  })
  .strict();

const VerifyBackupResponseSchema = z
  .object({
    ok: z.boolean(),
    jobId: z.string(),
    verified: z.boolean(),
    report: VerifyReportDTOSchema,
  })
  .strict();

const RestoreBackupResponseSchema = z
  .object({
    ok: z.boolean(),
    jobId: z.string(),
    result: RestoreResultDTOSchema,
  })
  .strict();

const ImportRecoveryCodeResponseSchema = z
  .object({
    ok: z.boolean(),
    imported: z.boolean(),
    recipientPublicKey: z.string(),
  })
  .strict();

const RunCloudSyncResponseSchema = z
  .object({
    ok: z.boolean(),
    jobId: z.string(),
    report: SyncReportDTOSchema,
  })
  .strict();

function appendPagination(qs: URLSearchParams, params?: PaginationParams): void {
  if (!params) return;
  if (params.cursor) qs.set("cursor", params.cursor);
  if (params.limit !== undefined) qs.set("limit", String(params.limit));
}

function withQuery(path: string, qs: URLSearchParams): string {
  const encoded = qs.toString();
  return encoded ? `${path}?${encoded}` : path;
}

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

  private async requestRaw(path: string, signal?: AbortSignal): Promise<Response> {
    let response: Response;
    try {
      response = await this.fetchFn(`${this.baseUrl}${path}`, {
        method: "GET",
        credentials: "same-origin",
        cache: "no-store",
        referrerPolicy: "no-referrer",
        signal,
      });
    } catch (err) {
      throw new ApiError({
        status: 0,
        code: "NETWORK_ERROR",
        message: err instanceof Error ? err.message : "Local server unreachable",
      });
    }

    if (!response.ok) {
      const text = await response.text();
      try {
        const parsed = JSON.parse(text);
        const env = ErrorEnvelopeSchema.safeParse(parsed);
        if (env.success) {
          throw new ApiError({
            status: response.status,
            code: env.data.error.code,
            message: env.data.error.message,
            details: env.data.error.details,
            requestId: env.data.error.requestId,
          });
        }
      } catch (e) {
        if (e instanceof ApiError) throw e;
      }
      throw new ApiError({
        status: response.status,
        code: response.status === 403 ? "EGRESS_DENIED" : "INTERNAL_ERROR",
        message: `HTTP ${response.status} on GET ${path}`,
      });
    }
    return response;
  }

  // ---- System & Auth ----

  getHealth(): Promise<HealthResponse> {
    return this.request("/api/health", HealthResponseSchema);
  }

  exchangeAuthCode(code: string): Promise<AuthExchangeResponse> {
    const payload = AuthExchangeRequestDTOSchema.parse({ code });
    return this.request("/api/auth/exchange", AuthExchangeResponseSchema, {
      method: "POST",
      body: payload,
    });
  }

  issueWSTicket(): Promise<WSTicketResponse> {
    return this.request("/api/auth/ws-ticket", WSTicketResponseSchema, {
      method: "POST",
      body: {},
    });
  }

  listAudit(params?: {
    action?: string;
    destination?: string;
    outcome?: string;
    cursor?: string;
    limit?: number;
  }) {
    const qs = new URLSearchParams();
    if (params?.action) qs.set("action", params.action);
    if (params?.destination) qs.set("destination", params.destination);
    if (params?.outcome) qs.set("outcome", params.outcome);
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/audit", qs),
      makePaginatedSchema(AuditEntryDTOSchema),
    );
  }

  listRunners(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/runners", qs),
      makePaginatedSchema(RunnerInfoDTOSchema),
    );
  }

  listEnvironments(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/environments", qs),
      makePaginatedSchema(EnvironmentDTOSchema),
    );
  }

  getSecretsStatus() {
    return this.request("/api/secrets/status", SecretsStatusResponseSchema);
  }

  setSecret(provider: string, value: string) {
    return this.request(
      `/api/secrets/${encodeURIComponent(provider)}`,
      SecretMutationResponseSchema,
      { method: "PUT", body: { value } },
    );
  }

  deleteSecret(provider: string) {
    return this.request(
      `/api/secrets/${encodeURIComponent(provider)}`,
      SecretMutationResponseSchema,
      { method: "DELETE" },
    );
  }

  emergencyStop() {
    return this.request("/api/runs/emergency-stop", EmergencyStopResponseSchema, {
      method: "POST",
      body: {},
    });
  }

  // ---- Projects, Versions & Diffs ----

  listProjects(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/projects", qs),
      makePaginatedSchema(ProjectDTOSchema),
    );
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

  importVersion(
    projectId: string,
    input: {
      path?: string;
      localPath?: string;
      kind?: "file" | "skill" | "plugin";
      files?: { path: string; content: string }[] | Record<string, string>;
      parentVersionId?: string;
      label?: string;
      originKind?: "import" | "edit" | "suggestion" | "fix" | "tutorial";
      originId?: string;
      confirmElevation?: boolean;
    },
  ): Promise<ImportVersionResponseDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/versions/import`,
      ImportVersionResponseDTOSchema,
      { method: "POST", body: input },
    );
  }

  saveVersion(
    projectId: string,
    input: {
      kind?: "file" | "skill" | "plugin";
      parentVersionId: string | null;
      label: string;
      originKind: "edit" | "fix" | "suggestion" | "import" | "tutorial";
      originId?: string;
      files: { path: string; content: string }[];
      confirmElevation?: boolean;
      acknowledgeSecurityFindings?: boolean;
      floorSourceKind?: "claim" | "review" | "suggestion" | "analysis";
      floorSourceId?: string;
      floorDataClass?: DataClass;
    },
  ): Promise<VersionDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/versions`,
      VersionDTOSchema,
      { method: "POST", body: input },
    );
  }

  listVersions(projectId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/projects/${encodeURIComponent(projectId)}/versions`, qs),
      makePaginatedSchema(VersionDTOSchema),
    );
  }

  getVersion(versionId: string, projectId?: string): Promise<VersionDTO> {
    const qs = new URLSearchParams();
    if (projectId) qs.set("projectId", projectId);
    return this.request(
      withQuery(`/api/versions/${encodeURIComponent(versionId)}`, qs),
      VersionDTOSchema,
    );
  }

  computeChanges(aVersionId: string, bVersionId: string) {
    return this.request("/api/changes", ComputeChangesResponseSchema, {
      method: "POST",
      body: { aVersionId, bVersionId },
    });
  }

  getSyncedDiff(params: {
    aVersionId: string;
    bVersionId: string;
    experimentId?: string;
    caseId?: string;
    repeat?: number;
  }): Promise<SyncedDiffBundleDTO> {
    const qs = new URLSearchParams({
      a: params.aVersionId,
      b: params.bVersionId,
    });
    if (params.experimentId) qs.set("experimentId", params.experimentId);
    if (params.caseId) qs.set("caseId", params.caseId);
    if (params.repeat !== undefined) qs.set("repeat", String(params.repeat));
    return this.request(
      `/api/diffs/synchronized?${qs.toString()}`,
      SyncedDiffBundleDTOSchema,
    );
  }

  notifyPromptChanged(
    projectId: string,
    input: {
      file: string;
      content: string;
      baseVersionId?: string;
      targetModel?: string;
    },
  ): Promise<PromptChangedResponseDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/prompt-changed`,
      PromptChangedResponseDTOSchema,
      { method: "POST", body: input },
    );
  }

  // ---- Cases, Scenarios, Playground & Experiments ----

  listCases(projectId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/projects/${encodeURIComponent(projectId)}/cases`, qs),
      makePaginatedSchema(CaseDTOSchema),
    );
  }

  createCase(
    projectId: string,
    input: {
      name?: string;
      suite?: string;
      message?: string;
      scenarioId?: string;
      files?: Record<string, string> | { path: string; content: string }[];
      graders?: GraderSpecInput[];
      evalFolder?: string;
    },
  ): Promise<CaseDTO | { items: CaseDTO[]; nextCursor?: string | null }> {
    const schema = input.evalFolder
      ? makePaginatedSchema(CaseDTOSchema)
      : CaseDTOSchema;
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/cases`,
      schema as z.ZodType<CaseDTO | { items: CaseDTO[]; nextCursor?: string | null }>,
      { method: "POST", body: input },
    );
  }

  listScenarios(projectId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/projects/${encodeURIComponent(projectId)}/scenarios`, qs),
      makePaginatedSchema(ScenarioDTOSchema),
    );
  }

  createScenario(
    projectId: string,
    input: {
      name: string;
      runId?: string;
      turns: { role: string; content: string }[];
      mockedTools?: Record<string, unknown>;
    },
  ): Promise<ScenarioDTO> {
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
    mode?: string;
    authMode?: string;
    message?: string;
    scenarioId?: string;
    caseId?: string;
    turns?: { userMessage: string }[];
    costCap: number;
    graders?: GraderSpecInput[];
    confirmProvider: true;
  }): Promise<PlaygroundRunResponseDTO> {
    return this.request("/api/playground/runs", PlaygroundRunResponseDTOSchema, {
      method: "POST",
      body: { ...input, confirmProvider: true },
    });
  }

  estimateExperiment(input: {
    projectId?: string;
    aVersionId?: string;
    bVersionId?: string;
    caseIds?: string[];
    runsPerCase: number;
    environment: {
      runner: string;
      model: string;
      mode?: string;
      authMode?: string;
      effort?: string;
    };
    compareExperimentId?: string;
    expectedPA?: number;
    expectedPB?: number;
    alpha?: number;
    targetPower?: number;
  }): Promise<EstimateResultDTO> {
    return this.request("/api/experiments/estimate", EstimateResultDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  listExperiments(projectId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/projects/${encodeURIComponent(projectId)}/experiments`, qs),
      makePaginatedSchema(ExperimentSummaryDTOSchema),
    );
  }

  createExperiment(input: {
    projectId: string;
    name: string;
    aVersionId: string;
    bVersionId: string;
    caseIds?: string[];
    runner: string;
    model: string;
    mode?: string;
    authMode?: string;
    environment?: {
      runner: string;
      model: string;
      mode?: string;
      authMode?: string;
      effort?: string;
    };
    repeats: number;
    costCap: number;
    criteria: string;
  }): Promise<ExperimentSummaryDTO> {
    return this.request("/api/experiments", ExperimentSummaryDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  startExperiment(expId: string) {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/start`,
      ExperimentActionResponseSchema,
      { method: "POST", body: {} },
    );
  }

  resumeExperiment(expId: string, newCostCap: number) {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/resume`,
      ExperimentActionResponseSchema,
      { method: "POST", body: { newCostCap, costCap: newCostCap } },
    );
  }

  cancelExperiment(expId: string) {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/cancel`,
      ExperimentActionResponseSchema,
      { method: "POST", body: {} },
    );
  }

  getExperiment(expId: string): Promise<ExperimentDetailDTO> {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}`,
      ExperimentDetailDTOSchema,
    );
  }

  async exportExperiment(
    expId: string,
    format: "csv" | "json" | "html",
    target: "local" | "share" = "local",
  ): Promise<{ blob: Blob; filename: string; contentType: string }> {
    const qs = new URLSearchParams({ format, target });
    const res = await this.requestRaw(
      `/api/experiments/${encodeURIComponent(expId)}/export?${qs.toString()}`,
    );
    const contentType = res.headers.get("Content-Type") ?? "application/octet-stream";
    const disp = res.headers.get("Content-Disposition") ?? "";
    const match = disp.match(/filename="([^"]+)"/);
    const filename = match?.[1] ?? `experiment-${expId}.${format}`;
    const blob = await res.blob();
    return { blob, filename, contentType };
  }

  // ---- Runs, Timeline, Context, Artifacts & Blind Voting ----

  getRun(runId: string): Promise<RunDetailDTO> {
    return this.request(
      `/api/runs/${encodeURIComponent(runId)}`,
      RunDetailDTOSchema,
    );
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

  getRunDivergence(
    runId: string,
    otherRunId: string,
  ): Promise<DivergenceReportDTO> {
    return this.request(
      `/api/runs/${encodeURIComponent(runId)}/divergence/${encodeURIComponent(otherRunId)}`,
      DivergenceReportDTOSchema,
    );
  }

  listRunArtifacts(runId: string): Promise<{ runId: string; artifacts: RunArtifactDTO[] }> {
    return this.request(
      `/api/runs/${encodeURIComponent(runId)}/artifacts`,
      RunArtifactsResponseSchema,
    );
  }

  getRunArtifactRawUrl(runId: string, kind: string, relPath = ""): string {
    const qs = new URLSearchParams({ kind });
    if (relPath) qs.set("path", relPath);
    return `${this.baseUrl}/api/runs/${encodeURIComponent(runId)}/artifacts/raw?${qs.toString()}`;
  }

  async getRunArtifactRawText(
    runId: string,
    kind: string,
    relPath = "",
  ): Promise<{ text: string; contentType: string }> {
    const qs = new URLSearchParams({ kind });
    if (relPath) qs.set("path", relPath);
    const res = await this.requestRaw(
      `/api/runs/${encodeURIComponent(runId)}/artifacts/raw?${qs.toString()}`,
    );
    return {
      text: await res.text(),
      contentType: res.headers.get("Content-Type") ?? "text/plain; charset=utf-8",
    };
  }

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
      BlindVoteResponseSchema,
      { method: "POST", body: validated },
    );
  }

  // ---- Guides, Reviews, Lenses, Analyses, Claims, Rule Evidence & Search ----

  listGuides(params?: { layer?: string; cursor?: string; limit?: number }) {
    const qs = new URLSearchParams();
    if (params?.layer) qs.set("layer", params.layer);
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/guides", qs),
      makePaginatedSchema(GuideEntryDTOSchema),
    );
  }

  registerGuide(input: {
    layer: string;
    title?: string;
    sourceUrl: string;
    fetchedAt?: string;
    quote?: string;
    text: string;
  }): Promise<GuideEntryDTO> {
    return this.request("/api/guides", GuideEntryDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  composeGuides(
    targetModel: string,
    vendor?: string,
  ): Promise<GuideComposeResponseDTO> {
    const qs = new URLSearchParams({ targetModel });
    if (vendor) qs.set("vendor", vendor);
    return this.request(
      `/api/guides/compose?${qs.toString()}`,
      GuideComposeResponseDTOSchema,
    );
  }

  importGuidePack(installId: string, since?: string) {
    return this.request("/api/guides/import-pack", GuidePackImportResponseSchema, {
      method: "POST",
      body: { installId, ...(since ? { since } : {}) },
    });
  }

  listReviews(
    projectId: string,
    versionId?: string,
    params?: PaginationParams,
  ) {
    const qs = new URLSearchParams({ projectId });
    if (versionId) qs.set("versionId", versionId);
    appendPagination(qs, params);
    return this.request(
      `/api/reviews?${qs.toString()}`,
      makePaginatedSchema(ReviewDTOSchema),
    );
  }

  runReview(input: {
    projectId: string;
    versionId: string;
    targetModel?: string;
    vendor?: string;
    guideSetId?: string;
    provider?: string;
    reviewerModel: string;
    effort?: string;
    lensVersion?: string;
    maxTokens?: number;
    maxCostUsd?: number;
    isLoopback?: boolean;
    forceRefresh?: boolean;
    pluginInstallId?: string;
  }): Promise<ReviewDTO> {
    return this.request("/api/reviews", ReviewDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  listLenses(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/lenses", qs),
      makePaginatedSchema(LensDefinitionDTOSchema),
    );
  }

  registerLens(def: LensDefinitionDTO) {
    return this.request("/api/lenses", RegisterLensResponseSchema, {
      method: "POST",
      body: def,
    });
  }

  listAnalyses(expId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/experiments/${encodeURIComponent(expId)}/analyses`, qs),
      makePaginatedSchema(AnalysisDTOSchema),
    );
  }

  runAnalysis(
    expId: string,
    input: {
      lensName: string;
      lensVersion: string;
      provider?: string;
      model: string;
      effort?: string;
      isLocalLoopback?: boolean;
      maxTokens?: number;
      maxCostUsd?: number;
      pluginInstallId?: string;
    },
  ): Promise<AnalysisDTO> {
    return this.request(
      `/api/experiments/${encodeURIComponent(expId)}/analyses`,
      AnalysisDTOSchema,
      { method: "POST", body: input },
    );
  }

  listClaims(projectId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/projects/${encodeURIComponent(projectId)}/claims`, qs),
      makePaginatedSchema(ClaimDTOSchema),
    );
  }

  linkClaimExperiment(
    claimId: string,
    input: {
      followupExperimentId: string;
      rule: {
        expectedWinner: "A" | "B";
        requireAdoption?: boolean;
        requireStrictWin?: boolean;
        notes?: string;
      };
    },
  ): Promise<ClaimEventDTO> {
    return this.request(
      `/api/claims/${encodeURIComponent(claimId)}/link-experiment`,
      ClaimEventDTOSchema,
      { method: "POST", body: input },
    );
  }

  getRuleEvidence(
    pluginId: string,
    ruleId: string,
    pluginVersionRef?: string,
  ): Promise<RuleEvidenceSummaryDTO> {
    const qs = new URLSearchParams({ pluginId, ruleId });
    if (pluginVersionRef) qs.set("pluginVersionRef", pluginVersionRef);
    return this.request(
      `/api/rule-evidence?${qs.toString()}`,
      RuleEvidenceSummaryDTOSchema,
    );
  }

  postRuleEvidence(input: {
    pluginId: string;
    pluginVersionRef: string;
    ruleId: string;
    experimentId: string;
    claimId?: string;
    supportedArm: "A" | "B";
    direction: "supports" | "contradicts" | "withdrawn";
  }) {
    return this.request("/api/rule-evidence", PostRuleEvidenceResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  searchHistory(params: {
    q?: string;
    textHash?: string;
    projectId?: string;
    kind?: string;
    scope?: string;
    model?: string;
    includeTutorials?: boolean;
    cursor?: string;
    limit?: number;
  }) {
    const qs = new URLSearchParams();
    if (params.q) qs.set("q", params.q);
    if (params.textHash) qs.set("textHash", params.textHash);
    if (params.projectId) qs.set("projectId", params.projectId);
    if (params.kind) qs.set("kind", params.kind);
    if (params.scope) qs.set("scope", params.scope);
    if (params.model) qs.set("model", params.model);
    if (params.includeTutorials !== undefined) {
      qs.set("includeTutorials", String(params.includeTutorials));
    }
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/search/history", qs),
      makePaginatedSchema(HistorySearchItemDTOSchema),
    );
  }

  // ---- Plugins, Publish, Tutorials, Backup & Sync ----

  listPlugins(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/plugins", qs),
      makePaginatedSchema(InstalledPluginDTOSchema),
    );
  }

  listPluginCatalog(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/plugins/catalog", qs),
      makePaginatedSchema(CatalogPluginDTOSchema),
    );
  }

  scanPlugin(source: {
    sourceDir?: string;
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
  }): Promise<PluginScanReportDTO> {
    return this.request("/api/plugins/scan", PluginScanReportDTOSchema, {
      method: "POST",
      body: source,
    });
  }

  installPlugin(input: {
    sourceDir?: string;
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
    treeSha256?: string;
    approvedChecklist: boolean;
    trustTier: "official-signed" | "reviewed-local";
    overrideUnverified?: boolean;
    approveEscalation?: boolean;
  }) {
    return this.request("/api/plugins/install", InstallPluginResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  disablePlugin(installId: string, reason?: string) {
    return this.request(
      `/api/plugins/${encodeURIComponent(installId)}/disable`,
      PluginTransitionResponseSchema,
      { method: "POST", body: reason ? { reason } : {} },
    );
  }

  reenablePlugin(installId: string, reason?: string) {
    return this.request(
      `/api/plugins/${encodeURIComponent(installId)}/reenable`,
      PluginTransitionResponseSchema,
      { method: "POST", body: reason ? { reason } : {} },
    );
  }

  revokePlugin(installId: string, reason?: string) {
    return this.request(
      `/api/plugins/${encodeURIComponent(installId)}/revoke`,
      PluginTransitionResponseSchema,
      { method: "POST", body: reason ? { reason } : {} },
    );
  }

  invokePlugin(
    installId: string,
    input: {
      method:
        | "linter/check"
        | "formatter/format"
        | "snippet/list"
        | "snippet/expand"
        | "reviewer/review"
        | "guidePack/export"
        | "grader/grade"
        | "lens/analyse"
        | "storage/pull"
        | "storage/list"
        | "redactor/redact"
        | "theme/getTokens";
      dataClass?: DataClass;
      projectId?: string;
      params?: unknown;
      llmContext?: Record<string, unknown>;
    },
  ): Promise<Record<string, unknown>> {
    return this.request(
      `/api/plugins/${encodeURIComponent(installId)}/invoke`,
      z.record(z.unknown()),
      { method: "POST", body: input },
    );
  }

  listReleases(projectId: string, params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery(`/api/projects/${encodeURIComponent(projectId)}/releases`, qs),
      makePaginatedSchema(ReleaseDTOSchema),
    );
  }

  packageRelease(input: {
    projectId?: string;
    versionId: string;
    targetFormat: "claude-plugin" | "codex-skill" | "agy-plugin";
    outDir?: string;
    skillName?: string;
    description?: string;
    semVer?: string;
    publisher?: string;
    dryRun?: boolean;
    recordRelease?: boolean;
  }): Promise<{ ok: boolean; report: PackageReportDTO; release?: ReleaseRecordDTO }> {
    return this.request("/api/publish/package", PackageReleaseResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  publishGitHub(input: {
    projectId: string;
    versionId: string;
    targetFormat?: "claude-plugin" | "codex-skill" | "agy-plugin";
    ownerRepo: string;
    mode: "pr" | "tag" | "release";
    branch?: string;
    baseBranch?: string;
    commitSha?: string;
    tagName?: string;
    title?: string;
    body?: string;
    releaseName?: string;
    citations?: {
      experimentIds?: string[];
      claimIds?: string[];
      caseIds?: string[];
      scenarioIds?: string[];
      runIds?: string[];
    };
  }): Promise<{ ok: boolean; release: ReleaseRecordDTO }> {
    return this.request("/api/publish/github", PublishGitHubResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  checkLiveClient(
    client: "claude" | "codex" | "agy",
    targetDir: string,
  ): Promise<LiveClientStatusDTO> {
    const qs = new URLSearchParams({ client, targetDir });
    return this.request(
      `/api/publish/live-client?${qs.toString()}`,
      LiveClientStatusDTOSchema,
    );
  }

  planLiveClient(input: {
    client: "claude" | "codex" | "agy";
    packageDir: string;
    targetDir: string;
    backupDir?: string;
  }): Promise<LiveClientPlanDTO> {
    return this.request("/api/publish/live-client/plan", LiveClientPlanDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  installLiveClient(input: {
    releaseId: string;
    client: "claude" | "codex" | "agy";
    clientVersion?: string;
    packageDir: string;
    targetDir: string;
    backupDir?: string;
    confirmCommand: true;
  }): Promise<{ ok: boolean; smokeTest: DeploymentSmokeTestDTO }> {
    return this.request(
      "/api/publish/live-client",
      InstallLiveClientResponseSchema,
      { method: "POST", body: { ...input, confirmCommand: true } },
    );
  }

  listTutorials(params?: PaginationParams) {
    const qs = new URLSearchParams();
    appendPagination(qs, params);
    return this.request(
      withQuery("/api/tutorials", qs),
      makePaginatedSchema(WorkshopDTOSchema),
    );
  }

  getTutorial(workshopId: string): Promise<WorkshopDTO> {
    return this.request(
      `/api/tutorials/${encodeURIComponent(workshopId)}`,
      WorkshopDTOSchema,
    );
  }

  importTutorial(input: {
    gitUrl?: string;
    commitSha?: string;
    localPath?: string;
  }): Promise<WorkshopDTO> {
    return this.request("/api/tutorials/import", WorkshopDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  checkTutorialStep(
    workshopId: string,
    stepId: string,
    input: {
      projectId?: string;
      content?: string;
      learnerFiles?: Record<string, string>;
      promptKind?: string;
      environment?: {
        runner: string;
        model: string;
        mode?: string;
        authMode?: string;
      };
      costCapUsd?: number;
      approveAllowedTools: boolean;
      includeAnswerDiff?: boolean;
      confirmElevation?: boolean;
    },
  ): Promise<{ ok: boolean; result: StepCheckResultDTO }> {
    return this.request(
      `/api/tutorials/${encodeURIComponent(workshopId)}/steps/${encodeURIComponent(stepId)}/check`,
      CheckTutorialStepResponseSchema,
      { method: "POST", body: input },
    );
  }

  exportTutorialStep(input: {
    experimentId: string;
    claimId?: string;
    workshopId?: string;
    workshopName?: string;
    title: string;
    description?: string;
    stepId?: string;
    stepTitle?: string;
    level?: string;
    tags?: string[];
    hints?: string[];
    outDir?: string;
  }) {
    return this.request("/api/tutorials/export-step", GenericAckSchema, {
      method: "POST",
      body: input,
    });
  }

  runBackup(
    input: {
      targetPath?: string;
      previousBlobHashes?: string[];
      confirmedRemoteAndRecovery?: boolean;
      storagePluginInstallId?: string;
      driveFolderId?: string;
      useDrive?: boolean;
    } = {},
  ): Promise<BackupRunResponseDTO> {
    return this.request("/api/backup/run", BackupRunResponseDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  verifyBackup(input: {
    archivePath: string;
    baseBlobDir?: string;
  }): Promise<{
    ok: boolean;
    jobId: string;
    verified: boolean;
    report: VerifyReportDTO;
  }> {
    return this.request("/api/backup/verify", VerifyBackupResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  restoreBackup(input: {
    archivePath: string;
    targetDataDir: string;
    overwrite?: boolean;
    recoveryCode?: string;
    importIdentity?: boolean;
    baseBlobDir?: string;
    maxRestoreBytes?: number;
    maxRestoreEntries?: number;
  }): Promise<{ ok: boolean; jobId: string; result: RestoreResultDTO }> {
    return this.request("/api/backup/restore", RestoreBackupResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  importRecoveryCode(recoveryCode: string) {
    return this.request(
      "/api/backup/import-recovery-code",
      ImportRecoveryCodeResponseSchema,
      { method: "POST", body: { recoveryCode } },
    );
  }

  getBackupConfig(): Promise<BackupConfigDTO> {
    return this.request("/api/backup/config", BackupConfigDTOSchema);
  }

  putBackupConfig(cfg: BackupConfigDTO): Promise<BackupConfigDTO> {
    return this.request("/api/backup/config", BackupConfigDTOSchema, {
      method: "PUT",
      body: cfg,
    });
  }

  runCloudSync(
    input: {
      pushOnly?: boolean;
      pullOnly?: boolean;
      s3Endpoint?: string;
      s3Bucket?: string;
      s3Region?: string;
    } = {},
  ): Promise<{ ok: boolean; jobId: string; report: SyncReportDTO }> {
    return this.request("/api/sync/run", RunCloudSyncResponseSchema, {
      method: "POST",
      body: input,
    });
  }

  getSyncConfig(): Promise<SyncConfigDTO> {
    return this.request("/api/sync/config", SyncConfigDTOSchema);
  }

  putSyncConfig(cfg: SyncConfigDTO): Promise<SyncConfigDTO> {
    return this.request("/api/sync/config", SyncConfigDTOSchema, {
      method: "PUT",
      body: cfg,
    });
  }

  // ---- AI Agent Connection Center, AI Optimize, Quick A/B, Playbook & Catalog Auto-Scan ----

  async listRunnerDetails(): Promise<RunnerDetailDTO[]> {
    const res = await this.request(
      "/api/runners/details",
      RunnerDetailsListResponseSchema,
    );
    return res.items;
  }

  testRunner(input: {
    runner: string;
    model: string;
    effort?: string;
  }): Promise<RunnerTestResultDTO> {
    return this.request("/api/runners/test", RunnerTestResultDTOSchema, {
      method: "POST",
      body: input,
    });
  }

  getRunnerConfig(): Promise<RunnerConfigDTO> {
    return this.request("/api/runners/config", RunnerConfigDTOSchema);
  }

  saveRunnerConfig(cfg: RunnerConfigDTO): Promise<RunnerConfigDTO> {
    return this.request("/api/runners/config", RunnerConfigDTOSchema, {
      method: "PUT",
      body: cfg,
    });
  }

  optimizeVersion(
    projectId: string,
    versionId: string,
    input: {
      goal: string;
      targetFile?: string;
      runner?: string;
      model: string;
      effort?: string;
      runId?: string;
      experimentId?: string;
      includeGuides?: boolean;
      confirmProvider?: boolean;
    },
  ): Promise<OptimizeVersionResponseDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/versions/${encodeURIComponent(versionId)}/optimize`,
      OptimizeVersionResponseDTOSchema,
      { method: "POST", body: input },
    );
  }

  quickCompare(
    projectId: string,
    input: {
      name?: string;
      aVersionId: string;
      bVersionId: string;
      promptMessage: string;
      criteria: string;
      goal?: string;
      runner: string;
      model: string;
      mode?: "harness" | "controlled";
      effort?: string;
      authMode?: string;
      repeats?: number;
      costCap?: number;
      confirmProvider: boolean;
    },
  ): Promise<QuickCompareResponseDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/quick-compare`,
      QuickCompareResponseDTOSchema,
      { method: "POST", body: input },
    );
  }

  scanCatalogPlugin(pluginId: string): Promise<PluginScanReportDTO> {
    return this.request(
      "/api/plugins/catalog/scan",
      PluginScanReportDTOSchema,
      { method: "POST", body: { pluginId } },
    );
  }

  getProjectPlaybook(projectId: string): Promise<ProjectPlaybookDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/playbook`,
      ProjectPlaybookDTOSchema,
    );
  }

  addPlaybookNote(
    projectId: string,
    input: {
      versionId?: string;
      experimentId?: string;
      runId?: string;
      category: PlaybookNoteCategory;
      title: string;
      body: string;
      tags?: string[];
    },
  ): Promise<PlaybookNoteDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/playbook/notes`,
      PlaybookNoteDTOSchema,
      { method: "POST", body: input },
    );
  }

  // ---- Pluggable Theme System (F-50) ----

  listThemes(): Promise<ThemeListResponseDTO> {
    return this.request("/api/themes", ThemeListResponseDTOSchema);
  }

  getActiveTheme(): Promise<ActiveThemeConfigDTO> {
    return this.request("/api/themes/active", ActiveThemeConfigDTOSchema);
  }

  setActiveTheme(activeThemeId: string): Promise<ActiveThemeConfigDTO> {
    return this.request("/api/themes/active", ActiveThemeConfigDTOSchema, {
      method: "PUT",
      body: { activeThemeId },
    });
  }

  // ---- Structural Placement & Positional Impact Debugger (F-51) ----

  analyzePlacementBlocks(
    projectId: string,
    body: { versionId?: string; filePath?: string; text?: string },
  ): Promise<PromptASTDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/placement/analyze-blocks`,
      PromptASTDTOSchema,
      { method: "POST", body },
    );
  }

  previewPlacementVariants(
    projectId: string,
    body: {
      versionId?: string;
      filePath?: string;
      text?: string;
      targetBlockId: string;
    },
  ): Promise<PreviewPlacementVariantsResponseDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/placement/preview-variants`,
      PreviewPlacementVariantsResponseDTOSchema,
      { method: "POST", body },
    );
  }

  runPlacementSweep(
    projectId: string,
    body: {
      versionId: string;
      filePath: string;
      targetBlockId: string;
      positions?: string[];
      executionMode?: string;
    },
  ): Promise<PlacementSweepDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/placement/sweeps`,
      PlacementSweepDTOSchema,
      { method: "POST", body },
    );
  }

  listPlacementSweeps(
    projectId: string,
  ): Promise<PlacementSweepListResponseDTO> {
    return this.request(
      `/api/projects/${encodeURIComponent(projectId)}/placement/sweeps`,
      PlacementSweepListResponseDTOSchema,
    );
  }

  getPlacementSweep(sweepId: string): Promise<PlacementSweepDTO> {
    return this.request(
      `/api/placement/sweeps/${encodeURIComponent(sweepId)}`,
      PlacementSweepDTOSchema,
    );
  }

  // ---- Privacy Config & Opt-In Contributions (F-53, F-54) ----

  getPrivacyConfig(): Promise<PrivacyConfigDTO> {
    return this.request("/api/privacy/config", PrivacyConfigDTOSchema);
  }

  updatePrivacyConfig(body: {
    optInContributionEnabled?: boolean;
    communityFeedEnabled?: boolean;
    hideSponsorshipLinks?: boolean;
  }): Promise<PrivacyConfigDTO> {
    return this.request("/api/privacy/config", PrivacyConfigDTOSchema, {
      method: "PUT",
      body,
    });
  }

  previewContribution(body: {
    sourceKind: "experiment" | "placement_sweep" | "feedback" | "rule_evidence";
    sourceId: string;
    projectId?: string;
    feedbackNote?: string;
    category?: string;
  }): Promise<ContributionPreviewDTO> {
    return this.request(
      "/api/contributions/preview",
      ContributionPreviewDTOSchema,
      { method: "POST", body },
    );
  }

  submitContribution(body: {
    sourceKind: "experiment" | "placement_sweep" | "feedback" | "rule_evidence";
    sourceId: string;
    projectId?: string;
    feedbackNote?: string;
    category?: string;
    authorConfirmedConsent: boolean;
    consentPayloadSha256: string;
  }): Promise<ContributionReceiptDTO> {
    return this.request(
      "/api/contributions/submit",
      ContributionReceiptDTOSchema,
      { method: "POST", body },
    );
  }

  listContributionReceipts(
    limit?: number,
  ): Promise<ContributionReceiptListResponseDTO> {
    const qs = new URLSearchParams();
    if (limit !== undefined) qs.set("limit", String(limit));
    return this.request(
      withQuery("/api/contributions/receipts", qs),
      ContributionReceiptListResponseDTOSchema,
    );
  }

  // ---- AI Client Academy Hub (F-57) ----

  listAcademyTracks(
    provider?: "anthropic" | "openai" | "google",
  ): Promise<AcademyTracksResponseDTO> {
    const qs = new URLSearchParams();
    if (provider) qs.set("provider", provider);
    return this.request(
      withQuery("/api/academy/tracks", qs),
      AcademyTracksResponseDTOSchema,
    );
  }

  checkAcademyStep(
    moduleId: string,
    stepId: string,
    body: { prompt: string; runId?: string },
  ): Promise<AcademyCheckResultDTO> {
    return this.request(
      `/api/academy/modules/${encodeURIComponent(moduleId)}/steps/${encodeURIComponent(stepId)}/check`,
      AcademyCheckResultDTOSchema,
      { method: "POST", body },
    );
  }

  // ---- Prompt Level Test & Challenge Arena (F-58) ----

  listArenaChallenges(tier?: ArenaTier): Promise<ArenaOverviewDTO> {
    const qs = new URLSearchParams();
    if (tier) qs.set("tier", tier);
    return this.request(
      withQuery("/api/arena/challenges", qs),
      ArenaOverviewDTOSchema,
    );
  }

  runArenaSample(
    challengeId: string,
    body: { prompt: string },
  ): Promise<ArenaSampleRunResultDTO> {
    return this.request(
      `/api/arena/challenges/${encodeURIComponent(challengeId)}/sample-run`,
      ArenaSampleRunResultDTOSchema,
      { method: "POST", body },
    );
  }

  submitArenaChallenge(
    challengeId: string,
    body: {
      prompt: string;
      runnerKind?: ArenaRunnerKind;
      environmentId?: string;
      versionId?: string;
      experimentId?: string;
    },
  ): Promise<ArenaSubmissionResultDTO> {
    return this.request(
      `/api/arena/challenges/${encodeURIComponent(challengeId)}/submit`,
      ArenaSubmissionResultDTOSchema,
      { method: "POST", body },
    );
  }

  listArenaAttempts(params?: {
    challengeId?: string;
    limit?: number;
  }): Promise<ArenaAttemptListResponseDTO> {
    const qs = new URLSearchParams();
    if (params?.challengeId) qs.set("challengeId", params.challengeId);
    if (params?.limit !== undefined) qs.set("limit", String(params.limit));
    return this.request(
      withQuery("/api/arena/attempts", qs),
      ArenaAttemptListResponseDTOSchema,
    );
  }

  async exportArenaReport(
    format: "html" | "json",
  ): Promise<{ blob: Blob; filename: string }> {
    const qs = new URLSearchParams({ format });
    const res = await this.requestRaw(`/api/arena/report?${qs.toString()}`);
    const disp = res.headers.get("Content-Disposition") ?? "";
    const match = disp.match(/filename="([^"]+)"/);
    const filename =
      match?.[1] ?? `zoorompt-arena-verification-report.${format}`;
    const blob = await res.blob();
    return { blob, filename };
  }

  // ---- Signed Economical Prompt Recommendations (F-55) ----

  getRecommendationBundle(params?: {
    modelFamily?: string;
    taskType?: string;
  }): Promise<RecommendationBundleResponseDTO> {
    const qs = new URLSearchParams();
    if (params?.modelFamily) qs.set("modelFamily", params.modelFamily);
    if (params?.taskType) qs.set("taskType", params.taskType);
    return this.request(
      withQuery("/api/recommendations/bundle", qs),
      RecommendationBundleResponseDTOSchema,
    );
  }

  matchRecommendations(body: {
    prompt?: string;
    projectId?: string;
    versionId?: string;
    filePath?: string;
    modelFamily?: string;
    taskType?: string;
  }): Promise<RecommendationMatchReportDTO> {
    return this.request(
      "/api/recommendations/match",
      RecommendationMatchReportDTOSchema,
      { method: "POST", body },
    );
  }

  refreshRecommendationFeed(body: {
    feedUrl: string;
    modelFamily?: string;
    taskType?: string;
    authorConfirmedConsent: boolean;
  }): Promise<RecommendationBundleResponseDTO> {
    return this.request(
      "/api/recommendations/refresh",
      RecommendationBundleResponseDTOSchema,
      { method: "POST", body },
    );
  }

  // ---- Cryptographic Execution Attestation (Phase 3: F-56, D-26) ----

  getAttestationKey(): Promise<SigningIdentityDTO> {
    return this.request("/api/attestation/key", SigningIdentityDTOSchema);
  }

  issueAttestationReceipt(
    req: IssueAttestationReceiptRequest,
  ): Promise<AttestationReceiptDTO> {
    return this.request(
      "/api/attestation/receipts",
      AttestationReceiptDTOSchema,
      { method: "POST", body: req },
    );
  }

  listAttestationReceipts(
    limit?: number,
  ): Promise<AttestationReceiptListResponseDTO> {
    const qs = new URLSearchParams();
    if (limit !== undefined) qs.set("limit", String(limit));
    return this.request(
      withQuery("/api/attestation/receipts", qs),
      AttestationReceiptListResponseDTOSchema,
    );
  }

  buildAttestationMerkleBatch(
    req?: BuildAttestationMerkleBatchRequest,
  ): Promise<MerkleBatchDTO> {
    return this.request(
      "/api/attestation/merkle-batch",
      MerkleBatchDTOSchema,
      { method: "POST", body: req ?? {} },
    );
  }

  verifyAttestation(
    req: VerifyAttestationRequest,
  ): Promise<VerificationReportDTO> {
    return this.request(
      "/api/attestation/verify",
      VerificationReportDTOSchema,
      { method: "POST", body: req },
    );
  }

  submitAttestation(
    req: SubmitAttestationRequest,
  ): Promise<ContributionReceiptDTO> {
    return this.request(
      "/api/attestation/submit",
      ContributionReceiptDTOSchema,
      { method: "POST", body: req },
    );
  }

  // ---- Unified AgentManager (Client vs API, Verified Connections, Workspace) ----

  listAgentProviders(opts?: {
    category?: AgentCategory;
    verifiedOnly?: boolean;
  }): Promise<AgentProviderListResponseDTO> {
    const qs = new URLSearchParams();
    if (opts?.category) qs.set("category", opts.category);
    if (opts?.verifiedOnly !== undefined) {
      qs.set("verifiedOnly", String(opts.verifiedOnly));
    }
    return this.request(
      withQuery("/api/agents/providers", qs),
      AgentProviderListResponseDTOSchema,
    );
  }

  getAgentConfig(): Promise<AgentConfigDTO> {
    return this.request("/api/agents/config", AgentConfigDTOSchema);
  }

  saveAgentConfig(cfg: AgentConfigDTO): Promise<AgentConfigDTO> {
    return this.request("/api/agents/config", AgentConfigDTOSchema, {
      method: "PUT",
      body: cfg,
    });
  }

  testAgentConnection(
    req: AgentTestConnectionRequest,
  ): Promise<AgentConnectionTestResultDTO> {
    return this.request(
      "/api/agents/test",
      AgentConnectionTestResultDTOSchema,
      { method: "POST", body: req },
    );
  }

  checkAgentWorkspace(
    req: AgentWorkspaceCheckRequest,
  ): Promise<WorkspaceCheckResultDTO> {
    return this.request(
      "/api/agents/workspace/check",
      WorkspaceCheckResultDTOSchema,
      { method: "POST", body: req },
    );
  }
}

export const apiClient = new ZooromptClient();
