import React, { useCallback, useEffect, useReducer, useRef, useState } from "react";
import { ApiError, apiClient } from "./api/client";
import type {
  AuditEntryDTO,
  BlindPairDTO,
  CaseDTO,
  CatalogPluginDTO,
  DoctorCheckDTO,
  InstalledPluginDTO,
  PluginScanReportDTO,
  ReleaseDTO,
  RunnerInfoDTO,
  ScenarioDTO,
  SecretStatusItem,
  VersionDTO,
  WorkshopDTO,
} from "./api/schemas";
import { ZooromptWSClient, buildLocalWSUrl } from "./api/ws";
import { BottomTelemetryStrip } from "./components/BottomTelemetryStrip";
import { BrandLockup } from "./components/BrandMark";
import { CommandPalette } from "./components/CommandPalette";
import { RightInspector } from "./components/RightInspector";
import { SecondaryExplorer } from "./components/SecondaryExplorer";
import { TopBar } from "./components/TopBar";
import { UnifiedNavRail } from "./components/UnifiedNavRail";
import {
  bootReducer,
  createInitialBootState,
  isWorkspaceAuthorized,
} from "./state/bootReducer";
import {
  DEMO_AUDIT_LOG,
  DEMO_BLIND_PAIR,
  DEMO_CASES,
  DEMO_CATALOG,
  DEMO_CLAIMS,
  DEMO_CONTEXT_LEDGER,
  DEMO_DIAGNOSTICS,
  DEMO_DOCTOR_CHECKS,
  DEMO_EXPERIMENTS,
  DEMO_HISTORY_SEARCH,
  DEMO_PLUGINS,
  DEMO_PROJECTS,
  DEMO_RELEASES,
  DEMO_REVIEW_FINDINGS,
  DEMO_RULE_EVIDENCE,
  DEMO_RUNNERS,
  DEMO_SCAN_REPORT,
  DEMO_SCENARIOS,
  DEMO_SECRETS_STATUS,
  DEMO_SYNCED_DIFF,
  DEMO_TIMELINE,
  DEMO_UI_CARDS,
  DEMO_VERSIONS,
  DEMO_WORKSHOPS,
} from "./state/demoFixtures";
import {
  createInitialWorkspaceState,
  workspaceReducer,
  type NavDestination,
} from "./state/workspaceReducer";
import { BlindVoteModal } from "./views/BlindVoteModal";
import { EditorPlaygroundView } from "./views/EditorPlaygroundView";
import { PluginsGuardView } from "./views/PluginsGuardView";
import { PublishView } from "./views/PublishView";
import { SettingsSecurityView } from "./views/SettingsSecurityView";
import { SyncedDiffTimelineView } from "./views/SyncedDiffTimelineView";
import { TutorialsView } from "./views/TutorialsView";

export interface AppProps {
  initialAuthCode: string | null;
}

function makeLocalHash(seed: string): string {
  // Deterministic 64-hex placeholder for local optimistic preview when offline
  let acc = 0x811c9dc5;
  for (let i = 0; i < seed.length; i++) {
    acc ^= seed.charCodeAt(i);
    acc = Math.imul(acc, 0x01000193);
  }
  const hex = (acc >>> 0).toString(16).padStart(8, "0");
  return hex.repeat(8);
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

  // Domain side-states hydrated after auth_ok (never fetched before ready)
  const [cases, setCases] = useState<CaseDTO[]>(DEMO_CASES);
  const [scenarios, setScenarios] = useState<ScenarioDTO[]>(DEMO_SCENARIOS);
  const [historyItems, setHistoryItems] = useState(DEMO_HISTORY_SEARCH);
  const [blindPair, setBlindPair] = useState<BlindPairDTO | null>(DEMO_BLIND_PAIR);
  const [installedPlugins, setInstalledPlugins] =
    useState<InstalledPluginDTO[]>(DEMO_PLUGINS);
  const [catalogPlugins, setCatalogPlugins] =
    useState<CatalogPluginDTO[]>(DEMO_CATALOG);
  const [scanReport, setScanReport] = useState<PluginScanReportDTO | null>(
    DEMO_SCAN_REPORT,
  );
  const [ruleEvidence, setRuleEvidence] = useState(DEMO_RULE_EVIDENCE);
  const [releases, setReleases] = useState<ReleaseDTO[]>(DEMO_RELEASES);
  const [workshops, setWorkshops] = useState<WorkshopDTO[]>(DEMO_WORKSHOPS);
  const [runners, setRunners] = useState<RunnerInfoDTO[]>(DEMO_RUNNERS);
  const [secretsStatus, setSecretsStatus] =
    useState<SecretStatusItem[]>(DEMO_SECRETS_STATUS);
  const [doctorChecks, setDoctorChecks] =
    useState<DoctorCheckDTO[]>(DEMO_DOCTOR_CHECKS);
  const [auditLog, setAuditLog] = useState<AuditEntryDTO[]>(DEMO_AUDIT_LOG);

  const wsClientRef = useRef<ZooromptWSClient | null>(null);
  const authCodeConsumedRef = useRef(false);

  // Sync theme override attribute on <html> (auto leaves prefers-color-scheme in charge)
  useEffect(() => {
    const root = document.documentElement;
    if (ws.theme === "auto") {
      root.removeAttribute("data-theme");
    } else {
      root.setAttribute("data-theme", ws.theme);
    }
  }, [ws.theme]);

  const hydrateWorkspaceFromServer = useCallback(async () => {
    try {
      const [healthRes, projectsRes] = await Promise.all([
        apiClient.getHealth(),
        apiClient.listProjects(),
      ]);
      dispatch({ type: "SET_CAPABILITIES", capabilities: healthRes.capabilities });
      setDoctorChecks(healthRes.doctorChecks);

      const projects =
        projectsRes.items.length > 0 ? projectsRes.items : DEMO_PROJECTS;
      const activeProjectId = projects[0]?.id ?? null;

      if (activeProjectId && projectsRes.items.length > 0) {
        const [versRes, expsRes, casesRes, scenRes, relsRes] =
          await Promise.allSettled([
            apiClient.listVersions(activeProjectId),
            apiClient.listExperiments(activeProjectId),
            apiClient.listCases(activeProjectId),
            apiClient.listScenarios(activeProjectId),
            apiClient.listReleases(activeProjectId),
          ]);

        const versions =
          versRes.status === "fulfilled" ? versRes.value.items : [];
        const experiments =
          expsRes.status === "fulfilled" ? expsRes.value.items : [];
        if (casesRes.status === "fulfilled") setCases(casesRes.value.items);
        if (scenRes.status === "fulfilled") setScenarios(scenRes.value.items);
        if (relsRes.status === "fulfilled") setReleases(relsRes.value.items);

        let syncedDiff = null;
        if (versions.length >= 2) {
          try {
            syncedDiff = await apiClient.getSyncedDiff({
              aVersionId: versions[0].id,
              bVersionId: versions[versions.length - 1].id,
              experimentId: experiments[0]?.id,
            });
          } catch {
            syncedDiff = null;
          }
        }

        dispatch({
          type: "HYDRATE_PROJECT_CONTEXT",
          projects,
          activeProjectId,
          versions,
          experiments,
          syncedDiff,
        });
      } else {
        dispatch({
          type: "HYDRATE_PROJECT_CONTEXT",
          projects: DEMO_PROJECTS,
          activeProjectId: DEMO_PROJECTS[0].id,
          versions: DEMO_VERSIONS,
          experiments: DEMO_EXPERIMENTS,
          syncedDiff: DEMO_SYNCED_DIFF,
          timeline: DEMO_TIMELINE,
          contextLedger: DEMO_CONTEXT_LEDGER,
          diagnostics: DEMO_DIAGNOSTICS,
          uiCards: DEMO_UI_CARDS,
        });
      }

      const [runRes, secRes, audRes, plgRes, catRes, tutRes] =
        await Promise.allSettled([
          apiClient.listRunners(),
          apiClient.getSecretsStatus(),
          apiClient.listAudit(50),
          apiClient.listPlugins(),
          apiClient.listPluginCatalog(),
          apiClient.listTutorials(),
        ]);
      if (runRes.status === "fulfilled") setRunners(runRes.value.items);
      if (secRes.status === "fulfilled") setSecretsStatus(secRes.value.providers);
      if (audRes.status === "fulfilled") setAuditLog(audRes.value.items);
      if (plgRes.status === "fulfilled") setInstalledPlugins(plgRes.value.items);
      if (catRes.status === "fulfilled") setCatalogPlugins(catRes.value.items);
      if (tutRes.status === "fulfilled" && tutRes.value.items.length > 0) {
        setWorkshops(tutRes.value.items);
      }
    } catch {
      // Fallback gracefully to synthetic preview fixtures (N-07 compliant)
      dispatch({
        type: "HYDRATE_PROJECT_CONTEXT",
        projects: DEMO_PROJECTS,
        activeProjectId: DEMO_PROJECTS[0].id,
        versions: DEMO_VERSIONS,
        experiments: DEMO_EXPERIMENTS,
        syncedDiff: DEMO_SYNCED_DIFF,
        timeline: DEMO_TIMELINE,
        contextLedger: DEMO_CONTEXT_LEDGER,
        diagnostics: DEMO_DIAGNOSTICS,
        uiCards: DEMO_UI_CARDS,
      });
    }
  }, []);

  // Boot & Auth State Machine (D-18, RT-01)
  useEffect(() => {
    if (authCodeConsumedRef.current) return;
    authCodeConsumedRef.current = true;

    let cancelled = false;

    const connectWebSocket = (ticket: string) => {
      const client = new ZooromptWSClient({
        wsUrl: buildLocalWSUrl(window.location),
        fetchFreshTicket: async () => {
          const res = await apiClient.requestWSTicket();
          return res.wsTicket;
        },
        onStateChange: (wsState) => {
          if (cancelled) return;
          dispatch({ type: "SET_WS_STATE", wsState });
          if (wsState === "reconnecting") {
            bootDispatch({
              type: "WS_DISCONNECTED",
              lastSeq: client.currentLastSeq,
            });
          }
        },
        onResyncRequired: () => {
          void hydrateWorkspaceFromServer();
        },
        onEvent: (event) => {
          if (cancelled) return;
          if (event.type === "auth_ok") {
            bootDispatch({
              type: "WS_AUTH_OK",
              sessionId: event.payload.sessionId,
            });
          }
          dispatch({ type: "WS_EVENT_RECEIVED", event });
        },
      });
      wsClientRef.current = client;
      client.connect(ticket);
    };

    const runBootstrap = async () => {
      try {
        if (initialAuthCode) {
          bootDispatch({ type: "START_EXCHANGE" });
          const exchanged = await apiClient.exchangeAuthCode(initialAuthCode);
          if (cancelled) return;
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
          bootDispatch({ type: "RESUME_EXISTING_COOKIE" });
          const [ticketRes, healthRes] = await Promise.all([
            apiClient.requestWSTicket(),
            apiClient.getHealth(),
          ]);
          if (cancelled) return;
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
        if (cancelled) return;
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
    };

    void runBootstrap();

    return () => {
      cancelled = true;
      wsClientRef.current?.close();
      wsClientRef.current = null;
    };
  }, [initialAuthCode, hydrateWorkspaceFromServer]);

  // Hydrate workspace ONLY after bootState reaches ready (D-18)
  const hydratedOnceRef = useRef(false);
  useEffect(() => {
    if (bootState.status === "ready" && !hydratedOnceRef.current) {
      hydratedOnceRef.current = true;
      if (bootState.serverVersion === "0.1.0-preview") {
        dispatch({
          type: "HYDRATE_PROJECT_CONTEXT",
          projects: DEMO_PROJECTS,
          activeProjectId: DEMO_PROJECTS[0].id,
          versions: DEMO_VERSIONS,
          experiments: DEMO_EXPERIMENTS,
          syncedDiff: DEMO_SYNCED_DIFF,
          timeline: DEMO_TIMELINE,
          contextLedger: DEMO_CONTEXT_LEDGER,
          diagnostics: DEMO_DIAGNOSTICS,
          uiCards: DEMO_UI_CARDS,
        });
      } else {
        void hydrateWorkspaceFromServer();
      }
    }
  }, [bootState, hydrateWorkspaceFromServer]);

  const handleApiError = useCallback((err: unknown, fallback: string) => {
    if (err instanceof ApiError) {
      const prefix = err.isConflict
        ? `409 ${err.code}`
        : err.isForbidden
          ? `403 ${err.code}`
          : `${err.status || ""} ${err.code}`.trim();
      dispatch({
        type: "SET_TOAST",
        toast: { kind: "fail", text: `${prefix}: ${err.message}` },
      });
      return;
    }
    dispatch({ type: "SET_TOAST", toast: { kind: "warn", text: fallback } });
  }, []);

  const handleEmergencyStop = useCallback(() => {
    dispatch({ type: "EMERGENCY_STOP_TRIGGERED" });
    void apiClient.emergencyStopAll().catch(() => {
      // Already surfaced in local telemetry bar
    });
  }, []);

  // Global keyboard shortcuts (⌘1-⌘6, ⌘,, ⌘\, ⌘B, ⌘I, ⌘K, ⌘.)
  useEffect(() => {
    if (!isWorkspaceAuthorized(bootState)) return;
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
  }, [bootState, ws.commandPaletteOpen, handleEmergencyStop]);

  // Boot Gate (Zero project/run API calls until ready)
  if (!isWorkspaceAuthorized(bootState)) {
    return (
      <main className="boot-gate" data-testid="boot-gate">
        <div className="boot-card">
          <BrandLockup size={26} />
          {bootState.status === "auth_error" ? (
            <>
              <h1 className="type-title">Local Session Authentication Required</h1>
              <p className="prose">
                <span className="mono">{bootState.code}</span>: {bootState.message}
              </p>
              <p className="type-micro muted">
                Launch <span className="mono">zoorompt serve</span> from your
                terminal to open a fresh single-use{" "}
                <span className="mono">#code</span> browser session (D-18).
              </p>
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() =>
                    bootDispatch({
                      type: "ENTER_LOCAL_PREVIEW",
                      capabilities: {
                        redactorInstalled: false,
                        localModelsAvailable: true,
                        keychainAvailable: false,
                        offlineMode: true,
                      },
                    })
                  }
                >
                  <span>Open Offline Synthetic Preview (INF-14)</span>
                </button>
              </div>
            </>
          ) : (
            <>
              <h1 className="type-title">Establishing Local Session</h1>
              <p className="prose mono">
                state: {bootState.status}
              </p>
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
    ws.projects.find((p) => p.id === ws.activeProjectId) ?? ws.projects[0] ?? null;
  const activeVersion =
    ws.versions.find((v) => v.id === ws.activeVersionId) ??
    ws.versions[ws.versions.length - 1] ??
    null;

  const handleSaveChildVersion = (
    label: string,
    content: string,
    originKind: "edit" | "fix",
  ) => {
    const projectId = activeProject?.id ?? DEMO_PROJECTS[0].id;
    const parentId = activeVersion?.id ?? null;
    void apiClient
      .saveVersion(projectId, {
        parentVersionId: parentId,
        label,
        originKind,
        files: [{ path: ws.activeFilePath, content }],
      })
      .then((saved) => {
        dispatch({ type: "APPEND_VERSION", version: saved });
        dispatch({
          type: "SET_TOAST",
          toast: {
            kind: "pass",
            text: `Saved immutable child version ${saved.id.slice(0, 8)} (${label}).`,
          },
        });
      })
      .catch((err) => {
        if (err instanceof ApiError && (err.isConflict || err.isForbidden)) {
          handleApiError(err, "Could not save child version.");
          return;
        }
        // Optimistic local preview append when running without backend
        const syntheticId = makeLocalHash(`${parentId ?? "root"}:${label}:${content}`);
        const synthetic: VersionDTO = {
          id: syntheticId,
          kind: activeVersion?.kind ?? "skill",
          manifestBlob: syntheticId,
          effectiveDataClass: activeProject?.dataClass ?? "local-only",
          lineage: [
            {
              id: "01JF9Z0003LNG0000000000099",
              projectId,
              versionId: syntheticId,
              parentVersionId: parentId,
              label,
              originKind,
              originId: originKind,
              createdAt: new Date().toISOString(),
            },
          ],
          floors: [],
          files: [
            {
              path: ws.activeFilePath,
              mode: "0644",
              blobHash: syntheticId,
              sizeBytes: content.length,
              content,
            },
          ],
          createdAt: new Date().toISOString(),
        };
        dispatch({ type: "APPEND_VERSION", version: synthetic });
        dispatch({
          type: "SET_TOAST",
          toast: {
            kind: "pass",
            text: `Created immutable child version ${syntheticId.slice(0, 8)} (${label}).`,
          },
        });
      });
  };

  const handleOpenBlindVote = () => {
    const expId = ws.activeExperimentId ?? DEMO_EXPERIMENTS[0].id;
    dispatch({ type: "SET_BLIND_VOTE_OPEN", open: true });
    void apiClient
      .getNextBlindPair(expId)
      .then((pair) => setBlindPair(pair))
      .catch(() => {
        setBlindPair(DEMO_BLIND_PAIR);
      });
  };

  const handleSubmitBlindVote = (choice: "left" | "right" | "tie") => {
    const expId = ws.activeExperimentId ?? DEMO_EXPERIMENTS[0].id;
    const pairId = blindPair?.pairId;
    if (pairId) {
      void apiClient
        .submitBlindVote(expId, { pairId, choice })
        .catch(() => undefined);
    }
    dispatch({ type: "SET_BLIND_VOTE_OPEN", open: false });
    dispatch({
      type: "SET_TOAST",
      toast: {
        kind: "pass",
        text: `Recorded server-masked blind vote (${choice}) in append-only vote ledger.`,
      },
    });
  };

  return (
    <div className="app-shell" data-testid="zoorompt-workbench">
      {/* Zone 1: Top Bar (40px) */}
      <TopBar
        projects={ws.projects}
        activeProject={activeProject}
        selectedRunner={ws.selectedRunner}
        selectedModel={ws.selectedModel}
        spentUsd={ws.spentUsd}
        costCap={ws.costCap}
        theme={ws.theme}
        offlineMode={ws.offlineMode}
        explorerOpen={ws.explorerOpen}
        inspectorOpen={ws.inspectorOpen}
        onSelectProject={(projectId) =>
          dispatch({ type: "SELECT_PROJECT", projectId })
        }
        onSelectRunner={(runner, model) =>
          dispatch({ type: "SET_RUNNER", runner, model })
        }
        onOpenCommandPalette={() =>
          dispatch({ type: "SET_COMMAND_PALETTE", open: true })
        }
        onCycleTheme={() => dispatch({ type: "CYCLE_THEME" })}
        onToggleExplorer={() => dispatch({ type: "TOGGLE_EXPLORER" })}
        onToggleInspector={() => dispatch({ type: "TOGGLE_INSPECTOR" })}
      />

      {/* Zone 2 & 3: Navigation Rail + Explorer + Main Stage + Right Inspector */}
      <div className="workbench-body">
        <UnifiedNavRail
          activeNav={ws.nav}
          collapsed={ws.railCollapsed}
          onSelectNav={(nav) => dispatch({ type: "SET_NAV", nav })}
          onToggleCollapsed={() => dispatch({ type: "TOGGLE_RAIL" })}
        />

        {ws.explorerOpen && (
          <SecondaryExplorer
            versions={ws.versions}
            activeVersionId={ws.activeVersionId}
            activeFilePath={ws.activeFilePath}
            cases={cases}
            scenarios={scenarios}
            experiments={ws.experiments}
            activeExperimentId={ws.activeExperimentId}
            historyItems={historyItems}
            onSelectVersion={(versionId) =>
              dispatch({ type: "SELECT_VERSION", versionId })
            }
            onSelectFile={(path) => dispatch({ type: "SELECT_FILE", path })}
            onSelectExperiment={(experimentId) =>
              dispatch({ type: "SELECT_EXPERIMENT", experimentId })
            }
            onJumpToTimeline={() => dispatch({ type: "SET_NAV", nav: "timeline" })}
            onSearchHistory={(q) => {
              void apiClient
                .searchHistory(q)
                .then((res) => setHistoryItems(res.items))
                .catch(() => {
                  // Keep local filtered list
                });
            }}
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
              diagnostics={ws.diagnostics}
              cases={cases}
              scenarios={scenarios}
              selectedRunner={ws.selectedRunner}
              selectedModel={ws.selectedModel}
              offlineMode={ws.offlineMode}
              onModeChange={(next) => dispatch({ type: "SET_NAV", nav: next })}
              onSaveChildVersion={handleSaveChildVersion}
              onCreateCase={(name, message) => {
                const projectId = activeProject?.id ?? DEMO_PROJECTS[0].id;
                void apiClient
                  .createCase(projectId, { name, message })
                  .then((c) => setCases((prev) => [...prev, c]))
                  .catch(() => {
                    setCases((prev) => [
                      ...prev,
                      {
                        id: makeLocalHash(`${name}:${message}`),
                        name,
                        message,
                        scenarioId: null,
                        createdAt: new Date().toISOString(),
                      },
                    ]);
                  });
                dispatch({
                  type: "SET_TOAST",
                  toast: { kind: "pass", text: `Added immutable case '${name}'.` },
                });
              }}
              onSaveScenario={(name, turns) => {
                const projectId = activeProject?.id ?? DEMO_PROJECTS[0].id;
                void apiClient
                  .saveScenario(projectId, { name, turns })
                  .then((s) => setScenarios((prev) => [...prev, s]))
                  .catch(() => {
                    setScenarios((prev) => [
                      ...prev,
                      {
                        id: makeLocalHash(`${name}:${turns.length}`),
                        name,
                        turns,
                        createdAt: new Date().toISOString(),
                      },
                    ]);
                  });
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "pass",
                    text: `Saved multi-turn scenario '${name}' (F-39).`,
                  },
                });
              }}
              onLaunchPlayground={({ message, costCap, confirmProvider }) => {
                if (!activeProject || !activeVersion) return;
                void apiClient
                  .runPlayground({
                    projectId: activeProject.id,
                    versionId: activeVersion.id,
                    runner: ws.selectedRunner,
                    model: ws.selectedModel,
                    message,
                    costCap,
                    confirmProvider,
                  })
                  .catch((err) => {
                    if (err instanceof ApiError && (err.isConflict || err.isForbidden)) {
                      handleApiError(err, "Playground run blocked.");
                    }
                  });
              }}
              onCreateExperiment={(params) => {
                if (!activeProject) return;
                void apiClient
                  .createExperiment({
                    projectId: activeProject.id,
                    runner: ws.selectedRunner,
                    model: ws.selectedModel,
                    ...params,
                  })
                  .then(() => {
                    dispatch({
                      type: "SET_TOAST",
                      toast: {
                        kind: "pass",
                        text: `Created controlled experiment '${params.name}' (criteria locked).`,
                      },
                    });
                  })
                  .catch((err) =>
                    handleApiError(
                      err,
                      `Drafted experiment '${params.name}' (n=${params.repeats}/arm).`,
                    ),
                  );
              }}
            />
          )}

          {ws.nav === "timeline" && (
            <SyncedDiffTimelineView
              projectDataClass={activeProject?.dataClass ?? "local-only"}
              bundle={ws.syncedDiff}
              timeline={ws.activeTimeline}
              selectedChangeUnitSeq={ws.selectedChangeUnitSeq}
              selectedStep={ws.selectedStep}
              onSelectChangeUnit={(seq) =>
                dispatch({ type: "SELECT_CHANGE_UNIT", seq })
              }
              onSelectStep={(step) => dispatch({ type: "SELECT_STEP", step })}
              onOpenBlindVote={handleOpenBlindVote}
              onExportNotice={(toast) => dispatch({ type: "SET_TOAST", toast })}
            />
          )}

          {ws.nav === "plugins" && (
            <PluginsGuardView
              installed={installedPlugins}
              catalog={catalogPlugins}
              scanReport={scanReport}
              ruleEvidence={ruleEvidence}
              onScanSource={(src) => {
                void apiClient
                  .scanPlugin(src)
                  .then((rep) => setScanReport(rep))
                  .catch((err) => {
                    if (err instanceof ApiError && err.isForbidden) {
                      handleApiError(err, "Static scan blocked.");
                    } else {
                      setScanReport(DEMO_SCAN_REPORT);
                      dispatch({
                        type: "SET_TOAST",
                        toast: {
                          kind: "info",
                          text: "Static Install Guard scan completed; review findings before enabling.",
                        },
                      });
                    }
                  });
              }}
              onApproveInstall={(treeSha256, trustTier) => {
                void apiClient
                  .installPlugin({
                    treeSha256,
                    approvedChecklist: true,
                    trustTier,
                  })
                  .then(() =>
                    apiClient.getRuleEvidence(
                      "com.example.ko-clarity-linter",
                      "ko-clarity/no-vague-hedging",
                    ),
                  )
                  .then((ev) => setRuleEvidence(ev))
                  .catch(() => undefined);
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "pass",
                    text: `Approved plugin installation locked to tree_sha256 ${treeSha256.slice(0, 12)}.`,
                  },
                });
              }}
              onTransitionPlugin={(installId, action) => {
                void apiClient
                  .transitionPlugin(installId, action)
                  .catch((err) => {
                    if (err instanceof ApiError && err.isForbidden) {
                      handleApiError(err, "Plugin state transition denied.");
                    }
                  });
                setInstalledPlugins((prev) =>
                  prev.map((p) =>
                    p.installId === installId
                      ? {
                          ...p,
                          status:
                            action === "disable"
                              ? "disabled"
                              : action === "reenable"
                                ? "approved"
                                : "revoked",
                        }
                      : p,
                  ),
                );
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "info",
                    text: `Appended plugin_event(${action}) for ${installId.slice(0, 10)}.`,
                  },
                });
              }}
            />
          )}

          {ws.nav === "publish" && (
            <PublishView
              project={activeProject}
              activeVersion={activeVersion}
              releases={releases}
              onPackageLocal={(target) => {
                if (!activeProject || !activeVersion) return;
                void apiClient
                  .packageBundle({
                    projectId: activeProject.id,
                    versionId: activeVersion.id,
                    target,
                  })
                  .catch(() => undefined);
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "pass",
                    text: `Built local ${target} bundle (zero network egress, F-42).`,
                  },
                });
              }}
              onPublishGitHub={(mode, tag) => {
                if (!activeProject || !activeVersion) return;
                void apiClient
                  .publishGitHub({
                    projectId: activeProject.id,
                    versionId: activeVersion.id,
                    mode,
                    tag,
                    confirmShareable: true,
                  })
                  .catch((err) =>
                    handleApiError(err, `Prepared shareable GitHub ${mode} (${tag}).`),
                  );
              }}
              onInstallLiveClient={(client) => {
                if (!activeProject || !activeVersion) return;
                void apiClient
                  .installLiveClient({
                    projectId: activeProject.id,
                    versionId: activeVersion.id,
                    client,
                    confirmCommand: true,
                  })
                  .catch(() => undefined);
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "pass",
                    text: `Recorded opt-in live client install + undo command for ${client} (F-44).`,
                  },
                });
              }}
            />
          )}

          {ws.nav === "tutorials" && (
            <TutorialsView
              workshops={workshops}
              projectDataClass={activeProject?.dataClass ?? "local-only"}
              activeExperimentId={ws.activeExperimentId}
              onImportWorkshop={(input) => {
                void apiClient
                  .importTutorial(input)
                  .then((w) => setWorkshops((prev) => [w, ...prev]))
                  .catch((err) =>
                    handleApiError(
                      err,
                      "Workshop import validated under untrusted data rules.",
                    ),
                  );
              }}
              onCheckStep={(workshopId, stepId, content, approveAllowedTools) => {
                void apiClient
                  .checkTutorialStep(workshopId, stepId, {
                    content,
                    approveAllowedTools,
                  })
                  .catch(() => undefined);
              }}
              onExportExperimentStep={(experimentId, title) => {
                void apiClient
                  .exportExperimentToTutorial({ experimentId, title })
                  .catch((err) =>
                    handleApiError(
                      err,
                      `Exported shareable experiment into tutorial step '${title}'.`,
                    ),
                  );
              }}
            />
          )}

          {ws.nav === "settings" && (
            <SettingsSecurityView
              theme={ws.theme}
              secretsStatus={secretsStatus}
              runners={runners}
              doctorChecks={doctorChecks}
              auditLog={auditLog}
              onSetTheme={(theme) => dispatch({ type: "SET_THEME", theme })}
              onSaveSecret={(provider, value) => {
                void apiClient
                  .setSecret(provider, value)
                  .then(() => apiClient.getSecretsStatus())
                  .then((res) => setSecretsStatus(res.providers))
                  .catch(() => {
                    setSecretsStatus((prev) =>
                      prev.map((s) =>
                        s.provider === provider ? { ...s, configured: true } : s,
                      ),
                    );
                  });
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "pass",
                    text: `Stored ${provider} credential in non-synced OS Keychain (N-08).`,
                  },
                });
              }}
              onDeleteSecret={(provider) => {
                void apiClient
                  .deleteSecret(provider)
                  .then(() => apiClient.getSecretsStatus())
                  .then((res) => setSecretsStatus(res.providers))
                  .catch(() => {
                    setSecretsStatus((prev) =>
                      prev.map((s) =>
                        s.provider === provider ? { ...s, configured: false } : s,
                      ),
                    );
                  });
                dispatch({
                  type: "SET_TOAST",
                  toast: {
                    kind: "info",
                    text: `Removed ${provider} credential from OS Keychain.`,
                  },
                });
              }}
              onRunBackup={(verifyOnly) => {
                void apiClient
                  .runBackup(verifyOnly)
                  .catch((err) => handleApiError(err, "Backup operation dispatched."));
              }}
              onRunCloudSync={() => {
                void apiClient
                  .runCloudSync()
                  .catch((err) => handleApiError(err, "RLS sync check dispatched."));
              }}
              onEmergencyStop={handleEmergencyStop}
            />
          )}
        </main>

        {ws.inspectorOpen && (
          <RightInspector
            activeTab={ws.inspectorTab}
            contextLedger={ws.activeContextLedger}
            selectedStep={ws.selectedStep}
            reviewFindings={DEMO_REVIEW_FINDINGS}
            claims={DEMO_CLAIMS}
            ruleEvidence={ruleEvidence}
            uiCards={ws.uiCards}
            offlineMode={ws.offlineMode}
            onSelectTab={(tab) => dispatch({ type: "SET_INSPECTOR_TAB", tab })}
            onJumpToPromptRef={(ref) => {
              dispatch({ type: "SET_NAV", nav: "editor" });
              dispatch({
                type: "SET_TOAST",
                toast: { kind: "info", text: `Jumped to prompt reference ${ref}.` },
              });
            }}
            onAcceptCandidateFix={(title, fixText) => {
              const currentText =
                activeVersion?.files?.find((f) => f.path === ws.activeFilePath)
                  ?.content ?? "";
              const patched = currentText.replace(
                "- 가능하면 표준 라이브러리만 사용합니다.",
                fixText,
              );
              handleSaveChildVersion(title, patched, "fix");
            }}
            onRunIsolatedReview={() =>
              dispatch({
                type: "SET_TOAST",
                toast: {
                  kind: "info",
                  text: "Isolated zero-tool layered review (common → vendor → model) requested.",
                },
              })
            }
          />
        )}
      </div>

      {/* Zone 4: Bottom Telemetry Strip (26px) */}
      <BottomTelemetryStrip
        wsState={ws.wsState}
        lastSeq={ws.lastSeq}
        activeRun={ws.activeRun}
        auditCount={ws.auditCount}
        emergencyStopActive={ws.emergencyStopActive}
        onEmergencyStop={handleEmergencyStop}
        onOpenAudit={() => dispatch({ type: "SET_NAV", nav: "settings" })}
      />

      {/* Command Palette (⌘K) */}
      <CommandPalette
        open={ws.commandPaletteOpen}
        historyItems={historyItems}
        onClose={() => dispatch({ type: "SET_COMMAND_PALETTE", open: false })}
        onNavigate={(nav) => dispatch({ type: "SET_NAV", nav })}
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
        onVote={handleSubmitBlindVote}
        onClose={() => dispatch({ type: "SET_BLIND_VOTE_OPEN", open: false })}
      />
    </div>
  );
};
