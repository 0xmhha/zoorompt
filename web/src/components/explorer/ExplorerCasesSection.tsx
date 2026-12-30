import React from "react";
import type { CaseDTO, ScenarioDTO } from "../../api/schemas";
import { SidebarItemCard, StatusBadge } from "../atoms";

export interface ExplorerCasesSectionProps {
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  onSelectCase: (c: CaseDTO) => void;
  onSelectScenario: (s: ScenarioDTO) => void;
}

export const ExplorerCasesSection: React.FC<ExplorerCasesSectionProps> = ({
  cases,
  scenarios,
  onSelectCase,
  onSelectScenario,
}) => {
  return (
    <section className="explorer-section" data-testid="explorer-section-cases">
      <div className="explorer-section-head">
        <span>Cases &amp; Scenarios</span>
        <StatusBadge mono>{cases.length + scenarios.length}</StatusBadge>
      </div>
      {cases.length === 0 && scenarios.length === 0 ? (
        <p className="type-micro muted">
          Add a test case or record a multi-turn scenario in Editor/Playground.
        </p>
      ) : (
        <div className="flat-list explorer-card-list">
          {cases.map((c) => (
            <SidebarItemCard
              key={c.id}
              title={c.name}
              titleAttr="Click to load case into Playground"
              bordered
              trailing={
                <StatusBadge tone="neutral" mono>
                  case
                </StatusBadge>
              }
              onClick={() => onSelectCase(c)}
            />
          ))}
          {scenarios.map((s) => (
            <SidebarItemCard
              key={s.id}
              title={s.name}
              titleAttr="Click to load multi-turn scenario into Playground"
              bordered
              trailing={
                <StatusBadge tone="neutral" mono>
                  {`${s.turns.length}T`}
                </StatusBadge>
              }
              onClick={() => onSelectScenario(s)}
            />
          ))}
        </div>
      )}
    </section>
  );
};
