import React from "react";
import type { CatalogPluginDTO } from "../../api/schemas";
import { StatusBadge } from "../../components/atoms";
import {
  formatCategoryLabel,
  pluginStatusToBadgeTone,
  resolvePluginCategory,
  type SelectedPluginTarget,
} from "./PluginDetailHeader";

export interface PluginMetadataRailProps {
  target: SelectedPluginTarget | null;
  scanBusy: boolean;
  onOpenSecurityGuard: () => void;
  onOpenThemeGuide: () => void;
  onOpenLocalInstall: () => void;
  onInstallCatalog: (cat: CatalogPluginDTO) => Promise<void>;
}

export const PluginMetadataRail: React.FC<PluginMetadataRailProps> = ({
  target,
  scanBusy,
  onOpenSecurityGuard,
  onOpenThemeGuide,
  onOpenLocalInstall,
  onInstallCatalog,
}) => {
  if (!target) {
    return (
      <aside
        className="vsc-plugin-meta-rail"
        data-testid="vsc-plugin-meta-rail"
        aria-label="Plugin metadata"
      >
        <section className="vsc-meta-section">
          <h3 className="vsc-meta-title">Plugin Info</h3>
          <span className="type-micro muted">No plugin selected.</span>
        </section>
        <section className="vsc-meta-section">
          <h3 className="vsc-meta-title">Resources</h3>
          <div className="stack-sm">
            <button
              type="button"
              className="btn btn-sm"
              onClick={onOpenSecurityGuard}
            >
              <span>Security Guard Scan</span>
            </button>
            <button
              type="button"
              className="btn btn-sm"
              onClick={onOpenLocalInstall}
            >
              <span>Local / Git Install</span>
            </button>
          </div>
        </section>
      </aside>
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

  const identifier =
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

  const trustTier =
    activeInstalled?.trustTier ??
    (target.kind === "catalog" ? target.catalog.trustTier : "reviewed-local");

  const statusLabel = activeInstalled
    ? activeInstalled.status
    : target.kind === "scan"
      ? "pending"
      : "catalog";

  const extensionPoints =
    target.kind === "installed"
      ? target.installed.extensionPoints
      : target.kind === "catalog"
        ? target.catalog.extensionPoints
        : target.report.manifest.extensionPoints;

  const uiCategory =
    target.kind === "installed"
      ? target.installed.ui?.category ?? target.catalog?.ui?.category
      : target.kind === "catalog"
        ? target.catalog.ui?.category
        : undefined;

  const resolvedCategory = resolvePluginCategory(uiCategory, extensionPoints);
  const isAppearance =
    resolvedCategory === "Appearance" || extensionPoints.includes("theme");

  const runtimeLabel =
    target.kind === "scan"
      ? target.report.manifest.entrypoint.command
      : isAppearance && extensionPoints.length === 1
        ? "theme-tokens"
        : "stdio JSON-RPC";

  const shaFull =
    target.kind === "installed"
      ? target.installed.treeSha256
      : target.kind === "scan"
        ? target.report.treeSha256
        : target.installed?.treeSha256 ?? target.catalog.commitSha;

  const shaShort =
    target.kind === "catalog" && !target.installed
      ? `git:${target.catalog.commitSha.slice(0, 10)}`
      : shaFull.slice(0, 12);

  const permissions =
    target.kind === "installed"
      ? target.installed.permissions
      : target.kind === "scan"
        ? target.report.requestedPermissions
        : target.installed?.permissions;

  const hasFsWrite = Boolean(permissions && permissions.files.write.length > 0);
  const hasFsRead = Boolean(permissions && permissions.files.read.length > 0);
  const fsBadgeLabel = permissions
    ? hasFsWrite
      ? "FS: read/write"
      : hasFsRead
        ? "FS: read-only"
        : "FS: none"
    : isAppearance
      ? "FS: none"
      : "FS: scan required";

  const netAllowed = Boolean(permissions?.network.allowed);
  const netBadgeLabel = permissions
    ? netAllowed
      ? "Net: allowed"
      : "Net: blocked"
    : isAppearance
      ? "Net: blocked"
      : "Net: scan required";

  const egressAllowed = Boolean(
    permissions && (permissions.network.allowed || permissions.llmCalls.allowed),
  );
  const egressBadgeLabel = permissions
    ? egressAllowed
      ? "Egress: gated"
      : "Egress: locked"
    : "Egress: locked";

  return (
    <aside
      className="vsc-plugin-meta-rail"
      data-testid="vsc-plugin-meta-rail"
      aria-label="Plugin metadata"
    >
      <section className="vsc-meta-section">
        <h3 className="vsc-meta-title">Plugin Info</h3>
        <dl className="vsc-meta-dl">
          <dt>Identifier</dt>
          <dd className="mono" title={identifier}>
            {identifier}
          </dd>
          <dt>Version</dt>
          <dd className="mono">v{version}</dd>
          <dt>Source / Tier</dt>
          <dd className="mono" title={trustTier}>
            {trustTier}
          </dd>
          <dt>Status</dt>
          <dd>
            <StatusBadge tone={pluginStatusToBadgeTone(statusLabel)} mono>
              {statusLabel}
            </StatusBadge>
          </dd>
          <dt>Runtime</dt>
          <dd className="mono" title={runtimeLabel}>
            {runtimeLabel}
          </dd>
          <dt>SHA-256</dt>
          <dd className="mono" title={shaFull}>
            {shaShort}
          </dd>
        </dl>
      </section>

      <section className="vsc-meta-section">
        <h3 className="vsc-meta-title">Categories</h3>
        <div className="vsc-meta-tags">
          <StatusBadge tone="accent">
            {formatCategoryLabel(resolvedCategory)}
          </StatusBadge>
          {extensionPoints.map((ep) => (
            <StatusBadge key={ep} tone="neutral" mono>
              {ep}
            </StatusBadge>
          ))}
        </div>
      </section>

      <section className="vsc-meta-section">
        <h3 className="vsc-meta-title">Permissions</h3>
        <div className="vsc-meta-tags">
          <StatusBadge tone={hasFsWrite ? "warn" : "pass"} mono>
            {fsBadgeLabel}
          </StatusBadge>
          <StatusBadge tone={netAllowed ? "warn" : "pass"} mono>
            {netBadgeLabel}
          </StatusBadge>
          <StatusBadge tone="pass" mono>
            Secrets: isolated
          </StatusBadge>
          <StatusBadge tone={egressAllowed ? "warn" : "pass"} mono>
            {egressBadgeLabel}
          </StatusBadge>
        </div>
      </section>

      <section className="vsc-meta-section">
        <h3 className="vsc-meta-title">Resources</h3>
        <div className="stack-sm">
          <button
            type="button"
            className="btn btn-sm"
            data-testid="vsc-rail-security-scan-btn"
            disabled={scanBusy}
            onClick={() => {
              onOpenSecurityGuard();
              if (target.kind === "catalog" && !target.installed) {
                void onInstallCatalog(target.catalog);
              }
            }}
          >
            <span>Security Guard Scan</span>
          </button>

          {isAppearance && (
            <button
              type="button"
              className="btn btn-sm"
              data-testid="vsc-rail-theme-guide-btn"
              onClick={onOpenThemeGuide}
            >
              <span>Theme Authoring Guide</span>
            </button>
          )}

          <button
            type="button"
            className="btn btn-sm"
            data-testid="vsc-rail-local-install-btn"
            onClick={onOpenLocalInstall}
          >
            <span>Local / Git Install</span>
          </button>
        </div>
      </section>
    </aside>
  );
};
