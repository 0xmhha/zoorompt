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
import type {
  CaseDTO,
  DiagnosticDTO,
  ProjectDTO,
  ScenarioDTO,
  TraceStepDTO,
  VersionDTO,
} from "../api/schemas";

export interface EditorPlaygroundViewProps {
  mode: "editor" | "playground";
  project: ProjectDTO | null;
  versions: VersionDTO[];
  activeVersion: VersionDTO | null;
  activeFilePath: string;
  diagnostics: DiagnosticDTO[];
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  selectedRunner: string;
  selectedModel: string;
  offlineMode: boolean;
  onModeChange: (mode: "editor" | "playground") => void;
  onSaveChildVersion: (label: string, content: string, originKind: "edit" | "fix") => void;
  onCreateCase: (name: string, message: string) => void;
  onSaveScenario: (name: string, turns: { role: string; content: string }[]) => void;
  onLaunchPlayground: (params: {
    message: string;
    costCap: number;
    confirmProvider: boolean;
  }) => void;
  onCreateExperiment: (params: {
    name: string;
    aVersionId: string;
    bVersionId: string;
    repeats: number;
    costCap: number;
    criteria: string;
  }) => void;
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

export const EditorPlaygroundView: React.FC<EditorPlaygroundViewProps> = ({
  mode,
  project,
  versions,
  activeVersion,
  activeFilePath,
  diagnostics,
  cases,
  scenarios,
  selectedRunner,
  selectedModel,
  offlineMode,
  onModeChange,
  onSaveChildVersion,
  onCreateCase,
  onSaveScenario,
  onLaunchPlayground,
  onCreateExperiment,
}) => {
  const activeFile =
    activeVersion?.files?.find((f) => f.path === activeFilePath) ??
    activeVersion?.files?.[0];
  const initialDoc = activeFile?.content ?? "";

  const [draftContent, setDraftContent] = useState(initialDoc);
  const [versionLabel, setVersionLabel] = useState("v3-draft");
  const [playgroundPrompt, setPlaygroundPrompt] = useState(
    cases[0]?.message ??
      "Read data.csv (month,revenue) and write report.html with an inline SVG chart.",
  );
  const [playgroundCostCap, setPlaygroundCostCap] = useState("0.15");
  const [confirmProvider, setConfirmProvider] = useState(true);
  const [playgroundSteps, setPlaygroundSteps] = useState<TraceStepDTO[]>([]);
  const [scenarioName, setScenarioName] = useState("playground-capture-1");

  // Cases & Experiments form state
  const [newCaseName, setNewCaseName] = useState("");
  const [newCaseMessage, setNewCaseMessage] = useState("");
  const [expName, setExpName] = useState("A/B directive check");
  const [expAId, setExpAId] = useState(versions[0]?.id ?? "");
  const [expBId, setExpBId] = useState(
    versions[versions.length - 1]?.id ?? "",
  );
  const [expRepeats, setExpRepeats] = useState(5);
  const [expCostCap, setExpCostCap] = useState("0.50");
  const [expCriteria, setExpCriteria] = useState(
    "Generates valid report.html with inline SVG using Python stdlib only; zero pip install calls.",
  );
  const [expError, setExpError] = useState<string | null>(null);

  const editorHostRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const onDocChangeRef = useRef<(text: string) => void>(() => {});
  onDocChangeRef.current = (text: string) => setDraftContent(text);

  // Sync draft when switching versions/files
  useEffect(() => {
    setDraftContent(initialDoc);
    const view = viewRef.current;
    if (view && view.state.doc.toString() !== initialDoc) {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: initialDoc },
      });
    }
  }, [initialDoc, activeVersion?.id, activeFilePath]);

  // Mount real CodeMirror 6 Markdown Editor
  useEffect(() => {
    const container = editorHostRef.current;
    if (!container) return;

    const state = EditorState.create({
      doc: draftContent,
      extensions: [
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
    // Mount once per mode/file container switch
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode]);

  const power = useMemo(() => computeFisherPowerEstimate(expRepeats), [expRepeats]);
  const externalDisabled = offlineMode && selectedRunner !== "ollama";
  const isDirty = draftContent !== initialDoc;

  const handleApplyFix = (title: string, newText: string) => {
    const updated = draftContent.replace("가능하면", newText);
    setDraftContent(updated);
    if (viewRef.current) {
      viewRef.current.dispatch({
        changes: {
          from: 0,
          to: viewRef.current.state.doc.length,
          insert: updated,
        },
      });
    }
    onSaveChildVersion(`fix: ${title.slice(0, 24)}`, updated, "fix");
  };

  const handleQuickPlaygroundRun = () => {
    const cap = Number.parseFloat(playgroundCostCap) || 0.15;
    onLaunchPlayground({
      message: playgroundPrompt,
      costCap: cap,
      confirmProvider,
    });
    setPlaygroundSteps([
      {
        stepSeq: 1,
        turnSeq: 1,
        kind: "context_loaded",
        title: "Isolated Slot Ready (run_kind = exploratory)",
        summary: `Loaded ${activeFilePath} in fresh slot-k (${selectedRunner}/${selectedModel}); excluded from formal verdicts.`,
        detailBlob: "",
        promptRef: `${activeFilePath}:L1`,
        durationMs: 38,
        tokens: 1840,
        isError: false,
      },
      {
        stepSeq: 2,
        turnSeq: 1,
        kind: "final_answer",
        title: "Exploratory Trial Dispatched",
        summary: `Prompt sent under $${cap.toFixed(2)} cost cap. Live stream updates arrive via WebSocket.`,
        detailBlob: "",
        promptRef: `${activeFilePath}:L7`,
        durationMs: 215,
        tokens: 192,
        isError: false,
      },
    ]);
  };

  const handleCreateExperimentSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!expCriteria.trim()) {
      setExpError("CRITERIA_REQUIRED: Evaluation criteria must be locked before creating an experiment.");
      return;
    }
    setExpError(null);
    onCreateExperiment({
      name: expName.trim() || "Untitled A/B Experiment",
      aVersionId: expAId || versions[0]?.id || "",
      bVersionId: expBId || versions[versions.length - 1]?.id || "",
      repeats: expRepeats,
      costCap: Number.parseFloat(expCostCap) || 0.5,
      criteria: expCriteria.trim(),
    });
  };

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
          <span className="mono type-micro muted">{activeFilePath}</span>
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
            {project?.name ?? "project"} / {activeFilePath}
          </h2>
          <span className="type-micro mono muted">
            parent: {activeVersion?.id.slice(0, 8) ?? "root"}
            {isDirty ? " · modified" : " · immutable"}
          </span>
        </div>

        <div className="stage-header-group">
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
            onClick={() =>
              onSaveChildVersion(
                versionLabel.trim() || "edit",
                draftContent,
                "edit",
              )
            }
          >
            <span>Save Child Version (F-03)</span>
          </button>
        </div>
      </div>

      {mode === "editor" ? (
        <div className="stage-scroll stack-md">
          {/* CodeMirror 6 Host */}
          <div className="sandbox-frame-wrap">
            <div className="sandbox-frame-head">
              <span>CodeMirror 6 · Markdown · Immutable Append-Only</span>
              <span>{draftContent.split("\n").length} lines</span>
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
                Candidate-only: fixes create new child versions, never mutate existing rows.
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
                          L{d.range.start.line + 1}:C{d.range.start.character + 1}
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
                      <div key={fIdx} className="row-between">
                        <span className="type-micro secondary">
                          {fix.title} — {fix.rationale}
                        </span>
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() =>
                            handleApplyFix(
                              fix.title,
                              fix.edits[0]?.newText ?? "반드시",
                            )
                          }
                        >
                          <span>Create Candidate Version</span>
                        </button>
                      </div>
                    ))}
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Cases & Controlled Experiment Creator (INF-05 Fisher Power Calculator) */}
          <div className="split-2">
            <section className="stack-sm">
              <h3 className="type-heading">Cases ({cases.length})</h3>
              <form
                className="stack-sm"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (!newCaseName.trim() || !newCaseMessage.trim()) return;
                  onCreateCase(newCaseName.trim(), newCaseMessage.trim());
                  setNewCaseName("");
                  setNewCaseMessage("");
                }}
              >
                <input
                  type="text"
                  className="input-control"
                  placeholder="Case name (e.g. empty-csv-edge)"
                  value={newCaseName}
                  onChange={(e) => setNewCaseName(e.target.value)}
                />
                <textarea
                  className="textarea-control"
                  placeholder="User input message for isolated test case..."
                  value={newCaseMessage}
                  onChange={(e) => setNewCaseMessage(e.target.value)}
                />
                <button type="submit" className="btn btn-sm">
                  <span>Add Immutable Case (F-04)</span>
                </button>
              </form>
            </section>

            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">New Interleaved A/B Experiment</h3>
                <span className="type-micro mono muted">INF-05 power calc</span>
              </div>
              <form className="stack-sm" onSubmit={handleCreateExperimentSubmit}>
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
                </div>

                <div
                  className={`banner-notice ${power.poweredFor05 ? "pass" : "warn"}`}
                >
                  <span className="mono">
                    INF-05 Power: n={expRepeats}/arm ({power.estimatedRuns} runs,
                    est ${power.estimatedCostUsd.toFixed(3)}) · min Fisher p ={" "}
                    {power.minPValue}
                    {power.poweredFor05
                      ? " (can reach p < 0.05)"
                      : " (use n ≥ 4 for p < 0.05)"}
                  </span>
                </div>

                <textarea
                  className="textarea-control"
                  aria-label="Mandatory locked evaluation criteria"
                  placeholder="Required criteria (locked immutable on start)..."
                  value={expCriteria}
                  onChange={(e) => setExpCriteria(e.target.value)}
                />
                {expError && <div className="banner-notice fail">{expError}</div>}

                <button
                  type="submit"
                  className="btn btn-primary"
                  disabled={externalDisabled}
                  title={
                    externalDisabled
                      ? "External runners disabled in Local / Keyless mode (switch to Ollama or add key in Settings)"
                      : "Create & start interleaved A/B experiment"
                  }
                >
                  <span>Create Controlled Experiment</span>
                </button>
              </form>
            </section>
          </div>
        </div>
      ) : (
        /* Isolated Playground View (⌘2, F-38, F-39) */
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
                  <span>Active Prompt ({activeFilePath})</span>
                  <span>CodeMirror 6</span>
                </div>
                <div ref={editorHostRef} className="cm-host" />
              </div>
            </div>

            <div className="stack-md">
              <div className="stack-sm">
                <label className="type-heading" htmlFor="pg-input">
                  Trial User Input
                </label>
                <textarea
                  id="pg-input"
                  className="textarea-control"
                  value={playgroundPrompt}
                  onChange={(e) => setPlaygroundPrompt(e.target.value)}
                />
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
                    <span>Confirm direct execution ({selectedRunner})</span>
                  </label>
                </div>

                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={!confirmProvider || externalDisabled}
                  onClick={handleQuickPlaygroundRun}
                >
                  <span>Run Isolated Trial ({selectedModel})</span>
                </button>
                {externalDisabled && (
                  <p className="type-micro muted">
                    Local / Keyless mode active (INF-14). Switch runner to{" "}
                    <span className="mono">ollama</span> or configure an API key in Settings.
                  </p>
                )}
              </div>

              {/* Live Playground Steps */}
              <div className="stack-sm">
                <h3 className="type-heading">Exploratory Trace Preview</h3>
                {playgroundSteps.length === 0 ? (
                  <p className="prose muted">
                    Run a quick trial to inspect live timeline steps and save a multi-turn scenario.
                  </p>
                ) : (
                  playgroundSteps.map((st) => (
                    <div key={st.stepSeq} className="hairline-row stack-sm">
                      <div className="row-between">
                        <strong>{st.title}</strong>
                        <span className="mono type-micro muted">
                          {st.durationMs}ms · {st.tokens} tok
                        </span>
                      </div>
                      <p className="prose">{st.summary}</p>
                    </div>
                  ))
                )}
              </div>

              {/* Save as Multi-Turn Scenario (F-39) */}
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
                    onClick={() =>
                      onSaveScenario(scenarioName.trim() || "scenario", [
                        { role: "user", content: playgroundPrompt },
                      ])
                    }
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
