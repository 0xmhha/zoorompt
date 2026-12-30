import React from "react";
import {
  type CustomMascotConfig,
  DEFAULT_MASCOT_ID,
  getBuiltinMascot,
  isBuiltinMascotId,
  type MascotPace,
  type MascotSelectionId,
  type MascotSvgGeometry,
  sanitizeCustomMascotConfig,
} from "../../utils/mascotRegistry";

export interface ZooMascotRunnerProps {
  selection: MascotSelectionId;
  customMascot?: CustomMascotConfig | null;
  pace: MascotPace;
  onClick?: () => void;
  interactive?: boolean;
  testId?: string;
}

const PACE_LABELS: Readonly<Record<MascotPace, string>> = {
  idle: "대기 산책 중 (Idle)",
  active: "작업 실행 중 (Active)",
  turbo: "다중 실험 질주 중 (Turbo)",
};

function resolveActiveMascot(
  selection: Exclude<MascotSelectionId, "off">,
  customMascot?: CustomMascotConfig | null,
): {
  displayName: string;
  geometry: MascotSvgGeometry;
} {
  if (selection === "custom") {
    const safeCustom = sanitizeCustomMascotConfig(customMascot);
    if (safeCustom) {
      return {
        displayName: safeCustom.name,
        geometry: {
          bodyPath: safeCustom.bodyPath,
          legFrontPath: safeCustom.legFrontPath,
          legBackPath: safeCustom.legBackPath,
          tailPath: safeCustom.tailPath,
        },
      };
    }
  }

  const preset = isBuiltinMascotId(selection)
    ? getBuiltinMascot(selection)
    : getBuiltinMascot(DEFAULT_MASCOT_ID);

  return {
    displayName: `${preset.nameKo} (${preset.nameEn})`,
    geometry: preset.geometry,
  };
}

/**
 * Google Colab-inspired top-right running Zoo mascot (`S1B-FE-ZooMascot`).
 * N-10 CSP: Zero inline `style=` attributes, zero external image/GIF URLs.
 * Animation speed is driven purely by CSS keyframes keyed on `data-pace`.
 */
export const ZooMascotRunner: React.FC<ZooMascotRunnerProps> = ({
  selection,
  customMascot,
  pace,
  onClick,
  interactive = true,
  testId,
}) => {
  if (selection === "off") {
    return null;
  }

  const { displayName, geometry } = resolveActiveMascot(
    selection,
    customMascot,
  );
  const paceLabel = PACE_LABELS[pace];
  const tooltip = interactive
    ? `${displayName} · ${paceLabel} (클릭하여 마스코트 설정 열기)`
    : `${displayName} · ${paceLabel}`;
  const ariaLabel = interactive
    ? `Zoo 마스코트: ${displayName}, 속도 ${paceLabel}, 마스코트 설정 열기`
    : `${displayName} 미리보기 (${paceLabel})`;

  const innerTrack = (
    <span className="zoo-mascot-track" aria-hidden="true">
      <span className="zoo-mascot-dust" aria-hidden="true" />
      <svg
        className="zoo-mascot-svg"
        viewBox="0 0 40 24"
        width="38"
        height="22"
        fill="currentColor"
        aria-hidden="true"
      >
        <g className="zoo-mascot-tail">
          {geometry.tailPath ? <path d={geometry.tailPath} /> : null}
        </g>
        <g className="zoo-mascot-leg-back">
          {geometry.legBackPath ? <path d={geometry.legBackPath} /> : null}
        </g>
        <g className="zoo-mascot-body">
          <path d={geometry.bodyPath} fillRule="evenodd" />
          {geometry.detailPath ? (
            <path
              className="zoo-mascot-detail"
              d={geometry.detailPath}
              fillOpacity={0.52}
            />
          ) : null}
        </g>
        <g className="zoo-mascot-leg-front">
          {geometry.legFrontPath ? <path d={geometry.legFrontPath} /> : null}
        </g>
      </svg>
    </span>
  );

  if (!interactive) {
    return (
      <span
        role="img"
        className="zoo-mascot-btn zoo-mascot-preview"
        data-testid={testId ?? "zoo-mascot-preview"}
        data-mascot={selection}
        data-pace={pace}
        title={tooltip}
        aria-label={ariaLabel}
      >
        {innerTrack}
      </span>
    );
  }

  return (
    <button
      type="button"
      className="zoo-mascot-btn"
      data-testid={testId ?? "topbar-zoo-mascot"}
      data-mascot={selection}
      data-pace={pace}
      onClick={onClick}
      title={tooltip}
      aria-label={ariaLabel}
    >
      {innerTrack}
    </button>
  );
};
