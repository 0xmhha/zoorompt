import React, { useState } from "react";
import { apiClient } from "../api/client";
import type {
  ContextSegmentKind,
  RunArtifactDTO,
  RunContextLedgerDTO,
} from "../api/schemas";
import { SandboxedArtifactFrame } from "./SandboxedArtifactFrame";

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
  artifacts?: RunArtifactDTO[];
  runId?: string | null;
}

export const ContextLedgerPanel: React.FC<ContextLedgerPanelProps> = ({
  ledger,
  artifacts = [],
  runId = null,
}) => {
  const [selectedTurnIdx, setSelectedTurnIdx] = useState(0);
  const [selectedSegIdx, setSelectedSegIdx] = useState<number | null>(null);
  const [previewArtifact, setPreviewArtifact] = useState<{
    title: string;
    content: string;
    contentType: string;
  } | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);

  const resolvedRunId = runId ?? ledger?.runId ?? null;

  const handlePreviewArtifact = async (art: RunArtifactDTO) => {
    if (!resolvedRunId) return;
    setPreviewLoading(true);
    setPreviewError(null);
    try {
      const { text, contentType } = await apiClient.getRunArtifactRawText(
        resolvedRunId,
        art.kind,
        art.path,
      );
      setPreviewArtifact({
        title: art.path || art.kind,
        content: text,
        contentType,
      });
    } catch (err) {
      setPreviewError(
        err instanceof Error ? err.message : "Failed to load artifact raw content.",
      );
    } finally {
      setPreviewLoading(false);
    }
  };

  if (!ledger || ledger.turns.length === 0) {
    return (
      <div className="stack-md" data-testid="context-ledger-panel">
        <p className="prose muted">
          No captured outbound context turns yet. Run Playground or select a
          completed experiment run to inspect exact per-turn segments.
        </p>
        {artifacts.length > 0 && resolvedRunId && (
          <div className="hairline-row stack-sm">
            <h4 className="type-heading">Run Artifacts ({artifacts.length})</h4>
            {artifacts.map((art, idx) => (
              <div key={`${art.kind}-${art.path}-${idx}`} className="row-between">
                <span className="mono type-micro">
                  {art.path || art.kind} ({art.sizeBytes}B)
                </span>
                <div className="row-inline">
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => void handlePreviewArtifact(art)}
                  >
                    <span>Preview</span>
                  </button>
                  <a
                    className="btn btn-sm"
                    href={apiClient.getRunArtifactRawUrl(
                      resolvedRunId,
                      art.kind,
                      art.path,
                    )}
                    download={art.path || `${art.kind}.txt`}
                  >
                    <span>Raw</span>
                  </a>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    );
  }

  const clampedIdx = Math.min(selectedTurnIdx, ledger.turns.length - 1);
  const turn = ledger.turns[clampedIdx];
  const activeSeg =
    selectedSegIdx !== null ? turn.segments[selectedSegIdx] ?? null : null;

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
              onClick={() => {
                setSelectedTurnIdx(idx);
                setSelectedSegIdx(null);
              }}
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

      {/* Clickable Segment Breakdown Table (F-47 Drill-Down) */}
      <div className="ledger-legend">
        {turn.segments.map((seg, idx) => {
          const meta = SEGMENT_META[seg.kind];
          const isSelected = selectedSegIdx === idx;
          return (
            <button
              key={`${seg.kind}-${idx}`}
              type="button"
              className={`ledger-seg-btn${isSelected ? " active" : ""}`}
              onClick={() => setSelectedSegIdx(isSelected ? null : idx)}
            >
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
            </button>
          );
        })}
      </div>

      {/* Segment Detail Drill-Down */}
      {activeSeg && (
        <div className="ui-card" data-testid="context-segment-drilldown">
          <div className="row-between">
            <strong className="type-heading">
              {SEGMENT_META[activeSeg.kind].label}
            </strong>
            <span className="mono type-micro muted">{activeSeg.kind}</span>
          </div>
          <div className="kv-grid">
            <span className="kv-key">sourcePath</span>
            <span className="kv-val mono">{activeSeg.sourcePath}</span>
            <span className="kv-key">bytes / estTok</span>
            <span className="kv-val mono">
              {activeSeg.bytes.toLocaleString()} B /{" "}
              {activeSeg.estTokens.toLocaleString()} tok
            </span>
            {activeSeg.role && (
              <>
                <span className="kv-key">role</span>
                <span className="kv-val mono">{activeSeg.role}</span>
              </>
            )}
            {activeSeg.skillName && (
              <>
                <span className="kv-key">skillName</span>
                <span className="kv-val mono">{activeSeg.skillName}</span>
              </>
            )}
            {activeSeg.blockCount !== undefined && (
              <>
                <span className="kv-key">blockCount</span>
                <span className="kv-val mono">{activeSeg.blockCount}</span>
              </>
            )}
            {activeSeg.toolCount !== undefined && (
              <>
                <span className="kv-key">toolCount</span>
                <span className="kv-val mono">{activeSeg.toolCount}</span>
              </>
            )}
            <span className="kv-key">cached</span>
            <span className="kv-val mono">
              {activeSeg.cached ? "yes (cache hit)" : "no"}
            </span>
          </div>
        </div>
      )}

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
          <span className="kv-key">recordedAt</span>
          <span className="kv-val mono">{turn.recordedAt}</span>
        </div>
      </div>

      {/* Run Artifacts with Sandboxed Preview & Raw Download (F-10, N-10) */}
      {artifacts.length > 0 && resolvedRunId && (
        <div className="hairline-row stack-sm">
          <h4 className="type-heading">Run Artifacts ({artifacts.length})</h4>
          {artifacts.map((art, idx) => (
            <div key={`${art.kind}-${art.path}-${idx}`} className="row-between">
              <div className="minw-0">
                <div className="mono type-micro">
                  {art.path || art.kind}
                </div>
                <div className="mono type-micro muted">
                  {art.kind} · {art.sizeBytes.toLocaleString()}B ·{" "}
                  {art.blob.slice(0, 10)}
                </div>
              </div>
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={previewLoading}
                  onClick={() => void handlePreviewArtifact(art)}
                >
                  <span>Preview</span>
                </button>
                <a
                  className="btn btn-sm"
                  href={apiClient.getRunArtifactRawUrl(
                    resolvedRunId,
                    art.kind,
                    art.path,
                  )}
                  download={art.path || `${art.kind}.txt`}
                >
                  <span>Raw</span>
                </a>
              </div>
            </div>
          ))}

          {previewError && (
            <div className="banner-notice fail">{previewError}</div>
          )}

          {previewArtifact && (
            <div className="stack-sm">
              <div className="row-between">
                <span className="type-micro mono muted">
                  Sandboxed Preview: {previewArtifact.title}
                </span>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => setPreviewArtifact(null)}
                >
                  <span>Close</span>
                </button>
              </div>
              {previewArtifact.contentType.includes("html") ||
              previewArtifact.contentType.includes("svg") ? (
                <SandboxedArtifactFrame
                  title={previewArtifact.title}
                  content={previewArtifact.content}
                  contentType={previewArtifact.contentType}
                />
              ) : (
                <pre className="code-block">{previewArtifact.content}</pre>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
