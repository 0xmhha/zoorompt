import React from "react";
import type { VersionDTO } from "../../api/schemas";

export interface ExplorerCompareCompactProps {
  versions: VersionDTO[];
  compareVersionId: string | null;
  activeLabel: string;
  onSelectCompareVersion: (versionId: string) => void;
}

export const ExplorerCompareCompact: React.FC<ExplorerCompareCompactProps> = ({
  versions,
  compareVersionId,
  activeLabel,
  onSelectCompareVersion,
}) => {
  return (
    <section
      className="explorer-section"
      data-testid="explorer-section-compare-compact"
    >
      <div className="explorer-section-head">
        <span>COMPARE BASE (v1 → v2)</span>
      </div>
      {versions.length >= 2 ? (
        <div className="explorer-compare-stack">
          <select
            aria-label="Compare baseline version"
            className="select-control select-compact mono explorer-compare-select"
            value={compareVersionId ?? versions[0]?.id ?? ""}
            onChange={(e) => {
              if (e.target.value) {
                onSelectCompareVersion(e.target.value);
              }
            }}
          >
            {versions.map((ver, idx) => (
              <option key={ver.id} value={ver.id}>
                {ver.lineage[0]?.label || `v${idx + 1}`} ({ver.id.slice(0, 6)})
              </option>
            ))}
          </select>
          <div className="explorer-compare-target-row">
            <span className="explorer-compare-arrow" aria-hidden="true">
              →
            </span>
            <span
              className="explorer-compare-target mono"
              title={activeLabel}
            >
              {activeLabel}
            </span>
          </div>
        </div>
      ) : (
        <p className="type-micro muted">
          비교할 버전이 2개 이상 필요합니다.
        </p>
      )}
    </section>
  );
};
