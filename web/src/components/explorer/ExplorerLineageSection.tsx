import React from "react";
import type { VersionDTO } from "../../api/schemas";
import { SidebarItemCard, StatusBadge } from "../atoms";

export interface ExplorerLineageSectionProps {
  versions: VersionDTO[];
  activeVersionId: string | null;
  compareVersionId: string | null;
  hasActiveProject: boolean;
  showVersionImport: boolean;
  showCompareBase: boolean;
  onOpenImportVersion: () => void;
  onSelectVersion: (versionId: string) => void;
  onSelectCompareVersion: (versionId: string) => void;
}

export const ExplorerLineageSection: React.FC<ExplorerLineageSectionProps> = ({
  versions,
  activeVersionId,
  compareVersionId,
  hasActiveProject,
  showVersionImport,
  showCompareBase,
  onOpenImportVersion,
  onSelectVersion,
  onSelectCompareVersion,
}) => {
  return (
    <section
      className="explorer-section"
      data-testid="explorer-section-lineage"
    >
      <div className="explorer-section-head">
        <span>Version Lineage ({versions.length})</span>
        {showVersionImport && hasActiveProject && (
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={onOpenImportVersion}
            title="Import prompt file or skill folder (F-01, F-37)"
          >
            <span>+ Import</span>
          </button>
        )}
      </div>

      {showCompareBase && versions.length >= 2 && (
        <div className="stack-sm mb-6">
          <label className="type-micro muted">
            Compare Base (v1):
            <select
              aria-label="Compare baseline version"
              className="select-control select-compact mono"
              value={compareVersionId ?? ""}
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
          </label>
        </div>
      )}

      {versions.length === 0 ? (
        <p className="type-micro muted">
          No versions yet. Import a file/skill or save from the Editor.
        </p>
      ) : (
        <div className="flat-list explorer-card-list">
          {versions.map((ver, idx) => {
            const label = ver.lineage[0]?.label || `v${idx + 1}`;
            const origin = ver.lineage[0]?.originKind || "edit";
            const isBase = compareVersionId === ver.id;
            const isHead = activeVersionId === ver.id;
            return (
              <SidebarItemCard
                key={ver.id}
                title={`${idx > 0 ? "↳ " : ""}${label}`}
                subtitle={`v${idx + 1} · ${origin}`}
                active={isHead}
                accentBar={true}
                bordered={showCompareBase}
                trailing={
                  showCompareBase ? (
                    <StatusBadge tone={isHead ? "info" : "neutral"} mono>
                      {`v${idx + 1}·${origin}`}
                    </StatusBadge>
                  ) : undefined
                }
                titleAttr={
                  showCompareBase && versions.length >= 2 && isBase
                    ? `${label} (Compare Base)`
                    : label
                }
                onClick={() => onSelectVersion(ver.id)}
              />
            );
          })}
        </div>
      )}
    </section>
  );
};
