import { z } from "zod";

// ============================================================================
// Canonical Primitives & Enums (api/schema/contract.json)
// ============================================================================

export const DataClassSchema = z.enum(["shareable", "redacted", "local-only"]);
export type DataClass = z.infer<typeof DataClassSchema>;

export const ULIDSchema = z.string().regex(/^[0-9A-HJKMNP-TV-Z]{26}$/, "Invalid ULID");
export type ULID = z.infer<typeof ULIDSchema>;

export const SHA256HexSchema = z.string().regex(/^[0-9a-f]{64}$/, "Invalid SHA-256 hex");
export type SHA256Hex = z.infer<typeof SHA256HexSchema>;

export const BlobHashOrEmptySchema = z
  .string()
  .regex(/^([0-9a-f]{64})?$/, "Invalid SHA-256 hex or empty string");
export type BlobHashOrEmpty = z.infer<typeof BlobHashOrEmptySchema>;

export const RFC3339TimestampSchema = z.string().datetime({ offset: true });
export type RFC3339Timestamp = z.infer<typeof RFC3339TimestampSchema>;

export const ErrorCodeSchema = z.enum([
  "VALIDATION_ERROR",
  "CRITERIA_REQUIRED",
  "PRIVATE_PATH_REFUSED",
  "UNPINNED_GIT_URL",
  "RESERVED_CONTENT_TYPE",
  "AUTH_REQUIRED",
  "AUTH_CODE_INVALID",
  "AUTH_TOKEN_INVALID",
  "FORBIDDEN_HOST",
  "FORBIDDEN_ORIGIN",
  "FORBIDDEN_FETCH_SITE",
  "EGRESS_DENIED",
  "REDACTION_FAILED",
  "PLUGIN_INTEGRITY_FAILED",
  "SHAREABLE_ONLY_REQUIRED",
  "RLS_DISABLED",
  "SECRET_DETECTED",
  "LOOPBACK_BYPASS_DENIED",
  "CAPTURE_PROXY_FORBIDDEN",
  "NOT_FOUND",
  "CLASS_ELEVATION_CONFIRM_REQUIRED",
  "REMOTE_BACKUP_CONSENT_REQUIRED",
  "API_KEY_REQUIRED_FOR_CONTROLLED",
  "COST_CAP_PAUSED",
  "CONSENT_REQUIRED",
  "CONTRIBUTION_DISABLED",
  "COMMUNITY_FEED_DISABLED",
  "LEXICAL_DRIFT_DETECTED",
  "PLAINTEXT_FORBIDDEN_IN_ATTESTATION",
  "INVALID_REQUEST",
  "RATE_LIMIT_EXCEEDED",
  "INTERNAL_ERROR",
]);
export type ErrorCode = z.infer<typeof ErrorCodeSchema>;

// ============================================================================
// 1. ErrorEnvelope
// ============================================================================

export const ErrorDetailDTOSchema = z
  .object({
    code: ErrorCodeSchema,
    message: z.string().min(1),
    details: z.record(z.unknown()).optional(),
    requestId: ULIDSchema,
  })
  .strict();
export type ErrorDetailDTO = z.infer<typeof ErrorDetailDTOSchema>;

export const ErrorEnvelopeSchema = z
  .object({
    error: ErrorDetailDTOSchema,
  })
  .strict();
export type ErrorEnvelope = z.infer<typeof ErrorEnvelopeSchema>;

// ============================================================================
// 2. Auth & Health
// ============================================================================

export const CapabilitiesDTOSchema = z
  .object({
    redactorInstalled: z.boolean(),
    localModelsAvailable: z.boolean(),
    keychainAvailable: z.boolean(),
    offlineMode: z.boolean(),
  })
  .strict();
export type CapabilitiesDTO = z.infer<typeof CapabilitiesDTOSchema>;

export const AuthExchangeRequestDTOSchema = z
  .object({
    code: z.string().min(16),
  })
  .strict();
export type AuthExchangeRequestDTO = z.infer<typeof AuthExchangeRequestDTOSchema>;

export const AuthExchangeResponseSchema = z
  .object({
    authenticated: z.boolean(),
    wsTicket: z.string().min(16),
    wsTicketExpiresAt: RFC3339TimestampSchema,
    serverVersion: z.string().min(1),
    capabilities: CapabilitiesDTOSchema,
  })
  .strict();
export type AuthExchangeResponse = z.infer<typeof AuthExchangeResponseSchema>;

export const WSTicketResponseSchema = z
  .object({
    wsTicket: z.string().min(16),
    wsTicketExpiresAt: RFC3339TimestampSchema,
  })
  .strict();
export type WSTicketResponse = z.infer<typeof WSTicketResponseSchema>;

export const DoctorCheckStatusSchema = z.enum(["pass", "warn", "fail"]);
export type DoctorCheckStatus = z.infer<typeof DoctorCheckStatusSchema>;

export const DoctorCheckDTOSchema = z
  .object({
    id: z.string().min(1),
    name: z.string().min(1),
    status: DoctorCheckStatusSchema,
    message: z.string(),
    remediation: z.string().optional(),
  })
  .strict();
export type DoctorCheckDTO = z.infer<typeof DoctorCheckDTOSchema>;

export const HealthResponseSchema = z
  .object({
    ok: z.boolean(),
    version: z.string().min(1),
    os: z.string().min(1),
    arch: z.string().min(1),
    capabilities: CapabilitiesDTOSchema,
    doctorChecks: z.array(DoctorCheckDTOSchema),
  })
  .strict();
export type HealthResponse = z.infer<typeof HealthResponseSchema>;

// ============================================================================
// 3. Projects & Immutable Prompt Versions
// ============================================================================

export const ProjectDTOSchema = z
  .object({
    id: ULIDSchema,
    name: z.string().min(1),
    dataClass: DataClassSchema,
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type ProjectDTO = z.infer<typeof ProjectDTOSchema>;

export const VersionKindSchema = z.enum(["file", "skill", "plugin"]);
export type VersionKind = z.infer<typeof VersionKindSchema>;

export const VersionOriginKindSchema = z.enum([
  "import",
  "edit",
  "suggestion",
  "fix",
  "tutorial",
]);
export type VersionOriginKind = z.infer<typeof VersionOriginKindSchema>;

export const VersionFloorSourceKindSchema = z.enum([
  "claim",
  "review",
  "suggestion",
  "analysis",
]);
export type VersionFloorSourceKind = z.infer<typeof VersionFloorSourceKindSchema>;

export const VersionLineageDTOSchema = z
  .object({
    id: ULIDSchema,
    projectId: ULIDSchema,
    versionId: SHA256HexSchema,
    parentVersionId: SHA256HexSchema.nullable(),
    label: z.string(),
    originKind: VersionOriginKindSchema,
    originId: z.string(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type VersionLineageDTO = z.infer<typeof VersionLineageDTOSchema>;

export const VersionFloorDTOSchema = z
  .object({
    versionId: SHA256HexSchema,
    sourceKind: VersionFloorSourceKindSchema,
    sourceId: z.string().min(1),
    dataClass: DataClassSchema,
    addedAt: RFC3339TimestampSchema,
  })
  .strict();
export type VersionFloorDTO = z.infer<typeof VersionFloorDTOSchema>;

export const VersionFileDTOSchema = z
  .object({
    path: z.string().min(1),
    mode: z.string().min(1),
    blobHash: SHA256HexSchema,
    sizeBytes: z.number().int().min(0),
    content: z.string().optional(),
  })
  .strict();
export type VersionFileDTO = z.infer<typeof VersionFileDTOSchema>;

export const FixSecurityFindingDTOSchema = z
  .object({
    severity: z.enum(["high", "medium", "low"]),
    rule: z.string().min(1),
    file: z.string().min(1),
    line: z.number().int().min(0),
    detail: z.string().min(1),
  })
  .strict();
export type FixSecurityFindingDTO = z.infer<typeof FixSecurityFindingDTOSchema>;

export const VersionDTOSchema = z
  .object({
    id: SHA256HexSchema,
    kind: VersionKindSchema,
    manifestBlob: SHA256HexSchema,
    effectiveDataClass: DataClassSchema,
    lineage: z.array(VersionLineageDTOSchema),
    floors: z.array(VersionFloorDTOSchema),
    files: z.array(VersionFileDTOSchema).optional(),
    securityFindings: z.array(FixSecurityFindingDTOSchema).optional(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type VersionDTO = z.infer<typeof VersionDTOSchema>;

// ============================================================================
// 4. Change Units & Synchronized Diff Bundle (F-02, F-14, F-40, F-47)
// ============================================================================

export const ChangeUnitKindSchema = z.enum([
  "add",
  "remove",
  "modify",
  "reorder",
  "format",
]);
export type ChangeUnitKind = z.infer<typeof ChangeUnitKindSchema>;

export const ChangeUnitScopeSchema = z.enum(["word", "sentence", "structure"]);
export type ChangeUnitScope = z.infer<typeof ChangeUnitScopeSchema>;

export const ChangeUnitBlockKindSchema = z.enum([
  "frontmatter",
  "section",
  "heading",
  "list_item",
  "paragraph",
  "code_block",
  "table_row",
  "other",
]);
export type ChangeUnitBlockKind = z.infer<typeof ChangeUnitBlockKindSchema>;

export const ChangeUnitLangSchema = z.enum(["en", "ko", "mixed", "unknown"]);
export type ChangeUnitLang = z.infer<typeof ChangeUnitLangSchema>;

export const ChangeUnitDTOSchema = z
  .object({
    seq: z.number().int().min(1),
    file: z.string().min(1),
    kind: ChangeUnitKindSchema,
    scope: ChangeUnitScopeSchema,
    blockKind: ChangeUnitBlockKindSchema.optional(),
    lang: ChangeUnitLangSchema.optional(),
    changedWords: z.number().int().min(0).optional(),
    aRange: z.string(),
    bRange: z.string(),
    aText: z.string().nullable(),
    bText: z.string().nullable(),
    aTextHash: BlobHashOrEmptySchema,
    bTextHash: BlobHashOrEmptySchema,
  })
  .strict();
export type ChangeUnitDTO = z.infer<typeof ChangeUnitDTOSchema>;

export const DiffLineOpSchema = z.enum(["context", "add", "remove"]);
export type DiffLineOp = z.infer<typeof DiffLineOpSchema>;

export const DiffLineDTOSchema = z
  .object({
    op: DiffLineOpSchema,
    text: z.string(),
  })
  .strict();
export type DiffLineDTO = z.infer<typeof DiffLineDTOSchema>;

export const DiffHunkDTOSchema = z
  .object({
    aStart: z.number().int().min(0),
    aLines: z.number().int().min(0),
    bStart: z.number().int().min(0),
    bLines: z.number().int().min(0),
    lines: z.array(DiffLineDTOSchema),
  })
  .strict();
export type DiffHunkDTO = z.infer<typeof DiffHunkDTOSchema>;

export const FileDiffStatusSchema = z.enum([
  "added",
  "removed",
  "modified",
  "unchanged",
]);
export type FileDiffStatus = z.infer<typeof FileDiffStatusSchema>;

export const FileDiffDTOSchema = z
  .object({
    path: z.string().min(1),
    status: FileDiffStatusSchema,
    aBlobHash: BlobHashOrEmptySchema,
    bBlobHash: BlobHashOrEmptySchema,
    aContent: z.string().nullable(),
    bContent: z.string().nullable(),
    hunks: z.array(DiffHunkDTOSchema),
  })
  .strict();
export type FileDiffDTO = z.infer<typeof FileDiffDTOSchema>;

export const TextDiffDTOSchema = z
  .object({
    aRunId: ULIDSchema,
    bRunId: ULIDSchema,
    aText: z.string(),
    bText: z.string(),
    hunks: z.array(DiffHunkDTOSchema),
  })
  .strict();
export type TextDiffDTO = z.infer<typeof TextDiffDTOSchema>;

export const ContextSegmentKindSchema = z.enum([
  "harness_system",
  "author_prompt",
  "skill_body",
  "tool_definitions",
  "harness_reminder",
  "user_input",
  "assistant_history",
  "tool_results",
  "excluded_private",
]);
export type ContextSegmentKind = z.infer<typeof ContextSegmentKindSchema>;

export const ContextSegmentRoleSchema = z.enum([
  "system",
  "user",
  "assistant",
  "tool",
]);
export type ContextSegmentRole = z.infer<typeof ContextSegmentRoleSchema>;

export const ContextSegmentDTOSchema = z
  .object({
    kind: ContextSegmentKindSchema,
    sourcePath: z.string().min(1),
    cached: z.boolean().optional(),
    blockCount: z.number().int().min(0).optional(),
    toolCount: z.number().int().min(0).optional(),
    role: ContextSegmentRoleSchema.optional(),
    skillName: z.string().min(1).optional(),
    bytes: z.number().int().min(0),
    estTokens: z.number().int().min(0),
  })
  .strict();
export type ContextSegmentDTO = z.infer<typeof ContextSegmentDTOSchema>;

export const ContextSegmentDeltaDTOSchema = z
  .object({
    kind: ContextSegmentKindSchema,
    aBytes: z.number().int().min(0),
    bBytes: z.number().int().min(0),
    deltaBytes: z.number().int(),
    aEstTokens: z.number().int().min(0),
    bEstTokens: z.number().int().min(0),
    deltaEstTokens: z.number().int(),
  })
  .strict();
export type ContextSegmentDeltaDTO = z.infer<typeof ContextSegmentDeltaDTOSchema>;

export const ContextTurnDeltaDTOSchema = z
  .object({
    turnSeq: z.number().int().min(1),
    aTokensIn: z.number().int().min(0),
    bTokensIn: z.number().int().min(0),
    deltaTokensIn: z.number().int(),
    aTokensCached: z.number().int().min(0),
    bTokensCached: z.number().int().min(0),
    deltaTokensCached: z.number().int(),
    aTokensOut: z.number().int().min(0),
    bTokensOut: z.number().int().min(0),
    deltaTokensOut: z.number().int(),
    systemPromptChanged: z.boolean(),
    toolsChanged: z.boolean(),
    segmentDeltas: z.array(ContextSegmentDeltaDTOSchema),
  })
  .strict();
export type ContextTurnDeltaDTO = z.infer<typeof ContextTurnDeltaDTOSchema>;

export const VerdictResultSchema = z.enum([
  "A wins",
  "B wins",
  "Tie",
  "Hold",
  "Tie, unstable",
]);
export type VerdictResult = z.infer<typeof VerdictResultSchema>;

export const VerdictDTOSchema = z
  .object({
    caseId: SHA256HexSchema,
    graderId: z.string(),
    kA: z.number().int().min(0),
    nA: z.number().int().min(0),
    kB: z.number().int().min(0),
    nB: z.number().int().min(0),
    envFailures: z.number().int().min(0),
    result: VerdictResultSchema,
    fisherP: z.number().min(0).max(1),
    adoptionAllowed: z.boolean(),
  })
  .strict();
export type VerdictDTO = z.infer<typeof VerdictDTOSchema>;

export const VerdictDeltaDTOSchema = z
  .object({
    verdicts: z.array(VerdictDTOSchema),
    costDeltaUsd: z.number(),
    durationDeltaMs: z.number().int(),
    tokensInDelta: z.number().int(),
    tokensOutDelta: z.number().int(),
    confoundWarnings: z.array(z.string()),
  })
  .strict();
export type VerdictDeltaDTO = z.infer<typeof VerdictDeltaDTOSchema>;

export const SyncedDiffBundleDTOSchema = z
  .object({
    aVersionId: SHA256HexSchema,
    bVersionId: SHA256HexSchema,
    experimentId: ULIDSchema.optional(),
    caseId: SHA256HexSchema.optional(),
    repeat: z.number().int().min(0).optional(),
    fileDiffs: z.array(FileDiffDTOSchema),
    changeUnits: z.array(ChangeUnitDTOSchema),
    replyDiff: TextDiffDTOSchema.nullable().optional(),
    writtenFileDiffs: z.array(FileDiffDTOSchema),
    contextDeltas: z.array(ContextTurnDeltaDTOSchema),
    firstDivergenceStep: z.number().int().min(0),
    verdictDelta: VerdictDeltaDTOSchema.nullable().optional(),
  })
  .strict();
export type SyncedDiffBundleDTO = z.infer<typeof SyncedDiffBundleDTOSchema>;

// ============================================================================
// 5. Visual Decision Timeline & Context Ledger (F-40, F-47)
// ============================================================================

export const TraceStepKindSchema = z.enum([
  "context_loaded",
  "llm_decision",
  "skill_invoked",
  "tool_action",
  "observation",
  "final_answer",
]);
export type TraceStepKind = z.infer<typeof TraceStepKindSchema>;

export const RunStatusSchema = z.enum([
  "passed",
  "failed",
  "env_failed",
  "cancelled",
]);
export type RunStatus = z.infer<typeof RunStatusSchema>;

export const TraceStepDTOSchema = z
  .object({
    stepSeq: z.number().int().min(1),
    turnSeq: z.number().int().min(1),
    kind: TraceStepKindSchema,
    title: z.string().min(1),
    summary: z.string(),
    detailBlob: BlobHashOrEmptySchema,
    promptRef: z.string(),
    durationMs: z.number().int().min(0),
    tokens: z.number().int().min(0),
    isError: z.boolean(),
  })
  .strict();
export type TraceStepDTO = z.infer<typeof TraceStepDTOSchema>;

export const RunTimelineDTOSchema = z
  .object({
    runId: ULIDSchema,
    status: RunStatusSchema,
    steps: z.array(TraceStepDTOSchema),
  })
  .strict();
export type RunTimelineDTO = z.infer<typeof RunTimelineDTOSchema>;

export const ContextCaptureStatusSchema = z.enum(["full", "partial", "unknown"]);
export type ContextCaptureStatus = z.infer<typeof ContextCaptureStatusSchema>;

export const RunContextTurnDTOSchema = z
  .object({
    runId: ULIDSchema,
    turnSeq: z.number().int().min(1),
    systemPromptHash: BlobHashOrEmptySchema,
    toolsHash: BlobHashOrEmptySchema,
    messagesBlob: SHA256HexSchema,
    segments: z.array(ContextSegmentDTOSchema),
    tokensIn: z.number().int().min(0),
    tokensCached: z.number().int().min(0),
    tokensOut: z.number().int().min(0),
    recordedAt: RFC3339TimestampSchema,
  })
  .strict();
export type RunContextTurnDTO = z.infer<typeof RunContextTurnDTOSchema>;

export const RunContextLedgerDTOSchema = z
  .object({
    runId: ULIDSchema,
    contextCaptureStatus: ContextCaptureStatusSchema,
    turns: z.array(RunContextTurnDTOSchema),
  })
  .strict();
export type RunContextLedgerDTO = z.infer<typeof RunContextLedgerDTOSchema>;

export const TimelineAndContextFixtureSchema = z
  .object({
    timeline: RunTimelineDTOSchema,
    context: RunContextLedgerDTOSchema,
  })
  .strict();
export type TimelineAndContextFixture = z.infer<typeof TimelineAndContextFixtureSchema>;

// ============================================================================
// 6. Server-Masked Blind Pairwise Voting (F-13 — ZERO arm/version leakage)
// ============================================================================

export const BlindFileDTOSchema = z
  .object({
    path: z.string().min(1),
    contentType: z.string().min(1),
    sizeBytes: z.number().int().min(0),
    content: z.string(),
  })
  .strict();
export type BlindFileDTO = z.infer<typeof BlindFileDTOSchema>;

export const BlindArmViewDTOSchema = z
  .object({
    reply: z.string(),
    files: z.array(BlindFileDTOSchema),
    timeline: z.array(TraceStepDTOSchema),
  })
  .strict();
export type BlindArmViewDTO = z.infer<typeof BlindArmViewDTOSchema>;

export const BlindPairDTOSchema = z
  .object({
    pairId: ULIDSchema,
    caseId: SHA256HexSchema,
    left: BlindArmViewDTOSchema,
    right: BlindArmViewDTOSchema,
  })
  .strict();
export type BlindPairDTO = z.infer<typeof BlindPairDTOSchema>;

export const BlindVoteRequestDTOSchema = z
  .object({
    pairId: ULIDSchema,
    choice: z.enum(["left", "right", "tie"]),
  })
  .strict();
export type BlindVoteRequestDTO = z.infer<typeof BlindVoteRequestDTOSchema>;

// ============================================================================
// 7. Plugins, Install Guard, Declarative UI Cards & Rule Evidence (F-28..49)
// ============================================================================

export const PluginSignatureDTOSchema = z
  .object({
    algorithm: z.string().min(1),
    publicKeyId: z.string().min(1),
    value: z.string().min(1),
  })
  .strict();
export type PluginSignatureDTO = z.infer<typeof PluginSignatureDTOSchema>;

export const PluginEntrypointDTOSchema = z
  .object({
    command: z.string().min(1),
    args: z.array(z.string()),
    runtimeCheck: z.array(z.string()).optional(),
  })
  .strict();
export type PluginEntrypointDTO = z.infer<typeof PluginEntrypointDTOSchema>;

export const PluginExtensionPointSchema = z.enum([
  "linter",
  "reviewer",
  "formatter",
  "snippet",
  "guidePack",
  "grader",
  "lens",
  "storage",
  "redactor",
  "tutorialPack",
  "theme",
]);
export type PluginExtensionPoint = z.infer<typeof PluginExtensionPointSchema>;

export const PluginEventNameSchema = z.enum([
  "prompt.changed",
  "prompt.saved",
  "experiment.before",
  "run.completed",
  "experiment.completed",
  "analysis.completed",
  "backup.scheduled",
]);
export type PluginEventName = z.infer<typeof PluginEventNameSchema>;

export const PluginNetworkPermissionDTOSchema = z
  .object({
    allowed: z.boolean(),
  })
  .strict();

export const PluginFilesPermissionDTOSchema = z
  .object({
    read: z.array(z.string()),
    write: z.array(z.string()),
  })
  .strict();

export const PluginLLMCallsPermissionDTOSchema = z
  .object({
    allowed: z.boolean(),
    maxUsdPerCall: z.number().min(0),
  })
  .strict();

export const PluginPermissionsDTOSchema = z
  .object({
    network: PluginNetworkPermissionDTOSchema,
    files: PluginFilesPermissionDTOSchema,
    llmCalls: PluginLLMCallsPermissionDTOSchema,
    dataClasses: z.array(DataClassSchema),
    events: z.array(PluginEventNameSchema),
  })
  .strict();
export type PluginPermissionsDTO = z.infer<typeof PluginPermissionsDTOSchema>;

export const PluginRuleManifestDTOSchema = z
  .object({
    id: z.string().min(1),
    title: z.string().min(1),
    defaultSeverity: z.enum(["error", "warning", "info", "hint"]),
    defaultEvidenceLevel: z.literal("guide-only"),
  })
  .strict();
export type PluginRuleManifestDTO = z.infer<typeof PluginRuleManifestDTOSchema>;

export const PluginManifestDTOSchema = z
  .object({
    $schema: z.string().optional(),
    apiVersion: z.literal(1),
    id: z.string().min(1),
    name: z.string().min(1),
    version: z.string().min(1),
    description: z.string(),
    license: z.string().optional(),
    homepage: z.string().optional(),
    publisher: z.string().nullable().optional(),
    signature: PluginSignatureDTOSchema.nullable().optional(),
    entrypoint: PluginEntrypointDTOSchema,
    extensionPoints: z.array(PluginExtensionPointSchema).min(1),
    permissions: PluginPermissionsDTOSchema,
    rules: z.array(PluginRuleManifestDTOSchema).optional(),
  })
  .strict();
export type PluginManifestDTO = z.infer<typeof PluginManifestDTOSchema>;

export const PluginScanVerdictSchema = z.enum(["pass", "warn", "block"]);
export type PluginScanVerdict = z.infer<typeof PluginScanVerdictSchema>;

export const PluginScanFindingSeveritySchema = z.enum(["block", "warn", "info"]);
export type PluginScanFindingSeverity = z.infer<typeof PluginScanFindingSeveritySchema>;

export const PluginScanFindingDTOSchema = z
  .object({
    severity: PluginScanFindingSeveritySchema,
    rule: z.string().min(1),
    file: z.string(),
    line: z.number().int().min(0),
    message: z.string().min(1),
  })
  .strict();
export type PluginScanFindingDTO = z.infer<typeof PluginScanFindingDTOSchema>;

export const PluginScanReportDTOSchema = z
  .object({
    verdict: PluginScanVerdictSchema,
    treeSha256: SHA256HexSchema,
    findings: z.array(PluginScanFindingDTOSchema),
    requestedPermissions: PluginPermissionsDTOSchema,
    manifest: PluginManifestDTOSchema,
  })
  .strict();
export type PluginScanReportDTO = z.infer<typeof PluginScanReportDTOSchema>;

export const UICardKindSchema = z.enum([
  "callout",
  "metric-table",
  "key-value",
  "markdown-sanitized",
]);
export type UICardKind = z.infer<typeof UICardKindSchema>;

export const UICardSeveritySchema = z.enum(["info", "warn", "error", "success"]);
export type UICardSeverity = z.infer<typeof UICardSeveritySchema>;

export const KVEntryDTOSchema = z
  .object({
    key: z.string().min(1),
    value: z.string(),
  })
  .strict();
export type KVEntryDTO = z.infer<typeof KVEntryDTOSchema>;

export const UICardDTOSchema = z
  .object({
    kind: UICardKindSchema,
    title: z.string().min(1),
    severity: UICardSeveritySchema.optional(),
    body: z.string().optional(),
    columns: z.array(z.string()).optional(),
    rows: z.array(z.array(z.string())).optional(),
    entries: z.array(KVEntryDTOSchema).optional(),
  })
  .strict()
  .superRefine((card, ctx) => {
    if (
      (card.kind === "callout" || card.kind === "markdown-sanitized") &&
      card.body === undefined
    ) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        path: ["body"],
        message: `${card.kind} card requires body`,
      });
    }
    if (card.kind === "metric-table") {
      if (card.columns === undefined) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: ["columns"],
          message: "metric-table card requires columns",
        });
      }
      if (card.rows === undefined) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: ["rows"],
          message: "metric-table card requires rows",
        });
      }
    }
    if (card.kind === "key-value" && card.entries === undefined) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        path: ["entries"],
        message: "key-value card requires entries",
      });
    }
  });
export type UICardDTO = z.infer<typeof UICardDTOSchema>;

export const RuleEvidenceLevelSchema = z.enum([
  "guide-only",
  "one-experiment",
  "reproduced",
]);
export type RuleEvidenceLevel = z.infer<typeof RuleEvidenceLevelSchema>;

export const RuleEvidenceDirectionSchema = z.enum([
  "supports",
  "contradicts",
  "withdrawn",
]);
export type RuleEvidenceDirection = z.infer<typeof RuleEvidenceDirectionSchema>;

export const RuleEvidenceLinkDTOSchema = z
  .object({
    id: ULIDSchema,
    pluginId: z.string().min(1),
    pluginVersionRef: z.string().min(1),
    ruleId: z.string().min(1),
    experimentId: ULIDSchema,
    claimId: ULIDSchema.nullable(),
    supportedArm: z.enum(["A", "B"]),
    direction: RuleEvidenceDirectionSchema,
    answeredModels: z.array(z.string().min(1)),
    stale: z.boolean(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type RuleEvidenceLinkDTO = z.infer<typeof RuleEvidenceLinkDTOSchema>;

export const RuleEvidenceSummaryDTOSchema = z
  .object({
    pluginId: z.string().min(1),
    ruleId: z.string().min(1),
    level: RuleEvidenceLevelSchema,
    stale: z.boolean(),
    hasContradictions: z.boolean(),
    links: z.array(RuleEvidenceLinkDTOSchema),
  })
  .strict();
export type RuleEvidenceSummaryDTO = z.infer<typeof RuleEvidenceSummaryDTOSchema>;

// ============================================================================
// 8. LSP Diagnostics & Security-Scanned Candidate Fixes
// ============================================================================

export const LSPPositionDTOSchema = z
  .object({
    line: z.number().int().min(0),
    character: z.number().int().min(0),
  })
  .strict();

export const LSPRangeDTOSchema = z
  .object({
    start: LSPPositionDTOSchema,
    end: LSPPositionDTOSchema,
  })
  .strict();

export const TextEditDTOSchema = z
  .object({
    file: z.string().min(1),
    range: LSPRangeDTOSchema,
    newText: z.string(),
  })
  .strict();
export type TextEditDTO = z.infer<typeof TextEditDTOSchema>;

export const CandidateFixDTOSchema = z
  .object({
    title: z.string().min(1),
    rationale: z.string(),
    edits: z.array(TextEditDTOSchema),
    securityFindings: z.array(FixSecurityFindingDTOSchema).optional(),
  })
  .strict();
export type CandidateFixDTO = z.infer<typeof CandidateFixDTOSchema>;

export const DiagnosticCitationDTOSchema = z
  .object({
    uncited: z.boolean().optional(),
    entryHash: z.string().min(1).optional(),
    layer: z.string().min(1).optional(),
    sourceUrl: z.string().optional(),
    quotedSpan: z.string().optional(),
  })
  .strict();

export const DiagnosticEvidenceDTOSchema = z
  .object({
    level: RuleEvidenceLevelSchema,
    experimentIds: z.array(ULIDSchema),
  })
  .strict();

export const DiagnosticDataDTOSchema = z
  .object({
    citation: DiagnosticCitationDTOSchema.nullable().optional(),
    evidence: DiagnosticEvidenceDTOSchema.optional(),
    candidateFixes: z.array(CandidateFixDTOSchema).optional(),
  })
  .strict();

export const DiagnosticDTOSchema = z
  .object({
    file: z.string().min(1),
    range: LSPRangeDTOSchema,
    severity: z.union([z.literal(1), z.literal(2), z.literal(3), z.literal(4)]),
    code: z.string().min(1),
    source: z.string().min(1),
    message: z.string().min(1),
    data: DiagnosticDataDTOSchema.optional(),
  })
  .strict();
export type DiagnosticDTO = z.infer<typeof DiagnosticDTOSchema>;

// ============================================================================
// 9. Unified WebSocket Event Envelopes (12 Server -> Client, 2 Client -> Server)
// ============================================================================

export const ExperimentStatusSchema = z.enum([
  "draft",
  "ready",
  "running",
  "paused_cost_cap",
  "completed",
  "cancelled",
]);
export type ExperimentStatus = z.infer<typeof ExperimentStatusSchema>;

export const ContextSegmentSummaryDTOSchema = z
  .object({
    kind: ContextSegmentKindSchema,
    bytes: z.number().int().min(0),
    estTokens: z.number().int().min(0),
  })
  .strict();

export const GraderSummaryDTOSchema = z
  .object({
    passed: z.number().int().min(0),
    failed: z.number().int().min(0),
    errored: z.number().int().min(0),
  })
  .strict();

export const BackupPhaseSchema = z.enum([
  "snapshot",
  "archive",
  "encrypt",
  "transfer",
  "verify",
  "completed",
  "failed",
]);
export type BackupPhase = z.infer<typeof BackupPhaseSchema>;

export const SyncPhaseSchema = z.enum([
  "rls_check",
  "redact",
  "push_rows",
  "push_blobs",
  "pull_rows",
  "pull_blobs",
  "completed",
  "failed",
]);
export type SyncPhase = z.infer<typeof SyncPhaseSchema>;

export const WSAuthOkPayloadSchema = z
  .object({
    sessionId: ULIDSchema,
  })
  .strict();

export const WSResyncRequiredPayloadSchema = z
  .object({
    reason: z.string().min(1),
    oldestAvailableSeq: z.number().int().min(0),
    latestSeq: z.number().int().min(0),
  })
  .strict();

export const WSExperimentStatusPayloadSchema = z
  .object({
    experimentId: ULIDSchema,
    status: ExperimentStatusSchema,
    reason: z.string(),
    completedRuns: z.number().int().min(0),
    totalRuns: z.number().int().min(0),
    spentUsd: z.number().min(0),
    costCap: z.number().min(0),
  })
  .strict();

export const WSRunContextTurnPayloadSchema = z
  .object({
    runId: ULIDSchema,
    turnSeq: z.number().int().min(1),
    tokensIn: z.number().int().min(0),
    tokensCached: z.number().int().min(0),
    tokensOut: z.number().int().min(0),
    segmentSummary: z.array(ContextSegmentSummaryDTOSchema),
  })
  .strict();

export const WSRunTimelineStepPayloadSchema = z
  .object({
    runId: ULIDSchema,
    experimentId: ULIDSchema.nullable().optional(),
    step: TraceStepDTOSchema,
  })
  .strict();

export const WSRunCompletedPayloadSchema = z
  .object({
    runId: ULIDSchema,
    status: RunStatusSchema,
    envFailureReason: z.string().optional(),
    costUsd: z.number().min(0),
    graderSummary: GraderSummaryDTOSchema,
  })
  .strict();

export const WSVerdictUpdatedPayloadSchema = z
  .object({
    experimentId: ULIDSchema,
    verdicts: z.array(VerdictDTOSchema),
  })
  .strict();

export const WSPluginProgressPayloadSchema = z
  .object({
    pluginId: z.string().min(1),
    token: z.string().min(1),
    message: z.string(),
    percentage: z.number().min(0).max(100).optional(),
    spentUsd: z.number().min(0).optional(),
  })
  .strict();

export const WSPluginDiagnosticsPayloadSchema = z
  .object({
    projectId: ULIDSchema,
    file: z.string().min(1),
    diagnostics: z.array(DiagnosticDTOSchema),
    uiCards: z.array(UICardDTOSchema),
  })
  .strict();

export const WSSecurityAlertPayloadSchema = z
  .object({
    code: z.string().min(1),
    pluginId: z.string().min(1).optional(),
    message: z.string().min(1),
    auditSeq: z.number().int().min(0),
  })
  .strict();

export const WSBackupProgressPayloadSchema = z
  .object({
    jobId: ULIDSchema,
    phase: BackupPhaseSchema,
    verified: z.boolean().optional(),
    error: z.string().optional(),
  })
  .strict();

export const WSSyncProgressPayloadSchema = z
  .object({
    jobId: ULIDSchema,
    phase: SyncPhaseSchema,
    verified: z.boolean().optional(),
    error: z.string().optional(),
  })
  .strict();

function makeWSEventSchema<TType extends string, TPayload extends z.ZodTypeAny>(
  typeLiteral: TType,
  payloadSchema: TPayload,
) {
  return z
    .object({
      type: z.literal(typeLiteral),
      seq: z.number().int().min(0),
      at: RFC3339TimestampSchema,
      payload: payloadSchema,
    })
    .strict();
}

export const WSAuthOkEventSchema = makeWSEventSchema("auth_ok", WSAuthOkPayloadSchema);
export const WSResyncRequiredEventSchema = makeWSEventSchema(
  "resync_required",
  WSResyncRequiredPayloadSchema,
);
export const WSExperimentStatusEventSchema = makeWSEventSchema(
  "experiment.status",
  WSExperimentStatusPayloadSchema,
);
export const WSRunContextTurnEventSchema = makeWSEventSchema(
  "run.context_turn",
  WSRunContextTurnPayloadSchema,
);
export const WSRunTimelineStepEventSchema = makeWSEventSchema(
  "run.timeline_step",
  WSRunTimelineStepPayloadSchema,
);
export const WSRunCompletedEventSchema = makeWSEventSchema(
  "run.completed",
  WSRunCompletedPayloadSchema,
);
export const WSVerdictUpdatedEventSchema = makeWSEventSchema(
  "verdict.updated",
  WSVerdictUpdatedPayloadSchema,
);
export const WSPluginProgressEventSchema = makeWSEventSchema(
  "plugin.progress",
  WSPluginProgressPayloadSchema,
);
export const WSPluginDiagnosticsEventSchema = makeWSEventSchema(
  "plugin.diagnostics",
  WSPluginDiagnosticsPayloadSchema,
);
export const WSSecurityAlertEventSchema = makeWSEventSchema(
  "security.alert",
  WSSecurityAlertPayloadSchema,
);
export const WSBackupProgressEventSchema = makeWSEventSchema(
  "backup.progress",
  WSBackupProgressPayloadSchema,
);
export const WSSyncProgressEventSchema = makeWSEventSchema(
  "sync.progress",
  WSSyncProgressPayloadSchema,
);

export const WSEventEnvelopeSchema = z.discriminatedUnion("type", [
  WSAuthOkEventSchema,
  WSResyncRequiredEventSchema,
  WSExperimentStatusEventSchema,
  WSRunContextTurnEventSchema,
  WSRunTimelineStepEventSchema,
  WSRunCompletedEventSchema,
  WSVerdictUpdatedEventSchema,
  WSPluginProgressEventSchema,
  WSPluginDiagnosticsEventSchema,
  WSSecurityAlertEventSchema,
  WSBackupProgressEventSchema,
  WSSyncProgressEventSchema,
]);
export type WSEventEnvelope = z.infer<typeof WSEventEnvelopeSchema>;

export const WSClientAuthMessageSchema = z
  .object({
    type: z.literal("auth"),
    ticket: z.string().min(16),
  })
  .strict();

export const WSClientResumeMessageSchema = z
  .object({
    type: z.literal("resume"),
    lastSeq: z.number().int().min(0),
  })
  .strict();

export const WSClientMessageSchema = z.discriminatedUnion("type", [
  WSClientAuthMessageSchema,
  WSClientResumeMessageSchema,
]);
export type WSClientMessage = z.infer<typeof WSClientMessageSchema>;

// ============================================================================
// 10. Auxiliary Workbench REST DTOs (Typed Client)
// ============================================================================

export function makePaginatedSchema<T extends z.ZodTypeAny>(itemSchema: T) {
  return z
    .object({
      items: z.array(itemSchema),
      nextCursor: z.string().nullable().optional(),
    })
    .strict();
}

export const RunnerInfoDTOSchema = z
  .object({
    id: z.string().min(1),
    name: z.string().min(1),
    available: z.boolean(),
    version: z.string(),
    authModes: z.array(z.string()),
    loopbackOnly: z.boolean(),
    endpoint: z.string().optional(),
  })
  .strict();
export type RunnerInfoDTO = z.infer<typeof RunnerInfoDTOSchema>;

export const SecretStatusItemSchema = z
  .object({
    provider: z.string().min(1),
    configured: z.boolean(),
    storage: z.string().optional(),
  })
  .strict();
export type SecretStatusItem = z.infer<typeof SecretStatusItemSchema>;

export const SecretsStatusResponseSchema = z
  .object({
    providers: z.array(SecretStatusItemSchema),
  })
  .strict();
export type SecretsStatusResponse = z.infer<typeof SecretsStatusResponseSchema>;

export const AuditEntryDTOSchema = z
  .object({
    seq: z.number().int().min(0),
    action: z.string(),
    destination: z.string(),
    dataClass: z.string(),
    outcome: z.string(),
    reason: z.string(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type AuditEntryDTO = z.infer<typeof AuditEntryDTOSchema>;

export const CaseDTOSchema = z
  .object({
    id: SHA256HexSchema,
    name: z.string().min(1),
    message: z.string().nullable().optional(),
    scenarioId: SHA256HexSchema.nullable().optional(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type CaseDTO = z.infer<typeof CaseDTOSchema>;

export const ScenarioDTOSchema = z
  .object({
    id: SHA256HexSchema,
    name: z.string().min(1),
    turns: z.array(z.object({ role: z.string(), content: z.string() }).strict()),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type ScenarioDTO = z.infer<typeof ScenarioDTOSchema>;

export const ExperimentSummaryDTOSchema = z
  .object({
    id: ULIDSchema,
    projectId: ULIDSchema,
    name: z.string().min(1),
    aVersionId: SHA256HexSchema,
    bVersionId: SHA256HexSchema,
    status: ExperimentStatusSchema,
    runner: z.string(),
    model: z.string(),
    repeats: z.number().int().min(1),
    spentUsd: z.number().min(0),
    costCap: z.number().min(0),
    completedRuns: z.number().int().min(0),
    totalRuns: z.number().int().min(0),
    criteria: z.string(),
    verdicts: z.array(VerdictDTOSchema),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type ExperimentSummaryDTO = z.infer<typeof ExperimentSummaryDTOSchema>;

export const HistorySearchItemDTOSchema = z
  .object({
    changeUnitSeq: z.number().int().min(1),
    file: z.string(),
    kind: ChangeUnitKindSchema,
    scope: ChangeUnitScopeSchema,
    aText: z.string().nullable(),
    bText: z.string().nullable(),
    experimentId: ULIDSchema.nullable().optional(),
    verdict: VerdictResultSchema.nullable().optional(),
    model: z.string().optional(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type HistorySearchItemDTO = z.infer<typeof HistorySearchItemDTOSchema>;

export const PluginQuickActionDTOSchema = z
  .object({
    id: z.string().min(1),
    label: z.string().min(1),
    description: z.string(),
    method: z.string().min(1),
    inputMode: z.enum([
      "active_files",
      "active_file_text",
      "text_input",
      "active_experiment",
      "none",
    ]),
    primary: z.boolean(),
  })
  .strict();
export type PluginQuickActionDTO = z.infer<typeof PluginQuickActionDTOSchema>;

export const PluginUIContributionDTOSchema = z
  .object({
    sidebarIcon: z.string().min(1),
    sidebarLabel: z.string().min(1),
    category: z.string().min(1),
    summary: z.string(),
    whereUsed: z.array(z.string()),
    quickActions: z.array(PluginQuickActionDTOSchema),
  })
  .strict();
export type PluginUIContributionDTO = z.infer<
  typeof PluginUIContributionDTOSchema
>;

export const InstalledPluginDTOSchema = z
  .object({
    installId: ULIDSchema,
    pluginId: z.string().min(1),
    name: z.string().min(1),
    version: z.string().min(1),
    commitSha: z.string(),
    treeSha256: SHA256HexSchema,
    trustTier: z.enum(["official-signed", "reviewed-local", "untrusted"]),
    status: z.enum(["approved", "disabled", "quarantined", "revoked"]),
    extensionPoints: z.array(PluginExtensionPointSchema),
    permissions: PluginPermissionsDTOSchema,
    rules: z.array(PluginRuleManifestDTOSchema).optional(),
    ui: PluginUIContributionDTOSchema.optional(),
  })
  .strict();
export type InstalledPluginDTO = z.infer<typeof InstalledPluginDTOSchema>;

export const CatalogPluginDTOSchema = z
  .object({
    id: z.string().min(1),
    name: z.string().min(1),
    version: z.string().min(1),
    description: z.string(),
    commitSha: z.string().regex(/^[0-9a-f]{40}$/),
    localPath: z.string().optional(),
    trustTier: z.enum(["official-signed", "reviewed-local"]),
    extensionPoints: z.array(PluginExtensionPointSchema),
    ui: PluginUIContributionDTOSchema.optional(),
  })
  .strict();
export type CatalogPluginDTO = z.infer<typeof CatalogPluginDTOSchema>;

export const ReleaseDTOSchema = z
  .object({
    id: ULIDSchema,
    projectId: ULIDSchema,
    versionId: SHA256HexSchema,
    target: z.enum(["claude-plugin", "codex-skill", "agy-plugin", "github"]),
    tag: z.string(),
    dataClass: DataClassSchema,
    smokePassed: z.boolean(),
    undoCommand: z.string().optional(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type ReleaseDTO = z.infer<typeof ReleaseDTOSchema>;

export const WorkshopStepDTOSchema = z
  .object({
    stepId: z.string().min(1),
    title: z.string().min(1),
    layer: z.enum(["common", "vendor", "model"]),
    targetModel: z.string(),
    instructions: z.string(),
    starterPrompt: z.string(),
    verifiedAnswer: z.string(),
    toolsRequested: z.array(z.string()),
    hints: z.array(z.string()).optional(),
    status: z.enum(["not_started", "passed", "failed"]),
  })
  .strict();
export type WorkshopStepDTO = z.infer<typeof WorkshopStepDTOSchema>;

export const WorkshopDTOSchema = z
  .object({
    workshopId: z.string().min(1),
    name: z.string().min(1),
    commitSha: z.string(),
    layerTags: z.array(z.enum(["common", "vendor", "model"])),
    steps: z.array(WorkshopStepDTOSchema),
  })
  .strict();
export type WorkshopDTO = z.infer<typeof WorkshopDTOSchema>;

// ============================================================================
// 11. Full CamelCase Domain DTOs (Wave B1 — 100% Parity with internal/api/dto.go)
// ============================================================================

export const EnvironmentDTOSchema = z
  .object({
    id: SHA256HexSchema,
    runner: z.string().min(1),
    runnerVersion: z.string(),
    mode: z.string().min(1),
    authMode: z.string().min(1),
    model: z.string().min(1),
    effort: z.string(),
    tools: z.string(),
    settingsHash: BlobHashOrEmptySchema,
    allowListHash: BlobHashOrEmptySchema,
    os: z.string().min(1),
  })
  .strict();
export type EnvironmentDTO = z.infer<typeof EnvironmentDTOSchema>;

export const GuideEntryDTOSchema = z
  .object({
    hash: SHA256HexSchema,
    layer: z.string().min(1),
    sourceUrl: z.string(),
    fetchedAt: RFC3339TimestampSchema,
    quote: z.string(),
    textBlob: SHA256HexSchema,
    text: z.string().optional(),
  })
  .strict();
export type GuideEntryDTO = z.infer<typeof GuideEntryDTOSchema>;

export const GuideSetDTOSchema = z
  .object({
    id: SHA256HexSchema,
    targetModel: z.string().min(1),
    entryHashes: z.array(SHA256HexSchema),
  })
  .strict();
export type GuideSetDTO = z.infer<typeof GuideSetDTOSchema>;

export const GuideComposeResponseDTOSchema = z
  .object({
    guideSet: GuideSetDTOSchema,
    entries: z.array(GuideEntryDTOSchema),
  })
  .strict();
export type GuideComposeResponseDTO = z.infer<typeof GuideComposeResponseDTOSchema>;

export const ReviewFindingDTOSchema = z
  .object({
    reviewId: ULIDSchema,
    seq: z.number().int().min(1),
    file: z.string().optional(),
    range: z.string(),
    severity: z.enum(["error", "warning", "info", "hint"]),
    entryHash: z.string().min(1),
    layer: z.string().optional(),
    sourceUrl: z.string().optional(),
    quotedSpan: z.string().optional(),
    uncited: z.boolean(),
    uncitedReason: z.string().optional(),
    message: z.string(),
    fixVersionId: SHA256HexSchema.nullable(),
    candidateFixes: z.array(CandidateFixDTOSchema).optional(),
    securityFindings: z.array(FixSecurityFindingDTOSchema).optional(),
  })
  .strict();
export type ReviewFindingDTO = z.infer<typeof ReviewFindingDTOSchema>;

export const ReviewDTOSchema = z
  .object({
    id: ULIDSchema,
    projectId: ULIDSchema,
    versionId: SHA256HexSchema,
    guideSetId: SHA256HexSchema,
    model: z.string().min(1),
    effort: z.string(),
    lensVersion: z.string(),
    outputBlob: BlobHashOrEmptySchema,
    costUsd: z.number().min(0),
    createdAt: RFC3339TimestampSchema,
    summary: z.string(),
    cached: z.boolean(),
    effectiveClass: DataClassSchema,
    auditId: z.string().optional(),
    guideSet: GuideSetDTOSchema.optional(),
    findings: z.array(ReviewFindingDTOSchema),
    securityFindings: z.array(FixSecurityFindingDTOSchema),
    uiCards: z.array(UICardDTOSchema).optional(),
  })
  .strict();
export type ReviewDTO = z.infer<typeof ReviewDTOSchema>;

export const LensInputSelectorDTOSchema = z
  .object({
    changeUnitKinds: z.array(z.string()).optional(),
    changeUnitScopes: z.array(z.string()).optional(),
    includeVerdicts: z.boolean().optional(),
    includeCleanedTraces: z.boolean().optional(),
    includeBehaviourEvents: z.boolean().optional(),
    includeEnvFailures: z.boolean().optional(),
    runStatuses: z.array(z.string()).optional(),
    maxRuns: z.number().int().min(0).optional(),
  })
  .strict();
export type LensInputSelectorDTO = z.infer<typeof LensInputSelectorDTOSchema>;

export const LensDefinitionDTOSchema = z
  .object({
    name: z.string().min(1),
    version: z.string().min(1),
    question: z.string().min(1),
    focusKinds: z.array(z.string()),
    inputSelector: LensInputSelectorDTOSchema,
    outputSchema: z.unknown(),
  })
  .strict();
export type LensDefinitionDTO = z.infer<typeof LensDefinitionDTOSchema>;

export const LensRecordDTOSchema = z
  .object({
    name: z.string().min(1),
    version: z.string().min(1),
    definitionBlob: SHA256HexSchema,
  })
  .strict();
export type LensRecordDTO = z.infer<typeof LensRecordDTOSchema>;

export const ClaimStatusSchema = z.enum(["hypothesis", "verified", "refuted"]);
export type ClaimStatus = z.infer<typeof ClaimStatusSchema>;

export const ClaimEventDTOSchema = z
  .object({
    id: ULIDSchema,
    claimId: ULIDSchema,
    status: ClaimStatusSchema,
    followupExperimentId: ULIDSchema.nullable(),
    ruleBlob: BlobHashOrEmptySchema,
    at: RFC3339TimestampSchema,
  })
  .strict();
export type ClaimEventDTO = z.infer<typeof ClaimEventDTOSchema>;

export const ClaimDTOSchema = z
  .object({
    id: ULIDSchema,
    analysisId: ULIDSchema,
    experimentId: ULIDSchema,
    text: z.string().min(1),
    citedRuns: z.array(ULIDSchema),
    status: ClaimStatusSchema,
    followupExperimentId: ULIDSchema.nullable(),
    effectiveClass: DataClassSchema,
    lensId: z.string().optional(),
    model: z.string().optional(),
    latestEvent: ClaimEventDTOSchema.optional(),
    events: z.array(ClaimEventDTOSchema),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type ClaimDTO = z.infer<typeof ClaimDTOSchema>;

export const AnalysisDTOSchema = z
  .object({
    id: ULIDSchema,
    experimentId: ULIDSchema,
    lensId: z.string().min(1),
    lensVersion: z.string().min(1),
    model: z.string().min(1),
    effort: z.string(),
    inputsHash: BlobHashOrEmptySchema,
    outputBlob: BlobHashOrEmptySchema,
    costUsd: z.number().min(0),
    createdAt: RFC3339TimestampSchema,
    summary: z.string(),
    output: z.unknown(),
    claims: z.array(ClaimDTOSchema),
    suggestedEdits: z.array(CandidateFixDTOSchema),
    securityFindings: z.array(FixSecurityFindingDTOSchema),
    uiCards: z.array(UICardDTOSchema).optional(),
    effectiveClass: DataClassSchema,
    redacted: z.boolean(),
    auditId: z.string().optional(),
  })
  .strict();
export type AnalysisDTO = z.infer<typeof AnalysisDTOSchema>;

export const RuleEvidenceRecordDTOSchema = z
  .object({
    id: ULIDSchema,
    pluginId: z.string().min(1),
    pluginVersionRef: z.string().min(1),
    ruleId: z.string().min(1),
    experimentId: ULIDSchema,
    claimId: ULIDSchema.nullable(),
    supportedArm: z.enum(["A", "B"]),
    direction: RuleEvidenceDirectionSchema,
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type RuleEvidenceRecordDTO = z.infer<typeof RuleEvidenceRecordDTOSchema>;

export const ExperimentCaseDTOSchema = z
  .object({
    experimentId: ULIDSchema,
    caseId: SHA256HexSchema,
    isTarget: z.boolean(),
  })
  .strict();
export type ExperimentCaseDTO = z.infer<typeof ExperimentCaseDTOSchema>;

export const ExperimentEventDTOSchema = z
  .object({
    id: ULIDSchema,
    experimentId: ULIDSchema,
    status: ExperimentStatusSchema,
    costCap: z.number().min(0).nullable(),
    reason: z.string(),
    at: RFC3339TimestampSchema,
  })
  .strict();
export type ExperimentEventDTO = z.infer<typeof ExperimentEventDTOSchema>;

export const RunKindSchema = z.enum(["experiment", "exploratory", "tutorial"]);
export type RunKind = z.infer<typeof RunKindSchema>;

const RunSummaryBaseShape = {
  id: ULIDSchema,
  runKind: RunKindSchema,
  experimentId: ULIDSchema.nullable(),
  projectId: ULIDSchema.nullable(),
  versionId: SHA256HexSchema.nullable(),
  environmentId: SHA256HexSchema.nullable(),
  caseId: SHA256HexSchema.nullable(),
  scenarioId: SHA256HexSchema.nullable(),
  arm: z.enum(["A", "B"]).nullable(),
  repeat: z.number().int().min(0),
  slot: z.number().int().min(0),
  order: z.number().int().min(0),
  status: RunStatusSchema,
  envFailureReason: z.string(),
  contextCaptureStatus: ContextCaptureStatusSchema,
  systemPromptHash: BlobHashOrEmptySchema,
  toolsHash: BlobHashOrEmptySchema,
  answeredModels: z.array(z.string()),
  costUsd: z.number().min(0),
  costSource: z.string(),
  tokensIn: z.number().int().min(0),
  tokensOut: z.number().int().min(0),
  durationMs: z.number().int().min(0),
  startedAt: RFC3339TimestampSchema,
};

export const RunSummaryDTOSchema = z.object(RunSummaryBaseShape).strict();
export type RunSummaryDTO = z.infer<typeof RunSummaryDTOSchema>;

export const ExperimentDetailDTOSchema = z
  .object({
    experiment: ExperimentSummaryDTOSchema,
    effectiveClass: DataClassSchema,
    envFailures: z.number().int().min(0),
    cases: z.array(ExperimentCaseDTOSchema),
    events: z.array(ExperimentEventDTOSchema),
    runs: z.array(RunSummaryDTOSchema),
    verdicts: z.array(VerdictDTOSchema),
    confoundWarnings: z.array(z.string()),
  })
  .strict();
export type ExperimentDetailDTO = z.infer<typeof ExperimentDetailDTOSchema>;

export const GraderResultDTOSchema = z
  .object({
    graderId: z.string().min(1),
    result: z.enum(["pass", "fail", "error"]),
    reason: z.string(),
    judgeModel: z.string().optional(),
    judgeEffort: z.string().optional(),
  })
  .strict();
export type GraderResultDTO = z.infer<typeof GraderResultDTOSchema>;

export const BehaviourEventDTOSchema = z
  .object({
    seq: z.number().int().min(0),
    kind: z.string().min(1),
    subject: z.string(),
    detailHash: BlobHashOrEmptySchema,
    isError: z.boolean(),
  })
  .strict();
export type BehaviourEventDTO = z.infer<typeof BehaviourEventDTOSchema>;

export const RunArtifactDTOSchema = z
  .object({
    kind: z.string().min(1),
    path: z.string(),
    blob: SHA256HexSchema,
    sizeBytes: z.number().int().min(0),
    contentType: z.string(),
  })
  .strict();
export type RunArtifactDTO = z.infer<typeof RunArtifactDTOSchema>;

export const RunDetailDTOSchema = z
  .object({
    ...RunSummaryBaseShape,
    graderResults: z.array(GraderResultDTOSchema),
    behaviourEvents: z.array(BehaviourEventDTOSchema),
    artifacts: z.array(RunArtifactDTOSchema),
  })
  .strict();
export type RunDetailDTO = z.infer<typeof RunDetailDTOSchema>;

export const AlignedStepPairDTOSchema = z
  .object({
    index: z.number().int().min(0),
    turnSeq: z.number().int().min(0),
    armA: TraceStepDTOSchema.nullable().optional(),
    armB: TraceStepDTOSchema.nullable().optional(),
    matches: z.boolean(),
    isDivergence: z.boolean(),
    reason: z.string().optional(),
  })
  .strict();
export type AlignedStepPairDTO = z.infer<typeof AlignedStepPairDTOSchema>;

export const DivergenceReportDTOSchema = z
  .object({
    armARunId: ULIDSchema,
    armBRunId: ULIDSchema,
    hasDivergence: z.boolean(),
    firstDivergenceTurn: z.number().int().min(0),
    firstDivergenceStep: z.number().int().min(0),
    armAAction: z.string(),
    armBAction: z.string(),
    linkedChangeUnitSeqs: z.array(z.number().int().min(1)),
    alignedSteps: z.array(AlignedStepPairDTOSchema),
  })
  .strict();
export type DivergenceReportDTO = z.infer<typeof DivergenceReportDTOSchema>;

export const EstimateResultDTOSchema = z
  .object({
    totalRuns: z.number().int().min(0),
    perRunEstimateUsd: z.number().min(0),
    perPairEstimateUsd: z.number().min(0),
    totalEstimateUsd: z.number().min(0),
    estimateSource: z.string(),
    historicalSampleCount: z.number().int().min(0),
    environment: EnvironmentDTOSchema,
    authModeConfound: z.boolean(),
    authModeConfoundWarning: z.string().optional(),
    recommendedRepeats: z.number().int().min(1),
    powerAtRequestedRepeats: z.number().min(0).max(1),
  })
  .strict();
export type EstimateResultDTO = z.infer<typeof EstimateResultDTOSchema>;

export const PlaygroundRunResponseDTOSchema = z
  .object({
    ok: z.boolean(),
    runId: ULIDSchema,
    runKind: RunKindSchema,
    status: RunStatusSchema,
    envFailureReason: z.string(),
    finalReply: z.string(),
    costUsd: z.number().min(0),
    tokensIn: z.number().int().min(0),
    tokensOut: z.number().int().min(0),
    durationMs: z.number().int().min(0),
    contextCaptureStatus: ContextCaptureStatusSchema,
    steps: z.array(TraceStepDTOSchema),
  })
  .strict();
export type PlaygroundRunResponseDTO = z.infer<typeof PlaygroundRunResponseDTOSchema>;

export const StructuralDiagnosticDTOSchema = z
  .object({
    file: z.string(),
    line: z.number().int().min(0),
    severity: z.string(),
    code: z.string(),
    message: z.string(),
  })
  .strict();
export type StructuralDiagnosticDTO = z.infer<typeof StructuralDiagnosticDTOSchema>;

export const ImportVersionResponseDTOSchema = z
  .object({
    version: VersionDTOSchema,
    diagnostics: z.array(StructuralDiagnosticDTOSchema),
    excludedPaths: z.array(z.string()),
  })
  .strict();
export type ImportVersionResponseDTO = z.infer<typeof ImportVersionResponseDTOSchema>;

export const PromptChangedResponseDTOSchema = z
  .object({
    ok: z.boolean(),
    projectId: ULIDSchema,
    file: z.string(),
    diagnostics: z.array(DiagnosticDTOSchema),
    uiCards: z.array(UICardDTOSchema),
  })
  .strict();
export type PromptChangedResponseDTO = z.infer<typeof PromptChangedResponseDTOSchema>;

export const ReleaseRecordDTOSchema = z
  .object({
    id: ULIDSchema,
    projectId: ULIDSchema,
    versionId: SHA256HexSchema,
    targetFormat: z.string(),
    repoUrl: z.string(),
    gitRef: z.string(),
    commitSha: z.string(),
    provenanceBlob: BlobHashOrEmptySchema,
    publishedAt: RFC3339TimestampSchema,
  })
  .strict();
export type ReleaseRecordDTO = z.infer<typeof ReleaseRecordDTOSchema>;

export const DeploymentSmokeTestDTOSchema = z
  .object({
    id: ULIDSchema,
    releaseId: ULIDSchema,
    clientName: z.string(),
    clientVersion: z.string(),
    priorState: z.string(),
    undoCommand: z.string(),
    status: z.string(),
    logBlob: BlobHashOrEmptySchema,
    testedAt: RFC3339TimestampSchema,
  })
  .strict();
export type DeploymentSmokeTestDTO = z.infer<typeof DeploymentSmokeTestDTOSchema>;

export const LiveClientStatusDTOSchema = z
  .object({
    clientName: z.string(),
    clientVersion: z.string(),
    targetFormat: z.string(),
    targetDir: z.string(),
    installed: z.boolean(),
    installedName: z.string().optional(),
    installedVersion: z.string().optional(),
    installedDigest: z.string().optional(),
    files: z.array(z.string()),
    readOnly: z.boolean(),
  })
  .strict();
export type LiveClientStatusDTO = z.infer<typeof LiveClientStatusDTOSchema>;

export const LiveClientPlanDTOSchema = z
  .object({
    clientName: z.string().min(1),
    targetFormat: z.string().min(1),
    targetDir: z.string().min(1),
    priorState: z.string(),
    installCommand: z.string().min(1),
    undoCommand: z.string().min(1),
    backupDir: z.string().optional(),
  })
  .strict();
export type LiveClientPlanDTO = z.infer<typeof LiveClientPlanDTOSchema>;

export const PackageReportDTOSchema = z
  .object({
    versionId: SHA256HexSchema,
    targetFormat: z.string(),
    skillName: z.string(),
    semVer: z.string(),
    outDir: z.string(),
    isRemotePath: z.boolean(),
    remoteReason: z.string(),
    effectiveClass: DataClassSchema,
    redacted: z.boolean(),
    auditId: z.string(),
    packageDigest: z.string(),
    files: z.array(
      z
        .object({
          path: z.string(),
          mode: z.string(),
          sha256: z.string(),
          size: z.number().int().min(0),
        })
        .strict(),
    ),
    validation: z
      .object({
        valid: z.boolean(),
        targetFormat: z.string(),
        validator: z.string(),
        usedCli: z.boolean(),
        issues: z
          .array(
            z
              .object({
                code: z.string(),
                path: z.string().optional(),
                severity: z.string(),
                message: z.string(),
              })
              .strict(),
          )
          .nullable(),
      })
      .strict(),
  })
  .strict();
export type PackageReportDTO = z.infer<typeof PackageReportDTOSchema>;

export const TutorialProgressDTOSchema = z
  .object({
    id: ULIDSchema,
    workshopId: z.string().min(1),
    stepId: z.string(),
    versionId: z.string(),
    runId: z.string(),
    status: z.string(),
    recordedAt: RFC3339TimestampSchema,
  })
  .strict();
export type TutorialProgressDTO = z.infer<typeof TutorialProgressDTOSchema>;

export const CaseCheckResultDTOSchema = z
  .object({
    caseId: z.string(),
    runId: z.string(),
    runKind: z.string(),
    status: z.string(),
    passed: z.boolean(),
    finalReply: z.string(),
    graderResults: z.array(GraderResultDTOSchema),
    costUsd: z.number().min(0),
    feedback: z.array(z.string()),
  })
  .strict();
export type CaseCheckResultDTO = z.infer<typeof CaseCheckResultDTOSchema>;

export const StepCheckResultDTOSchema = z
  .object({
    workshopId: z.string(),
    stepId: z.string(),
    versionId: z.string(),
    status: z.string(),
    passed: z.boolean(),
    progress: TutorialProgressDTOSchema,
    diagnostics: z.array(StructuralDiagnosticDTOSchema),
    caseResults: z.array(CaseCheckResultDTOSchema),
    feedback: z.array(z.string()),
    totalCostUsd: z.number().min(0),
    answerDiff: z.unknown().optional(),
  })
  .strict();
export type StepCheckResultDTO = z.infer<typeof StepCheckResultDTOSchema>;

export const BackupManifestDTOSchema = z
  .object({
    version: z.number().int().min(1),
    createdAt: RFC3339TimestampSchema,
    incremental: z.boolean(),
    tableCounts: z.record(z.number().int().min(0)),
    blobHashes: z.array(SHA256HexSchema),
    includedBlobHashes: z.array(SHA256HexSchema),
    skippedBlobHashes: z.array(SHA256HexSchema),
    maxDataClass: DataClassSchema,
  })
  .strict();
export type BackupManifestDTO = z.infer<typeof BackupManifestDTOSchema>;

export const BackupSummaryDTOSchema = z
  .object({
    backupId: ULIDSchema,
    archivePath: z.string().optional(),
    archiveSha256: SHA256HexSchema,
    archiveSizeBytes: z.number().int().min(0),
    manifest: BackupManifestDTOSchema,
    manifestHash: SHA256HexSchema,
    destKind: z.string().min(1),
    isRemote: z.boolean(),
    remoteReason: z.string(),
    createdNewIdentity: z.boolean(),
    createdNewKey: z.boolean(),
    recipientPublicKey: z.string(),
    storageRemoteRef: z.string().optional(),
    driveFileId: z.string().optional(),
    auditId: z.string().optional(),
    verified: z.boolean(),
  })
  .strict();
export type BackupSummaryDTO = z.infer<typeof BackupSummaryDTOSchema>;

export const BackupRunResponseDTOSchema = z
  .object({
    ok: z.boolean(),
    jobId: ULIDSchema,
    summary: BackupSummaryDTOSchema,
    recoveryCodeOnce: z.string().optional(),
  })
  .strict();
export type BackupRunResponseDTO = z.infer<typeof BackupRunResponseDTOSchema>;

export const BackupConfigDTOSchema = z
  .object({
    targetPath: z.string(),
    useDrive: z.boolean(),
    driveFolderId: z.string().optional(),
    intervalMinutes: z.number().int().min(0),
    remoteActive: z.boolean(),
  })
  .strict();
export type BackupConfigDTO = z.infer<typeof BackupConfigDTOSchema>;

export const VerifyReportDTOSchema = z
  .object({
    verified: z.boolean(),
    archivePath: z.string(),
    manifest: BackupManifestDTOSchema,
    manifestHash: SHA256HexSchema,
    tableCounts: z.record(z.number().int().min(0)),
    blobsVerified: z.number().int().min(0),
    baseBlobsVerified: z.number().int().min(0),
    skippedBlobsUnchecked: z.number().int().min(0),
    totalBytesRead: z.number().int().min(0),
    integrityCheckOk: z.boolean(),
  })
  .strict();
export type VerifyReportDTO = z.infer<typeof VerifyReportDTOSchema>;

export const RestoreResultDTOSchema = z
  .object({
    restored: z.boolean(),
    targetDataDir: z.string(),
    dbPath: z.string(),
    blobsDir: z.string(),
    archivePath: z.string(),
    manifest: BackupManifestDTOSchema,
    manifestHash: SHA256HexSchema,
    tableCounts: z.record(z.number().int().min(0)),
    blobsRestored: z.number().int().min(0),
    baseBlobsCopied: z.number().int().min(0),
    totalBytesRead: z.number().int().min(0),
    integrityCheckOk: z.boolean(),
  })
  .strict();
export type RestoreResultDTO = z.infer<typeof RestoreResultDTOSchema>;

export const SyncConfigDTOSchema = z
  .object({
    s3Endpoint: z.string(),
    s3Bucket: z.string(),
    s3Region: z.string().optional(),
  })
  .strict();
export type SyncConfigDTO = z.infer<typeof SyncConfigDTOSchema>;

export const SyncReportDTOSchema = z
  .object({
    rlsVerified: z.boolean(),
    tablesChecked: z.number().int().min(0),
    rowsPushed: z.number().int().min(0),
    blobsPushed: z.number().int().min(0),
    redactedRowsPushed: z.number().int().min(0),
    redactedBlobsPushed: z.number().int().min(0),
    rowsPulled: z.number().int().min(0),
    blobsPulled: z.number().int().min(0),
    skippedLocalOnly: z.number().int().min(0),
    skippedRedactedPull: z.number().int().min(0),
    pushedByTable: z.record(z.number().int().min(0)),
    pulledByTable: z.record(z.number().int().min(0)),
  })
  .strict();
export type SyncReportDTO = z.infer<typeof SyncReportDTOSchema>;

// ============================================================================
// 12. Composite Golden Fixture Schemas (api/schema/fixtures/*.json)
// ============================================================================

export const ProjectsVersionsFixtureSchema = z
  .object({
    projects: makePaginatedSchema(ProjectDTOSchema),
    versions: makePaginatedSchema(VersionDTOSchema),
    versionDetail: VersionDTOSchema,
    cases: makePaginatedSchema(CaseDTOSchema),
    scenarios: makePaginatedSchema(ScenarioDTOSchema),
    experiments: makePaginatedSchema(ExperimentSummaryDTOSchema),
    experimentDetail: ExperimentDetailDTOSchema,
    runDetail: RunDetailDTOSchema,
    historySearch: makePaginatedSchema(HistorySearchItemDTOSchema),
  })
  .strict();
export type ProjectsVersionsFixture = z.infer<typeof ProjectsVersionsFixtureSchema>;

export const ReviewAndClaimsFixtureSchema = z
  .object({
    guides: makePaginatedSchema(GuideEntryDTOSchema),
    guideSet: GuideSetDTOSchema,
    review: ReviewDTOSchema,
    claims: makePaginatedSchema(ClaimDTOSchema),
    claimEvent: ClaimEventDTOSchema,
    analysis: AnalysisDTOSchema,
  })
  .strict();
export type ReviewAndClaimsFixture = z.infer<typeof ReviewAndClaimsFixtureSchema>;

export const SystemAndPluginsFixtureSchema = z
  .object({
    wsTicket: WSTicketResponseSchema,
    runners: makePaginatedSchema(RunnerInfoDTOSchema),
    secretsStatus: SecretsStatusResponseSchema,
    audit: makePaginatedSchema(AuditEntryDTOSchema),
    environments: makePaginatedSchema(EnvironmentDTOSchema),
    installedPlugins: makePaginatedSchema(InstalledPluginDTOSchema),
    catalogPlugins: makePaginatedSchema(CatalogPluginDTOSchema),
    releases: makePaginatedSchema(ReleaseDTOSchema),
    workshops: makePaginatedSchema(WorkshopDTOSchema),
    liveClientPlan: LiveClientPlanDTOSchema,
    backupRun: BackupRunResponseDTOSchema,
  })
  .strict();

// ============================================================================
// 13. Workbench Extensions: AI Agent Connection Center, Optimize, Quick A/B, Playbook
// ============================================================================

export const RecommendedModelDTOSchema = z
  .object({
    id: z.string().min(1),
    label: z.string().min(1),
    tier: z.string(),
    recommended: z.boolean(),
  })
  .strict();
export type RecommendedModelDTO = z.infer<typeof RecommendedModelDTOSchema>;

export const RunnerDetailDTOSchema = z
  .object({
    id: z.string().min(1),
    name: z.string().min(1),
    priority: z.number().int(),
    available: z.boolean(),
    version: z.string(),
    resolvedPath: z.string(),
    authReady: z.boolean(),
    authHint: z.string(),
    authModes: z.array(z.string()),
    defaultModel: z.string(),
    recommendedModels: z.array(RecommendedModelDTOSchema),
    supportsHarness: z.boolean(),
    supportsControlled: z.boolean(),
    loopbackOnly: z.boolean(),
    customBinaryPath: z.string(),
    description: z.string(),
  })
  .strict();
export type RunnerDetailDTO = z.infer<typeof RunnerDetailDTOSchema>;

export const RunnerDetailsListResponseSchema = z
  .object({
    items: z.array(RunnerDetailDTOSchema),
  })
  .strict();
export type RunnerDetailsListResponse = z.infer<
  typeof RunnerDetailsListResponseSchema
>;

export const RunnerConfigDTOSchema = z
  .object({
    defaultRunner: z.string(),
    defaultModel: z.string(),
    defaultEffort: z.string(),
    binaryOverrides: z.record(z.string()),
  })
  .strict();
export type RunnerConfigDTO = z.infer<typeof RunnerConfigDTOSchema>;

export const RunnerTestResultDTOSchema = z
  .object({
    ok: z.boolean(),
    runner: z.string(),
    model: z.string(),
    answeredModel: z.string(),
    version: z.string(),
    latencyMs: z.number(),
    replyPreview: z.string(),
    error: z.string().optional(),
    remediation: z.string().optional(),
  })
  .strict();
export type RunnerTestResultDTO = z.infer<typeof RunnerTestResultDTOSchema>;

export const OptimizeVersionResponseDTOSchema = z
  .object({
    summary: z.string(),
    rationale: z.string(),
    targetFile: z.string(),
    originalContent: z.string(),
    proposedContent: z.string(),
    expectedImprovements: z.array(z.string()),
    evidenceUsed: z.array(z.string()),
    diffLines: z.array(DiffLineDTOSchema),
    securityFindings: z.array(FixSecurityFindingDTOSchema),
    runner: z.string(),
    model: z.string(),
    latencyMs: z.number(),
  })
  .strict();
export type OptimizeVersionResponseDTO = z.infer<
  typeof OptimizeVersionResponseDTOSchema
>;

export const QuickCompareResponseDTOSchema = z
  .object({
    caseId: z.string().min(1),
    experimentId: ULIDSchema,
    status: z.string(),
    repeats: z.number().int(),
    runner: z.string(),
    model: z.string(),
  })
  .strict();
export type QuickCompareResponseDTO = z.infer<
  typeof QuickCompareResponseDTOSchema
>;

export const PlaybookNoteCategorySchema = z.enum([
  "insight",
  "pitfall",
  "rule",
  "todo",
]);
export type PlaybookNoteCategory = z.infer<typeof PlaybookNoteCategorySchema>;

export const PlaybookNoteDTOSchema = z
  .object({
    id: ULIDSchema,
    projectId: ULIDSchema,
    versionId: z.string().optional(),
    experimentId: z.string().optional(),
    runId: z.string().optional(),
    category: PlaybookNoteCategorySchema,
    title: z.string().min(1),
    body: z.string().min(1),
    tags: z.array(z.string()),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type PlaybookNoteDTO = z.infer<typeof PlaybookNoteDTOSchema>;

export const PlaybookVersionSummaryDTOSchema = z
  .object({
    id: SHA256HexSchema,
    label: z.string(),
    parentVersionId: SHA256HexSchema.nullable(),
    originKind: z.string(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type PlaybookVersionSummaryDTO = z.infer<
  typeof PlaybookVersionSummaryDTOSchema
>;

export const PlaybookExperimentSummaryDTOSchema = z
  .object({
    id: ULIDSchema,
    name: z.string(),
    status: z.string(),
    aVersionId: SHA256HexSchema,
    bVersionId: SHA256HexSchema,
    runner: z.string(),
    model: z.string(),
    armAPassRate: z.number(),
    armBPassRate: z.number(),
    armARuns: z.number().int(),
    armBRuns: z.number().int(),
    createdAt: RFC3339TimestampSchema,
  })
  .strict();
export type PlaybookExperimentSummaryDTO = z.infer<
  typeof PlaybookExperimentSummaryDTOSchema
>;

export const ProjectPlaybookDTOSchema = z
  .object({
    projectId: ULIDSchema,
    notes: z.array(PlaybookNoteDTOSchema),
    claims: z.array(ClaimDTOSchema),
    guides: z.array(GuideEntryDTOSchema),
    versions: z.array(PlaybookVersionSummaryDTOSchema),
    experiments: z.array(PlaybookExperimentSummaryDTOSchema),
  })
  .strict();
export type ProjectPlaybookDTO = z.infer<typeof ProjectPlaybookDTOSchema>;

// ============================================================================
// 14. Pluggable Theme System DTOs (F-50)
// ============================================================================

export const ThemePackDTOSchema = z
  .object({
    id: z.string().min(1),
    source: z.enum(["builtin", "plugin"]),
    pluginInstallId: z.string().nullable(),
    pluginId: z.string().nullable(),
    name: z.string().min(1),
    description: z.string(),
    author: z.string(),
    version: z.string(),
    appearance: z.enum(["both", "light", "dark"]),
    previewSwatches: z.array(z.string()),
    lightTokens: z.record(z.string(), z.string()),
    darkTokens: z.record(z.string(), z.string()),
  })
  .strict();
export type ThemePackDTO = z.infer<typeof ThemePackDTOSchema>;

export const ThemeListResponseDTOSchema = z
  .object({
    activeThemeId: z.string().min(1),
    themes: z.array(ThemePackDTOSchema),
    warnings: z.array(z.string()),
  })
  .strict();
export type ThemeListResponseDTO = z.infer<typeof ThemeListResponseDTOSchema>;

export const ActiveThemeConfigDTOSchema = z
  .object({
    activeThemeId: z.string().min(1),
    updatedAt: z.string(),
    theme: ThemePackDTOSchema.optional(),
  })
  .strict();
export type ActiveThemeConfigDTO = z.infer<typeof ActiveThemeConfigDTOSchema>;

// ============================================================================
// 15. Structural Placement & Positional Impact Debugger DTOs (F-51)
// ============================================================================

export const BlockRoleSchema = z.enum([
  "header_role",
  "constraints",
  "examples",
  "context",
  "output_contract",
  "safety_rules",
  "unclassified",
]);
export type BlockRole = z.infer<typeof BlockRoleSchema>;

export const PlacementPositionSchema = z.enum([
  "top",
  "middle",
  "bottom",
  "inline",
]);
export type PlacementPosition = z.infer<typeof PlacementPositionSchema>;

export const PromptBlockDTOSchema = z
  .object({
    blockId: z.string().min(1),
    file: z.string(),
    index: z.number().int().min(0),
    blockKind: z.enum(["frontmatter", "section", "paragraph", "code_block"]),
    role: BlockRoleSchema,
    roleConfidence: z.number(),
    startLine: z.number().int().min(1),
    endLine: z.number().int().min(1),
    tokenEstimate: z.number().int().min(0),
    startOffsetRatio: z.number(),
    endOffsetRatio: z.number(),
    zone: z.enum(["primacy", "middle", "recency"]),
    normHash: z.string().min(1),
    heading: z.string().optional(),
    text: z.string(),
    movable: z.boolean(),
  })
  .strict();
export type PromptBlockDTO = z.infer<typeof PromptBlockDTOSchema>;

export const PromptASTDTOSchema = z
  .object({
    file: z.string(),
    totalLines: z.number().int().min(0),
    totalTokens: z.number().int().min(0),
    frontmatter: z.string().optional(),
    blocks: z.array(PromptBlockDTOSchema),
  })
  .strict();
export type PromptASTDTO = z.infer<typeof PromptASTDTOSchema>;

export const PlacementVariantDTOSchema = z
  .object({
    position: PlacementPositionSchema,
    zone: z.enum(["primacy", "middle", "recency"]),
    tokenOffsetRatio: z.number(),
    targetIndex: z.number().int().min(0),
    content: z.string(),
    zeroLexicalDrift: z.boolean(),
    substantiveChanges: z.number().int().min(0),
    reorderUnits: z.number().int().min(0),
  })
  .strict();
export type PlacementVariantDTO = z.infer<typeof PlacementVariantDTOSchema>;

export const PreviewPlacementVariantsResponseDTOSchema = z
  .object({
    ast: PromptASTDTOSchema,
    targetBlock: PromptBlockDTOSchema,
    variants: z.array(PlacementVariantDTOSchema),
  })
  .strict();
export type PreviewPlacementVariantsResponseDTO = z.infer<
  typeof PreviewPlacementVariantsResponseDTOSchema
>;

export const PlacementArmMetricsDTOSchema = z
  .object({
    position: PlacementPositionSchema,
    experimentId: z.string().optional(),
    versionId: z.string().optional(),
    tokenOffsetRatio: z.number(),
    zone: z.string(),
    runsCompleted: z.number().int().min(0),
    runsPassed: z.number().int().min(0),
    passRate: z.number(),
    ciLow: z.number(),
    ciHigh: z.number(),
    avgLatencyMs: z.number(),
    avgTokensIn: z.number().int().min(0),
    firstDivergenceStep: z.number().int().nullable().optional(),
  })
  .strict();
export type PlacementArmMetricsDTO = z.infer<
  typeof PlacementArmMetricsDTOSchema
>;

export const PlacementHeatmapCellDTOSchema = z
  .object({
    position: PlacementPositionSchema,
    offsetDecile: z.number().int().min(0).max(9),
    graderId: z.string().min(1),
    adherenceRate: z.number(),
  })
  .strict();
export type PlacementHeatmapCellDTO = z.infer<
  typeof PlacementHeatmapCellDTOSchema
>;

export const PlacementImpactReportDTOSchema = z
  .object({
    sweepId: z.string().min(1),
    projectId: z.string().min(1),
    baseVersionId: z.string().min(1),
    filePath: z.string(),
    targetBlockId: z.string().min(1),
    targetRole: BlockRoleSchema,
    targetExcerpt: z.string(),
    arms: z.array(PlacementArmMetricsDTOSchema),
    positionSensitivityScore: z.number(),
    lostInTheMiddleDelta: z.number(),
    positionSensitive: z.boolean(),
    recommendedPosition: PlacementPositionSchema,
    heatmapCells: z.array(PlacementHeatmapCellDTOSchema),
  })
  .strict();
export type PlacementImpactReportDTO = z.infer<
  typeof PlacementImpactReportDTOSchema
>;

export const PlacementSweepDTOSchema = z
  .object({
    sweepId: z.string().min(1),
    projectId: z.string().min(1),
    baseVersionId: z.string().min(1),
    filePath: z.string(),
    targetBlockId: z.string().min(1),
    targetRole: BlockRoleSchema,
    status: z.string().min(1),
    executionMode: z.string().min(1),
    variantVersions: z.record(z.string(), z.string()),
    report: PlacementImpactReportDTOSchema,
    createdAt: z.string(),
  })
  .strict();
export type PlacementSweepDTO = z.infer<typeof PlacementSweepDTOSchema>;

export const PlacementSweepListResponseDTOSchema = z
  .object({
    items: z.array(PlacementSweepDTOSchema),
  })
  .strict();
export type PlacementSweepListResponseDTO = z.infer<
  typeof PlacementSweepListResponseDTOSchema
>;

// ============================================================================
// 16. Privacy Config & Opt-In Contributions DTOs (F-53, F-54)
// ============================================================================

export const PrivacyConfigDTOSchema = z
  .object({
    optInContributionEnabled: z.boolean(),
    communityFeedEnabled: z.boolean(),
    hideSponsorshipLinks: z.boolean(),
    sponsorshipUrl: z.string().url(),
    updatedAt: z.string(),
  })
  .strict();
export type PrivacyConfigDTO = z.infer<typeof PrivacyConfigDTOSchema>;

export const ContributionSourceKindSchema = z.enum([
  "experiment",
  "placement_sweep",
  "feedback",
  "rule_evidence",
]);
export type ContributionSourceKind = z.infer<
  typeof ContributionSourceKindSchema
>;

export const ContributionPreviewDTOSchema = z
  .object({
    sourceKind: ContributionSourceKindSchema,
    sourceId: z.string().min(1),
    dataClass: z.enum(["shareable", "redacted"]),
    redacted: z.boolean(),
    redactorVersion: z.string().optional(),
    payloadJson: z.string(),
    payloadSha256: SHA256HexSchema,
    byteSize: z.number().int().min(0),
    secretScanPassed: z.boolean(),
  })
  .strict();
export type ContributionPreviewDTO = z.infer<
  typeof ContributionPreviewDTOSchema
>;

export const ContributionReceiptDTOSchema = z
  .object({
    id: z.string().min(1),
    sourceKind: ContributionSourceKindSchema,
    sourceId: z.string().min(1),
    dataClass: DataClassSchema,
    redactorVersion: z.string(),
    payloadSha256: SHA256HexSchema,
    consentConfirmedAt: z.string(),
    destination: z.string().min(1),
    remoteReceiptId: z.string(),
    summaryJson: z.string(),
    createdAt: z.string(),
  })
  .strict();
export type ContributionReceiptDTO = z.infer<
  typeof ContributionReceiptDTOSchema
>;

export const ContributionReceiptListResponseDTOSchema = z
  .object({
    items: z.array(ContributionReceiptDTOSchema),
  })
  .strict();
export type ContributionReceiptListResponseDTO = z.infer<
  typeof ContributionReceiptListResponseDTOSchema
>;

// ============================================================================
// 17. AI Client Academy Hub DTOs (F-57)
// ============================================================================

export const AcademyProviderTrackSchema = z.enum([
  "anthropic",
  "openai",
  "google",
]);
export type AcademyProviderTrack = z.infer<typeof AcademyProviderTrackSchema>;

export const AcademyAssertionDTOSchema = z
  .object({
    id: z.string().min(1),
    kind: z.enum([
      "must_contain",
      "must_not_contain",
      "must_match_regex",
      "max_tokens",
      "min_sections",
    ]),
    pattern: z.string().optional(),
    maxValue: z.number().int().optional(),
    description: z.string(),
  })
  .strict();
export type AcademyAssertionDTO = z.infer<typeof AcademyAssertionDTOSchema>;

export const AcademyStepDTOSchema = z
  .object({
    stepId: z.string().min(1),
    title: z.string().min(1),
    lessonMarkdown: z.string(),
    starterPrompt: z.string(),
    referencePrompt: z.string(),
    taskInstruction: z.string(),
    targetRunner: z.string().min(1),
    targetModel: z.string().min(1),
    keylessReady: z.boolean(),
    assertions: z.array(AcademyAssertionDTOSchema),
    hints: z.array(z.string()),
  })
  .strict();
export type AcademyStepDTO = z.infer<typeof AcademyStepDTOSchema>;

export const AcademyModuleDTOSchema = z
  .object({
    moduleId: z.string().min(1),
    providerTrack: AcademyProviderTrackSchema,
    order: z.number().int().min(1),
    title: z.string().min(1),
    subtitle: z.string(),
    difficulty: z.enum(["beginner", "intermediate", "advanced"]),
    estimatedMins: z.number().int().min(1),
    sourceTitle: z.string().min(1),
    sourceUrl: z.string().url(),
    citationSha256: SHA256HexSchema,
    keyTakeaways: z.array(z.string()),
    steps: z.array(AcademyStepDTOSchema),
  })
  .strict();
export type AcademyModuleDTO = z.infer<typeof AcademyModuleDTOSchema>;

export const AcademyTrackSummaryDTOSchema = z
  .object({
    providerTrack: AcademyProviderTrackSchema,
    displayName: z.string().min(1),
    academyName: z.string().min(1),
    officialUrl: z.string().url(),
    description: z.string(),
    completedSteps: z.number().int().min(0),
    totalSteps: z.number().int().min(0),
    modules: z.array(AcademyModuleDTOSchema),
  })
  .strict();
export type AcademyTrackSummaryDTO = z.infer<
  typeof AcademyTrackSummaryDTOSchema
>;

export const AcademyTracksResponseDTOSchema = z
  .object({
    tracks: z.array(AcademyTrackSummaryDTOSchema),
    completedSteps: z.record(z.string(), z.boolean()),
    totalModules: z.number().int().min(0),
    totalSteps: z.number().int().min(0),
    completedCount: z.number().int().min(0),
  })
  .strict();
export type AcademyTracksResponseDTO = z.infer<
  typeof AcademyTracksResponseDTOSchema
>;

export const AcademyCheckDetailDTOSchema = z
  .object({
    assertionId: z.string().min(1),
    description: z.string(),
    passed: z.boolean(),
    feedback: z.string(),
  })
  .strict();
export type AcademyCheckDetailDTO = z.infer<typeof AcademyCheckDetailDTOSchema>;

export const AcademyCheckResultDTOSchema = z
  .object({
    moduleId: z.string().min(1),
    stepId: z.string().min(1),
    providerTrack: AcademyProviderTrackSchema,
    passed: z.boolean(),
    score: z.number().min(0).max(100),
    tokenCount: z.number().int().min(0),
    evidenceHash: SHA256HexSchema,
    checks: z.array(AcademyCheckDetailDTOSchema),
    progressId: z.string().optional(),
  })
  .strict();
export type AcademyCheckResultDTO = z.infer<typeof AcademyCheckResultDTOSchema>;

// ============================================================================
// 18. Prompt Level Test & Challenge Arena DTOs (F-58)
// ============================================================================

export const ArenaTierSchema = z.enum([
  "bronze",
  "silver",
  "gold",
  "platinum",
  "master",
]);
export type ArenaTier = z.infer<typeof ArenaTierSchema>;

export const ArenaRunnerKindSchema = z.enum([
  "deterministic_local",
  "real_provider",
  "loopback",
  "fake_runner",
]);
export type ArenaRunnerKind = z.infer<typeof ArenaRunnerKindSchema>;

export const ChallengeAttemptRecordDTOSchema = z
  .object({
    id: z.string().min(1),
    challengeId: z.string().min(1),
    tier: ArenaTierSchema,
    versionId: z.string().optional(),
    experimentId: z.string().optional(),
    runnerKind: ArenaRunnerKindSchema,
    environmentId: z.string(),
    passed: z.boolean(),
    score: z.number().min(0).max(1000),
    accuracyScore: z.number().min(0),
    consistencyScore: z.number().min(0),
    economyScore: z.number().min(0),
    tokenCount: z.number().int().min(0),
    ciLow: z.number().min(0).max(1),
    ciHigh: z.number().min(0).max(1),
    receiptHash: SHA256HexSchema,
    detailsJson: z.string(),
    createdAt: z.string(),
  })
  .strict();
export type ChallengeAttemptRecordDTO = z.infer<
  typeof ChallengeAttemptRecordDTOSchema
>;

export const ArenaSampleCaseDTOSchema = z
  .object({
    id: z.string().min(1),
    title: z.string().min(1),
    description: z.string(),
    checkKind: z.string().min(1),
  })
  .strict();
export type ArenaSampleCaseDTO = z.infer<typeof ArenaSampleCaseDTOSchema>;

export const ArenaChallengePublicDTOSchema = z
  .object({
    challengeId: z.string().min(1),
    tier: ArenaTierSchema,
    order: z.number().int().min(1),
    title: z.string().min(1),
    subtitle: z.string(),
    category: z.string().min(1),
    problemStatement: z.string(),
    targetTokenBudget: z.number().int().min(1),
    starterPrompt: z.string(),
    hints: z.array(z.string()),
    sampleCases: z.array(ArenaSampleCaseDTOSchema),
    holdoutCaseCount: z.number().int().min(0),
    adversarialCaseCount: z.number().int().min(0),
  })
  .strict();
export type ArenaChallengePublicDTO = z.infer<
  typeof ArenaChallengePublicDTOSchema
>;

export const ArenaCheckOutcomeDTOSchema = z
  .object({
    id: z.string().min(1),
    title: z.string().min(1),
    scope: z.enum(["sample", "holdout", "adversarial"]),
    passed: z.boolean(),
    detail: z.string(),
  })
  .strict();
export type ArenaCheckOutcomeDTO = z.infer<typeof ArenaCheckOutcomeDTOSchema>;

export const ArenaSampleRunResultDTOSchema = z
  .object({
    challengeId: z.string().min(1),
    tier: ArenaTierSchema,
    passed: z.boolean(),
    samplePassed: z.number().int().min(0),
    sampleTotal: z.number().int().min(0),
    tokenCount: z.number().int().min(0),
    targetTokenBudget: z.number().int().min(1),
    checks: z.array(ArenaCheckOutcomeDTOSchema),
  })
  .strict();
export type ArenaSampleRunResultDTO = z.infer<
  typeof ArenaSampleRunResultDTOSchema
>;

export const ArenaSubmissionResultDTOSchema = z
  .object({
    attempt: ChallengeAttemptRecordDTOSchema,
    challengeId: z.string().min(1),
    tier: ArenaTierSchema,
    passed: z.boolean(),
    verifiedEligible: z.boolean(),
    injectionDetected: z.boolean(),
    score: z.number().min(0).max(1000),
    accuracyScore: z.number().min(0),
    consistencyScore: z.number().min(0),
    economyScore: z.number().min(0),
    tokenCount: z.number().int().min(0),
    targetTokenBudget: z.number().int().min(1),
    trials: z.number().int().min(1),
    trialPasses: z.number().int().min(0),
    ciLow: z.number().min(0).max(1),
    ciHigh: z.number().min(0).max(1),
    receiptHash: SHA256HexSchema,
    samplePassed: z.number().int().min(0),
    sampleTotal: z.number().int().min(0),
    holdoutPassed: z.number().int().min(0),
    holdoutTotal: z.number().int().min(0),
    adversarialPassed: z.number().int().min(0),
    adversarialTotal: z.number().int().min(0),
    checks: z.array(ArenaCheckOutcomeDTOSchema),
    warnings: z.array(z.string()).optional(),
  })
  .strict();
export type ArenaSubmissionResultDTO = z.infer<
  typeof ArenaSubmissionResultDTOSchema
>;

export const ArenaTierSummaryDTOSchema = z
  .object({
    tier: ArenaTierSchema,
    label: z.string().min(1),
    totalChallenges: z.number().int().min(0),
    solvedCount: z.number().int().min(0),
    averageBestScore: z.number().min(0),
    completed: z.boolean(),
  })
  .strict();
export type ArenaTierSummaryDTO = z.infer<typeof ArenaTierSummaryDTOSchema>;

export const ArenaChallengeProgressDTOSchema = z
  .object({
    challenge: ArenaChallengePublicDTOSchema,
    solved: z.boolean(),
    bestAttempt: ChallengeAttemptRecordDTOSchema.nullable().optional(),
  })
  .strict();
export type ArenaChallengeProgressDTO = z.infer<
  typeof ArenaChallengeProgressDTOSchema
>;

export const ArenaOverviewDTOSchema = z
  .object({
    challenges: z.array(ArenaChallengePublicDTOSchema),
    progress: z.array(ArenaChallengeProgressDTOSchema),
    bestScores: z.record(z.string(), ChallengeAttemptRecordDTOSchema),
    tierSummaries: z.array(ArenaTierSummaryDTOSchema),
    highestTierSolved: z.union([ArenaTierSchema, z.literal("")]),
    solvedCount: z.number().int().min(0),
    totalChallenges: z.number().int().min(0),
    averageBestScore: z.number().min(0),
  })
  .strict();
export type ArenaOverviewDTO = z.infer<typeof ArenaOverviewDTOSchema>;

export const ArenaAttemptListResponseDTOSchema = z
  .object({
    items: z.array(ChallengeAttemptRecordDTOSchema),
  })
  .strict();
export type ArenaAttemptListResponseDTO = z.infer<
  typeof ArenaAttemptListResponseDTOSchema
>;

export const ArenaVerificationReportJSONDTOSchema = z
  .object({
    generatedAt: z.string(),
    overview: ArenaOverviewDTOSchema,
    attempts: z.array(ChallengeAttemptRecordDTOSchema),
  })
  .strict();
export type ArenaVerificationReportJSONDTO = z.infer<
  typeof ArenaVerificationReportJSONDTOSchema
>;

// ============================================================================
// 19. Signed Economical Prompt Recommendations DTOs (F-55)
// ============================================================================

export const RecommendationPatternDTOSchema = z
  .object({
    patternId: z.string().min(1),
    title: z.string().min(1),
    summary: z.string(),
    category: z.enum([
      "token_economy",
      "structure",
      "clarity",
      "safety",
      "placement",
      "reasoning",
    ]),
    modelFamilies: z.array(z.string()),
    taskTypes: z.array(z.string()),
    sampleCount: z.number().int().min(30),
    avgTokenSavingsPct: z.number(),
    avgPassRateDelta: z.number(),
    evidenceLevel: RuleEvidenceLevelSchema,
    positionSensitivity: z.string().optional(),
    beforeExcerpt: z.string(),
    afterExcerpt: z.string(),
    actionableGuidance: z.string(),
    citationSource: z.string(),
  })
  .strict();
export type RecommendationPatternDTO = z.infer<
  typeof RecommendationPatternDTOSchema
>;

export const RecommendationBundleResponseDTOSchema = z
  .object({
    bundleVersion: z.string().min(1),
    publishedAt: z.string(),
    issuer: z.string().min(1),
    keyId: z.string().min(1),
    minKAnonymity: z.number().int().min(30),
    signatureVerified: z.boolean(),
    payloadSha256: SHA256HexSchema,
    source: z.enum(["builtin", "cached_feed"]),
    patternCount: z.number().int().min(0),
    patterns: z.array(RecommendationPatternDTOSchema),
  })
  .strict();
export type RecommendationBundleResponseDTO = z.infer<
  typeof RecommendationBundleResponseDTOSchema
>;

export const RecommendationMatchDTOSchema = z
  .object({
    pattern: RecommendationPatternDTOSchema,
    relevanceScore: z.number().min(0).max(1),
    matchedSignals: z.array(z.string()),
    estimatedTokensSaved: z.number().int().min(0),
  })
  .strict();
export type RecommendationMatchDTO = z.infer<
  typeof RecommendationMatchDTOSchema
>;

export const RecommendationMatchReportDTOSchema = z
  .object({
    bundleVersion: z.string().min(1),
    signatureVerified: z.boolean(),
    keyId: z.string().min(1),
    zeroEgressLocalMatch: z.boolean(),
    promptTokens: z.number().int().min(0),
    estimatedTotalTokensSaved: z.number().int().min(0),
    estimatedSavingsPct: z.number().min(0).max(100),
    matches: z.array(RecommendationMatchDTOSchema),
  })
  .strict();
export type RecommendationMatchReportDTO = z.infer<
  typeof RecommendationMatchReportDTOSchema
>;

// ============================================================================
// 20. Cryptographic Execution Attestation DTOs (Phase 3: F-56, D-26)
// ============================================================================

export const AttestationSourceKindSchema = z.enum([
  "challenge_attempt",
  "experiment",
  "placement_sweep",
]);
export type AttestationSourceKind = z.infer<typeof AttestationSourceKindSchema>;

export const AttestationDataClassSchema = z.enum(["shareable", "redacted"]);
export type AttestationDataClass = z.infer<typeof AttestationDataClassSchema>;

export const AttestationRunnerKindSchema = z.enum([
  "deterministic_local",
  "real_provider",
  "loopback",
]);
export type AttestationRunnerKind = z.infer<typeof AttestationRunnerKindSchema>;

export const AttestationAnchorStatusSchema = z.enum([
  "local_signed",
  "merkle_batched",
  "l2_anchored",
]);
export type AttestationAnchorStatus = z.infer<
  typeof AttestationAnchorStatusSchema
>;

export const SigningIdentityDTOSchema = z
  .object({
    configured: z.boolean(),
    algorithm: z.literal("ed25519"),
    keychainSlot: z.string().min(1),
    publicKeyHex: z.string().regex(/^([0-9a-f]{64})?$/),
    publicKeyFingerprint: z.string().regex(/^([0-9a-f]{16})?$/),
  })
  .strict();
export type SigningIdentityDTO = z.infer<typeof SigningIdentityDTOSchema>;

export const ExecutionMetricsDTOSchema = z
  .object({
    score: z.number(),
    passRate: z.number().min(0).max(1),
    tokenCount: z.number().int().min(0),
    runsCompleted: z.number().int().min(1),
    ciLow: z.number().min(0).max(1),
    ciHigh: z.number().min(0).max(1),
  })
  .strict();
export type ExecutionMetricsDTO = z.infer<typeof ExecutionMetricsDTOSchema>;

export const ExecutionReceiptV1DTOSchema = z
  .object({
    schemaVersion: z.literal("execution_receipt_v1"),
    receiptId: z.string().min(1),
    sourceKind: AttestationSourceKindSchema,
    sourceId: z.string().min(1),
    dataClass: AttestationDataClassSchema,
    runnerKind: AttestationRunnerKindSchema,
    modelFamily: z.string().min(1),
    saltedPromptCommitment: SHA256HexSchema,
    environmentHash: SHA256HexSchema,
    contextMerkleRoot: SHA256HexSchema,
    verdictHash: SHA256HexSchema,
    metricCommitment: SHA256HexSchema,
    metrics: ExecutionMetricsDTOSchema,
    receiptNonce: z.string().regex(/^[0-9a-f]{32}$/),
    timestampBucket: RFC3339TimestampSchema,
    leafHash: SHA256HexSchema,
    publicKeyHex: z.string().regex(/^[0-9a-f]{64}$/),
    publicKeyFingerprint: z.string().regex(/^[0-9a-f]{16}$/),
    signatureHex: z.string().regex(/^[0-9a-f]{128}$/),
  })
  .strict();
export type ExecutionReceiptV1DTO = z.infer<typeof ExecutionReceiptV1DTOSchema>;

export const AttestationReceiptDTOSchema = z
  .object({
    id: z.string().min(1),
    schemaVersion: z.literal("execution_receipt_v1"),
    sourceKind: AttestationSourceKindSchema,
    sourceId: z.string().min(1),
    dataClass: AttestationDataClassSchema,
    runnerKind: AttestationRunnerKindSchema,
    anchorStatus: AttestationAnchorStatusSchema,
    merkleRoot: BlobHashOrEmptySchema,
    anchorTxHash: z.string(),
    anchorChain: z.string(),
    createdAt: RFC3339TimestampSchema,
    receipt: ExecutionReceiptV1DTOSchema,
  })
  .strict();
export type AttestationReceiptDTO = z.infer<typeof AttestationReceiptDTOSchema>;

export const AttestationReceiptListResponseDTOSchema = z
  .object({
    items: z.array(AttestationReceiptDTOSchema),
    merkleRoot: BlobHashOrEmptySchema,
    leafCount: z.number().int().min(0),
  })
  .strict();
export type AttestationReceiptListResponseDTO = z.infer<
  typeof AttestationReceiptListResponseDTOSchema
>;

export const MerkleInclusionProofDTOSchema = z
  .object({
    leafHash: SHA256HexSchema,
    leafIndex: z.number().int().min(0),
    treeSize: z.number().int().min(1),
    auditPath: z.array(SHA256HexSchema),
    siblingsRight: z.array(z.boolean()),
    merkleRoot: SHA256HexSchema,
  })
  .strict();
export type MerkleInclusionProofDTO = z.infer<
  typeof MerkleInclusionProofDTOSchema
>;

export const MerkleBatchDTOSchema = z
  .object({
    merkleRoot: SHA256HexSchema,
    leafCount: z.number().int().min(1),
    computedAt: RFC3339TimestampSchema,
    proofs: z.array(MerkleInclusionProofDTOSchema),
  })
  .strict();
export type MerkleBatchDTO = z.infer<typeof MerkleBatchDTOSchema>;

export const AnchorCommitmentDTOSchema = z
  .object({
    anchorId: z.string().min(1),
    chainName: z.string().min(1),
    network: z.string().min(1),
    merkleRoot: SHA256HexSchema,
    leafCount: z.number().int().min(1),
    blockNumber: z.number().int().min(0),
    txHash: z.string().min(1),
    anchoredAt: RFC3339TimestampSchema,
  })
  .strict();
export type AnchorCommitmentDTO = z.infer<typeof AnchorCommitmentDTOSchema>;

export const VerificationReportDTOSchema = z
  .object({
    valid: z.boolean(),
    signatureValid: z.boolean(),
    hashOnlyValid: z.boolean(),
    metricCommitmentValid: z.boolean(),
    leafHashValid: z.boolean(),
    merkleProofChecked: z.boolean(),
    merkleProofValid: z.boolean(),
    anchorMatched: z.boolean(),
    replaySafe: z.boolean(),
    publicKeyFingerprint: z.string(),
    leafHash: z.string(),
    error: z.string().optional(),
  })
  .strict();
export type VerificationReportDTO = z.infer<typeof VerificationReportDTOSchema>;

export const IssueAttestationReceiptRequestSchema = z
  .object({
    sourceKind: AttestationSourceKindSchema,
    sourceId: z.string().min(1),
  })
  .strict();
export type IssueAttestationReceiptRequest = z.infer<
  typeof IssueAttestationReceiptRequestSchema
>;

export const BuildAttestationMerkleBatchRequestSchema = z
  .object({
    receiptIds: z.array(z.string().min(1)).optional(),
  })
  .strict();
export type BuildAttestationMerkleBatchRequest = z.infer<
  typeof BuildAttestationMerkleBatchRequestSchema
>;

export const VerifyAttestationRequestSchema = z
  .object({
    receipt: ExecutionReceiptV1DTOSchema,
    proof: MerkleInclusionProofDTOSchema.optional(),
    anchor: AnchorCommitmentDTOSchema.optional(),
    checkReplay: z.boolean().optional(),
  })
  .strict();
export type VerifyAttestationRequest = z.infer<
  typeof VerifyAttestationRequestSchema
>;

export const SubmitAttestationRequestSchema = z
  .object({
    receiptId: z.string().min(1),
    authorConfirmedConsent: z.boolean(),
  })
  .strict();
export type SubmitAttestationRequest = z.infer<
  typeof SubmitAttestationRequestSchema
>;

export type SystemAndPluginsFixture = z.infer<typeof SystemAndPluginsFixtureSchema>;

export const WSClientMessagesFixtureSchema = z.array(WSClientMessageSchema);
export type WSClientMessagesFixture = z.infer<typeof WSClientMessagesFixtureSchema>;

// ============================================================================
// 21. Unified AgentManager DTOs (Client vs API, Verified Connections, Workspace)
// ============================================================================

export const AgentCategorySchema = z.enum(["client", "api"]);
export type AgentCategory = z.infer<typeof AgentCategorySchema>;

export const AgentAuthKindSchema = z.enum([
  "cli_session",
  "api_key",
  "hf_token",
  "loopback_local",
  "none",
]);
export type AgentAuthKind = z.infer<typeof AgentAuthKindSchema>;

export const AgentModelOptionDTOSchema = z
  .object({
    id: z.string(),
    label: z.string(),
    tier: z.string(),
    recommended: z.boolean(),
  })
  .strict();
export type AgentModelOptionDTO = z.infer<typeof AgentModelOptionDTOSchema>;

export const AgentProviderSettingsDTOSchema = z
  .object({
    binaryPath: z.string().optional(),
    clientConfigDir: z.string().optional(),
    baseUrl: z.string().optional(),
    defaultModel: z.string().optional(),
    endpointMode: z.string().optional(),
  })
  .strict();
export type AgentProviderSettingsDTO = z.infer<
  typeof AgentProviderSettingsDTOSchema
>;

export const ClientHomeInspectionDTOSchema = z
  .object({
    configuredPath: z.string(),
    resolvedPath: z.string(),
    exists: z.boolean(),
    readable: z.boolean(),
    instructionFiles: z.array(z.string()),
    skillsCount: z.number().int().min(0),
    pluginsCount: z.number().int().min(0),
    statusNote: z.string(),
  })
  .strict();
export type ClientHomeInspectionDTO = z.infer<
  typeof ClientHomeInspectionDTOSchema
>;

export const WorkspaceCheckResultDTOSchema = z
  .object({
    configuredPath: z.string(),
    resolvedPath: z.string(),
    exists: z.boolean(),
    writable: z.boolean(),
    created: z.boolean(),
    isDefault: z.boolean(),
    statusNote: z.string(),
  })
  .strict();
export type WorkspaceCheckResultDTO = z.infer<
  typeof WorkspaceCheckResultDTOSchema
>;

export const VerifiedConnectionRecordDTOSchema = z
  .object({
    providerId: z.string().min(1),
    category: AgentCategorySchema,
    verified: z.boolean(),
    verifiedAt: z.string(),
    model: z.string(),
    answeredModel: z.string(),
    version: z.string(),
    latencyMs: z.number().int().min(0),
    replyPreview: z.string(),
    configFingerprint: z.string(),
    workspaceDir: z.string(),
    clientConfigDir: z.string().optional(),
  })
  .strict();
export type VerifiedConnectionRecordDTO = z.infer<
  typeof VerifiedConnectionRecordDTOSchema
>;

export const AgentConfigDTOSchema = z
  .object({
    defaultCategory: AgentCategorySchema,
    defaultProviderId: z.string(),
    defaultModel: z.string(),
    defaultEffort: z.string(),
    workspaceDir: z.string(),
    providers: z.record(z.string(), AgentProviderSettingsDTOSchema),
    verifiedConnections: z.record(z.string(), VerifiedConnectionRecordDTOSchema),
    updatedAt: z.string(),
  })
  .strict();
export type AgentConfigDTO = z.infer<typeof AgentConfigDTOSchema>;

export const AgentProviderDTOSchema = z
  .object({
    id: z.string().min(1),
    name: z.string().min(1),
    category: AgentCategorySchema,
    priority: z.number().int(),
    description: z.string(),
    available: z.boolean(),
    version: z.string(),
    resolvedPath: z.string(),
    authReady: z.boolean(),
    authKind: AgentAuthKindSchema,
    authHint: z.string(),
    authModes: z.array(z.string()),
    secretKeyName: z.string(),
    secretConfigured: z.boolean(),
    defaultModel: z.string(),
    recommendedModels: z.array(AgentModelOptionDTOSchema),
    supportsHarness: z.boolean(),
    supportsControlled: z.boolean(),
    supportsCustomEndpoint: z.boolean(),
    loopbackOnly: z.boolean(),
    binaryPath: z.string(),
    defaultBinary: z.string(),
    clientConfigDir: z.string(),
    defaultClientConfigDir: z.string(),
    baseUrl: z.string(),
    defaultBaseUrl: z.string(),
    endpointMode: z.string(),
    verified: z.boolean(),
    verifiedAt: z.string().optional(),
    verifiedModel: z.string().optional(),
    verifiedLatencyMs: z.number().int().min(0).optional(),
    configFingerprint: z.string(),
    clientHome: ClientHomeInspectionDTOSchema.optional(),
    remediation: z.string().optional(),
  })
  .strict();
export type AgentProviderDTO = z.infer<typeof AgentProviderDTOSchema>;

export const AgentProviderListResponseDTOSchema = z
  .object({
    items: z.array(AgentProviderDTOSchema),
    config: AgentConfigDTOSchema,
    verifiedCount: z.number().int().min(0),
    clientCount: z.number().int().min(0),
    apiCount: z.number().int().min(0),
  })
  .strict();
export type AgentProviderListResponseDTO = z.infer<
  typeof AgentProviderListResponseDTOSchema
>;

export const AgentConnectionTestResultDTOSchema = z
  .object({
    ok: z.boolean(),
    providerId: z.string().min(1),
    category: AgentCategorySchema,
    model: z.string(),
    answeredModel: z.string(),
    version: z.string(),
    latencyMs: z.number().int().min(0),
    replyPreview: z.string(),
    verified: z.boolean(),
    verifiedAt: z.string().optional(),
    configFingerprint: z.string().optional(),
    clientHome: ClientHomeInspectionDTOSchema.optional(),
    workspace: WorkspaceCheckResultDTOSchema.optional(),
    error: z.string().optional(),
    remediation: z.string().optional(),
  })
  .strict();
export type AgentConnectionTestResultDTO = z.infer<
  typeof AgentConnectionTestResultDTOSchema
>;

export const AgentTestConnectionRequestSchema = z
  .object({
    providerId: z.string().min(1),
    model: z.string().optional(),
    effort: z.string().optional(),
    binaryPath: z.string().optional(),
    clientConfigDir: z.string().optional(),
    baseUrl: z.string().optional(),
    endpointMode: z.string().optional(),
    workspaceDir: z.string().optional(),
  })
  .strict();
export type AgentTestConnectionRequest = z.infer<
  typeof AgentTestConnectionRequestSchema
>;

export const AgentWorkspaceCheckRequestSchema = z
  .object({
    path: z.string(),
    createIfMissing: z.boolean().optional(),
  })
  .strict();
export type AgentWorkspaceCheckRequest = z.infer<
  typeof AgentWorkspaceCheckRequestSchema
>;
