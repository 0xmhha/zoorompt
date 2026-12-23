import type {
  CapabilitiesDTO,
  DiagnosticDTO,
  ExperimentSummaryDTO,
  ProjectDTO,
  RunContextLedgerDTO,
  RunTimelineDTO,
  SyncedDiffBundleDTO,
  TraceStepDTO,
  UICardDTO,
  VersionDTO,
  WSEventEnvelope,
} from "../api/schemas";
import type { WSConnectionState } from "../api/ws";

export type NavDestination =
  | "editor"
  | "playground"
  | "timeline"
  | "plugins"
  | "publish"
  | "tutorials"
  | "settings";

export type ThemeMode = "auto" | "light" | "dark";

export type InspectorTab = "context" | "step" | "review" | "claims" | "cards";

export interface ActiveRunTelemetry {
  runId: string;
  experimentId?: string;
  label: string;
  completedRuns: number;
  totalRuns: number;
  status: string;
}

export interface SecurityAlertEntry {
  code: string;
  pluginId?: string;
  message: string;
  auditSeq: number;
  at: string;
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

  nav: NavDestination;
  hasUserChosenNav: boolean;
  railCollapsed: boolean;
  explorerOpen: boolean;
  inspectorOpen: boolean;
  inspectorTab: InspectorTab;
  theme: ThemeMode;
  commandPaletteOpen: boolean;
  blindVoteOpen: boolean;

  selectedRunner: string;
  selectedModel: string;
  spentUsd: number;
  costCap: number;
  auditCount: number;
  wsState: WSConnectionState;
  lastSeq: number;
  activeRun: ActiveRunTelemetry | null;
  emergencyStopActive: boolean;

  capabilities: CapabilitiesDTO;
  offlineMode: boolean;

  selectedChangeUnitSeq: number | null;
  selectedStep: TraceStepDTO | null;
  syncedDiff: SyncedDiffBundleDTO | null;
  activeTimeline: RunTimelineDTO | null;
  activeContextLedger: RunContextLedgerDTO | null;

  diagnostics: DiagnosticDTO[];
  uiCards: UICardDTO[];
  securityAlerts: SecurityAlertEntry[];
  toastMessage: { kind: "info" | "warn" | "fail" | "pass"; text: string } | null;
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

    nav: "editor",
    hasUserChosenNav: false,
    railCollapsed: true,
    explorerOpen: true,
    inspectorOpen: true,
    inspectorTab: "context",
    theme: "auto",
    commandPaletteOpen: false,
    blindVoteOpen: false,

    selectedRunner: "claudecode",
    selectedModel: "claude-sonnet-4-6",
    spentUsd: 0.042,
    costCap: 1.0,
    auditCount: 14,
    wsState: "idle",
    lastSeq: 0,
    activeRun: null,
    emergencyStopActive: false,

    capabilities: {
      redactorInstalled: false,
      localModelsAvailable: true,
      keychainAvailable: true,
      offlineMode: false,
    },
    offlineMode: false,

    selectedChangeUnitSeq: null,
    selectedStep: null,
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
  | { type: "SELECT_PROJECT"; projectId: string }
  | { type: "SELECT_VERSION"; versionId: string }
  | { type: "SELECT_COMPARE_VERSION"; versionId: string }
  | { type: "SELECT_FILE"; path: string }
  | { type: "SELECT_EXPERIMENT"; experimentId: string }
  | { type: "APPEND_VERSION"; version: VersionDTO }
  | { type: "SET_NAV"; nav: NavDestination }
  | { type: "TOGGLE_RAIL" }
  | { type: "SET_RAIL_COLLAPSED"; collapsed: boolean }
  | { type: "TOGGLE_EXPLORER" }
  | { type: "TOGGLE_INSPECTOR" }
  | { type: "SET_INSPECTOR_TAB"; tab: InspectorTab }
  | { type: "SET_THEME"; theme: ThemeMode }
  | { type: "CYCLE_THEME" }
  | { type: "SET_COMMAND_PALETTE"; open: boolean }
  | { type: "SET_BLIND_VOTE_OPEN"; open: boolean }
  | { type: "SET_RUNNER"; runner: string; model?: string }
  | { type: "SET_CAPABILITIES"; capabilities: CapabilitiesDTO }
  | { type: "SET_WS_STATE"; wsState: WSConnectionState }
  | { type: "SELECT_CHANGE_UNIT"; seq: number | null }
  | { type: "SELECT_STEP"; step: TraceStepDTO | null }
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
        state.activeFilePath;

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
        nav: nextNav,
        syncedDiff: action.syncedDiff ?? state.syncedDiff,
        activeTimeline: action.timeline ?? state.activeTimeline,
        activeContextLedger: action.contextLedger ?? state.activeContextLedger,
        diagnostics: action.diagnostics ?? state.diagnostics,
        uiCards: action.uiCards ?? state.uiCards,
      };
    }

    case "SELECT_PROJECT":
      return {
        ...state,
        activeProjectId: action.projectId,
        hasUserChosenNav: false,
      };

    case "SELECT_VERSION":
      return { ...state, activeVersionId: action.versionId };

    case "SELECT_COMPARE_VERSION":
      return { ...state, compareVersionId: action.versionId };

    case "SELECT_FILE":
      return { ...state, activeFilePath: action.path };

    case "SELECT_EXPERIMENT":
      return { ...state, activeExperimentId: action.experimentId };

    case "APPEND_VERSION": {
      const nextVersions = [...state.versions, action.version];
      return {
        ...state,
        versions: nextVersions,
        compareVersionId: state.activeVersionId ?? state.compareVersionId,
        activeVersionId: action.version.id,
      };
    }

    case "SET_NAV":
      return { ...state, nav: action.nav, hasUserChosenNav: true };

    case "TOGGLE_RAIL":
      return { ...state, railCollapsed: !state.railCollapsed };

    case "SET_RAIL_COLLAPSED":
      return { ...state, railCollapsed: action.collapsed };

    case "TOGGLE_EXPLORER":
      return { ...state, explorerOpen: !state.explorerOpen };

    case "TOGGLE_INSPECTOR":
      return { ...state, inspectorOpen: !state.inspectorOpen };

    case "SET_INSPECTOR_TAB":
      return { ...state, inspectorTab: action.tab, inspectorOpen: true };

    case "SET_THEME":
      return { ...state, theme: action.theme };

    case "CYCLE_THEME": {
      const order: ThemeMode[] = ["auto", "light", "dark"];
      const idx = order.indexOf(state.theme);
      return { ...state, theme: order[(idx + 1) % order.length] };
    }

    case "SET_COMMAND_PALETTE":
      return { ...state, commandPaletteOpen: action.open };

    case "SET_BLIND_VOTE_OPEN":
      return { ...state, blindVoteOpen: action.open };

    case "SET_RUNNER":
      return {
        ...state,
        selectedRunner: action.runner,
        selectedModel: action.model ?? state.selectedModel,
      };

    case "SET_CAPABILITIES":
      return {
        ...state,
        capabilities: action.capabilities,
        offlineMode:
          action.capabilities.offlineMode || !action.capabilities.keychainAvailable,
      };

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
          return {
            ...state,
            lastSeq: nextSeq,
            spentUsd: p.spentUsd,
            costCap: p.costCap,
            activeRun,
            experiments: state.experiments.map((exp) =>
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
            ),
          };
        }

        case "run.timeline_step": {
          const prevSteps = state.activeTimeline?.steps ?? [];
          const filtered = prevSteps.filter(
            (s) => s.stepSeq !== ev.payload.step.stepSeq,
          );
          const steps = [...filtered, ev.payload.step].sort(
            (a, b) => a.stepSeq - b.stepSeq,
          );
          return {
            ...state,
            lastSeq: nextSeq,
            activeTimeline: {
              runId: ev.payload.runId,
              status: state.activeTimeline?.status ?? "passed",
              steps,
            },
          };
        }

        case "run.context_turn":
          return { ...state, lastSeq: nextSeq };

        case "run.completed":
          return {
            ...state,
            lastSeq: nextSeq,
            spentUsd: Number((state.spentUsd + ev.payload.costUsd).toFixed(4)),
            activeRun:
              state.activeRun?.runId === ev.payload.runId ? null : state.activeRun,
          };

        case "verdict.updated":
          return {
            ...state,
            lastSeq: nextSeq,
            experiments: state.experiments.map((exp) =>
              exp.id === ev.payload.experimentId
                ? { ...exp, verdicts: ev.payload.verdicts }
                : exp,
            ),
          };

        case "plugin.diagnostics":
          return {
            ...state,
            lastSeq: nextSeq,
            diagnostics: ev.payload.diagnostics,
            uiCards: ev.payload.uiCards,
          };

        case "plugin.progress":
          return {
            ...state,
            lastSeq: nextSeq,
            toastMessage: {
              kind: "info",
              text: `${ev.payload.pluginId}: ${ev.payload.message}`,
            },
          };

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
