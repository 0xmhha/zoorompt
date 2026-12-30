import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import {
  extractAndStripAuthCode,
  parseBootstrapCodeInput,
} from "../authBootstrap";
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
  isUtilityNav,
  navAutoOpensExplorer,
  navSupportsExplorer,
  resolveInitialNav,
  workspaceReducer,
  type NavDestination,
} from "./workspaceReducer";
import { BUILTIN_FALLBACK_THEME, DEFAULT_THEME_ID } from "../utils/themeEngine";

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

describe("Workspace State Machine, State-Aware Entry, Live WS & INF Primitives", () => {
  it("initializes with zero synthetic defaults (spentUsd=0, costCap=0, auditCount=0, empty lists)", () => {
    const s = createInitialWorkspaceState();
    expect(s.projects).toEqual([]);
    expect(s.versions).toEqual([]);
    expect(s.experiments).toEqual([]);
    expect(s.spentUsd).toBe(0);
    expect(s.costCap).toBe(0);
    expect(s.auditCount).toBe(0);
    expect(s.syncedDiff).toBeNull();
    expect(s.activeTimeline).toBeNull();
    expect(s.activeContextLedger).toBeNull();
    expect(s.inspectorOpen).toBe(false);
    expect(s.userPinnedExplorer).toBe(false);
    expect(s.pinnedExplorerValue).toBe(false);
    expect(s.userPinnedInspector).toBe(false);
    expect(s.themes).toEqual([]);
    expect(s.activeThemeId).toBe(DEFAULT_THEME_ID);
    expect(s.themeWarnings).toEqual([]);
  });

  it("implements state-aware entry: <=1 version opens editor, >=2 versions or >=1 experiment opens timeline", () => {
    expect(resolveInitialNav(0, 0)).toBe("editor");
    expect(resolveInitialNav(1, 0)).toBe("editor");
    expect(resolveInitialNav(2, 0)).toBe("timeline");
    expect(resolveInitialNav(1, 1)).toBe("timeline");

    let state = createInitialWorkspaceState();
    state = workspaceReducer(state, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: [DEMO_VERSIONS[0]],
      experiments: [],
    });
    expect(state.nav).toBe("editor");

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

  it("toggles collapsible rail, explorer, inspector, applies INF-13 layout presets, and cycles themes", () => {
    let s = createInitialWorkspaceState();
    expect(s.railCollapsed).toBe(true);
    expect(s.explorerOpen).toBe(true);
    expect(s.inspectorOpen).toBe(false);
    s = workspaceReducer(s, { type: "TOGGLE_RAIL" });
    expect(s.railCollapsed).toBe(false);
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
    expect(s.explorerOpen).toBe(false);
    expect(s.userPinnedExplorer).toBe(true);
    s = workspaceReducer(s, { type: "TOGGLE_INSPECTOR" });
    expect(s.inspectorOpen).toBe(true);
    expect(s.userPinnedInspector).toBe(true);
    s = workspaceReducer(s, { type: "TOGGLE_INSPECTOR" });
    expect(s.inspectorOpen).toBe(false);

    s = workspaceReducer(s, {
      type: "APPLY_LAYOUT_PRESET",
      preset: "focus_writing",
    });
    expect(s.nav).toBe("editor");
    expect(s.explorerOpen).toBe(false);
    expect(s.inspectorOpen).toBe(false);

    s = workspaceReducer(s, {
      type: "APPLY_LAYOUT_PRESET",
      preset: "diff_analysis",
    });
    expect(s.nav).toBe("timeline");
    expect(s.explorerOpen).toBe(true);
    expect(s.inspectorOpen).toBe(true);

    s = workspaceReducer(s, {
      type: "APPLY_LAYOUT_PRESET",
      preset: "timeline_fullscreen",
    });
    expect(s.nav).toBe("timeline");
    expect(s.explorerOpen).toBe(false);
    expect(s.inspectorOpen).toBe(false);

    expect(s.theme).toBe("auto");
    s = workspaceReducer(s, { type: "CYCLE_THEME" });
    expect(s.theme).toBe("light");
    s = workspaceReducer(s, { type: "CYCLE_THEME" });
    expect(s.theme).toBe("dark");
    s = workspaceReducer(s, { type: "CYCLE_THEME" });
    expect(s.theme).toBe("auto");
  });

  it("computes INF-14 offline / keyless mode from actual secretsStatus + capabilities (not !keychainAvailable)", () => {
    let s = createInitialWorkspaceState();
    // Keychain available, capabilities.offlineMode=false, 0 external keys -> keyless!
    s = workspaceReducer(s, {
      type: "SET_CAPABILITIES",
      capabilities: {
        redactorInstalled: false,
        localModelsAvailable: true,
        keychainAvailable: true,
        offlineMode: false,
      },
    });
    expect(s.offlineMode).toBe(false);

    s = workspaceReducer(s, {
      type: "SET_SECRETS_STATUS",
      secretsStatus: [
        { provider: "anthropic_api_key", configured: false },
        { provider: "openai_api_key", configured: false },
        { provider: "github_token", configured: true },
      ],
    });
    expect(s.offlineMode).toBe(true);

    // Configuring anthropic_api_key clears keyless mode
    s = workspaceReducer(s, {
      type: "SET_SECRETS_STATUS",
      secretsStatus: [
        { provider: "anthropic_api_key", configured: true },
        { provider: "openai_api_key", configured: false },
      ],
    });
    expect(s.offlineMode).toBe(false);

    // Explicit server offlineMode=true still enables offlineMode
    s = workspaceReducer(s, {
      type: "SET_CAPABILITIES",
      capabilities: {
        redactorInstalled: false,
        localModelsAvailable: true,
        keychainAvailable: true,
        offlineMode: true,
      },
    });
    expect(s.offlineMode).toBe(true);
  });

  it("updates activeContextLedger on run.context_turn, syncs verdict.updated into both experiments and syncedDiff, and tracks plugin.progress", () => {
    let s = createInitialWorkspaceState();
    s = workspaceReducer(s, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: DEMO_VERSIONS,
      experiments: DEMO_EXPERIMENTS,
      syncedDiff: DEMO_SYNCED_DIFF,
    });

    // run.context_turn appends turn into activeContextLedger
    s = workspaceReducer(s, {
      type: "WS_EVENT_RECEIVED",
      event: {
        type: "run.context_turn",
        seq: 1003,
        at: "2026-12-22T14:00:12.150Z",
        payload: {
          runId: "01JF9Z0005RNA0000000000001",
          turnSeq: 1,
          tokensIn: 2118,
          tokensCached: 1420,
          tokensOut: 185,
          segmentSummary: [
            { kind: "harness_system", bytes: 5480, estTokens: 1420 },
            { kind: "author_prompt", bytes: 420, estTokens: 110 },
          ],
        },
      },
    });
    expect(s.activeContextLedger?.runId).toBe("01JF9Z0005RNA0000000000001");
    expect(s.activeContextLedger?.turns).toHaveLength(1);
    expect(s.activeContextLedger?.turns[0].segments).toHaveLength(2);
    expect(s.activeContextLedger?.turns[0].tokensCached).toBe(1420);

    // verdict.updated syncs BOTH experiments[] and syncedDiff.verdictDelta.verdicts
    const updatedVerdict = {
      caseId: "c333333333333333333333333333333333333333333333333333333333333333",
      graderId: "stdlib-only",
      kA: 1,
      nA: 5,
      kB: 5,
      nB: 5,
      envFailures: 0,
      result: "B wins" as const,
      fisherP: 0.0476,
      adoptionAllowed: true,
    };
    s = workspaceReducer(s, {
      type: "WS_EVENT_RECEIVED",
      event: {
        type: "verdict.updated",
        seq: 1006,
        at: "2026-12-22T14:00:35.000Z",
        payload: {
          experimentId: "01JF9Z0004EXP0000000000001",
          verdicts: [updatedVerdict],
        },
      },
    });
    expect(s.experiments[0].verdicts[0].graderId).toBe("stdlib-only");
    expect(s.syncedDiff?.verdictDelta?.verdicts[0].graderId).toBe("stdlib-only");

    // plugin.progress updates and clears at 100%
    s = workspaceReducer(s, {
      type: "WS_EVENT_RECEIVED",
      event: {
        type: "plugin.progress",
        seq: 1007,
        at: "2026-12-22T14:00:40.000Z",
        payload: {
          pluginId: "com.example.ko-clarity-linter",
          token: "tok-1",
          message: "Scanning...",
          percentage: 50,
          spentUsd: 0,
        },
      },
    });
    expect(s.pluginProgress?.percentage).toBe(50);

    s = workspaceReducer(s, {
      type: "WS_EVENT_RECEIVED",
      event: {
        type: "plugin.progress",
        seq: 1008,
        at: "2026-12-22T14:00:41.000Z",
        payload: {
          pluginId: "com.example.ko-clarity-linter",
          token: "tok-1",
          message: "Done",
          percentage: 100,
          spentUsd: 0,
        },
      },
    });
    expect(s.pluginProgress).toBeNull();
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

  it("computes INF-05 Fisher power estimate and INF-10 distinct 5-chip diff noise filtering", () => {
    expect(computeFisherPowerEstimate(3).poweredFor05).toBe(false);
    expect(computeFisherPowerEstimate(4).poweredFor05).toBe(true);
    expect(computeFisherPowerEstimate(5).minPValue).toBeLessThan(0.05);

    const all = filterChangeUnits(DEMO_SYNCED_DIFF.changeUnits, "all");
    expect(all).toHaveLength(6);

    const hideFormat = filterChangeUnits(
      DEMO_SYNCED_DIFF.changeUnits,
      "hide_format",
    );
    expect(hideFormat.some((u) => u.kind === "format")).toBe(false);
    expect(hideFormat.some((u) => u.kind === "reorder")).toBe(true);
    expect(hideFormat).toHaveLength(5);

    const substantive = filterChangeUnits(
      DEMO_SYNCED_DIFF.changeUnits,
      "substantive",
    );
    expect(substantive.some((u) => u.kind === "format")).toBe(false);
    expect(substantive.some((u) => u.kind === "reorder")).toBe(false);
    expect(substantive).toHaveLength(4);

    const wordSentence = filterChangeUnits(
      DEMO_SYNCED_DIFF.changeUnits,
      "word_sentence",
    );
    expect(wordSentence.every((u) => u.scope !== "structure")).toBe(true);

    const structure = filterChangeUnits(
      DEMO_SYNCED_DIFF.changeUnits,
      "structure",
    );
    expect(structure.every((u) => u.scope === "structure")).toBe(true);
    expect(structure).toHaveLength(2);
  });

  it("manages pluggable theme state via SET_THEMES and SET_ACTIVE_THEME_ID (F-50)", () => {
    let s = createInitialWorkspaceState();
    expect(s.activeThemeId).toBe(DEFAULT_THEME_ID);
    expect(s.themes).toEqual([]);
    expect(s.themeWarnings).toEqual([]);

    const customTheme = {
      ...BUILTIN_FALLBACK_THEME,
      id: "builtin:midnight-ink",
      name: "Midnight Ink",
      lightTokens: { "--bg-canvas": "#f5f7ff" },
      darkTokens: { "--bg-canvas": "#111625" },
    };

    s = workspaceReducer(s, {
      type: "SET_THEMES",
      themes: [BUILTIN_FALLBACK_THEME, customTheme],
      activeThemeId: customTheme.id,
      warnings: ["plugin theme skipped due to contrast"],
    });
    expect(s.themes).toHaveLength(2);
    expect(s.activeThemeId).toBe("builtin:midnight-ink");
    expect(s.themeWarnings).toEqual(["plugin theme skipped due to contrast"]);

    s = workspaceReducer(s, {
      type: "SET_ACTIVE_THEME_ID",
      activeThemeId: DEFAULT_THEME_ID,
    });
    expect(s.activeThemeId).toBe(DEFAULT_THEME_ID);
  });

  it("auto-collapses sidebars on utility navs, opens inspector on real telemetry, and respects manual pins (Wave 4A)", () => {
    expect(isUtilityNav("plugins")).toBe(true);
    expect(isUtilityNav("tutorials")).toBe(true);
    expect(isUtilityNav("settings")).toBe(true);
    expect(isUtilityNav("publish")).toBe(true);
    expect(isUtilityNav("plugin_panel")).toBe(true);
    expect(isUtilityNav("editor")).toBe(false);
    expect(isUtilityNav("playground")).toBe(false);
    expect(isUtilityNav("timeline")).toBe(false);
    expect(isUtilityNav("playbook")).toBe(false);

    // Hydrate with projects but no telemetry -> explorer opens, inspector stays collapsed
    let s = createInitialWorkspaceState();
    s = workspaceReducer(s, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: [DEMO_VERSIONS[0]],
      experiments: [],
    });
    expect(s.explorerOpen).toBe(true);
    expect(s.inspectorOpen).toBe(false);

    // Navigating to utility views auto-collapses both explorer and inspector
    s = workspaceReducer(s, { type: "SET_NAV", nav: "settings" });
    expect(s.explorerOpen).toBe(false);
    expect(s.inspectorOpen).toBe(false);

    // Navigating back to editor restores explorer (projects exist) while inspector remains collapsed (no telemetry)
    s = workspaceReducer(s, { type: "SET_NAV", nav: "editor" });
    expect(s.explorerOpen).toBe(true);
    expect(s.inspectorOpen).toBe(false);

    // Receiving non-null context ledger on a non-utility view auto-opens inspector
    s = workspaceReducer(s, {
      type: "SET_ACTIVE_CONTEXT_LEDGER",
      contextLedger: {
        runId: "01JF9Z0005RNA0000000000001",
        contextCaptureStatus: "full",
        turns: [],
      },
    });
    expect(s.inspectorOpen).toBe(true);

    // Switching to plugins (utility nav) auto-collapses both again
    s = workspaceReducer(s, { type: "SET_NAV", nav: "plugins" });
    expect(s.explorerOpen).toBe(false);
    expect(s.inspectorOpen).toBe(false);

    // Returning to timeline auto-restores both explorer and inspector because telemetry exists
    s = workspaceReducer(s, { type: "SET_NAV", nav: "timeline" });
    expect(s.explorerOpen).toBe(true);
    expect(s.inspectorOpen).toBe(true);

    // Manual TOGGLE_EXPLORER / TOGGLE_INSPECTOR pins override subsequent auto-collapse
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" }); // pinned closed
    expect(s.explorerOpen).toBe(false);
    expect(s.userPinnedExplorer).toBe(true);
    s = workspaceReducer(s, { type: "TOGGLE_INSPECTOR" }); // pinned closed
    expect(s.inspectorOpen).toBe(false);
    expect(s.userPinnedInspector).toBe(true);

    // Navigating to settings and back to editor respects both pins
    s = workspaceReducer(s, { type: "SET_NAV", nav: "settings" });
    expect(s.explorerOpen).toBe(false);
    expect(s.inspectorOpen).toBe(false);

    s = workspaceReducer(s, { type: "SET_NAV", nav: "editor" });
    expect(s.explorerOpen).toBe(false);
    expect(s.inspectorOpen).toBe(false);

    // Even populating timeline respects userPinnedInspector=true
    s = workspaceReducer(s, {
      type: "SET_ACTIVE_TIMELINE",
      timeline: {
        runId: "01JF9Z0005RNA0000000000001",
        status: "passed",
        steps: [],
      },
    });
    expect(s.inspectorOpen).toBe(false);

    // Pinning explorer & inspector OPEN: inspector pin persists, while explorer obeys Zero Double-Sidebar Non-Bleed (CS-UNIT-03)
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
    s = workspaceReducer(s, { type: "TOGGLE_INSPECTOR" });
    expect(s.explorerOpen).toBe(true);
    expect(s.pinnedExplorerValue).toBe(true);
    expect(s.inspectorOpen).toBe(true);

    for (const utilNav of [
      "tutorials",
      "settings",
      "plugins",
      "publish",
      "plugin_panel",
    ] as const) {
      s = workspaceReducer(s, { type: "SET_NAV", nav: utilNav });
      expect(s.explorerOpen).toBe(false);
      expect(s.inspectorOpen).toBe(true);
    }

    // TOGGLE_EXPLORER on tutorials is a strict no-op (never opens phantom sidebar)
    s = workspaceReducer(s, { type: "SET_NAV", nav: "tutorials" });
    const onTutorialsBeforeToggle = s;
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
    expect(s).toBe(onTutorialsBeforeToggle);
    expect(s.explorerOpen).toBe(false);

    // Returning to editor restores the pinned-open explorer state
    s = workspaceReducer(s, { type: "SET_NAV", nav: "editor" });
    expect(s.explorerOpen).toBe(true);
    expect(s.userPinnedExplorer).toBe(true);
    expect(s.pinnedExplorerValue).toBe(true);

    // Hydrating with 0 projects collapses explorer when unpinned
    let emptyState = createInitialWorkspaceState();
    emptyState = workspaceReducer(emptyState, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: [],
      activeProjectId: null,
      versions: [],
      experiments: [],
    });
    expect(emptyState.explorerOpen).toBe(false);
    expect(emptyState.inspectorOpen).toBe(false);
  });

  it("enforces Context-Aware Secondary Sidebar helpers & invariants (CS-UNIT-01..04)", () => {
    const allNavs: NavDestination[] = [
      "editor",
      "playground",
      "timeline",
      "playbook",
      "plugins",
      "plugin_panel",
      "publish",
      "tutorials",
      "settings",
    ];
    const explorerSupported: NavDestination[] = [
      "editor",
      "playground",
      "timeline",
      "playbook",
    ];
    const autoOpenNavs: NavDestination[] = ["editor", "playground", "timeline"];
    const utilityNavs: NavDestination[] = [
      "plugins",
      "plugin_panel",
      "publish",
      "tutorials",
      "settings",
    ];

    // CS-UNIT-01: navSupportsExplorer matches core workbench tabs & is exact complement of isUtilityNav
    for (const nav of allNavs) {
      const expectedSupport = explorerSupported.includes(nav);
      expect(navSupportsExplorer(nav)).toBe(expectedSupport);
      expect(isUtilityNav(nav)).toBe(!expectedSupport);
    }

    // CS-UNIT-02: navAutoOpensExplorer is true only for editor, playground, timeline (false for playbook & utilities)
    for (const nav of allNavs) {
      expect(navAutoOpensExplorer(nav)).toBe(autoOpenNavs.includes(nav));
    }

    // Hydrate project with 1 version -> starts on editor with explorer auto-open
    let s = createInitialWorkspaceState();
    s = workspaceReducer(s, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: [DEMO_VERSIONS[0]],
      experiments: [],
    });
    expect(s.nav).toBe("editor");
    expect(s.explorerOpen).toBe(true);
    expect(s.userPinnedExplorer).toBe(false);

    // CS-UNIT-04: Playbook auto-collapses explorer on entry, toggles open on demand without mutating workspace pin, and re-collapses on return
    s = workspaceReducer(s, { type: "SET_NAV", nav: "playbook" });
    expect(s.explorerOpen).toBe(false);
    expect(s.userPinnedExplorer).toBe(false);

    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
    expect(s.explorerOpen).toBe(true);
    expect(s.userPinnedExplorer).toBe(false);
    expect(s.pinnedExplorerValue).toBe(false);

    // Leaving playbook to editor and returning to playbook re-collapses cleanly
    s = workspaceReducer(s, { type: "SET_NAV", nav: "editor" });
    expect(s.explorerOpen).toBe(true);
    s = workspaceReducer(s, { type: "SET_NAV", nav: "playbook" });
    expect(s.explorerOpen).toBe(false);

    // APPLY_LAYOUT_PRESET("default") on playbook keeps explorer collapsed (navAutoOpensExplorer === false)
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
    expect(s.explorerOpen).toBe(true);
    s = workspaceReducer(s, { type: "APPLY_LAYOUT_PRESET", preset: "default" });
    expect(s.explorerOpen).toBe(false);

    // CS-UNIT-03: Pin explorer OPEN in editor, then verify utility tabs & OPEN_PLUGIN_PANEL never bleed
    s = workspaceReducer(s, { type: "SET_NAV", nav: "editor" });
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" }); // pin closed
    expect(s.explorerOpen).toBe(false);
    expect(s.userPinnedExplorer).toBe(true);
    expect(s.pinnedExplorerValue).toBe(false);

    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" }); // pin open
    expect(s.explorerOpen).toBe(true);
    expect(s.userPinnedExplorer).toBe(true);
    expect(s.pinnedExplorerValue).toBe(true);

    // Playbook still auto-collapses even when workspace explorer is pinned open
    s = workspaceReducer(s, { type: "SET_NAV", nav: "playbook" });
    expect(s.explorerOpen).toBe(false);
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" }); // open on playbook
    expect(s.explorerOpen).toBe(true);
    s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" }); // close on playbook
    expect(s.explorerOpen).toBe(false);
    // Workspace pin remains intact (pinned open)
    expect(s.userPinnedExplorer).toBe(true);
    expect(s.pinnedExplorerValue).toBe(true);

    // OPEN_PLUGIN_PANEL forces explorerOpen: false even when userPinnedExplorer: true & pinnedExplorerValue: true
    s = workspaceReducer(s, { type: "SET_NAV", nav: "editor" });
    expect(s.explorerOpen).toBe(true);
    s = workspaceReducer(s, {
      type: "OPEN_PLUGIN_PANEL",
      installId: "inst-plugin-1",
    });
    expect(s.nav).toBe("plugin_panel");
    expect(s.explorerOpen).toBe(false);
    expect(s.userPinnedExplorer).toBe(true);
    expect(s.pinnedExplorerValue).toBe(true);

    // TOGGLE_EXPLORER on every utility nav is a strict no-op; APPLY_LAYOUT_PRESET("default") keeps explorer closed
    for (const utilNav of utilityNavs) {
      s = workspaceReducer(s, { type: "SET_NAV", nav: utilNav });
      expect(s.explorerOpen).toBe(false);
      const before = s;
      s = workspaceReducer(s, { type: "TOGGLE_EXPLORER" });
      expect(s).toBe(before);
      s = workspaceReducer(s, {
        type: "APPLY_LAYOUT_PRESET",
        preset: "default",
      });
      expect(s.explorerOpen).toBe(false);
    }

    // HYDRATE_PROJECT_CONTEXT while staying on a utility nav or playbook keeps explorerOpen: false
    s = workspaceReducer(s, { type: "SET_NAV", nav: "settings" });
    s = workspaceReducer(s, {
      type: "HYDRATE_PROJECT_CONTEXT",
      projects: DEMO_PROJECTS,
      activeProjectId: DEMO_PROJECTS[0].id,
      versions: DEMO_VERSIONS,
      experiments: DEMO_EXPERIMENTS,
    });
    expect(s.nav).toBe("settings");
    expect(s.explorerOpen).toBe(false);

    // Returning to playground restores pinned-open state
    s = workspaceReducer(s, { type: "SET_NAV", nav: "playground" });
    expect(s.explorerOpen).toBe(true);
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

  it("BlindVoteModal renders zero arm names or version labels and supports clean empty queue state (F-13)", () => {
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

    const emptyHtml = renderToStaticMarkup(
      React.createElement(BlindVoteModal, {
        open: true,
        pair: null,
        emptyMessage: "No unvoted blind pairs remaining.",
        onVote: () => {},
        onClose: () => {},
      }),
    );
    expect(emptyHtml).toContain("No Unvoted Blind Pairs Remaining");
    expect(emptyHtml).not.toMatch(/Arm A|Arm B/i);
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

  it("parses raw hex codes, hash fragments, and full Bootstrap URLs cleanly (D-18)", () => {
    const sampleHex = "a1b2c3d4e5f60718293a4b5c6d7e8f90";
    expect(parseBootstrapCodeInput(sampleHex)).toBe(sampleHex);
    expect(parseBootstrapCodeInput(`#code=${sampleHex}`)).toBe(sampleHex);
    expect(parseBootstrapCodeInput(`code=${sampleHex}`)).toBe(sampleHex);
    expect(
      parseBootstrapCodeInput(`http://127.0.0.1:54321/#code=${sampleHex}`),
    ).toBe(sampleHex);
    expect(parseBootstrapCodeInput("")).toBeNull();
    expect(parseBootstrapCodeInput("http://127.0.0.1:54321/")).toBeNull();
    expect(parseBootstrapCodeInput("not-a-hex-code")).toBeNull();
  });
});
