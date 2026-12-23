import React, { useEffect } from "react";
import type { BlindPairDTO } from "../api/schemas";
import { SandboxedArtifactFrame } from "../components/SandboxedArtifactFrame";

export interface BlindVoteModalProps {
  open: boolean;
  pair: BlindPairDTO | null;
  loading?: boolean;
  submitting?: boolean;
  emptyMessage?: string | null;
  error?: string | null;
  votesRecorded?: number;
  onVote: (choice: "left" | "right" | "tie") => void;
  onRetry?: () => void;
  onClose: () => void;
}

/**
 * Server-Masked Blind Pairwise Comparison Modal (F-13).
 * Renders strictly `left` and `right` payloads from BlindPairDTO.
 * ZERO arm identifiers, ZERO version IDs, ZERO version labels in DOM.
 * Keyboard shortcuts: 1 (Left), 2 (Right), T (Tie), Esc (Close).
 */
export const BlindVoteModal: React.FC<BlindVoteModalProps> = ({
  open,
  pair,
  loading = false,
  submitting = false,
  emptyMessage = null,
  error = null,
  votesRecorded = 0,
  onVote,
  onRetry,
  onClose,
}) => {
  useEffect(() => {
    if (!open) return;
    const handleKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "Escape") {
        onClose();
        return;
      }
      if (!pair || loading || submitting) return;
      if (e.key === "1") {
        onVote("left");
      } else if (e.key === "2") {
        onVote("right");
      } else if (e.key === "t" || e.key === "T") {
        onVote("tie");
      }
    };
    window.addEventListener("keydown", handleKey);
    return () => window.removeEventListener("keydown", handleKey);
  }, [open, pair, loading, submitting, onVote, onClose]);

  if (!open) return null;

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Blind pairwise evaluation"
      data-testid="blind-vote-modal"
    >
      <div className="modal-panel">
        <div className="stage-header">
          <div className="stage-header-group">
            <h2 className="type-title">Blind Pairwise Review</h2>
            {pair ? (
              <span className="type-micro mono muted">
                pair {pair.pairId.slice(0, 10)} · server-masked order
                {votesRecorded > 0 ? ` · ${votesRecorded} voted` : ""}
              </span>
            ) : (
              <span className="type-micro mono muted">server-masked queue</span>
            )}
          </div>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            <span>Close (Esc)</span>
          </button>
        </div>

        {error && (
          <div className="toast-bar" data-kind="fail" role="alert">
            <span>{error}</span>
            {onRetry && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={onRetry}
              >
                <span>Retry</span>
              </button>
            )}
          </div>
        )}

        {loading ? (
          <div className="modal-body skeleton-stack" aria-busy="true">
            <div className="skeleton-bar skeleton-bar-short" />
            <div className="skeleton-bar" />
            <div className="skeleton-bar skeleton-bar-med" />
            <div className="skeleton-bar" />
          </div>
        ) : !pair ? (
          <div className="modal-body">
            <div className="empty-state-box">
              <strong className="type-heading">
                No Unvoted Blind Pairs Remaining
              </strong>
              <p className="prose">
                {emptyMessage ||
                  "All completed paired runs for this experiment have been reviewed, or no paired runs have finished yet."}
              </p>
              {votesRecorded > 0 && (
                <span className="type-micro mono muted">
                  Session votes recorded: {votesRecorded}
                </span>
              )}
              <div className="row-inline">
                {onRetry && (
                  <button type="button" className="btn btn-sm" onClick={onRetry}>
                    <span>Check Queue Again</span>
                  </button>
                )}
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  onClick={onClose}
                >
                  <span>Done</span>
                </button>
              </div>
            </div>
          </div>
        ) : (
          <>
            <div className="blind-grid">
              {(
                [
                  ["Option Left", "1", pair.left],
                  ["Option Right", "2", pair.right],
                ] as const
              ).map(([heading, shortcut, side]) => (
                <section key={heading} className="blind-col">
                  <div className="row-between">
                    <h3 className="type-heading">{heading}</h3>
                    <kbd className="kbd">{shortcut}</kbd>
                  </div>

                  <div className="stack-sm">
                    <span className="type-micro muted">Final Response</span>
                    <pre className="code-block">{side.reply}</pre>
                  </div>

                  {side.files.length > 0 && (
                    <div className="stack-sm">
                      <span className="type-micro muted">
                        Generated Files ({side.files.length})
                      </span>
                      {side.files.map((file) => (
                        <SandboxedArtifactFrame
                          key={file.path}
                          title={file.path}
                          content={file.content}
                          contentType={file.contentType}
                        />
                      ))}
                    </div>
                  )}

                  <div className="stack-sm">
                    <span className="type-micro muted">
                      Decision Steps ({side.timeline.length})
                    </span>
                    {side.timeline.map((step) => (
                      <div key={step.stepSeq} className="hairline-row">
                        <div className="row-between">
                          <span className="row-inline">
                            <span
                              className={`dot ${step.isError ? "dot-fail" : "dot-pass"}`}
                            />
                            <strong>{step.title}</strong>
                          </span>
                          <span className="mono type-micro muted">
                            {step.durationMs}ms · {step.tokens} tok
                          </span>
                        </div>
                        <p className="prose">{step.summary}</p>
                      </div>
                    ))}
                  </div>
                </section>
              ))}
            </div>

            <div className="blind-footer">
              <button
                type="button"
                className="btn btn-primary"
                disabled={submitting}
                onClick={() => onVote("left")}
              >
                <span>{submitting ? "Saving..." : "Left is Better"}</span>
                <kbd className="kbd">1</kbd>
              </button>
              <button
                type="button"
                className="btn"
                disabled={submitting}
                onClick={() => onVote("tie")}
              >
                <span>Tie</span>
                <kbd className="kbd">T</kbd>
              </button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={submitting}
                onClick={() => onVote("right")}
              >
                <span>{submitting ? "Saving..." : "Right is Better"}</span>
                <kbd className="kbd">2</kbd>
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
};
