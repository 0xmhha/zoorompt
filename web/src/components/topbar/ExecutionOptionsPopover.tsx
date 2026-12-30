import React, { useEffect, useRef, useState } from "react";
import type {
  EffortLevel,
  LayoutPreset,
  RunnerHarnessMode,
  UIExperienceMode,
} from "../../state/workspaceReducer";
import {
  formatShortEffort,
  getSupportedEffortsForRunner,
  normalizeEffortForRunner,
} from "../../utils/effortCatalog";
import { StatusBadge } from "../atoms";

export { formatShortEffort };

export interface ExecutionOptionsPopoverProps {
  selectedRunner?: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  uiMode?: UIExperienceMode;
  layoutPreset: LayoutPreset;
  spentUsd: number;
  costCap: number;
  onChangeMode: (mode: RunnerHarnessMode) => void;
  onChangeEffort: (effort: EffortLevel) => void;
  onSetUIMode?: (mode: UIExperienceMode) => void;
  onApplyLayoutPreset: (preset: LayoutPreset) => void;
  /** Optional initial open flag for clean SSR unit testing. */
  defaultOpen?: boolean;
}

export const ExecutionOptionsPopover: React.FC<ExecutionOptionsPopoverProps> = ({
  selectedRunner = "claudecode",
  selectedMode,
  selectedEffort,
  uiMode = "guided",
  layoutPreset,
  spentUsd,
  costCap,
  onChangeMode,
  onChangeEffort,
  onSetUIMode,
  onApplyLayoutPreset,
  defaultOpen = false,
}) => {
  const [open, setOpen] = useState(defaultOpen);
  const wrapRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
      }
    };
    const handleMouseDown = (e: MouseEvent) => {
      if (
        wrapRef.current &&
        e.target instanceof Node &&
        !wrapRef.current.contains(e.target)
      ) {
        setOpen(false);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    window.addEventListener("mousedown", handleMouseDown);
    return () => {
      window.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("mousedown", handleMouseDown);
    };
  }, [open]);

  const supportedEfforts = getSupportedEffortsForRunner(selectedRunner);
  const normalizedEffort = normalizeEffortForRunner(
    selectedRunner,
    selectedEffort,
  );
  const activeEffortOption =
    supportedEfforts.find((opt) => opt.value === normalizedEffort) ??
    supportedEfforts[0];
  const effortShort = formatShortEffort(selectedEffort);
  const isAdvanced = uiMode === "advanced";
  const costWarning = costCap > 0 && spentUsd >= costCap;

  return (
    <div className="topbar-exec-wrap" ref={wrapRef}>
      <button
        type="button"
        className={`topbar-exec-trigger${open ? " active" : ""}`}
        data-testid="topbar-exec-options-btn"
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-label="실행 및 워크스페이스 옵션 (Execution Options)"
        title={`실행 옵션: ${selectedMode} · effort ${selectedEffort} · ${isAdvanced ? "고급" : "간편"} 모드`}
        onClick={() => setOpen((prev) => !prev)}
      >
        <span className="mono">
          {selectedMode} · {effortShort}
        </span>
        {spentUsd > 0 && (
          <span className="topbar-exec-spend mono">${spentUsd.toFixed(3)}</span>
        )}
        <span className="topbar-exec-chevron" aria-hidden="true">
          ▾
        </span>
      </button>

      {open && (
        <div
          className="topbar-exec-popover"
          data-testid="topbar-exec-options-popover"
          role="dialog"
          aria-label="실행 및 워크스페이스 옵션"
        >
          <div className="topbar-exec-row">
            <label
              htmlFor="topbar-exec-mode-select"
              className="topbar-exec-label"
            >
              실행 모드 (Mode)
            </label>
            <select
              id="topbar-exec-mode-select"
              aria-label="Harness isolation mode"
              className="select-control mono"
              value={selectedMode}
              onChange={(e) =>
                onChangeMode(e.target.value as RunnerHarnessMode)
              }
              title="F-06 dual execution mode: harness vs controlled"
            >
              <option value="harness">harness</option>
              <option value="controlled">controlled</option>
            </select>
            <p className="topbar-exec-hint">
              {selectedMode === "harness"
                ? "실제 에이전트 하네스 환경 그대로 스킬·플러그인 실전 동작을 측정합니다."
                : "기본 하네스를 제거(--bare)하고 프롬프트 문장 자체의 순수 효과만 격리 측정합니다."}
            </p>
          </div>

          <div className="topbar-exec-row">
            <label
              htmlFor="topbar-exec-effort-select"
              className="topbar-exec-label"
            >
              추론 깊이 (Effort)
            </label>
            <select
              id="topbar-exec-effort-select"
              aria-label="Reasoning effort level"
              className="select-control mono"
              value={normalizedEffort}
              onChange={(e) => onChangeEffort(e.target.value as EffortLevel)}
              title="F-07 pinned effort level"
            >
              {supportedEfforts.map((opt) => (
                <option
                  key={opt.value}
                  value={opt.value}
                  title={opt.description}
                >
                  {opt.value} — {opt.description}
                </option>
              ))}
            </select>
            <p className="topbar-exec-hint">
              {activeEffortOption
                ? `A/B 비교 시 추론 깊이를 고정합니다 — ${activeEffortOption.label}: ${activeEffortOption.description} (${supportedEfforts.map((o) => o.value).join(" · ")}).`
                : "A/B 비교 시 추론 깊이를 고정합니다."}
            </p>
          </div>

          <hr className="topbar-exec-divider" />

          <div className="topbar-exec-row">
            <span className="topbar-exec-label">화면 경험 (UI Mode)</span>
            <button
              type="button"
              className="guided-mode-pill"
              data-mode={uiMode}
              data-testid="topbar-ui-mode-toggle"
              aria-pressed={isAdvanced}
              onClick={() => onSetUIMode?.(isAdvanced ? "guided" : "advanced")}
              title={
                isAdvanced
                  ? "현재 고급 모드 — 클릭하여 간편 모드로 전환"
                  : "현재 간편 모드 — 클릭하여 고급 모드로 전환"
              }
            >
              <span
                className={`guided-mode-btn${!isAdvanced ? " active" : ""}`}
              >
                간편
              </span>
              <span
                className={`guided-mode-btn${isAdvanced ? " active" : ""}`}
              >
                고급
              </span>
            </button>
            <p className="topbar-exec-hint">
              {isAdvanced
                ? "통계 검정·블라인드 평가·상세 보안 제어 패널을 모두 표시합니다."
                : "핵심 프롬프트 편집·AI 최적화·빠른 A/B 비교 도구만 간결하게 표시합니다."}
            </p>
          </div>

          <div className="topbar-exec-row">
            <label
              htmlFor="topbar-exec-layout-select"
              className="topbar-exec-label"
            >
              레이아웃 (Layout)
            </label>
            <select
              id="topbar-exec-layout-select"
              aria-label="Workspace layout preset"
              className="select-control"
              value={layoutPreset}
              onChange={(e) =>
                onApplyLayoutPreset(e.target.value as LayoutPreset)
              }
              title="INF-13 Workspace Layout Presets"
            >
              <option value="default">Layout: Standard</option>
              <option value="focus_writing">Focus Writing</option>
              <option value="diff_analysis">Diff Analysis</option>
              <option value="timeline_fullscreen">Timeline Fullscreen</option>
            </select>
          </div>

          <div
            className="topbar-exec-cost"
            title="Session spend vs cost cap (N-05)"
          >
            <span className="topbar-exec-label">세션 비용 한도 (N-05)</span>
            <StatusBadge
              tone={costWarning ? "warn" : "neutral"}
              mono
              className="cost-meter"
              testId="topbar-cost-meter"
              title="Session spend vs cost cap (N-05)"
            >
              {`$${spentUsd.toFixed(3)} / $${costCap.toFixed(2)}`}
            </StatusBadge>
          </div>
        </div>
      )}
    </div>
  );
};
