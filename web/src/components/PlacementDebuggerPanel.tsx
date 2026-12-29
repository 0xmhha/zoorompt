import React, { useCallback, useEffect, useMemo, useState } from "react";
import { apiClient, type ZooromptClient } from "../api/client";
import type {
  BlockRole,
  PlacementArmMetricsDTO,
  PlacementPosition,
  PlacementSweepDTO,
  PreviewPlacementVariantsResponseDTO,
  PromptASTDTO,
  PromptBlockDTO,
} from "../api/schemas";
import { HelpTip } from "./HelpTip";
import { IconPlacement, IconSparkles } from "./Icons";

export interface PlacementDebuggerPanelProps {
  client?: ZooromptClient;
  projectId?: string | null;
  activeVersionId?: string | null;
  activeFilePath?: string;
  fallbackText?: string;
  onSweepVersionsCreated?: () => void;
}

const POSITION_ORDER: PlacementPosition[] = [
  "top",
  "middle",
  "bottom",
  "inline",
];

function formatRoleLabel(role: BlockRole): string {
  switch (role) {
    case "header_role":
      return "Header";
    case "constraints":
      return "Constraints";
    case "examples":
      return "Examples";
    case "context":
      return "Context";
    case "output_contract":
      return "Output Contract";
    case "safety_rules":
      return "Safety Rules";
    default:
      return "Unclassified";
  }
}

function formatZoneLabel(zone: string): string {
  switch (zone) {
    case "primacy":
      return "Primacy 0–20%";
    case "middle":
      return "Middle 20–80%";
    case "recency":
      return "Recency 80–100%";
    default:
      return zone;
  }
}

function formatPositionLabel(position: PlacementPosition): string {
  switch (position) {
    case "top":
      return "Top (Primacy)";
    case "middle":
      return "Middle (Attention Trough)";
    case "bottom":
      return "Bottom (Recency)";
    case "inline":
      return "Inline (Adjacent)";
  }
}

function formatExcerpt(text: string, maxChars = 148): string {
  const normalized = text.replace(/\s+/g, " ").trim();
  if (normalized.length <= maxChars) return normalized;
  return `${normalized.slice(0, maxChars - 1)}…`;
}

function pickDefaultMovableBlockId(blocks: PromptBlockDTO[]): string | null {
  const priorityRoles = new Set<BlockRole>([
    "constraints",
    "safety_rules",
    "output_contract",
  ]);
  const preferred = blocks.find((b) => b.movable && priorityRoles.has(b.role));
  if (preferred) return preferred.blockId;
  const firstMovable = blocks.find((b) => b.movable);
  return firstMovable ? firstMovable.blockId : null;
}

function computeHeatTier(rate: number): "high" | "mid" | "low" {
  if (rate >= 0.8) return "high";
  if (rate >= 0.6) return "mid";
  return "low";
}

function formatSignedDelta(value: number): string {
  const prefix = value >= 0 ? "+" : "";
  return `${prefix}${value.toFixed(2)}`;
}

function formatPercent(rate: number): string {
  return `${Math.round(rate * 100)}%`;
}

function clampRatio(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(1, Math.max(0, value));
}

function formatSweepTimestamp(iso: string): string {
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return iso;
  return new Date(ts).toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

/**
 * CSP-safe SVG indicator showing where a block sits along the prompt attention
 * curve: Primacy (0-20%), Middle Trough (20-80%), Recency (80-100%).
 * Uses only XML presentation attributes — zero inline style attributes (N-10).
 */
const OffsetMeterSvg: React.FC<{
  startRatio: number;
  endRatio: number;
  label: string;
}> = ({ startRatio, endRatio, label }) => {
  const start = clampRatio(startRatio) * 100;
  const end = Math.max(start + 4, clampRatio(endRatio) * 100);
  const width = Math.min(100 - start, Math.max(4, end - start));

  return (
    <svg
      width={72}
      height={8}
      viewBox="0 0 100 8"
      role="img"
      aria-label={label}
      className="placement-offset-svg"
    >
      <rect x={0} y={1} width={20} height={6} rx={1.5} fill="currentColor" fillOpacity={0.18} />
      <rect x={20} y={1} width={60} height={6} fill="currentColor" fillOpacity={0.07} />
      <rect x={80} y={1} width={20} height={6} rx={1.5} fill="currentColor" fillOpacity={0.18} />
      <rect x={start} y={0.5} width={width} height={7} rx={1.5} fill="currentColor" fillOpacity={0.85} />
    </svg>
  );
};

/**
 * CSP-safe 10-decile position bar for the Placement Impact Heatmap table.
 */
const DecileBarSvg: React.FC<{
  decile: number;
  label: string;
}> = ({ decile, label }) => {
  const safeDecile = Math.min(9, Math.max(0, Math.floor(decile)));
  return (
    <svg
      width={80}
      height={10}
      viewBox="0 0 100 10"
      role="img"
      aria-label={label}
      className="placement-decile-svg"
    >
      {Array.from({ length: 10 }, (_, idx) => (
        <rect
          key={idx}
          x={idx * 10 + 1}
          y={1.5}
          width={8}
          height={7}
          rx={1.5}
          fill="currentColor"
          fillOpacity={idx === safeDecile ? 0.9 : 0.14}
        />
      ))}
    </svg>
  );
};

export const PlacementDebuggerPanel: React.FC<PlacementDebuggerPanelProps> = ({
  client,
  projectId,
  activeVersionId,
  activeFilePath,
  fallbackText,
  onSweepVersionsCreated,
}) => {
  const resolvedClient = client ?? apiClient;
  const effectiveFilePath =
    activeFilePath && activeFilePath.trim().length > 0
      ? activeFilePath.trim()
      : "SKILL.md";

  const [ast, setAst] = useState<PromptASTDTO | null>(null);
  const [selectedBlockId, setSelectedBlockId] = useState<string | null>(null);
  const [preview, setPreview] =
    useState<PreviewPlacementVariantsResponseDTO | null>(null);
  const [sweeps, setSweeps] = useState<PlacementSweepDTO[]>([]);
  const [selectedSweepId, setSelectedSweepId] = useState<string | null>(null);

  const [analyzing, setAnalyzing] = useState(false);
  const [previewing, setPreviewing] = useState(false);
  const [sweeping, setSweeping] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [sweepNotice, setSweepNotice] = useState<string | null>(null);

  const hasAnalyzableSource = Boolean(
    activeVersionId || (fallbackText && fallbackText.trim().length > 0),
  );

  const loadAnalysisAndSweeps = useCallback(async () => {
    if (!projectId) {
      setAst(null);
      setSelectedBlockId(null);
      setPreview(null);
      setSweeps([]);
      setSelectedSweepId(null);
      setError(null);
      return;
    }

    setAnalyzing(true);
    setError(null);

    try {
      const sweepsPromise = resolvedClient.listPlacementSweeps(projectId);
      const astPromise = hasAnalyzableSource
        ? resolvedClient.analyzePlacementBlocks(projectId, {
            versionId: activeVersionId ?? undefined,
            filePath: effectiveFilePath,
            text: !activeVersionId ? fallbackText : undefined,
          })
        : Promise.resolve<PromptASTDTO | null>(null);

      const [sweepRes, astRes] = await Promise.all([sweepsPromise, astPromise]);

      setSweeps(sweepRes.items);
      setSelectedSweepId((prev) => {
        if (prev && sweepRes.items.some((s) => s.sweepId === prev)) {
          return prev;
        }
        return sweepRes.items[0]?.sweepId ?? null;
      });

      setAst(astRes);
      setPreview(null);

      if (astRes) {
        setSelectedBlockId((prev) => {
          if (
            prev &&
            astRes.blocks.some((b) => b.blockId === prev && b.movable)
          ) {
            return prev;
          }
          return pickDefaultMovableBlockId(astRes.blocks);
        });
      } else {
        setSelectedBlockId(null);
      }
    } catch (err) {
      const msg =
        err instanceof Error
          ? err.message
          : "프롬프트 문단 구조를 분석하는 중 오류가 발생했습니다.";
      setError(msg);
    } finally {
      setAnalyzing(false);
    }
  }, [
    projectId,
    activeVersionId,
    effectiveFilePath,
    fallbackText,
    hasAnalyzableSource,
    resolvedClient,
  ]);

  useEffect(() => {
    let cancelled = false;

    const run = async () => {
      if (!projectId) {
        setAst(null);
        setSelectedBlockId(null);
        setPreview(null);
        setSweeps([]);
        setSelectedSweepId(null);
        setError(null);
        return;
      }

      setAnalyzing(true);
      setError(null);

      try {
        const sweepsPromise = resolvedClient.listPlacementSweeps(projectId);
        const astPromise = hasAnalyzableSource
          ? resolvedClient.analyzePlacementBlocks(projectId, {
              versionId: activeVersionId ?? undefined,
              filePath: effectiveFilePath,
              text: !activeVersionId ? fallbackText : undefined,
            })
          : Promise.resolve<PromptASTDTO | null>(null);

        const [sweepRes, astRes] = await Promise.all([
          sweepsPromise,
          astPromise,
        ]);

        if (cancelled) return;

        setSweeps(sweepRes.items);
        setSelectedSweepId((prev) => {
          if (prev && sweepRes.items.some((s) => s.sweepId === prev)) {
            return prev;
          }
          return sweepRes.items[0]?.sweepId ?? null;
        });

        setAst(astRes);
        setPreview(null);

        if (astRes) {
          setSelectedBlockId((prev) => {
            if (
              prev &&
              astRes.blocks.some((b) => b.blockId === prev && b.movable)
            ) {
              return prev;
            }
            return pickDefaultMovableBlockId(astRes.blocks);
          });
        } else {
          setSelectedBlockId(null);
        }
      } catch (err) {
        if (cancelled) return;
        const msg =
          err instanceof Error
            ? err.message
            : "프롬프트 문단 구조를 분석하는 중 오류가 발생했습니다.";
        setError(msg);
      } finally {
        if (!cancelled) {
          setAnalyzing(false);
        }
      }
    };

    void run();
    return () => {
      cancelled = true;
    };
  }, [
    projectId,
    activeVersionId,
    effectiveFilePath,
    fallbackText,
    hasAnalyzableSource,
    resolvedClient,
  ]);

  const selectedBlock = useMemo(() => {
    if (!ast || !selectedBlockId) return null;
    return ast.blocks.find((b) => b.blockId === selectedBlockId) ?? null;
  }, [ast, selectedBlockId]);

  const movableCount = useMemo(
    () => (ast ? ast.blocks.filter((b) => b.movable).length : 0),
    [ast],
  );

  const activeSweep = useMemo(() => {
    if (sweeps.length === 0) return null;
    return sweeps.find((s) => s.sweepId === selectedSweepId) ?? sweeps[0];
  }, [sweeps, selectedSweepId]);

  const orderedReportArms = useMemo<PlacementArmMetricsDTO[]>(() => {
    if (!activeSweep) return [];
    const byPos = new Map(
      activeSweep.report.arms.map((arm) => [arm.position, arm]),
    );
    const ordered: PlacementArmMetricsDTO[] = [];
    for (const pos of POSITION_ORDER) {
      const arm = byPos.get(pos);
      if (arm) ordered.push(arm);
    }
    for (const arm of activeSweep.report.arms) {
      if (!POSITION_ORDER.includes(arm.position)) {
        ordered.push(arm);
      }
    }
    return ordered;
  }, [activeSweep]);

  const heatmapCellByPosition = useMemo(() => {
    const map = new Map<
      PlacementPosition,
      { offsetDecile: number; adherenceRate: number; graderId: string }
    >();
    if (!activeSweep) return map;
    for (const cell of activeSweep.report.heatmapCells) {
      if (!map.has(cell.position)) {
        map.set(cell.position, cell);
      }
    }
    return map;
  }, [activeSweep]);

  const handleSelectBlock = (block: PromptBlockDTO) => {
    if (!block.movable) return;
    setSelectedBlockId(block.blockId);
    setPreview(null);
    setSweepNotice(null);
  };

  const handlePreviewVariants = async () => {
    if (!projectId || !selectedBlockId) return;
    setPreviewing(true);
    setError(null);
    try {
      const res = await resolvedClient.previewPlacementVariants(projectId, {
        versionId: activeVersionId ?? undefined,
        filePath: ast?.file || effectiveFilePath,
        text: !activeVersionId ? fallbackText : undefined,
        targetBlockId: selectedBlockId,
      });
      setPreview(res);
    } catch (err) {
      const msg =
        err instanceof Error
          ? err.message
          : "배치 순열 미리보기를 생성하지 못했습니다.";
      setError(msg);
    } finally {
      setPreviewing(false);
    }
  };

  const handleRunSweep = async () => {
    if (!projectId || !activeVersionId || !selectedBlockId) return;
    setSweeping(true);
    setError(null);
    setSweepNotice(null);
    try {
      const created = await resolvedClient.runPlacementSweep(projectId, {
        versionId: activeVersionId,
        filePath: ast?.file || effectiveFilePath,
        targetBlockId: selectedBlockId,
        executionMode: "structural_estimate",
      });
      setSweeps((prev) => [
        created,
        ...prev.filter((item) => item.sweepId !== created.sweepId),
      ]);
      setSelectedSweepId(created.sweepId);
      const createdCount = Object.keys(created.variantVersions).length;
      setSweepNotice(
        `$0 structural_estimate 스윕 완료 · 불변 placement:* 버전 ${createdCount}개가 생성되었습니다. Playground에서 실모델 A/B 검증을 이어갈 수 있습니다.`,
      );
      onSweepVersionsCreated?.();
    } catch (err) {
      const msg =
        err instanceof Error
          ? err.message
          : "위치 민감도 스윕 실행 중 오류가 발생했습니다.";
      setError(msg);
    } finally {
      setSweeping(false);
    }
  };

  if (!projectId) {
    return (
      <div className="empty-state-box" data-testid="placement-debugger-empty">
        <div className="row-inline">
          <IconPlacement size={15} />
          <h3 className="type-heading">
            Structural Placement &amp; Positional Impact Debugger
          </h3>
        </div>
        <p className="prose">
          프로젝트와 프롬프트 버전을 선택하면 문단 역할(Header, Constraints,
          Examples, Context, Output Contract, Safety Rules)과 주의력 구간(Primacy
          · Middle · Recency)을 자동 분석하고, 문구 변경 없이(0 Lexical Drift)
          배치 위치만 바꾼 민감도 스윕을 실행할 수 있습니다.
        </p>
      </div>
    );
  }

  return (
    <div
      className="placement-debugger stack-md"
      data-testid="placement-debugger-panel"
    >
      {/* Header & Re-Analyze Action */}
      <div className="row-between">
        <div className="stack-sm">
          <div className="row-inline">
            <IconPlacement size={15} />
            <h3 className="type-heading">
              Structural Placement &amp; Positional Impact Debugger
            </h3>
            <HelpTip
              align="left"
              title="Structural Placement & Lost-in-the-Middle 디버거"
              body="동일한 제약 문구라도 프롬프트의 맨 앞(Primacy 0–20%), 중간 주의력 저하 구간(Middle 20–80%), 맨 뒤(Recency 80–100%) 어디에 놓이느냐에 따라 LLM 준수율이 크게 달라집니다."
              impact="단어 하나 바꾸지 않고(0 Lexical Drift) Top · Middle · Bottom · Inline 순열을 생성하고, $0 구조적 민감도 추정과 불변 placement:* 버전을 즉시 만들어 A/B 실험으로 검증할 수 있습니다."
            />
          </div>
          <p className="prose">
            프롬프트를 문단(Block AST)으로 분해해 주의력 구간과 역할 태그를
            시각화하고, <strong>어휘 변형 0(Zero Lexical Drift)</strong> 조건으로
            배치 위치만 이동했을 때의 위치 민감도(Lost-in-the-Middle)를 진단합니다.
          </p>
        </div>

        <div className="row-inline">
          <button
            type="button"
            className="btn btn-sm"
            disabled={analyzing || !hasAnalyzableSource}
            onClick={() => void loadAnalysisAndSweeps()}
            data-testid="placement-analyze-btn"
          >
            <IconPlacement size={13} />
            <span>
              {analyzing ? "분석 중…" : "문단 구조 재분석 (Analyze Blocks)"}
            </span>
          </button>
        </div>
      </div>

      {/* Error & Notice Banners */}
      {error && (
        <div className="banner-notice fail row-between" role="alert">
          <span>{error}</span>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => setError(null)}
          >
            <span>닫기</span>
          </button>
        </div>
      )}

      {sweepNotice && (
        <div className="banner-notice pass row-between" role="status">
          <span>{sweepNotice}</span>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => setSweepNotice(null)}
          >
            <span>확인</span>
          </button>
        </div>
      )}

      {/* Section 1: Parsed Prompt AST Block List */}
      <section className="stack-sm" aria-label="Prompt AST blocks">
        <div className="row-between">
          <div className="row-inline">
            <strong className="type-heading">
              1. 프롬프트 문단 구조 (Prompt Block AST)
            </strong>
            {ast && (
              <span className="mono type-micro muted">
                {ast.file} · {ast.totalLines} lines · ~{ast.totalTokens} tok ·{" "}
                {ast.blocks.length} blocks ({movableCount} movable)
              </span>
            )}
          </div>
          {activeVersionId ? (
            <span className="badge-mono">
              version: {activeVersionId.slice(0, 8)}
            </span>
          ) : (
            <span className="badge-mono warn">초안 텍스트 모드 (Draft)</span>
          )}
        </div>

        {!hasAnalyzableSource ? (
          <div className="empty-state-box">
            <p className="prose">
              분석할 프롬프트 버전이나 텍스트가 없습니다. Editor에서 프롬프트를
              저장하면 문단 구조가 자동으로 분석됩니다.
            </p>
          </div>
        ) : analyzing && !ast ? (
          <div className="skeleton-stack" aria-busy="true">
            <div className="skeleton-bar skeleton-bar-short" />
            <div className="skeleton-bar" />
            <div className="skeleton-bar skeleton-bar-med" />
          </div>
        ) : ast && ast.blocks.length > 0 ? (
          <div className="placement-block-list" data-testid="placement-block-list">
            {ast.blocks.map((block) => {
              const isSelected = selectedBlockId === block.blockId;
              const isLockedFrontmatter =
                !block.movable || block.blockKind === "frontmatter";
              const offsetPct = Math.round(block.startOffsetRatio * 100);

              return (
                <button
                  key={block.blockId}
                  type="button"
                  disabled={isLockedFrontmatter}
                  aria-pressed={isSelected}
                  className={`placement-block-item${isSelected ? " active" : ""}${
                    isLockedFrontmatter ? " locked" : ""
                  }`}
                  onClick={() => handleSelectBlock(block)}
                  data-testid={`placement-block-${block.index}`}
                >
                  <div className="row-between">
                    <div className="row-inline">
                      <span className="mono type-micro">
                        #{block.index + 1} · L{block.startLine}–L{block.endLine}
                      </span>
                      <span className="mono type-micro muted">
                        ~{block.tokenEstimate} tok
                      </span>
                      <span
                        className="placement-role-pill"
                        data-role={block.role}
                      >
                        {formatRoleLabel(block.role)}
                      </span>
                      <span
                        className="placement-zone-pill"
                        data-zone={block.zone}
                      >
                        {formatZoneLabel(block.zone)}
                      </span>
                      {isLockedFrontmatter && (
                        <span className="badge-mono">고정(Frontmatter)</span>
                      )}
                    </div>

                    <div className="row-inline">
                      <OffsetMeterSvg
                        startRatio={block.startOffsetRatio}
                        endRatio={block.endOffsetRatio}
                        label={`Block ${block.index + 1} offset ${offsetPct}%`}
                      />
                      <span className="mono type-micro muted tnum">
                        {offsetPct}%
                      </span>
                    </div>
                  </div>

                  <div className="stack-sm minw-0">
                    {block.heading && (
                      <strong className="type-micro">{block.heading}</strong>
                    )}
                    <span className="type-micro secondary">
                      {formatExcerpt(block.text)}
                    </span>
                  </div>
                </button>
              );
            })}
          </div>
        ) : (
          <p className="prose muted">
            분해된 문단 블록이 없습니다. 본문에 문단이나 마크다운 섹션을 작성한
            뒤 다시 분석해 보세요.
          </p>
        )}
      </section>

      {/* Section 2: Target Block Action Bar & Zero-Lexical-Drift Permutation Preview */}
      <section className="stack-sm" aria-label="Placement permutation preview">
        <div className="row-between">
          <div className="row-inline">
            <strong className="type-heading">
              2. 무어휘변형 배치 순열 &amp; 스윕 실행
            </strong>
            {selectedBlock && (
              <span className="mono type-micro muted">
                대상: #{selectedBlock.index + 1} ({formatRoleLabel(selectedBlock.role)} · L
                {selectedBlock.startLine}–L{selectedBlock.endLine})
              </span>
            )}
          </div>

          <div className="row-inline">
            <button
              type="button"
              className="btn btn-sm"
              disabled={!selectedBlockId || previewing}
              onClick={() => void handlePreviewVariants()}
              data-testid="placement-preview-btn"
            >
              <span>
                {previewing
                  ? "순열 생성 중…"
                  : "배치 순열 미리보기 (Preview Top/Mid/Bot/Inline)"}
              </span>
            </button>

            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!selectedBlockId || !activeVersionId || sweeping}
              title={
                !activeVersionId
                  ? "불변 프롬프트 버전이 저장되어 있어야 위치 민감도 스윕과 placement:* 버전 생성을 실행할 수 있습니다."
                  : "$0 구조적 주의력 곡선 분석을 실행하고 4개 위치의 불변 버전을 생성합니다."
              }
              onClick={() => void handleRunSweep()}
              data-testid="placement-run-sweep-btn"
            >
              <IconSparkles size={13} />
              <span>
                {sweeping
                  ? "스윕 실행 중…"
                  : "위치 민감도 스윕 실행 ($0 구조 분석 + 불변 버전 생성)"}
              </span>
            </button>
          </div>
        </div>

        {!activeVersionId && selectedBlockId && (
          <p className="type-micro muted">
            현재 저장된 불변 버전이 없어 스윕 실행은 비활성화되어 있습니다.
            순열 미리보기는 즉시 사용할 수 있으며, Editor에서 버전을 저장하면
            불변 <code>placement:*</code> 버전 생성과 스윕 리포트가 활성화됩니다.
          </p>
        )}

        {preview && preview.variants.length > 0 && (
          <div
            className="placement-variant-grid"
            data-testid="placement-variant-grid"
          >
            {preview.variants.map((variant) => {
              const offsetPct = Math.round(variant.tokenOffsetRatio * 100);
              return (
                <article
                  key={variant.position}
                  className="placement-variant-card stack-sm"
                  data-position={variant.position}
                >
                  <div className="row-between">
                    <strong className="type-micro">
                      {formatPositionLabel(variant.position)}
                    </strong>
                    <span
                      className="placement-zone-pill"
                      data-zone={variant.zone}
                    >
                      {formatZoneLabel(variant.zone)}
                    </span>
                  </div>

                  <div className="row-inline">
                    <span className="mono type-micro tnum">
                      offset {offsetPct}%
                    </span>
                    <span className="mono type-micro muted">
                      reorder {variant.reorderUnits} · idx #{variant.targetIndex + 1}
                    </span>
                  </div>

                  <div className="row-inline">
                    {variant.zeroLexicalDrift ? (
                      <span className="badge-mono pass">
                        무어휘변형 검증됨 (0 Lexical Drift)
                      </span>
                    ) : (
                      <span className="badge-mono fail">
                        어휘 변형 감지 ({variant.substantiveChanges})
                      </span>
                    )}
                  </div>

                  <details className="placement-variant-details">
                    <summary className="type-micro secondary">
                      결과 프롬프트 원문 보기 ({variant.content.length} chars)
                    </summary>
                    <pre className="code-block">{variant.content}</pre>
                  </details>
                </article>
              );
            })}
          </div>
        )}
      </section>

      {/* Section 3: Placement Impact Report & Position-Sensitivity Heatmap */}
      <section className="stack-sm" aria-label="Placement sensitivity report">
        <div className="row-between">
          <div className="row-inline">
            <strong className="type-heading">
              3. 위치 민감도 리포트 &amp; 히트맵 (Placement Impact Report)
            </strong>
            {activeSweep && (
              <span className="badge-mono">
                {activeSweep.executionMode === "structural_estimate"
                  ? "$0 structural_estimate"
                  : activeSweep.executionMode}
              </span>
            )}
          </div>

          {sweeps.length > 1 && (
            <div className="row-inline">
              <label
                htmlFor="placement-sweep-switcher"
                className="type-micro muted"
              >
                저장된 스윕:
              </label>
              <select
                id="placement-sweep-switcher"
                className="select-control select-compact mono"
                value={activeSweep?.sweepId ?? ""}
                onChange={(e) => setSelectedSweepId(e.target.value)}
                data-testid="placement-sweep-switcher"
              >
                {sweeps.map((sw, idx) => (
                  <option key={sw.sweepId} value={sw.sweepId}>
                    #{sweeps.length - idx} · {formatRoleLabel(sw.targetRole)} ·{" "}
                    {sw.report.recommendedPosition} (
                    {formatSweepTimestamp(sw.createdAt)})
                  </option>
                ))}
              </select>
            </div>
          )}
        </div>

        {!activeSweep ? (
          <div className="empty-state-box">
            <p className="prose">
              아직 저장된 위치 민감도 스윕 리포트가 없습니다. 위 목록에서 이동할
              문단을 선택한 뒤{" "}
              <strong>위치 민감도 스윕 실행 ($0 구조 분석 + 불변 버전 생성)</strong>
              을 눌러 Top · Middle · Bottom · Inline 위치별 준수율 히트맵을 확인해
              보세요.
            </p>
          </div>
        ) : (
          <div className="stack-md" data-testid="placement-report-section">
            {/* Target Clause Context */}
            <div className="row-between">
              <div className="row-inline">
                <span
                  className="placement-role-pill"
                  data-role={activeSweep.report.targetRole}
                >
                  {formatRoleLabel(activeSweep.report.targetRole)}
                </span>
                <span className="type-micro secondary">
                  {formatExcerpt(activeSweep.report.targetExcerpt, 120)}
                </span>
              </div>
              <span className="mono type-micro muted">
                base {activeSweep.baseVersionId.slice(0, 8)} ·{" "}
                {activeSweep.filePath}
              </span>
            </div>

            {/* 3 KPI Metric Cards */}
            <div className="placement-metric-row">
              <div className="placement-metric-card stack-sm">
                <span className="type-micro muted">
                  위치 민감도 (Position Sensitivity Score)
                </span>
                <div className="row-inline">
                  <strong className="type-title mono tnum">
                    {activeSweep.report.positionSensitivityScore.toFixed(2)}
                  </strong>
                  {activeSweep.report.positionSensitive ? (
                    <span className="badge-mono warn">
                      Position-Sensitive Clause
                    </span>
                  ) : (
                    <span className="badge-mono pass">Stable Clause</span>
                  )}
                </div>
                <span className="type-micro secondary">
                  위치 간 최고·최저 준수율 격차 (≥0.15 시 위치 민감 문구로 경고)
                </span>
              </div>

              <div className="placement-metric-card stack-sm">
                <span className="type-micro muted">
                  중간 소실 델타 (Lost-in-the-Middle Δ)
                </span>
                <div className="row-inline">
                  <strong className="type-title mono tnum">
                    {formatSignedDelta(activeSweep.report.lostInTheMiddleDelta)}
                  </strong>
                  <span
                    className={`badge-mono ${
                      activeSweep.report.lostInTheMiddleDelta >= 0.1
                        ? "warn"
                        : "pass"
                    }`}
                  >
                    {activeSweep.report.lostInTheMiddleDelta >= 0.1
                      ? "중간 구간 저하 뚜렷"
                      : "중간 저하 경미"}
                  </span>
                </div>
                <span className="type-micro secondary">
                  양단(Primacy/Recency) 평균 대비 Middle(20–80%) 준수율 하락폭
                </span>
              </div>

              <div className="placement-metric-card stack-sm">
                <span className="type-micro muted">
                  권장 배치 (Recommended Position)
                </span>
                <div className="row-inline">
                  <strong className="type-title mono">
                    {activeSweep.report.recommendedPosition}
                  </strong>
                  <span className="badge-mono pass">
                    {formatPositionLabel(activeSweep.report.recommendedPosition)}
                  </span>
                </div>
                <span className="type-micro secondary">
                  <strong>$0 {activeSweep.executionMode}</strong> 기준선 · 불변{" "}
                  <code>placement:*</code> 버전{" "}
                  {Object.keys(activeSweep.variantVersions).length}개 생성됨 (실모델
                  Playground A/B 검증 가능)
                </span>
              </div>
            </div>

            {/* Position-Sensitivity Heatmap Table */}
            <div className="placement-heatmap-wrap">
              <table
                className="hairline-table placement-heatmap-table"
                data-testid="placement-heatmap-table"
              >
              <thead>
                <tr>
                  <th>Position</th>
                  <th>Offset Decile (0–100%)</th>
                  <th>Zone</th>
                  <th>Pass / Adherence Rate</th>
                  <th>95% Wilson CI</th>
                  <th>Immutable Version</th>
                </tr>
              </thead>
              <tbody>
                {orderedReportArms.map((arm) => {
                  const cell = heatmapCellByPosition.get(arm.position);
                  const rate = cell ? cell.adherenceRate : arm.passRate;
                  const decile =
                    cell !== undefined
                      ? cell.offsetDecile
                      : Math.min(
                          9,
                          Math.max(0, Math.floor(arm.tokenOffsetRatio * 10)),
                        );
                  const offsetPct = Math.round(arm.tokenOffsetRatio * 100);
                  const tier = computeHeatTier(rate);
                  const versionHash =
                    arm.versionId ||
                    activeSweep.variantVersions[arm.position] ||
                    "";
                  const isRecommended =
                    arm.position === activeSweep.report.recommendedPosition;

                  return (
                    <tr key={arm.position}>
                      <td>
                        <div className="row-inline">
                          <strong className="mono">{arm.position}</strong>
                          {isRecommended && (
                            <span className="badge-mono pass">Recommended</span>
                          )}
                        </div>
                      </td>
                      <td>
                        <div className="row-inline">
                          <DecileBarSvg
                            decile={decile}
                            label={`Position ${arm.position} decile ${decile} (${offsetPct}%)`}
                          />
                          <span className="mono type-micro tnum">
                            D{decile} · {offsetPct}%
                          </span>
                        </div>
                      </td>
                      <td>
                        <span
                          className="placement-zone-pill"
                          data-zone={arm.zone}
                        >
                          {formatZoneLabel(arm.zone)}
                        </span>
                      </td>
                      <td>
                        <span className="placement-heat-cell" data-tier={tier}>
                          <strong className="mono tnum">
                            {formatPercent(rate)}
                          </strong>
                          {arm.runsCompleted > 0 && (
                            <span className="mono type-micro muted">
                              {" "}
                              ({arm.runsPassed}/{arm.runsCompleted})
                            </span>
                          )}
                        </span>
                      </td>
                      <td className="mono tnum type-micro">
                        [{formatPercent(arm.ciLow)}, {formatPercent(arm.ciHigh)}]
                      </td>
                      <td className="mono type-micro">
                        {versionHash ? (
                          <span
                            className="badge-mono"
                            title={`placement:${arm.position} (${versionHash})`}
                          >
                            placement:{arm.position} · {versionHash.slice(0, 8)}
                          </span>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            </div>

            {/* Saved Sweeps Quick Pills (if multiple sweeps exist) */}
            {sweeps.length > 1 && (
              <div
                className="row-inline"
                role="group"
                aria-label="Recent placement sweeps"
              >
                <span className="type-micro muted">최근 스윕 빠른 전환:</span>
                {sweeps.slice(0, 5).map((sw, idx) => (
                  <button
                    key={sw.sweepId}
                    type="button"
                    className={`filter-chip${
                      sw.sweepId === activeSweep.sweepId ? " active" : ""
                    }`}
                    onClick={() => setSelectedSweepId(sw.sweepId)}
                  >
                    #{sweeps.length - idx} {formatRoleLabel(sw.targetRole)} →{" "}
                    {sw.report.recommendedPosition}
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </section>
    </div>
  );
};
