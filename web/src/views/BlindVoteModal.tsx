import React, { useEffect } from "react";
import type { BlindPairDTO } from "../api/schemas";
import { SandboxedArtifactFrame } from "../components/SandboxedArtifactFrame";

export interface BlindVoteModalProps {
  open: boolean;
  pair: BlindPairDTO | null;
  onVote: (choice: "left" | "right" | "tie") => void;
  onClose: () => void;
}

/**
 * Server-Masked Blind Pairwise Comparison Modal (F-13).
 * Renders strictly `left` and `right` payloads from BlindPairDTO.
 * ZERO arm identifiers ("Arm A"/"Arm B"), ZERO version IDs, ZERO version labels in DOM.
 * Keyboard shortcuts: 1 (Left), 2 (Right), T (Tie), Esc (Close).
 */
export const BlindVoteModal: React.FC<BlindVoteModalProps> = ({
  open,
  pair,
  onVote,
  onClose,
}) => {
  useEffect(() => {
    if (!open || !pair) return;
    const handleKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "Escape") {
        onClose();
      } else if (e.key === "1") {
        onVote("left");
      } else if (e.key === "2") {
        onVote("right");
      } else if (e.key === "t" || e.key === "T") {
        onVote("tie");
      }
    };
    window.addEventListener("keydown", handleKey);
    return () => window.removeEventListener("keydown", handleKey);
  }, [open, pair, onVote, onClose]);

  if (!open || !pair) return null;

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
            <span className="type-micro mono muted">
              pair {pair.pairId.slice(0, 10)} · server-masked order
            </span>
          </div>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            <span>Close (Esc)</span>
          </button>
        </div>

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
            onClick={() => onVote("left")}
          >
            <span>Left is Better</span>
            <kbd className="kbd">1</kbd>
          </button>
          <button
            type="button"
            className="btn"
            onClick={() => onVote("tie")}
          >
            <span>Tie</span>
            <kbd className="kbd">T</kbd>
          </button>
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => onVote("right")}
          >
            <span>Right is Better</span>
            <kbd className="kbd">2</kbd>
          </button>
        </div>
      </div>
    </div>
  );
};
