import React from "react";

export type UnderlineTabAccent = "blue" | "teal" | "rose";

export interface UnderlineTabItem {
  id: string;
  label: string;
  badge?: React.ReactNode;
  testId?: string;
}

export interface UnderlineTabsProps {
  tabs: UnderlineTabItem[];
  activeId: string;
  onSelect: (id: string) => void;
  accent?: UnderlineTabAccent;
  ariaLabel: string;
  className?: string;
}

export const UnderlineTabs: React.FC<UnderlineTabsProps> = ({
  tabs,
  activeId,
  onSelect,
  accent = "blue",
  ariaLabel,
  className,
}) => {
  const classes = ["atom-underline-tabs", className ?? ""]
    .filter(Boolean)
    .join(" ");

  return (
    <div
      className={classes}
      role="tablist"
      aria-label={ariaLabel}
      data-accent={accent}
    >
      {tabs.map((tab) => {
        const isActive = tab.id === activeId;
        const hasBadge =
          tab.badge !== undefined &&
          tab.badge !== null &&
          tab.badge !== false &&
          tab.badge !== "";

        return (
          <button
            key={tab.id}
            type="button"
            role="tab"
            aria-selected={isActive}
            className={`atom-underline-tab${isActive ? " active" : ""}`}
            data-testid={tab.testId}
            onClick={() => onSelect(tab.id)}
          >
            <span>{tab.label}</span>
            {hasBadge && (
              <span className="atom-underline-tab-badge">{tab.badge}</span>
            )}
          </button>
        );
      })}
    </div>
  );
};
