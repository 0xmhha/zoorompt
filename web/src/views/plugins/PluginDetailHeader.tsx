import React from "react";
import type {
  CatalogPluginDTO,
  DataClass,
  InstalledPluginDTO,
  PluginExtensionPoint,
  PluginScanReportDTO,
} from "../../api/schemas";
import { PluginIcon } from "../../components/Icons";
import { StatusBadge, type StatusBadgeTone } from "../../components/atoms";

export const CANONICAL_PLUGIN_CATEGORIES = [
  "Appearance",
  "Editor Assistant",
  "Knowledge",
  "Evaluation",
  "Security & Data",
] as const;

export function formatCategoryLabel(catName: string): string {
  if (catName === "all") return "All Categories";
  if (catName === "Appearance") return "Appearance (테마)";
  return catName;
}

export function resolvePluginCategory(
  uiCategory: string | undefined,
  extensionPoints: readonly PluginExtensionPoint[],
): string {
  if (uiCategory && uiCategory.trim().length > 0) {
    return uiCategory;
  }
  if (extensionPoints.includes("theme")) {
    return "Appearance";
  }
  if (
    extensionPoints.some(
      (ep) =>
        ep === "linter" ||
        ep === "formatter" ||
        ep === "snippet" ||
        ep === "reviewer",
    )
  ) {
    return "Editor Assistant";
  }
  if (
    extensionPoints.some((ep) => ep === "guidePack" || ep === "tutorialPack")
  ) {
    return "Knowledge";
  }
  if (extensionPoints.some((ep) => ep === "grader" || ep === "lens")) {
    return "Evaluation";
  }
  if (extensionPoints.some((ep) => ep === "redactor" || ep === "storage")) {
    return "Security & Data";
  }
  return "Editor Assistant";
}

export function pluginStatusToBadgeTone(status: string): StatusBadgeTone {
  switch (status) {
    case "approved":
      return "pass";
    case "disabled":
      return "neutral";
    case "pending":
    case "quarantined":
      return "warn";
    case "revoked":
      return "fail";
    case "catalog":
      return "info";
    default:
      return "neutral";
  }
}

export function trustTierToBadgeTone(tier: string): StatusBadgeTone {
  switch (tier) {
    case "official-signed":
      return "pass";
    case "reviewed-local":
      return "info";
    case "untrusted":
      return "warn";
    default:
      return "neutral";
  }
}

export function resolvePluginIconName(
  sidebarIcon: string | undefined,
  extensionPoints: readonly PluginExtensionPoint[],
): string | undefined {
  if (sidebarIcon) return sidebarIcon;
  if (extensionPoints.includes("theme")) return "palette";
  if (extensionPoints.includes("linter")) return "lint";
  if (extensionPoints.includes("formatter")) return "format";
  if (extensionPoints.includes("reviewer")) return "review";
  if (extensionPoints.includes("snippet")) return "snippet";
  if (extensionPoints.includes("guidePack") || extensionPoints.includes("tutorialPack")) {
    return "book";
  }
  if (extensionPoints.includes("grader")) return "grade";
  if (extensionPoints.includes("lens")) return "lens";
  if (extensionPoints.includes("redactor")) return "shield";
  if (extensionPoints.includes("storage")) return "storage";
  return undefined;
}

export type SelectedPluginTarget =
  | {
      kind: "installed";
      installed: InstalledPluginDTO;
      catalog?: CatalogPluginDTO;
    }
  | {
      kind: "catalog";
      catalog: CatalogPluginDTO;
      installed?: InstalledPluginDTO;
    }
  | {
      kind: "scan";
      report: PluginScanReportDTO;
    };

export interface PluginDetailHeaderProps {
  target: SelectedPluginTarget | null;
  projectDataClass: DataClass;
  activeThemeId?: string;
  scanBusy: boolean;
  scanningCatalogId: string | null;
  transitionBusyId: string | null;
  onInstallCatalog: (cat: CatalogPluginDTO) => Promise<void>;
  onTransitionPlugin: (
    installId: string,
    action: "disable" | "reenable" | "revoke",
  ) => Promise<void>;
  onOpenPluginPanel?: (installId: string) => void;
  onApplyThemePlugin?: (installId: string) => void;
  onOpenLocalInstall: () => void;
  onOpenSecurityTab: () => void;
}

export const PluginDetailHeader: React.FC<PluginDetailHeaderProps> = ({
  target,
  projectDataClass,
  activeThemeId,
  scanBusy,
  scanningCatalogId,
  transitionBusyId,
  onInstallCatalog,
  onTransitionPlugin,
  onOpenPluginPanel,
  onApplyThemePlugin,
  onOpenLocalInstall,
  onOpenSecurityTab,
}) => {
  if (!target) {
    return (
      <header className="vsc-plugin-hero" data-testid="vsc-plugin-hero">
        <span className="vsc-plugin-hero-icon">
          <PluginIcon size={28} />
        </span>
        <div className="vsc-plugin-hero-info">
          <div className="vsc-plugin-hero-title-row">
            <h2 className="type-title">Extensions &amp; 3-Layer Security Guard</h2>
            <StatusBadge tone="neutral" mono>
              dataClass:{projectDataClass}
            </StatusBadge>
          </div>
          <p className="prose">
            Select an extension from the sidebar or scan a local plugin folder /
            pinned Git commit SHA to inspect its 3-layer security guard report.
          </p>
          <div className="vsc-plugin-hero-actions">
            <button
              type="button"
              className="btn btn-sm btn-primary"
              data-testid="vsc-hero-local-install-btn"
              onClick={onOpenLocalInstall}
            >
              <span>Re-scan / Local Install</span>
            </button>
          </div>
        </div>
      </header>
    );
  }

  const activeInstalled =
    target.kind === "installed"
      ? target.installed
      : target.kind === "catalog" &&
          target.installed &&
          target.installed.status !== "revoked"
        ? target.installed
        : undefined;

  const extensionPoints =
    target.kind === "installed"
      ? target.installed.extensionPoints
      : target.kind === "catalog"
        ? target.catalog.extensionPoints
        : target.report.manifest.extensionPoints;

  const iconName = resolvePluginIconName(
    target.kind === "installed"
      ? target.installed.ui?.sidebarIcon
      : target.kind === "catalog"
        ? target.catalog.ui?.sidebarIcon
        : undefined,
    extensionPoints,
  );

  const name =
    target.kind === "installed"
      ? target.installed.name
      : target.kind === "catalog"
        ? target.catalog.name
        : target.report.manifest.name;

  const pluginId =
    target.kind === "installed"
      ? target.installed.pluginId
      : target.kind === "catalog"
        ? target.catalog.id
        : target.report.manifest.id;

  const version =
    target.kind === "installed"
      ? target.installed.version
      : target.kind === "catalog"
        ? target.catalog.version
        : target.report.manifest.version;

  const publisherSource =
    target.kind === "scan"
      ? target.report.manifest.publisher || pluginId
      : pluginId;

  const trustTier =
    activeInstalled?.trustTier ??
    (target.kind === "catalog" ? target.catalog.trustTier : "reviewed-local");

  const statusLabel = activeInstalled
    ? activeInstalled.status
    : target.kind === "scan"
      ? "pending"
      : "catalog";

  const isThemePlugin = extensionPoints.includes("theme");
  const isAppliedTheme =
    isThemePlugin &&
    activeInstalled !== undefined &&
    activeThemeId === `plugin:${activeInstalled.installId}`;

  const summary =
    target.kind === "installed"
      ? target.installed.ui?.summary ||
        target.catalog?.description ||
        `Isolated ${extensionPoints.join(", ")} extension locked to tree_sha256 ${target.installed.treeSha256.slice(0, 12)}.`
      : target.kind === "catalog"
        ? isThemePlugin || target.catalog.id === "zoorompt.storage.gdrive"
          ? target.catalog.description || target.catalog.ui?.summary || ""
          : target.catalog.ui?.summary || target.catalog.description
        : target.report.manifest.description;

  const isTransitionBusy =
    activeInstalled !== undefined &&
    transitionBusyId === activeInstalled.installId;

  const isScanningCatalog =
    target.kind === "catalog" && scanningCatalogId === target.catalog.id;

  return (
    <header className="vsc-plugin-hero" data-testid="vsc-plugin-hero">
      <span className="vsc-plugin-hero-icon">
        <PluginIcon icon={iconName} size={28} />
      </span>

      <div className="vsc-plugin-hero-info">
        <div className="vsc-plugin-hero-title-row">
          <h2 className="type-title">{name}</h2>
          <span className="mono type-micro secondary">{publisherSource}</span>
          <StatusBadge tone="neutral" mono>
            v{version}
          </StatusBadge>
          <StatusBadge tone={trustTierToBadgeTone(trustTier)} mono>
            {trustTier}
          </StatusBadge>
          <StatusBadge
            tone={pluginStatusToBadgeTone(statusLabel)}
            mono
            dot={statusLabel === "approved"}
          >
            {statusLabel}
          </StatusBadge>
          <StatusBadge tone="neutral" mono>
            dataClass:{projectDataClass}
          </StatusBadge>
        </div>

        <p className="prose">{summary}</p>

        <div className="vsc-plugin-hero-actions">
          {!activeInstalled && target.kind === "catalog" && (
            <button
              type="button"
              className="btn btn-sm btn-primary"
              data-testid="vsc-hero-install-btn"
              disabled={scanBusy}
              onClick={() => void onInstallCatalog(target.catalog)}
            >
              <span>
                {isScanningCatalog
                  ? "Scanning..."
                  : "Install (Security Scan)"}
              </span>
            </button>
          )}

          {target.kind === "scan" && (
            <button
              type="button"
              className="btn btn-sm btn-primary"
              data-testid="vsc-hero-review-scan-btn"
              onClick={onOpenSecurityTab}
            >
              <span>Review Security Guard</span>
            </button>
          )}

          {activeInstalled && activeInstalled.status === "approved" && (
            <>
              {onOpenPluginPanel && (
                <button
                  type="button"
                  className={`btn btn-sm${isThemePlugin ? "" : " btn-primary"}`}
                  data-testid="vsc-hero-open-panel-btn"
                  onClick={() => onOpenPluginPanel(activeInstalled.installId)}
                >
                  <span>Open Panel</span>
                </button>
              )}

              {isThemePlugin && onApplyThemePlugin && (
                <button
                  type="button"
                  className={`btn btn-sm${isAppliedTheme ? "" : " btn-primary"}`}
                  data-testid="vsc-hero-apply-theme-btn"
                  aria-pressed={isAppliedTheme}
                  disabled={isAppliedTheme}
                  onClick={() => onApplyThemePlugin(activeInstalled.installId)}
                >
                  <span>{isAppliedTheme ? "적용 중 ✓" : "Apply Theme"}</span>
                </button>
              )}

              <button
                type="button"
                className="btn btn-sm"
                data-testid="vsc-hero-disable-btn"
                disabled={isTransitionBusy}
                onClick={() =>
                  void onTransitionPlugin(activeInstalled.installId, "disable")
                }
              >
                <span>Disable</span>
              </button>

              <button
                type="button"
                className="btn btn-sm btn-danger"
                data-testid="vsc-hero-revoke-btn"
                disabled={isTransitionBusy}
                onClick={() =>
                  void onTransitionPlugin(activeInstalled.installId, "revoke")
                }
              >
                <span>Revoke</span>
              </button>
            </>
          )}

          {activeInstalled &&
            (activeInstalled.status === "disabled" ||
              activeInstalled.status === "quarantined") && (
              <>
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  data-testid="vsc-hero-reenable-btn"
                  disabled={isTransitionBusy}
                  onClick={() =>
                    void onTransitionPlugin(
                      activeInstalled.installId,
                      "reenable",
                    )
                  }
                >
                  <span>Re-enable</span>
                </button>

                <button
                  type="button"
                  className="btn btn-sm btn-danger"
                  data-testid="vsc-hero-revoke-btn"
                  disabled={isTransitionBusy}
                  onClick={() =>
                    void onTransitionPlugin(activeInstalled.installId, "revoke")
                  }
                >
                  <span>Revoke</span>
                </button>
              </>
            )}

          <button
            type="button"
            className="btn btn-sm"
            data-testid="vsc-hero-local-install-btn"
            onClick={onOpenLocalInstall}
          >
            <span>Re-scan / Local Install</span>
          </button>
        </div>
      </div>
    </header>
  );
};
