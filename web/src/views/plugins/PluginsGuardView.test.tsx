import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { CatalogPluginDTO, InstalledPluginDTO } from "../../api/schemas";
import {
  DEMO_CATALOG,
  DEMO_EXPERIMENTS,
  DEMO_PLUGINS,
  DEMO_RULE_EVIDENCE,
  DEMO_SCAN_REPORT,
} from "../../state/demoFixtures";
import {
  PluginsGuardView,
  type PluginInvokeMethod,
  type PluginsGuardViewProps,
} from "../PluginsGuardView";
import {
  formatCategoryLabel,
  PluginDetailHeader,
  pluginStatusToBadgeTone,
  resolvePluginCategory,
  trustTierToBadgeTone,
} from "./PluginDetailHeader";
import {
  ALL_INVOKE_METHODS,
  defaultParamsForMethod,
  PluginDetailTabs,
  type PluginDetailTabId,
} from "./PluginDetailTabs";
import {
  COMMIT_SHA_RE,
  PluginLocalInstallModal,
  validatePluginScanInput,
} from "./PluginLocalInstallModal";
import { PluginMetadataRail } from "./PluginMetadataRail";

const THEME_INSTALLED_PLUGIN: InstalledPluginDTO = {
  installId: "01JF9Z0008PLG0000000000009",
  pluginId: "com.zoorompt.theme-solar-ink",
  name: "Solar Ink Theme",
  version: "1.2.0",
  commitSha: "9c4f21c90e1d3b5a7c8e9f0a1b2c3d4e5f6a7b8d",
  treeSha256:
    "9f0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
  trustTier: "official-signed",
  status: "approved",
  extensionPoints: ["theme"],
  permissions: {
    network: { allowed: false },
    files: { read: [], write: [] },
    llmCalls: { allowed: false, maxUsdPerCall: 0 },
    dataClasses: ["local-only", "redacted", "shareable"],
    events: [],
  },
  ui: {
    sidebarIcon: "palette",
    sidebarLabel: "Solar Ink",
    category: "Appearance",
    summary: "Editorial warm solar ink OKLCH theme pack.",
    whereUsed: ["Appearance Settings", "TopBar Theme Menu"],
    quickActions: [
      {
        id: "preview-tokens",
        label: "Preview Tokens",
        description: "Inspect 59-token OKLCH palette",
        method: "theme/getTokens",
        inputMode: "none",
        primary: true,
      },
    ],
  },
};

const THEME_CATALOG_PLUGIN: CatalogPluginDTO = {
  id: "com.zoorompt.theme-nordic-paper",
  name: "Nordic Paper Theme",
  version: "1.0.0",
  description: "Crisp Scandinavian daylight & dusk OKLCH token palette.",
  commitSha: "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d",
  trustTier: "official-signed",
  extensionPoints: ["theme"],
  ui: {
    sidebarIcon: "palette",
    sidebarLabel: "Nordic Paper",
    category: "Appearance",
    summary: "Crisp Scandinavian daylight & dusk OKLCH token palette.",
    whereUsed: ["TopBar Theme Menu"],
    quickActions: [],
  },
};

function buildBaseProps(
  overrides: Partial<PluginsGuardViewProps> = {},
): PluginsGuardViewProps {
  return {
    installed: DEMO_PLUGINS,
    catalog: [...DEMO_CATALOG, THEME_CATALOG_PLUGIN],
    experiments: DEMO_EXPERIMENTS,
    projectDataClass: "local-only",
    scanReport: null,
    ruleEvidence: DEMO_RULE_EVIDENCE,
    onScanSource: vi.fn().mockResolvedValue(undefined),
    onApproveInstall: vi.fn().mockResolvedValue(undefined),
    onTransitionPlugin: vi.fn().mockResolvedValue(undefined),
    onInvokePlugin: vi.fn().mockResolvedValue({ diagnostics: [] }),
    onLookupRuleEvidence: vi.fn().mockResolvedValue(undefined),
    onLinkRuleEvidence: vi.fn().mockResolvedValue(undefined),
    onScanCatalogPlugin: vi.fn().mockResolvedValue(undefined),
    onOpenPluginPanel: vi.fn(),
    onApplyThemePlugin: vi.fn(),
    activeThemeId: "builtin:archival-stone",
    ...overrides,
  };
}

function renderTabs(
  activeTab: PluginDetailTabId,
  overrides: Partial<React.ComponentProps<typeof PluginDetailTabs>> = {},
): string {
  return renderToStaticMarkup(
    <PluginDetailTabs
      activeTab={activeTab}
      onSelectTab={vi.fn()}
      target={{ kind: "installed", installed: DEMO_PLUGINS[0] }}
      installed={DEMO_PLUGINS}
      experiments={DEMO_EXPERIMENTS}
      projectDataClass="local-only"
      scanReport={null}
      scanReportRef={{ current: null }}
      ruleEvidence={DEMO_RULE_EVIDENCE}
      checkPermissions={false}
      checkNoNetwork={false}
      checkHashLocked={false}
      onChangeCheckPermissions={vi.fn()}
      onChangeCheckNoNetwork={vi.fn()}
      onChangeCheckHashLocked={vi.fn()}
      installBusy={false}
      scanBusy={false}
      onApproveInstall={vi.fn().mockResolvedValue(undefined)}
      onInstallCatalog={vi.fn().mockResolvedValue(undefined)}
      onInvokePlugin={vi.fn().mockResolvedValue(null)}
      onLookupRuleEvidence={vi.fn().mockResolvedValue(undefined)}
      onLinkRuleEvidence={vi.fn().mockResolvedValue(undefined)}
      {...overrides}
    />,
  );
}

describe("Stage 2 VS Code Extensions 3-Pane PluginsGuardView (S2-Plugins-VSCode)", () => {
  it("renders exact VS Code 3-pane structure (vsc-plugins-shell, vsc-plugins-sidebar, vsc-plugin-hero, vsc-plugin-detail-tabs, vsc-plugin-meta-rail)", () => {
    const html = renderToStaticMarkup(
      <PluginsGuardView {...buildBaseProps()} />,
    );

    expect(html).toContain('data-testid="plugins-guard-view"');
    expect(html).toContain('class="vsc-plugins-shell"');
    expect(html).toContain('data-testid="vsc-plugins-shell"');
    expect(html).toContain('class="vsc-plugins-sidebar"');
    expect(html).toContain('data-testid="vsc-plugins-sidebar"');
    expect(html).toContain('class="vsc-plugin-detail-main"');
    expect(html).toContain('class="vsc-plugin-hero"');
    expect(html).toContain('data-testid="vsc-plugin-hero"');
    expect(html).toContain('data-testid="vsc-plugin-detail-tabs"');
    expect(html).toContain('class="vsc-plugin-detail-body"');
    expect(html).toContain('class="vsc-plugin-meta-rail"');
    expect(html).toContain('data-testid="vsc-plugin-meta-rail"');
    expect(html).not.toContain('style="');
  });

  it("renders INSTALLED and RECOMMENDED sections with search, category filter, + Local / Git button, and inline Install button", () => {
    const html = renderToStaticMarkup(
      <PluginsGuardView {...buildBaseProps()} />,
    );

    // Sticky header & search/category controls
    expect(html).toContain("EXTENSIONS");
    expect(html).toContain('data-testid="vsc-open-local-install-btn"');
    expect(html).toContain("+ Local / Git");
    expect(html).toContain('placeholder="Search plugins in catalog..."');
    expect(html).toContain('data-testid="vsc-plugins-category-select"');
    expect(html).toContain("All Categories");
    expect(html).toContain("Appearance (테마)");
    expect(html).toContain("Editor Assistant");
    expect(html).toContain("Knowledge");
    expect(html).toContain("Evaluation");
    expect(html).toContain("Security &amp; Data");

    // Collapsible INSTALLED and RECOMMENDED / CATALOG group headers
    expect(html).toContain('data-testid="vsc-group-installed"');
    expect(html).toContain("INSTALLED");
    expect(html).toContain('data-testid="vsc-group-installed"');
    expect(html).toContain("RECOMMENDED / CATALOG");
    expect(html).toContain('data-testid="vsc-group-recommended"');

    // Installed row StatusBadge + Recommended rows inline Install CTA & ✓ badge
    expect(html).toContain("Korean Prompt Clarity Linter");
    expect(html).toContain(">approved<");
    expect(html).toContain(
      'data-testid="vsc-catalog-install-btn-com.zoorompt.redactor-python"',
    );
    expect(html).toContain(">Install<");
    expect(html).toContain(">✓<");
    expect(html).not.toContain('style="');
  });

  it("renders DETAILS, PERMISSIONS & SECURITY, and METHODS & EVIDENCE tabs cleanly with zero feature loss", () => {
    // 1. DETAILS tab (including pending scan banner CTA when scanReport is present)
    const detailsHtml = renderTabs("details", {
      scanReport: DEMO_SCAN_REPORT,
    });
    expect(detailsHtml).toContain(">DETAILS<");
    expect(detailsHtml).toContain(">PERMISSIONS &amp; SECURITY<");
    expect(detailsHtml).toContain(">METHODS &amp; EVIDENCE<");
    expect(detailsHtml).toContain('data-testid="vsc-panel-details"');
    expect(detailsHtml).toContain('data-testid="vsc-pending-scan-banner"');
    expect(detailsHtml).toContain("3-Layer 보안 스캔 결과 확인하기 →");
    expect(detailsHtml).toContain("Capabilities &amp; Extension Points");
    expect(detailsHtml).toContain("ko-clarity/no-vague-hedging");
    expect(detailsHtml).toContain("Inspect Evidence →");
    expect(detailsHtml).not.toContain('style="');

    // 2. PERMISSIONS & SECURITY tab (with scanReport & RT-10 / N-08 isolation invariants)
    const securityHtml = renderTabs("security", {
      scanReport: DEMO_SCAN_REPORT,
      checkPermissions: true,
      checkNoNetwork: true,
      checkHashLocked: true,
    });
    expect(securityHtml).toContain('data-testid="vsc-panel-security"');
    expect(securityHtml).toContain(
      'data-testid="plugin-security-review-panel"',
    );
    expect(securityHtml).toContain("unsigned_local_plugin");
    expect(securityHtml).toContain('data-testid="guard-check-layer1"');
    expect(securityHtml).toContain('data-testid="guard-check-layer2"');
    expect(securityHtml).toContain('data-testid="guard-check-layer3"');
    expect(securityHtml).toContain('data-testid="guard-approve-install-btn"');
    expect(securityHtml).toContain("Approve &amp; Install");
    expect(securityHtml).toContain("RT-10 · N-08");
    expect(securityHtml).not.toContain('style="');

    // 3. METHODS & EVIDENCE tab (all 12 RPC methods + Rule Evidence Ledger & Linker)
    const methodsHtml = renderTabs("methods");
    expect(methodsHtml).toContain('data-testid="vsc-panel-methods"');
    expect(ALL_INVOKE_METHODS).toHaveLength(12);
    for (const m of ALL_INVOKE_METHODS) {
      expect(methodsHtml).toContain(`value="${m}"`);
    }
    expect(methodsHtml).toContain('data-testid="vsc-rpc-invoke-btn"');
    expect(methodsHtml).toContain("Rule Evidence Ledger &amp; Experiment Linker");
    expect(methodsHtml).toContain('data-testid="vsc-load-rule-evidence-btn"');
    expect(methodsHtml).toContain('data-testid="vsc-link-rule-evidence-btn"');
    expect(methodsHtml).toContain("reproduced");
    expect(methodsHtml).toContain("claude-sonnet-4-6");
    expect(methodsHtml).not.toContain('style="');
  });

  it("automatically switches to PERMISSIONS & SECURITY and surfaces data-testid='plugin-security-review-panel' when scanReport is provided", () => {
    const html = renderToStaticMarkup(
      <PluginsGuardView
        {...buildBaseProps({
          scanReport: DEMO_SCAN_REPORT,
        })}
      />,
    );

    expect(html).toContain('data-testid="plugin-security-review-panel"');
    expect(html).toContain('data-severity="warn"');
    expect(html).toContain(
      'aria-selected="true" class="atom-underline-tab active" data-testid="vsc-tab-security"',
    );
    expect(html).toContain("3-Layer 보안 가드 검토: Korean Prompt Clarity Linter");
    expect(html).not.toContain('style="');

    // Blocked verdict hides approval checkboxes and shows fail banner
    const blockedHtml = renderToStaticMarkup(
      <PluginsGuardView
        {...buildBaseProps({
          scanReport: {
            ...DEMO_SCAN_REPORT,
            verdict: "block",
          },
        })}
      />,
    );
    expect(blockedHtml).toContain('data-testid="plugin-security-review-panel"');
    expect(blockedHtml).toContain('data-severity="error"');
    expect(blockedHtml).not.toContain('data-testid="guard-approve-install-btn"');
    expect(blockedHtml).toContain(
      "정적 보안 가드(Install Guard)에 의해 설치가 차단되었습니다.",
    );
    expect(blockedHtml).not.toContain('style="');
  });

  it("renders Appearance theme actions (Apply Theme / 적용 중 ✓), disabled lifecycle actions, right Metadata Rail, and Local/Git modal cleanly with zero inline styles (N-10)", () => {
    // Active vs inactive theme hero actions
    const inactiveThemeHeader = renderToStaticMarkup(
      <PluginDetailHeader
        target={{ kind: "installed", installed: THEME_INSTALLED_PLUGIN }}
        projectDataClass="shareable"
        activeThemeId="builtin:archival-stone"
        scanBusy={false}
        scanningCatalogId={null}
        transitionBusyId={null}
        onInstallCatalog={vi.fn()}
        onTransitionPlugin={vi.fn()}
        onOpenPluginPanel={vi.fn()}
        onApplyThemePlugin={vi.fn()}
        onOpenLocalInstall={vi.fn()}
        onOpenSecurityTab={vi.fn()}
      />,
    );
    expect(inactiveThemeHeader).toContain('data-testid="vsc-hero-apply-theme-btn"');
    expect(inactiveThemeHeader).toContain(">Apply Theme<");
    expect(inactiveThemeHeader).toContain(">Open Panel<");
    expect(inactiveThemeHeader).toContain(">Disable<");
    expect(inactiveThemeHeader).toContain(">Revoke<");
    expect(inactiveThemeHeader).not.toContain('style="');

    const activeThemeHeader = renderToStaticMarkup(
      <PluginDetailHeader
        target={{ kind: "installed", installed: THEME_INSTALLED_PLUGIN }}
        projectDataClass="shareable"
        activeThemeId={`plugin:${THEME_INSTALLED_PLUGIN.installId}`}
        scanBusy={false}
        scanningCatalogId={null}
        transitionBusyId={null}
        onInstallCatalog={vi.fn()}
        onTransitionPlugin={vi.fn()}
        onOpenPluginPanel={vi.fn()}
        onApplyThemePlugin={vi.fn()}
        onOpenLocalInstall={vi.fn()}
        onOpenSecurityTab={vi.fn()}
      />,
    );
    expect(activeThemeHeader).toContain("적용 중 ✓");
    expect(activeThemeHeader).not.toContain('style="');

    const disabledHeader = renderToStaticMarkup(
      <PluginDetailHeader
        target={{
          kind: "installed",
          installed: { ...DEMO_PLUGINS[0], status: "disabled" },
        }}
        projectDataClass="local-only"
        scanBusy={false}
        scanningCatalogId={null}
        transitionBusyId={null}
        onInstallCatalog={vi.fn()}
        onTransitionPlugin={vi.fn()}
        onOpenLocalInstall={vi.fn()}
        onOpenSecurityTab={vi.fn()}
      />,
    );
    expect(disabledHeader).toContain('data-testid="vsc-hero-reenable-btn"');
    expect(disabledHeader).toContain(">Re-enable<");
    expect(disabledHeader).toContain(">Revoke<");
    expect(disabledHeader).not.toContain('style="');

    // Right Metadata Rail sections (Plugin Info, Categories, Permissions, Resources + Theme Authoring Guide)
    const railHtml = renderToStaticMarkup(
      <PluginMetadataRail
        target={{ kind: "installed", installed: THEME_INSTALLED_PLUGIN }}
        scanBusy={false}
        onOpenSecurityGuard={vi.fn()}
        onOpenThemeGuide={vi.fn()}
        onOpenLocalInstall={vi.fn()}
        onInstallCatalog={vi.fn()}
      />,
    );
    expect(railHtml).toContain("Plugin Info");
    expect(railHtml).toContain("Identifier");
    expect(railHtml).toContain("com.zoorompt.theme-solar-ink");
    expect(railHtml).toContain("Categories");
    expect(railHtml).toContain("Appearance (테마)");
    expect(railHtml).toContain("Permissions");
    expect(railHtml).toContain("FS: none");
    expect(railHtml).toContain("Net: blocked");
    expect(railHtml).toContain("Secrets: isolated");
    expect(railHtml).toContain("Egress: locked");
    expect(railHtml).toContain("Resources");
    expect(railHtml).toContain("Security Guard Scan");
    expect(railHtml).toContain("Theme Authoring Guide");
    expect(railHtml).toContain("Local / Git Install");
    expect(railHtml).not.toContain('style="');

    // Local / Git Install Modal + D-17 40-hex commit SHA validation
    const modalHtml = renderToStaticMarkup(
      <PluginLocalInstallModal
        open={true}
        onClose={vi.fn()}
        onScanSource={vi.fn()}
      />,
    );
    expect(modalHtml).toContain('class="modal-backdrop"');
    expect(modalHtml).toContain('class="modal-panel modal-panel-sm"');
    expect(modalHtml).toContain('data-testid="vsc-local-install-modal"');
    expect(modalHtml).toContain('data-testid="vsc-run-static-scan-btn"');
    expect(modalHtml).not.toContain('style="');

    expect(
      validatePluginScanInput("examples/plugins/linter-python", ""),
    ).toEqual({
      ok: true,
      payload: { localPath: "examples/plugins/linter-python" },
    });
    const unpinnedGit = validatePluginScanInput(
      "https://github.com/example/plugin.git",
      "main",
    );
    expect(unpinnedGit.ok).toBe(false);
    if (!unpinnedGit.ok) {
      expect(unpinnedGit.error).toContain("UNPINNED_GIT_URL");
    }
    const validSha = "8a4f21c90e1d3b5a7c8e9f0a1b2c3d4e5f6a7b8c";
    expect(COMMIT_SHA_RE.test(validSha)).toBe(true);
    expect(
      validatePluginScanInput("https://github.com/example/plugin.git", validSha),
    ).toEqual({
      ok: true,
      payload: {
        gitUrl: "https://github.com/example/plugin.git",
        commitSha: validSha,
      },
    });

    // Helper coverage
    expect(formatCategoryLabel("all")).toBe("All Categories");
    expect(formatCategoryLabel("Appearance")).toBe("Appearance (테마)");
    expect(resolvePluginCategory(undefined, ["theme"])).toBe("Appearance");
    expect(resolvePluginCategory(undefined, ["redactor"])).toBe(
      "Security & Data",
    );
    expect(resolvePluginCategory(undefined, ["grader"])).toBe("Evaluation");
    expect(resolvePluginCategory(undefined, ["guidePack"])).toBe("Knowledge");
    expect(pluginStatusToBadgeTone("approved")).toBe("pass");
    expect(pluginStatusToBadgeTone("disabled")).toBe("neutral");
    expect(pluginStatusToBadgeTone("pending")).toBe("warn");
    expect(pluginStatusToBadgeTone("revoked")).toBe("fail");
    expect(trustTierToBadgeTone("official-signed")).toBe("pass");
    expect(trustTierToBadgeTone("reviewed-local")).toBe("info");
    const checkMethod: PluginInvokeMethod = "linter/check";
    expect(defaultParamsForMethod(checkMethod)).toContain("SKILL.md");
    expect(defaultParamsForMethod("theme/getTokens")).toBe("{}");
  });
});
