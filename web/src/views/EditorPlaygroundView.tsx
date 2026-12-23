import React, { useEffect, useMemo, useRef, useState } from "react";
import { EditorState } from "@codemirror/state";
import {
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
} from "@codemirror/view";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { markdown } from "@codemirror/lang-markdown";
import {
  defaultHighlightStyle,
  syntaxHighlighting,
} from "@codemirror/language";
import type { GraderSpecInput } from "../api/client";
import type {
  CandidateFixDTO,
  CaseDTO,
  DiagnosticDTO,
  EstimateResultDTO,
  ExperimentSummaryDTO,
  InstalledPluginDTO,
  PlaygroundRunResponseDTO,
  ProjectDTO,
  ScenarioDTO,
  VersionDTO,
} from "../api/schemas";
import type {
  EffortLevel,
  PromptJumpTarget,
  RunnerHarnessMode,
} from "../state/workspaceReducer";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";
import { applyLSPTextEdits } from "../utils/textEdits";

export interface EditorPlaygroundViewProps {
  mode: "editor" | "playground";
  project: ProjectDTO | null;
  versions: VersionDTO[];
  activeVersion: VersionDTO | null;
  activeFilePath: string;
  jumpTarget: PromptJumpTarget | null;
  diagnostics: DiagnosticDTO[];
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  experiments: ExperimentSummaryDTO[];
  installedPlugins: InstalledPluginDTO[];
  selectedRunner: string;
  selectedModel: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  offlineMode: boolean;
  preloadedPlaygroundPrompt?: string;
  preloadedScenarioId?: string | null;
  onModeChange: (mode: "editor" | "playground") => void;
  onSelectFile: (path: string) => void;
  onOpenCreateProject: () => void;
  onOpenImportVersion: () => void;
  onLoadSampleProject: () => Promise<void>;
  onSaveChildVersion: (
    label: string,
    files: { path: string; content: string }[],
    originKind: "edit" | "fix" | "suggestion",
    originId?: string,
  ) => Promise<void>;
  onPromptChanged: (file: string, content: string) => void;
  onInvokeEditorPlugin: (
    installId: string,
    method: "linter/check" | "formatter/format",
    files: { path: string; content: string }[],
  ) => Promise<Record<string, unknown> | null>;
  onCreateCase: (input: {
    name?: string;
    message?: string;
    scenarioId?: string;
    graders?: GraderSpecInput[];
    files?: { path: string; content: string }[];
    evalFolder?: string;
  }) => Promise<void>;
  onSaveScenario: (
    name: string,
    turns: { role: string; content: string }[],
    runId?: string,
  ) => Promise<void>;
  onLaunchPlayground: (params: {
    message?: string;
    scenarioId?: string;
    turns?: { userMessage: string }[];
    costCap: number;
    confirmProvider: true;
  }) => Promise<PlaygroundRunResponseDTO | null>;
  onInspectRun: (runId: string) => Promise<void>;
  onEstimateExperiment: (params: {
    aVersionId: string;
    bVersionId: string;
    runsPerCase: number;
  }) => Promise<EstimateResultDTO | null>;
  onCreateExperiment: (params: {
    name: string;
    aVersionId: string;
    bVersionId: string;
    repeats: number;
    costCap: number;
    criteria: string;
  }) => Promise<void>;
  onStartExperiment: (expId: string) => Promise<void>;
  onResumeExperiment: (expId: string, newCostCap: number) => Promise<void>;
  onCancelExperiment: (expId: string) => Promise<void>;
}

/**
 * INF-05 Fisher exact minimum achievable two-sided p-value when arm A gets 0/n and arm B gets n/n.
 * P = 2 / C(2n, n). Used to advise authors on statistical power before starting an experiment.
 */
export function computeFisherPowerEstimate(repeats: number): {
  minPValue: number;
  poweredFor05: boolean;
  estimatedRuns: number;
  estimatedCostUsd: number;
} {
  const n = Math.max(1, Math.min(20, Math.floor(repeats)));
  let comb = 1;
  for (let i = 1; i <= n; i++) {
    comb = (comb * (n + i)) / i;
  }
  const minPValue = Math.min(1, 2 / comb);
  return {
    minPValue: Number(minPValue.toFixed(4)),
    poweredFor05: minPValue < 0.05,
    estimatedRuns: n * 2,
    estimatedCostUsd: Number((n * 2 * 0.007).toFixed(4)),
  };
}

function buildFilesMap(version: VersionDTO | null): Record<string, string> {
  const map: Record<string, string> = {};
  if (version?.files && version.files.length > 0) {
    for (const f of version.files) {
      map[f.path] = f.content ?? "";
    }
  } else {
    map["SKILL.md"] = "";
  }
  return map;
}

export const EditorPlaygroundView: React.FC<EditorPlaygroundViewProps> = ({
  mode,
  project,
  versions,
  activeVersion,
  activeFilePath,
  jumpTarget,
  diagnostics,
  cases,
  scenarios,
  experiments,
  installedPlugins,
  selectedRunner,
  selectedModel,
  selectedMode,
  selectedEffort,
  offlineMode,
  preloadedPlaygroundPrompt,
  preloadedScenarioId,
  onModeChange,
  onSelectFile,
  onOpenCreateProject,
  onOpenImportVersion,
  onLoadSampleProject,
  onSaveChildVersion,
  onPromptChanged,
  onInvokeEditorPlugin,
  onCreateCase,
  onSaveScenario,
  onLaunchPlayground,
  onInspectRun,
  onEstimateExperiment,
  onCreateExperiment,
  onStartExperiment,
  onResumeExperiment,
  onCancelExperiment,
}) => {
  const [draftFiles, setDraftFiles] = useState<Record<string, string>>(() =>
    buildFilesMap(activeVersion),
  );
  const [newFileName, setNewFileName] = useState("");
  const [versionLabel, setVersionLabel] = useState("v2-edit");
  const [saveBusy, setSaveBusy] = useState(false);
  const [sampleBusy, setSampleBusy] = useState(false);

  // Playground & Multi-turn Scenario state (F-38, F-39)
  const [playgroundPrompt, setPlaygroundPrompt] = useState("");
  const [selectedScenarioId, setSelectedScenarioId] = useState<string>("");
  const [playgroundCostCap, setPlaygroundCostCap] = useState("0.15");
  const [confirmProvider, setConfirmProvider] = useState(true);
  const [playgroundBusy, setPlaygroundBusy] = useState(false);
  const [playgroundResult, setPlaygroundResult] =
    useState<PlaygroundRunResponseDTO | null>(null);
  const [conversationTurns, setConversationTurns] = useState<
    { role: "user" | "assistant"; content: string }[]
  >([]);
  const [scenarioName, setScenarioName] = useState("multi-turn-scenario-1");

  // Cases, Graders & Eval Folder Importer state (F-04)
  const [newCaseName, setNewCaseName] = useState("");
  const [newCaseMessage, setNewCaseMessage] = useState("");
  const [newCaseScenarioId, setNewCaseScenarioId] = useState("");
  const [newCaseFilePath, setNewCaseFilePath] = useState("");
  const [newCaseFileContent, setNewCaseFileContent] = useState("");
  const [graders, setGraders] = useState<GraderSpecInput[]>([]);
  const [graderId, setGraderId] = useState("check-output");
  const [graderKind, setGraderKind] = useState<GraderSpecInput["kind"]>("regex");
  const [graderParam, setGraderParam] = useState("");
  const [evalFolder, setEvalFolder] = useState("");
  const [caseBusy, setCaseBusy] = useState(false);

  // Experiment Creator, Estimate & Controls state (F-09, N-05, INF-05)
  const [expName, setExpName] = useState("A/B directive check");
  const [expAId, setExpAId] = useState(versions[0]?.id ?? "");
  const [expBId, setExpBId] = useState(
    versions[versions.length - 1]?.id ?? "",
  );
  const [expRepeats, setExpRepeats] = useState(4);
  const [expCostCap, setExpCostCap] = useState("0.50");
  const [expCriteria, setExpCriteria] = useState("");
  const [expError, setExpError] = useState<string | null>(null);
  const [estimateResult, setEstimateResult] =
    useState<EstimateResultDTO | null>(null);
  const [estimateBusy, setEstimateBusy] = useState(false);
  const [resumeCapByExp, setResumeCapByExp] = useState<Record<string, string>>(
    {},
  );

  const editorHostRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const lintDebounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const currentFilePath = useMemo(() => {
    if (activeFilePath && activeFilePath in draftFiles) return activeFilePath;
    return Object.keys(draftFiles)[0] ?? "SKILL.md";
  }, [activeFilePath, draftFiles]);

  const currentDoc = draftFiles[currentFilePath] ?? "";

  // Sync draftFiles when activeVersion changes
  useEffect(() => {
    const nextMap = buildFilesMap(activeVersion);
    setDraftFiles(nextMap);
    const nextIdx = versions.length + 1;
    setVersionLabel(`v${nextIdx}-edit`);
  }, [activeVersion?.id, versions.length]);

  // Sync expAId / expBId whenever versions hydrate or change
  useEffect(() => {
    if (versions.length === 0) {
      setExpAId("");
      setExpBId("");
      return;
    }
    setExpAId((prev) =>
      prev && versions.some((v) => v.id === prev) ? prev : versions[0].id,
    );
    setExpBId((prev) =>
      prev && versions.some((v) => v.id === prev)
        ? prev
        : versions[versions.length - 1].id,
    );
  }, [versions]);

  // Sync preloaded Playground prompt or scenario clicked from Explorer
  useEffect(() => {
    if (preloadedPlaygroundPrompt !== undefined) {
      setPlaygroundPrompt(preloadedPlaygroundPrompt);
    }
  }, [preloadedPlaygroundPrompt]);

  useEffect(() => {
    if (preloadedScenarioId) {
      setSelectedScenarioId(preloadedScenarioId);
    }
  }, [preloadedScenarioId]);

  const onDocChangeRef = useRef<(text: string) => void>(() => {});
  onDocChangeRef.current = (text: string) => {
    setDraftFiles((prev) => ({ ...prev, [currentFilePath]: text }));
    if (lintDebounceRef.current) clearTimeout(lintDebounceRef.current);
    if (project) {
      lintDebounceRef.current = setTimeout(() => {
        onPromptChanged(currentFilePath, text);
      }, 450);
    }
  };

  useEffect(() => {
    return () => {
      if (lintDebounceRef.current) clearTimeout(lintDebounceRef.current);
    };
  }, []);

  // Sync CM6 content when switching file tab or active version
  useEffect(() => {
    const view = viewRef.current;
    if (view && view.state.doc.toString() !== currentDoc) {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: currentDoc },
      });
    }
  }, [currentDoc, currentFilePath, activeVersion?.id]);

  // Mount real CodeMirror 6 Markdown Editor WITH strict CSP style nonce (N-03)
  useEffect(() => {
    const container = editorHostRef.current;
    if (!container) return;

    const state = EditorState.create({
      doc: currentDoc,
      extensions: [
        ...getCodeMirrorCSPExtensions(),
        lineNumbers(),
        highlightActiveLineGutter(),
        highlightActiveLine(),
        history(),
        markdown(),
        syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
        keymap.of([...defaultKeymap, ...historyKeymap]),
        EditorView.lineWrapping,
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            onDocChangeRef.current(update.state.doc.toString());
          }
        }),
      ],
    });

    const view = new EditorView({ state, parent: container });
    viewRef.current = view;

    return () => {
      view.destroy();
      viewRef.current = null;
    };
    // Mount cleanly per editor/playground mode switch and project presence
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, project?.id]);

  // Jump directly to line when Inspector "Jump to promptRef" fires
  useEffect(() => {
    if (!jumpTarget || !viewRef.current) return;
    const view = viewRef.current;
    const lineNum = Math.max(
      1,
      Math.min(view.state.doc.lines, jumpTarget.line ?? 1),
    );
    const lineInfo = view.state.doc.line(lineNum);
    view.dispatch({
      selection: { anchor: lineInfo.from, head: lineInfo.to },
      effects: EditorView.scrollIntoView(lineInfo.from, { y: "center" }),
    });
    view.focus();
  }, [jumpTarget]);

  const power = useMemo(
    () => computeFisherPowerEstimate(expRepeats),
    [expRepeats],
  );
  const externalDisabled = offlineMode && selectedRunner !== "ollama";

  const initialFilesMap = useMemo(
    () => buildFilesMap(activeVersion),
    [activeVersion],
  );
  const isDirty = useMemo(() => {
    const keysA = Object.keys(initialFilesMap);
    const keysB = Object.keys(draftFiles);
    if (keysA.length !== keysB.length) return true;
    return keysB.some((k) => draftFiles[k] !== initialFilesMap[k]);
  }, [draftFiles, initialFilesMap]);

  const activeLinters = useMemo(
    () =>
      installedPlugins.filter(
        (p) =>
          p.status === "approved" &&
          (p.extensionPoints.includes("linter") ||
            p.extensionPoints.includes("formatter")),
      ),
    [installedPlugins],
  );

  const fileEntries = Object.entries(draftFiles).map(([path, content]) => ({
    path,
    content,
  }));

  const handleSaveAllFiles = async () => {
    if (!project) return;
    setSaveBusy(true);
    try {
      await onSaveChildVersion(
        versionLabel.trim() || "edit",
        fileEntries,
        "edit",
      );
    } finally {
      setSaveBusy(false);
    }
  };

  const handleApplyCandidateFix = async (
    fix: CandidateFixDTO,
    originId?: string,
  ) => {
    const updatedMap = { ...draftFiles };
    const editsByFile = new Map<string, typeof fix.edits>();
    for (const edit of fix.edits) {
      const f = edit.file || currentFilePath;
      const list = editsByFile.get(f) ?? [];
      list.push(edit);
      editsByFile.set(f, list);
    }
    for (const [file, edits] of editsByFile.entries()) {
      const base = updatedMap[file] ?? "";
      updatedMap[file] = applyLSPTextEdits(base, edits);
    }
    setDraftFiles(updatedMap);
    const updatedCurrent = updatedMap[currentFilePath] ?? "";
    if (viewRef.current && viewRef.current.state.doc.toString() !== updatedCurrent) {
      viewRef.current.dispatch({
        changes: {
          from: 0,
          to: viewRef.current.state.doc.length,
          insert: updatedCurrent,
        },
      });
    }
    await onSaveChildVersion(
      `fix: ${fix.title.slice(0, 32)}`,
      Object.entries(updatedMap).map(([path, content]) => ({ path, content })),
      "fix",
      originId,
    );
  };

  const handleQuickPlaygroundRun = async () => {
    const cap = Number.parseFloat(playgroundCostCap) || 0.15;
    const trimmedMsg = playgroundPrompt.trim();
    if (!selectedScenarioId && !trimmedMsg) return;

    setPlaygroundBusy(true);
    try {
      const priorUserTurns = conversationTurns
        .filter((t) => t.role === "user")
        .map((t) => ({ userMessage: t.content }));

      const params: {
        message?: string;
        scenarioId?: string;
        turns?: { userMessage: string }[];
        costCap: number;
        confirmProvider: true;
      } = selectedScenarioId
        ? {
            scenarioId: selectedScenarioId,
            costCap: cap,
            confirmProvider: true,
          }
        : priorUserTurns.length > 0
          ? {
              turns: [...priorUserTurns, { userMessage: trimmedMsg }],
              costCap: cap,
              confirmProvider: true,
            }
          : {
              message: trimmedMsg,
              costCap: cap,
              confirmProvider: true,
            };

      const res = await onLaunchPlayground(params);
      if (res) {
        setPlaygroundResult(res);
        if (!selectedScenarioId && trimmedMsg) {
          setConversationTurns((prev) => [
            ...prev,
            { role: "user", content: trimmedMsg },
            { role: "assistant", content: res.finalReply || `(${res.status})` },
          ]);
          setPlaygroundPrompt("");
        }
      }
    } finally {
      setPlaygroundBusy(false);
    }
  };

  const handleAddGrader = () => {
    const cleanId = graderId.trim();
    if (!cleanId) return;
    let config: Record<string, unknown> = {};
    switch (graderKind) {
      case "regex":
        config = { pattern: graderParam.trim() || ".*" };
        break;
      case "file":
        config = { path: graderParam.trim() || "report.html", mustExist: true };
        break;
      case "behaviour":
        config = { forbidKind: graderParam.trim() || "install_attempt" };
        break;
      case "llm":
        config = { rubric: graderParam.trim() || "Output fulfills prompt constraints." };
        break;
      case "plugin":
        config = { pluginId: graderParam.trim() };
        break;
    }
    setGraders((prev) => [
      ...prev.filter((g) => g.id !== cleanId),
      { id: cleanId, kind: graderKind, config },
    ]);
    setGraderId(`grader-${graders.length + 2}`);
    setGraderParam("");
  };

  const handleCreateExperimentSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!expCriteria.trim()) {
      setExpError(
        "CRITERIA_REQUIRED: Evaluation criteria must be locked before creating an experiment.",
      );
      return;
    }
    if (!expAId || !expBId) {
      setExpError("Select both Arm A and Arm B versions.");
      return;
    }
    setExpError(null);
    await onCreateExperiment({
      name: expName.trim() || "Untitled A/B Experiment",
      aVersionId: expAId,
      bVersionId: expBId,
      repeats: expRepeats,
      costCap: Number.parseFloat(expCostCap) || 0.5,
      criteria: expCriteria.trim(),
    });
  };

  if (!project) {
    return (
      <div className="main-stage" data-testid="editor-empty-state">
        <div className="stage-scroll">
          <div className="empty-state-box">
            <h2 className="type-title">Start Your Local Prompt &amp; Skill Workspace</h2>
            <p className="prose">
              Your local SQLite database currently has no projects. Create a new
              project or explicitly seed a sample skill project on the real local
              backend to walk through versioning, Playground trials, and A/B experiments.
            </p>
            <div className="row-inline">
              <button
                type="button"
                className="btn btn-primary"
                onClick={onOpenCreateProject}
              >
                <span>+ New Project</span>
              </button>
              <button
                type="button"
                className="btn"
                disabled={sampleBusy}
                onClick={() => {
                  setSampleBusy(true);
                  void onLoadSampleProject().finally(() => setSampleBusy(false));
                }}
              >
                <span>
                  {sampleBusy ? "Creating Sample Project..." : "Load Sample Project"}
                </span>
              </button>
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="main-stage">
      {/* Sub-mode tabs: Editor (⌘1) vs Playground (⌘2) */}
      <div className="tab-strip">
        <button
          type="button"
          className={`tab-btn${mode === "editor" ? " active" : ""}`}
          onClick={() => onModeChange("editor")}
        >
          <span>Prompt &amp; Skill Editor</span>
          <span className="mono type-micro muted">{currentFilePath}</span>
        </button>
        <button
          type="button"
          className={`tab-btn${mode === "playground" ? " active" : ""}`}
          onClick={() => onModeChange("playground")}
        >
          <span>Isolated Playground (F-38)</span>
          <span className="mono type-micro muted">exploratory</span>
        </button>
      </div>

      {/* Action Header */}
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">
            {project.name} / {currentFilePath}
          </h2>
          <span className="type-micro mono muted">
            parent: {activeVersion?.id.slice(0, 8) ?? "root"}
            {isDirty ? " · modified" : " · immutable"}
          </span>
        </div>

        <div className="stage-header-group">
          <button
            type="button"
            className="btn btn-sm"
            onClick={onOpenImportVersion}
          >
            <span>Import File/Folder</span>
          </button>
          <input
            type="text"
            className="input-control"
            aria-label="New immutable version label"
            value={versionLabel}
            onChange={(e) => setVersionLabel(e.target.value)}
            placeholder="Child version label"
          />
          <button
            type="button"
            className="btn btn-primary"
            disabled={saveBusy}
            onClick={() => void handleSaveAllFiles()}
          >
            <span>
              {saveBusy
                ? "Saving..."
                : `Save Child Version (${fileEntries.length} file${fileEntries.length > 1 ? "s" : ""})`}
            </span>
          </button>
        </div>
      </div>

      {mode === "editor" ? (
        <div className="stage-scroll stack-md">
          {/* Multi-file tab bar + Add file + Deterministic Plugin Linter/Formatter triggers */}
          <div className="row-between">
            <div className="row-inline">
              {Object.keys(draftFiles).map((path) => (
                <button
                  key={path}
                  type="button"
                  className={`filter-chip mono${currentFilePath === path ? " active" : ""}`}
                  onClick={() => onSelectFile(path)}
                >
                  {path}
                </button>
              ))}
              <input
                type="text"
                className="input-control select-compact mono"
                aria-label="Add relative file path"
                placeholder="+ references/notes.md"
                value={newFileName}
                onChange={(e) => setNewFileName(e.target.value)}
              />
              <button
                type="button"
                className="btn btn-sm"
                disabled={!newFileName.trim()}
                onClick={() => {
                  const p = newFileName.trim().replace(/^\/+/, "");
                  if (!p || p.includes("..") || p.startsWith("private/")) return;
                  setDraftFiles((prev) => ({ ...prev, [p]: prev[p] ?? "" }));
                  onSelectFile(p);
                  setNewFileName("");
                }}
              >
                <span>Add File</span>
              </button>
            </div>

            {activeLinters.length > 0 && (
              <div className="row-inline">
                {activeLinters.map((plg) => (
                  <React.Fragment key={plg.installId}>
                    {plg.extensionPoints.includes("linter") && (
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() =>
                          void onInvokeEditorPlugin(
                            plg.installId,
                            "linter/check",
                            fileEntries,
                          )
                        }
                      >
                        <span>Lint: {plg.name}</span>
                      </button>
                    )}
                    {plg.extensionPoints.includes("formatter") && (
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() =>
                          void onInvokeEditorPlugin(
                            plg.installId,
                            "formatter/format",
                            fileEntries,
                          ).then((res) => {
                            const edits = Array.isArray(res?.edits)
                              ? (res.edits as {
                                  file?: string;
                                  range: {
                                    start: { line: number; character: number };
                                    end: { line: number; character: number };
                                  };
                                  newText: string;
                                }[])
                              : [];
                            if (edits.length > 0) {
                              setDraftFiles((prev) => ({
                                ...prev,
                                [currentFilePath]: applyLSPTextEdits(
                                  prev[currentFilePath] ?? "",
                                  edits,
                                ),
                              }));
                            }
                          })
                        }
                      >
                        <span>Format: {plg.name}</span>
                      </button>
                    )}
                  </React.Fragment>
                ))}
              </div>
            )}
          </div>

          {/* CodeMirror 6 Host */}
          <div className="sandbox-frame-wrap">
            <div className="sandbox-frame-head">
              <span>CodeMirror 6 · Markdown · Strict CSP Nonce · Immutable Append-Only</span>
              <span>{currentDoc.split("\n").length} lines</span>
            </div>
            <div ref={editorHostRef} className="cm-host" data-testid="cm6-editor" />
          </div>

          {/* Inline LSP Diagnostics & Candidate Fixes */}
          <section className="stack-sm">
            <div className="row-between">
              <h3 className="type-heading">
                Inline Diagnostics &amp; Candidate Fixes ({diagnostics.length})
              </h3>
              <span className="type-micro muted">
                Candidate-only: applies exact LSP ranges into a new immutable child version.
              </span>
            </div>

            {diagnostics.length === 0 ? (
              <p className="prose muted">Zero structural or linter diagnostics.</p>
            ) : (
              <div>
                {diagnostics.map((d, idx) => (
                  <div key={`${d.code}-${idx}`} className="hairline-row stack-sm">
                    <div className="row-between">
                      <span className="row-inline">
                        <span
                          className={`dot ${d.severity === 1 ? "dot-fail" : "dot-warn"}`}
                        />
                        <strong className="mono">{d.code}</strong>
                        <span className="type-micro mono muted">
                          {d.file}:L{d.range.start.line + 1}:C{d.range.start.character + 1}
                        </span>
                      </span>
                      {d.data?.evidence && (
                        <span className="type-micro mono secondary">
                          evidence: {d.data.evidence.level}
                        </span>
                      )}
                    </div>
                    <p className="prose">{d.message}</p>
                    {d.data?.candidateFixes?.map((fix, fIdx) => (
                      <div key={fIdx} className="stack-sm">
                        {fix.securityFindings && fix.securityFindings.length > 0 && (
                          <div className="banner-notice fail">
                            Security scan flagged {fix.securityFindings.length}{" "}
                            finding(s) (F-33 / N-11):{" "}
                            {fix.securityFindings.map((sf) => sf.rule).join(", ")}
                          </div>
                        )}
                        <div className="row-between">
                          <span className="type-micro secondary">
                            {fix.title} — {fix.rationale}
                          </span>
                          <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() => void handleApplyCandidateFix(fix, d.code)}
                          >
                            <span>Create Candidate Version</span>
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Cases & Graders Builder (F-04) + Controlled Experiment Creator (F-09, INF-05) */}
          <div className="split-2">
            <section className="stack-sm">
              <h3 className="type-heading">Cases &amp; Graders ({cases.length})</h3>
              <form
                className="stack-sm"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (!newCaseName.trim()) return;
                  if (!newCaseMessage.trim() && !newCaseScenarioId) return;
                  setCaseBusy(true);
                  void onCreateCase({
                    name: newCaseName.trim(),
                    message: newCaseScenarioId ? undefined : newCaseMessage.trim(),
                    scenarioId: newCaseScenarioId || undefined,
                    files: newCaseFilePath.trim()
                      ? [
                          {
                            path: newCaseFilePath.trim(),
                            content: newCaseFileContent,
                          },
                        ]
                      : undefined,
                    graders: graders.length > 0 ? graders : undefined,
                  })
                    .then(() => {
                      setNewCaseName("");
                      setNewCaseMessage("");
                      setNewCaseScenarioId("");
                      setNewCaseFilePath("");
                      setNewCaseFileContent("");
                      setGraders([]);
                    })
                    .finally(() => setCaseBusy(false));
                }}
              >
                <input
                  type="text"
                  className="input-control"
                  placeholder="Case name (e.g. empty-csv-edge)"
                  value={newCaseName}
                  onChange={(e) => setNewCaseName(e.target.value)}
                />
                {scenarios.length > 0 && (
                  <select
                    aria-label="Bind case to multi-turn scenario (optional)"
                    className="select-control mono"
                    value={newCaseScenarioId}
                    onChange={(e) => setNewCaseScenarioId(e.target.value)}
                  >
                    <option value="">Single-turn user message</option>
                    {scenarios.map((sc) => (
                      <option key={sc.id} value={sc.id}>
                        Scenario: {sc.name} ({sc.turns.length}T)
                      </option>
                    ))}
                  </select>
                )}
                {!newCaseScenarioId && (
                  <textarea
                    className="textarea-control"
                    placeholder="User input message for isolated test case..."
                    value={newCaseMessage}
                    onChange={(e) => setNewCaseMessage(e.target.value)}
                  />
                )}

                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control select-compact mono"
                    placeholder="Optional input file (e.g. data.csv)"
                    value={newCaseFilePath}
                    onChange={(e) => setNewCaseFilePath(e.target.value)}
                  />
                  {newCaseFilePath.trim() && (
                    <input
                      type="text"
                      className="input-control select-compact mono"
                      placeholder="File contents"
                      value={newCaseFileContent}
                      onChange={(e) => setNewCaseFileContent(e.target.value)}
                    />
                  )}
                </div>

                {/* 5-Kind Grader Builder */}
                <div className="ui-card stack-sm">
                  <span className="type-micro muted">
                    Case Graders ({graders.length} attached)
                  </span>
                  <div className="row-inline">
                    <input
                      type="text"
                      className="input-control select-compact mono"
                      placeholder="grader id"
                      value={graderId}
                      onChange={(e) => setGraderId(e.target.value)}
                    />
                    <select
                      aria-label="Grader kind"
                      className="select-control select-compact mono"
                      value={graderKind}
                      onChange={(e) =>
                        setGraderKind(e.target.value as GraderSpecInput["kind"])
                      }
                    >
                      <option value="regex">regex</option>
                      <option value="file">file</option>
                      <option value="behaviour">behaviour</option>
                      <option value="llm">llm</option>
                      <option value="plugin">plugin</option>
                    </select>
                    <input
                      type="text"
                      className="input-control select-compact mono"
                      placeholder={
                        graderKind === "regex"
                          ? "pattern"
                          : graderKind === "file"
                            ? "report.html"
                            : graderKind === "behaviour"
                              ? "install_attempt"
                              : graderKind === "llm"
                                ? "rubric"
                                : "pluginId"
                      }
                      value={graderParam}
                      onChange={(e) => setGraderParam(e.target.value)}
                    />
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={handleAddGrader}
                    >
                      <span>+ Grader</span>
                    </button>
                  </div>
                  {graders.map((g) => (
                    <div key={g.id} className="row-between type-micro mono">
                      <span>
                        {g.id} ({g.kind})
                      </span>
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        onClick={() =>
                          setGraders((prev) => prev.filter((x) => x.id !== g.id))
                        }
                      >
                        <span>×</span>
                      </button>
                    </div>
                  ))}
                </div>

                <button type="submit" className="btn btn-sm" disabled={caseBusy}>
                  <span>{caseBusy ? "Adding..." : "Add Immutable Case (F-04)"}</span>
                </button>
              </form>

              {/* Claude Plugin Eval Folder Importer (F-04) */}
              <div className="hairline-row stack-sm">
                <span className="type-micro muted">
                  Import <span className="mono">claude plugin eval</span> Folder (F-04)
                </span>
                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control mono"
                    placeholder="/path/to/eval-suite"
                    value={evalFolder}
                    onChange={(e) => setEvalFolder(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={!evalFolder.trim() || caseBusy}
                    onClick={() => {
                      setCaseBusy(true);
                      void onCreateCase({ evalFolder: evalFolder.trim() })
                        .then(() => setEvalFolder(""))
                        .finally(() => setCaseBusy(false));
                    }}
                  >
                    <span>Import Eval Folder</span>
                  </button>
                </div>
              </div>
            </section>

            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">New Interleaved A/B Experiment</h3>
                <span className="type-micro mono muted">
                  {selectedRunner} · {selectedMode} · {selectedEffort}
                </span>
              </div>
              <form
                className="stack-sm"
                onSubmit={(e) => void handleCreateExperimentSubmit(e)}
              >
                <input
                  type="text"
                  className="input-control"
                  placeholder="Experiment name"
                  value={expName}
                  onChange={(e) => setExpName(e.target.value)}
                />
                <div className="row-inline">
                  <select
                    aria-label="Arm A version"
                    className="select-control mono"
                    value={expAId}
                    onChange={(e) => setExpAId(e.target.value)}
                  >
                    {versions.map((v, i) => (
                      <option key={v.id} value={v.id}>
                        Arm A: {v.lineage[0]?.label || `v${i + 1}`}
                      </option>
                    ))}
                  </select>
                  <select
                    aria-label="Arm B version"
                    className="select-control mono"
                    value={expBId}
                    onChange={(e) => setExpBId(e.target.value)}
                  >
                    {versions.map((v, i) => (
                      <option key={v.id} value={v.id}>
                        Arm B: {v.lineage[0]?.label || `v${i + 1}`}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="row-inline">
                  <label className="type-micro mono">
                    Repeats (n/arm):{" "}
                    <input
                      type="number"
                      min={1}
                      max={20}
                      className="select-control mono"
                      value={expRepeats}
                      onChange={(e) =>
                        setExpRepeats(Number.parseInt(e.target.value, 10) || 1)
                      }
                    />
                  </label>
                  <label className="type-micro mono">
                    Cap ($):{" "}
                    <input
                      type="text"
                      className="select-control mono"
                      value={expCostCap}
                      onChange={(e) => setExpCostCap(e.target.value)}
                    />
                  </label>
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={estimateBusy || !expAId || !expBId}
                    onClick={() => {
                      setEstimateBusy(true);
                      void onEstimateExperiment({
                        aVersionId: expAId,
                        bVersionId: expBId,
                        runsPerCase: expRepeats,
                      })
                        .then((est) => setEstimateResult(est))
                        .finally(() => setEstimateBusy(false));
                    }}
                  >
                    <span>
                      {estimateBusy ? "Estimating..." : "Estimate Cost (N-05)"}
                    </span>
                  </button>
                </div>

                {/* Live Server Estimate + D-09 Confound Warning */}
                {estimateResult ? (
                  <div className="stack-sm">
                    <div
                      className={`banner-notice ${
                        estimateResult.powerAtRequestedRepeats >= 0.8
                          ? "pass"
                          : "warn"
                      }`}
                    >
                      <span className="mono">
                        Server Estimate ({estimateResult.estimateSource}):{" "}
                        {estimateResult.totalRuns} runs · $
                        {estimateResult.totalEstimateUsd.toFixed(4)} total ($
                        {estimateResult.perRunEstimateUsd.toFixed(4)}/run) ·
                        power {(estimateResult.powerAtRequestedRepeats * 100).toFixed(0)}%
                        (rec n≥{estimateResult.recommendedRepeats})
                      </span>
                    </div>
                    {estimateResult.authModeConfound && (
                      <div className="banner-notice fail">
                        <strong>D-09 Auth-Mode Confound</strong>:{" "}
                        {estimateResult.authModeConfoundWarning}
                      </div>
                    )}
                  </div>
                ) : (
                  <div
                    className={`banner-notice ${power.poweredFor05 ? "pass" : "warn"}`}
                  >
                    <span className="mono">
                      INF-05 Fisher Power: n={expRepeats}/arm ({power.estimatedRuns}{" "}
                      runs/case) · min Fisher p = {power.minPValue}
                      {power.poweredFor05
                        ? " (can reach p < 0.05)"
                        : " (use n ≥ 4 for p < 0.05)"}
                    </span>
                  </div>
                )}

                <textarea
                  className="textarea-control"
                  aria-label="Mandatory locked evaluation criteria"
                  placeholder="Required criteria (locked immutable on start, e.g. B wins on all target cases with zero regression)..."
                  value={expCriteria}
                  onChange={(e) => setExpCriteria(e.target.value)}
                />
                {expError && <div className="banner-notice fail">{expError}</div>}

                <button
                  type="submit"
                  className="btn btn-primary"
                  disabled={externalDisabled || versions.length < 2 || cases.length === 0}
                  title={
                    externalDisabled
                      ? "External runners disabled in Local / Keyless mode (switch to Ollama or add key in Settings)"
                      : versions.length < 2
                        ? "Create at least 2 versions before creating an A/B experiment"
                        : cases.length === 0
                          ? "Add at least 1 test case first"
                          : "Create controlled experiment draft"
                  }
                >
                  <span>Create Controlled Experiment</span>
                </button>
              </form>

              {/* Experiment Execution Controls (Start / Resume / Cancel — F-09, N-05) */}
              {experiments.length > 0 && (
                <div className="hairline-row stack-sm">
                  <h4 className="type-heading">
                    Experiment Controls ({experiments.length})
                  </h4>
                  {experiments.map((exp) => {
                    const nextCap =
                      resumeCapByExp[exp.id] ??
                      String(Number((exp.costCap * 2 || 1).toFixed(2)));
                    return (
                      <div key={exp.id} className="ui-card stack-sm">
                        <div className="row-between">
                          <strong>{exp.name}</strong>
                          <span className="badge-mono">
                            {exp.status} · {exp.completedRuns}/{exp.totalRuns}
                          </span>
                        </div>
                        <div className="row-between type-micro mono muted">
                          <span>
                            {exp.runner}/{exp.model} · n={exp.repeats}
                          </span>
                          <span>
                            ${exp.spentUsd.toFixed(4)} / ${exp.costCap.toFixed(2)}
                          </span>
                        </div>
                        <div className="row-inline">
                          {(exp.status === "draft" || exp.status === "ready") && (
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              disabled={externalDisabled}
                              onClick={() => void onStartExperiment(exp.id)}
                            >
                              <span>Start</span>
                            </button>
                          )}
                          {exp.status === "paused_cost_cap" && (
                            <>
                              <input
                                type="text"
                                className="input-control select-compact mono"
                                aria-label="New cost cap USD"
                                value={nextCap}
                                onChange={(e) =>
                                  setResumeCapByExp((prev) => ({
                                    ...prev,
                                    [exp.id]: e.target.value,
                                  }))
                                }
                              />
                              <button
                                type="button"
                                className="btn btn-sm btn-primary"
                                onClick={() =>
                                  void onResumeExperiment(
                                    exp.id,
                                    Number.parseFloat(nextCap) || exp.costCap + 1,
                                  )
                                }
                              >
                                <span>Resume (Raise Cost Cap)</span>
                              </button>
                            </>
                          )}
                          {(exp.status === "running" ||
                            exp.status === "paused_cost_cap") && (
                            <button
                              type="button"
                              className="btn btn-sm btn-danger"
                              onClick={() => void onCancelExperiment(exp.id)}
                            >
                              <span>Cancel</span>
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        </div>
      ) : (
        /* Isolated Playground View (⌘2, F-38, F-39) — 100% REAL Server Execution */
        <div className="stage-scroll stack-md">
          <div className="banner-notice">
            Isolated Exploratory Slot (<span className="mono">run_kind = exploratory</span>):
            runs in fresh <span className="mono">slot-k</span> with outbound context capture,
            permanently excluded from formal A/B verdicts (D-13).
          </div>

          <div className="split-2">
            <div className="stack-sm">
              <div className="sandbox-frame-wrap">
                <div className="sandbox-frame-head">
                  <span>Active Prompt ({currentFilePath})</span>
                  <span>CodeMirror 6</span>
                </div>
                <div ref={editorHostRef} className="cm-host" />
              </div>

              {/* Multi-turn Transcript Recorder (F-39) */}
              <div className="hairline-row stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">
                    Multi-Turn Transcript ({conversationTurns.length} msgs)
                  </h3>
                  {conversationTurns.length > 0 && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() => setConversationTurns([])}
                    >
                      <span>Clear Turns</span>
                    </button>
                  )}
                </div>
                {conversationTurns.length === 0 ? (
                  <p className="type-micro muted">
                    Run messages sequentially to record a real multi-turn
                    conversation, then save it as an immutable Scenario.
                  </p>
                ) : (
                  conversationTurns.map((t, idx) => (
                    <div key={idx} className="hairline-row stack-sm">
                      <span className="mono type-micro muted">{t.role}</span>
                      <pre className="code-block">{t.content}</pre>
                    </div>
                  ))
                )}
              </div>
            </div>

            <div className="stack-md">
              <div className="stack-sm">
                {scenarios.length > 0 && (
                  <label className="stack-sm">
                    <span className="type-micro muted">
                      Replay Saved Scenario (F-39, optional)
                    </span>
                    <select
                      className="select-control mono"
                      value={selectedScenarioId}
                      onChange={(e) => setSelectedScenarioId(e.target.value)}
                    >
                      <option value="">Interactive single/multi-turn input</option>
                      {scenarios.map((sc) => (
                        <option key={sc.id} value={sc.id}>
                          {sc.name} ({sc.turns.length} turns)
                        </option>
                      ))}
                    </select>
                  </label>
                )}

                {!selectedScenarioId && (
                  <>
                    <label className="type-heading" htmlFor="pg-input">
                      Trial User Input
                    </label>
                    <textarea
                      id="pg-input"
                      className="textarea-control"
                      placeholder="Enter user message to execute against active version..."
                      value={playgroundPrompt}
                      onChange={(e) => setPlaygroundPrompt(e.target.value)}
                    />
                  </>
                )}

                <div className="row-between">
                  <label className="type-micro mono">
                    Cost Cap ($):{" "}
                    <input
                      type="text"
                      className="select-control mono"
                      value={playgroundCostCap}
                      onChange={(e) => setPlaygroundCostCap(e.target.value)}
                    />
                  </label>
                  <label className="row-inline type-micro">
                    <input
                      type="checkbox"
                      checked={confirmProvider}
                      onChange={(e) => setConfirmProvider(e.target.checked)}
                    />
                    <span>Confirm execution ({selectedRunner})</span>
                  </label>
                </div>

                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={
                    playgroundBusy ||
                    !confirmProvider ||
                    externalDisabled ||
                    !activeVersion ||
                    (!selectedScenarioId && !playgroundPrompt.trim())
                  }
                  onClick={() => void handleQuickPlaygroundRun()}
                >
                  <span>
                    {playgroundBusy
                      ? "Executing in Isolated Slot..."
                      : selectedScenarioId
                        ? `Replay Scenario (${selectedModel})`
                        : `Run Isolated Trial (${selectedModel})`}
                  </span>
                </button>
                {externalDisabled && (
                  <p className="type-micro muted">
                    Local / Keyless mode active (INF-14). Switch runner to{" "}
                    <span className="mono">ollama</span> or configure an API key in Settings.
                  </p>
                )}
              </div>

              {/* REAL Server Playground Output (ZERO hardcoded steps!) */}
              <div className="stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">Exploratory Run Output</h3>
                  {playgroundResult && (
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => void onInspectRun(playgroundResult.runId)}
                    >
                      <span>Inspect Context &amp; Artifacts</span>
                    </button>
                  )}
                </div>

                {playgroundBusy ? (
                  <div className="skeleton-stack" aria-busy="true">
                    <div className="skeleton-bar skeleton-bar-short" />
                    <div className="skeleton-bar" />
                    <div className="skeleton-bar skeleton-bar-med" />
                  </div>
                ) : !playgroundResult ? (
                  <p className="prose muted">
                    Run a trial or replay a saved scenario to inspect real model
                    output, trace steps, token counts, and artifacts.
                  </p>
                ) : (
                  <div className="stack-sm">
                    <div className="row-between type-micro mono">
                      <span
                        className={`badge-mono ${
                          playgroundResult.status === "passed"
                            ? "pass"
                            : playgroundResult.status === "env_failed"
                              ? "warn"
                              : "fail"
                        }`}
                      >
                        {playgroundResult.status} · run {playgroundResult.runId.slice(0, 8)}
                      </span>
                      <span>
                        ${playgroundResult.costUsd.toFixed(4)} ·{" "}
                        {playgroundResult.tokensIn}/{playgroundResult.tokensOut} tok ·{" "}
                        {playgroundResult.durationMs}ms
                      </span>
                    </div>

                    {playgroundResult.envFailureReason && (
                      <div className="banner-notice warn">
                        Environment failure: {playgroundResult.envFailureReason}
                      </div>
                    )}

                    <pre className="code-block">
                      {playgroundResult.finalReply || "(empty reply)"}
                    </pre>

                    {playgroundResult.steps.map((st) => (
                      <div key={st.stepSeq} className="hairline-row stack-sm">
                        <div className="row-between">
                          <strong>
                            #{st.stepSeq} {st.title}
                          </strong>
                          <span className="mono type-micro muted">
                            T{st.turnSeq} · {st.durationMs}ms · {st.tokens} tok
                          </span>
                        </div>
                        <p className="prose">{st.summary}</p>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Save Recorded Turns as Multi-Turn Scenario (F-39) */}
              <div className="hairline-row stack-sm">
                <h3 className="type-heading">
                  Save as Multi-Turn Scenario (F-39 · {scenarios.length} saved)
                </h3>
                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control"
                    value={scenarioName}
                    onChange={(e) => setScenarioName(e.target.value)}
                    placeholder="Scenario name"
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={
                      conversationTurns.filter((t) => t.role === "user").length ===
                        0 && !playgroundPrompt.trim()
                    }
                    onClick={() => {
                      const userTurns = conversationTurns.filter(
                        (t) => t.role === "user",
                      );
                      const turnsToSave =
                        userTurns.length > 0
                          ? userTurns
                          : [{ role: "user", content: playgroundPrompt.trim() }];
                      void onSaveScenario(
                        scenarioName.trim() || "scenario",
                        turnsToSave,
                        playgroundResult?.runId,
                      );
                    }}
                  >
                    <span>Save Scenario</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
