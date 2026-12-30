import React, { useCallback, useEffect, useReducer, useRef, useState } from "react";
import { ApiError, apiClient, type GraderSpecInput } from "./api/client";
import type {
  AgentConfigDTO,
  AgentProviderDTO,
  AnalysisDTO,
  AuditEntryDTO,
  BackupConfigDTO,
  BlindPairDTO,
  CandidateFixDTO,
  CaseDTO,
  CatalogPluginDTO,
  ClaimDTO,
  DataClass,
  DivergenceReportDTO,
  DoctorCheckDTO,
  EnvironmentDTO,
  ExperimentDetailDTO,
  FixSecurityFindingDTO,
  GuideComposeResponseDTO,
  GuideEntryDTO,
  HistorySearchItemDTO,
  InstalledPluginDTO,
  LensDefinitionDTO,
  PlaygroundRunResponseDTO,
  PluginScanReportDTO,
  ProjectPlaybookDTO,
  ReleaseDTO,
  ReviewDTO,
  RuleEvidenceSummaryDTO,
  RunDetailDTO,
  RunnerDetailDTO,
  RunnerInfoDTO,
  ScenarioDTO,
  SecretStatusItem,
  StructuralDiagnosticDTO,
  SyncConfigDTO,
  VersionDTO,
  WorkshopDTO,
} from "./api/schemas";
import { ZooromptWSClient, buildLocalWSUrl } from "./api/ws";
import { AgentCenterModal } from "./components/agent";
import { BottomTelemetryStrip } from "./components/BottomTelemetryStrip";
import { BrandLockup } from "./components/BrandMark";
import {
  extractAndStripAuthCode,
  parseBootstrapCodeInput,
} from "./authBootstrap";
import { CommandPalette } from "./components/CommandPalette";
import {
  ConfirmConsentModal,
  CreateProjectModal,
  ImportVersionModal,
  type PendingConsentPrompt,
} from "./components/ProjectModals";
import { RightInspector } from "./components/RightInspector";
import {
  SecondaryExplorer,
  type HistorySearchQuery,
} from "./components/SecondaryExplorer";
import { TopBar } from "./components/TopBar";
import { UnifiedNavRail } from "./components/UnifiedNavRail";
import {
  bootReducer,
  createInitialBootState,
  isWorkspaceAuthorized,
} from "./state/bootReducer";
import { V1_CONTENT, V2_CONTENT } from "./state/demoFixtures";
import {
  createInitialWorkspaceState,
  navSupportsExplorer,
  workspaceReducer,
  type NavDestination,
} from "./state/workspaceReducer";
import { isEffortLevel } from "./utils/effortCatalog";
import {
  computeMascotPace,
  loadMascotPreference,
  saveMascotPreference,
  type StoredMascotPreference,
} from "./utils/mascotRegistry";
import { applyLSPTextEdits, parsePromptRef } from "./utils/textEdits";
import {
  applyThemePackToDocument,
  BUILTIN_FALLBACK_THEME,
  DEFAULT_THEME_ID,
} from "./utils/themeEngine";
import { BlindVoteModal } from "./views/BlindVoteModal";
import { EditorPlaygroundView } from "./views/EditorPlaygroundView";
import { PlaybookView } from "./views/PlaybookView";
import { PluginWorkbenchPanel } from "./views/PluginWorkbenchPanel";
import {
  PluginsGuardView,
  type PluginInvokeMethod,
} from "./views/PluginsGuardView";
import { PublishView } from "./views/PublishView";
import {
  SettingsSecurityView,
  type AuditFilterInput,
  type SettingsTab,
} from "./views/SettingsSecurityView";
import { SyncedDiffTimelineView } from "./views/SyncedDiffTimelineView";
import { TutorialsView } from "./views/TutorialsView";

export interface AppProps {
  initialAuthCode: string | null;
}

function triggerBlobDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.click();
  URL.revokeObjectURL(url);
}

export const App: React.FC<AppProps> = ({ initialAuthCode }) => {
  const [bootState, bootDispatch] = useReducer(
    bootReducer,
    initialAuthCode !== null,
    createInitialBootState,
  );
  const [ws, dispatch] = useReducer(
    workspaceReducer,
    undefined,
    createInitialWorkspaceState,
  );

  // Domain states — ALL initialized empty (ZERO silent DEMO_* fallbacks!)
  const [projectLoading, setProjectLoading] = useState(false);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState<string | null>(null);
  const [diffReloadToken, setDiffReloadToken] = useState(0);

  const [cases, setCases] = useState<CaseDTO[]>([]);
  const [scenarios, setScenarios] = useState<ScenarioDTO[]>([]);
  const [historyItems, setHistoryItems] = useState<HistorySearchItemDTO[]>([]);
  const [historySearching, setHistorySearching] = useState(false);

  const [experimentDetail, setExperimentDetail] =
    useState<ExperimentDetailDTO | null>(null);
  const [divergenceReport, setDivergenceReport] =
    useState<DivergenceReportDTO | null>(null);
  const [activeRunDetail, setActiveRunDetail] = useState<RunDetailDTO | null>(
    null,
  );

  const [guides, setGuides] = useState<GuideEntryDTO[]>([]);
  const [composedGuides, setComposedGuides] =
    useState<GuideComposeResponseDTO | null>(null);
  const [reviews, setReviews] = useState<ReviewDTO[]>([]);
  const [lenses, setLenses] = useState<LensDefinitionDTO[]>([]);
  const [analyses, setAnalyses] = useState<AnalysisDTO[]>([]);
  const [claims, setClaims] = useState<ClaimDTO[]>([]);

  const [blindPair, setBlindPair] = useState<BlindPairDTO | null>(null);
  const [blindLoading, setBlindLoading] = useState(false);
  const [blindSubmitting, setBlindSubmitting] = useState(false);
  const [blindEmptyMessage, setBlindEmptyMessage] = useState<string | null>(null);
  const [blindError, setBlindError] = useState<string | null>(null);
  const [blindVotesCount, setBlindVotesCount] = useState(0);

  const [installedPlugins, setInstalledPlugins] = useState<
    InstalledPluginDTO[]
  >([]);
  const [catalogPlugins, setCatalogPlugins] = useState<CatalogPluginDTO[]>([]);
  const [scanReport, setScanReport] = useState<PluginScanReportDTO | null>(null);
  const [ruleEvidence, setRuleEvidence] =
    useState<RuleEvidenceSummaryDTO | null>(null);
  const [releases, setReleases] = useState<ReleaseDTO[]>([]);
  const [workshops, setWorkshops] = useState<WorkshopDTO[]>([]);
  const [runners, setRunners] = useState<RunnerInfoDTO[]>([]);
  const [runnerDetails, setRunnerDetails] = useState<RunnerDetailDTO[]>([]);
  const [runnerDetailsLoading, setRunnerDetailsLoading] = useState(false);
  const [agentProviders, setAgentProviders] = useState<AgentProviderDTO[]>([]);
  const [agentConfig, setAgentConfig] = useState<AgentConfigDTO | null>(null);
  const [agentProvidersLoading, setAgentProvidersLoading] = useState(false);
  const [playbook, setPlaybook] = useState<ProjectPlaybookDTO | null>(null);
  const [playbookLoading, setPlaybookLoading] = useState(false);
  const [latestPlaygroundRun, setLatestPlaygroundRun] =
    useState<PlaygroundRunResponseDTO | null>(null);
  const [environments, setEnvironments] = useState<EnvironmentDTO[]>([]);
  const [secretsStatus, setSecretsStatus] = useState<SecretStatusItem[]>([]);
  const [doctorChecks, setDoctorChecks] = useState<DoctorCheckDTO[]>([]);
  const [auditLog, setAuditLog] = useState<AuditEntryDTO[]>([]);
  const [backupConfig, setBackupConfig] = useState<BackupConfigDTO | null>(null);
  const [syncConfig, setSyncConfig] = useState<SyncConfigDTO | null>(null);

  // Modals & cross-pane interactive helpers
  const [createProjectOpen, setCreateProjectOpen] = useState(false);
  const [createProjectBusy, setCreateProjectBusy] = useState(false);
  const [createProjectError, setCreateProjectError] = useState<string | null>(
    null,
  );

  const [importVersionOpen, setImportVersionOpen] = useState(false);
  const [importVersionBusy, setImportVersionBusy] = useState(false);
  const [importVersionError, setImportVersionError] = useState<string | null>(
    null,
  );
  const [importDiagnostics, setImportDiagnostics] = useState<
    StructuralDiagnosticDTO[]
  >([]);
  const [importExcludedPaths, setImportExcludedPaths] = useState<string[]>([]);

  const [pendingConsent, setPendingConsent] =
    useState<PendingConsentPrompt | null>(null);
  const [consentBusy, setConsentBusy] = useState(false);

  const [preloadedPlaygroundPrompt, setPreloadedPlaygroundPrompt] = useState<
    string | undefined
  >(undefined);
  const [preloadedScenarioId, setPreloadedScenarioId] = useState<string | null>(
    null,
  );
  const [manualCodeInput, setManualCodeInput] = useState("");
  const [settingsInitialTab, setSettingsInitialTab] =
    useState<SettingsTab>("appearance");
  const [pluginsInitialCategory, setPluginsInitialCategory] =
    useState<string>("all");
  const [mascotPreference, setMascotPreference] =
    useState<StoredMascotPreference>(() => loadMascotPreference());

  const handleChangeMascotPreference = useCallback(
    (next: StoredMascotPreference) => {
      setMascotPreference(next);
      saveMascotPreference(next);
    },
    [],
  );

  const wsClientRef = useRef<ZooromptWSClient | null>(null);
  const initialAuthCodeRef = useRef<string | null>(initialAuthCode);
  const bootstrapSeqRef = useRef(0);
  const inFlightCodeExchangeRef = useRef<Promise<void> | null>(null);
  const activeThemeIdRef = useRef<string>(ws.activeThemeId);
  activeThemeIdRef.current = ws.activeThemeId;
  const authorized = isWorkspaceAuthorized(bootState);

  // Sync theme override attribute on <html>
  useEffect(() => {
    const root = document.documentElement;
    if (ws.theme === "auto") {
      root.removeAttribute("data-theme");
    } else {
      root.setAttribute("data-theme", ws.theme);
    }
  }, [ws.theme]);

  // Apply active theme pack (built-in or approved theme plugin) via CSP-nonce <style>
  useEffect(() => {
    const resolved =
      ws.themes.find((t) => t.id === ws.activeThemeId) ??
      (ws.activeThemeId === DEFAULT_THEME_ID ? BUILTIN_FALLBACK_THEME : null);
    if (resolved) {
      applyThemePackToDocument(resolved);
    } else if (ws.themes.length > 0) {
      applyThemePackToDocument(BUILTIN_FALLBACK_THEME);
    }
  }, [ws.themes, ws.activeThemeId]);

  // Auto-dismiss info & pass toasts after 4.5s; keep warn/fail toasts persistent until dismissed
  useEffect(() => {
    if (!ws.toastMessage) return;
    if (ws.toastMessage.kind !== "info" && ws.toastMessage.kind !== "pass") {
      return;
    }
    const timer = window.setTimeout(() => {
      dispatch({ type: "SET_TOAST", toast: null });
    }, 4500);
    return () => window.clearTimeout(timer);
  }, [ws.toastMessage]);

  const showToast = useCallback(
    (kind: "info" | "warn" | "fail" | "pass", text: string) => {
      dispatch({ type: "SET_TOAST", toast: { kind, text } });
    },
    [],
  );

  const handleApiError = useCallback(
    (err: unknown, contextLabel: string) => {
      if (err instanceof ApiError) {
        const prefix = err.status
          ? `${err.status} ${err.code}`
          : err.code;
        showToast("fail", `${contextLabel} — ${prefix}: ${err.message}`);
        return;
      }
      const msg = err instanceof Error ? err.message : "Unexpected error";
      showToast("fail", `${contextLabel}: ${msg}`);
    },
    [showToast],
  );

  const refreshThemes = useCallback(async () => {
    try {
      const res = await apiClient.listThemes();
      dispatch({
        type: "SET_THEMES",
        themes: res.themes.length > 0 ? res.themes : [BUILTIN_FALLBACK_THEME],
        activeThemeId: res.activeThemeId || DEFAULT_THEME_ID,
        warnings: res.warnings ?? [],
      });
    } catch (err) {
      console.warn("[zoorompt] refreshThemes failed, falling back:", err);
      dispatch({
        type: "SET_THEMES",
        themes: [BUILTIN_FALLBACK_THEME],
        activeThemeId: DEFAULT_THEME_ID,
        warnings: [],
      });
    }
  }, []);

  const handleSelectTheme = useCallback(
    async (themeId: string) => {
      const prevThemeId = activeThemeIdRef.current;
      dispatch({ type: "SET_ACTIVE_THEME_ID", activeThemeId: themeId });
      try {
        const res = await apiClient.setActiveTheme(themeId);
        if (res.activeThemeId && res.activeThemeId !== themeId) {
          dispatch({
            type: "SET_ACTIVE_THEME_ID",
            activeThemeId: res.activeThemeId,
          });
        }
        showToast("pass", "테마가 적용되었습니다");
      } catch (err) {
        dispatch({ type: "SET_ACTIVE_THEME_ID", activeThemeId: prevThemeId });
        handleApiError(err, "테마 적용 실패");
      }
    },
    [showToast, handleApiError],
  );

  const autoPickedRunnerRef = useRef(false);
  const autoSyncedAgentRef = useRef(false);
  const activeProjectIdRef = useRef<string | null>(ws.activeProjectId);
  activeProjectIdRef.current = ws.activeProjectId;
  const selectedRunnerRef = useRef<string>(ws.selectedRunner);
  selectedRunnerRef.current = ws.selectedRunner;
  const selectedEffortRef = useRef(ws.selectedEffort);
  selectedEffortRef.current = ws.selectedEffort;

  const refreshAgentProviders = useCallback(async () => {
    setAgentProvidersLoading(true);
    try {
      const res = await apiClient.listAgentProviders();
      setAgentProviders(res.items);
      setAgentConfig(res.config);

      const currentId = selectedRunnerRef.current;
      const currentItem = res.items.find((p) => p.id === currentId);
      const defaultItem = res.config.defaultProviderId
        ? res.items.find((p) => p.id === res.config.defaultProviderId)
        : undefined;
      const firstVerified = [...res.items]
        .sort((a, b) => a.priority - b.priority)
        .find((p) => p.verified);

      const resolvedEffort = isEffortLevel(res.config.defaultEffort)
        ? res.config.defaultEffort
        : selectedEffortRef.current;

      const shouldAutoSync = !autoSyncedAgentRef.current || !currentItem?.verified;
      if (!autoSyncedAgentRef.current) {
        autoSyncedAgentRef.current = true;
      }
      if (shouldAutoSync) {
        if (defaultItem && defaultItem.verified) {
          dispatch({
            type: "SET_RUNNER",
            runner: defaultItem.id,
            model:
              res.config.defaultModel ||
              defaultItem.verifiedModel ||
              defaultItem.defaultModel,
            mode: defaultItem.supportsHarness ? "harness" : "controlled",
            effort: resolvedEffort,
          });
        } else if (firstVerified && !currentItem?.verified) {
          dispatch({
            type: "SET_RUNNER",
            runner: firstVerified.id,
            model: firstVerified.verifiedModel || firstVerified.defaultModel,
            mode: firstVerified.supportsHarness ? "harness" : "controlled",
            effort: resolvedEffort,
          });
        }
      }
    } catch (err) {
      console.warn("[zoorompt] refreshAgentProviders failed:", err);
    } finally {
      setAgentProvidersLoading(false);
    }
  }, []);

  const refreshRunnerDetails = useCallback(async () => {
    setRunnerDetailsLoading(true);
    try {
      const [detailsRes, cfgRes] = await Promise.allSettled([
        apiClient.listRunnerDetails(),
        apiClient.getRunnerConfig(),
      ]);
      if (detailsRes.status === "rejected") {
        console.warn(
          "[zoorompt] refreshRunnerDetails(listRunnerDetails) failed:",
          detailsRes.reason,
        );
      }
      if (cfgRes.status === "rejected") {
        console.warn(
          "[zoorompt] refreshRunnerDetails(getRunnerConfig) failed:",
          cfgRes.reason,
        );
      }
      const details =
        detailsRes.status === "fulfilled" ? detailsRes.value : [];
      const cfg = cfgRes.status === "fulfilled" ? cfgRes.value : null;
      if (detailsRes.status === "fulfilled") setRunnerDetails(details);

      // Auto-select persisted default or highest-priority available & auth-ready agent once on startup.
      if (!autoPickedRunnerRef.current && details.length > 0) {
        autoPickedRunnerRef.current = true;
        if (cfg && cfg.defaultRunner) {
          const match = details.find((d) => d.id === cfg.defaultRunner);
          if (match) {
            const eff = isEffortLevel(cfg.defaultEffort)
              ? cfg.defaultEffort
              : "medium";
            dispatch({
              type: "SET_RUNNER",
              runner: match.id,
              model: cfg.defaultModel || match.defaultModel,
              mode: match.supportsHarness ? "harness" : "controlled",
              effort: eff,
            });
            return;
          }
        }
        const best =
          details.find((d) => d.available && d.authReady) ??
          details.find((d) => d.available) ??
          details[0];
        if (best) {
          dispatch({
            type: "SET_RUNNER",
            runner: best.id,
            model: best.defaultModel,
            mode: best.supportsHarness ? "harness" : "controlled",
          });
        }
      }
    } finally {
      setRunnerDetailsLoading(false);
    }
  }, []);

  const refreshSystemState = useCallback(async () => {
    void refreshAgentProviders();
    void refreshRunnerDetails();
    void refreshThemes();
    const [
      healthRes,
      projectsRes,
      runRes,
      envRes,
      secRes,
      audRes,
      plgRes,
      catRes,
      tutRes,
      guidesRes,
      lensesRes,
      bakCfgRes,
      syncCfgRes,
    ] = await Promise.allSettled([
      apiClient.getHealth(),
      apiClient.listProjects({ limit: 100 }),
      apiClient.listRunners({ limit: 100 }),
      apiClient.listEnvironments({ limit: 50 }),
      apiClient.getSecretsStatus(),
      apiClient.listAudit({ limit: 50 }),
      apiClient.listPlugins({ limit: 100 }),
      apiClient.listPluginCatalog({ limit: 100 }),
      apiClient.listTutorials({ limit: 100 }),
      apiClient.listGuides({ limit: 100 }),
      apiClient.listLenses({ limit: 100 }),
      apiClient.getBackupConfig(),
      apiClient.getSyncConfig(),
    ]);

    const settledResults: readonly [string, PromiseSettledResult<unknown>][] = [
      ["health", healthRes],
      ["projects", projectsRes],
      ["runners", runRes],
      ["environments", envRes],
      ["secrets", secRes],
      ["audit", audRes],
      ["plugins", plgRes],
      ["pluginCatalog", catRes],
      ["tutorials", tutRes],
      ["guides", guidesRes],
      ["lenses", lensesRes],
      ["backupConfig", bakCfgRes],
      ["syncConfig", syncCfgRes],
    ];
    for (const [label, res] of settledResults) {
      if (res.status === "rejected") {
        console.warn(
          `[zoorompt] refreshSystemState(${label}) failed:`,
          res.reason,
        );
      }
    }

    if (healthRes.status === "fulfilled") {
      dispatch({
        type: "SET_CAPABILITIES",
        capabilities: healthRes.value.capabilities,
      });
      setDoctorChecks(healthRes.value.doctorChecks);
    }
    if (runRes.status === "fulfilled") setRunners(runRes.value.items);
    if (envRes.status === "fulfilled") setEnvironments(envRes.value.items);
    if (secRes.status === "fulfilled") {
      setSecretsStatus(secRes.value.providers);
      dispatch({
        type: "SET_SECRETS_STATUS",
        secretsStatus: secRes.value.providers,
      });
    }
    if (audRes.status === "fulfilled") {
      setAuditLog(audRes.value.items);
      const maxSeq = audRes.value.items.reduce(
        (m, row) => Math.max(m, row.seq),
        audRes.value.items.length,
      );
      dispatch({ type: "SET_AUDIT_COUNT", count: maxSeq });
    }
    if (plgRes.status === "fulfilled") setInstalledPlugins(plgRes.value.items);
    if (catRes.status === "fulfilled") setCatalogPlugins(catRes.value.items);
    if (tutRes.status === "fulfilled") setWorkshops(tutRes.value.items);
    if (guidesRes.status === "fulfilled") setGuides(guidesRes.value.items);
    if (lensesRes.status === "fulfilled") setLenses(lensesRes.value.items);
    if (bakCfgRes.status === "fulfilled") setBackupConfig(bakCfgRes.value);
    if (syncCfgRes.status === "fulfilled") setSyncConfig(syncCfgRes.value);

    if (projectsRes.status === "fulfilled") {
      const list = projectsRes.value.items;
      dispatch({ type: "SET_PROJECTS", projects: list });
      const userProjects = list.filter((p) => !p.name.startsWith("tutorial:"));
      const currentActiveId = activeProjectIdRef.current;
      const stillValid =
        currentActiveId !== null && list.some((p) => p.id === currentActiveId);
      if (!stillValid && userProjects.length > 0) {
        dispatch({ type: "SELECT_PROJECT", projectId: userProjects[0].id });
      }
    } else {
      handleApiError(projectsRes.reason, "Failed to load projects");
    }
  }, [handleApiError, refreshAgentProviders, refreshRunnerDetails, refreshThemes]);

  // Boot & Auth State Machine (D-18, RT-01)
  const startBootstrap = useCallback(
    async (codeToExchange: string | null) => {
      const seq = ++bootstrapSeqRef.current;
      const isCurrent = () => seq === bootstrapSeqRef.current;

      const connectWebSocket = (ticket: string) => {
        if (!isCurrent()) return;
        wsClientRef.current?.close();
        const client = new ZooromptWSClient({
          wsUrl: buildLocalWSUrl(window.location),
          fetchFreshTicket: async () => {
            const res = await apiClient.issueWSTicket();
            return res.wsTicket;
          },
          onStateChange: (wsState) => {
            if (!isCurrent()) return;
            dispatch({ type: "SET_WS_STATE", wsState });
            if (wsState === "reconnecting") {
              bootDispatch({
                type: "WS_DISCONNECTED",
                lastSeq: client.currentLastSeq,
              });
            }
          },
          onResyncRequired: () => {
            if (!isCurrent()) return;
            void refreshSystemState();
          },
          onEvent: (event) => {
            if (!isCurrent()) return;
            if (event.type === "auth_ok") {
              bootDispatch({
                type: "WS_AUTH_OK",
                sessionId: event.payload.sessionId,
              });
            }
            dispatch({ type: "WS_EVENT_RECEIVED", event });
            if (
              event.type === "verdict.updated" ||
              event.type === "run.completed" ||
              (event.type === "experiment.status" &&
                (event.payload.status === "completed" ||
                  event.payload.status === "paused_cost_cap" ||
                  event.payload.status === "cancelled"))
            ) {
              setDiffReloadToken((n) => n + 1);
            }
          },
        });
        wsClientRef.current = client;
        client.connect(ticket);
      };

      try {
        if (codeToExchange) {
          bootDispatch({ type: "START_EXCHANGE" });
          const exchangePromise = apiClient.exchangeAuthCode(codeToExchange);
          const settled = exchangePromise.then(
            () => undefined,
            () => undefined,
          );
          inFlightCodeExchangeRef.current = settled;
          let exchanged;
          try {
            exchanged = await exchangePromise;
          } finally {
            if (inFlightCodeExchangeRef.current === settled) {
              inFlightCodeExchangeRef.current = null;
            }
          }
          if (!isCurrent()) return;
          dispatch({
            type: "SET_CAPABILITIES",
            capabilities: exchanged.capabilities,
          });
          bootDispatch({
            type: "EXCHANGE_SUCCEEDED",
            wsTicket: exchanged.wsTicket,
            serverVersion: exchanged.serverVersion,
            capabilities: exchanged.capabilities,
          });
          connectWebSocket(exchanged.wsTicket);
        } else {
          // If an earlier mount (e.g., React StrictMode) is still exchanging the single-use #code,
          // wait for it to finish setting the HttpOnly cookie before attempting cookie resume.
          if (inFlightCodeExchangeRef.current) {
            await inFlightCodeExchangeRef.current;
            if (!isCurrent()) return;
          }
          bootDispatch({ type: "RESUME_EXISTING_COOKIE" });
          const [ticketRes, healthRes] = await Promise.all([
            apiClient.issueWSTicket(),
            apiClient.getHealth(),
          ]);
          if (!isCurrent()) return;
          dispatch({
            type: "SET_CAPABILITIES",
            capabilities: healthRes.capabilities,
          });
          setDoctorChecks(healthRes.doctorChecks);
          bootDispatch({
            type: "COOKIE_VALID_WS_TICKET",
            wsTicket: ticketRes.wsTicket,
            serverVersion: healthRes.version,
            capabilities: healthRes.capabilities,
          });
          connectWebSocket(ticketRes.wsTicket);
        }
      } catch (err) {
        if (!isCurrent()) return;
        if (err instanceof ApiError) {
          bootDispatch({
            type: "AUTH_FAILED",
            code: err.code,
            message: err.message,
            recoverable: err.code !== "AUTH_CODE_INVALID",
          });
        } else {
          bootDispatch({
            type: "AUTH_FAILED",
            code: "NETWORK_ERROR",
            message: "Unable to connect to local zoorompt server.",
            recoverable: true,
          });
        }
      }
    },
    [refreshSystemState],
  );

  useEffect(() => {
    // Consume initialAuthCode at most once (single-use D-18), while allowing StrictMode remounts
    // to resume via the already-set HttpOnly cookie once the initial exchange completes.
    const code = initialAuthCodeRef.current;
    initialAuthCodeRef.current = null;
    void startBootstrap(code);

    const onHashChange = () => {
      const freshCode = extractAndStripAuthCode(window.location, window.history);
      if (freshCode) {
        void startBootstrap(freshCode);
      }
    };
    window.addEventListener("hashchange", onHashChange);
    return () => {
      bootstrapSeqRef.current += 1;
      window.removeEventListener("hashchange", onHashChange);
      wsClientRef.current?.close();
      wsClientRef.current = null;
    };
  }, [startBootstrap]);

  // Initial system hydration ONLY after bootState reaches ready (D-18)
  const hydratedOnceRef = useRef(false);
  useEffect(() => {
    if (bootState.status === "ready" && !hydratedOnceRef.current) {
      hydratedOnceRef.current = true;
      void refreshSystemState();
    }
  }, [bootState.status, refreshSystemState]);

  const refreshPlaybook = useCallback(async (projectId: string) => {
    setPlaybookLoading(true);
    try {
      const pb = await apiClient.getProjectPlaybook(projectId);
      setPlaybook(pb);
    } catch {
      // Non-fatal; keep previous playbook state.
    } finally {
      setPlaybookLoading(false);
    }
  }, []);

  // Reactive Project Loader: re-fetch versions, cases, scenarios, experiments, releases, claims, history, playbook
  useEffect(() => {
    if (!authorized || !ws.activeProjectId) {
      setCases([]);
      setScenarios([]);
      setReleases([]);
      setClaims([]);
      setReviews([]);
      setAnalyses([]);
      setPlaybook(null);
      setExperimentDetail(null);
      setDivergenceReport(null);
      setActiveRunDetail(null);
      return;
    }

    const projectId = ws.activeProjectId;
    let cancelled = false;
    setProjectLoading(true);
    void refreshPlaybook(projectId);

    void Promise.allSettled([
      apiClient.listVersions(projectId, { limit: 100 }),
      apiClient.listExperiments(projectId, { limit: 100 }),
      apiClient.listCases(projectId, { limit: 100 }),
      apiClient.listScenarios(projectId, { limit: 100 }),
      apiClient.listReleases(projectId, { limit: 100 }),
      apiClient.listClaims(projectId, { limit: 100 }),
      apiClient.searchHistory({ projectId, limit: 30 }),
    ]).then(
      ([
        versRes,
        expsRes,
        casesRes,
        scenRes,
        relsRes,
        claimsRes,
        histRes,
      ]) => {
        if (cancelled) return;
        setProjectLoading(false);

        const versions =
          versRes.status === "fulfilled" ? versRes.value.items : [];
        const experiments =
          expsRes.status === "fulfilled" ? expsRes.value.items : [];

        setCases(casesRes.status === "fulfilled" ? casesRes.value.items : []);
        setScenarios(scenRes.status === "fulfilled" ? scenRes.value.items : []);
        setReleases(relsRes.status === "fulfilled" ? relsRes.value.items : []);
        setClaims(claimsRes.status === "fulfilled" ? claimsRes.value.items : []);
        setHistoryItems(
          histRes.status === "fulfilled" ? histRes.value.items : [],
        );

        dispatch({
          type: "HYDRATE_PROJECT_CONTEXT",
          projects: ws.projects,
          activeProjectId: projectId,
          versions,
          experiments,
        });
      },
    );

    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [authorized, ws.activeProjectId]);

  // Reactive Reviews Loader whenever activeProjectId or activeVersionId changes
  useEffect(() => {
    if (!authorized || !ws.activeProjectId || !ws.activeVersionId) {
      setReviews([]);
      return;
    }
    let cancelled = false;
    void apiClient
      .listReviews(ws.activeProjectId, ws.activeVersionId, { limit: 50 })
      .then((res) => {
        if (!cancelled) setReviews(res.items);
      })
      .catch(() => {
        if (!cancelled) setReviews([]);
      });
    return () => {
      cancelled = true;
    };
  }, [authorized, ws.activeProjectId, ws.activeVersionId]);

  // Reactive Synced Diff Loader whenever compareVersionId, activeVersionId, or activeExperimentId changes
  useEffect(() => {
    if (!authorized) return;
    const aId = ws.compareVersionId;
    const bId = ws.activeVersionId;
    if (!aId || !bId || aId === bId) {
      dispatch({ type: "SET_SYNCED_DIFF", syncedDiff: null });
      setDiffError(null);
      return;
    }

    let cancelled = false;
    setDiffLoading(true);
    setDiffError(null);

    void apiClient
      .getSyncedDiff({
        aVersionId: aId,
        bVersionId: bId,
        experimentId: ws.activeExperimentId ?? undefined,
      })
      .then((bundle) => {
        if (cancelled) return;
        dispatch({ type: "SET_SYNCED_DIFF", syncedDiff: bundle });
        setDiffLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setDiffLoading(false);
        setDiffError(
          err instanceof Error
            ? err.message
            : "Failed to load synchronized diff bundle.",
        );
      });

    return () => {
      cancelled = true;
    };
  }, [
    authorized,
    ws.compareVersionId,
    ws.activeVersionId,
    ws.activeExperimentId,
    diffReloadToken,
  ]);

  // Reactive Experiment Detail, Divergence & Analyses Loader whenever activeExperimentId changes
  useEffect(() => {
    if (!authorized || !ws.activeExperimentId) {
      setExperimentDetail(null);
      setDivergenceReport(null);
      setAnalyses([]);
      return;
    }
    const expId = ws.activeExperimentId;
    let cancelled = false;

    void Promise.allSettled([
      apiClient.getExperiment(expId),
      apiClient.listAnalyses(expId, { limit: 50 }),
    ]).then(([detailRes, anaRes]) => {
      if (cancelled) return;
      if (anaRes.status === "fulfilled") {
        setAnalyses(anaRes.value.items);
      } else {
        setAnalyses([]);
      }
      if (detailRes.status === "fulfilled") {
        const detail = detailRes.value;
        setExperimentDetail(detail);

        const armARun = detail.runs.find((r) => r.arm === "A");
        const armBRun = detail.runs.find(
          (r) =>
            r.arm === "B" &&
            (!armARun || (r.caseId === armARun.caseId && r.repeat === armARun.repeat)),
        );
        if (armARun && armBRun) {
          void apiClient
            .getRunDivergence(armARun.id, armBRun.id)
            .then((div) => {
              if (!cancelled) setDivergenceReport(div);
            })
            .catch(() => {
              if (!cancelled) setDivergenceReport(null);
            });
        } else {
          setDivergenceReport(null);
        }

        const firstRun = armBRun ?? armARun ?? detail.runs[0];
        if (firstRun) {
          dispatch({ type: "SELECT_RUN", runId: firstRun.id });
        }
      } else {
        setExperimentDetail(null);
        setDivergenceReport(null);
      }
    });

    return () => {
      cancelled = true;
    };
  }, [authorized, ws.activeExperimentId, diffReloadToken]);

  // Reactive Run Detail, Timeline & Context Loader whenever activeRunId changes
  useEffect(() => {
    if (!authorized || !ws.activeRunId) {
      setActiveRunDetail(null);
      dispatch({ type: "SET_ACTIVE_TIMELINE", timeline: null });
      dispatch({ type: "SET_ACTIVE_CONTEXT_LEDGER", contextLedger: null });
      return;
    }
    const runId = ws.activeRunId;
    let cancelled = false;

    void Promise.allSettled([
      apiClient.getRun(runId),
      apiClient.getRunTimeline(runId),
      apiClient.getRunContext(runId),
    ]).then(([runRes, tlRes, ctxRes]) => {
      if (cancelled) return;
      setActiveRunDetail(runRes.status === "fulfilled" ? runRes.value : null);
      dispatch({
        type: "SET_ACTIVE_TIMELINE",
        timeline: tlRes.status === "fulfilled" ? tlRes.value : null,
      });
      dispatch({
        type: "SET_ACTIVE_CONTEXT_LEDGER",
        contextLedger: ctxRes.status === "fulfilled" ? ctxRes.value : null,
      });
    });

    return () => {
      cancelled = true;
    };
  }, [authorized, ws.activeRunId]);

  const handleEmergencyStop = useCallback(() => {
    dispatch({ type: "EMERGENCY_STOP_TRIGGERED" });
    void apiClient
      .emergencyStop()
      .then((res) => {
        showToast(
          "warn",
          `Emergency Stop complete (${res.stoppedCount} active slot(s) terminated).`,
        );
      })
      .catch((err) => handleApiError(err, "Emergency Stop failed"));
  }, [showToast, handleApiError]);

  // Global keyboard shortcuts (⌘1-⌘6, ⌘,, ⌘\, ⌘B, ⌘I, ⌘K, ⌘.)
  useEffect(() => {
    if (!authorized) return;
    const onKeyDown = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (!mod) return;
      const navByDigit: Record<string, NavDestination> = {
        "1": "editor",
        "2": "playground",
        "3": "timeline",
        "4": "plugins",
        "5": "publish",
        "6": "tutorials",
        "7": "playbook",
        ",": "settings",
      };
      if (navByDigit[e.key]) {
        e.preventDefault();
        dispatch({ type: "SET_NAV", nav: navByDigit[e.key] });
      } else if (e.key === "\\") {
        e.preventDefault();
        dispatch({ type: "TOGGLE_RAIL" });
      } else if (e.key.toLowerCase() === "b") {
        e.preventDefault();
        dispatch({ type: "TOGGLE_EXPLORER" });
      } else if (e.key.toLowerCase() === "i") {
        e.preventDefault();
        dispatch({ type: "TOGGLE_INSPECTOR" });
      } else if (e.key.toLowerCase() === "k") {
        e.preventDefault();
        dispatch({ type: "SET_COMMAND_PALETTE", open: !ws.commandPaletteOpen });
      } else if (e.key === ".") {
        e.preventDefault();
        handleEmergencyStop();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [authorized, ws.commandPaletteOpen, handleEmergencyStop]);

  // Boot Gate (Zero project/run API calls until ready)
  if (!authorized) {
    return (
      <main className="boot-gate" data-testid="boot-gate">
        <div className="boot-card">
          <BrandLockup size={26} />
          {bootState.status === "auth_error" ? (
            <>
              <h1 className="type-title">Local Session Authentication Required</h1>
              <p className="prose">
                <span className="mono">{bootState.code}</span>:{" "}
                {bootState.message}
              </p>
              <p className="type-micro muted">
                Each <span className="mono">#code</span> link is single-use (30s
                TTL, D-18) and only authenticates the browser that opens it
                first — copying the URL into another browser requires a fresh
                code. Press <span className="mono">Enter</span> in the{" "}
                <span className="mono">zoorompt serve</span> terminal to print a
                fresh copyable link without auto-opening, or run{" "}
                <span className="mono">zoorompt open --no-browser</span> (or{" "}
                <span className="mono">
                  zoorompt open --browser &quot;Google Chrome&quot;
                </span>
                ), then paste the fresh link below.
              </p>
              <form
                className="stack-xs"
                onSubmit={(e) => {
                  e.preventDefault();
                  const parsed = parseBootstrapCodeInput(manualCodeInput);
                  setManualCodeInput("");
                  if (parsed) {
                    void startBootstrap(parsed);
                  } else {
                    bootDispatch({
                      type: "AUTH_FAILED",
                      code: "AUTH_CODE_INVALID",
                      message:
                        "Paste a valid single-use #code or full Bootstrap URL from zoorompt serve / zoorompt open.",
                      recoverable: true,
                    });
                  }
                }}
              >
                <input
                  type="password"
                  className="input mono"
                  autoComplete="off"
                  placeholder="Paste Bootstrap URL or single-use #code..."
                  aria-label="Single-use bootstrap code or URL"
                  value={manualCodeInput}
                  onChange={(e) => setManualCodeInput(e.target.value)}
                />
                <div className="row-inline">
                  <button
                    type="submit"
                    className="btn btn-primary"
                    disabled={manualCodeInput.trim().length === 0}
                  >
                    <span>Authenticate with Code</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => {
                      const fromHash = extractAndStripAuthCode(
                        window.location,
                        window.history,
                      );
                      void startBootstrap(fromHash);
                    }}
                  >
                    <span>Retry Cookie Session</span>
                  </button>
                </div>
              </form>
            </>
          ) : (
            <>
              <h1 className="type-title">Establishing Local Session</h1>
              <p className="prose mono">state: {bootState.status}</p>
              <p className="type-micro muted">
                Exchanging single-use fragment token for HttpOnly cookie and
                authenticating local WebSocket stream...
              </p>
            </>
          )}
        </div>
      </main>
    );
  }

  const activeProject =
    ws.projects.find((p) => p.id === ws.activeProjectId) ?? null;
  const activeVersion =
    ws.versions.find((v) => v.id === ws.activeVersionId) ??
    ws.versions[ws.versions.length - 1] ??
    null;

  // ---- Project Creation with D-10b 409 Consent Modal ----
  const executeCreateProject = async (input: {
    name: string;
    dataClass: DataClass;
    confirmRemoteBackup?: boolean;
  }) => {
    setCreateProjectBusy(true);
    setCreateProjectError(null);
    try {
      const created = await apiClient.createProject(input);
      dispatch({ type: "APPEND_PROJECT", project: created });
      setCreateProjectOpen(false);
      setPendingConsent(null);
      showToast(
        "pass",
        `Created project '${created.name}' (${created.dataClass}).`,
      );
    } catch (err) {
      if (
        err instanceof ApiError &&
        err.status === 409 &&
        err.code === "REMOTE_BACKUP_CONSENT_REQUIRED"
      ) {
        setPendingConsent({
          kind: "remote_backup",
          title: "Remote Backup Consent Required (D-10b)",
          message: err.message,
          details: err.details,
          confirmLabel: "Confirm & Create local-only Project",
          onConfirm: async () => {
            setConsentBusy(true);
            try {
              await executeCreateProject({
                ...input,
                confirmRemoteBackup: true,
              });
            } finally {
              setConsentBusy(false);
            }
          },
        });
        return;
      }
      const msg =
        err instanceof Error ? err.message : "Failed to create project";
      setCreateProjectError(msg);
      handleApiError(err, "Create project failed");
    } finally {
      setCreateProjectBusy(false);
    }
  };

  // Explicit user-initiated "Load Sample Project" -> calls REAL backend endpoints!
  const handleLoadSampleProject = async () => {
    try {
      const proj = await apiClient.createProject({
        name: "sample-chart-skill",
        dataClass: "shareable",
      });
      const v1 = await apiClient.saveVersion(proj.id, {
        kind: "skill",
        parentVersionId: null,
        label: "v1-baseline",
        originKind: "import",
        files: [{ path: "SKILL.md", content: V1_CONTENT }],
      });
      await apiClient.saveVersion(proj.id, {
        kind: "skill",
        parentVersionId: v1.id,
        label: "v2-strict-stdlib",
        originKind: "edit",
        files: [{ path: "SKILL.md", content: V2_CONTENT }],
      });
      await apiClient.createCase(proj.id, {
        name: "quarterly-revenue-chart",
        message:
          "Read data.csv (month,revenue) and generate report.html with an inline SVG chart without installing packages.",
      });
      dispatch({ type: "APPEND_PROJECT", project: proj });
      showToast(
        "pass",
        "Seeded sample project with 2 immutable versions and 1 test case on the real local backend.",
      );
    } catch (err) {
      handleApiError(err, "Load Sample Project failed");
    }
  };

  // ---- Version Import with D-10f 409 Class Elevation Confirmation Modal ----
  const executeImportVersion = async (input: {
    localPath?: string;
    label: string;
    kind: "file" | "skill" | "plugin";
    files?: { path: string; content: string }[];
    confirmElevation?: boolean;
  }) => {
    if (!activeProject) return;
    setImportVersionBusy(true);
    setImportVersionError(null);
    try {
      const res = await apiClient.importVersion(activeProject.id, {
        localPath: input.localPath,
        kind: input.kind,
        files: input.files,
        parentVersionId: activeVersion?.id ?? undefined,
        label: input.label,
        originKind: "import",
        confirmElevation: input.confirmElevation,
      });
      setImportDiagnostics(res.diagnostics);
      setImportExcludedPaths(res.excludedPaths);
      dispatch({ type: "APPEND_VERSION", version: res.version });
      setPendingConsent(null);
      showToast(
        "pass",
        `Imported immutable version ${res.version.id.slice(0, 8)} (${res.diagnostics.length} preflight diagnostic(s)).`,
      );
      if (res.diagnostics.length === 0 && res.excludedPaths.length === 0) {
        setImportVersionOpen(false);
      }
    } catch (err) {
      if (
        err instanceof ApiError &&
        err.status === 409 &&
        err.code === "CLASS_ELEVATION_CONFIRM_REQUIRED"
      ) {
        setPendingConsent({
          kind: "class_elevation",
          title: "Data Class Elevation Confirmation Required (D-10f)",
          message: err.message,
          details: err.details,
          confirmLabel: "Confirm Elevation & Import Version",
          onConfirm: async () => {
            setConsentBusy(true);
            try {
              await executeImportVersion({ ...input, confirmElevation: true });
            } finally {
              setConsentBusy(false);
            }
          },
        });
        return;
      }
      const msg =
        err instanceof Error ? err.message : "Failed to import version";
      setImportVersionError(msg);
      handleApiError(err, "Version import failed");
    } finally {
      setImportVersionBusy(false);
    }
  };

  // ---- Save Child Version (Multi-file + 409 Class Elevation + 403 N-11 Security Findings) ----
  const executeSaveChildVersion = async (params: {
    label: string;
    files: { path: string; content: string }[];
    originKind: "edit" | "fix" | "suggestion";
    originId?: string;
    confirmElevation?: boolean;
    acknowledgeSecurityFindings?: boolean;
  }): Promise<VersionDTO | null> => {
    if (!activeProject) return null;
    try {
      const saved = await apiClient.saveVersion(activeProject.id, {
        kind: activeVersion?.kind ?? "skill",
        parentVersionId: activeVersion?.id ?? null,
        label: params.label,
        originKind: params.originKind,
        originId: params.originId,
        files: params.files,
        confirmElevation: params.confirmElevation,
        acknowledgeSecurityFindings: params.acknowledgeSecurityFindings,
      });
      dispatch({ type: "APPEND_VERSION", version: saved });
      setPendingConsent(null);
      showToast(
        "pass",
        `Saved immutable child version ${saved.id.slice(0, 8)} (${params.label}).`,
      );
      return saved;
    } catch (err) {
      if (
        err instanceof ApiError &&
        err.status === 409 &&
        err.code === "CLASS_ELEVATION_CONFIRM_REQUIRED"
      ) {
        setPendingConsent({
          kind: "class_elevation",
          title: "Data Class Elevation Confirmation (D-10f)",
          message: err.message,
          details: err.details,
          confirmLabel: "Confirm Elevation & Save Version",
          onConfirm: async () => {
            setConsentBusy(true);
            try {
              await executeSaveChildVersion({
                ...params,
                confirmElevation: true,
              });
            } finally {
              setConsentBusy(false);
            }
          },
        });
        return null;
      }
      if (
        err instanceof ApiError &&
        err.status === 403 &&
        Array.isArray(err.details?.securityFindings)
      ) {
        setPendingConsent({
          kind: "security_findings",
          title: "Candidate Fix Triggered Static Security Scan (N-11)",
          message: err.message,
          details: err.details,
          securityFindings:
            err.details.securityFindings as FixSecurityFindingDTO[],
          confirmLabel: "Acknowledge Findings & Save Candidate Version",
          onConfirm: async () => {
            setConsentBusy(true);
            try {
              await executeSaveChildVersion({
                ...params,
                acknowledgeSecurityFindings: true,
              });
            } finally {
              setConsentBusy(false);
            }
          },
        });
        return null;
      }
      handleApiError(err, "Save child version failed");
      return null;
    }
  };

  // ---- Blind Pairwise Voting (100% Live Queue) ----
  const fetchNextBlindPair = async (expId: string) => {
    setBlindLoading(true);
    setBlindError(null);
    setBlindEmptyMessage(null);
    try {
      const pair = await apiClient.getNextBlindPair(expId);
      setBlindPair(pair);
    } catch (err) {
      setBlindPair(null);
      if (err instanceof ApiError && err.status === 404) {
        setBlindEmptyMessage(err.message);
      } else {
        setBlindError(
          err instanceof Error ? err.message : "Failed to fetch next blind pair.",
        );
      }
    } finally {
      setBlindLoading(false);
    }
  };

  const handleOpenBlindVote = () => {
    if (!ws.activeExperimentId) {
      showToast("warn", "Select an experiment before opening Blind Vote.");
      return;
    }
    setBlindVotesCount(0);
    dispatch({ type: "SET_BLIND_VOTE_OPEN", open: true });
    void fetchNextBlindPair(ws.activeExperimentId);
  };

  const handleSubmitBlindVote = (choice: "left" | "right" | "tie") => {
    if (!ws.activeExperimentId || !blindPair) return;
    const expId = ws.activeExperimentId;
    setBlindSubmitting(true);
    setBlindError(null);
    void apiClient
      .submitBlindVote(expId, { pairId: blindPair.pairId, choice })
      .then(async () => {
        setBlindVotesCount((c) => c + 1);
        showToast("pass", `Recorded server-masked blind vote (${choice}).`);
        await fetchNextBlindPair(expId);
      })
      .catch((err) => {
        setBlindError(
          err instanceof Error ? err.message : "Failed to submit blind vote.",
        );
      })
      .finally(() => setBlindSubmitting(false));
  };

  const handleOpenHistoryHit = (item: HistorySearchItemDTO) => {
    if (item.experimentId) {
      dispatch({ type: "SELECT_EXPERIMENT", experimentId: item.experimentId });
    }
    dispatch({ type: "SELECT_CHANGE_UNIT", seq: item.changeUnitSeq });
    dispatch({ type: "SET_NAV", nav: "timeline" });
  };

  const handleSearchHistory = (query: HistorySearchQuery) => {
    setHistorySearching(true);
    void apiClient
      .searchHistory({
        q: query.q || undefined,
        kind: query.kind,
        model: query.model,
        includeTutorials: query.includeTutorials,
        projectId: activeProject?.id,
        limit: 50,
      })
      .then((res) => setHistoryItems(res.items))
      .catch((err) => handleApiError(err, "Sentence history search failed"))
      .finally(() => setHistorySearching(false));
  };

  const handleAcceptInspectorFix = async (
    fix: CandidateFixDTO,
    originKind: "fix" | "suggestion",
    originId?: string,
  ) => {
    if (!activeVersion) return;
    const baseFiles: Record<string, string> = {};
    for (const f of activeVersion.files ?? []) {
      baseFiles[f.path] = f.content ?? "";
    }
    if (Object.keys(baseFiles).length === 0) {
      baseFiles[ws.activeFilePath] = "";
    }
    const grouped = new Map<string, typeof fix.edits>();
    for (const e of fix.edits) {
      const targetFile = e.file || ws.activeFilePath;
      const list = grouped.get(targetFile) ?? [];
      list.push(e);
      grouped.set(targetFile, list);
    }
    for (const [file, edits] of grouped.entries()) {
      baseFiles[file] = applyLSPTextEdits(baseFiles[file] ?? "", edits);
    }
    await executeSaveChildVersion({
      label: `${originKind}: ${fix.title.slice(0, 28)}`,
      files: Object.entries(baseFiles).map(([path, content]) => ({
        path,
        content,
      })),
      originKind,
      originId,
    });
  };

  const refreshProjectExperiments = async () => {
    if (!activeProject) return;
    const res = await apiClient.listExperiments(activeProject.id, { limit: 100 });
    dispatch({ type: "SET_EXPERIMENTS", experiments: res.items });
  };

  const refreshProjectVersions = async (projectId: string) => {
    try {
      const [versRes, expsRes] = await Promise.all([
        apiClient.listVersions(projectId, { limit: 100 }),
        apiClient.listExperiments(projectId, { limit: 100 }),
      ]);
      dispatch({ type: "SET_VERSIONS", versions: versRes.items });
      dispatch({ type: "SET_EXPERIMENTS", experiments: expsRes.items });
    } catch (err) {
      handleApiError(err, "Failed to refresh versions after placement sweep");
    }
  };

  const selectedAgentProvider =
    agentProviders.find((p) => p.id === ws.selectedRunner) ?? null;
  const selectedRunnerDetail =
    runnerDetails.find((r) => r.id === ws.selectedRunner) ?? null;
  const hasReadyOAuthOrLocalRunner =
    agentProviders.some((p) => p.verified || (p.available && p.authReady)) ||
    runnerDetails.some((r) => r.available && r.authReady) ||
    runners.some(
      (r) =>
        r.available &&
        (r.id === "claudecode" ||
          r.id === "antigravity" ||
          r.id === "ollama"),
    );
  const selectedReady = selectedAgentProvider
    ? selectedAgentProvider.verified ||
      (selectedAgentProvider.available && selectedAgentProvider.authReady)
    : selectedRunnerDetail
      ? selectedRunnerDetail.available && selectedRunnerDetail.authReady
      : hasReadyOAuthOrLocalRunner;
  const effectiveOfflineMode =
    ws.capabilities.offlineMode ||
    (!runnerDetailsLoading &&
      !agentProvidersLoading &&
      ws.offlineMode &&
      !selectedReady &&
      !hasReadyOAuthOrLocalRunner);
  const activePluginForPanel =
    ws.activePluginInstallId
      ? installedPlugins.find(
          (p) => p.installId === ws.activePluginInstallId,
        ) ?? null
      : null;
  const explorerSupported = navSupportsExplorer(ws.nav);
  const mascotPace = computeMascotPace({
    activeRun: ws.activeRun,
    pluginProgress: ws.pluginProgress,
    busy:
      projectLoading ||
      diffLoading ||
      playbookLoading ||
      agentProvidersLoading ||
      runnerDetailsLoading,
  });

  return (
    <div className="app-shell" data-testid="zoorompt-workbench">
      {/* Zone 1: Top Bar (40px) */}
      <TopBar
        projects={ws.projects}
        activeProject={activeProject}
        runners={runners}
        runnerDetails={runnerDetails}
        agentProviders={agentProviders}
        selectedRunner={ws.selectedRunner}
        selectedModel={ws.selectedModel}
        selectedMode={ws.selectedMode}
        selectedEffort={ws.selectedEffort}
        layoutPreset={ws.layoutPreset}
        uiMode={ws.uiMode}
        spentUsd={ws.spentUsd}
        costCap={ws.costCap}
        theme={ws.theme}
        themes={ws.themes}
        activeThemeId={ws.activeThemeId}
        mascotPreference={mascotPreference}
        mascotPace={mascotPace}
        offlineMode={effectiveOfflineMode}
        explorerSupported={explorerSupported}
        explorerOpen={ws.explorerOpen && explorerSupported}
        inspectorOpen={ws.inspectorOpen}
        onSelectProject={(projectId) =>
          dispatch({ type: "SELECT_PROJECT", projectId })
        }
        onOpenCreateProject={() => {
          setCreateProjectError(null);
          setCreateProjectOpen(true);
        }}
        onSelectRunner={(runner, model, mode, effort) =>
          dispatch({ type: "SET_RUNNER", runner, model, mode, effort })
        }
        onApplyLayoutPreset={(preset) =>
          dispatch({ type: "APPLY_LAYOUT_PRESET", preset })
        }
        onSetUIMode={(mode) => dispatch({ type: "SET_UI_MODE", mode })}
        onOpenAgentCenter={() => {
          dispatch({ type: "SET_AGENT_MODAL_OPEN", open: true });
          void refreshAgentProviders();
          void refreshRunnerDetails();
        }}
        onOpenCommandPalette={() =>
          dispatch({ type: "SET_COMMAND_PALETTE", open: true })
        }
        onCycleTheme={() => dispatch({ type: "CYCLE_THEME" })}
        onSelectTheme={(themeId) => void handleSelectTheme(themeId)}
        onOpenThemeGallery={() => {
          setSettingsInitialTab("appearance");
          dispatch({ type: "SET_NAV", nav: "settings" });
        }}
        onOpenMascotSettings={() => {
          setSettingsInitialTab("appearance");
          dispatch({ type: "SET_NAV", nav: "settings" });
        }}
        onToggleExplorer={() => dispatch({ type: "TOGGLE_EXPLORER" })}
        onToggleInspector={() => dispatch({ type: "TOGGLE_INSPECTOR" })}
      />

      {/* Zone 2 & 3: Navigation Rail + Explorer + Main Stage + Right Inspector */}
      <div className="workbench-body">
        <UnifiedNavRail
          activeNav={ws.nav}
          collapsed={ws.railCollapsed}
          installedPlugins={installedPlugins}
          activePluginInstallId={ws.activePluginInstallId}
          onSelectNav={(nav) => dispatch({ type: "SET_NAV", nav })}
          onSelectPluginPanel={(installId) =>
            dispatch({ type: "OPEN_PLUGIN_PANEL", installId })
          }
          onToggleCollapsed={() => dispatch({ type: "TOGGLE_RAIL" })}
        />

        {ws.explorerOpen && explorerSupported && (
          <SecondaryExplorer
            activeNav={ws.nav}
            onClose={() => dispatch({ type: "TOGGLE_EXPLORER" })}
            hasActiveProject={activeProject !== null}
            loading={projectLoading}
            versions={ws.versions}
            activeVersionId={ws.activeVersionId}
            compareVersionId={ws.compareVersionId}
            activeFilePath={ws.activeFilePath}
            cases={cases}
            scenarios={scenarios}
            experiments={ws.experiments}
            activeExperimentId={ws.activeExperimentId}
            historyItems={historyItems}
            historySearching={historySearching}
            onOpenImportVersion={() => {
              setImportVersionError(null);
              setImportDiagnostics([]);
              setImportExcludedPaths([]);
              setImportVersionOpen(true);
            }}
            onSelectVersion={(versionId) =>
              dispatch({ type: "SELECT_VERSION", versionId })
            }
            onSelectCompareVersion={(versionId) =>
              dispatch({ type: "SELECT_COMPARE_VERSION", versionId })
            }
            onSelectFile={(path) => dispatch({ type: "SELECT_FILE", path })}
            onSelectCase={(c) => {
              setPreloadedPlaygroundPrompt(c.message ?? "");
              setPreloadedScenarioId(c.scenarioId ?? null);
              dispatch({ type: "SET_NAV", nav: "playground" });
            }}
            onSelectScenario={(s) => {
              setPreloadedScenarioId(s.id);
              dispatch({ type: "SET_NAV", nav: "playground" });
            }}
            onSelectExperiment={(experimentId) => {
              dispatch({ type: "SELECT_EXPERIMENT", experimentId });
              dispatch({ type: "SET_NAV", nav: "timeline" });
            }}
            onOpenHistoryHit={handleOpenHistoryHit}
            onSearchHistory={handleSearchHistory}
          />
        )}

        <main className="main-stage">
          {ws.toastMessage && (
            <div
              className="toast-bar"
              data-kind={ws.toastMessage.kind}
              role="status"
              aria-live="polite"
            >
              <span>{ws.toastMessage.text}</span>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => dispatch({ type: "SET_TOAST", toast: null })}
              >
                <span>Dismiss</span>
              </button>
            </div>
          )}

          {(ws.nav === "editor" || ws.nav === "playground") && (
            <EditorPlaygroundView
              mode={ws.nav}
              project={activeProject}
              versions={ws.versions}
              activeVersion={activeVersion}
              activeFilePath={ws.activeFilePath}
              jumpTarget={ws.jumpTarget}
              diagnostics={ws.diagnostics}
              cases={cases}
              scenarios={scenarios}
              experiments={ws.experiments}
              installedPlugins={installedPlugins}
              selectedRunner={ws.selectedRunner}
              selectedModel={ws.selectedModel}
              selectedMode={ws.selectedMode}
              selectedEffort={ws.selectedEffort}
              offlineMode={effectiveOfflineMode}
              uiMode={ws.uiMode}
              latestPlaygroundRun={latestPlaygroundRun}
              preloadedPlaygroundPrompt={preloadedPlaygroundPrompt}
              preloadedScenarioId={preloadedScenarioId}
              onModeChange={(next) => dispatch({ type: "SET_NAV", nav: next })}
              onSelectFile={(path) => dispatch({ type: "SELECT_FILE", path })}
              onOpenAgentCenter={() => {
                dispatch({ type: "SET_AGENT_MODAL_OPEN", open: true });
                void refreshAgentProviders();
                void refreshRunnerDetails();
              }}
              onOpenTutorials={() =>
                dispatch({ type: "SET_NAV", nav: "tutorials" })
              }
              onOptimizeVersion={async (input) => {
                if (!activeProject || !activeVersion) return null;
                try {
                  const res = await apiClient.optimizeVersion(
                    activeProject.id,
                    activeVersion.id,
                    {
                      ...input,
                      runner: ws.selectedRunner,
                      model: ws.selectedModel,
                      effort: ws.selectedEffort,
                      confirmProvider: true,
                    },
                  );
                  showToast(
                    "pass",
                    `AI 개선안이 생성되었습니다 (${res.model}, ${res.latencyMs}ms). Diff를 확인 후 새 버전으로 적용하세요.`,
                  );
                  return res;
                } catch (err) {
                  handleApiError(err, "AI 프롬프트 최적화 실패");
                  return null;
                }
              }}
              onQuickCompare={async (input) => {
                if (!activeProject) return null;
                try {
                  const res = await apiClient.quickCompare(activeProject.id, {
                    ...input,
                    runner: ws.selectedRunner,
                    model: ws.selectedModel,
                    mode: ws.selectedMode,
                    effort: ws.selectedEffort,
                    confirmProvider: true,
                  });
                  await refreshProjectExperiments();
                  dispatch({
                    type: "SELECT_EXPERIMENT",
                    experimentId: res.experimentId,
                  });
                  showToast(
                    "pass",
                    `v1 vs v2 비교 실험(${res.experimentId.slice(0, 8)})을 시작했습니다 (${res.runner} / ${res.model}).`,
                  );
                  return res;
                } catch (err) {
                  handleApiError(err, "Quick A/B 비교 시작 실패");
                  return null;
                }
              }}
              onNavigateToExperiment={(experimentId) => {
                dispatch({ type: "SELECT_EXPERIMENT", experimentId });
                dispatch({ type: "SET_NAV", nav: "timeline" });
              }}
              onQuickSavePlaybookNote={async (input) => {
                if (!activeProject) return;
                try {
                  await apiClient.addPlaybookNote(activeProject.id, input);
                  await refreshPlaybook(activeProject.id);
                  showToast("pass", `플레이북에 '${input.title}' 노트를 기록했습니다.`);
                } catch (err) {
                  handleApiError(err, "플레이북 노트 저장 실패");
                }
              }}
              onOpenCreateProject={() => {
                setCreateProjectError(null);
                setCreateProjectOpen(true);
              }}
              onOpenImportVersion={() => {
                setImportVersionError(null);
                setImportDiagnostics([]);
                setImportExcludedPaths([]);
                setImportVersionOpen(true);
              }}
              onLoadSampleProject={handleLoadSampleProject}
              onSaveChildVersion={(label, files, originKind, originId) =>
                executeSaveChildVersion({ label, files, originKind, originId })
              }
              onPromptChanged={(file, content) => {
                if (!activeProject) return;
                void apiClient
                  .notifyPromptChanged(activeProject.id, {
                    file,
                    content,
                    baseVersionId: activeVersion?.id,
                    targetModel: ws.selectedModel,
                  })
                  .then((res) => {
                    dispatch({
                      type: "SET_DIAGNOSTICS",
                      diagnostics: res.diagnostics,
                      uiCards: res.uiCards,
                    });
                  })
                  .catch(() => {
                    // Keystroke debounce failures are non-fatal; explicit plugin invoke surfaces errors.
                  });
              }}
              onInvokeEditorPlugin={async (installId, method, files) => {
                if (!activeProject) return null;
                try {
                  const params =
                    method === "linter/check"
                      ? {
                          projectId: activeProject.id,
                          versionId: activeVersion?.id ?? "",
                          targetModel: ws.selectedModel,
                          files: files.map((f) => ({
                            path: f.path,
                            text: f.content,
                          })),
                        }
                      : {
                          file: ws.activeFilePath,
                          text:
                            files.find((f) => f.path === ws.activeFilePath)
                              ?.content ?? "",
                        };
                  const res = await apiClient.invokePlugin(installId, {
                    method,
                    dataClass: activeProject.dataClass,
                    projectId: activeProject.id,
                    params,
                  });
                  showToast("pass", `Plugin ${method} completed.`);
                  return res;
                } catch (err) {
                  handleApiError(err, `Plugin ${method} failed`);
                  return null;
                }
              }}
              onCreateCase={async (input: {
                name?: string;
                message?: string;
                scenarioId?: string;
                graders?: GraderSpecInput[];
                files?: { path: string; content: string }[];
                evalFolder?: string;
              }) => {
                if (!activeProject) return;
                try {
                  const res = await apiClient.createCase(activeProject.id, input);
                  if ("items" in res) {
                    setCases((prev) => [...prev, ...res.items]);
                    showToast(
                      "pass",
                      `Imported ${res.items.length} case(s) from eval folder.`,
                    );
                  } else {
                    setCases((prev) => [...prev, res]);
                    showToast("pass", `Added immutable case '${res.name}'.`);
                  }
                } catch (err) {
                  handleApiError(err, "Create case failed");
                }
              }}
              onSaveScenario={async (name, turns, runId) => {
                if (!activeProject) return;
                try {
                  const created = await apiClient.createScenario(
                    activeProject.id,
                    { name, turns, runId },
                  );
                  setScenarios((prev) => [...prev, created]);
                  showToast(
                    "pass",
                    `Saved multi-turn scenario '${created.name}' (${created.turns.length} turns).`,
                  );
                } catch (err) {
                  handleApiError(err, "Save scenario failed");
                }
              }}
              onLaunchPlayground={async (params) => {
                const targetVersionId = params.versionId ?? activeVersion?.id;
                if (!activeProject || !targetVersionId) return null;
                try {
                  const res = await apiClient.runPlayground({
                    projectId: activeProject.id,
                    versionId: targetVersionId,
                    runner: ws.selectedRunner,
                    model: ws.selectedModel,
                    mode: ws.selectedMode,
                    message: params.message,
                    scenarioId: params.scenarioId,
                    turns: params.turns,
                    costCap: params.costCap,
                    confirmProvider: true,
                  });
                  setLatestPlaygroundRun(res);
                  dispatch({ type: "SELECT_RUN", runId: res.runId });
                  showToast(
                    res.status === "passed" ? "pass" : "warn",
                    `실행 완료 (${res.runId.slice(0, 8)} · ${res.status} · $${res.costUsd.toFixed(4)}).`,
                  );
                  return res;
                } catch (err) {
                  handleApiError(err, "프롬프트 테스트 실행 실패");
                  return null;
                }
              }}
              onInspectRun={async (runId) => {
                dispatch({ type: "SELECT_RUN", runId });
                dispatch({ type: "SET_INSPECTOR_TAB", tab: "context" });
              }}
              onEstimateExperiment={async ({ aVersionId, bVersionId, runsPerCase }) => {
                if (!activeProject) return null;
                try {
                  return await apiClient.estimateExperiment({
                    projectId: activeProject.id,
                    aVersionId,
                    bVersionId,
                    caseIds: cases.map((c) => c.id),
                    runsPerCase,
                    environment: {
                      runner: ws.selectedRunner,
                      model: ws.selectedModel,
                      mode: ws.selectedMode,
                      effort: ws.selectedEffort,
                    },
                  });
                } catch (err) {
                  handleApiError(err, "Cost estimation failed");
                  return null;
                }
              }}
              onCreateExperiment={async (params) => {
                if (!activeProject) return;
                try {
                  const created = await apiClient.createExperiment({
                    projectId: activeProject.id,
                    runner: ws.selectedRunner,
                    model: ws.selectedModel,
                    mode: ws.selectedMode,
                    environment: {
                      runner: ws.selectedRunner,
                      model: ws.selectedModel,
                      mode: ws.selectedMode,
                      effort: ws.selectedEffort,
                    },
                    ...params,
                  });
                  dispatch({ type: "UPSERT_EXPERIMENT", experiment: created });
                  showToast(
                    "pass",
                    `Created experiment '${created.name}' (${created.status}). Click Start to run.`,
                  );
                } catch (err) {
                  handleApiError(err, "Create experiment failed");
                }
              }}
              onStartExperiment={async (expId) => {
                try {
                  await apiClient.startExperiment(expId);
                  await refreshProjectExperiments();
                  showToast("pass", `Started experiment ${expId.slice(0, 8)}.`);
                } catch (err) {
                  handleApiError(err, "Start experiment failed");
                }
              }}
              onResumeExperiment={async (expId, newCostCap) => {
                try {
                  await apiClient.resumeExperiment(expId, newCostCap);
                  await refreshProjectExperiments();
                  showToast(
                    "pass",
                    `Resumed experiment ${expId.slice(0, 8)} with cost cap $${newCostCap.toFixed(2)}.`,
                  );
                } catch (err) {
                  handleApiError(err, "Resume experiment failed");
                }
              }}
              onCancelExperiment={async (expId) => {
                try {
                  await apiClient.cancelExperiment(expId);
                  await refreshProjectExperiments();
                  showToast(
                    "warn",
                    `Cancelled experiment ${expId.slice(0, 8)}.`,
                  );
                } catch (err) {
                  handleApiError(err, "Cancel experiment failed");
                }
              }}
            />
          )}

          {ws.nav === "timeline" && (
            <SyncedDiffTimelineView
              client={apiClient}
              projectId={activeProject?.id ?? null}
              activeVersionId={ws.activeVersionId}
              activeFilePath={ws.activeFilePath}
              onSweepVersionsCreated={() => {
                if (activeProject) {
                  void refreshProjectVersions(activeProject.id);
                }
              }}
              projectDataClass={activeProject?.dataClass ?? "local-only"}
              effectiveDataClass={
                experimentDetail?.effectiveClass ??
                activeVersion?.effectiveDataClass ??
                activeProject?.dataClass ??
                "local-only"
              }
              activeExperimentId={ws.activeExperimentId}
              experimentDetail={experimentDetail}
              bundle={ws.syncedDiff}
              timeline={ws.activeTimeline}
              divergence={divergenceReport}
              activeRunDetail={activeRunDetail}
              activeRunId={ws.activeRunId}
              loading={diffLoading}
              error={diffError}
              selectedChangeUnitSeq={ws.selectedChangeUnitSeq}
              selectedStep={ws.selectedStep}
              onSelectChangeUnit={(seq) =>
                dispatch({ type: "SELECT_CHANGE_UNIT", seq })
              }
              onSelectStep={(step) => dispatch({ type: "SELECT_STEP", step })}
              onSelectRun={(runId) => dispatch({ type: "SELECT_RUN", runId })}
              onOpenBlindVote={handleOpenBlindVote}
              onExportExperiment={async (format) => {
                if (!ws.activeExperimentId) return;
                try {
                  const target = format === "html" ? "share" : "local";
                  const { blob, filename } = await apiClient.exportExperiment(
                    ws.activeExperimentId,
                    format,
                    target,
                  );
                  triggerBlobDownload(blob, filename);
                  showToast(
                    "pass",
                    `Exported ${filename} via backend egress gate.`,
                  );
                } catch (err) {
                  handleApiError(err, `Export (${format.toUpperCase()}) failed`);
                }
              }}
              onQuickOptimizeFromExperiment={(_expId) => {
                dispatch({ type: "SET_NAV", nav: "editor" });
                showToast(
                  "info",
                  "에디터의 'AI로 개선안 생성 (v1 → v2)' 패널에서 이 실험을 근거로 개선안을 생성할 수 있습니다.",
                );
              }}
              onSaveFindingToPlaybook={(title, body, experimentId) => {
                if (!activeProject) return;
                void apiClient
                  .addPlaybookNote(activeProject.id, {
                    category: "insight",
                    title,
                    body,
                    experimentId,
                    versionId: activeVersion?.id,
                    tags: ["timeline", "comparison"],
                  })
                  .then(() => refreshPlaybook(activeProject.id))
                  .then(() => {
                    showToast(
                      "pass",
                      "비교/타임라인 발견 사항을 플레이북에 저장했습니다.",
                    );
                  })
                  .catch((err) => handleApiError(err, "플레이북 저장 실패"));
              }}
              onOpenPlaygroundCompare={() =>
                dispatch({ type: "SET_NAV", nav: "playground" })
              }
              onRetry={() => setDiffReloadToken((n) => n + 1)}
            />
          )}

          {ws.nav === "playbook" && (
            <PlaybookView
              client={apiClient}
              project={activeProject}
              activeVersion={activeVersion}
              activeFilePath={ws.activeFilePath}
              activeExperimentId={ws.activeExperimentId}
              activeRunId={ws.activeRunId}
              playbook={playbook}
              loading={playbookLoading}
              explorerOpen={ws.explorerOpen}
              onToggleExplorer={() => dispatch({ type: "TOGGLE_EXPLORER" })}
              onRefresh={async () => {
                if (activeProject) await refreshPlaybook(activeProject.id);
              }}
              onAddNote={async (input) => {
                if (!activeProject) return;
                try {
                  await apiClient.addPlaybookNote(activeProject.id, input);
                  await refreshPlaybook(activeProject.id);
                  showToast("pass", `플레이북에 '${input.title}' 노트를 추가했습니다.`);
                } catch (err) {
                  handleApiError(err, "플레이북 노트 추가 실패");
                }
              }}
              onOpenVersion={(versionId) => {
                dispatch({ type: "SELECT_VERSION", versionId });
                dispatch({ type: "SET_NAV", nav: "editor" });
              }}
              onOpenExperiment={(experimentId) => {
                dispatch({ type: "SELECT_EXPERIMENT", experimentId });
                dispatch({ type: "SET_NAV", nav: "timeline" });
              }}
              onOpenCreateProject={() => {
                setCreateProjectError(null);
                setCreateProjectOpen(true);
              }}
              onLoadSampleProject={handleLoadSampleProject}
            />
          )}

          {ws.nav === "plugin_panel" && activePluginForPanel && (
            <PluginWorkbenchPanel
              plugin={activePluginForPanel}
              project={activeProject}
              activeVersion={activeVersion}
              activeFilePath={ws.activeFilePath}
              experiments={ws.experiments}
              activeExperimentId={ws.activeExperimentId}
              activeThemeId={ws.activeThemeId}
              onApplyTheme={(themeId) => void handleSelectTheme(themeId)}
              onInvokePlugin={async (installId, method, params) => {
                try {
                  const out = await apiClient.invokePlugin(installId, {
                    method: method as PluginInvokeMethod,
                    dataClass: activeProject?.dataClass ?? "local-only",
                    projectId: activeProject?.id,
                    params,
                  });
                  if (method !== "theme/getTokens") {
                    showToast("pass", `플러그인 ${method} 실행 완료.`);
                  }
                  return out;
                } catch (err) {
                  handleApiError(err, `플러그인 실행 (${method}) 실패`);
                  return null;
                }
              }}
              onImportGuidePack={async (installId) => {
                try {
                  const res = await apiClient.importGuidePack(installId);
                  const refreshed = await apiClient.listGuides({ limit: 100 });
                  setGuides(refreshed.items);
                  if (activeProject) void refreshPlaybook(activeProject.id);
                  showToast(
                    "pass",
                    `가이드 팩에서 ${res.importedCount}개 가이드를 가져왔습니다.`,
                  );
                } catch (err) {
                  handleApiError(err, "가이드 팩 가져오기 실패");
                }
              }}
              onTogglePluginStatus={async (installId, action) => {
                try {
                  if (action === "disable") {
                    await apiClient.disablePlugin(installId);
                  } else {
                    await apiClient.reenablePlugin(installId);
                  }
                  const list = await apiClient.listPlugins({ limit: 100 });
                  setInstalledPlugins(list.items);
                  await refreshThemes();
                  if (action === "disable") {
                    dispatch({ type: "SET_NAV", nav: "plugins" });
                  }
                  showToast(
                    "info",
                    action === "disable"
                      ? "플러그인을 비활성화했습니다."
                      : "플러그인을 활성화했습니다.",
                  );
                } catch (err) {
                  handleApiError(err, `플러그인 상태 변경 (${action}) 실패`);
                }
              }}
              onApplyCandidateFix={async (fix, originId) => {
                await handleAcceptInspectorFix(fix, "fix", originId);
                dispatch({ type: "SET_NAV", nav: "editor" });
              }}
              onApplyFormattedContent={async (filePath, formattedText, label) => {
                if (!activeProject || !activeVersion) return;
                const nextFiles = (activeVersion.files ?? []).map((f) =>
                  f.path === filePath
                    ? { path: f.path, content: formattedText }
                    : { path: f.path, content: f.content ?? "" },
                );
                if (!nextFiles.some((f) => f.path === filePath)) {
                  nextFiles.push({ path: filePath, content: formattedText });
                }
                await executeSaveChildVersion({
                  label,
                  files: nextFiles,
                  originKind: "fix",
                  originId: activePluginForPanel.installId,
                });
                dispatch({ type: "SET_NAV", nav: "editor" });
              }}
              onInsertSnippetText={async (snippetTitle, snippetBody) => {
                if (!activeProject || !activeVersion) return;
                const currentText =
                  activeVersion.files?.find((f) => f.path === ws.activeFilePath)
                    ?.content ?? "";
                const merged = currentText.trimEnd() + "\n\n" + snippetBody.trim() + "\n";
                const nextFiles = (activeVersion.files ?? []).map((f) =>
                  f.path === ws.activeFilePath
                    ? { path: f.path, content: merged }
                    : { path: f.path, content: f.content ?? "" },
                );
                if (!nextFiles.some((f) => f.path === ws.activeFilePath)) {
                  nextFiles.push({ path: ws.activeFilePath, content: merged });
                }
                await executeSaveChildVersion({
                  label: `snippet: ${snippetTitle.slice(0, 28)}`,
                  files: nextFiles,
                  originKind: "edit",
                  originId: activePluginForPanel.installId,
                });
                dispatch({ type: "SET_NAV", nav: "editor" });
              }}
              onJumpToLine={(file, line) => {
                dispatch({ type: "JUMP_TO_PROMPT_REF", file, line });
                dispatch({ type: "SET_NAV", nav: "editor" });
              }}
              onOpenPluginManager={() =>
                dispatch({ type: "SET_NAV", nav: "plugins" })
              }
            />
          )}

          {ws.nav === "plugins" && (
            <PluginsGuardView
              installed={installedPlugins}
              catalog={catalogPlugins}
              experiments={ws.experiments}
              projectDataClass={activeProject?.dataClass ?? "local-only"}
              scanReport={scanReport}
              ruleEvidence={ruleEvidence}
              initialCategory={pluginsInitialCategory}
              activeThemeId={ws.activeThemeId}
              onApplyThemePlugin={(installId) =>
                void handleSelectTheme(`plugin:${installId}`)
              }
              onScanCatalogPlugin={async (pluginId) => {
                try {
                  const rep = await apiClient.scanCatalogPlugin(pluginId);
                  setScanReport(rep);
                  showToast(
                    rep.verdict === "block"
                      ? "fail"
                      : rep.verdict === "warn"
                        ? "warn"
                        : "pass",
                    `카탈로그 플러그인 스캔 완료: ${rep.verdict} (${rep.findings.length}건). 아래 보안 체크리스트 확인 후 설치하세요.`,
                  );
                } catch (err) {
                  handleApiError(err, "카탈로그 플러그인 스캔 실패");
                }
              }}
              onOpenPluginPanel={(installId) =>
                dispatch({ type: "OPEN_PLUGIN_PANEL", installId })
              }
              onScanSource={async (src) => {
                try {
                  const rep = await apiClient.scanPlugin(src);
                  setScanReport(rep);
                  showToast(
                    rep.verdict === "block"
                      ? "fail"
                      : rep.verdict === "warn"
                        ? "warn"
                        : "pass",
                    `Static Install Guard scan finished: ${rep.verdict} (${rep.findings.length} finding(s)).`,
                  );
                } catch (err) {
                  handleApiError(err, "Plugin static scan failed");
                }
              }}
              onApproveInstall={async ({ treeSha256, trustTier }) => {
                try {
                  const res = await apiClient.installPlugin({
                    treeSha256,
                    approvedChecklist: true,
                    trustTier,
                  });
                  const list = await apiClient.listPlugins({ limit: 100 });
                  setInstalledPlugins(list.items);
                  await refreshThemes();
                  showToast(
                    "pass",
                    `Installed ${res.plugin.name} locked to tree_sha256 ${treeSha256.slice(0, 12)}.`,
                  );
                } catch (err) {
                  handleApiError(err, "Plugin install failed");
                }
              }}
              onTransitionPlugin={async (installId, action) => {
                try {
                  if (action === "disable") {
                    await apiClient.disablePlugin(installId);
                  } else if (action === "reenable") {
                    await apiClient.reenablePlugin(installId);
                  } else {
                    await apiClient.revokePlugin(installId);
                  }
                  const list = await apiClient.listPlugins({ limit: 100 });
                  setInstalledPlugins(list.items);
                  await refreshThemes();
                  showToast(
                    "info",
                    `Appended plugin_event(${action}) for ${installId.slice(0, 10)}.`,
                  );
                } catch (err) {
                  handleApiError(err, `Plugin ${action} failed`);
                }
              }}
              onInvokePlugin={async (
                installId: string,
                method: PluginInvokeMethod,
                params: unknown,
              ) => {
                try {
                  const out = await apiClient.invokePlugin(installId, {
                    method: method as PluginInvokeMethod,
                    dataClass: activeProject?.dataClass ?? "local-only",
                    projectId: activeProject?.id,
                    params,
                  });
                  showToast("pass", `Plugin ${method} returned successfully.`);
                  return out;
                } catch (err) {
                  handleApiError(err, `Plugin invoke (${method}) failed`);
                  return null;
                }
              }}
              onLookupRuleEvidence={async (pluginId, ruleId, ref) => {
                try {
                  const ev = await apiClient.getRuleEvidence(
                    pluginId,
                    ruleId,
                    ref,
                  );
                  setRuleEvidence(ev);
                } catch (err) {
                  handleApiError(err, "Rule evidence query failed");
                }
              }}
              onLinkRuleEvidence={async (input) => {
                try {
                  const res = await apiClient.postRuleEvidence(input);
                  if ("summary" in res) {
                    setRuleEvidence(res.summary);
                  } else {
                    const ev = await apiClient.getRuleEvidence(
                      input.pluginId,
                      input.ruleId,
                      input.pluginVersionRef,
                    );
                    setRuleEvidence(ev);
                  }
                  showToast(
                    "pass",
                    `Linked experiment ${input.experimentId.slice(0, 8)} to rule ${input.ruleId}.`,
                  );
                } catch (err) {
                  handleApiError(err, "Link rule evidence failed");
                }
              }}
            />
          )}

          {ws.nav === "publish" && (
            <PublishView
              project={activeProject}
              activeVersion={activeVersion}
              experiments={ws.experiments}
              releases={releases}
              onPackageLocal={async (input) => {
                if (!activeProject || !activeVersion) return null;
                try {
                  const res = await apiClient.packageRelease({
                    projectId: activeProject.id,
                    versionId: activeVersion.id,
                    ...input,
                  });
                  const rels = await apiClient.listReleases(activeProject.id, {
                    limit: 100,
                  });
                  setReleases(rels.items);
                  showToast(
                    "pass",
                    `Built ${res.report.targetFormat} bundle at ${res.report.outDir}.`,
                  );
                  return { report: res.report, release: res.release };
                } catch (err) {
                  handleApiError(err, "Local package build failed");
                  return null;
                }
              }}
              onPublishGitHub={async (input) => {
                if (!activeProject || !activeVersion) return null;
                try {
                  const res = await apiClient.publishGitHub({
                    projectId: activeProject.id,
                    versionId: activeVersion.id,
                    ...input,
                  });
                  const rels = await apiClient.listReleases(activeProject.id, {
                    limit: 100,
                  });
                  setReleases(rels.items);
                  showToast(
                    "pass",
                    `Published shareable GitHub ${input.mode} to ${input.ownerRepo}.`,
                  );
                  return res.release;
                } catch (err) {
                  handleApiError(err, "GitHub publish failed");
                  return null;
                }
              }}
              onCheckLiveClient={async (client, targetDir) => {
                try {
                  const status = await apiClient.checkLiveClient(
                    client,
                    targetDir,
                  );
                  return status;
                } catch (err) {
                  handleApiError(err, "Live client read-only check failed");
                  return null;
                }
              }}
              onPlanLiveClient={async (input) => {
                try {
                  return await apiClient.planLiveClient(input);
                } catch (err) {
                  handleApiError(err, "Live client plan preview failed");
                  return null;
                }
              }}
              onInstallLiveClient={async (input) => {
                if (!activeProject) return null;
                try {
                  const res = await apiClient.installLiveClient(input);
                  const rels = await apiClient.listReleases(activeProject.id, {
                    limit: 100,
                  });
                  setReleases(rels.items);
                  showToast(
                    res.smokeTest.status === "passed" ? "pass" : "warn",
                    `Live client install (${input.client}) recorded: ${res.smokeTest.status}.`,
                  );
                  return res.smokeTest;
                } catch (err) {
                  handleApiError(err, "Live client install failed");
                  return null;
                }
              }}
            />
          )}

          {ws.nav === "tutorials" && (
            <TutorialsView
              client={apiClient}
              workshops={workshops}
              projectDataClass={activeProject?.dataClass ?? "local-only"}
              activeExperimentId={ws.activeExperimentId}
              onNavigateZone={(nav) => dispatch({ type: "SET_NAV", nav })}
              onImportWorkshop={async (input) => {
                try {
                  const w = await apiClient.importTutorial(input);
                  setWorkshops((prev) => [
                    w,
                    ...prev.filter((x) => x.workshopId !== w.workshopId),
                  ]);
                  showToast("pass", `Imported workshop '${w.name}'.`);
                  return w;
                } catch (err) {
                  handleApiError(err, "Tutorial workshop import failed");
                  return null;
                }
              }}
              onCheckStep={async (
                workshopId,
                stepId,
                content,
                approveAllowedTools,
              ) => {
                try {
                  const res = await apiClient.checkTutorialStep(
                    workshopId,
                    stepId,
                    {
                      projectId: activeProject?.id,
                      content,
                      environment: {
                        runner: ws.selectedRunner,
                        model: ws.selectedModel,
                        mode: ws.selectedMode,
                      },
                      approveAllowedTools,
                      includeAnswerDiff: true,
                    },
                  );
                  const refreshed = await apiClient.listTutorials({ limit: 100 });
                  setWorkshops(refreshed.items);
                  showToast(
                    res.result.passed ? "pass" : "warn",
                    `Tutorial step ${stepId}: ${res.result.status}.`,
                  );
                  return res.result;
                } catch (err) {
                  handleApiError(err, "Tutorial step check failed");
                  return null;
                }
              }}
              onExportExperimentStep={async (experimentId, title) => {
                try {
                  await apiClient.exportTutorialStep({ experimentId, title });
                  showToast(
                    "pass",
                    `Exported shareable experiment into tutorial step '${title}'.`,
                  );
                } catch (err) {
                  handleApiError(err, "Export tutorial step failed");
                }
              }}
            />
          )}

          {ws.nav === "settings" && (
            <SettingsSecurityView
              client={apiClient}
              activeProjectId={activeProject?.id ?? null}
              activeProjectDataClass={activeProject?.dataClass ?? "local-only"}
              activeExperimentId={ws.activeExperimentId}
              theme={ws.theme}
              themes={ws.themes}
              activeThemeId={ws.activeThemeId}
              themeWarnings={ws.themeWarnings}
              mascotPreference={mascotPreference}
              onChangeMascotPreference={handleChangeMascotPreference}
              initialTab={settingsInitialTab}
              secretsStatus={secretsStatus}
              runners={runners}
              environments={environments}
              doctorChecks={doctorChecks}
              auditLog={auditLog}
              backupConfig={backupConfig}
              syncConfig={syncConfig}
              onSetTheme={(theme) => dispatch({ type: "SET_THEME", theme })}
              onSelectTheme={(themeId) => void handleSelectTheme(themeId)}
              onOpenThemePlugins={() => {
                setPluginsInitialCategory("Appearance");
                dispatch({ type: "SET_NAV", nav: "plugins" });
              }}
              onSaveSecret={async (provider, value) => {
                try {
                  await apiClient.setSecret(provider, value);
                  const res = await apiClient.getSecretsStatus();
                  setSecretsStatus(res.providers);
                  dispatch({
                    type: "SET_SECRETS_STATUS",
                    secretsStatus: res.providers,
                  });
                  await refreshAgentProviders();
                  showToast(
                    "pass",
                    `Stored ${provider} in non-synced OS Keychain (N-08).`,
                  );
                } catch (err) {
                  handleApiError(err, `Store secret (${provider}) failed`);
                }
              }}
              onDeleteSecret={async (provider) => {
                try {
                  await apiClient.deleteSecret(provider);
                  const res = await apiClient.getSecretsStatus();
                  setSecretsStatus(res.providers);
                  dispatch({
                    type: "SET_SECRETS_STATUS",
                    secretsStatus: res.providers,
                  });
                  await refreshAgentProviders();
                  showToast(
                    "info",
                    `Removed ${provider} from OS Keychain.`,
                  );
                } catch (err) {
                  handleApiError(err, `Remove secret (${provider}) failed`);
                }
              }}
              onRefreshDoctor={async () => {
                try {
                  const health = await apiClient.getHealth();
                  dispatch({
                    type: "SET_CAPABILITIES",
                    capabilities: health.capabilities,
                  });
                  setDoctorChecks(health.doctorChecks);
                  showToast("info", "Doctor checks refreshed.");
                } catch (err) {
                  handleApiError(err, "Doctor check refresh failed");
                }
              }}
              onSaveBackupConfig={async (cfg) => {
                try {
                  const saved = await apiClient.putBackupConfig(cfg);
                  setBackupConfig(saved);
                  showToast("pass", "Saved non-secret backup configuration.");
                  return saved;
                } catch (err) {
                  handleApiError(err, "Save backup config failed");
                  return null;
                }
              }}
              onRunBackup={async (input) => {
                try {
                  const res = await apiClient.runBackup(input);
                  showToast(
                    "pass",
                    `Encrypted backup ${res.summary.backupId.slice(0, 8)} completed.`,
                  );
                  return res;
                } catch (err) {
                  handleApiError(err, "Encrypted backup failed");
                  return null;
                }
              }}
              onVerifyBackup={async (archivePath) => {
                try {
                  const res = await apiClient.verifyBackup({ archivePath });
                  showToast(
                    res.verified ? "pass" : "fail",
                    `Backup restore verification: ${res.verified ? "VERIFIED" : "FAILED"}.`,
                  );
                  return res.report;
                } catch (err) {
                  handleApiError(err, "Backup restore verify failed");
                  return null;
                }
              }}
              onImportRecoveryCode={async (code) => {
                try {
                  const res = await apiClient.importRecoveryCode(code);
                  showToast(
                    "pass",
                    "Imported age recovery code into OS Keychain.",
                  );
                  return { recipientPublicKey: res.recipientPublicKey };
                } catch (err) {
                  handleApiError(err, "Import recovery code failed");
                  return null;
                }
              }}
              onRestoreBackup={async (input) => {
                try {
                  const res = await apiClient.restoreBackup(input);
                  showToast(
                    "pass",
                    `Restored backup to ${res.result.targetDataDir}.`,
                  );
                  return res.result;
                } catch (err) {
                  handleApiError(err, "Backup restore failed");
                  return null;
                }
              }}
              onSaveSyncConfig={async (cfg) => {
                try {
                  const saved = await apiClient.putSyncConfig(cfg);
                  setSyncConfig(saved);
                  showToast("pass", "Saved S3 sync configuration.");
                  return saved;
                } catch (err) {
                  handleApiError(err, "Save sync config failed");
                  return null;
                }
              }}
              onRunCloudSync={async (input) => {
                try {
                  const res = await apiClient.runCloudSync(input);
                  showToast(
                    "pass",
                    `Cloud sync completed (${res.report.tablesChecked} RLS tables verified).`,
                  );
                  return res.report;
                } catch (err) {
                  handleApiError(err, "Cloud RLS sync failed");
                  return null;
                }
              }}
              onRefreshAudit={async (filter: AuditFilterInput) => {
                try {
                  const res = await apiClient.listAudit({
                    ...filter,
                    limit: 100,
                  });
                  setAuditLog(res.items);
                  const maxSeq = res.items.reduce(
                    (m, row) => Math.max(m, row.seq),
                    res.items.length,
                  );
                  dispatch({ type: "SET_AUDIT_COUNT", count: maxSeq });
                } catch (err) {
                  handleApiError(err, "Audit log query failed");
                }
              }}
              onEmergencyStop={handleEmergencyStop}
            />
          )}
        </main>

        {ws.inspectorOpen && (
          <RightInspector
            activeTab={ws.inspectorTab}
            projectDataClass={activeProject?.dataClass ?? "local-only"}
            hasActiveProject={activeProject !== null}
            hasActiveVersion={activeVersion !== null}
            activeExperimentId={ws.activeExperimentId}
            experiments={ws.experiments}
            contextLedger={ws.activeContextLedger}
            activeRunDetail={activeRunDetail}
            selectedStep={ws.selectedStep}
            guides={guides}
            composedGuides={composedGuides}
            reviews={reviews}
            lenses={lenses}
            analyses={analyses}
            claims={claims}
            installedPlugins={installedPlugins}
            ruleEvidence={ruleEvidence}
            uiCards={ws.uiCards}
            selectedModel={ws.selectedModel}
            selectedEffort={ws.selectedEffort}
            offlineMode={effectiveOfflineMode}
            onSelectTab={(tab) => dispatch({ type: "SET_INSPECTOR_TAB", tab })}
            onJumpToPromptRef={(ref) => {
              const parsed = parsePromptRef(ref);
              dispatch({
                type: "JUMP_TO_PROMPT_REF",
                file: parsed.file,
                line: parsed.line,
              });
              showToast(
                "info",
                `Jumped to ${parsed.file ?? ws.activeFilePath}${
                  parsed.line ? ` line ${parsed.line}` : ""
                }.`,
              );
            }}
            onAcceptCandidateFix={handleAcceptInspectorFix}
            onRegisterGuide={async (input) => {
              try {
                const entry = await apiClient.registerGuide(input);
                setGuides((prev) => [entry, ...prev]);
                showToast("pass", `Registered guide entry (${entry.layer}).`);
              } catch (err) {
                handleApiError(err, "Register guide failed");
              }
            }}
            onImportGuidePack={async (installId) => {
              try {
                const res = await apiClient.importGuidePack(installId);
                const list = await apiClient.listGuides({ limit: 100 });
                setGuides(list.items);
                showToast(
                  "pass",
                  `Imported ${res.importedCount} guide entry(ies) from guidePack plugin.`,
                );
              } catch (err) {
                handleApiError(err, "Guide pack import failed");
              }
            }}
            onComposeGuides={async (targetModel) => {
              try {
                const res = await apiClient.composeGuides(targetModel);
                setComposedGuides(res);
                showToast(
                  "info",
                  `Composed ${res.entries.length} guide entries for ${targetModel}.`,
                );
              } catch (err) {
                handleApiError(err, "Compose guides failed");
              }
            }}
            onRunReview={async (input) => {
              if (!activeProject || !activeVersion) return;
              try {
                const rev = await apiClient.runReview({
                  projectId: activeProject.id,
                  versionId: activeVersion.id,
                  ...input,
                });
                setReviews((prev) => [
                  rev,
                  ...prev.filter((r) => r.id !== rev.id),
                ]);
                showToast(
                  "pass",
                  `Isolated review completed (${rev.findings.length} finding(s)${
                    rev.cached ? ", cache hit" : ""
                  }).`,
                );
              } catch (err) {
                handleApiError(err, "Isolated review failed");
              }
            }}
            onRegisterLens={async (def) => {
              try {
                await apiClient.registerLens(def);
                const list = await apiClient.listLenses({ limit: 100 });
                setLenses(list.items);
                showToast("pass", `Registered lens ${def.name}@${def.version}.`);
              } catch (err) {
                handleApiError(err, "Register lens failed");
              }
            }}
            onRunAnalysis={async (input) => {
              if (!ws.activeExperimentId || !activeProject) return;
              try {
                const ana = await apiClient.runAnalysis(
                  ws.activeExperimentId,
                  input,
                );
                setAnalyses((prev) => [
                  ana,
                  ...prev.filter((a) => a.id !== ana.id),
                ]);
                const claimsRes = await apiClient.listClaims(activeProject.id, {
                  limit: 100,
                });
                setClaims(claimsRes.items);
                showToast(
                  "pass",
                  `Analysis (${ana.lensId}) extracted ${ana.claims.length} claim(s).`,
                );
              } catch (err) {
                handleApiError(err, "Lens analysis failed");
              }
            }}
            onLinkClaimExperiment={async (
              claimId,
              followupExperimentId,
              expectedWinner,
            ) => {
              if (!activeProject) return;
              try {
                const ev = await apiClient.linkClaimExperiment(claimId, {
                  followupExperimentId,
                  rule: { expectedWinner },
                });
                const claimsRes = await apiClient.listClaims(activeProject.id, {
                  limit: 100,
                });
                setClaims(claimsRes.items);
                showToast(
                  "pass",
                  `Claim transitioned to '${ev.status}' via follow-up experiment.`,
                );
              } catch (err) {
                handleApiError(err, "Link claim experiment failed");
              }
            }}
            onLookupRuleEvidence={async (pluginId, ruleId) => {
              try {
                const ev = await apiClient.getRuleEvidence(pluginId, ruleId);
                setRuleEvidence(ev);
              } catch (err) {
                handleApiError(err, "Rule evidence lookup failed");
              }
            }}
            onLinkRuleEvidence={async (input) => {
              try {
                const res = await apiClient.postRuleEvidence(input);
                if ("summary" in res) {
                  setRuleEvidence(res.summary);
                } else {
                  const ev = await apiClient.getRuleEvidence(
                    input.pluginId,
                    input.ruleId,
                    input.pluginVersionRef,
                  );
                  setRuleEvidence(ev);
                }
                showToast("pass", `Linked rule evidence for ${input.ruleId}.`);
              } catch (err) {
                handleApiError(err, "Link rule evidence failed");
              }
            }}
          />
        )}

        {((ws.explorerOpen && explorerSupported) || ws.inspectorOpen) && (
          <button
            type="button"
            className="workbench-drawer-scrim"
            aria-label="열린 패널 닫기"
            onClick={() => {
              if (ws.explorerOpen && explorerSupported) {
                dispatch({ type: "TOGGLE_EXPLORER" });
              }
              if (ws.inspectorOpen) {
                dispatch({ type: "TOGGLE_INSPECTOR" });
              }
            }}
          />
        )}
      </div>

      {/* Zone 4: Bottom Telemetry Strip (26px) */}
      <BottomTelemetryStrip
        wsState={ws.wsState}
        lastSeq={ws.lastSeq}
        activeRun={ws.activeRun}
        pluginProgress={ws.pluginProgress}
        auditCount={ws.auditCount}
        emergencyStopActive={ws.emergencyStopActive}
        onEmergencyStop={handleEmergencyStop}
        onOpenAudit={() => {
          setSettingsInitialTab("security");
          dispatch({ type: "SET_NAV", nav: "settings" });
        }}
      />

      {/* Command Palette (⌘K — Live History Search + INF-13 Layout Presets) */}
      <CommandPalette
        open={ws.commandPaletteOpen}
        historyItems={historyItems}
        onClose={() => dispatch({ type: "SET_COMMAND_PALETTE", open: false })}
        onNavigate={(nav) => dispatch({ type: "SET_NAV", nav })}
        onApplyLayoutPreset={(preset) =>
          dispatch({ type: "APPLY_LAYOUT_PRESET", preset })
        }
        onOpenHistoryHit={handleOpenHistoryHit}
        onToggleRail={() => dispatch({ type: "TOGGLE_RAIL" })}
        onToggleExplorer={() => dispatch({ type: "TOGGLE_EXPLORER" })}
        onToggleInspector={() => dispatch({ type: "TOGGLE_INSPECTOR" })}
        onCycleTheme={() => dispatch({ type: "CYCLE_THEME" })}
        onOpenBlindVote={handleOpenBlindVote}
        onEmergencyStop={handleEmergencyStop}
      />

      {/* Server-Masked Blind Pairwise Vote Modal (F-13) */}
      <BlindVoteModal
        open={ws.blindVoteOpen}
        pair={blindPair}
        loading={blindLoading}
        submitting={blindSubmitting}
        emptyMessage={blindEmptyMessage}
        error={blindError}
        votesRecorded={blindVotesCount}
        onVote={handleSubmitBlindVote}
        onRetry={() => {
          if (ws.activeExperimentId) {
            void fetchNextBlindPair(ws.activeExperimentId);
          }
        }}
        onClose={() => dispatch({ type: "SET_BLIND_VOTE_OPEN", open: false })}
      />

      {/* New Project Modal */}
      <CreateProjectModal
        open={createProjectOpen}
        busy={createProjectBusy}
        error={createProjectError}
        onClose={() => setCreateProjectOpen(false)}
        onCreate={(input) => executeCreateProject(input)}
      />

      {/* Import Version Modal (F-01 / F-37) */}
      <ImportVersionModal
        open={importVersionOpen}
        projectName={activeProject?.name ?? ""}
        parentVersionId={activeVersion?.id ?? null}
        busy={importVersionBusy}
        error={importVersionError}
        lastDiagnostics={importDiagnostics}
        lastExcludedPaths={importExcludedPaths}
        onClose={() => setImportVersionOpen(false)}
        onImport={(input) => executeImportVersion(input)}
      />

      {/* AI Agent Connection Center Modal */}
      <AgentCenterModal
        open={ws.agentModalOpen}
        providers={agentProviders}
        agentConfig={agentConfig}
        selectedProviderId={ws.selectedRunner}
        selectedModel={ws.selectedModel}
        loading={agentProvidersLoading}
        onClose={() => dispatch({ type: "SET_AGENT_MODAL_OPEN", open: false })}
        onRefresh={refreshAgentProviders}
        onSaveConfig={async (cfg) => {
          const saved = await apiClient.saveAgentConfig(cfg);
          setAgentConfig(saved);
          await refreshAgentProviders();
          return saved;
        }}
        onTestConnection={async (req) => {
          const res = await apiClient.testAgentConnection(req);
          await refreshAgentProviders();
          return res;
        }}
        onCheckWorkspace={async (path, createIfMissing) =>
          apiClient.checkAgentWorkspace({ path, createIfMissing })
        }
        onSaveSecret={async (secretKeyName, secretValue) => {
          await apiClient.setSecret(secretKeyName, secretValue);
          const st = await apiClient.getSecretsStatus();
          setSecretsStatus(st.providers);
          dispatch({
            type: "SET_SECRETS_STATUS",
            secretsStatus: st.providers,
          });
          await refreshAgentProviders();
        }}
        onSelectActiveProvider={(providerId, model) => {
          const nextMode =
            providerId === "claudecode" ||
            providerId === "antigravity" ||
            providerId === "codex"
              ? ws.selectedMode
              : "controlled";
          dispatch({
            type: "SET_RUNNER",
            runner: providerId,
            model,
            mode: nextMode,
            effort: ws.selectedEffort,
          });
          showToast("pass", `활성 에이전트 변경: ${providerId} (${model})`);
        }}
      />

      {/* 409 D-10f / D-10b / 403 N-11 Explicit Security Consent Modal */}
      <ConfirmConsentModal
        prompt={pendingConsent}
        busy={consentBusy}
        onCancel={() => setPendingConsent(null)}
      />
    </div>
  );
};
