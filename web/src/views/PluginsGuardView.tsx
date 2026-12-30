import React, { useEffect, useMemo, useRef, useState } from "react";
import type {
  CatalogPluginDTO,
  DataClass,
  ExperimentSummaryDTO,
  InstalledPluginDTO,
  PluginScanReportDTO,
  RuleEvidenceSummaryDTO,
} from "../api/schemas";
import {
  PluginDetailHeader,
  resolvePluginCategory,
  type SelectedPluginTarget,
} from "./plugins/PluginDetailHeader";
import {
  PluginDetailTabs,
  type PluginDetailTabId,
  type PluginInvokeMethod,
} from "./plugins/PluginDetailTabs";
import { PluginLocalInstallModal } from "./plugins/PluginLocalInstallModal";
import { PluginMetadataRail } from "./plugins/PluginMetadataRail";
import { PluginsSidebar } from "./plugins/PluginsSidebar";

export type { PluginInvokeMethod };

export interface PluginsGuardViewProps {
  installed: InstalledPluginDTO[];
  catalog: CatalogPluginDTO[];
  experiments: ExperimentSummaryDTO[];
  projectDataClass: DataClass;
  scanReport: PluginScanReportDTO | null;
  ruleEvidence: RuleEvidenceSummaryDTO | null;
  onScanSource: (input: {
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
  }) => Promise<void>;
  onApproveInstall: (input: {
    treeSha256: string;
    trustTier: "official-signed" | "reviewed-local";
  }) => Promise<void>;
  onTransitionPlugin: (
    installId: string,
    action: "disable" | "reenable" | "revoke",
  ) => Promise<void>;
  onInvokePlugin: (
    installId: string,
    method: PluginInvokeMethod,
    params: unknown,
  ) => Promise<Record<string, unknown> | null>;
  onLookupRuleEvidence: (
    pluginId: string,
    ruleId: string,
    pluginVersionRef?: string,
  ) => Promise<void>;
  onLinkRuleEvidence: (input: {
    pluginId: string;
    pluginVersionRef: string;
    ruleId: string;
    experimentId: string;
    supportedArm: "A" | "B";
    direction: "supports" | "contradicts" | "withdrawn";
  }) => Promise<void>;
  onScanCatalogPlugin?: (pluginId: string) => Promise<void>;
  onOpenPluginPanel?: (installId: string) => void;
  initialCategory?: string;
  activeThemeId?: string;
  onApplyThemePlugin?: (installId: string) => void;
}

export const PluginsGuardView: React.FC<PluginsGuardViewProps> = ({
  installed,
  catalog,
  experiments,
  projectDataClass,
  scanReport,
  ruleEvidence,
  onScanSource,
  onApproveInstall,
  onTransitionPlugin,
  onInvokePlugin,
  onLookupRuleEvidence,
  onLinkRuleEvidence,
  onScanCatalogPlugin,
  onOpenPluginPanel,
  initialCategory,
  activeThemeId,
  onApplyThemePlugin,
}) => {
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedCategory, setSelectedCategory] = useState<string>(
    initialCategory || "all",
  );
  const [selectedKey, setSelectedKey] = useState<string>("");
  const [activeTab, setActiveTab] = useState<PluginDetailTabId>(() =>
    scanReport ? "security" : "details",
  );
  const [localInstallOpen, setLocalInstallOpen] = useState(false);

  const [scanBusy, setScanBusy] = useState(false);
  const [scanningCatalogId, setScanningCatalogId] = useState<string | null>(
    null,
  );
  const [installBusy, setInstallBusy] = useState(false);
  const [transitionBusyId, setTransitionBusyId] = useState<string | null>(null);

  const [checkPermissions, setCheckPermissions] = useState(false);
  const [checkNoNetwork, setCheckNoNetwork] = useState(false);
  const [checkHashLocked, setCheckHashLocked] = useState(false);

  const [lastSeenReportSha, setLastSeenReportSha] = useState<string | null>(
    () => scanReport?.treeSha256 ?? null,
  );
  const scanReportRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    if (initialCategory) {
      setSelectedCategory(initialCategory);
    }
  }, [initialCategory]);

  // Automatically switch center detail tab to PERMISSIONS & SECURITY when a new scanReport arrives
  if ((scanReport?.treeSha256 ?? null) !== lastSeenReportSha) {
    setLastSeenReportSha(scanReport?.treeSha256 ?? null);
    if (scanReport) {
      setActiveTab("security");
      setCheckPermissions(false);
      setCheckNoNetwork(false);
      setCheckHashLocked(false);

      const matchingInstalled = installed.find(
        (p) =>
          p.pluginId === scanReport.manifest.id && p.status !== "revoked",
      );
      if (matchingInstalled) {
        setSelectedKey(`installed:${matchingInstalled.installId}`);
      } else {
        const matchingCatalog = catalog.find(
          (c) => c.id === scanReport.manifest.id,
        );
        if (matchingCatalog) {
          setSelectedKey(`catalog:${matchingCatalog.id}`);
        } else {
          setSelectedKey(`scan:${scanReport.treeSha256}`);
        }
      }
    }
  }

  useEffect(() => {
    if (scanReport) {
      scanReportRef.current?.scrollIntoView?.({
        behavior: "smooth",
        block: "nearest",
      });
    }
  }, [scanReport]);

  const installedByPluginId = useMemo(() => {
    const map = new Map<string, InstalledPluginDTO>();
    for (const plg of installed) {
      if (plg.status !== "revoked") {
        map.set(plg.pluginId, plg);
      }
    }
    return map;
  }, [installed]);

  const catalogById = useMemo(() => {
    const map = new Map<string, CatalogPluginDTO>();
    for (const cat of catalog) {
      map.set(cat.id, cat);
    }
    return map;
  }, [catalog]);

  const resolvedSelection = useMemo((): {
    key: string;
    target: SelectedPluginTarget | null;
  } => {
    if (selectedKey.startsWith("installed:")) {
      const id = selectedKey.slice("installed:".length);
      const found = installed.find((p) => p.installId === id);
      if (found) {
        return {
          key: selectedKey,
          target: {
            kind: "installed",
            installed: found,
            catalog: catalogById.get(found.pluginId),
          },
        };
      }
    }

    if (selectedKey.startsWith("catalog:")) {
      const id = selectedKey.slice("catalog:".length);
      const found = catalogById.get(id);
      if (found) {
        return {
          key: selectedKey,
          target: {
            kind: "catalog",
            catalog: found,
            installed: installedByPluginId.get(found.id),
          },
        };
      }
    }

    if (selectedKey.startsWith("scan:") && scanReport) {
      return {
        key: selectedKey,
        target: {
          kind: "scan",
          report: scanReport,
        },
      };
    }

    // Default selection priority: scanReport match -> category match -> first installed -> first catalog
    if (scanReport) {
      const instMatch = installedByPluginId.get(scanReport.manifest.id);
      if (instMatch) {
        return {
          key: `installed:${instMatch.installId}`,
          target: {
            kind: "installed",
            installed: instMatch,
            catalog: catalogById.get(instMatch.pluginId),
          },
        };
      }
      const catMatch = catalogById.get(scanReport.manifest.id);
      if (catMatch) {
        return {
          key: `catalog:${catMatch.id}`,
          target: {
            kind: "catalog",
            catalog: catMatch,
            installed: undefined,
          },
        };
      }
      return {
        key: `scan:${scanReport.treeSha256}`,
        target: {
          kind: "scan",
          report: scanReport,
        },
      };
    }

    if (selectedCategory !== "all") {
      const catInstalled = installed.find(
        (p) =>
          resolvePluginCategory(p.ui?.category, p.extensionPoints) ===
          selectedCategory,
      );
      if (catInstalled) {
        return {
          key: `installed:${catInstalled.installId}`,
          target: {
            kind: "installed",
            installed: catInstalled,
            catalog: catalogById.get(catInstalled.pluginId),
          },
        };
      }
      const catEntry = catalog.find(
        (c) =>
          resolvePluginCategory(c.ui?.category, c.extensionPoints) ===
          selectedCategory,
      );
      if (catEntry) {
        return {
          key: `catalog:${catEntry.id}`,
          target: {
            kind: "catalog",
            catalog: catEntry,
            installed: installedByPluginId.get(catEntry.id),
          },
        };
      }
    }

    if (installed.length > 0) {
      const first = installed[0];
      return {
        key: `installed:${first.installId}`,
        target: {
          kind: "installed",
          installed: first,
          catalog: catalogById.get(first.pluginId),
        },
      };
    }

    if (catalog.length > 0) {
      const first = catalog[0];
      return {
        key: `catalog:${first.id}`,
        target: {
          kind: "catalog",
          catalog: first,
          installed: installedByPluginId.get(first.id),
        },
      };
    }

    return { key: "", target: null };
  }, [
    catalog,
    catalogById,
    installed,
    installedByPluginId,
    scanReport,
    selectedCategory,
    selectedKey,
  ]);

  const handleInstallCatalog = async (cat: CatalogPluginDTO) => {
    setScanBusy(true);
    setScanningCatalogId(cat.id);
    setActiveTab("security");
    try {
      if (onScanCatalogPlugin) {
        await onScanCatalogPlugin(cat.id);
      } else {
        const src = cat.localPath
          ? { localPath: cat.localPath }
          : {
              gitUrl: cat.id.includes("://") ? cat.id : undefined,
              localPath: cat.id.includes("://") ? undefined : cat.id,
              commitSha: cat.commitSha,
            };
        await onScanSource(src);
      }
    } finally {
      setScanBusy(false);
      setScanningCatalogId(null);
    }
  };

  const handleTransition = async (
    installId: string,
    action: "disable" | "reenable" | "revoke",
  ) => {
    setTransitionBusyId(installId);
    try {
      await onTransitionPlugin(installId, action);
    } finally {
      setTransitionBusyId(null);
    }
  };

  const handleApprove = async (input: {
    treeSha256: string;
    trustTier: "official-signed" | "reviewed-local";
  }) => {
    setInstallBusy(true);
    try {
      await onApproveInstall(input);
    } finally {
      setInstallBusy(false);
    }
  };

  const handleScanLocalOrGit = async (input: {
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
  }) => {
    setScanBusy(true);
    try {
      await onScanSource(input);
      setActiveTab("security");
    } finally {
      setScanBusy(false);
    }
  };

  return (
    <div className="main-stage" data-testid="plugins-guard-view">
      <div className="vsc-plugins-shell" data-testid="vsc-plugins-shell">
        <PluginsSidebar
          installed={installed}
          catalog={catalog}
          installedByPluginId={installedByPluginId}
          selectedKey={resolvedSelection.key}
          searchQuery={searchQuery}
          selectedCategory={selectedCategory}
          scanBusy={scanBusy}
          scanningCatalogId={scanningCatalogId}
          onChangeSearchQuery={setSearchQuery}
          onSelectCategory={setSelectedCategory}
          onSelectInstalled={(installId) =>
            setSelectedKey(`installed:${installId}`)
          }
          onSelectCatalog={(pluginId) => setSelectedKey(`catalog:${pluginId}`)}
          onInstallCatalog={handleInstallCatalog}
          onOpenLocalInstall={() => setLocalInstallOpen(true)}
        />

        <main
          className="vsc-plugin-detail-main"
          data-testid="vsc-plugin-detail-main"
        >
          <PluginDetailHeader
            target={resolvedSelection.target}
            projectDataClass={projectDataClass}
            activeThemeId={activeThemeId}
            scanBusy={scanBusy}
            scanningCatalogId={scanningCatalogId}
            transitionBusyId={transitionBusyId}
            onInstallCatalog={handleInstallCatalog}
            onTransitionPlugin={handleTransition}
            onOpenPluginPanel={onOpenPluginPanel}
            onApplyThemePlugin={onApplyThemePlugin}
            onOpenLocalInstall={() => setLocalInstallOpen(true)}
            onOpenSecurityTab={() => setActiveTab("security")}
          />

          <PluginDetailTabs
            activeTab={activeTab}
            onSelectTab={setActiveTab}
            target={resolvedSelection.target}
            installed={installed}
            experiments={experiments}
            projectDataClass={projectDataClass}
            scanReport={scanReport}
            scanReportRef={scanReportRef}
            ruleEvidence={ruleEvidence}
            checkPermissions={checkPermissions}
            checkNoNetwork={checkNoNetwork}
            checkHashLocked={checkHashLocked}
            onChangeCheckPermissions={setCheckPermissions}
            onChangeCheckNoNetwork={setCheckNoNetwork}
            onChangeCheckHashLocked={setCheckHashLocked}
            installBusy={installBusy}
            scanBusy={scanBusy}
            onApproveInstall={handleApprove}
            onInstallCatalog={handleInstallCatalog}
            onInvokePlugin={onInvokePlugin}
            onLookupRuleEvidence={onLookupRuleEvidence}
            onLinkRuleEvidence={onLinkRuleEvidence}
          />
        </main>

        <PluginMetadataRail
          target={resolvedSelection.target}
          scanBusy={scanBusy}
          onOpenSecurityGuard={() => setActiveTab("security")}
          onOpenThemeGuide={() => setActiveTab("details")}
          onOpenLocalInstall={() => setLocalInstallOpen(true)}
          onInstallCatalog={handleInstallCatalog}
        />
      </div>

      <PluginLocalInstallModal
        open={localInstallOpen}
        onClose={() => setLocalInstallOpen(false)}
        onScanSource={handleScanLocalOrGit}
      />
    </div>
  );
};
