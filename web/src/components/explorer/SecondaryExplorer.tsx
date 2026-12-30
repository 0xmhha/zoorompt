import React from "react";
import type {
  CaseDTO,
  ExperimentSummaryDTO,
  HistorySearchItemDTO,
  ScenarioDTO,
  VersionDTO,
} from "../../api/schemas";
import type { NavDestination } from "../../state/workspaceReducer";
import { ExplorerCasesSection } from "./ExplorerCasesSection";
import { ExplorerCompareCompact } from "./ExplorerCompareCompact";
import { ExplorerExperimentsSection } from "./ExplorerExperimentsSection";
import { ExplorerFilesSection } from "./ExplorerFilesSection";
import { ExplorerHeader } from "./ExplorerHeader";
import {
  ExplorerHistorySection,
  type HistorySearchQuery,
} from "./ExplorerHistorySection";
import { ExplorerLineageSection } from "./ExplorerLineageSection";

export {
  ExplorerCasesSection,
  type ExplorerCasesSectionProps,
} from "./ExplorerCasesSection";
export {
  ExplorerCompareCompact,
  type ExplorerCompareCompactProps,
} from "./ExplorerCompareCompact";
export {
  ExplorerExperimentsSection,
  resolveExperimentVerdictTone,
  type ExplorerExperimentsSectionProps,
} from "./ExplorerExperimentsSection";
export {
  ExplorerFilesSection,
  type ExplorerFilesSectionProps,
} from "./ExplorerFilesSection";
export {
  ExplorerHeader,
  type ExplorerHeaderProps,
} from "./ExplorerHeader";
export {
  ExplorerHistorySection,
  HISTORY_PREVIEW_LIMIT,
  resolveHistoryBadgeTone,
  type ExplorerHistorySectionProps,
  type HistorySearchQuery,
} from "./ExplorerHistorySection";
export {
  ExplorerLineageSection,
  type ExplorerLineageSectionProps,
} from "./ExplorerLineageSection";

export interface ExplorerTabConfig {
  title: string;
  footerHint?: string;
  showFiles: boolean;
  showVersionLineage: boolean;
  showVersionImport: boolean;
  showCompareBase: boolean;
  showCompareBaseCompact: boolean;
  showCasesScenarios: boolean;
  showExperiments: boolean;
  showChangeHistory: boolean;
}

export function getExplorerConfig(nav: NavDestination): ExplorerTabConfig {
  switch (nav) {
    case "editor":
      return {
        title: "Editor · 파일 및 버전",
        footerHint: "편집 및 버전 관리 항목만 표시됩니다",
        showFiles: true,
        showVersionLineage: true,
        showVersionImport: true,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: false,
        showChangeHistory: false,
      };
    case "playground":
      return {
        title: "A/B Lab · 테스트 & 실험",
        showFiles: false,
        showVersionLineage: true,
        showVersionImport: false,
        showCompareBase: true,
        showCompareBaseCompact: false,
        showCasesScenarios: true,
        showExperiments: true,
        showChangeHistory: false,
      };
    case "timeline":
      return {
        title: "Timeline · 실험 & 변경 이력",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: true,
        showCasesScenarios: false,
        showExperiments: true,
        showChangeHistory: true,
      };
    case "playbook":
      return {
        title: "Playbook · 근거 실험 & 이력",
        footerHint: "Playbook 근거 빠른 탐색",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: true,
        showChangeHistory: true,
      };
    default:
      return {
        title: "",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: false,
        showChangeHistory: false,
      };
  }
}

export interface SecondaryExplorerProps {
  activeNav: NavDestination;
  hasActiveProject: boolean;
  loading?: boolean;
  versions: VersionDTO[];
  activeVersionId: string | null;
  compareVersionId: string | null;
  activeFilePath: string;
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  experiments: ExperimentSummaryDTO[];
  activeExperimentId: string | null;
  historyItems: HistorySearchItemDTO[];
  historySearching?: boolean;
  defaultAdvFiltersOpen?: boolean;
  initialHistoryModelFilter?: string;
  initialHistoryIncludeTutorials?: boolean;
  onClose?: () => void;
  onOpenImportVersion: () => void;
  onSelectVersion: (versionId: string) => void;
  onSelectCompareVersion: (versionId: string) => void;
  onSelectFile: (path: string) => void;
  onSelectCase: (c: CaseDTO) => void;
  onSelectScenario: (s: ScenarioDTO) => void;
  onSelectExperiment: (expId: string) => void;
  onOpenHistoryHit: (item: HistorySearchItemDTO) => void;
  onSearchHistory: (query: HistorySearchQuery) => void;
}

export const SecondaryExplorer: React.FC<SecondaryExplorerProps> = ({
  activeNav,
  hasActiveProject,
  loading = false,
  versions,
  activeVersionId,
  compareVersionId,
  activeFilePath,
  cases,
  scenarios,
  experiments,
  activeExperimentId,
  historyItems,
  historySearching = false,
  defaultAdvFiltersOpen = false,
  initialHistoryModelFilter = "",
  initialHistoryIncludeTutorials = false,
  onClose,
  onOpenImportVersion,
  onSelectVersion,
  onSelectCompareVersion,
  onSelectFile,
  onSelectCase,
  onSelectScenario,
  onSelectExperiment,
  onOpenHistoryHit,
  onSearchHistory,
}) => {
  const config = getExplorerConfig(activeNav);

  const activeVersion =
    versions.find((v) => v.id === activeVersionId) ??
    versions[versions.length - 1];
  const activeVersionIndex = activeVersion
    ? versions.findIndex((v) => v.id === activeVersion.id)
    : -1;
  const activeVersionLabel = activeVersion
    ? activeVersion.lineage[0]?.label ||
      `v${activeVersionIndex >= 0 ? activeVersionIndex + 1 : versions.length}`
    : "v2";
  const files = activeVersion?.files ?? [];

  return (
    <aside
      className="explorer-pane"
      aria-label="Project explorer"
      data-testid="secondary-explorer"
      data-explorer-nav={activeNav}
    >
      <ExplorerHeader title={config.title} onClose={onClose} />

      <div className="explorer-scroll">
        {loading ? (
          <div className="explorer-section skeleton-stack" aria-busy="true">
            <div className="skeleton-bar skeleton-bar-short" />
            <div className="skeleton-bar" />
            <div className="skeleton-bar skeleton-bar-med" />
            <div className="skeleton-bar" />
          </div>
        ) : (
          <>
            {config.showFiles && (
              <ExplorerFilesSection
                files={files}
                activeFilePath={activeFilePath}
                onSelectFile={onSelectFile}
              />
            )}

            {config.showVersionLineage && (
              <ExplorerLineageSection
                versions={versions}
                activeVersionId={activeVersionId}
                compareVersionId={compareVersionId}
                hasActiveProject={hasActiveProject}
                showVersionImport={config.showVersionImport}
                showCompareBase={config.showCompareBase}
                onOpenImportVersion={onOpenImportVersion}
                onSelectVersion={onSelectVersion}
                onSelectCompareVersion={onSelectCompareVersion}
              />
            )}

            {config.showCompareBaseCompact && (
              <ExplorerCompareCompact
                versions={versions}
                compareVersionId={compareVersionId}
                activeLabel={activeVersionLabel}
                onSelectCompareVersion={onSelectCompareVersion}
              />
            )}

            {config.showCasesScenarios && (
              <ExplorerCasesSection
                cases={cases}
                scenarios={scenarios}
                onSelectCase={onSelectCase}
                onSelectScenario={onSelectScenario}
              />
            )}

            {config.showExperiments && (
              <ExplorerExperimentsSection
                experiments={experiments}
                activeExperimentId={activeExperimentId}
                onSelectExperiment={onSelectExperiment}
              />
            )}

            {config.showChangeHistory && (
              <ExplorerHistorySection
                historyItems={historyItems}
                historySearching={historySearching}
                defaultAdvFiltersOpen={defaultAdvFiltersOpen}
                initialModelFilter={initialHistoryModelFilter}
                initialIncludeTutorials={initialHistoryIncludeTutorials}
                onOpenHistoryHit={onOpenHistoryHit}
                onSearchHistory={onSearchHistory}
              />
            )}
          </>
        )}
      </div>

      {config.footerHint && (
        <div className="explorer-footer-hint" data-testid="explorer-footer-hint">
          {config.footerHint}
        </div>
      )}
    </aside>
  );
};
