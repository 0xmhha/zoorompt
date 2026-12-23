import React, { useState } from "react";
import type {
  AnalysisDTO,
  CandidateFixDTO,
  ClaimDTO,
  DataClass,
  ExperimentSummaryDTO,
  GuideComposeResponseDTO,
  GuideEntryDTO,
  InstalledPluginDTO,
  LensDefinitionDTO,
  ReviewDTO,
  RuleEvidenceSummaryDTO,
  RunContextLedgerDTO,
  RunDetailDTO,
  TraceStepDTO,
  UICardDTO,
} from "../api/schemas";
import type { EffortLevel, InspectorTab } from "../state/workspaceReducer";
import { ContextLedgerPanel } from "./ContextLedgerPanel";
import { DeclarativeUICards } from "./DeclarativeUICards";

export interface RightInspectorProps {
  activeTab: InspectorTab;
  projectDataClass: DataClass;
  hasActiveProject: boolean;
  hasActiveVersion: boolean;
  activeExperimentId: string | null;
  experiments: ExperimentSummaryDTO[];
  contextLedger: RunContextLedgerDTO | null;
  activeRunDetail: RunDetailDTO | null;
  selectedStep: TraceStepDTO | null;
  guides: GuideEntryDTO[];
  composedGuides: GuideComposeResponseDTO | null;
  reviews: ReviewDTO[];
  lenses: LensDefinitionDTO[];
  analyses: AnalysisDTO[];
  claims: ClaimDTO[];
  installedPlugins: InstalledPluginDTO[];
  ruleEvidence: RuleEvidenceSummaryDTO | null;
  uiCards: UICardDTO[];
  selectedModel: string;
  selectedEffort: EffortLevel;
  offlineMode: boolean;
  onSelectTab: (tab: InspectorTab) => void;
  onJumpToPromptRef: (promptRef: string) => void;
  onAcceptCandidateFix: (
    fix: CandidateFixDTO,
    originKind: "fix" | "suggestion",
    originId?: string,
  ) => Promise<void> | void;
  onRegisterGuide: (input: {
    layer: string;
    sourceUrl: string;
    quote?: string;
    text: string;
  }) => Promise<void>;
  onImportGuidePack?: (installId: string) => Promise<void>;
  onComposeGuides: (targetModel: string) => Promise<void>;
  onRunReview: (input: {
    targetModel: string;
    reviewerModel: string;
    effort: EffortLevel;
    isLoopback: boolean;
    forceRefresh: boolean;
  }) => Promise<void>;
  onRegisterLens: (def: LensDefinitionDTO) => Promise<void>;
  onRunAnalysis: (input: {
    lensName: string;
    lensVersion: string;
    model: string;
    effort: EffortLevel;
    isLocalLoopback: boolean;
  }) => Promise<void>;
  onLinkClaimExperiment: (
    claimId: string,
    followupExperimentId: string,
    expectedWinner: "A" | "B",
  ) => Promise<void>;
  onLookupRuleEvidence: (pluginId: string, ruleId: string) => Promise<void>;
  onLinkRuleEvidence: (input: {
    pluginId: string;
    pluginVersionRef: string;
    ruleId: string;
    experimentId: string;
    claimId?: string;
    supportedArm: "A" | "B";
    direction: "supports" | "contradicts" | "withdrawn";
  }) => Promise<void>;
}

const TABS: { id: InspectorTab; label: string }[] = [
  { id: "context", label: "Context" },
  { id: "step", label: "Step" },
  { id: "review", label: "Review" },
  { id: "claims", label: "Analyse" },
  { id: "cards", label: "Cards" },
];

export const RightInspector: React.FC<RightInspectorProps> = ({
  activeTab,
  projectDataClass,
  hasActiveProject,
  hasActiveVersion,
  activeExperimentId,
  experiments,
  contextLedger,
  activeRunDetail,
  selectedStep,
  guides,
  composedGuides,
  reviews,
  lenses,
  analyses,
  claims,
  installedPlugins,
  ruleEvidence,
  uiCards,
  selectedModel,
  selectedEffort,
  offlineMode,
  onSelectTab,
  onJumpToPromptRef,
  onAcceptCandidateFix,
  onRegisterGuide,
  onImportGuidePack,
  onComposeGuides,
  onRunReview,
  onRegisterLens,
  onRunAnalysis,
  onLinkClaimExperiment,
  onLookupRuleEvidence,
  onLinkRuleEvidence,
}) => {
  // Guide Library & Review Form State
  const [showAddGuide, setShowAddGuide] = useState(false);
  const [guideLayer, setGuideLayer] = useState("common");
  const [guideSourceUrl, setGuideSourceUrl] = useState("");
  const [guideQuote, setGuideQuote] = useState("");
  const [guideText, setGuideText] = useState("");

  const [reviewTargetModel, setReviewTargetModel] = useState(selectedModel);
  const [reviewerModel, setReviewerModel] = useState(
    projectDataClass === "local-only" ? "llama3.2:latest" : selectedModel,
  );
  const [reviewEffort, setReviewEffort] = useState<EffortLevel>(selectedEffort);
  const [reviewLoopback, setReviewLoopback] = useState(
    projectDataClass === "local-only",
  );
  const [reviewForceRefresh, setReviewForceRefresh] = useState(false);
  const [reviewBusy, setReviewBusy] = useState(false);

  // Lens & Analysis Form State
  const [showAddLens, setShowAddLens] = useState(false);
  const [newLensName, setNewLensName] = useState("");
  const [newLensVersion, setNewLensVersion] = useState("v1");
  const [newLensQuestion, setNewLensQuestion] = useState("");

  const [selectedLensKey, setSelectedLensKey] = useState("");
  const [analysisModel, setAnalysisModel] = useState(
    projectDataClass === "local-only" ? "llama3.2:latest" : selectedModel,
  );
  const [analysisEffort, setAnalysisEffort] =
    useState<EffortLevel>(selectedEffort);
  const [analysisLoopback, setAnalysisLoopback] = useState(
    projectDataClass === "local-only",
  );
  const [analysisBusy, setAnalysisBusy] = useState(false);

  // Claim Link State
  const [linkExpByClaim, setLinkExpByClaim] = useState<Record<string, string>>({});
  const [linkWinnerByClaim, setLinkWinnerByClaim] = useState<
    Record<string, "A" | "B">
  >({});

  // Rule Evidence State
  const [evPluginId, setEvPluginId] = useState("");
  const [evRuleId, setEvRuleId] = useState("");
  const [evArm, setEvArm] = useState<"A" | "B">("B");
  const [evDirection, setEvDirection] = useState<
    "supports" | "contradicts" | "withdrawn"
  >("supports");

  const effectiveLens =
    lenses.find((l) => `${l.name}@${l.version}` === selectedLensKey) ?? lenses[0];

  const handleReviewSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!hasActiveProject || !hasActiveVersion) return;
    setReviewBusy(true);
    try {
      await onRunReview({
        targetModel: reviewTargetModel.trim() || selectedModel,
        reviewerModel: reviewerModel.trim() || selectedModel,
        effort: reviewEffort,
        isLoopback: reviewLoopback,
        forceRefresh: reviewForceRefresh,
      });
    } finally {
      setReviewBusy(false);
    }
  };

  const handleAnalysisSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeExperimentId || !effectiveLens) return;
    setAnalysisBusy(true);
    try {
      await onRunAnalysis({
        lensName: effectiveLens.name,
        lensVersion: effectiveLens.version,
        model: analysisModel.trim() || selectedModel,
        effort: analysisEffort,
        isLocalLoopback: analysisLoopback,
      });
    } finally {
      setAnalysisBusy(false);
    }
  };

  return (
    <aside className="inspector-pane" aria-label="Right inspector">
      <div className="inspector-tabs" role="tablist">
        {TABS.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={activeTab === t.id}
            className={`tab-btn${activeTab === t.id ? " active" : ""}`}
            onClick={() => onSelectTab(t.id)}
          >
            {t.label}
          </button>
        ))}
      </div>

      <div className="inspector-scroll">
        {activeTab === "context" && (
          <ContextLedgerPanel
            ledger={contextLedger}
            artifacts={activeRunDetail?.artifacts ?? []}
            runId={activeRunDetail?.id ?? contextLedger?.runId ?? null}
          />
        )}

        {activeTab === "step" && (
          <div className="stack-md">
            <h3 className="type-heading">Step Detail Drawer</h3>
            {!selectedStep ? (
              <p className="prose muted">
                Select any node in the Visual Decision Timeline (⌘3) to inspect
                timing, token footprint, and jump directly to the linked prompt line.
              </p>
            ) : (
              <div className="stack-sm">
                <div className="row-between">
                  <strong className="type-heading">{selectedStep.title}</strong>
                  <span
                    className={`dot ${selectedStep.isError ? "dot-fail" : "dot-pass"}`}
                  />
                </div>
                <p className="prose">{selectedStep.summary}</p>
                <div className="kv-grid">
                  <span className="kv-key">kind</span>
                  <span className="kv-val mono">{selectedStep.kind}</span>
                  <span className="kv-key">step / turn</span>
                  <span className="kv-val mono">
                    #{selectedStep.stepSeq} / T{selectedStep.turnSeq}
                  </span>
                  <span className="kv-key">duration</span>
                  <span className="kv-val mono">{selectedStep.durationMs}ms</span>
                  <span className="kv-key">tokens</span>
                  <span className="kv-val mono">
                    {selectedStep.tokens.toLocaleString()}
                  </span>
                  <span className="kv-key">detailBlob</span>
                  <span className="kv-val mono">
                    {selectedStep.detailBlob
                      ? selectedStep.detailBlob.slice(0, 14)
                      : "—"}
                  </span>
                </div>
                {selectedStep.promptRef && (
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    onClick={() => onJumpToPromptRef(selectedStep.promptRef)}
                  >
                    <span>Jump to {selectedStep.promptRef}</span>
                  </button>
                )}
              </div>
            )}
          </div>
        )}

        {activeTab === "review" && (
          <div className="stack-md">
            {/* Guide Library (F-16) */}
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  Guide Library ({guides.length})
                </h3>
                <div className="row-inline">
                  {onImportGuidePack &&
                    installedPlugins
                      .filter(
                        (p) =>
                          p.status === "approved" &&
                          p.extensionPoints.includes("guidePack"),
                      )
                      .map((gp) => (
                        <button
                          key={gp.installId}
                          type="button"
                          className="btn btn-sm"
                          onClick={() => void onImportGuidePack(gp.installId)}
                        >
                          <span>Import Pack: {gp.name}</span>
                        </button>
                      ))}
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() =>
                      void onComposeGuides(reviewTargetModel || selectedModel)
                    }
                  >
                    <span>Compose</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => setShowAddGuide((v) => !v)}
                  >
                    <span>{showAddGuide ? "Close" : "+ Guide"}</span>
                  </button>
                </div>
              </div>

              {showAddGuide && (
                <form
                  className="ui-card stack-sm"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!guideText.trim()) return;
                    void onRegisterGuide({
                      layer: guideLayer.trim() || "common",
                      sourceUrl: guideSourceUrl.trim(),
                      quote: guideQuote.trim() || undefined,
                      text: guideText.trim(),
                    }).then(() => {
                      setGuideQuote("");
                      setGuideText("");
                      setShowAddGuide(false);
                    });
                  }}
                >
                  <input
                    type="text"
                    className="input-control mono"
                    placeholder="Layer: common | vendor/anthropic | model/..."
                    value={guideLayer}
                    onChange={(e) => setGuideLayer(e.target.value)}
                  />
                  <input
                    type="text"
                    className="input-control"
                    placeholder="Source URL (optional provenance)"
                    value={guideSourceUrl}
                    onChange={(e) => setGuideSourceUrl(e.target.value)}
                  />
                  <input
                    type="text"
                    className="input-control"
                    placeholder="Verbatim quote (optional)"
                    value={guideQuote}
                    onChange={(e) => setGuideQuote(e.target.value)}
                  />
                  <textarea
                    className="textarea-control"
                    placeholder="Guide entry text..."
                    value={guideText}
                    onChange={(e) => setGuideText(e.target.value)}
                  />
                  <button type="submit" className="btn btn-sm btn-primary">
                    <span>Register Guide Entry</span>
                  </button>
                </form>
              )}

              {composedGuides && (
                <div className="banner-notice">
                  Composed <span className="mono">{composedGuides.entries.length}</span>{" "}
                  entries for <span className="mono">{composedGuides.guideSet.targetModel}</span>{" "}
                  (set <span className="mono">{composedGuides.guideSet.id.slice(0, 8)}</span>).
                </div>
              )}

              {guides.length === 0 ? (
                <p className="type-micro muted">
                  No guide entries registered yet. Register a common/vendor/model guide to ground reviews with verbatim citations.
                </p>
              ) : (
                <div className="flat-list">
                  {guides.slice(0, 6).map((g) => (
                    <div key={g.hash} className="hairline-row stack-sm">
                      <div className="row-between type-micro mono">
                        <strong>{g.layer}</strong>
                        <span className="muted">{g.hash.slice(0, 8)}</span>
                      </div>
                      <p className="type-micro secondary">{g.quote || g.text}</p>
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* Isolated Review Runner (F-17, F-18, F-19) */}
            <section className="hairline-row stack-sm">
              <h3 className="type-heading">Isolated Zero-Tool Review (F-17–F-19)</h3>
              <form className="stack-sm" onSubmit={(e) => void handleReviewSubmit(e)}>
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="Target model for guide composition"
                  placeholder="Target model (e.g. claude-sonnet-4-6)"
                  value={reviewTargetModel}
                  onChange={(e) => setReviewTargetModel(e.target.value)}
                />
                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control mono"
                    aria-label="Reviewer model"
                    placeholder="Reviewer model"
                    value={reviewerModel}
                    onChange={(e) => setReviewerModel(e.target.value)}
                  />
                  <select
                    aria-label="Reviewer effort"
                    className="select-control mono"
                    value={reviewEffort}
                    onChange={(e) =>
                      setReviewEffort(e.target.value as EffortLevel)
                    }
                  >
                    <option value="low">low</option>
                    <option value="medium">medium</option>
                    <option value="high">high</option>
                  </select>
                </div>
                <div className="row-between">
                  <label className="row-inline type-micro">
                    <input
                      type="checkbox"
                      checked={reviewLoopback}
                      onChange={(e) => setReviewLoopback(e.target.checked)}
                    />
                    <span>Loopback Ollama</span>
                  </label>
                  <label className="row-inline type-micro">
                    <input
                      type="checkbox"
                      checked={reviewForceRefresh}
                      onChange={(e) => setReviewForceRefresh(e.target.checked)}
                    />
                    <span>Bypass cache</span>
                  </label>
                </div>
                <button
                  type="submit"
                  className="btn btn-sm btn-primary"
                  disabled={
                    reviewBusy ||
                    !hasActiveProject ||
                    !hasActiveVersion ||
                    (offlineMode && !reviewLoopback)
                  }
                >
                  <span>{reviewBusy ? "Running Review..." : "Run Isolated Review"}</span>
                </button>
              </form>
            </section>

            {/* Real Persisted Reviews */}
            <section className="stack-sm">
              <h3 className="type-heading">Review History ({reviews.length})</h3>
              {reviews.length === 0 ? (
                <p className="prose muted">
                  No reviews recorded for this version yet.
                </p>
              ) : (
                reviews.map((rev) => (
                  <div key={rev.id} className="ui-card stack-sm">
                    <div className="row-between">
                      <span className="mono type-micro">
                        <strong>{rev.model}</strong> ({rev.effort || "default"})
                      </span>
                      <span className="row-inline">
                        {rev.cached && (
                          <span className="badge-mono pass">cache hit</span>
                        )}
                        <span className="mono type-micro muted">
                          ${rev.costUsd.toFixed(4)}
                        </span>
                      </span>
                    </div>
                    {rev.summary && <p className="prose">{rev.summary}</p>}
                    {rev.findings.map((f) => (
                      <div
                        key={`${f.reviewId}-${f.seq}`}
                        className="hairline-row stack-sm"
                      >
                        <div className="row-between">
                          <span className="row-inline">
                            <span
                              className={`dot ${
                                f.severity === "error"
                                  ? "dot-fail"
                                  : f.severity === "warning"
                                    ? "dot-warn"
                                    : "dot-focus"
                              }`}
                            />
                            <span className="mono type-micro">
                              {f.layer ?? "guide"}
                            </span>
                            {f.uncited && (
                              <span className="badge-mono warn">
                                uncited
                                {f.uncitedReason ? `: ${f.uncitedReason}` : ""}
                              </span>
                            )}
                          </span>
                          <span className="mono type-micro muted">
                            {f.file ? `${f.file}:` : ""}
                            {f.range}
                          </span>
                        </div>
                        <p className="prose">{f.message}</p>
                        {f.quotedSpan && (
                          <blockquote className="type-micro muted">
                            “{f.quotedSpan}”
                          </blockquote>
                        )}
                        {f.candidateFixes?.map((fix, fIdx) => (
                          <div key={fIdx} className="stack-sm">
                            {fix.securityFindings &&
                              fix.securityFindings.length > 0 && (
                                <div className="banner-notice fail">
                                  Security scan flagged{" "}
                                  {fix.securityFindings.length} finding(s) (N-11).
                                </div>
                              )}
                            <button
                              type="button"
                              className="btn btn-sm"
                              onClick={() =>
                                void onAcceptCandidateFix(fix, "fix", rev.id)
                              }
                            >
                              <span>Create Candidate Version: {fix.title}</span>
                            </button>
                          </div>
                        ))}
                      </div>
                    ))}
                  </div>
                ))
              )}
            </section>
          </div>
        )}

        {activeTab === "claims" && (
          <div className="stack-md">
            {/* Lens Registry & Multi-Model Analysis (F-20, F-21) */}
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  Lenses ({lenses.length}) &amp; Analysis
                </h3>
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => setShowAddLens((v) => !v)}
                >
                  <span>{showAddLens ? "Close" : "+ Lens"}</span>
                </button>
              </div>

              {showAddLens && (
                <form
                  className="ui-card stack-sm"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!newLensName.trim() || !newLensQuestion.trim()) return;
                    void onRegisterLens({
                      name: newLensName.trim(),
                      version: newLensVersion.trim() || "v1",
                      question: newLensQuestion.trim(),
                      focusKinds: ["modify", "add", "remove"],
                      inputSelector: {
                        includeVerdicts: true,
                        includeCleanedTraces: true,
                        includeBehaviourEvents: true,
                      },
                      outputSchema: { type: "object" },
                    }).then(() => {
                      setNewLensName("");
                      setNewLensQuestion("");
                      setShowAddLens(false);
                    });
                  }}
                >
                  <div className="row-inline">
                    <input
                      type="text"
                      className="input-control mono"
                      placeholder="Lens name"
                      value={newLensName}
                      onChange={(e) => setNewLensName(e.target.value)}
                    />
                    <input
                      type="text"
                      className="input-control mono"
                      placeholder="v1"
                      value={newLensVersion}
                      onChange={(e) => setNewLensVersion(e.target.value)}
                    />
                  </div>
                  <textarea
                    className="textarea-control"
                    placeholder="Analytical question for this lens..."
                    value={newLensQuestion}
                    onChange={(e) => setNewLensQuestion(e.target.value)}
                  />
                  <button type="submit" className="btn btn-sm btn-primary">
                    <span>Register Lens (F-20)</span>
                  </button>
                </form>
              )}

              {projectDataClass === "local-only" && (
                <div className="banner-notice warn">
                  <span className="mono">local-only</span> project: use Loopback
                  Ollama (<span className="mono">127.0.0.1:11434</span>) for zero-egress analysis.
                </div>
              )}

              <form
                className="stack-sm"
                onSubmit={(e) => void handleAnalysisSubmit(e)}
              >
                <select
                  aria-label="Analysis lens"
                  className="select-control mono"
                  value={
                    effectiveLens
                      ? `${effectiveLens.name}@${effectiveLens.version}`
                      : ""
                  }
                  onChange={(e) => setSelectedLensKey(e.target.value)}
                >
                  {lenses.length === 0 ? (
                    <option value="">No lenses registered</option>
                  ) : (
                    lenses.map((l) => (
                      <option
                        key={`${l.name}@${l.version}`}
                        value={`${l.name}@${l.version}`}
                      >
                        {l.name}@{l.version}
                      </option>
                    ))
                  )}
                </select>
                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control mono"
                    aria-label="Analyser model"
                    placeholder="Model (e.g. llama3.2:latest)"
                    value={analysisModel}
                    onChange={(e) => setAnalysisModel(e.target.value)}
                  />
                  <select
                    aria-label="Analyser effort"
                    className="select-control mono"
                    value={analysisEffort}
                    onChange={(e) =>
                      setAnalysisEffort(e.target.value as EffortLevel)
                    }
                  >
                    <option value="low">low</option>
                    <option value="medium">medium</option>
                    <option value="high">high</option>
                  </select>
                </div>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={analysisLoopback}
                    onChange={(e) => setAnalysisLoopback(e.target.checked)}
                  />
                  <span>Route to Loopback Ollama (local-only safe)</span>
                </label>
                <button
                  type="submit"
                  className="btn btn-sm btn-primary"
                  disabled={
                    analysisBusy ||
                    !activeExperimentId ||
                    !effectiveLens ||
                    (offlineMode && !analysisLoopback)
                  }
                >
                  <span>
                    {analysisBusy ? "Analysing..." : "Run Lens Analysis (F-21)"}
                  </span>
                </button>
              </form>
            </section>

            {/* Analyses & Candidate Suggestions (F-21, F-23) */}
            {analyses.length > 0 && (
              <section className="hairline-row stack-sm">
                <h3 className="type-heading">
                  Experiment Analyses ({analyses.length})
                </h3>
                {analyses.map((ana) => (
                  <div key={ana.id} className="ui-card stack-sm">
                    <div className="row-between type-micro mono">
                      <strong>
                        {ana.lensId}@{ana.lensVersion}
                      </strong>
                      <span>
                        {ana.model} · ${ana.costUsd.toFixed(4)}
                      </span>
                    </div>
                    <p className="prose">{ana.summary}</p>
                    {ana.securityFindings.length > 0 && (
                      <div className="banner-notice fail">
                        {ana.securityFindings.length} security finding(s) on suggested edits (N-11).
                      </div>
                    )}
                    {ana.suggestedEdits.map((fix, idx) => (
                      <div key={idx} className="hairline-row stack-sm">
                        <span className="type-micro">
                          <strong>{fix.title}</strong> — {fix.rationale}
                        </span>
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() =>
                            void onAcceptCandidateFix(fix, "suggestion", ana.id)
                          }
                        >
                          <span>Create Candidate Suggestion (F-23)</span>
                        </button>
                      </div>
                    ))}
                  </div>
                ))}
              </section>
            )}

            {/* Claims Board & Follow-Up Linker (F-22) */}
            <section className="hairline-row stack-sm">
              <h3 className="type-heading">Claims Board ({claims.length})</h3>
              {claims.length === 0 ? (
                <p className="prose muted">
                  No claims extracted yet. Run a Lens Analysis on a completed
                  experiment to produce testable hypotheses.
                </p>
              ) : (
                claims.map((claim) => {
                  const chosenExp =
                    linkExpByClaim[claim.id] ?? experiments[0]?.id ?? "";
                  const chosenWin = linkWinnerByClaim[claim.id] ?? "B";
                  return (
                    <div key={claim.id} className="hairline-row stack-sm">
                      <div className="row-between">
                        <span className="row-inline">
                          <span
                            className={`dot ${
                              claim.status === "verified"
                                ? "dot-pass"
                                : claim.status === "refuted"
                                  ? "dot-fail"
                                  : "dot-warn"
                            }`}
                          />
                          <strong className="mono type-micro">
                            {claim.status}
                          </strong>
                        </span>
                        <span className="mono type-micro muted">
                          {claim.model ?? claim.effectiveClass}
                        </span>
                      </div>
                      <p className="prose">{claim.text}</p>
                      <span className="type-micro mono muted">
                        lens: {claim.lensId ?? "—"} · citedRuns:{" "}
                        {claim.citedRuns.length}
                        {claim.followupExperimentId
                          ? ` · followup ${claim.followupExperimentId.slice(0, 8)}`
                          : " · unlinked"}
                      </span>

                      {experiments.length > 0 && (
                        <div className="row-inline">
                          <select
                            aria-label="Follow-up experiment for claim"
                            className="select-control select-compact mono"
                            value={chosenExp}
                            onChange={(e) =>
                              setLinkExpByClaim((prev) => ({
                                ...prev,
                                [claim.id]: e.target.value,
                              }))
                            }
                          >
                            {experiments.map((ex) => (
                              <option key={ex.id} value={ex.id}>
                                {ex.name} ({ex.id.slice(0, 6)})
                              </option>
                            ))}
                          </select>
                          <select
                            aria-label="Expected winning arm"
                            className="select-control select-compact mono"
                            value={chosenWin}
                            onChange={(e) =>
                              setLinkWinnerByClaim((prev) => ({
                                ...prev,
                                [claim.id]: e.target.value as "A" | "B",
                              }))
                            }
                          >
                            <option value="B">Expect B</option>
                            <option value="A">Expect A</option>
                          </select>
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={!chosenExp}
                            onClick={() =>
                              void onLinkClaimExperiment(
                                claim.id,
                                chosenExp,
                                chosenWin,
                              )
                            }
                          >
                            <span>Link Follow-up</span>
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </section>

            {/* Rule Evidence Lookup & Linker (F-34) */}
            <section className="hairline-row stack-sm">
              <h3 className="type-heading">Rule Evidence (F-34)</h3>
              <div className="stack-sm">
                <input
                  type="text"
                  className="input-control mono"
                  placeholder="pluginId (e.g. com.example.ko-clarity-linter)"
                  value={evPluginId}
                  onChange={(e) => setEvPluginId(e.target.value)}
                />
                <input
                  type="text"
                  className="input-control mono"
                  placeholder="ruleId (e.g. ko-clarity/no-vague-hedging)"
                  value={evRuleId}
                  onChange={(e) => setEvRuleId(e.target.value)}
                />
                <div className="row-inline">
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={!evPluginId.trim() || !evRuleId.trim()}
                    onClick={() =>
                      void onLookupRuleEvidence(evPluginId.trim(), evRuleId.trim())
                    }
                  >
                    <span>Query Evidence</span>
                  </button>
                  {activeExperimentId && (
                    <>
                      <select
                        aria-label="Evidence direction"
                        className="select-control select-compact mono"
                        value={evDirection}
                        onChange={(e) =>
                          setEvDirection(
                            e.target.value as
                              | "supports"
                              | "contradicts"
                              | "withdrawn",
                          )
                        }
                      >
                        <option value="supports">supports</option>
                        <option value="contradicts">contradicts</option>
                        <option value="withdrawn">withdrawn</option>
                      </select>
                      <select
                        aria-label="Supported arm"
                        className="select-control select-compact mono"
                        value={evArm}
                        onChange={(e) => setEvArm(e.target.value as "A" | "B")}
                      >
                        <option value="B">Arm B</option>
                        <option value="A">Arm A</option>
                      </select>
                      <button
                        type="button"
                        className="btn btn-sm btn-primary"
                        disabled={!evPluginId.trim() || !evRuleId.trim()}
                        onClick={() => {
                          const matched = installedPlugins.find(
                            (p) => p.pluginId === evPluginId.trim(),
                          );
                          void onLinkRuleEvidence({
                            pluginId: evPluginId.trim(),
                            pluginVersionRef:
                              matched?.commitSha ||
                              matched?.treeSha256 ||
                              "local",
                            ruleId: evRuleId.trim(),
                            experimentId: activeExperimentId,
                            supportedArm: evArm,
                            direction: evDirection,
                          });
                        }}
                      >
                        <span>Link Exp</span>
                      </button>
                    </>
                  )}
                </div>
              </div>

              {ruleEvidence && (
                <div className="ui-card stack-sm">
                  <div className="row-between">
                    <span className="mono type-micro">
                      {ruleEvidence.ruleId}
                    </span>
                    <span className="badge-mono">
                      {ruleEvidence.level}
                      {ruleEvidence.hasContradictions ? " · mixed" : ""}
                    </span>
                  </div>
                  {ruleEvidence.links.map((lnk) => (
                    <div key={lnk.id} className="row-between type-micro mono">
                      <span>
                        {lnk.direction} (Arm {lnk.supportedArm})
                      </span>
                      <span className="muted">
                        {lnk.answeredModels.join(", ")}
                        {lnk.stale ? " · stale" : ""}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </div>
        )}

        {activeTab === "cards" && (
          <div className="stack-md">
            <h3 className="type-heading">Plugin Declarative Cards (F-41)</h3>
            <DeclarativeUICards cards={uiCards} />
          </div>
        )}
      </div>
    </aside>
  );
};
