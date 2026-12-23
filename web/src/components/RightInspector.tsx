import React from "react";
import type {
  AnalysisClaimDTO,
  ReviewFindingDTO,
  RuleEvidenceSummaryDTO,
  RunContextLedgerDTO,
  TraceStepDTO,
  UICardDTO,
} from "../api/schemas";
import type { InspectorTab } from "../state/workspaceReducer";
import { ContextLedgerPanel } from "./ContextLedgerPanel";
import { DeclarativeUICards } from "./DeclarativeUICards";

export interface RightInspectorProps {
  activeTab: InspectorTab;
  contextLedger: RunContextLedgerDTO | null;
  selectedStep: TraceStepDTO | null;
  reviewFindings: ReviewFindingDTO[];
  claims: AnalysisClaimDTO[];
  ruleEvidence: RuleEvidenceSummaryDTO | null;
  uiCards: UICardDTO[];
  offlineMode: boolean;
  onSelectTab: (tab: InspectorTab) => void;
  onJumpToPromptRef: (promptRef: string) => void;
  onAcceptCandidateFix: (title: string, fixText: string) => void;
  onRunIsolatedReview: () => void;
}

const TABS: { id: InspectorTab; label: string }[] = [
  { id: "context", label: "Context" },
  { id: "step", label: "Step" },
  { id: "review", label: "Review" },
  { id: "claims", label: "Claims" },
  { id: "cards", label: "Cards" },
];

export const RightInspector: React.FC<RightInspectorProps> = ({
  activeTab,
  contextLedger,
  selectedStep,
  reviewFindings,
  claims,
  ruleEvidence,
  uiCards,
  offlineMode,
  onSelectTab,
  onJumpToPromptRef,
  onAcceptCandidateFix,
  onRunIsolatedReview,
}) => {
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
          <ContextLedgerPanel ledger={contextLedger} />
        )}

        {activeTab === "step" && (
          <div className="stack-md">
            <h3 className="type-heading">Step Detail Drawer</h3>
            {!selectedStep ? (
              <p className="prose muted">
                Select any node in the Visual Decision Timeline (⌘3) to inspect
                timing, token footprint, and linked prompt line.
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
                    className="btn btn-sm"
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
            <div className="row-between">
              <h3 className="type-heading">Layered Guide Review</h3>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={offlineMode}
                title={
                  offlineMode
                    ? "Disabled in Local / Keyless mode (INF-14)"
                    : "Run author-initiated zero-tool isolated review (F-17–F-19)"
                }
                onClick={onRunIsolatedReview}
              >
                <span>Run Review</span>
              </button>
            </div>
            <p className="type-micro muted">
              Zero-tool isolated review (common → vendor → model). Findings never
              auto-edit prompts.
            </p>
            <div>
              {reviewFindings.map((f) => (
                <div key={f.id} className="hairline-row stack-sm">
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
                      <span className="mono type-micro">{f.layer}</span>
                    </span>
                    <span className="mono type-micro muted">{f.lineRef}</span>
                  </div>
                  <p className="prose">{f.message}</p>
                  <span className="type-micro muted">{f.citation}</span>
                  {f.candidateFix && (
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() =>
                        onAcceptCandidateFix(`review:${f.layer}`, f.candidateFix!)
                      }
                    >
                      <span>Create Candidate Version</span>
                    </button>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}

        {activeTab === "claims" && (
          <div className="stack-md">
            <h3 className="type-heading">Claims &amp; Rule Evidence</h3>
            <div>
              {claims.map((claim) => (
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
                      <strong className="mono type-micro">{claim.status}</strong>
                    </span>
                    <span className="mono type-micro muted">{claim.model}</span>
                  </div>
                  <p className="prose">{claim.statement}</p>
                  <span className="type-micro mono muted">
                    lens: {claim.lens}
                    {claim.linkedExperimentId
                      ? ` · exp ${claim.linkedExperimentId.slice(0, 8)}`
                      : " · unlinked"}
                  </span>
                </div>
              ))}
            </div>

            {ruleEvidence && (
              <div className="hairline-row stack-sm">
                <div className="row-between">
                  <strong className="type-heading">Rule Evidence (F-34)</strong>
                  <span className="mono type-micro">
                    {ruleEvidence.level}
                    {ruleEvidence.hasContradictions ? " · mixed" : ""}
                  </span>
                </div>
                <span className="mono type-micro muted">
                  {ruleEvidence.ruleId}
                </span>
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
