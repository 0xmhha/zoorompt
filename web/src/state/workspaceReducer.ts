import type {
  CapabilitiesDTO,
  DiagnosticDTO,
  ExperimentSummaryDTO,
  ProjectDTO,
  RunContextLedgerDTO,
  RunContextTurnDTO,
  RunTimelineDTO,
  SecretStatusItem,
  SyncedDiffBundleDTO,
  ThemePackDTO,
  TraceStepDTO,
  UICardDTO,
  VersionDTO,
  WSEventEnvelope,
} from "../api/schemas";
import type { WSConnectionState } from "../api/ws";
import {
  normalizeEffortForRunner,
  type EffortLevel,
} from "../utils/effortCatalog";
import { DEFAULT_THEME_ID } from "../utils/themeEngine";

export type { EffortLevel };

export type NavDestination =
  | "editor"
  | "playground"
  | "timeline"
  | "playbook"
  | "plugins"
  | "plugin_panel"
  | "publish"
  | "tutorials"
  | "settings";

export type UIExperienceMode = "guided" | "advanced";

export type ThemeMode = "auto" | "light" | "dark";

export type InspectorTab = "context" | "step" | "review" | "claims" | "cards";

export type RunnerHarnessMode = "harness" | "controlled";
export type LayoutPreset =
  | "default"
  | "focus_writing"
  | "diff_analysis"
  | "timeline_fullscreen";

export interface ActiveRunTelemetry {
  runId: string;
  experimentId?: string;
  label: string;
  completedRuns: number;
  totalRuns: number;
  status: string;
}

export interface PluginProgressTelemetry {
  pluginId: string;
  token: string;
  message: string;
  percentage?: number;
  spentUsd?: number;
}

export interface SecurityAlertEntry {
  code: string;
  pluginId?: string;
  message: string;
  auditSeq: number;
  at: string;
}

export interface PromptJumpTarget {
  file?: string;
  line?: number;
  nonce: number;
}

export interface WorkspaceState {
  projects: ProjectDTO[];
  activeProjectId: string | null;
  versions: VersionDTO[];
  activeVersionId: string | null;
  compareVersionId: string | null;
  activeFilePath: string;
  experiments: ExperimentSummaryDTO[];
  activeExperimentId: string | null;
  activeRunId: string | null;

  nav: NavDestination;
  activePluginInstallId: string | null;
  uiMode: UIExperienceMode;
  agentModalOpen: boolean;
  hasUserChosenNav: boolean;
  layoutPreset: LayoutPreset;
  railCollapsed: boolean;
  explorerOpen: boolean;
  inspectorOpen: boolean;
  userPinnedExplorer: boolean;
  pinnedExplorerValue: boolean;
  userPinnedInspector: boolean;
  inspectorTab: InspectorTab;
  theme: ThemeMode;
  themes: ThemePackDTO[];
  activeThemeId: string;
  themeWarnings: string[];
  commandPaletteOpen: boolean;
  blindVoteOpen: boolean;

  selectedRunner: string;
  selectedModel: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  spentUsd: number;
  costCap: number;
  auditCount: number;
  wsState: WSConnectionState;
  lastSeq: number;
  activeRun: ActiveRunTelemetry | null;
  pluginProgress: PluginProgressTelemetry | null;
  emergencyStopActive: boolean;

  capabilities: CapabilitiesDTO;
  hasExternalKeysConfigured: boolean | null;
  offlineMode: boolean;

  selectedChangeUnitSeq: number | null;
  selectedStep: TraceStepDTO | null;
  jumpTarget: PromptJumpTarget | null;
  syncedDiff: SyncedDiffBundleDTO | null;
  activeTimeline: RunTimelineDTO | null;
  activeContextLedger: RunContextLedgerDTO | null;

  diagnostics: DiagnosticDTO[];
  uiCards: UICardDTO[];
  securityAlerts: SecurityAlertEntry[];
  toastMessage: { kind: "info" | "warn" | "fail" | "pass"; text: string } | null;
}

const EXTERNAL_LLM_SECRET_KEYS = new Set([
  "anthropic",
  "anthropic_api_key",
  "openai",
  "openai_api_key",
]);

/**
 * INF-14: Compute offline / keyless degradation strictly from `/api/health`
 * capabilities + `/api/secrets/status` (0 configured external LLM keys),
 * rather than `!capabilities.keychainAvailable`.
 */
export function computeKeylessOfflineMode(
  capabilities: CapabilitiesDTO,
  secretsStatus: SecretStatusItem[] | null,
): { offlineMode: boolean; hasExternalKeysConfigured: boolean | null } {
  if (secretsStatus === null) {
    return {
      offlineMode: capabilities.offlineMode,
      hasExternalKeysConfigured: null,
    };
  }
  const hasExternalKey = secretsStatus.some(
    (s) =>
      s.configured &&
      EXTERNAL_LLM_SECRET_KEYS.has(s.provider.toLowerCase()),
  );
  return {
    offlineMode: capabilities.offlineMode || !hasExternalKey,
    hasExternalKeysConfigured: hasExternalKey,
  };
}

export function navSupportsExplorer(nav: NavDestination): boolean {
  return (
    nav === "editor" ||
    nav === "playground" ||
    nav === "timeline" ||
    nav === "playbook"
  );
}

export function navAutoOpensExplorer(nav: NavDestination): boolean {
  return nav === "editor" || nav === "playground" || nav === "timeline";
}

export function isUtilityNav(nav: NavDestination): boolean {
  return (
    nav === "plugins" ||
    nav === "tutorials" ||
    nav === "settings" ||
    nav === "publish" ||
    nav === "plugin_panel"
  );
}

function hasInspectorTelemetry(
  contextLedger: RunContextLedgerDTO | null,
  timeline: RunTimelineDTO | null,
  diagnostics: DiagnosticDTO[],
  uiCards: UICardDTO[],
): boolean {
  return Boolean(
    contextLedger || timeline || diagnostics.length > 0 || uiCards.length > 0,
  );
}

/**
 * State-Aware Entry (PRODUCT.md & 06-lld §2.3):
 * - Project with <= 1 version and 0 experiments opens Editor (⌘1).
 * - Project with >= 2 versions or >= 1 experiment opens Synced Diff & Timeline (⌘3).
 */
export function resolveInitialNav(
  versionCount: number,
  experimentCount: number,
): NavDestination {
  if (versionCount >= 2 || experimentCount >= 1) {
    return "timeline";
  }
  return "editor";
}

export function createInitialWorkspaceState(): WorkspaceState {
  return {
    projects: [],
    activeProjectId: null,
    versions: [],
    activeVersionId: null,
    compareVersionId: null,
    activeFilePath: "SKILL.md",
    experiments: [],
    activeExperimentId: null,
    activeRunId: null,

    nav: "editor",
    activePluginInstallId: null,
    uiMode: "guided",
    agentModalOpen: false,
    hasUserChosenNav: false,
    layoutPreset: "default",
    railCollapsed: true,
    explorerOpen: true,
    inspectorOpen: false,
    userPinnedExplorer: false,
    pinnedExplorerValue: false,
    userPinnedInspector: false,
    inspectorTab: "context",
    theme: "auto",
    themes: [],
    activeThemeId: DEFAULT_THEME_ID,
    themeWarnings: [],
    commandPaletteOpen: false,
    blindVoteOpen: false,

    selectedRunner: "claudecode",
    selectedModel: "sonnet",
    selectedMode: "harness",
    selectedEffort: "medium",
    spentUsd: 0,
    costCap: 0,
    auditCount: 0,
    wsState: "idle",
    lastSeq: 0,
    activeRun: null,
    pluginProgress: null,
    emergencyStopActive: false,

    capabilities: {
      redactorInstalled: false,
      localModelsAvailable: false,
      keychainAvailable: true,
      offlineMode: false,
    },
    hasExternalKeysConfigured: null,
    offlineMode: false,

    selectedChangeUnitSeq: null,
    selectedStep: null,
    jumpTarget: null,
    syncedDiff: null,
    activeTimeline: null,
    activeContextLedger: null,

    diagnostics: [],
    uiCards: [],
    securityAlerts: [],
    toastMessage: null,
  };
}

export type WorkspaceAction =
  | {
      type: "HYDRATE_PROJECT_CONTEXT";
      projects: ProjectDTO[];
      activeProjectId: string | null;
      versions: VersionDTO[];
      experiments: ExperimentSummaryDTO[];
      syncedDiff?: SyncedDiffBundleDTO | null;
      timeline?: RunTimelineDTO | null;
      contextLedger?: RunContextLedgerDTO | null;
      diagnostics?: DiagnosticDTO[];
      uiCards?: UICardDTO[];
    }
  | { type: "SET_PROJECTS"; projects: ProjectDTO[] }
  | { type: "APPEND_PROJECT"; project: ProjectDTO }
  | { type: "SELECT_PROJECT"; projectId: string | null }
  | { type: "SET_VERSIONS"; versions: VersionDTO[] }
  | { type: "SELECT_VERSION"; versionId: string | null }
  | { type: "SELECT_COMPARE_VERSION"; versionId: string | null }
  | { type: "SELECT_FILE"; path: string }
  | { type: "SET_EXPERIMENTS"; experiments: ExperimentSummaryDTO[] }
  | { type: "UPSERT_EXPERIMENT"; experiment: ExperimentSummaryDTO }
  | { type: "SELECT_EXPERIMENT"; experimentId: string | null }
  | { type: "SELECT_RUN"; runId: string | null }
  | { type: "APPEND_VERSION"; version: VersionDTO }
  | { type: "SET_SYNCED_DIFF"; syncedDiff: SyncedDiffBundleDTO | null }
  | { type: "SET_ACTIVE_TIMELINE"; timeline: RunTimelineDTO | null }
  | { type: "SET_ACTIVE_CONTEXT_LEDGER"; contextLedger: RunContextLedgerDTO | null }
  | { type: "SET_NAV"; nav: NavDestination }
  | { type: "OPEN_PLUGIN_PANEL"; installId: string }
  | { type: "SET_UI_MODE"; mode: UIExperienceMode }
  | { type: "SET_AGENT_MODAL_OPEN"; open: boolean }
  | { type: "APPLY_LAYOUT_PRESET"; preset: LayoutPreset }
  | { type: "TOGGLE_RAIL" }
  | { type: "SET_RAIL_COLLAPSED"; collapsed: boolean }
  | { type: "TOGGLE_EXPLORER" }
  | { type: "TOGGLE_INSPECTOR" }
  | { type: "SET_INSPECTOR_TAB"; tab: InspectorTab }
  | { type: "SET_THEME"; theme: ThemeMode }
  | { type: "CYCLE_THEME" }
  | {
      type: "SET_THEMES";
      themes: ThemePackDTO[];
      activeThemeId?: string;
      warnings?: string[];
    }
  | { type: "SET_ACTIVE_THEME_ID"; activeThemeId: string }
  | { type: "SET_COMMAND_PALETTE"; open: boolean }
  | { type: "SET_BLIND_VOTE_OPEN"; open: boolean }
  | {
      type: "SET_RUNNER";
      runner: string;
      model?: string;
      mode?: RunnerHarnessMode;
      effort?: EffortLevel;
    }
  | { type: "SET_CAPABILITIES"; capabilities: CapabilitiesDTO }
  | { type: "SET_SECRETS_STATUS"; secretsStatus: SecretStatusItem[] }
  | { type: "SET_AUDIT_COUNT"; count: number }
  | { type: "SET_WS_STATE"; wsState: WSConnectionState }
  | { type: "SELECT_CHANGE_UNIT"; seq: number | null }
  | { type: "SELECT_STEP"; step: TraceStepDTO | null }
  | { type: "JUMP_TO_PROMPT_REF"; file?: string; line?: number }
  | { type: "SET_DIAGNOSTICS"; diagnostics: DiagnosticDTO[]; uiCards: UICardDTO[] }
  | { type: "EMERGENCY_STOP_TRIGGERED" }
  | { type: "EMERGENCY_STOP_CLEARED" }
  | { type: "WS_EVENT_RECEIVED"; event: WSEventEnvelope }
  | {
      type: "SET_TOAST";
      toast: { kind: "info" | "warn" | "fail" | "pass"; text: string } | null;
    };

export function workspaceReducer(
  state: WorkspaceState,
  action: WorkspaceAction,
): WorkspaceState {
  switch (action.type) {
    case "HYDRATE_PROJECT_CONTEXT": {
      const activeVersionId =
        action.versions[action.versions.length - 1]?.id ?? null;
      const compareVersionId =
        action.versions.length >= 2 ? action.versions[0].id : null;
      const activeExperimentId = action.experiments[0]?.id ?? null;
      const nextNav = state.hasUserChosenNav
        ? state.nav
        : resolveInitialNav(action.versions.length, action.experiments.length);
      const firstFile =
        action.versions[action.versions.length - 1]?.files?.[0]?.path ??
        "SKILL.md";
      const totalSpent = action.experiments.reduce((sum, e) => sum + e.spentUsd, 0);
      const activeCap = action.experiments[0]?.costCap ?? 0;
      const nextTimeline = action.timeline !== undefined ? action.timeline : null;
      const nextContextLedger =
        action.contextLedger !== undefined ? action.contextLedger : null;
      const nextDiagnostics = action.diagnostics ?? [];
      const nextUICards = action.uiCards ?? [];
      const nextExplorerOpen = !navSupportsExplorer(nextNav)
        ? false
        : !navAutoOpensExplorer(nextNav)
          ? false
          : state.userPinnedExplorer
            ? state.pinnedExplorerValue
            : action.projects.length > 0;
      const nextInspectorOpen = state.userPinnedInspector
        ? state.inspectorOpen
        : !isUtilityNav(nextNav) &&
          hasInspectorTelemetry(
            nextContextLedger,
            nextTimeline,
            nextDiagnostics,
            nextUICards,
          );

      return {
        ...state,
        projects: action.projects,
        activeProjectId: action.activeProjectId,
        versions: action.versions,
        activeVersionId,
        compareVersionId,
        activeFilePath: firstFile,
        experiments: action.experiments,
        activeExperimentId,
        activeRunId: null,
        spentUsd: Number(totalSpent.toFixed(4)),
        costCap: activeCap,
        nav: nextNav,
        explorerOpen: nextExplorerOpen,
        inspectorOpen: nextInspectorOpen,
        syncedDiff: action.syncedDiff !== undefined ? action.syncedDiff : null,
        activeTimeline: nextTimeline,
        activeContextLedger: nextContextLedger,
        selectedStep: null,
        selectedChangeUnitSeq: null,
        diagnostics: nextDiagnostics,
        uiCards: nextUICards,
      };
    }

    case "SET_PROJECTS":
      return { ...state, projects: action.projects };

    case "APPEND_PROJECT":
      return {
        ...state,
        projects: [action.project, ...state.projects],
        activeProjectId: action.project.id,
        versions: [],
        activeVersionId: null,
        compareVersionId: null,
        activeFilePath: "SKILL.md",
        experiments: [],
        activeExperimentId: null,
        activeRunId: null,
        syncedDiff: null,
        activeTimeline: null,
        activeContextLedger: null,
        selectedStep: null,
        selectedChangeUnitSeq: null,
        diagnostics: [],
        uiCards: [],
        nav: "editor",
        hasUserChosenNav: true,
      };

    case "SELECT_PROJECT":
      if (action.projectId === state.activeProjectId) return state;
      return {
        ...state,
        activeProjectId: action.projectId,
        versions: [],
        activeVersionId: null,
        compareVersionId: null,
        activeFilePath: "SKILL.md",
        experiments: [],
        activeExperimentId: null,
        activeRunId: null,
        syncedDiff: null,
        activeTimeline: null,
        activeContextLedger: null,
        selectedStep: null,
        selectedChangeUnitSeq: null,
        diagnostics: [],
        uiCards: [],
        hasUserChosenNav: false,
      };

    case "SET_VERSIONS": {
      const latestId = action.versions[action.versions.length - 1]?.id ?? null;
      const baseId = action.versions.length >= 2 ? action.versions[0].id : null;
      const keepActive =
        state.activeVersionId &&
        action.versions.some((v) => v.id === state.activeVersionId)
          ? state.activeVersionId
          : latestId;
      const keepCompare =
        state.compareVersionId &&
        action.versions.some((v) => v.id === state.compareVersionId)
          ? state.compareVersionId
          : baseId;
      const activeVer = action.versions.find((v) => v.id === keepActive);
      const firstFile =
        activeVer?.files?.some((f) => f.path === state.activeFilePath)
          ? state.activeFilePath
          : activeVer?.files?.[0]?.path ?? state.activeFilePath;
      return {
        ...state,
        versions: action.versions,
        activeVersionId: keepActive,
        compareVersionId: keepCompare,
        activeFilePath: firstFile,
      };
    }

    case "SELECT_VERSION": {
      const chosen = state.versions.find((v) => v.id === action.versionId);
      const nextFile =
        chosen?.files?.some((f) => f.path === state.activeFilePath)
          ? state.activeFilePath
          : chosen?.files?.[0]?.path ?? state.activeFilePath;
      return {
        ...state,
        activeVersionId: action.versionId,
        activeFilePath: nextFile,
      };
    }

    case "SELECT_COMPARE_VERSION":
      return { ...state, compareVersionId: action.versionId };

    case "SELECT_FILE":
      return { ...state, activeFilePath: action.path };

    case "SET_EXPERIMENTS": {
      const keepExp =
        state.activeExperimentId &&
        action.experiments.some((e) => e.id === state.activeExperimentId)
          ? state.activeExperimentId
          : action.experiments[0]?.id ?? null;
      const totalSpent = action.experiments.reduce((sum, e) => sum + e.spentUsd, 0);
      const activeExp = action.experiments.find((e) => e.id === keepExp);
      return {
        ...state,
        experiments: action.experiments,
        activeExperimentId: keepExp,
        spentUsd: Number(totalSpent.toFixed(4)),
        costCap: activeExp?.costCap ?? state.costCap,
      };
    }

    case "UPSERT_EXPERIMENT": {
      const exists = state.experiments.some((e) => e.id === action.experiment.id);
      const nextExps = exists
        ? state.experiments.map((e) =>
            e.id === action.experiment.id ? action.experiment : e,
          )
        : [action.experiment, ...state.experiments];
      const totalSpent = nextExps.reduce((sum, e) => sum + e.spentUsd, 0);
      return {
        ...state,
        experiments: nextExps,
        activeExperimentId: action.experiment.id,
        spentUsd: Number(totalSpent.toFixed(4)),
        costCap: action.experiment.costCap,
      };
    }

    case "SELECT_EXPERIMENT": {
      const chosen = state.experiments.find((e) => e.id === action.experimentId);
      return {
        ...state,
        activeExperimentId: action.experimentId,
        activeRunId: null,
        selectedStep: null,
        costCap: chosen?.costCap ?? state.costCap,
      };
    }

    case "SELECT_RUN":
      return { ...state, activeRunId: action.runId, selectedStep: null };

    case "APPEND_VERSION": {
      const exists = state.versions.some((v) => v.id === action.version.id);
      const nextVersions = exists
        ? state.versions.map((v) =>
            v.id === action.version.id ? action.version : v,
          )
        : [...state.versions, action.version];
      const prevActive = state.activeVersionId;
      return {
        ...state,
        versions: nextVersions,
        compareVersionId:
          prevActive && prevActive !== action.version.id
            ? prevActive
            : state.compareVersionId,
        activeVersionId: action.version.id,
        activeFilePath:
          action.version.files?.[0]?.path ?? state.activeFilePath,
      };
    }

    case "SET_SYNCED_DIFF":
      return { ...state, syncedDiff: action.syncedDiff };

    case "SET_ACTIVE_TIMELINE":
      return {
        ...state,
        activeTimeline: action.timeline,
        inspectorOpen:
          action.timeline && !isUtilityNav(state.nav) && !state.userPinnedInspector
            ? true
            : state.inspectorOpen,
      };

    case "SET_ACTIVE_CONTEXT_LEDGER":
      return {
        ...state,
        activeContextLedger: action.contextLedger,
        inspectorOpen:
          action.contextLedger &&
          !isUtilityNav(state.nav) &&
          !state.userPinnedInspector
            ? true
            : state.inspectorOpen,
      };

    case "SET_NAV": {
      const utility = isUtilityNav(action.nav);
      const supportsExplorer = navSupportsExplorer(action.nav);
      const nextExplorerOpen = !supportsExplorer
        ? false
        : action.nav === "playbook"
          ? false
          : state.userPinnedExplorer
            ? state.pinnedExplorerValue
            : state.projects.length > 0;
      const nextInspectorOpen = state.userPinnedInspector
        ? state.inspectorOpen
        : utility
          ? false
          : hasInspectorTelemetry(
              state.activeContextLedger,
              state.activeTimeline,
              state.diagnostics,
              state.uiCards,
            );
      return {
        ...state,
        nav: action.nav,
        activePluginInstallId:
          action.nav === "plugin_panel" ? state.activePluginInstallId : null,
        hasUserChosenNav: true,
        explorerOpen: nextExplorerOpen,
        inspectorOpen: nextInspectorOpen,
      };
    }

    case "OPEN_PLUGIN_PANEL":
      return {
        ...state,
        nav: "plugin_panel",
        activePluginInstallId: action.installId,
        hasUserChosenNav: true,
        explorerOpen: false,
        inspectorOpen: state.userPinnedInspector ? state.inspectorOpen : false,
      };

    case "SET_UI_MODE":
      return { ...state, uiMode: action.mode };

    case "SET_AGENT_MODAL_OPEN":
      return { ...state, agentModalOpen: action.open };

    case "APPLY_LAYOUT_PRESET": {
      switch (action.preset) {
        case "focus_writing":
          return {
            ...state,
            layoutPreset: action.preset,
            nav: "editor",
            hasUserChosenNav: true,
            railCollapsed: true,
            explorerOpen: false,
            inspectorOpen: false,
          };
        case "diff_analysis":
          return {
            ...state,
            layoutPreset: action.preset,
            nav: "timeline",
            hasUserChosenNav: true,
            railCollapsed: true,
            explorerOpen: true,
            inspectorOpen: true,
          };
        case "timeline_fullscreen":
          return {
            ...state,
            layoutPreset: action.preset,
            nav: "timeline",
            hasUserChosenNav: true,
            railCollapsed: true,
            explorerOpen: false,
            inspectorOpen: false,
          };
        default:
          return {
            ...state,
            layoutPreset: "default",
            railCollapsed: true,
            explorerOpen:
              navSupportsExplorer(state.nav) && navAutoOpensExplorer(state.nav),
            inspectorOpen: true,
          };
      }
    }

    case "TOGGLE_RAIL":
      return { ...state, railCollapsed: !state.railCollapsed };

    case "SET_RAIL_COLLAPSED":
      return { ...state, railCollapsed: action.collapsed };

    case "TOGGLE_EXPLORER": {
      if (!navSupportsExplorer(state.nav)) {
        return state;
      }
      const nextOpen = !state.explorerOpen;
      return {
        ...state,
        explorerOpen: nextOpen,
        userPinnedExplorer: navAutoOpensExplorer(state.nav)
          ? true
          : state.userPinnedExplorer,
        pinnedExplorerValue: navAutoOpensExplorer(state.nav)
          ? nextOpen
          : state.pinnedExplorerValue,
        layoutPreset: "default",
      };
    }

    case "TOGGLE_INSPECTOR":
      return {
        ...state,
        inspectorOpen: !state.inspectorOpen,
        userPinnedInspector: true,
        layoutPreset: "default",
      };

    case "SET_INSPECTOR_TAB":
      return { ...state, inspectorTab: action.tab, inspectorOpen: true };

    case "SET_THEME":
      return { ...state, theme: action.theme };

    case "CYCLE_THEME": {
      const order: ThemeMode[] = ["auto", "light", "dark"];
      const idx = order.indexOf(state.theme);
      return { ...state, theme: order[(idx + 1) % order.length] };
    }

    case "SET_THEMES":
      return {
        ...state,
        themes: action.themes,
        activeThemeId: action.activeThemeId ?? state.activeThemeId,
        themeWarnings: action.warnings ?? state.themeWarnings,
      };

    case "SET_ACTIVE_THEME_ID":
      return {
        ...state,
        activeThemeId: action.activeThemeId,
      };

    case "SET_COMMAND_PALETTE":
      return { ...state, commandPaletteOpen: action.open };

    case "SET_BLIND_VOTE_OPEN":
      return { ...state, blindVoteOpen: action.open };

    case "SET_RUNNER": {
      const nextRunner = action.runner;
      const nextEffort = normalizeEffortForRunner(
        nextRunner,
        action.effort ?? state.selectedEffort,
      );
      return {
        ...state,
        selectedRunner: nextRunner,
        selectedModel: action.model ?? state.selectedModel,
        selectedMode: action.mode ?? state.selectedMode,
        selectedEffort: nextEffort,
      };
    }

    case "SET_CAPABILITIES": {
      const offline =
        action.capabilities.offlineMode ||
        (state.hasExternalKeysConfigured !== null &&
          !state.hasExternalKeysConfigured);
      return {
        ...state,
        capabilities: action.capabilities,
        offlineMode: offline,
      };
    }

    case "SET_SECRETS_STATUS": {
      const computed = computeKeylessOfflineMode(
        state.capabilities,
        action.secretsStatus,
      );
      return {
        ...state,
        hasExternalKeysConfigured: computed.hasExternalKeysConfigured,
        offlineMode: computed.offlineMode,
      };
    }

    case "SET_AUDIT_COUNT":
      return { ...state, auditCount: action.count };

    case "SET_WS_STATE":
      return { ...state, wsState: action.wsState };

    case "SELECT_CHANGE_UNIT":
      return { ...state, selectedChangeUnitSeq: action.seq };

    case "SELECT_STEP":
      return {
        ...state,
        selectedStep: action.step,
        inspectorTab: action.step ? "step" : state.inspectorTab,
        inspectorOpen: action.step ? true : state.inspectorOpen,
      };

    case "JUMP_TO_PROMPT_REF":
      return {
        ...state,
        nav: "editor",
        hasUserChosenNav: true,
        activeFilePath: action.file ?? state.activeFilePath,
        jumpTarget: {
          file: action.file,
          line: action.line,
          nonce: (state.jumpTarget?.nonce ?? 0) + 1,
        },
      };

    case "SET_DIAGNOSTICS":
      return {
        ...state,
        diagnostics: action.diagnostics,
        uiCards: action.uiCards,
      };

    case "EMERGENCY_STOP_TRIGGERED":
      return {
        ...state,
        emergencyStopActive: true,
        activeRun: state.activeRun
          ? { ...state.activeRun, status: "cancelled" }
          : null,
        auditCount: state.auditCount + 1,
        toastMessage: {
          kind: "fail",
          text: "Emergency Stop (⌘.) invoked: active process groups terminated and audited.",
        },
      };

    case "EMERGENCY_STOP_CLEARED":
      return { ...state, emergencyStopActive: false };

    case "SET_TOAST":
      return { ...state, toastMessage: action.toast };

    case "WS_EVENT_RECEIVED": {
      const ev = action.event;
      const nextSeq = Math.max(state.lastSeq, ev.seq);

      switch (ev.type) {
        case "auth_ok":
          return { ...state, lastSeq: nextSeq, wsState: "connected" };

        case "resync_required":
          return {
            ...state,
            lastSeq: nextSeq,
            toastMessage: {
              kind: "warn",
              text: `Event stream gap detected (${ev.payload.reason}); refreshing state from local API.`,
            },
          };

        case "experiment.status": {
          const p = ev.payload;
          const activeRun: ActiveRunTelemetry | null =
            p.status === "running"
              ? {
                  runId: p.experimentId,
                  experimentId: p.experimentId,
                  label: `Exp ${p.experimentId.slice(0, 8)} (${p.completedRuns}/${p.totalRuns})`,
                  completedRuns: p.completedRuns,
                  totalRuns: p.totalRuns,
                  status: p.status,
                }
              : null;
          const updatedExps = state.experiments.map((exp) =>
            exp.id === p.experimentId
              ? {
                  ...exp,
                  status: p.status,
                  completedRuns: p.completedRuns,
                  totalRuns: p.totalRuns,
                  spentUsd: p.spentUsd,
                  costCap: p.costCap,
                }
              : exp,
          );
          return {
            ...state,
            lastSeq: nextSeq,
            spentUsd: p.spentUsd,
            costCap: p.costCap,
            activeRun,
            experiments: updatedExps,
            toastMessage:
              p.status === "paused_cost_cap"
                ? {
                    kind: "warn",
                    text: `Experiment ${p.experimentId.slice(0, 8)} paused at cost cap $${p.costCap.toFixed(2)}. Use Resume to raise the cap.`,
                  }
                : state.toastMessage,
          };
        }

        case "run.timeline_step": {
          const prevSteps =
            state.activeTimeline?.runId === ev.payload.runId
              ? state.activeTimeline.steps
              : [];
          const filtered = prevSteps.filter(
            (s) => s.stepSeq !== ev.payload.step.stepSeq,
          );
          const steps = [...filtered, ev.payload.step].sort(
            (a, b) => a.stepSeq - b.stepSeq,
          );
          return {
            ...state,
            lastSeq: nextSeq,
            inspectorOpen:
              !isUtilityNav(state.nav) && !state.userPinnedInspector
                ? true
                : state.inspectorOpen,
            activeTimeline: {
              runId: ev.payload.runId,
              status:
                state.activeTimeline?.runId === ev.payload.runId
                  ? state.activeTimeline.status
                  : "passed",
              steps,
            },
          };
        }

        case "run.context_turn": {
          const p = ev.payload;
          const baseLedger: RunContextLedgerDTO =
            state.activeContextLedger &&
            state.activeContextLedger.runId === p.runId
              ? state.activeContextLedger
              : {
                  runId: p.runId,
                  contextCaptureStatus: "full",
                  turns: [],
                };
          const existing = baseLedger.turns.find((t) => t.turnSeq === p.turnSeq);
          const updatedTurn: RunContextTurnDTO = {
            runId: p.runId,
            turnSeq: p.turnSeq,
            systemPromptHash: existing?.systemPromptHash ?? "",
            toolsHash: existing?.toolsHash ?? "",
            messagesBlob: existing?.messagesBlob ?? "0".repeat(64),
            segments: p.segmentSummary.map((seg, idx) => ({
              kind: seg.kind,
              sourcePath:
                existing?.segments[idx]?.sourcePath ?? `${seg.kind}[${idx}]`,
              bytes: seg.bytes,
              estTokens: seg.estTokens,
              cached: existing?.segments[idx]?.cached,
              role: existing?.segments[idx]?.role,
              skillName: existing?.segments[idx]?.skillName,
            })),
            tokensIn: p.tokensIn,
            tokensCached: p.tokensCached,
            tokensOut: p.tokensOut,
            recordedAt: ev.at,
          };
          const nextTurns = [
            ...baseLedger.turns.filter((t) => t.turnSeq !== p.turnSeq),
            updatedTurn,
          ].sort((a, b) => a.turnSeq - b.turnSeq);

          return {
            ...state,
            lastSeq: nextSeq,
            inspectorOpen:
              !isUtilityNav(state.nav) && !state.userPinnedInspector
                ? true
                : state.inspectorOpen,
            activeContextLedger: {
              ...baseLedger,
              turns: nextTurns,
            },
          };
        }

        case "run.completed":
          return {
            ...state,
            lastSeq: nextSeq,
            spentUsd: Number((state.spentUsd + ev.payload.costUsd).toFixed(4)),
            activeRun:
              state.activeRun?.runId === ev.payload.runId ? null : state.activeRun,
            activeTimeline:
              state.activeTimeline?.runId === ev.payload.runId
                ? { ...state.activeTimeline, status: ev.payload.status }
                : state.activeTimeline,
          };

        case "verdict.updated": {
          const nextSyncedDiff =
            state.syncedDiff &&
            state.syncedDiff.experimentId === ev.payload.experimentId
              ? {
                  ...state.syncedDiff,
                  verdictDelta: state.syncedDiff.verdictDelta
                    ? {
                        ...state.syncedDiff.verdictDelta,
                        verdicts: ev.payload.verdicts,
                      }
                    : {
                        verdicts: ev.payload.verdicts,
                        costDeltaUsd: 0,
                        durationDeltaMs: 0,
                        tokensInDelta: 0,
                        tokensOutDelta: 0,
                        confoundWarnings: [],
                      },
                }
              : state.syncedDiff;
          return {
            ...state,
            lastSeq: nextSeq,
            experiments: state.experiments.map((exp) =>
              exp.id === ev.payload.experimentId
                ? { ...exp, verdicts: ev.payload.verdicts }
                : exp,
            ),
            syncedDiff: nextSyncedDiff,
          };
        }

        case "plugin.diagnostics":
          return {
            ...state,
            lastSeq: nextSeq,
            diagnostics: ev.payload.diagnostics,
            uiCards: ev.payload.uiCards,
          };

        case "plugin.progress": {
          const done =
            ev.payload.percentage !== undefined && ev.payload.percentage >= 100;
          return {
            ...state,
            lastSeq: nextSeq,
            pluginProgress: done ? null : ev.payload,
            toastMessage: {
              kind: "info",
              text: `${ev.payload.pluginId}: ${ev.payload.message}${
                ev.payload.percentage !== undefined
                  ? ` (${Math.round(ev.payload.percentage)}%)`
                  : ""
              }`,
            },
          };
        }

        case "security.alert":
          return {
            ...state,
            lastSeq: nextSeq,
            auditCount: Math.max(state.auditCount + 1, ev.payload.auditSeq),
            securityAlerts: [
              {
                code: ev.payload.code,
                pluginId: ev.payload.pluginId,
                message: ev.payload.message,
                auditSeq: ev.payload.auditSeq,
                at: ev.at,
              },
              ...state.securityAlerts,
            ].slice(0, 50),
            toastMessage: {
              kind: "fail",
              text: `Security Alert [${ev.payload.code}]: ${ev.payload.message}`,
            },
          };

        case "backup.progress":
          return {
            ...state,
            lastSeq: nextSeq,
            toastMessage: {
              kind: ev.payload.error ? "fail" : "info",
              text: `Backup (${ev.payload.phase})${ev.payload.verified ? " — verified" : ""}${ev.payload.error ? `: ${ev.payload.error}` : ""}`,
            },
          };

        case "sync.progress":
          return {
            ...state,
            lastSeq: nextSeq,
            toastMessage: {
              kind: ev.payload.error ? "fail" : "info",
              text: `Cloud Sync (${ev.payload.phase})${ev.payload.verified ? " — RLS verified" : ""}${ev.payload.error ? `: ${ev.payload.error}` : ""}`,
            },
          };

        default: {
          const _exhaustive: never = ev;
          return _exhaustive;
        }
      }
    }

    default: {
      const _exhaustive: never = action;
      return _exhaustive;
    }
  }
}
