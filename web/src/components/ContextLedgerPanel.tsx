import React, { useState } from "react";
import type {
  ContextSegmentKind,
  RunContextLedgerDTO,
} from "../api/schemas";

const SEGMENT_META: Record<
  ContextSegmentKind,
  { label: string; colorVar: string; isPrivate?: boolean }
> = {
  harness_system: { label: "Harness system", colorVar: "var(--seg-harness-system)" },
  author_prompt: { label: "Author prompt", colorVar: "var(--seg-author-prompt)" },
  skill_body: { label: "Skill body", colorVar: "var(--seg-skill-body)" },
  tool_definitions: { label: "Tool definitions", colorVar: "var(--seg-tool-definitions)" },
  harness_reminder: { label: "Harness reminder", colorVar: "var(--seg-harness-reminder)" },
  user_input: { label: "User input", colorVar: "var(--seg-user-input)" },
  assistant_history: { label: "Assistant history", colorVar: "var(--seg-assistant-history)" },
  tool_results: { label: "Tool results", colorVar: "var(--seg-tool-results)" },
  excluded_private: {
    label: "Excluded private/",
    colorVar: "var(--seg-excluded-private)",
    isPrivate: true,
  },
};

export interface ContextLedgerPanelProps {
  ledger: RunContextLedgerDTO | null;
}

export const ContextLedgerPanel: React.FC<ContextLedgerPanelProps> = ({
  ledger,
}) => {
  const [selectedTurnIdx, setSelectedTurnIdx] = useState(0);

  if (!ledger || ledger.turns.length === 0) {
    return (
      <p className="prose muted">
        No captured outbound context turns yet. Run Playground or an Experiment to
        inspect exact per-turn segments.
      </p>
    );
  }

  const clampedIdx = Math.min(selectedTurnIdx, ledger.turns.length - 1);
  const turn = ledger.turns[clampedIdx];
  const totalEstTokens = Math.max(
    1,
    turn.segments.reduce((acc, seg) => acc + seg.estTokens, 0),
  );
  const cachePct =
    turn.tokensIn > 0
      ? Math.round((turn.tokensCached / turn.tokensIn) * 100)
      : 0;
  const privateSegments = turn.segments.filter(
    (s) => s.kind === "excluded_private",
  );

  // Build stacked bar rectangles in 0..1000 SVG coordinate space (zero inline width styles)
  let cursorX = 0;
  const barRects = turn.segments
    .filter((s) => s.estTokens > 0)
    .map((seg, idx) => {
      const w = (seg.estTokens / totalEstTokens) * 1000;
      const x = cursorX;
      cursorX += w;
      return {
        key: `${seg.kind}-${idx}`,
        x,
        width: Math.max(4, w),
        fill: SEGMENT_META[seg.kind].colorVar,
        title: `${SEGMENT_META[seg.kind].label}: ${seg.estTokens} tok`,
      };
    });

  return (
    <div className="stack-md" data-testid="context-ledger-panel">
      <div className="row-between">
        <div>
          <h3 className="type-heading">Outbound Context Ledger</h3>
          <span className="type-micro mono muted">
            capture: {ledger.contextCaptureStatus} · credentials stripped
          </span>
        </div>
        <div className="row-inline">
          {ledger.turns.map((t, idx) => (
            <button
              key={t.turnSeq}
              type="button"
              className={`filter-chip mono${idx === clampedIdx ? " active" : ""}`}
              onClick={() => setSelectedTurnIdx(idx)}
            >
              T{t.turnSeq}
            </button>
          ))}
        </div>
      </div>

      {/* 9-Segment Stacked Token Bar (SVG — strict CSP safe, zero inline width CSS) */}
      <div>
        <svg
          className="ledger-bar-svg"
          viewBox="0 0 1000 16"
          preserveAspectRatio="none"
          role="img"
          aria-label={`Turn ${turn.turnSeq} context token breakdown`}
        >
          {barRects.map((rect) => (
            <rect
              key={rect.key}
              x={rect.x}
              y={0}
              width={rect.width}
              height={16}
              fill={rect.fill}
            >
              <title>{rect.title}</title>
            </rect>
          ))}
        </svg>

        <div className="row-between type-micro mono secondary mt-6">
          <span>in {turn.tokensIn.toLocaleString()} tok</span>
          <span>cached {turn.tokensCached.toLocaleString()} ({cachePct}%)</span>
          <span>out {turn.tokensOut.toLocaleString()}</span>
        </div>
      </div>

      {privateSegments.length > 0 && (
        <div className="banner-notice pass">
          <span className="mono">private/</span> excluded ({privateSegments.length}{" "}
          file{privateSegments.length > 1 ? "s" : ""} · 0 tok sent)
        </div>
      )}

      {/* Segment Breakdown Table */}
      <div className="ledger-legend">
        {turn.segments.map((seg, idx) => {
          const meta = SEGMENT_META[seg.kind];
          return (
            <div key={`${seg.kind}-${idx}`} className="ledger-seg-row">
              <div className="row-inline minw-0">
                <span
                  className={
                    meta.isPrivate
                      ? "ledger-swatch ledger-swatch-private"
                      : "ledger-swatch"
                  }
                  data-seg={seg.kind}
                />
                <span>{meta.label}</span>
                {seg.cached && (
                  <span className="type-micro mono muted">cached</span>
                )}
              </div>
              <span className="mono tnum secondary">
                {seg.estTokens.toLocaleString()} tok
              </span>
            </div>
          );
        })}
      </div>

      {/* Prompt & Tool Fingerprints */}
      <div className="hairline-row">
        <div className="kv-grid">
          <span className="kv-key">systemHash</span>
          <span className="kv-val mono">
            {turn.systemPromptHash ? turn.systemPromptHash.slice(0, 14) : "—"}
          </span>
          <span className="kv-key">toolsHash</span>
          <span className="kv-val mono">
            {turn.toolsHash ? turn.toolsHash.slice(0, 14) : "—"}
          </span>
          <span className="kv-key">messagesBlob</span>
          <span className="kv-val mono">{turn.messagesBlob.slice(0, 14)}</span>
        </div>
      </div>
    </div>
  );
};
