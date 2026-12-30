import React from "react";
import type { InstalledPluginDTO } from "../api/schemas";
import type { NavDestination } from "../state/workspaceReducer";
import {
  IconEditor,
  IconPlaybook,
  IconPlayground,
  IconPlugins,
  IconPublish,
  IconSettings,
  IconSidebarToggle,
  IconTimeline,
  IconTutorials,
  PluginIcon,
} from "./Icons";

export interface UnifiedNavRailProps {
  activeNav: NavDestination;
  collapsed: boolean;
  onSelectNav: (nav: NavDestination) => void;
  onToggleCollapsed: () => void;
  installedPlugins?: InstalledPluginDTO[];
  activePluginInstallId?: string | null;
  onSelectPluginPanel?: (installId: string) => void;
}

const LIFECYCLE_ITEMS: {
  id: NavDestination;
  label: string;
  shortcut: string;
  tooltip: string;
  Icon: React.FC<{ size?: number }>;
}[] = [
  {
    id: "editor",
    label: "Editor",
    shortcut: "⌘1",
    tooltip: "Editor — 프롬프트/스킬 작성 · 즉시 실행 · AI 최적화 (⌘1)",
    Icon: IconEditor,
  },
  {
    id: "playground",
    label: "Playground",
    shortcut: "⌘2",
    tooltip: "Playground — A/B 비교 테스트 & 디버깅 실험실 (⌘2)",
    Icon: IconPlayground,
  },
  {
    id: "timeline",
    label: "Timeline",
    shortcut: "⌘3",
    tooltip: "Timeline — Synced Diff & 턴별 심층 디버깅 (⌘3)",
    Icon: IconTimeline,
  },
  {
    id: "playbook",
    label: "Playbook",
    shortcut: "⌘7",
    tooltip: "Playbook (⌘7)",
    Icon: IconPlaybook,
  },
  {
    id: "plugins",
    label: "Plugins",
    shortcut: "⌘4",
    tooltip: "Plugins (⌘4)",
    Icon: IconPlugins,
  },
  {
    id: "publish",
    label: "Publish",
    shortcut: "⌘5",
    tooltip: "Publish (⌘5)",
    Icon: IconPublish,
  },
  {
    id: "tutorials",
    label: "Tutorials",
    shortcut: "⌘6",
    tooltip: "Tutorials (⌘6)",
    Icon: IconTutorials,
  },
];

/**
 * Unified Collapsible Left Navigation Rail (64px <-> 212px, DESIGN.md §4).
 * Core workbench destinations (⌘1-⌘7) + Remix IDE / VS Code-style dynamic
 * Active Plugins section + bottom Settings (⌘,) & ⌘\ collapse toggle.
 */
export const UnifiedNavRail: React.FC<UnifiedNavRailProps> = ({
  activeNav,
  collapsed,
  onSelectNav,
  onToggleCollapsed,
  installedPlugins,
  activePluginInstallId = null,
  onSelectPluginPanel,
}) => {
  const activePlugins = (installedPlugins ?? []).filter(
    (p) => p.status === "approved",
  );

  return (
    <nav
      className={`nav-rail${collapsed ? "" : " expanded"}`}
      aria-label="Workbench navigation"
      data-collapsed={collapsed ? "true" : "false"}
    >
      <div className="nav-rail-top">
        <div className="nav-group">
          {LIFECYCLE_ITEMS.map(({ id, label, shortcut, tooltip, Icon }) => {
            const isActive = activeNav === id;
            const displayLabel =
              id === "playground" && collapsed ? "A/B Lab" : label;
            return (
              <button
                key={id}
                type="button"
                className={`nav-item${isActive ? " active" : ""}`}
                data-zone={id}
                aria-current={isActive ? "page" : undefined}
                title={tooltip}
                onClick={() => onSelectNav(id)}
              >
                <Icon size={17} />
                <span className="nav-label">{displayLabel}</span>
                <span className="nav-shortcut">{shortcut}</span>
              </button>
            );
          })}
        </div>

        <div className="nav-rail-divider" role="separator" aria-hidden="true" />

        <div className="nav-plugin-section" aria-label="Active plugins">
          {!collapsed && (
            <div className="nav-section-header">
              <span>ACTIVE PLUGINS</span>
              {activePlugins.length > 0 && (
                <span className="nav-section-count mono">
                  {activePlugins.length}
                </span>
              )}
            </div>
          )}

          {activePlugins.length > 0 ? (
            <div className="nav-group nav-plugin-list">
              {activePlugins.map((plugin) => {
                const isPluginActive =
                  activeNav === "plugin_panel" &&
                  activePluginInstallId === plugin.installId;
                const label = plugin.ui?.sidebarLabel ?? plugin.name;
                const categoryOrExt =
                  plugin.ui?.category ?? plugin.extensionPoints.join(", ");
                const tooltip = `${plugin.name} (${categoryOrExt}) — 클릭해서 플러그인 패널 열기`;

                return (
                  <button
                    key={plugin.installId}
                    type="button"
                    className={`nav-item nav-plugin-item${isPluginActive ? " active" : ""}`}
                    aria-current={isPluginActive ? "page" : undefined}
                    title={tooltip}
                    data-plugin-id={plugin.pluginId}
                    onClick={() => onSelectPluginPanel?.(plugin.installId)}
                  >
                    <span className="nav-plugin-icon-wrap">
                      <PluginIcon icon={plugin.ui?.sidebarIcon} size={17} />
                      <span className="nav-plugin-dot" aria-hidden="true" />
                    </span>
                    <span className="nav-label">{label}</span>
                  </button>
                );
              })}
            </div>
          ) : (
            !collapsed && (
              <button
                type="button"
                className="nav-item nav-plugin-add"
                title="플러그인 관리자에서 새 플러그인 추가 (⌘4)"
                onClick={() => onSelectNav("plugins")}
              >
                <IconPlugins size={15} />
                <span className="nav-label">+ Add Plugin</span>
              </button>
            )
          )}
        </div>
      </div>

      <div className="nav-bottom">
        <button
          type="button"
          className={`nav-item${activeNav === "settings" ? " active" : ""}`}
          data-zone="settings"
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
          className="nav-item nav-rail-collapse-btn"
          title={collapsed ? "Expand sidebar (⌘\\)" : "Collapse sidebar (⌘\\)"}
          aria-label={
            collapsed ? "Expand navigation rail" : "Collapse navigation rail"
          }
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
