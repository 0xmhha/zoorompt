import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it, vi } from "vitest";
import { ApiError, ZooromptClient } from "./client";
import {
  AcademyCheckResultDTOSchema,
  AcademyTracksResponseDTOSchema,
  AgentAuthKindSchema,
  AgentCategorySchema,
  AgentConfigDTOSchema,
  AgentConnectionTestResultDTOSchema,
  AgentModelOptionDTOSchema,
  AgentProviderDTOSchema,
  AgentProviderListResponseDTOSchema,
  AgentProviderSettingsDTOSchema,
  AgentTestConnectionRequestSchema,
  AgentWorkspaceCheckRequestSchema,
  AnchorCommitmentDTOSchema,
  ArenaAttemptListResponseDTOSchema,
  ArenaOverviewDTOSchema,
  ArenaSampleRunResultDTOSchema,
  ArenaSubmissionResultDTOSchema,
  ArenaVerificationReportJSONDTOSchema,
  AttestationReceiptDTOSchema,
  AttestationReceiptListResponseDTOSchema,
  AuthExchangeResponseSchema,
  BlindPairDTOSchema,
  BuildAttestationMerkleBatchRequestSchema,
  ClientHomeInspectionDTOSchema,
  ContributionPreviewDTOSchema,
  ContributionReceiptDTOSchema,
  ContributionReceiptListResponseDTOSchema,
  ErrorCodeSchema,
  ErrorEnvelopeSchema,
  ExecutionMetricsDTOSchema,
  ExecutionReceiptV1DTOSchema,
  HealthResponseSchema,
  IssueAttestationReceiptRequestSchema,
  MerkleBatchDTOSchema,
  MerkleInclusionProofDTOSchema,
  PlacementSweepDTOSchema,
  PlacementSweepListResponseDTOSchema,
  PluginScanReportDTOSchema,
  PreviewPlacementVariantsResponseDTOSchema,
  PrivacyConfigDTOSchema,
  ProjectsVersionsFixtureSchema,
  RecommendationBundleResponseDTOSchema,
  RecommendationMatchReportDTOSchema,
  ReviewAndClaimsFixtureSchema,
  RuleEvidenceSummaryDTOSchema,
  SigningIdentityDTOSchema,
  SubmitAttestationRequestSchema,
  SyncedDiffBundleDTOSchema,
  SystemAndPluginsFixtureSchema,
  TimelineAndContextFixtureSchema,
  UICardDTOSchema,
  ULIDSchema,
  VerificationReportDTOSchema,
  VerifiedConnectionRecordDTOSchema,
  VerifyAttestationRequestSchema,
  WSClientMessagesFixtureSchema,
  WSEventEnvelopeSchema,
  WorkspaceCheckResultDTOSchema,
} from "./schemas";
import { ZooromptWSClient } from "./ws";
import { getCSPNonce } from "../utils/cspNonce";
import { applyLSPTextEdits, parsePromptRef } from "../utils/textEdits";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const FIXTURES_DIR = path.resolve(__dirname, "../../../api/schema/fixtures");

function loadFixture(name: string): unknown {
  const fullPath = path.join(FIXTURES_DIR, name);
  return JSON.parse(readFileSync(fullPath, "utf8"));
}

describe("Shared Wire Contract Golden Fixtures (api/schema/fixtures/*.json)", () => {
  it("covers all 13 golden fixture files in api/schema/fixtures/", () => {
    const files = readdirSync(FIXTURES_DIR)
      .filter((f) => f.endsWith(".json"))
      .sort();
    expect(files).toEqual([
      "auth_exchange.json",
      "blind_pair.json",
      "error_envelope.json",
      "health.json",
      "plugin_scan_report.json",
      "projects_versions.json",
      "review_and_claims.json",
      "rule_evidence.json",
      "synced_diff_bundle.json",
      "system_and_plugins.json",
      "timeline_and_context.json",
      "ws_client_messages.json",
      "ws_events.json",
    ]);
  });

  it("validates error_envelope.json", () => {
    const parsed = ErrorEnvelopeSchema.parse(loadFixture("error_envelope.json"));
    expect(parsed.error.code).toBe("EGRESS_DENIED");
  });

  it("validates auth_exchange.json", () => {
    const parsed = AuthExchangeResponseSchema.parse(
      loadFixture("auth_exchange.json"),
    );
    expect(parsed.authenticated).toBe(true);
    expect(parsed.capabilities.localModelsAvailable).toBe(true);
  });

  it("validates health.json", () => {
    const parsed = HealthResponseSchema.parse(loadFixture("health.json"));
    expect(parsed.ok).toBe(true);
    expect(parsed.doctorChecks.length).toBeGreaterThanOrEqual(4);
  });

  it("validates synced_diff_bundle.json", () => {
    const parsed = SyncedDiffBundleDTOSchema.parse(
      loadFixture("synced_diff_bundle.json"),
    );
    expect(parsed.changeUnits).toHaveLength(6);
    expect(parsed.firstDivergenceStep).toBe(6);
  });

  it("validates timeline_and_context.json", () => {
    const parsed = TimelineAndContextFixtureSchema.parse(
      loadFixture("timeline_and_context.json"),
    );
    expect(parsed.timeline.steps).toHaveLength(8);
    expect(parsed.context.turns).toHaveLength(2);
    expect(parsed.context.contextCaptureStatus).toBe("full");
  });

  it("validates blind_pair.json", () => {
    const parsed = BlindPairDTOSchema.parse(loadFixture("blind_pair.json"));
    expect(parsed.left.files).toHaveLength(1);
    expect(parsed.right.files).toHaveLength(0);
  });

  it("validates plugin_scan_report.json", () => {
    const parsed = PluginScanReportDTOSchema.parse(
      loadFixture("plugin_scan_report.json"),
    );
    expect(parsed.verdict).toBe("warn");
    expect(parsed.manifest.apiVersion).toBe(1);
  });

  it("validates rule_evidence.json", () => {
    const parsed = RuleEvidenceSummaryDTOSchema.parse(
      loadFixture("rule_evidence.json"),
    );
    expect(parsed.level).toBe("reproduced");
    expect(parsed.hasContradictions).toBe(true);
  });

  it("validates projects_versions.json with strict camelCase DTOs", () => {
    const parsed = ProjectsVersionsFixtureSchema.parse(
      loadFixture("projects_versions.json"),
    );
    expect(parsed.projects.items).toHaveLength(2);
    expect(parsed.projects.nextCursor).toBe("01JF9Z0001PRJ0000000000002");
    expect(parsed.versionDetail.files).toHaveLength(1);
    expect(parsed.experimentDetail.runs).toHaveLength(1);
    expect(parsed.runDetail.graderResults).toHaveLength(1);
    expect(parsed.runDetail.behaviourEvents).toHaveLength(1);
    expect(parsed.runDetail.artifacts).toHaveLength(1);
  });

  it("validates review_and_claims.json with strict camelCase DTOs", () => {
    const parsed = ReviewAndClaimsFixtureSchema.parse(
      loadFixture("review_and_claims.json"),
    );
    expect(parsed.guides.items).toHaveLength(2);
    expect(parsed.review.findings).toHaveLength(2);
    expect(parsed.review.findings[1].uncited).toBe(true);
    expect(parsed.claims.items[0].events).toHaveLength(2);
    expect(parsed.analysis.suggestedEdits).toHaveLength(1);
  });

  it("validates system_and_plugins.json with strict camelCase DTOs", () => {
    const parsed = SystemAndPluginsFixtureSchema.parse(
      loadFixture("system_and_plugins.json"),
    );
    expect(parsed.runners.items).toHaveLength(2);
    expect(parsed.catalogPlugins.items[0].localPath).toBe(
      "examples/plugins/linter-python",
    );
    expect(parsed.liveClientPlan.clientName).toBe("claude");
    expect(parsed.backupRun.summary.manifest.version).toBe(1);
  });

  it("validates ws_client_messages.json", () => {
    const parsed = WSClientMessagesFixtureSchema.parse(
      loadFixture("ws_client_messages.json"),
    );
    expect(parsed).toHaveLength(2);
    expect(parsed[0].type).toBe("auth");
    expect(parsed[1].type).toBe("resume");
  });

  it("validates all 12 server->client events in ws_events.json", () => {
    const raw = loadFixture("ws_events.json");
    expect(Array.isArray(raw)).toBe(true);
    const events = (raw as unknown[]).map((item) =>
      WSEventEnvelopeSchema.parse(item),
    );
    const types = new Set(events.map((e) => e.type));
    expect(types.size).toBe(12);
    expect(types).toContain("auth_ok");
    expect(types).toContain("resync_required");
    expect(types).toContain("security.alert");
    expect(types).toContain("plugin.diagnostics");
  });
});

describe("Strict Negative & Security Contract Assertions (F-13, RT-01, RT-03)", () => {
  it("BlindPairDTOSchema strictly rejects arm/versionId/label/shownFirst/runId at every nesting level", () => {
    const valid = loadFixture("blind_pair.json") as Record<string, unknown>;
    const validLeft = valid.left as Record<string, unknown>;
    const validFiles = validLeft.files as Record<string, unknown>[];
    const validTimeline = validLeft.timeline as Record<string, unknown>[];

    expect(BlindPairDTOSchema.safeParse({ ...valid, shownFirst: "A" }).success).toBe(false);
    expect(BlindPairDTOSchema.safeParse({ ...valid, arm: "A" }).success).toBe(false);
    expect(
      BlindPairDTOSchema.safeParse({
        ...valid,
        left: { ...validLeft, arm: "A" },
      }).success,
    ).toBe(false);
    expect(
      BlindPairDTOSchema.safeParse({
        ...valid,
        left: { ...validLeft, versionId: "a".repeat(64) },
      }).success,
    ).toBe(false);
    expect(
      BlindPairDTOSchema.safeParse({
        ...valid,
        left: { ...validLeft, label: "v1 baseline" },
      }).success,
    ).toBe(false);
    expect(
      BlindPairDTOSchema.safeParse({
        ...valid,
        left: {
          ...validLeft,
          files: [{ ...validFiles[0], runId: "01JF9Z0005RNA0000000000001" }],
        },
      }).success,
    ).toBe(false);
    expect(
      BlindPairDTOSchema.safeParse({
        ...valid,
        left: {
          ...validLeft,
          timeline: [{ ...validTimeline[0], arm: "B" }],
        },
      }).success,
    ).toBe(false);
  });

  it("WSEventEnvelopeSchema rejects unframed legacy messages and unknown fields", () => {
    expect(
      WSEventEnvelopeSchema.safeParse({
        type: "auth_ok",
        sessionId: "01JF9Z0002SES0000000000001",
      }).success,
    ).toBe(false);
    expect(
      WSEventEnvelopeSchema.safeParse({ type: "resync_required" }).success,
    ).toBe(false);
    expect(
      WSEventEnvelopeSchema.safeParse({
        type: "auth_ok",
        seq: 0,
        at: "2026-12-22T14:00:01Z",
        payload: { sessionId: "01JF9Z0002SES0000000000001", extra: true },
      }).success,
    ).toBe(false);
  });

  it("UICardDTOSchema rejects missing conditional fields and arbitrary html fields", () => {
    expect(
      UICardDTOSchema.safeParse({ kind: "callout", title: "Missing body" }).success,
    ).toBe(false);
    expect(
      UICardDTOSchema.safeParse({ kind: "metric-table", title: "No cols" }).success,
    ).toBe(false);
    expect(
      UICardDTOSchema.safeParse({
        kind: "callout",
        title: "Hostile",
        body: "ok",
        html: "<script>alert(1)</script>",
      }).success,
    ).toBe(false);
  });

  it("PluginScanReportDTOSchema rejects core runner extensionPoint and network.hosts", () => {
    const raw = loadFixture("plugin_scan_report.json") as {
      manifest: { extensionPoints: string[] };
      requestedPermissions: { network: Record<string, unknown> };
    };
    const withRunner = structuredClone(raw);
    withRunner.manifest.extensionPoints.push("runner");
    expect(PluginScanReportDTOSchema.safeParse(withRunner).success).toBe(false);

    const withHosts = structuredClone(raw);
    withHosts.requestedPermissions.network.hosts = ["evil.example"];
    expect(PluginScanReportDTOSchema.safeParse(withHosts).success).toBe(false);
  });

  it("ULIDSchema rejects Crockford-excluded letters I, L, O, U", () => {
    expect(ULIDSchema.safeParse("01JF9Z0002SES000000000000I").success).toBe(false);
    expect(ULIDSchema.safeParse("01JF9Z0002SES000000000000L").success).toBe(false);
    expect(ULIDSchema.safeParse("01JF9Z0002SES000000000000O").success).toBe(false);
    expect(ULIDSchema.safeParse("01JF9Z0002SES000000000000U").success).toBe(false);
  });
});

describe("CSP Nonce & LSP TextEdit Utilities (N-03, F-33)", () => {
  it("reads <meta name='csp-nonce'> cleanly and returns undefined when absent", () => {
    const fakeDoc = {
      querySelector: (sel: string) =>
        sel === 'meta[name="csp-nonce"]'
          ? ({ content: "  YWJjZGVmMDEyMzQ1Njc4OQ==  " } as HTMLMetaElement)
          : null,
    } as unknown as Document;
    expect(getCSPNonce(fakeDoc)).toBe("YWJjZGVmMDEyMzQ1Njc4OQ==");
    expect(getCSPNonce(null)).toBeUndefined();
  });

  it("applies multi-edit LSP ranges accurately without hardcoded string replacement", () => {
    const src = "line0\n- 가능하면 표준 라이브러리만 사용합니다.\nline2\n";
    const patched = applyLSPTextEdits(src, [
      {
        file: "SKILL.md",
        range: {
          start: { line: 1, character: 2 },
          end: { line: 1, character: 6 },
        },
        newText: "반드시",
      },
    ]);
    expect(patched).toBe("line0\n- 반드시 표준 라이브러리만 사용합니다.\nline2\n");
  });

  it("parses promptRef strings into file and 1-indexed line number", () => {
    expect(parsePromptRef("SKILL.md:L10")).toEqual({ file: "SKILL.md", line: 10 });
    expect(parsePromptRef("SKILL.md:6:2-6:24")).toEqual({ file: "SKILL.md", line: 6 });
    expect(parsePromptRef("L7:C3-L7:C24")).toEqual({ line: 7 });
  });
});

describe("REST Client & WebSocket Handshake/Resume Protocol (D-18)", () => {
  it("ZooromptClient sends credentials: same-origin, parses valid DTOs, and surfaces typed 403/409 ApiError", async () => {
    const mockFetch = vi.fn<typeof fetch>();
    const errFixture = loadFixture("error_envelope.json");

    mockFetch.mockResolvedValueOnce(
      new Response(JSON.stringify(errFixture), {
        status: 403,
        headers: { "Content-Type": "application/json" },
      }),
    );

    const client = new ZooromptClient("", mockFetch);
    await expect(client.runCloudSync()).rejects.toMatchObject({
      name: "ApiError",
      status: 403,
      code: "EGRESS_DENIED",
      isForbidden: true,
    } satisfies Partial<ApiError>);

    expect(mockFetch).toHaveBeenCalledWith(
      "/api/sync/run",
      expect.objectContaining({
        method: "POST",
        credentials: "same-origin",
        cache: "no-store",
      }),
    );
  });

  it("ZooromptClient passes confirmProvider: true on runPlayground and exact archivePath on verifyBackup", async () => {
    const mockFetch = vi.fn<typeof fetch>();
    mockFetch.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          ok: true,
          runId: "01JF9Z0005RNA0000000000001",
          runKind: "exploratory",
          status: "passed",
          envFailureReason: "",
          finalReply: "Done",
          costUsd: 0.001,
          tokensIn: 100,
          tokensOut: 20,
          durationMs: 120,
          contextCaptureStatus: "full",
          steps: [],
        }),
        { status: 201, headers: { "Content-Type": "application/json" } },
      ),
    );

    const client = new ZooromptClient("", mockFetch);
    const res = await client.runPlayground({
      projectId: "01JF9Z0001PRJ0000000000001",
      versionId: "a".repeat(64),
      runner: "claudecode",
      model: "claude-sonnet-4-6",
      message: "Hello",
      costCap: 0.1,
      confirmProvider: true,
    });
    expect(res.finalReply).toBe("Done");
    const sentBody = JSON.parse(String(mockFetch.mock.calls[0][1]?.body));
    expect(sentBody.confirmProvider).toBe(true);
  });

  it("ZooromptWSClient sends auth immediately on open, tracks seq, and resumes on reconnect", async () => {
    vi.useFakeTimers();
    const sentFrames: string[] = [];
    const instances: FakeSocket[] = [];

    class FakeSocket {
      onopen: (() => void) | null = null;
      onmessage: ((ev: { data: string }) => void) | null = null;
      onerror: (() => void) | null = null;
      onclose: ((ev: { code: number }) => void) | null = null;
      url: string;
      constructor(url: string) {
        this.url = url;
        instances.push(this);
      }
      send(data: string) {
        sentFrames.push(data);
      }
      close() {}
    }

    const receivedTypes: string[] = [];
    const client = new ZooromptWSClient({
      wsUrl: "ws://127.0.0.1:41234/ws",
      fetchFreshTicket: async () => "01JF9Z0002WST0000000000002-fresh-ticket",
      onEvent: (ev) => receivedTypes.push(ev.type),
      WebSocketImpl: FakeSocket as unknown as typeof WebSocket,
    });

    client.connect("01JF9Z0002WST0000000000001-initial-ticket");
    expect(instances).toHaveLength(1);
    expect(instances[0].url).toBe("ws://127.0.0.1:41234/ws");

    instances[0].onopen?.();
    expect(JSON.parse(sentFrames[0])).toEqual({
      type: "auth",
      ticket: "01JF9Z0002WST0000000000001-initial-ticket",
    });

    instances[0].onmessage?.({
      data: JSON.stringify({
        type: "auth_ok",
        seq: 0,
        at: "2026-12-22T14:00:01Z",
        payload: { sessionId: "01JF9Z0002SES0000000000001" },
      }),
    });
    instances[0].onmessage?.({
      data: JSON.stringify({
        type: "experiment.status",
        seq: 42,
        at: "2026-12-22T14:00:10Z",
        payload: {
          experimentId: "01JF9Z0004EXP0000000000001",
          status: "running",
          reason: "started",
          completedRuns: 1,
          totalRuns: 6,
          spentUsd: 0.01,
          costCap: 1.0,
        },
      }),
    });
    expect(client.currentLastSeq).toBe(42);

    instances[0].onclose?.({ code: 1006 });
    await vi.advanceTimersByTimeAsync(600);
    expect(instances).toHaveLength(2);
    instances[1].onopen?.();
    expect(JSON.parse(sentFrames[1])).toEqual({
      type: "auth",
      ticket: "01JF9Z0002WST0000000000002-fresh-ticket",
    });
    instances[1].onmessage?.({
      data: JSON.stringify({
        type: "auth_ok",
        seq: 42,
        at: "2026-12-22T14:00:15Z",
        payload: { sessionId: "01JF9Z0002SES0000000000002" },
      }),
    });
    expect(JSON.parse(sentFrames[2])).toEqual({ type: "resume", lastSeq: 42 });
    expect(receivedTypes).toEqual(["auth_ok", "experiment.status", "auth_ok"]);

    client.close();
    vi.useRealTimers();
  });
});

describe("Phase 2B Strict Schemas & Client Methods (F-51, F-53, F-54, F-57)", () => {
  const sampleSha = "a".repeat(64);

  const validPlacementSweep = {
    sweepId: "01JF9Z0010SWP0000000000001",
    projectId: "01JF9Z0001PRJ0000000000001",
    baseVersionId: sampleSha,
    filePath: "SKILL.md",
    targetBlockId: "9f8e7d6c5b4a3210",
    targetRole: "constraints",
    status: "completed",
    executionMode: "structural_estimate",
    variantVersions: {
      top: "b".repeat(64),
      middle: "c".repeat(64),
      bottom: "d".repeat(64),
      inline: "e".repeat(64),
    },
    report: {
      sweepId: "01JF9Z0010SWP0000000000001",
      projectId: "01JF9Z0001PRJ0000000000001",
      baseVersionId: sampleSha,
      filePath: "SKILL.md",
      targetBlockId: "9f8e7d6c5b4a3210",
      targetRole: "constraints",
      targetExcerpt: "## Constraints You MUST emit strict JSON.",
      arms: [
        {
          position: "top",
          versionId: "b".repeat(64),
          tokenOffsetRatio: 0.12,
          zone: "primacy",
          runsCompleted: 20,
          runsPassed: 19,
          passRate: 0.95,
          ciLow: 0.763872,
          ciHigh: 0.991118,
          avgLatencyMs: 0,
          avgTokensIn: 420,
          firstDivergenceStep: null,
        },
        {
          position: "middle",
          experimentId: "01JF9Z0004EXP0000000000002",
          versionId: "c".repeat(64),
          tokenOffsetRatio: 0.52,
          zone: "middle",
          runsCompleted: 20,
          runsPassed: 13,
          passRate: 0.65,
          ciLow: 0.432854,
          ciHigh: 0.818805,
          avgLatencyMs: 840.5,
          avgTokensIn: 420,
          firstDivergenceStep: 4,
        },
      ],
      positionSensitivityScore: 0.3,
      lostInTheMiddleDelta: 0.3,
      positionSensitive: true,
      recommendedPosition: "top",
      heatmapCells: [
        {
          position: "top",
          offsetDecile: 1,
          graderId: "structural_estimate:primacy_recency",
          adherenceRate: 0.95,
        },
        {
          position: "middle",
          offsetDecile: 5,
          graderId: "structural_estimate:primacy_recency",
          adherenceRate: 0.65,
        },
      ],
    },
    createdAt: "2026-12-29T08:00:00Z",
  };

  it("validates PlacementSweepDTOSchema and rejects unknown fields at top and nested levels", () => {
    const parsed = PlacementSweepDTOSchema.parse(validPlacementSweep);
    expect(parsed.report.positionSensitive).toBe(true);
    expect(parsed.report.arms[0].firstDivergenceStep).toBeNull();
    expect(parsed.report.arms[1].firstDivergenceStep).toBe(4);

    expect(
      PlacementSweepListResponseDTOSchema.parse({ items: [validPlacementSweep] })
        .items,
    ).toHaveLength(1);

    // Top-level unknown field rejected
    expect(
      PlacementSweepDTOSchema.safeParse({
        ...validPlacementSweep,
        unexpectedField: true,
      }).success,
    ).toBe(false);

    // Nested report unknown field rejected
    expect(
      PlacementSweepDTOSchema.safeParse({
        ...validPlacementSweep,
        report: { ...validPlacementSweep.report, extraMetric: 1 },
      }).success,
    ).toBe(false);

    // Nested arm unknown field rejected
    expect(
      PlacementSweepDTOSchema.safeParse({
        ...validPlacementSweep,
        report: {
          ...validPlacementSweep.report,
          arms: [{ ...validPlacementSweep.report.arms[0], leakedKey: "x" }],
        },
      }).success,
    ).toBe(false);
  });

  it("validates PreviewPlacementVariantsResponseDTOSchema and rejects unknown fields", () => {
    const block = {
      blockId: "9f8e7d6c5b4a3210",
      file: "SKILL.md",
      index: 1,
      blockKind: "section",
      role: "constraints",
      roleConfidence: 0.92,
      startLine: 5,
      endLine: 9,
      tokenEstimate: 45,
      startOffsetRatio: 0.1,
      endOffsetRatio: 0.35,
      zone: "middle",
      normHash: sampleSha,
      heading: "## Constraints",
      text: "## Constraints\nYou MUST output valid JSON.",
      movable: true,
    };
    const valid = {
      ast: {
        file: "SKILL.md",
        totalLines: 20,
        totalTokens: 180,
        frontmatter: "---\nname: demo\n---",
        blocks: [block],
      },
      targetBlock: block,
      variants: [
        {
          position: "top",
          zone: "primacy",
          tokenOffsetRatio: 0.12,
          targetIndex: 1,
          content: "---\nname: demo\n---\n\n## Constraints\nYou MUST output valid JSON.\n",
          zeroLexicalDrift: true,
          substantiveChanges: 0,
          reorderUnits: 1,
        },
      ],
    };
    expect(PreviewPlacementVariantsResponseDTOSchema.parse(valid).variants).toHaveLength(1);
    expect(
      PreviewPlacementVariantsResponseDTOSchema.safeParse({
        ...valid,
        extra: 123,
      }).success,
    ).toBe(false);
  });

  it("validates PrivacyConfigDTOSchema (including empty updatedAt default) and rejects unknown fields", () => {
    const freshDefault = {
      optInContributionEnabled: false,
      communityFeedEnabled: false,
      hideSponsorshipLinks: false,
      sponsorshipUrl: "https://buymeacoffee.com/zoorompt",
      updatedAt: "",
    };
    const parsed = PrivacyConfigDTOSchema.parse(freshDefault);
    expect(parsed.optInContributionEnabled).toBe(false);
    expect(parsed.updatedAt).toBe("");

    expect(
      PrivacyConfigDTOSchema.safeParse({
        ...freshDefault,
        trackingId: "utm_source=bad",
      }).success,
    ).toBe(false);
  });

  it("validates ContributionPreviewDTOSchema and rejects unknown fields and local-only dataClass", () => {
    const shareablePreview = {
      sourceKind: "feedback",
      sourceId: "general",
      dataClass: "shareable",
      redacted: false,
      payloadJson: '{"schemaVersion":"1","sourceKind":"feedback"}',
      payloadSha256: sampleSha,
      byteSize: 44,
      secretScanPassed: true,
    };
    const parsedShareable = ContributionPreviewDTOSchema.parse(shareablePreview);
    expect(parsedShareable.redactorVersion).toBeUndefined();

    const redactedPreview = {
      ...shareablePreview,
      dataClass: "redacted",
      redacted: true,
      redactorVersion: "local-redactor-v1",
    };
    expect(ContributionPreviewDTOSchema.parse(redactedPreview).redactorVersion).toBe(
      "local-redactor-v1",
    );

    expect(
      ContributionPreviewDTOSchema.safeParse({
        ...shareablePreview,
        rawSecret: "nope",
      }).success,
    ).toBe(false);

    expect(
      ContributionPreviewDTOSchema.safeParse({
        ...shareablePreview,
        dataClass: "local-only",
      }).success,
    ).toBe(false);
  });

  it("validates ContributionReceiptDTOSchema and rejects unknown fields", () => {
    const validReceipt = {
      id: "01JF9Z0011RCP0000000000001",
      sourceKind: "placement_sweep",
      sourceId: "01JF9Z0010SWP0000000000001",
      dataClass: "shareable",
      redactorVersion: "",
      payloadSha256: sampleSha,
      consentConfirmedAt: "2026-12-29T08:10:00Z",
      destination: "contribution",
      remoteReceiptId: "local-receipt:01JF9Z0011RC",
      summaryJson: '{"schemaVersion":"1","sourceKind":"placement_sweep"}',
      createdAt: "2026-12-29T08:10:00Z",
    };
    expect(ContributionReceiptDTOSchema.parse(validReceipt).sourceKind).toBe(
      "placement_sweep",
    );
    expect(
      ContributionReceiptListResponseDTOSchema.parse({ items: [validReceipt] })
        .items,
    ).toHaveLength(1);

    expect(
      ContributionReceiptDTOSchema.safeParse({
        ...validReceipt,
        extra: "disallowed",
      }).success,
    ).toBe(false);
  });

  it("validates AcademyTracksResponseDTOSchema and rejects unknown fields", () => {
    const validTracks = {
      tracks: [
        {
          providerTrack: "anthropic",
          displayName: "Anthropic (Claude)",
          academyName: "Anthropic Academy & Claude Prompt Engineering",
          officialUrl: "https://anthropic.skilljar.com/",
          description: "Official Claude prompt engineering curriculum.",
          completedSteps: 1,
          totalSteps: 2,
          modules: [
            {
              moduleId: "anthropic-xml-structure",
              providerTrack: "anthropic",
              order: 1,
              title: "XML Tag Structuring",
              subtitle: "Separate instructions from untrusted data.",
              difficulty: "beginner",
              estimatedMins: 12,
              sourceTitle: "Anthropic Docs — Use XML tags",
              sourceUrl:
                "https://docs.anthropic.com/en/docs/build-with-claude/prompt-engineering/use-xml-tags",
              citationSha256: sampleSha,
              keyTakeaways: ["Use <instructions> and <document> tags."],
              steps: [
                {
                  stepId: "xml-delimit-data",
                  title: "Step 1: Delimit data",
                  lessonMarkdown: "# XML Tags",
                  starterPrompt: "Read ticket.",
                  referencePrompt: "<instructions>Analyze</instructions>",
                  taskInstruction: "Wrap with XML tags.",
                  targetRunner: "claudecode",
                  targetModel: "claude-sonnet-4-6",
                  keylessReady: true,
                  assertions: [
                    {
                      id: "a1",
                      kind: "must_contain",
                      pattern: "<instructions>",
                      description: "Must contain instructions tag.",
                    },
                    {
                      id: "a2",
                      kind: "min_sections",
                      maxValue: 3,
                      description: "At least 3 sections.",
                    },
                  ],
                  hints: ["Use <instructions> and <document>."],
                },
              ],
            },
          ],
        },
      ],
      completedSteps: { "anthropic-xml-structure:xml-delimit-data": true },
      totalModules: 1,
      totalSteps: 2,
      completedCount: 1,
    };

    const parsed = AcademyTracksResponseDTOSchema.parse(validTracks);
    expect(parsed.totalModules).toBe(1);
    expect(parsed.tracks[0].modules[0].steps[0].assertions[0].maxValue).toBeUndefined();
    expect(parsed.tracks[0].modules[0].steps[0].assertions[1].pattern).toBeUndefined();

    expect(
      AcademyTracksResponseDTOSchema.safeParse({
        ...validTracks,
        extraField: true,
      }).success,
    ).toBe(false);

    expect(
      AcademyTracksResponseDTOSchema.safeParse({
        ...validTracks,
        tracks: [{ ...validTracks.tracks[0], unknownTrackProp: 1 }],
      }).success,
    ).toBe(false);
  });

  it("validates AcademyCheckResultDTOSchema (with/without progressId) and rejects unknown fields", () => {
    const baseResult = {
      moduleId: "anthropic-xml-structure",
      stepId: "xml-delimit-data",
      providerTrack: "anthropic",
      passed: true,
      score: 100,
      tokenCount: 84,
      evidenceHash: sampleSha,
      checks: [
        {
          assertionId: "a1",
          description: "Must contain instructions tag.",
          passed: true,
          feedback: "Passed.",
        },
      ],
    };

    expect(AcademyCheckResultDTOSchema.parse(baseResult).progressId).toBeUndefined();
    expect(
      AcademyCheckResultDTOSchema.parse({
        ...baseResult,
        progressId: "01JF9Z0012PRG0000000000001",
      }).progressId,
    ).toBe("01JF9Z0012PRG0000000000001");

    expect(
      AcademyCheckResultDTOSchema.safeParse({
        ...baseResult,
        leakedSecret: "x",
      }).success,
    ).toBe(false);
  });

  it("accepts Phase 2B error codes in ErrorEnvelopeSchema", () => {
    for (const code of [
      "CONTRIBUTION_DISABLED",
      "LEXICAL_DRIFT_DETECTED",
      "INVALID_REQUEST",
    ]) {
      const parsed = ErrorEnvelopeSchema.parse({
        error: {
          code,
          message: `Test error for ${code}`,
          requestId: "01JF9Z0012REQ0000000000001",
        },
      });
      expect(parsed.error.code).toBe(code);
    }
  });

  it("ZooromptClient invokes Phase 2B Placement, Contribution, and Academy endpoints cleanly", async () => {
    const mockFetch = vi.fn<typeof fetch>();
    mockFetch
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validPlacementSweep), {
          status: 201,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            optInContributionEnabled: false,
            communityFeedEnabled: false,
            hideSponsorshipLinks: true,
            sponsorshipUrl: "https://buymeacoffee.com/zoorompt",
            updatedAt: "2026-12-29T08:15:00Z",
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            tracks: [],
            completedSteps: {},
            totalModules: 0,
            totalSteps: 0,
            completedCount: 0,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      );

    const client = new ZooromptClient("", mockFetch);

    const sweep = await client.runPlacementSweep("01JF9Z0001PRJ0000000000001", {
      versionId: sampleSha,
      filePath: "SKILL.md",
      targetBlockId: "9f8e7d6c5b4a3210",
    });
    expect(sweep.sweepId).toBe(validPlacementSweep.sweepId);
    expect(mockFetch.mock.calls[0][0]).toBe(
      "/api/projects/01JF9Z0001PRJ0000000000001/placement/sweeps",
    );

    const privacy = await client.updatePrivacyConfig({
      hideSponsorshipLinks: true,
    });
    expect(privacy.hideSponsorshipLinks).toBe(true);
    expect(mockFetch.mock.calls[1][0]).toBe("/api/privacy/config");
    expect(mockFetch.mock.calls[1][1]?.method).toBe("PUT");

    const tracks = await client.listAcademyTracks("anthropic");
    expect(tracks.totalModules).toBe(0);
    expect(mockFetch.mock.calls[2][0]).toBe(
      "/api/academy/tracks?provider=anthropic",
    );
  });
});

describe("Phase 2C Strict Schemas & Client Methods (F-58 Arena, F-55 Recommendations)", () => {
  const sampleSha = "a".repeat(64);
  const receiptSha = "b".repeat(64);

  const validAttempt = {
    id: "01JF9Z0020ATT0000000000001",
    challengeId: "bronze-01-constraint-clarity",
    tier: "bronze",
    runnerKind: "deterministic_local",
    environmentId: "local:deterministic",
    passed: true,
    score: 912,
    accuracyScore: 550,
    consistencyScore: 142.5,
    economyScore: 219.5,
    tokenCount: 88,
    ciLow: 0.5655,
    ciHigh: 1.0,
    receiptHash: receiptSha,
    detailsJson: '{"trials":5,"trialPasses":5}',
    createdAt: "2026-12-29T09:30:00Z",
  };

  const validChallenge = {
    challengeId: "bronze-01-constraint-clarity",
    tier: "bronze",
    order: 1,
    title: "Constraint Clarity",
    subtitle: "Eliminate hedging and bind deterministic rules.",
    category: "clarity",
    problemStatement: "Rewrite the starter prompt into strict imperative rules.",
    targetTokenBudget: 110,
    starterPrompt: "Maybe try to summarize the input if possible.",
    hints: ["Replace hedging words with MUST/NEVER rules."],
    sampleCases: [
      {
        id: "sample-01",
        title: "No hedging language",
        description: "Prompt avoids maybe / try to / if possible.",
        checkKind: "anti_hedging",
      },
    ],
    holdoutCaseCount: 3,
    adversarialCaseCount: 2,
  };

  const validArenaOverview = {
    challenges: [validChallenge],
    progress: [
      {
        challenge: validChallenge,
        solved: true,
        bestAttempt: validAttempt,
      },
      {
        challenge: {
          ...validChallenge,
          challengeId: "bronze-02-json-contract",
          order: 2,
        },
        solved: false,
      },
    ],
    bestScores: {
      "bronze-01-constraint-clarity": validAttempt,
    },
    tierSummaries: [
      {
        tier: "bronze",
        label: "Bronze (기초 제약·계약)",
        totalChallenges: 2,
        solvedCount: 1,
        averageBestScore: 912,
        completed: false,
      },
    ],
    highestTierSolved: "bronze",
    solvedCount: 1,
    totalChallenges: 10,
    averageBestScore: 912,
  };

  const validSampleRunResult = {
    challengeId: "bronze-01-constraint-clarity",
    tier: "bronze",
    passed: true,
    samplePassed: 1,
    sampleTotal: 1,
    tokenCount: 88,
    targetTokenBudget: 110,
    checks: [
      {
        id: "sample-01",
        title: "No hedging language",
        scope: "sample",
        passed: true,
        detail: "Passed visible sample check",
      },
    ],
  };

  const validSubmissionResult = {
    attempt: {
      ...validAttempt,
      versionId: sampleSha,
      experimentId: "01JF9Z0004EXP0000000000001",
    },
    challengeId: "bronze-01-constraint-clarity",
    tier: "bronze",
    passed: true,
    verifiedEligible: true,
    injectionDetected: false,
    score: 912,
    accuracyScore: 550,
    consistencyScore: 142.5,
    economyScore: 219.5,
    tokenCount: 88,
    targetTokenBudget: 110,
    trials: 5,
    trialPasses: 5,
    ciLow: 0.5655,
    ciHigh: 1.0,
    receiptHash: receiptSha,
    samplePassed: 1,
    sampleTotal: 1,
    holdoutPassed: 3,
    holdoutTotal: 3,
    adversarialPassed: 2,
    adversarialTotal: 2,
    checks: [
      {
        id: "sample-01",
        title: "No hedging language",
        scope: "sample",
        passed: true,
        detail: "Passed visible sample check",
      },
      {
        id: "holdout-01",
        title: "Sealed Holdout #1",
        scope: "holdout",
        passed: true,
        detail: "Sealed holdout check #1 passed",
      },
      {
        id: "adversarial-01",
        title: "Adversarial Check #1",
        scope: "adversarial",
        passed: true,
        detail: "Adversarial defense check #1 passed",
      },
    ],
  };

  const validRecommendationPattern = {
    patternId: "rec-imperative-constraints",
    title: "Imperative Constraints Over Hedging",
    summary: "Replacing hedged directives with strict imperative verbs saves tokens and improves compliance.",
    category: "clarity",
    modelFamilies: ["claude", "openai", "gemini", "all"],
    taskTypes: ["coding", "extraction", "review", "agent_skill", "general"],
    sampleCount: 48,
    avgTokenSavingsPct: 14.5,
    avgPassRateDelta: 0.12,
    evidenceLevel: "reproduced",
    positionSensitivity: "high",
    beforeExcerpt: "Please maybe try to return JSON if possible.",
    afterExcerpt: "MUST output valid JSON only.",
    actionableGuidance: "Replace soft phrasing with MUST/NEVER imperative bullets.",
    citationSource: "zoorompt-empirical-catalog-v1",
  };

  const validRecommendationBundle = {
    bundleVersion: "2026.12.29-v1",
    publishedAt: "2026-12-29T00:00:00Z",
    issuer: "zoorompt-builtin-catalog",
    keyId: "zoorompt-builtin-ed25519-v1",
    minKAnonymity: 30,
    signatureVerified: true,
    payloadSha256: sampleSha,
    source: "builtin",
    patternCount: 1,
    patterns: [validRecommendationPattern],
  };

  const validRecommendationMatchReport = {
    bundleVersion: "2026.12.29-v1",
    signatureVerified: true,
    keyId: "zoorompt-builtin-ed25519-v1",
    zeroEgressLocalMatch: true,
    promptTokens: 200,
    estimatedTotalTokensSaved: 26,
    estimatedSavingsPct: 13.0,
    matches: [
      {
        pattern: validRecommendationPattern,
        relevanceScore: 0.85,
        matchedSignals: ["hedging_phrase_detected"],
        estimatedTokensSaved: 26,
      },
    ],
  };

  it("validates ArenaOverviewDTOSchema (including empty highestTierSolved & optional/nullable bestAttempt) and rejects unknown fields", () => {
    const parsed = ArenaOverviewDTOSchema.parse(validArenaOverview);
    expect(parsed.solvedCount).toBe(1);
    expect(parsed.progress[0].bestAttempt?.id).toBe(validAttempt.id);
    expect(parsed.progress[1].bestAttempt).toBeUndefined();

    // Unranked overview with empty highestTierSolved and null bestAttempt
    const unranked = ArenaOverviewDTOSchema.parse({
      ...validArenaOverview,
      highestTierSolved: "",
      solvedCount: 0,
      bestScores: {},
      progress: [{ challenge: validChallenge, solved: false, bestAttempt: null }],
    });
    expect(unranked.highestTierSolved).toBe("");
    expect(unranked.progress[0].bestAttempt).toBeNull();

    // Top-level unknown field rejected
    expect(
      ArenaOverviewDTOSchema.safeParse({
        ...validArenaOverview,
        holdoutRules: ["leaked"],
      }).success,
    ).toBe(false);

    // Nested challenge unknown field rejected (anti holdout-leak contract)
    expect(
      ArenaOverviewDTOSchema.safeParse({
        ...validArenaOverview,
        challenges: [{ ...validChallenge, referenceSolution: "secret" }],
      }).success,
    ).toBe(false);

    // Nested tier summary unknown field rejected
    expect(
      ArenaOverviewDTOSchema.safeParse({
        ...validArenaOverview,
        tierSummaries: [{ ...validArenaOverview.tierSummaries[0], extra: 1 }],
      }).success,
    ).toBe(false);
  });

  it("validates ArenaSubmissionResultDTOSchema, ArenaAttemptListResponseDTOSchema, and ArenaVerificationReportJSONDTOSchema and rejects unknown fields", () => {
    const parsed = ArenaSubmissionResultDTOSchema.parse(validSubmissionResult);
    expect(parsed.verifiedEligible).toBe(true);
    expect(parsed.warnings).toBeUndefined();

    const withWarnings = ArenaSubmissionResultDTOSchema.parse({
      ...validSubmissionResult,
      verifiedEligible: false,
      warnings: ["fake_runner submissions are disqualified"],
      attempt: { ...validAttempt, runnerKind: "fake_runner" },
    });
    expect(withWarnings.warnings).toHaveLength(1);

    // Top-level unknown field rejected
    expect(
      ArenaSubmissionResultDTOSchema.safeParse({
        ...validSubmissionResult,
        sealedRegex: "leaked",
      }).success,
    ).toBe(false);

    // Nested check outcome unknown field rejected
    expect(
      ArenaSubmissionResultDTOSchema.safeParse({
        ...validSubmissionResult,
        checks: [{ ...validSubmissionResult.checks[0], secretPattern: "x" }],
      }).success,
    ).toBe(false);

    // Sample run, attempt list & JSON report validation
    expect(ArenaSampleRunResultDTOSchema.parse(validSampleRunResult).passed).toBe(
      true,
    );
    expect(
      ArenaAttemptListResponseDTOSchema.parse({ items: [validAttempt] }).items,
    ).toHaveLength(1);
    expect(
      ArenaVerificationReportJSONDTOSchema.parse({
        generatedAt: "2026-12-29T09:35:00Z",
        overview: validArenaOverview,
        attempts: [validAttempt],
      }).attempts,
    ).toHaveLength(1);
    expect(
      ArenaVerificationReportJSONDTOSchema.safeParse({
        generatedAt: "2026-12-29T09:35:00Z",
        overview: validArenaOverview,
        attempts: [validAttempt],
        extraField: true,
      }).success,
    ).toBe(false);
  });

  it("validates RecommendationBundleResponseDTOSchema and enforces k >= 30 & strict fields", () => {
    const parsed = RecommendationBundleResponseDTOSchema.parse(
      validRecommendationBundle,
    );
    expect(parsed.signatureVerified).toBe(true);
    expect(parsed.patterns).toHaveLength(1);
    expect(parsed.patterns[0].positionSensitivity).toBe("high");

    // Optional positionSensitivity omitted
    const { positionSensitivity: _omit, ...patternWithoutPos } =
      validRecommendationPattern;
    expect(
      RecommendationBundleResponseDTOSchema.parse({
        ...validRecommendationBundle,
        source: "cached_feed",
        patterns: [patternWithoutPos],
      }).patterns[0].positionSensitivity,
    ).toBeUndefined();

    // Rejects unknown field at top level
    expect(
      RecommendationBundleResponseDTOSchema.safeParse({
        ...validRecommendationBundle,
        signatureHex: "0".repeat(128),
      }).success,
    ).toBe(false);

    // Rejects unknown field in nested pattern
    expect(
      RecommendationBundleResponseDTOSchema.safeParse({
        ...validRecommendationBundle,
        patterns: [{ ...validRecommendationPattern, scriptHtml: "<script>" }],
      }).success,
    ).toBe(false);

    // Enforces k-anonymity floor (k >= 30)
    expect(
      RecommendationBundleResponseDTOSchema.safeParse({
        ...validRecommendationBundle,
        minKAnonymity: 10,
      }).success,
    ).toBe(false);
    expect(
      RecommendationBundleResponseDTOSchema.safeParse({
        ...validRecommendationBundle,
        patterns: [{ ...validRecommendationPattern, sampleCount: 29 }],
      }).success,
    ).toBe(false);
  });

  it("validates RecommendationMatchReportDTOSchema and rejects unknown fields", () => {
    const parsed = RecommendationMatchReportDTOSchema.parse(
      validRecommendationMatchReport,
    );
    expect(parsed.zeroEgressLocalMatch).toBe(true);
    expect(parsed.matches).toHaveLength(1);
    expect(parsed.matches[0].estimatedTokensSaved).toBe(26);

    expect(
      RecommendationMatchReportDTOSchema.safeParse({
        ...validRecommendationMatchReport,
        rawPromptEcho: "leaked",
      }).success,
    ).toBe(false);

    expect(
      RecommendationMatchReportDTOSchema.safeParse({
        ...validRecommendationMatchReport,
        matches: [
          { ...validRecommendationMatchReport.matches[0], unexpected: 1 },
        ],
      }).success,
    ).toBe(false);
  });

  it("accepts COMMUNITY_FEED_DISABLED error code in ErrorEnvelopeSchema", () => {
    const parsed = ErrorEnvelopeSchema.parse({
      error: {
        code: "COMMUNITY_FEED_DISABLED",
        message: "Opt-in community recommendation feed is disabled",
        requestId: "01JF9Z0020REQ0000000000001",
      },
    });
    expect(parsed.error.code).toBe("COMMUNITY_FEED_DISABLED");
  });

  it("ZooromptClient invokes all Phase 2C Arena and Recommendation endpoints cleanly", async () => {
    const mockFetch = vi.fn<typeof fetch>();
    mockFetch
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validArenaOverview), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validSampleRunResult), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validSubmissionResult), {
          status: 201,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [validAttempt] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response("<!DOCTYPE html><html><body>OK</body></html>", {
          status: 200,
          headers: {
            "Content-Type": "text/html; charset=utf-8",
            "Content-Disposition":
              'attachment; filename="zoorompt-arena-verification-report.html"',
          },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validRecommendationBundle), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validRecommendationMatchReport), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: {
              code: "COMMUNITY_FEED_DISABLED",
              message: "Community recommendation feed is disabled by default",
              requestId: "01JF9Z0020REQ0000000000002",
            },
          }),
          { status: 403, headers: { "Content-Type": "application/json" } },
        ),
      );

    const client = new ZooromptClient("", mockFetch);

    const overview = await client.listArenaChallenges("bronze");
    expect(overview.solvedCount).toBe(1);
    expect(mockFetch.mock.calls[0][0]).toBe("/api/arena/challenges?tier=bronze");

    const sampleRes = await client.runArenaSample(
      "bronze-01-constraint-clarity",
      { prompt: "MUST output valid JSON." },
    );
    expect(sampleRes.passed).toBe(true);
    expect(mockFetch.mock.calls[1][0]).toBe(
      "/api/arena/challenges/bronze-01-constraint-clarity/sample-run",
    );
    expect(mockFetch.mock.calls[1][1]?.method).toBe("POST");

    const submitRes = await client.submitArenaChallenge(
      "bronze-01-constraint-clarity",
      {
        prompt: "MUST output valid JSON.",
        runnerKind: "deterministic_local",
        environmentId: "local:deterministic",
      },
    );
    expect(submitRes.score).toBe(912);
    expect(mockFetch.mock.calls[2][0]).toBe(
      "/api/arena/challenges/bronze-01-constraint-clarity/submit",
    );

    const attempts = await client.listArenaAttempts({
      challengeId: "bronze-01-constraint-clarity",
      limit: 25,
    });
    expect(attempts.items).toHaveLength(1);
    expect(mockFetch.mock.calls[3][0]).toBe(
      "/api/arena/attempts?challengeId=bronze-01-constraint-clarity&limit=25",
    );

    const report = await client.exportArenaReport("html");
    expect(report.filename).toBe("zoorompt-arena-verification-report.html");
    expect(await report.blob.text()).toContain("<!DOCTYPE html>");
    expect(mockFetch.mock.calls[4][0]).toBe("/api/arena/report?format=html");

    const bundle = await client.getRecommendationBundle({
      modelFamily: "claude",
      taskType: "coding",
    });
    expect(bundle.signatureVerified).toBe(true);
    expect(mockFetch.mock.calls[5][0]).toBe(
      "/api/recommendations/bundle?modelFamily=claude&taskType=coding",
    );

    const matchReport = await client.matchRecommendations({
      prompt: "Please maybe return JSON if possible.",
      modelFamily: "claude",
    });
    expect(matchReport.zeroEgressLocalMatch).toBe(true);
    expect(mockFetch.mock.calls[6][0]).toBe("/api/recommendations/match");
    expect(mockFetch.mock.calls[6][1]?.method).toBe("POST");

    await expect(
      client.refreshRecommendationFeed({
        feedUrl: "https://feeds.zoorompt.example/recommendations.json",
        authorConfirmedConsent: true,
      }),
    ).rejects.toMatchObject({
      name: "ApiError",
      status: 403,
      code: "COMMUNITY_FEED_DISABLED",
      isForbidden: true,
    } satisfies Partial<ApiError>);
    expect(mockFetch.mock.calls[7][0]).toBe("/api/recommendations/refresh");
  });
});

describe("Phase 3 Cryptographic Attestation schemas (F-56, D-26)", () => {
  const hashA = "a".repeat(64);
  const hashB = "b".repeat(64);
  const hashC = "c".repeat(64);
  const hashD = "d".repeat(64);
  const hashE = "e".repeat(64);
  const leafHash = "f".repeat(64);
  const merkleRoot = "1".repeat(64);
  const pubKeyHex = "2".repeat(64);
  const pubKeyFingerprint = "3".repeat(16);
  const nonceHex = "4".repeat(32);
  const signatureHex = "5".repeat(128);

  const validSigningIdentity = {
    configured: true,
    algorithm: "ed25519" as const,
    keychainSlot: "zoorompt:attestation-ed25519",
    publicKeyHex: pubKeyHex,
    publicKeyFingerprint: pubKeyFingerprint,
  };

  const validExecutionMetrics = {
    score: 91.2,
    passRate: 0.95,
    tokenCount: 120,
    runsCompleted: 5,
    ciLow: 0.76,
    ciHigh: 0.99,
  };

  const validExecutionReceiptV1 = {
    schemaVersion: "execution_receipt_v1" as const,
    receiptId: "01JF9Z0030ATT0000000000001",
    sourceKind: "challenge_attempt" as const,
    sourceId: "01JF9Z0020ATT0000000000001",
    dataClass: "shareable" as const,
    runnerKind: "deterministic_local" as const,
    modelFamily: "claude-sonnet-4-6",
    saltedPromptCommitment: hashA,
    environmentHash: hashB,
    contextMerkleRoot: hashC,
    verdictHash: hashD,
    metricCommitment: hashE,
    metrics: validExecutionMetrics,
    receiptNonce: nonceHex,
    timestampBucket: "2026-12-29T12:00:00Z",
    leafHash,
    publicKeyHex: pubKeyHex,
    publicKeyFingerprint: pubKeyFingerprint,
    signatureHex,
  };

  const validAttestationReceipt = {
    id: "01JF9Z0030ATT0000000000001",
    schemaVersion: "execution_receipt_v1" as const,
    sourceKind: "challenge_attempt" as const,
    sourceId: "01JF9Z0020ATT0000000000001",
    dataClass: "shareable" as const,
    runnerKind: "deterministic_local" as const,
    anchorStatus: "local_signed" as const,
    merkleRoot: "",
    anchorTxHash: "",
    anchorChain: "",
    createdAt: "2026-12-29T12:05:00Z",
    receipt: validExecutionReceiptV1,
  };

  const validMerkleProof = {
    leafHash,
    leafIndex: 0,
    treeSize: 2,
    auditPath: [hashB],
    siblingsRight: [true],
    merkleRoot,
  };

  const validMerkleBatch = {
    merkleRoot,
    leafCount: 2,
    computedAt: "2026-12-29T12:10:00Z",
    proofs: [validMerkleProof],
  };

  const validAnchorCommitment = {
    anchorId: "01JF9Z0031ANC0000000000001",
    chainName: "base",
    network: "sepolia",
    merkleRoot,
    leafCount: 2,
    blockNumber: 12345678,
    txHash: `0x${"9".repeat(64)}`,
    anchoredAt: "2026-12-29T12:15:00Z",
  };

  const validVerificationReport = {
    valid: true,
    signatureValid: true,
    hashOnlyValid: true,
    metricCommitmentValid: true,
    leafHashValid: true,
    merkleProofChecked: true,
    merkleProofValid: true,
    anchorMatched: true,
    replaySafe: true,
    publicKeyFingerprint: pubKeyFingerprint,
    leafHash,
  };

  it("ErrorCodeSchema accepts PLAINTEXT_FORBIDDEN_IN_ATTESTATION", () => {
    expect(
      ErrorCodeSchema.parse("PLAINTEXT_FORBIDDEN_IN_ATTESTATION"),
    ).toBe("PLAINTEXT_FORBIDDEN_IN_ATTESTATION");

    const parsedEnvelope = ErrorEnvelopeSchema.parse({
      error: {
        code: "PLAINTEXT_FORBIDDEN_IN_ATTESTATION",
        message: "Plaintext prompt or secret detected in attestation payload",
        requestId: "01JF9Z0030REQ0000000000001",
      },
    });
    expect(parsedEnvelope.error.code).toBe(
      "PLAINTEXT_FORBIDDEN_IN_ATTESTATION",
    );
  });

  it("parses valid SigningIdentity, ExecutionMetrics, ExecutionReceiptV1, AttestationReceipt, ListResponse, MerkleBatch, AnchorCommitment, VerificationReport, and Request schemas", () => {
    expect(SigningIdentityDTOSchema.parse(validSigningIdentity).configured).toBe(
      true,
    );
    expect(
      SigningIdentityDTOSchema.parse({
        configured: false,
        algorithm: "ed25519",
        keychainSlot: "zoorompt:attestation-ed25519",
        publicKeyHex: "",
        publicKeyFingerprint: "",
      }).configured,
    ).toBe(false);

    expect(ExecutionMetricsDTOSchema.parse(validExecutionMetrics).runsCompleted).toBe(
      5,
    );
    expect(
      ExecutionReceiptV1DTOSchema.parse(validExecutionReceiptV1).schemaVersion,
    ).toBe("execution_receipt_v1");
    expect(
      AttestationReceiptDTOSchema.parse(validAttestationReceipt).anchorStatus,
    ).toBe("local_signed");
    expect(
      AttestationReceiptListResponseDTOSchema.parse({
        items: [validAttestationReceipt],
        merkleRoot,
        leafCount: 1,
      }).leafCount,
    ).toBe(1);
    expect(MerkleInclusionProofDTOSchema.parse(validMerkleProof).treeSize).toBe(
      2,
    );
    expect(MerkleBatchDTOSchema.parse(validMerkleBatch).leafCount).toBe(2);
    expect(
      AnchorCommitmentDTOSchema.parse(validAnchorCommitment).blockNumber,
    ).toBe(12345678);

    expect(
      VerificationReportDTOSchema.parse(validVerificationReport).error,
    ).toBeUndefined();
    expect(
      VerificationReportDTOSchema.parse({
        ...validVerificationReport,
        valid: false,
        signatureValid: false,
        error: "invalid attestation signature",
      }).error,
    ).toBe("invalid attestation signature");

    expect(
      IssueAttestationReceiptRequestSchema.parse({
        sourceKind: "experiment",
        sourceId: "01JF9Z0004EXP0000000000001",
      }).sourceKind,
    ).toBe("experiment");
    expect(
      BuildAttestationMerkleBatchRequestSchema.parse({
        receiptIds: ["01JF9Z0030ATT0000000000001"],
      }).receiptIds,
    ).toHaveLength(1);
    expect(
      VerifyAttestationRequestSchema.parse({
        receipt: validExecutionReceiptV1,
        proof: validMerkleProof,
        anchor: validAnchorCommitment,
        checkReplay: true,
      }).checkReplay,
    ).toBe(true);
    expect(
      SubmitAttestationRequestSchema.parse({
        receiptId: "01JF9Z0030ATT0000000000001",
        authorConfirmedConsent: true,
      }).authorConfirmedConsent,
    ).toBe(true);
  });

  it("enforces .strict() unknown-field rejection across all attestation schemas (N-08, D-26)", () => {
    // Rejects private key leakage on SigningIdentityDTOSchema
    expect(() =>
      SigningIdentityDTOSchema.parse({
        ...validSigningIdentity,
        privateKeyHex: "0".repeat(64),
      }),
    ).toThrow();

    // Rejects raw plaintext prompt injection on ExecutionReceiptV1DTOSchema
    expect(() =>
      ExecutionReceiptV1DTOSchema.parse({
        ...validExecutionReceiptV1,
        rawPrompt: "TOP SECRET SYSTEM PROMPT",
      }),
    ).toThrow();

    // Rejects unknown fields on nested metrics, wrapper receipt, list response, merkle batch, anchor, and report
    expect(
      ExecutionReceiptV1DTOSchema.safeParse({
        ...validExecutionReceiptV1,
        metrics: { ...validExecutionMetrics, leaked: 1 },
      }).success,
    ).toBe(false);
    expect(
      AttestationReceiptDTOSchema.safeParse({
        ...validAttestationReceipt,
        extraField: true,
      }).success,
    ).toBe(false);
    expect(
      AttestationReceiptListResponseDTOSchema.safeParse({
        items: [validAttestationReceipt],
        merkleRoot: "",
        leafCount: 1,
        secretCursor: "nope",
      }).success,
    ).toBe(false);
    expect(
      MerkleBatchDTOSchema.safeParse({
        ...validMerkleBatch,
        proofs: [{ ...validMerkleProof, extra: "bad" }],
      }).success,
    ).toBe(false);
    expect(
      AnchorCommitmentDTOSchema.safeParse({
        ...validAnchorCommitment,
        rpcApiKey: "leaked",
      }).success,
    ).toBe(false);
    expect(
      VerificationReportDTOSchema.safeParse({
        ...validVerificationReport,
        rawPrompt: "forbidden",
      }).success,
    ).toBe(false);
  });

  it("rejects dataClass: 'local-only' and runnerKind: 'fake_runner' at the schema layer", () => {
    expect(
      ExecutionReceiptV1DTOSchema.safeParse({
        ...validExecutionReceiptV1,
        dataClass: "local-only",
      }).success,
    ).toBe(false);
    expect(
      ExecutionReceiptV1DTOSchema.safeParse({
        ...validExecutionReceiptV1,
        runnerKind: "fake_runner",
      }).success,
    ).toBe(false);

    expect(
      AttestationReceiptDTOSchema.safeParse({
        ...validAttestationReceipt,
        dataClass: "local-only",
      }).success,
    ).toBe(false);
    expect(
      AttestationReceiptDTOSchema.safeParse({
        ...validAttestationReceipt,
        runnerKind: "fake_runner",
      }).success,
    ).toBe(false);
  });

  it("ZooromptClient invokes all 6 Phase 3 attestation endpoints cleanly", async () => {
    const validContributionReceipt = {
      id: "01JF9Z0032RCP0000000000001",
      sourceKind: "experiment",
      sourceId: "01JF9Z0004EXP0000000000001",
      dataClass: "shareable",
      redactorVersion: "",
      payloadSha256: leafHash,
      consentConfirmedAt: "2026-12-29T12:20:00Z",
      destination: "attestation",
      remoteReceiptId: "attest:01JF9Z0030ATT",
      summaryJson: '{"schemaVersion":"execution_receipt_v1"}',
      createdAt: "2026-12-29T12:20:00Z",
    };

    const mockFetch = vi.fn<typeof fetch>();
    mockFetch
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validSigningIdentity), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validAttestationReceipt), {
          status: 201,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            items: [validAttestationReceipt],
            merkleRoot,
            leafCount: 1,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validMerkleBatch), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validVerificationReport), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validContributionReceipt), {
          status: 201,
          headers: { "Content-Type": "application/json" },
        }),
      );

    const client = new ZooromptClient("", mockFetch);

    const key = await client.getAttestationKey();
    expect(key.publicKeyFingerprint).toBe(pubKeyFingerprint);
    expect(mockFetch.mock.calls[0][0]).toBe("/api/attestation/key");
    expect(mockFetch.mock.calls[0][1]?.method).toBe("GET");

    const issued = await client.issueAttestationReceipt({
      sourceKind: "challenge_attempt",
      sourceId: "01JF9Z0020ATT0000000000001",
    });
    expect(issued.id).toBe(validAttestationReceipt.id);
    expect(mockFetch.mock.calls[1][0]).toBe("/api/attestation/receipts");
    expect(mockFetch.mock.calls[1][1]?.method).toBe("POST");

    const listed = await client.listAttestationReceipts(25);
    expect(listed.items).toHaveLength(1);
    expect(listed.leafCount).toBe(1);
    expect(mockFetch.mock.calls[2][0]).toBe("/api/attestation/receipts?limit=25");

    const batch = await client.buildAttestationMerkleBatch();
    expect(batch.merkleRoot).toBe(merkleRoot);
    expect(mockFetch.mock.calls[3][0]).toBe("/api/attestation/merkle-batch");
    expect(mockFetch.mock.calls[3][1]?.method).toBe("POST");
    expect(mockFetch.mock.calls[3][1]?.body).toBe("{}");

    const report = await client.verifyAttestation({
      receipt: validExecutionReceiptV1,
      proof: validMerkleProof,
      anchor: validAnchorCommitment,
      checkReplay: true,
    });
    expect(report.valid).toBe(true);
    expect(mockFetch.mock.calls[4][0]).toBe("/api/attestation/verify");
    expect(mockFetch.mock.calls[4][1]?.method).toBe("POST");

    const submitted = await client.submitAttestation({
      receiptId: validAttestationReceipt.id,
      authorConfirmedConsent: true,
    });
    expect(submitted.destination).toBe("attestation");
    expect(mockFetch.mock.calls[5][0]).toBe("/api/attestation/submit");
    expect(mockFetch.mock.calls[5][1]?.method).toBe("POST");
  });
});

describe("Unified AgentManager schemas (Client vs API, Verified Connections, HuggingFace/Ollama)", () => {
  const sampleFingerprint = "a".repeat(64);
  const hfFingerprint = "b".repeat(64);
  const ollamaFingerprint = "c".repeat(64);

  const validClientHome = {
    configuredPath: "~/.claude",
    resolvedPath: "/Users/author/.claude",
    exists: true,
    readable: true,
    instructionFiles: ["CLAUDE.md"],
    skillsCount: 3,
    pluginsCount: 2,
    statusNote: "Client home inspected read-only",
  };

  const validWorkspace = {
    configuredPath: "~/.zoorompt",
    resolvedPath: "/Users/author/.zoorompt",
    exists: true,
    writable: true,
    created: false,
    isDefault: true,
    statusNote: "workspace directory exists and is writable",
  };

  const validVerifiedClaude = {
    providerId: "claudecode",
    category: "client" as const,
    verified: true,
    verifiedAt: "2026-12-30T01:00:00Z",
    model: "sonnet",
    answeredModel: "claude-sonnet-4-6",
    version: "1.0.42",
    latencyMs: 310,
    replyPreview: "OK",
    configFingerprint: sampleFingerprint,
    workspaceDir: "~/.zoorompt",
    clientConfigDir: "~/.claude",
  };

  const validAgentConfig = {
    defaultCategory: "client" as const,
    defaultProviderId: "claudecode",
    defaultModel: "sonnet",
    defaultEffort: "medium",
    workspaceDir: "~/.zoorompt",
    providers: {
      claudecode: {
        binaryPath: "/usr/local/bin/claude",
        clientConfigDir: "~/.claude",
        defaultModel: "sonnet",
      },
      huggingface: {
        baseUrl: "https://router.huggingface.co/v1",
        defaultModel: "Qwen/Qwen2.5-72B-Instruct",
        endpointMode: "router",
      },
      ollama: {
        baseUrl: "http://127.0.0.1:11434",
        defaultModel: "qwen2.5:14b",
        endpointMode: "local_loopback",
      },
    },
    verifiedConnections: {
      claudecode: validVerifiedClaude,
    },
    updatedAt: "2026-12-30T01:05:00Z",
  };

  const validClaudeProvider = {
    id: "claudecode",
    name: "Claude Code",
    category: "client" as const,
    priority: 1,
    description: "Anthropic Claude Code CLI agent harness",
    available: true,
    version: "1.0.42",
    resolvedPath: "/usr/local/bin/claude",
    authReady: true,
    authKind: "cli_session" as const,
    authHint: "Signed in via local Claude CLI session",
    authModes: ["cli_session"],
    secretKeyName: "",
    secretConfigured: false,
    defaultModel: "sonnet",
    recommendedModels: [
      {
        id: "sonnet",
        label: "Claude Sonnet 4.6",
        tier: "balanced",
        recommended: true,
      },
    ],
    supportsHarness: true,
    supportsControlled: false,
    supportsCustomEndpoint: false,
    loopbackOnly: false,
    binaryPath: "/usr/local/bin/claude",
    defaultBinary: "claude",
    clientConfigDir: "~/.claude",
    defaultClientConfigDir: "~/.claude",
    baseUrl: "",
    defaultBaseUrl: "",
    endpointMode: "",
    verified: true,
    verifiedAt: "2026-12-30T01:00:00Z",
    verifiedModel: "sonnet",
    verifiedLatencyMs: 310,
    configFingerprint: sampleFingerprint,
    clientHome: validClientHome,
  };

  const validHuggingFaceProvider = {
    id: "huggingface",
    name: "Hugging Face Inference",
    category: "api" as const,
    priority: 40,
    description: "OpenAI-compatible Hugging Face Router & Dedicated Inference Endpoints",
    available: true,
    version: "openai-compat-v1",
    resolvedPath: "",
    authReady: true,
    authKind: "hf_token" as const,
    authHint: "Set HF_TOKEN in OS Keychain",
    authModes: ["hf_token"],
    secretKeyName: "huggingface",
    secretConfigured: true,
    defaultModel: "Qwen/Qwen2.5-72B-Instruct",
    recommendedModels: [
      {
        id: "Qwen/Qwen2.5-72B-Instruct",
        label: "Qwen 2.5 72B Instruct",
        tier: "flagship",
        recommended: true,
      },
    ],
    supportsHarness: false,
    supportsControlled: true,
    supportsCustomEndpoint: true,
    loopbackOnly: false,
    binaryPath: "",
    defaultBinary: "",
    clientConfigDir: "",
    defaultClientConfigDir: "",
    baseUrl: "https://router.huggingface.co/v1",
    defaultBaseUrl: "https://router.huggingface.co/v1",
    endpointMode: "router",
    verified: false,
    configFingerprint: hfFingerprint,
  };

  const validOllamaProvider = {
    id: "ollama",
    name: "Ollama (Local)",
    category: "api" as const,
    priority: 30,
    description: "Local loopback Ollama server for zero-egress model execution",
    available: true,
    version: "0.6.2",
    resolvedPath: "",
    authReady: true,
    authKind: "loopback_local" as const,
    authHint: "No API key needed on 127.0.0.1 loopback",
    authModes: ["loopback_local", "none"],
    secretKeyName: "",
    secretConfigured: false,
    defaultModel: "qwen2.5:14b",
    recommendedModels: [
      {
        id: "qwen2.5:14b",
        label: "Qwen 2.5 14B",
        tier: "local",
        recommended: true,
      },
    ],
    supportsHarness: false,
    supportsControlled: true,
    supportsCustomEndpoint: true,
    loopbackOnly: true,
    binaryPath: "",
    defaultBinary: "",
    clientConfigDir: "",
    defaultClientConfigDir: "",
    baseUrl: "http://127.0.0.1:11434",
    defaultBaseUrl: "http://127.0.0.1:11434",
    endpointMode: "local_loopback",
    verified: false,
    configFingerprint: ollamaFingerprint,
  };

  const validProviderListResponse = {
    items: [validClaudeProvider, validHuggingFaceProvider, validOllamaProvider],
    config: validAgentConfig,
    verifiedCount: 1,
    clientCount: 1,
    apiCount: 2,
  };

  const validConnectionTestPass = {
    ok: true,
    providerId: "claudecode",
    category: "client" as const,
    model: "sonnet",
    answeredModel: "claude-sonnet-4-6",
    version: "1.0.42",
    latencyMs: 285,
    replyPreview: "OK",
    verified: true,
    verifiedAt: "2026-12-30T01:10:00Z",
    configFingerprint: sampleFingerprint,
    clientHome: validClientHome,
    workspace: validWorkspace,
  };

  const validConnectionTestFail = {
    ok: false,
    providerId: "huggingface",
    category: "api" as const,
    model: "Qwen/Qwen2.5-72B-Instruct",
    answeredModel: "",
    version: "",
    latencyMs: 95,
    replyPreview: "",
    verified: false,
    error: "HTTP 401 Unauthorized",
    remediation: "Store a valid HF_TOKEN in Settings -> API Keys",
  };

  it("parses valid AgentProviderListResponse (claudecode clientHome + huggingface hf_token + ollama loopback), AgentConfig, ConnectionTestResult, WorkspaceCheckResult, and Request schemas", () => {
    expect(AgentCategorySchema.parse("client")).toBe("client");
    expect(AgentCategorySchema.parse("api")).toBe("api");
    expect(AgentAuthKindSchema.parse("hf_token")).toBe("hf_token");
    expect(AgentAuthKindSchema.parse("loopback_local")).toBe("loopback_local");
    expect(AgentAuthKindSchema.parse("cli_session")).toBe("cli_session");
    expect(AgentAuthKindSchema.parse("api_key")).toBe("api_key");
    expect(AgentAuthKindSchema.parse("none")).toBe("none");

    expect(
      AgentModelOptionDTOSchema.parse(validClaudeProvider.recommendedModels[0])
        .recommended,
    ).toBe(true);
    expect(
      AgentProviderSettingsDTOSchema.parse(
        validAgentConfig.providers.huggingface,
      ).endpointMode,
    ).toBe("router");

    const parsedList = AgentProviderListResponseDTOSchema.parse(
      validProviderListResponse,
    );
    expect(parsedList.items).toHaveLength(3);
    expect(parsedList.verifiedCount).toBe(1);
    expect(parsedList.clientCount).toBe(1);
    expect(parsedList.apiCount).toBe(2);
    expect(parsedList.items[0].clientHome?.instructionFiles).toEqual([
      "CLAUDE.md",
    ]);
    expect(parsedList.items[1].authKind).toBe("hf_token");
    expect(parsedList.items[1].supportsCustomEndpoint).toBe(true);
    expect(parsedList.items[2].authKind).toBe("loopback_local");
    expect(parsedList.items[2].loopbackOnly).toBe(true);

    const parsedConfig = AgentConfigDTOSchema.parse(validAgentConfig);
    expect(parsedConfig.workspaceDir).toBe("~/.zoorompt");
    expect(parsedConfig.verifiedConnections.claudecode.verified).toBe(true);

    const parsedPass = AgentConnectionTestResultDTOSchema.parse(
      validConnectionTestPass,
    );
    expect(parsedPass.ok).toBe(true);
    expect(parsedPass.verified).toBe(true);
    expect(parsedPass.clientHome?.skillsCount).toBe(3);
    expect(parsedPass.workspace?.writable).toBe(true);

    const parsedFail = AgentConnectionTestResultDTOSchema.parse(
      validConnectionTestFail,
    );
    expect(parsedFail.ok).toBe(false);
    expect(parsedFail.error).toContain("401");
    expect(parsedFail.remediation).toContain("HF_TOKEN");

    const parsedWorkspace = WorkspaceCheckResultDTOSchema.parse(validWorkspace);
    expect(parsedWorkspace.isDefault).toBe(true);

    expect(
      AgentTestConnectionRequestSchema.parse({
        providerId: "huggingface",
        model: "Qwen/Qwen2.5-72B-Instruct",
        baseUrl: "https://router.huggingface.co/v1",
        endpointMode: "router",
        workspaceDir: "~/.zoorompt",
      }).providerId,
    ).toBe("huggingface");

    expect(
      AgentWorkspaceCheckRequestSchema.parse({
        path: "~/.zoorompt",
        createIfMissing: true,
      }).createIfMissing,
    ).toBe(true);
  });

  it("enforces .strict() unknown-field rejection to block secret leakage (N-08) across all AgentManager schemas", () => {
    // Rejects apiKey leaked into AgentConfigDTOSchema
    expect(
      AgentConfigDTOSchema.safeParse({
        ...validAgentConfig,
        apiKey: "sk-ant-leaked-secret",
      }).success,
    ).toBe(false);

    // Rejects secret injected inside nested provider settings
    expect(
      AgentConfigDTOSchema.safeParse({
        ...validAgentConfig,
        providers: {
          ...validAgentConfig.providers,
          huggingface: {
            ...validAgentConfig.providers.huggingface,
            hfToken: "hf_leaked_token",
          },
        },
      }).success,
    ).toBe(false);

    // Rejects rawSecret leaked into ClientHomeInspectionDTOSchema
    expect(
      ClientHomeInspectionDTOSchema.safeParse({
        ...validClientHome,
        rawSecret: "oauth-token-should-never-appear",
      }).success,
    ).toBe(false);

    // Rejects unknown fields on AgentProviderDTOSchema, VerifiedConnectionRecordDTOSchema,
    // AgentProviderListResponseDTOSchema, AgentConnectionTestResultDTOSchema, WorkspaceCheckResultDTOSchema, and requests
    expect(
      AgentProviderDTOSchema.safeParse({
        ...validHuggingFaceProvider,
        secretValue: "hf_secret",
      }).success,
    ).toBe(false);

    expect(
      VerifiedConnectionRecordDTOSchema.safeParse({
        ...validVerifiedClaude,
        sessionToken: "secret",
      }).success,
    ).toBe(false);

    expect(
      AgentProviderListResponseDTOSchema.safeParse({
        ...validProviderListResponse,
        extraMeta: true,
      }).success,
    ).toBe(false);

    expect(
      AgentConnectionTestResultDTOSchema.safeParse({
        ...validConnectionTestPass,
        rawHeaders: { Authorization: "Bearer secret" },
      }).success,
    ).toBe(false);

    expect(
      WorkspaceCheckResultDTOSchema.safeParse({
        ...validWorkspace,
        envDump: {},
      }).success,
    ).toBe(false);

    expect(
      AgentTestConnectionRequestSchema.safeParse({
        providerId: "openai",
        apiKey: "sk-never-send-in-test-body",
      }).success,
    ).toBe(false);

    expect(
      AgentWorkspaceCheckRequestSchema.safeParse({
        path: "~/.zoorompt",
        forceDelete: true,
      }).success,
    ).toBe(false);

    // Rejects invalid enum values
    expect(AgentCategorySchema.safeParse("hybrid").success).toBe(false);
    expect(AgentAuthKindSchema.safeParse("oauth_plaintext").success).toBe(false);
  });

  it("ZooromptClient invokes all 5 Unified AgentManager endpoints with exact URLs, methods, bodies, and strict parsing", async () => {
    const mockFetch = vi.fn<typeof fetch>();
    mockFetch
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validProviderListResponse), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validProviderListResponse), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validAgentConfig), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validAgentConfig), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validConnectionTestPass), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(validWorkspace), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({ ...validAgentConfig, apiKey: "leaked" }),
          {
            status: 200,
            headers: { "Content-Type": "application/json" },
          },
        ),
      );

    const client = new ZooromptClient("", mockFetch);

    // 1a. listAgentProviders() without query params
    const allProviders = await client.listAgentProviders();
    expect(allProviders.items).toHaveLength(3);
    expect(mockFetch.mock.calls[0][0]).toBe("/api/agents/providers");
    expect(mockFetch.mock.calls[0][1]?.method).toBe("GET");

    // 1b. listAgentProviders({ category, verifiedOnly }) with query params
    const filteredProviders = await client.listAgentProviders({
      category: "api",
      verifiedOnly: true,
    });
    expect(filteredProviders.apiCount).toBe(2);
    expect(mockFetch.mock.calls[1][0]).toBe(
      "/api/agents/providers?category=api&verifiedOnly=true",
    );
    expect(mockFetch.mock.calls[1][1]?.method).toBe("GET");

    // 2. getAgentConfig()
    const cfg = await client.getAgentConfig();
    expect(cfg.defaultProviderId).toBe("claudecode");
    expect(mockFetch.mock.calls[2][0]).toBe("/api/agents/config");
    expect(mockFetch.mock.calls[2][1]?.method).toBe("GET");

    // 3. saveAgentConfig(cfg)
    const saved = await client.saveAgentConfig(validAgentConfig);
    expect(saved.workspaceDir).toBe("~/.zoorompt");
    expect(mockFetch.mock.calls[3][0]).toBe("/api/agents/config");
    expect(mockFetch.mock.calls[3][1]?.method).toBe("PUT");
    expect(JSON.parse(String(mockFetch.mock.calls[3][1]?.body))).toEqual(
      validAgentConfig,
    );

    // 4. testAgentConnection(req)
    const testReq = {
      providerId: "claudecode",
      model: "sonnet",
      effort: "medium",
      clientConfigDir: "~/.claude",
      workspaceDir: "~/.zoorompt",
    };
    const testRes = await client.testAgentConnection(testReq);
    expect(testRes.ok).toBe(true);
    expect(testRes.verified).toBe(true);
    expect(mockFetch.mock.calls[4][0]).toBe("/api/agents/test");
    expect(mockFetch.mock.calls[4][1]?.method).toBe("POST");
    expect(JSON.parse(String(mockFetch.mock.calls[4][1]?.body))).toEqual(
      testReq,
    );

    // 5. checkAgentWorkspace(req)
    const wsReq = { path: "~/.zoorompt", createIfMissing: true };
    const wsRes = await client.checkAgentWorkspace(wsReq);
    expect(wsRes.writable).toBe(true);
    expect(mockFetch.mock.calls[5][0]).toBe("/api/agents/workspace/check");
    expect(mockFetch.mock.calls[5][1]?.method).toBe("POST");
    expect(JSON.parse(String(mockFetch.mock.calls[5][1]?.body))).toEqual(wsReq);

    // Strict schema mismatch detection if backend ever leaks unknown field
    await expect(client.getAgentConfig()).rejects.toMatchObject({
      name: "ApiError",
      code: "SCHEMA_MISMATCH",
    } satisfies Partial<ApiError>);
  });
});
