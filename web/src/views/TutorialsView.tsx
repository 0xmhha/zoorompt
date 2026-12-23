import React, { useEffect, useRef, useState } from "react";
import { MergeView } from "@codemirror/merge";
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
import type {
  DataClass,
  StepCheckResultDTO,
  WorkshopDTO,
} from "../api/schemas";
import type { NavDestination } from "../state/workspaceReducer";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";

export interface TutorialsViewProps {
  workshops: WorkshopDTO[];
  projectDataClass: DataClass;
  activeExperimentId: string | null;
  onNavigateZone: (nav: NavDestination) => void;
  onImportWorkshop: (input: {
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
  }) => Promise<WorkshopDTO | null>;
  onCheckStep: (
    workshopId: string,
    stepId: string,
    content: string,
    approveTools: boolean,
  ) => Promise<StepCheckResultDTO | null>;
  onExportExperimentStep: (experimentId: string, title: string) => Promise<void>;
}

const ONBOARDING_TOUR_STEPS: {
  id: number;
  zone: NavDestination;
  shortcut: string;
  title: string;
  summary: string;
}[] = [
  {
    id: 1,
    zone: "editor",
    shortcut: "⌘1",
    title: "1. Immutable Prompt & Skill Editor",
    summary:
      "Import prompt files or skill folders with zero-cost F-37 preflight diagnostics, edit in CodeMirror 6, and save append-only child versions.",
  },
  {
    id: 2,
    zone: "playground",
    shortcut: "⌘2",
    title: "2. Isolated Playground & Multi-Turn Scenarios",
    summary:
      "Run exploratory trials inside fresh slot-k sandboxes (excluded from formal verdicts), record multi-turn transcripts, and save reusable Scenarios.",
  },
  {
    id: 3,
    zone: "timeline",
    shortcut: "⌘3",
    title: "3. Synced v1↔v2 Diff, Decision Timeline & Blind Vote",
    summary:
      "Inspect 3-pass EN/KR Change Units alongside CodeMirror MergeView, Dual-Lane Arm A/B timelines, 9-segment Context Ledgers, and server-masked Blind Votes.",
  },
  {
    id: 4,
    zone: "plugins",
    shortcut: "⌘4",
    title: "4. Plugins & 3-Layer Security Guard",
    summary:
      "Static-scan local or 40-hex commit-pinned Git plugins, review permissions, lock pre-spawn tree_sha256 integrity, and track host-computed Rule Evidence.",
  },
  {
    id: 5,
    zone: "publish",
    shortcut: "⌘5",
    title: "5. Cross-Vendor Packager, Shareable GitHub & Live Client",
    summary:
      "Build deterministic vendor bundles locally, publish shareable-only GitHub PRs/Releases, and preview exact undo commands before opt-in live installs.",
  },
  {
    id: 6,
    zone: "tutorials",
    shortcut: "⌘6",
    title: "6. Model-Tagged Interactive Workshops",
    summary:
      "Practice common → vendor → model prompt techniques under untrusted data rules, check solutions in isolated slots, and export verified shareable experiments as workshops.",
  },
];

export const TutorialsView: React.FC<TutorialsViewProps> = ({
  workshops,
  projectDataClass,
  activeExperimentId,
  onNavigateZone,
  onImportWorkshop,
  onCheckStep,
  onExportExperimentStep,
}) => {
  const [selectedWorkshopId, setSelectedWorkshopId] = useState(
    workshops[0]?.workshopId ?? "",
  );
  const [layerFilter, setLayerFilter] = useState<
    "all" | "common" | "vendor" | "model"
  >("all");
  const [selectedStepId, setSelectedStepId] = useState("");
  const [starterDraft, setStarterDraft] = useState("");
  const [showAnswerDiff, setShowAnswerDiff] = useState(false);
  const [revealedHintsCount, setRevealedHintsCount] = useState(0);
  const [approveTools, setApproveTools] = useState(false);
  const [checkBusy, setCheckBusy] = useState(false);
  const [checkResult, setCheckResult] = useState<StepCheckResultDTO | null>(
    null,
  );

  // Import & Export state
  const [importPath, setImportPath] = useState("");
  const [importCommit, setImportCommit] = useState("");
  const [importBusy, setImportBusy] = useState(false);
  const [exportTitle, setExportTitle] = useState("Case Study: Prompt Improvement");
  const [exportBusy, setExportBusy] = useState(false);

  // Guided Onboarding UI Tour state (F-46)
  const [tourOpen, setTourOpen] = useState(false);
  const [tourStepIdx, setTourStepIdx] = useState(0);

  const editorHostRef = useRef<HTMLDivElement | null>(null);
  const editorViewRef = useRef<EditorView | null>(null);
  const mergeHostRef = useRef<HTMLDivElement | null>(null);
  const mergeViewRef = useRef<MergeView | null>(null);

  const activeWorkshop =
    workshops.find((w) => w.workshopId === selectedWorkshopId) ?? workshops[0];
  const filteredSteps = (activeWorkshop?.steps ?? []).filter(
    (s) => layerFilter === "all" || s.layer === layerFilter,
  );
  const currentStep =
    filteredSteps.find((s) => s.stepId === selectedStepId) ?? filteredSteps[0];

  // Sync selectedWorkshopId when workshops list changes
  useEffect(() => {
    if (
      workshops.length > 0 &&
      !workshops.some((w) => w.workshopId === selectedWorkshopId)
    ) {
      setSelectedWorkshopId(workshops[0].workshopId);
    }
  }, [workshops, selectedWorkshopId]);

  // Sync draft when currentStep changes
  useEffect(() => {
    if (!currentStep) {
      setStarterDraft("");
      return;
    }
    setSelectedStepId(currentStep.stepId);
    setStarterDraft(currentStep.starterPrompt);
    setShowAnswerDiff(false);
    setRevealedHintsCount(0);
    setCheckResult(null);
    setApproveTools(false);
  }, [activeWorkshop?.workshopId, currentStep?.stepId]);

  const onDraftChangeRef = useRef<(v: string) => void>(() => {});
  onDraftChangeRef.current = (v: string) => setStarterDraft(v);

  // Mount real CodeMirror 6 editor with CSP style nonce (N-03)
  useEffect(() => {
    const container = editorHostRef.current;
    if (!container || !currentStep) return;

    const state = EditorState.create({
      doc: currentStep.starterPrompt,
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
            onDraftChangeRef.current(update.state.doc.toString());
          }
        }),
      ],
    });
    const view = new EditorView({ state, parent: container });
    editorViewRef.current = view;

    return () => {
      view.destroy();
      editorViewRef.current = null;
    };
  }, [activeWorkshop?.workshopId, currentStep?.stepId]);

  // Mount real CodeMirror 6 MergeView for Verified Answer Diff with CSP style nonce (N-03)
  useEffect(() => {
    const container = mergeHostRef.current;
    if (!container || !showAnswerDiff || !currentStep) return;

    const commonExtensions = [
      ...getCodeMirrorCSPExtensions(),
      lineNumbers(),
      markdown(),
      syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
      EditorView.editable.of(false),
      EditorState.readOnly.of(true),
      EditorView.lineWrapping,
    ];
    const mv = new MergeView({
      parent: container,
      a: {
        doc: starterDraft,
        extensions: commonExtensions,
      },
      b: {
        doc: currentStep.verifiedAnswer,
        extensions: commonExtensions,
      },
      highlightChanges: true,
      gutter: true,
    });
    mergeViewRef.current = mv;

    return () => {
      mv.destroy();
      mergeViewRef.current = null;
    };
  }, [showAnswerDiff, starterDraft, currentStep]);

  const handleRunGradedCheck = async () => {
    if (!activeWorkshop || !currentStep) return;
    setCheckBusy(true);
    try {
      const res = await onCheckStep(
        activeWorkshop.workshopId,
        currentStep.stepId,
        starterDraft,
        approveTools,
      );
      if (res) {
        setCheckResult(res);
      }
    } finally {
      setCheckBusy(false);
    }
  };

  const stepHints = currentStep?.hints ?? [];
  const activeTourStep = ONBOARDING_TOUR_STEPS[tourStepIdx];

  return (
    <div className="main-stage" data-testid="tutorials-view">
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">
            Model-Tagged Interactive Tutorials (F-45, F-46)
          </h2>
          <span className="type-micro mono muted">
            untrusted data rules: no private/ · no mcp_servers · no plugin auto-install
          </span>
        </div>
        <button
          type="button"
          className="btn btn-sm btn-primary"
          onClick={() => {
            setTourStepIdx(0);
            setTourOpen((v) => !v);
          }}
        >
          <span>{tourOpen ? "Close UI Tour" : "Start Guided UI Tour (F-46)"}</span>
        </button>
      </div>

      {/* Guided Onboarding UI Tour Overlay (F-46) */}
      {tourOpen && activeTourStep && (
        <div className="stage-header" data-testid="onboarding-ui-tour">
          <div className="tour-banner">
            <div className="row-between">
              <strong className="type-heading">
                Guided Tour ({tourStepIdx + 1}/{ONBOARDING_TOUR_STEPS.length}):{" "}
                {activeTourStep.title} ({activeTourStep.shortcut})
              </strong>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => setTourOpen(false)}
              >
                <span>Dismiss</span>
              </button>
            </div>
            <p className="prose">{activeTourStep.summary}</p>
            <div className="row-between">
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={tourStepIdx === 0}
                  onClick={() => setTourStepIdx((i) => Math.max(0, i - 1))}
                >
                  <span>Previous</span>
                </button>
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={tourStepIdx >= ONBOARDING_TOUR_STEPS.length - 1}
                  onClick={() =>
                    setTourStepIdx((i) =>
                      Math.min(ONBOARDING_TOUR_STEPS.length - 1, i + 1),
                    )
                  }
                >
                  <span>Next Step</span>
                </button>
              </div>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => onNavigateZone(activeTourStep.zone)}
              >
                <span>Open Zone ({activeTourStep.shortcut})</span>
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Multi-Workshop Switcher & Layer Filter Bar */}
      <div className="filter-bar">
        <div className="filter-group">
          {workshops.length > 0 && (
            <select
              aria-label="Select tutorial workshop"
              className="select-control select-compact mono"
              value={activeWorkshop?.workshopId ?? ""}
              onChange={(e) => setSelectedWorkshopId(e.target.value)}
            >
              {workshops.map((w) => (
                <option key={w.workshopId} value={w.workshopId}>
                  {w.name} ({w.steps.length} steps)
                </option>
              ))}
            </select>
          )}
          <span className="type-micro muted">Layer Tag:</span>
          {(["all", "common", "vendor", "model"] as const).map((layer) => (
            <button
              key={layer}
              type="button"
              className={`filter-chip mono${layerFilter === layer ? " active" : ""}`}
              onClick={() => setLayerFilter(layer)}
            >
              {layer}
            </button>
          ))}
        </div>
        {activeWorkshop && (
          <span className="type-micro mono muted">
            {activeWorkshop.name} · commit{" "}
            {activeWorkshop.commitSha
              ? activeWorkshop.commitSha.slice(0, 10)
              : "local"}
          </span>
        )}
      </div>

      <div className="stage-scroll stack-md">
        {/* Workshop Step Selector & Active Step */}
        <div className="split-2">
          <section className="stack-sm">
            <h3 className="type-heading">
              Workshop Steps ({filteredSteps.length})
            </h3>
            {filteredSteps.length === 0 ? (
              <div className="empty-state-box">
                <p className="prose">
                  No workshops loaded yet. Import a local workshop folder or a
                  40-hex commit-pinned Git tutorial repository below.
                </p>
              </div>
            ) : (
              <div className="flat-list">
                {filteredSteps.map((step) => (
                  <button
                    key={step.stepId}
                    type="button"
                    className={`flat-row${
                      currentStep?.stepId === step.stepId ? " active" : ""
                    }`}
                    onClick={() => setSelectedStepId(step.stepId)}
                  >
                    <span className="flat-row-label">
                      <span className="mono type-micro muted">
                        [{step.layer}]{" "}
                      </span>
                      {step.title}
                    </span>
                    <span className="mono type-micro">
                      {step.status === "passed"
                        ? "pass"
                        : step.status === "failed"
                          ? "retry"
                          : step.targetModel}
                    </span>
                  </button>
                ))}
              </div>
            )}

            {/* Commit-Pinned Git / Local Workshop Loader */}
            <div className="hairline-row stack-sm">
              <h3 className="type-heading">
                Import Workshop (Commit-Pinned Git / Local)
              </h3>
              <input
                type="text"
                className="input-control"
                placeholder="Local workshop folder or Git URL"
                value={importPath}
                onChange={(e) => setImportPath(e.target.value)}
              />
              <input
                type="text"
                className="input-control mono"
                placeholder="40-hex commit SHA (required for Git)"
                value={importCommit}
                onChange={(e) => setImportCommit(e.target.value)}
              />
              <button
                type="button"
                className="btn btn-sm"
                disabled={!importPath.trim() || importBusy}
                onClick={() => {
                  const trimmed = importPath.trim();
                  if (!trimmed) return;
                  setImportBusy(true);
                  const isGit =
                    trimmed.includes("://") || trimmed.startsWith("git@");
                  void onImportWorkshop({
                    localPath: isGit ? undefined : trimmed,
                    gitUrl: isGit ? trimmed : undefined,
                    commitSha: importCommit.trim() || undefined,
                  })
                    .then((ws) => {
                      if (ws) {
                        setSelectedWorkshopId(ws.workshopId);
                        setImportPath("");
                        setImportCommit("");
                      }
                    })
                    .finally(() => setImportBusy(false));
                }}
              >
                <span>
                  {importBusy ? "Importing..." : "Import Isolated Workshop"}
                </span>
              </button>
            </div>
          </section>

          {/* CodeMirror 6 Starter Editor, Hints, Real Server Graded Check & MergeView Answer Diff */}
          {currentStep && (
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">{currentStep.title}</h3>
                <span className="mono type-micro muted">
                  {currentStep.layer} · {currentStep.targetModel}
                </span>
              </div>
              <p className="prose">{currentStep.instructions}</p>

              {/* Progressive Hints Disclosure */}
              {stepHints.length > 0 && (
                <div className="ui-card stack-sm">
                  <div className="row-between">
                    <span className="type-micro muted">
                      Hints ({revealedHintsCount}/{stepHints.length} shown)
                    </span>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={revealedHintsCount >= stepHints.length}
                      onClick={() => setRevealedHintsCount((c) => c + 1)}
                    >
                      <span>Reveal Next Hint</span>
                    </button>
                  </div>
                  {stepHints.slice(0, revealedHintsCount).map((hint, idx) => (
                    <p key={idx} className="prose">
                      Hint {idx + 1}: {hint}
                    </p>
                  ))}
                </div>
              )}

              <div className="sandbox-frame-wrap">
                <div className="sandbox-frame-head">
                  <span>Starter Prompt Editor (CodeMirror 6 · run_kind = tutorial)</span>
                  <span>{starterDraft.split("\n").length} lines</span>
                </div>
                <div
                  ref={editorHostRef}
                  className="cm-host"
                  data-testid="tutorial-cm6-editor"
                />
              </div>

              {currentStep.toolsRequested.length > 0 && (
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={approveTools}
                    onChange={(e) => setApproveTools(e.target.checked)}
                  />
                  <span>
                    Explicitly approve step tools:{" "}
                    <span className="mono">
                      {currentStep.toolsRequested.join(", ")}
                    </span>
                  </span>
                </label>
              )}

              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={
                    checkBusy ||
                    (currentStep.toolsRequested.length > 0 && !approveTools)
                  }
                  onClick={() => void handleRunGradedCheck()}
                >
                  <span>
                    {checkBusy ? "Checking in Isolated Slot..." : "Run Graded Check"}
                  </span>
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => setShowAnswerDiff((v) => !v)}
                >
                  <span>
                    {showAnswerDiff
                      ? "Hide Verified Answer Diff"
                      : "Show Verified Answer Diff"}
                  </span>
                </button>
              </div>

              {/* REAL Server StepCheckResult Breakdown */}
              {checkResult && (
                <div
                  className="ui-card stack-sm"
                  data-severity={checkResult.passed ? "success" : "warn"}
                  data-testid="tutorial-check-result"
                >
                  <div className="row-between">
                    <strong>
                      Server Check: {checkResult.passed ? "PASSED" : "NEEDS REVISION"}{" "}
                      ({checkResult.status})
                    </strong>
                    <span className="mono type-micro muted">
                      cost ${checkResult.totalCostUsd.toFixed(4)}
                    </span>
                  </div>

                  {checkResult.feedback.length > 0 && (
                    <div className="stack-sm">
                      {checkResult.feedback.map((fb, idx) => (
                        <p key={idx} className="prose">
                          {fb}
                        </p>
                      ))}
                    </div>
                  )}

                  {checkResult.diagnostics.length > 0 && (
                    <div className="stack-sm">
                      <span className="type-micro muted">
                        Structural Diagnostics ({checkResult.diagnostics.length})
                      </span>
                      {checkResult.diagnostics.map((d, idx) => (
                        <div key={idx} className="mono type-micro">
                          [{d.severity}] {d.code} ({d.file}:{d.line}): {d.message}
                        </div>
                      ))}
                    </div>
                  )}

                  {checkResult.caseResults.map((cr, idx) => (
                    <div key={idx} className="hairline-row stack-sm">
                      <div className="row-between mono type-micro">
                        <strong>
                          Case {cr.caseId.slice(0, 10)} ({cr.runKind})
                        </strong>
                        <span
                          className={`badge-mono ${cr.passed ? "pass" : "fail"}`}
                        >
                          {cr.status}
                        </span>
                      </div>
                      {cr.graderResults.map((gr, gIdx) => (
                        <div key={gIdx} className="row-between type-micro mono">
                          <span>
                            {gr.graderId}: {gr.reason}
                          </span>
                          <span
                            className={`badge-mono ${
                              gr.result === "pass" ? "pass" : "fail"
                            }`}
                          >
                            {gr.result}
                          </span>
                        </div>
                      ))}
                    </div>
                  ))}
                </div>
              )}

              {/* Real CodeMirror 6 MergeView Verified Answer Diff */}
              {showAnswerDiff && (
                <div className="sandbox-frame-wrap">
                  <div className="sandbox-frame-head">
                    <span>Verified Answer Diff (Your Draft ↔ Reference Answer)</span>
                    <span>@codemirror/merge</span>
                  </div>
                  <div
                    ref={mergeHostRef}
                    className="cm-host cm-merge-host"
                    data-testid="tutorial-answer-merge-view"
                  />
                </div>
              )}
            </section>
          )}
        </div>

        {/* F-46: Export Shareable Experiment to Tutorial Step */}
        <section className="hairline-row stack-sm">
          <h3 className="type-heading">
            Export Verified Experiment to Tutorial Step (F-46)
          </h3>
          {projectDataClass !== "shareable" ? (
            <div className="banner-notice warn">
              Current project is{" "}
              <span className="mono">{projectDataClass}</span>. Only{" "}
              <span className="mono">shareable</span> experiments can be exported
              into reusable learning workshops (D-15).
            </div>
          ) : null}
          <div className="row-inline">
            <input
              type="text"
              className="input-control"
              value={exportTitle}
              onChange={(e) => setExportTitle(e.target.value)}
              placeholder="Tutorial step title"
            />
            <button
              type="button"
              className="btn"
              disabled={
                exportBusy ||
                projectDataClass !== "shareable" ||
                !activeExperimentId
              }
              onClick={() => {
                if (!activeExperimentId) return;
                setExportBusy(true);
                void onExportExperimentStep(
                  activeExperimentId,
                  exportTitle.trim() || "Exported Step",
                ).finally(() => setExportBusy(false));
              }}
            >
              <span>
                {exportBusy ? "Exporting..." : "Export Experiment Step"}
              </span>
            </button>
          </div>
        </section>
      </div>
    </div>
  );
};
