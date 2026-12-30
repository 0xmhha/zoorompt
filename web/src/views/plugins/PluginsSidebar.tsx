import React, { useMemo, useState } from "react";
import type { CatalogPluginDTO, InstalledPluginDTO } from "../../api/schemas";
import { PluginIcon } from "../../components/Icons";
import { StatusBadge } from "../../components/atoms";
import {
  CANONICAL_PLUGIN_CATEGORIES,
  formatCategoryLabel,
  pluginStatusToBadgeTone,
  resolvePluginCategory,
  resolvePluginIconName,
} from "./PluginDetailHeader";

export interface PluginsSidebarProps {
  installed: InstalledPluginDTO[];
  catalog: CatalogPluginDTO[];
  installedByPluginId: Map<string, InstalledPluginDTO>;
  selectedKey: string;
  searchQuery: string;
  selectedCategory: string;
  scanBusy: boolean;
  scanningCatalogId: string | null;
  onChangeSearchQuery: (query: string) => void;
  onSelectCategory: (category: string) => void;
  onSelectInstalled: (installId: string) => void;
  onSelectCatalog: (pluginId: string) => void;
  onInstallCatalog: (cat: CatalogPluginDTO) => Promise<void>;
  onOpenLocalInstall: () => void;
}

function matchesCategory(
  selectedCategory: string,
  uiCategory: string | undefined,
  extensionPoints: InstalledPluginDTO["extensionPoints"],
): boolean {
  if (selectedCategory === "all") return true;
  if (selectedCategory === "Appearance") {
    return uiCategory === "Appearance" || extensionPoints.includes("theme");
  }
  return resolvePluginCategory(uiCategory, extensionPoints) === selectedCategory;
}

function matchesSearch(
  query: string,
  fields: ReadonlyArray<string | undefined>,
): boolean {
  const normalized = query.trim().toLowerCase();
  if (!normalized) return true;
  return fields.some(
    (field) => field !== undefined && field.toLowerCase().includes(normalized),
  );
}

export const PluginsSidebar: React.FC<PluginsSidebarProps> = ({
  installed,
  catalog,
  installedByPluginId,
  selectedKey,
  searchQuery,
  selectedCategory,
  scanBusy,
  scanningCatalogId,
  onChangeSearchQuery,
  onSelectCategory,
  onSelectInstalled,
  onSelectCatalog,
  onInstallCatalog,
  onOpenLocalInstall,
}) => {
  const [installedOpen, setInstalledOpen] = useState(true);
  const [recommendedOpen, setRecommendedOpen] = useState(true);

  const categoryOptions = useMemo(() => {
    const ordered: string[] = [...CANONICAL_PLUGIN_CATEGORIES];
    const seen = new Set<string>(ordered);
    for (const item of catalog) {
      const cat = item.ui?.category;
      if (cat && !seen.has(cat)) {
        seen.add(cat);
        ordered.push(cat);
      }
    }
    for (const item of installed) {
      const cat = item.ui?.category;
      if (cat && !seen.has(cat)) {
        seen.add(cat);
        ordered.push(cat);
      }
    }
    return ordered;
  }, [catalog, installed]);

  const filteredInstalled = useMemo(
    () =>
      installed.filter(
        (plg) =>
          matchesCategory(
            selectedCategory,
            plg.ui?.category,
            plg.extensionPoints,
          ) &&
          matchesSearch(searchQuery, [
            plg.name,
            plg.pluginId,
            plg.ui?.summary,
            plg.ui?.category,
            plg.extensionPoints.join(" "),
          ]),
      ),
    [installed, searchQuery, selectedCategory],
  );

  const filteredCatalog = useMemo(
    () =>
      catalog.filter(
        (cat) =>
          matchesCategory(
            selectedCategory,
            cat.ui?.category,
            cat.extensionPoints,
          ) &&
          matchesSearch(searchQuery, [
            cat.name,
            cat.id,
            cat.description,
            cat.ui?.summary,
            cat.ui?.category,
            cat.extensionPoints.join(" "),
          ]),
      ),
    [catalog, searchQuery, selectedCategory],
  );

  return (
    <aside
      className="vsc-plugins-sidebar"
      data-testid="vsc-plugins-sidebar"
      aria-label="Extensions sidebar"
    >
      <div className="vsc-plugins-sidebar-head">
        <span>EXTENSIONS</span>
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          data-testid="vsc-open-local-install-btn"
          onClick={onOpenLocalInstall}
          title="Scan and install from local folder or pinned Git commit SHA"
        >
          <span>+ Local / Git</span>
        </button>
      </div>

      <div className="vsc-plugins-search-box">
        <input
          type="search"
          className="input-control"
          aria-label="Search plugins in catalog"
          placeholder="Search plugins in catalog..."
          data-testid="vsc-plugins-search-input"
          value={searchQuery}
          onChange={(e) => onChangeSearchQuery(e.target.value)}
        />
        <select
          className="select-control"
          aria-label="Filter plugins by category"
          data-testid="vsc-plugins-category-select"
          value={selectedCategory}
          onChange={(e) => onSelectCategory(e.target.value)}
        >
          <option value="all">All Categories</option>
          {categoryOptions.map((catName) => (
            <option key={catName} value={catName}>
              {formatCategoryLabel(catName)}
            </option>
          ))}
        </select>
      </div>

      <div className="vsc-plugins-sections">
        {/* 1. INSTALLED (N) */}
        <section aria-label="Installed plugins">
          <button
            type="button"
            className="vsc-plugins-group-header"
            data-testid="vsc-group-installed"
            aria-expanded={installedOpen}
            onClick={() => setInstalledOpen((prev) => !prev)}
          >
            <span>
              {installedOpen ? "▾" : "▸"} INSTALLED
            </span>
            <span className="badge-mono">
              {filteredInstalled.length === installed.length
                ? installed.length
                : `${filteredInstalled.length}/${installed.length}`}
            </span>
          </button>

          {installedOpen &&
            (filteredInstalled.length === 0 ? (
              <div className="explorer-section">
                <span className="type-micro muted">
                  {installed.length === 0
                    ? "No plugins installed yet."
                    : "No installed plugins match filter."}
                </span>
              </div>
            ) : (
              <div role="listbox" aria-label="Installed extensions list">
                {filteredInstalled.map((plg) => {
                  const rowKey = `installed:${plg.installId}`;
                  const isActive = selectedKey === rowKey;
                  const iconName = resolvePluginIconName(
                    plg.ui?.sidebarIcon,
                    plg.extensionPoints,
                  );
                  const subtitle =
                    plg.ui?.summary || plg.extensionPoints.join(", ");

                  return (
                    <div
                      key={plg.installId}
                      role="option"
                      aria-selected={isActive}
                      tabIndex={0}
                      className={`vsc-plugin-list-item${isActive ? " active" : ""}`}
                      data-testid={`vsc-installed-row-${plg.installId}`}
                      onClick={() => onSelectInstalled(plg.installId)}
                      onKeyDown={(e) => {
                        if (
                          e.target === e.currentTarget &&
                          (e.key === "Enter" || e.key === " ")
                        ) {
                          e.preventDefault();
                          onSelectInstalled(plg.installId);
                        }
                      }}
                    >
                      <span className="vsc-plugin-list-icon">
                        <PluginIcon icon={iconName} size={17} />
                      </span>
                      <span className="vsc-plugin-list-text">
                        <span className="vsc-plugin-list-title">{plg.name}</span>
                        <span className="vsc-plugin-list-desc">
                          {subtitle} · {plg.pluginId} v{plg.version}
                        </span>
                      </span>
                      <StatusBadge
                        tone={pluginStatusToBadgeTone(plg.status)}
                        mono
                        dot={plg.status === "approved"}
                      >
                        {plg.status}
                      </StatusBadge>
                    </div>
                  );
                })}
              </div>
            ))}
        </section>

        {/* 2. RECOMMENDED / CATALOG (N) */}
        <section aria-label="Recommended catalog plugins">
          <button
            type="button"
            className="vsc-plugins-group-header"
            data-testid="vsc-group-recommended"
            aria-expanded={recommendedOpen}
            onClick={() => setRecommendedOpen((prev) => !prev)}
          >
            <span>
              {recommendedOpen ? "▾" : "▸"} RECOMMENDED / CATALOG
            </span>
            <span className="badge-mono">
              {filteredCatalog.length === catalog.length
                ? catalog.length
                : `${filteredCatalog.length}/${catalog.length}`}
            </span>
          </button>

          {recommendedOpen &&
            (filteredCatalog.length === 0 ? (
              <div className="explorer-section">
                <span className="type-micro muted">
                  No catalog plugins match current search or category.
                </span>
              </div>
            ) : (
              <div role="listbox" aria-label="Recommended catalog list">
                {filteredCatalog.map((cat) => {
                  const rowKey = `catalog:${cat.id}`;
                  const isActive = selectedKey === rowKey;
                  const existing = installedByPluginId.get(cat.id);
                  const isScanningThis = scanningCatalogId === cat.id;
                  const iconName = resolvePluginIconName(
                    cat.ui?.sidebarIcon,
                    cat.extensionPoints,
                  );
                  const isTheme = cat.extensionPoints.includes("theme");
                  const desc =
                    isTheme || cat.id === "zoorompt.storage.gdrive"
                      ? cat.description || cat.ui?.summary || ""
                      : cat.ui?.summary || cat.description;

                  return (
                    <div
                      key={cat.id}
                      role="option"
                      aria-selected={isActive}
                      tabIndex={0}
                      className={`vsc-plugin-list-item${isActive ? " active" : ""}`}
                      data-testid={`vsc-catalog-row-${cat.id}`}
                      onClick={() => onSelectCatalog(cat.id)}
                      onKeyDown={(e) => {
                        if (
                          e.target === e.currentTarget &&
                          (e.key === "Enter" || e.key === " ")
                        ) {
                          e.preventDefault();
                          onSelectCatalog(cat.id);
                        }
                      }}
                    >
                      <span className="vsc-plugin-list-icon">
                        <PluginIcon icon={iconName} size={17} />
                      </span>
                      <span className="vsc-plugin-list-text">
                        <span className="vsc-plugin-list-title">{cat.name}</span>
                        <span className="vsc-plugin-list-desc">{desc}</span>
                      </span>

                      {existing ? (
                        <StatusBadge
                          tone="pass"
                          mono
                          title={`Installed (${existing.status})`}
                        >
                          ✓
                        </StatusBadge>
                      ) : (
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          data-testid={`vsc-catalog-install-btn-${cat.id}`}
                          disabled={scanBusy}
                          onClick={(e) => {
                            e.stopPropagation();
                            onSelectCatalog(cat.id);
                            void onInstallCatalog(cat);
                          }}
                        >
                          <span>{isScanningThis ? "Scan..." : "Install"}</span>
                        </button>
                      )}
                    </div>
                  );
                })}
              </div>
            ))}
        </section>
      </div>
    </aside>
  );
};
