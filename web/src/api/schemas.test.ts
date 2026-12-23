import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it, vi } from "vitest";
import { ApiError, ZooromptClient } from "./client";
import {
  AuthExchangeResponseSchema,
  BlindPairDTOSchema,
  ErrorEnvelopeSchema,
  HealthResponseSchema,
  PluginScanReportDTOSchema,
  ProjectsVersionsFixtureSchema,
  ReviewAndClaimsFixtureSchema,
  RuleEvidenceSummaryDTOSchema,
  SyncedDiffBundleDTOSchema,
  SystemAndPluginsFixtureSchema,
  TimelineAndContextFixtureSchema,
  UICardDTOSchema,
  ULIDSchema,
  WSClientMessagesFixtureSchema,
  WSEventEnvelopeSchema,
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
