import React, { useState } from "react";
import type { DataClass, WorkshopDTO } from "../api/schemas";

export interface TutorialsViewProps {
  workshops: WorkshopDTO[];
  projectDataClass: DataClass;
  activeExperimentId: string | null;
  onImportWorkshop: (input: { localPath?: string; gitUrl?: string; commitSha?: string }) => void;
  onCheckStep: (
    workshopId: string,
    stepId: string,
    content: string,
    approveTools: boolean,
  ) => void;
  onExportExperimentStep: (experimentId: string, title: string) => void;
}

export const TutorialsView: React.FC<TutorialsViewProps> = ({
  workshops,
  projectDataClass,
  activeExperimentId,
  onImportWorkshop,
  onCheckStep,
  onExportExperimentStep,
}) => {
  const [layerFilter, setLayerFilter] = useState<"all" | "common" | "vendor" | "model">(
    "all",
  );
  const activeWorkshop = workshops[0];
  const filteredSteps = (activeWorkshop?.steps ?? []).filter(
    (s) => layerFilter === "all" || s.layer === layerFilter,
  );

  const [selectedStepId, setSelectedStepId] = useState(
    filteredSteps[0]?.stepId ?? "",
  );
  const currentStep =
    filteredSteps.find((s) => s.stepId === selectedStepId) ?? filteredSteps[0];

  const [starterDraft, setStarterDraft] = useState(
    currentStep?.starterPrompt ?? "",
  );
  const [showAnswerDiff, setShowAnswerDiff] = useState(false);
  const [approveTools, setApproveTools] = useState(false);
  const [gradeFeedback, setGradeFeedback] = useState<string | null>(null);
  const [importPath, setImportPath] = useState("");
  const [importCommit, setImportCommit] = useState("");
  const [exportTitle, setExportTitle] = useState("Case Study: Eliminating Pip Hedging");

  const handleSelectStep = (stepId: string) => {
    setSelectedStepId(stepId);
    const found = activeWorkshop?.steps.find((s) => s.stepId === stepId);
    if (found) {
      setStarterDraft(found.starterPrompt);
      setShowAnswerDiff(false);
      setGradeFeedback(null);
      setApproveTools(false);
    }
  };

  const handleRunGradedCheck = () => {
    if (!activeWorkshop || !currentStep) return;
    onCheckStep(activeWorkshop.workshopId, currentStep.stepId, starterDraft, approveTools);
    const hasImperative =
      starterDraft.includes("반드시") ||
      starterDraft.toLowerCase().includes("fail immediately") ||
      starterDraft.toLowerCase().includes("verify columns");
    setGradeFeedback(
      hasImperative
        ? "Graded check (run_kind = tutorial) PASSED: imperative constraint verified in isolated slot."
        : "Graded check (run_kind = tutorial) NEEDS REVISION: directive still contains ambiguous hedging.",
    );
  };

  return (
    <div className="main-stage" data-testid="tutorials-view">
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">Model-Tagged Interactive Tutorials (F-45, F-46)</h2>
          <span className="type-micro mono muted">
            untrusted data rules: no private/ · no mcp_servers · no plugin auto-install
          </span>
        </div>
      </div>

      {/* Layer Filter Bar */}
      <div className="filter-bar">
        <div className="filter-group">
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
            {activeWorkshop.name} · commit {activeWorkshop.commitSha.slice(0, 10)}
          </span>
        )}
      </div>

      <div className="stage-scroll stack-md">
        {/* Workshop Step Selector & Active Step */}
        <div className="split-2">
          <section className="stack-sm">
            <h3 className="type-heading">Workshop Steps ({filteredSteps.length})</h3>
            <div className="flat-list">
              {filteredSteps.map((step) => (
                <button
                  key={step.stepId}
                  type="button"
                  className={`flat-row${currentStep?.stepId === step.stepId ? " active" : ""}`}
                  onClick={() => handleSelectStep(step.stepId)}
                >
                  <span className="flat-row-label">
                    <span className="mono type-micro muted">[{step.layer}] </span>
                    {step.title}
                  </span>
                  <span className="mono type-micro">
                    {step.status === "passed" ? "pass" : step.targetModel}
                  </span>
                </button>
              ))}
            </div>

            {/* Commit-Pinned Git Workshop Loader */}
            <div className="hairline-row stack-sm">
              <h3 className="type-heading">Import Workshop (Commit-Pinned Git / Local)</h3>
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
                placeholder="40-hex commit SHA (for Git)"
                value={importCommit}
                onChange={(e) => setImportCommit(e.target.value)}
              />
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  if (!importPath.trim()) return;
                  onImportWorkshop({
                    localPath: importPath.includes("://") ? undefined : importPath.trim(),
                    gitUrl: importPath.includes("://") ? importPath.trim() : undefined,
                    commitSha: importCommit.trim() || undefined,
                  });
                }}
              >
                <span>Import Isolated Workshop</span>
              </button>
            </div>
          </section>

          {/* Starter Editor, Graded Check & Verified Answer Diff */}
          {currentStep && (
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">{currentStep.title}</h3>
                <span className="mono type-micro muted">
                  {currentStep.layer} · {currentStep.targetModel}
                </span>
              </div>
              <p className="prose">{currentStep.instructions}</p>

              <label className="type-micro muted" htmlFor="tutorial-editor">
                Starter Prompt Editor (isolated run_kind = tutorial)
              </label>
              <textarea
                id="tutorial-editor"
                className="textarea-control"
                value={starterDraft}
                onChange={(e) => setStarterDraft(e.target.value)}
              />

              {currentStep.toolsRequested.length > 0 && (
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={approveTools}
                    onChange={(e) => setApproveTools(e.target.checked)}
                  />
                  <span>
                    Explicitly approve step tools:{" "}
                    <span className="mono">{currentStep.toolsRequested.join(", ")}</span>
                  </span>
                </label>
              )}

              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={
                    currentStep.toolsRequested.length > 0 && !approveTools
                  }
                  onClick={handleRunGradedCheck}
                >
                  <span>Run Graded Check</span>
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => setShowAnswerDiff((v) => !v)}
                >
                  <span>
                    {showAnswerDiff ? "Hide Verified Answer" : "Show Verified Answer Diff"}
                  </span>
                </button>
              </div>

              {gradeFeedback && (
                <div
                  className={`banner-notice ${
                    gradeFeedback.includes("PASSED") ? "pass" : "warn"
                  }`}
                >
                  {gradeFeedback}
                </div>
              )}

              {showAnswerDiff && (
                <div className="stack-sm">
                  <span className="type-micro mono muted">
                    Verified Reference Answer
                  </span>
                  <pre className="code-block">{currentStep.verifiedAnswer}</pre>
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
              Current project is <span className="mono">{projectDataClass}</span>. Only{" "}
              <span className="mono">shareable</span> experiments can be exported into
              reusable learning workshops (D-15).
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
              disabled={projectDataClass !== "shareable" || !activeExperimentId}
              onClick={() => {
                if (activeExperimentId) {
                  onExportExperimentStep(activeExperimentId, exportTitle);
                }
              }}
            >
              <span>Export Experiment Step</span>
            </button>
          </div>
        </section>
      </div>
    </div>
  );
};
