import React from "react";
import type { ExperimentSummaryDTO } from "../../api/schemas";
import { SidebarItemCard, StatusBadge, type StatusBadgeTone } from "../atoms";

export interface ExplorerExperimentsSectionProps {
  experiments: ExperimentSummaryDTO[];
  activeExperimentId: string | null;
  onSelectExperiment: (expId: string) => void;
}

export function resolveExperimentVerdictTone(raw: string): StatusBadgeTone {
  const lower = raw.trim().toLowerCase();
  if (
    lower.includes("fail") ||
    lower.includes("loss") ||
    lower.includes("error") ||
    lower === "cancelled"
  ) {
    return "fail";
  }
  if (
    lower.includes("draft") ||
    lower.includes("running") ||
    lower.includes("paused") ||
    lower === "ready" ||
    lower === "hold"
  ) {
    return "warn";
  }
  if (lower.includes("win") || lower === "passed" || lower === "completed") {
    return "pass";
  }
  if (lower.includes("tie")) {
    return "neutral";
  }
  return "neutral";
}

export const ExplorerExperimentsSection: React.FC<
  ExplorerExperimentsSectionProps
> = ({ experiments, activeExperimentId, onSelectExperiment }) => {
  return (
    <section
      className="explorer-section"
      data-testid="explorer-section-experiments"
    >
      <div className="explorer-section-head">
        <span>Experiments</span>
        <StatusBadge mono>{experiments.length}</StatusBadge>
      </div>
      {experiments.length === 0 ? (
        <p className="type-micro muted">No experiments created yet.</p>
      ) : (
        <div className="flat-list explorer-card-list">
          {experiments.map((exp) => {
            const topVerdict = exp.verdicts[0]?.result ?? exp.status;
            const verdictTone = resolveExperimentVerdictTone(topVerdict);
            return (
              <SidebarItemCard
                key={exp.id}
                title={exp.name}
                bordered
                accentBar
                active={activeExperimentId === exp.id}
                trailing={
                  <StatusBadge tone={verdictTone} mono>
                    {topVerdict}
                  </StatusBadge>
                }
                onClick={() => onSelectExperiment(exp.id)}
              />
            );
          })}
        </div>
      )}
    </section>
  );
};
