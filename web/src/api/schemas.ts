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

export const VersionDTOSchema = z
  .object({
    id: SHA256HexSchema,
    kind: VersionKindSchema,
    manifestBlob: SHA256HexSchema,
    effectiveDataClass: DataClassSchema,
    lineage: z.array(VersionLineageDTOSchema),
    floors: z.array(VersionFloorDTOSchema),
    files: z.array(VersionFileDTOSchema).optional(),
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

export const FixSecurityFindingDTOSchema = z
  .object({
    severity: z.enum(["high", "medium", "low"]),
    rule: z.string().min(1),
    file: z.string().min(1),
    line: z.number().int().min(0),
    detail: z.string().min(1),
  })
  .strict();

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
    trustTier: z.enum(["official-signed", "reviewed-local"]),
    extensionPoints: z.array(PluginExtensionPointSchema),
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
    status: z.enum(["not_started", "passed", "failed"]),
  })
  .strict();
export type WorkshopStepDTO = z.infer<typeof WorkshopStepDTOSchema>;

export const WorkshopDTOSchema = z
  .object({
    workshopId: ULIDSchema,
    name: z.string().min(1),
    commitSha: z.string(),
    layerTags: z.array(z.enum(["common", "vendor", "model"])),
    steps: z.array(WorkshopStepDTOSchema),
  })
  .strict();
export type WorkshopDTO = z.infer<typeof WorkshopDTOSchema>;

export const ReviewFindingDTOSchema = z
  .object({
    id: ULIDSchema,
    layer: z.enum(["common", "vendor", "model"]),
    severity: z.enum(["error", "warning", "info"]),
    lineRef: z.string(),
    message: z.string(),
    citation: z.string(),
    candidateFix: z.string().optional(),
  })
  .strict();
export type ReviewFindingDTO = z.infer<typeof ReviewFindingDTOSchema>;

export const AnalysisClaimDTOSchema = z
  .object({
    id: ULIDSchema,
    statement: z.string(),
    lens: z.string(),
    model: z.string(),
    status: z.enum(["hypothesis", "verified", "refuted"]),
    linkedExperimentId: ULIDSchema.nullable(),
    suggestedFix: z.string().optional(),
  })
  .strict();
export type AnalysisClaimDTO = z.infer<typeof AnalysisClaimDTOSchema>;
