import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { extractAndStripAuthCode } from "../authBootstrap";
import { BrandMark, VerifiedStamp } from "../components/BrandMark";
import {
  DeclarativeUICards,
  sanitizeCardText,
  sanitizeUICard,
} from "../components/DeclarativeUICards";
import { SandboxedArtifactFrame } from "../components/SandboxedArtifactFrame";
import { UnifiedNavRail } from "../components/UnifiedNavRail";
import { BlindVoteModal } from "../views/BlindVoteModal";
import { computeFisherPowerEstimate } from "../views/EditorPlaygroundView";
import { filterChangeUnits } from "../views/SyncedDiffTimelineView";
import {
  bootReducer,
  createInitialBootState,
  isWorkspaceAuthorized,
} from "./bootReducer";
import {
  DEMO_BLIND_PAIR,
  DEMO_EXPERIMENTS,
  DEMO_PROJECTS,
  DEMO_SYNCED_DIFF,
  DEMO_VERSIONS,
} from "./demoFixtures";
import {
  createInitialWorkspaceState,
  resolveInitialNav,
  workspaceReducer,
} from "./workspaceReducer";

describe("Bootstrap #code Extraction & Stripping (D-18, RT-01)", () => {
  it("extracts #code and immediately strips fragment via history.replaceState before any network call", () => {
    const replaceState = vi.fn();
    const code = extractAndStripAuthCode(
      { hash: "#code=abcdef0123456789abcdef0123456789", pathname: "/", search: "?tab=1" },
      { replaceState },
    );

    expect(code).toBe("abcdef0123456789abcdef0123456789");
    expect(replaceState).toHaveBeenCalledTimes(1);
    expect(replaceState).toHaveBeenCalledWith(null, "", "/?tab=1");
  });

  it("returns null and does not call replaceState when no #code fragment exists", () => {
    const replaceState = vi.fn();
    const code = extractAndStripAuthCode(
      { hash: "", pathname: "/", search: "" },
      { replaceState },
    );
    expect(code).toBeNull();
    expect(replaceState).not.toHaveBeenCalled();
  });
});

describe("Boot Auth Discriminated-Union State Machine (bootReducer)", () => {
  const caps = {
    redactorInstalled: false,
    localModelsAvailable: true,
    keychainAvailable: true,
    offlineMode: false,
  };

  it("transitions deterministically boot_extract_code -> exchanging_cookie -> ws_authenticating -> ready -> reconnecting -> ready", () => {
    let s = createInitialBootState(true);
    expect(s.status).toBe("boot_extract_code");
    expect(isWorkspaceAuthorized(s)).toBe(false);

    s = bootReducer(s, { type: "START_EXCHANGE" });
    expect(s.status).toBe("exchanging_cookie");
    expect(isWorkspaceAuthorized(s)).toBe(false);

    s = bootReducer(s, {
      type: "EXCHANGE_SUCCEEDED",
      wsTicket: "01JF9Z0002WST0000000000001-ticket",
      serverVersion: "0.1.0",
      capabilities: caps,
    });
    expect(s.status).toBe("ws_authenticating");
    expect(isWorkspaceAuthorized(s)).toBe(false);

    s = bootReducer(s, {
      type: "WS_AUTH_OK",
      sessionId: "01JF9Z0002SES0000000000001",
    });
    expect(s.status).toBe("ready");
    expect(isWorkspaceAuthorized(s)).toBe(true);

    s = bootReducer(s, { type: "WS_DISCONNECTED", lastSeq: 12 });
    expect(s.status).toBe("reconnecting");
    if (s.status === "reconnecting") {
      expect(s.lastSeq).toBe(12);
    }
    expect(isWorkspaceAuthorized(s)).toBe(true);

    s = bootReducer(s, {
      type: "WS_AUTH_OK",
      sessionId: "01JF9Z0002SES0000000000002",
    });
    expect(s.status).toBe("ready");
  });

  it("transitions to auth_error on rejected or replayed #code", () => {
    let s = createInitialBootState(true);
    s = bootReducer(s, { type: "START_EXCHANGE" });
    s = bootReducer(s, {
      type: "AUTH_FAILED",
      code: "AUTH_CODE_INVALID",
      message: "One-time code already consumed",
      recoverable: false,
    });
    expect(s.status).toBe("auth_error");
    expect(isWorkspaceAuthorized(s)).toBe(false);
  });
});

describe("Workspace State Machine, State-Aware Entry & Offline Degradation", () => {
  it("implements state-aware entry: <=1 version opens editor, >=2 versions or >=1 experiment opens timeline", () => {
    expect(resolveInitialNav(0, 0)).toBe("editor");
    expect(resolveInitialNav(1, 0)).toBe("editor");
    expect(resolveInitialNav(2, 0)).toBe("timeline");
    expect(resolveInitialNav(1, 1)).toBe("timeline");

    // Hydrate with 1 version & 0 experiments -> editor
    let state = createInitialWorkspaceState();
    state = workspaceReducer(state, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: [DEMO_VERSIONS[0]],
      experiments: [],
    });
    expect(state.nav).toBe("editor");

    // Hydrate with 2 versions -> timeline
    let state2 = createInitialWorkspaceState();
    state2 = workspaceReducer(state2, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: DEMO_VERSIONS,
      experiments: DEMO_EXPERIMENTS,
    });
    expect(state2.nav).toBe("timeline");
  });

  it("toggles collapsible rail, explorer, inspector, and cycles themes", () => {
    let s = createInitialWorkspaceState();
    expect(s.railCollapsed).toBe(true);
    s = workspaceReducer(s, { type: "TOGGLE_RAIL" });
    expect(s.railCollapsed).toBe(false);
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
    expect(s.explorerOpen).toBe(false);
    s = workspaceReducer(s, { type: "TOGGLE_INSPECTOR" });
    expect(s.inspectorOpen).toBe(false);

    expect(s.theme).toBe("auto");
    s = workspaceReducer(s, { type: "CYCLE_THEME" });
    expect(s.theme).toBe("light");
    s = workspaceReducer(s, { type: "CYCLE_THEME" });
    expect(s.theme).toBe("dark");
    s = workspaceReducer(s, { type: "CYCLE_THEME" });
    expect(s.theme).toBe("auto");
  });

  it("handles INF-14 offline / keyless degradation cleanly", () => {
    let s = createInitialWorkspaceState();
    s = workspaceReducer(s, {
      type: "SET_CAPABILITIES",
      capabilities: {
        redactorInstalled: false,
        localModelsAvailable: true,
        keychainAvailable: false,
        offlineMode: false,
      },
    });
    expect(s.offlineMode).toBe(true);
  });

  it("updates telemetry & alerts on WS events and Emergency Stop (INF-04)", () => {
    let s = createInitialWorkspaceState();
    s = workspaceReducer(s, {
      type: "WS_EVENT_RECEIVED",
      event: {
        type: "experiment.status",
        seq: 1002,
        at: "2026-12-22T14:00:10Z",
        payload: {
          experimentId: "01JF9Z0004EXP0000000000001",
          status: "running",
          reason: "started",
          completedRuns: 2,
          totalRuns: 6,
          spentUsd: 0.042,
          costCap: 1.0,
        },
      },
    });
    expect(s.lastSeq).toBe(1002);
    expect(s.activeRun?.completedRuns).toBe(2);

    s = workspaceReducer(s, {
      type: "WS_EVENT_RECEIVED",
      event: {
        type: "security.alert",
        seq: 1009,
        at: "2026-12-22T14:01:00Z",
        payload: {
          code: "PLUGIN_INTEGRITY_FAILED",
          pluginId: "com.example.tampered",
          message: "tree_sha256 mismatch (-32008)",
          auditSeq: 518,
        },
      },
    });
    expect(s.securityAlerts).toHaveLength(1);
    expect(s.auditCount).toBe(518);

    s = workspaceReducer(s, { type: "EMERGENCY_STOP_TRIGGERED" });
    expect(s.emergencyStopActive).toBe(true);
    expect(s.activeRun?.status).toBe("cancelled");
  });

  it("computes INF-05 Fisher power estimate and INF-10 diff noise filtering", () => {
    expect(computeFisherPowerEstimate(3).poweredFor05).toBe(false);
    expect(computeFisherPowerEstimate(4).poweredFor05).toBe(true);
    expect(computeFisherPowerEstimate(5).minPValue).toBeLessThan(0.05);

    const substantive = filterChangeUnits(
      DEMO_SYNCED_DIFF.changeUnits,
      "substantive",
    );
    expect(substantive.some((u) => u.kind === "format")).toBe(false);
    expect(substantive).toHaveLength(5);

    const wordSentence = filterChangeUnits(
      DEMO_SYNCED_DIFF.changeUnits,
      "word_sentence",
    );
    expect(wordSentence.every((u) => u.scope !== "structure")).toBe(true);
  });
});

describe("Frontend Security Guards & Design Parity (RT-03, N-10, F-13, V-20)", () => {
  it("DeclarativeUICards strips <script>, event handlers, <img>, and external URLs (RT-03)", () => {
    const hostileInput =
      'Hello <script>alert("xss")</script> ![beacon](https://evil.example/track.png) <img src="https://evil.example/x.gif" onerror="fetch(1)"/> [click](javascript:alert(2)) **safe** `code`';
    const cleaned = sanitizeCardText(hostileInput);

    expect(cleaned).not.toContain("<script");
    expect(cleaned).not.toContain("alert(");
    expect(cleaned).not.toContain("<img");
    expect(cleaned).not.toContain("onerror");
    expect(cleaned).not.toContain("https://evil.example");
    expect(cleaned).not.toContain("javascript:");
    expect(cleaned).toContain("**safe**");

    const hostileCard = sanitizeUICard({
      kind: "markdown-sanitized",
      title: "Card <script>evil()</script>",
      body: hostileInput,
    });
    const html = renderToStaticMarkup(
      React.createElement(DeclarativeUICards, { cards: [hostileCard] }),
    );
    expect(html).not.toContain("<script");
    expect(html).not.toContain("<img");
    expect(html).not.toContain("https://evil.example");
    expect(html).not.toContain("javascript:");
    expect(html).toContain("<strong>safe</strong>");
    expect(html).toContain('<code class="mono">code</code>');
  });

  it("SandboxedArtifactFrame enforces opaque sandbox='' with zero allow-scripts/allow-same-origin (N-10, RT-03)", () => {
    const html = renderToStaticMarkup(
      React.createElement(SandboxedArtifactFrame, {
        title: "xss_artifact.html",
        content: "<script>alert(1)</script><p>artifact</p>",
      }),
    );
    expect(html).toContain('sandbox=""');
    expect(html).toContain('referrerPolicy="no-referrer"');
    expect(html).not.toContain("allow-scripts");
    expect(html).not.toContain("allow-same-origin");
  });

  it("BlindVoteModal renders zero arm names or version labels in DOM (F-13)", () => {
    const html = renderToStaticMarkup(
      React.createElement(BlindVoteModal, {
        open: true,
        pair: DEMO_BLIND_PAIR,
        onVote: () => {},
        onClose: () => {},
      }),
    );
    expect(html).toContain("Option Left");
    expect(html).toContain("Option Right");
    expect(html).not.toMatch(/Arm A|Arm B|versionId|v1 baseline|v2 strict/i);
  });

  it("renders canonical C-2 pawprint BrandMark and 6-item + Settings UnifiedNavRail (V-20)", () => {
    const markHtml = renderToStaticMarkup(React.createElement(BrandMark));
    expect(markHtml).toContain('data-brand-mark="c2-paw"');
    expect(markHtml).toContain('viewBox="0 0 32 32"');

    const stampHtml = renderToStaticMarkup(React.createElement(VerifiedStamp));
    expect(stampHtml).toContain('data-brand-stamp="c2-verified"');

    const railHtml = renderToStaticMarkup(
      React.createElement(UnifiedNavRail, {
        activeNav: "timeline",
        collapsed: false,
        onSelectNav: () => {},
        onToggleCollapsed: () => {},
      }),
    );
    for (const label of [
      "Editor",
      "Playground",
      "Timeline",
      "Plugins",
      "Publish",
      "Tutorials",
      "Settings",
    ]) {
      expect(railHtml).toContain(label);
    }
  });
});
