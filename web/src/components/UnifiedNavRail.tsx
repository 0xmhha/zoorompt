import React from "react";
import type { NavDestination } from "../state/workspaceReducer";
import {
  IconEditor,
  IconPlayground,
  IconPlugins,
  IconPublish,
  IconSettings,
  IconSidebarToggle,
  IconTimeline,
  IconTutorials,
} from "./Icons";

export interface UnifiedNavRailProps {
  activeNav: NavDestination;
  collapsed: boolean;
  onSelectNav: (nav: NavDestination) => void;
  onToggleCollapsed: () => void;
}

const LIFECYCLE_ITEMS: {
  id: NavDestination;
  label: string;
  shortcut: string;
  Icon: React.FC<{ size?: number }>;
}[] = [
  { id: "editor", label: "Editor", shortcut: "⌘1", Icon: IconEditor },
  { id: "playground", label: "Playground", shortcut: "⌘2", Icon: IconPlayground },
  { id: "timeline", label: "Timeline", shortcut: "⌘3", Icon: IconTimeline },
  { id: "plugins", label: "Plugins", shortcut: "⌘4", Icon: IconPlugins },
  { id: "publish", label: "Publish", shortcut: "⌘5", Icon: IconPublish },
  { id: "tutorials", label: "Tutorials", shortcut: "⌘6", Icon: IconTutorials },
];

/**
 * Unified Collapsible Left Navigation Rail (56px <-> 212px, DESIGN.md §4).
 * Exact canonical 6 lifecycle destinations (⌘1-⌘6) + bottom Settings (⌘,) + ⌘\ toggle.
 */
export const UnifiedNavRail: React.FC<UnifiedNavRailProps> = ({
  activeNav,
  collapsed,
  onSelectNav,
  onToggleCollapsed,
}) => {
  return (
    <nav
      className={`nav-rail${collapsed ? "" : " expanded"}`}
      aria-label="Workbench navigation"
      data-collapsed={collapsed ? "true" : "false"}
    >
      <div className="nav-group">
        {LIFECYCLE_ITEMS.map(({ id, label, shortcut, Icon }) => {
          const isActive = activeNav === id;
          return (
            <button
              key={id}
              type="button"
              className={`nav-item${isActive ? " active" : ""}`}
              aria-current={isActive ? "page" : undefined}
              title={`${label} (${shortcut})`}
              onClick={() => onSelectNav(id)}
            >
              <Icon size={17} />
              <span className="nav-label">{label}</span>
              <span className="nav-shortcut">{shortcut}</span>
            </button>
          );
        })}
      </div>

      <div className="nav-bottom">
        <button
          type="button"
          className={`nav-item${activeNav === "settings" ? " active" : ""}`}
          aria-current={activeNav === "settings" ? "page" : undefined}
          title="Settings & Security (⌘,)"
          onClick={() => onSelectNav("settings")}
        >
          <IconSettings size={17} />
          <span className="nav-label">Settings</span>
          <span className="nav-shortcut">⌘,</span>
        </button>

        <button
          type="button"
          className="nav-item"
          title={collapsed ? "Expand sidebar (⌘\\)" : "Collapse sidebar (⌘\\)"}
          aria-label={collapsed ? "Expand navigation rail" : "Collapse navigation rail"}
          onClick={onToggleCollapsed}
        >
          <IconSidebarToggle size={16} />
          <span className="nav-label">{collapsed ? "Expand" : "Collapse"}</span>
          <span className="nav-shortcut">⌘\</span>
        </button>
      </div>
    </nav>
  );
};
