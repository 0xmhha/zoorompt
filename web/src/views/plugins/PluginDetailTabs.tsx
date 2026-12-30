import React, { useMemo, useState } from "react";
import type {
  CatalogPluginDTO,
  DataClass,
  ExperimentSummaryDTO,
  InstalledPluginDTO,
  PluginPermissionsDTO,
  PluginScanReportDTO,
  RuleEvidenceSummaryDTO,
} from "../../api/schemas";
import { IconPalette } from "../../components/Icons";
import { StatusBadge, UnderlineTabs } from "../../components/atoms";
import {
  resolvePluginCategory,
  type SelectedPluginTarget,
} from "./PluginDetailHeader";

export type PluginInvokeMethod =
  | "linter/check"
  | "formatter/format"
  | "snippet/list"
  | "snippet/expand"
  | "reviewer/review"
  | "guidePack/export"
  | "grader/grade"
  | "lens/analyse"
  | "storage/pull"
  | "storage/list"
  | "redactor/redact"
  | "theme/getTokens";

export type PluginDetailTabId = "details" | "security" | "methods";

export const ALL_INVOKE_METHODS: PluginInvokeMethod[] = [
  "linter/check",
  "formatter/format",
  "snippet/list",
  "snippet/expand",
  "reviewer/review",
  "guidePack/export",
  "grader/grade",
  "lens/analyse",
  "storage/pull",
  "storage/list",
  "redactor/redact",
  "theme/getTokens",
];

export function defaultParamsForMethod(method: PluginInvokeMethod): string {
  switch (method) {
    case "linter/check":
      return JSON.stringify(
        {
          projectId: "",
          versionId: "",
          files: [
            {
              path: "SKILL.md",
              text: "- 가능하면 표준 라이브러리만 사용합니다.\n",
            },
          ],
        },
        null,
        2,
      );
    case "formatter/format":
      return JSON.stringify(
        {
          versionId: "",
          files: [{ path: "SKILL.md", text: "## Rules\n-  item   \n" }],
        },
        null,
        2,
      );
    case "redactor/redact":
      return JSON.stringify(
        {
          contentType: "text/markdown",
          text: "Contact user@example.com or 010-1234-5678.",
        },
        null,
        2,
      );
    case "snippet/list":
    case "storage/list":
    case "guidePack/export":
    case "theme/getTokens":
      return "{}";
    default:
      return "{}";
  }
}

export interface PluginDetailTabsProps {
  activeTab: PluginDetailTabId;
  onSelectTab: (tab: PluginDetailTabId) => void;
  target: SelectedPluginTarget | null;
  installed: InstalledPluginDTO[];
  experiments: ExperimentSummaryDTO[];
  projectDataClass: DataClass;
  scanReport: PluginScanReportDTO | null;
  scanReportRef: React.RefObject<HTMLElement | null>;
  ruleEvidence: RuleEvidenceSummaryDTO | null;
  checkPermissions: boolean;
  checkNoNetwork: boolean;
  checkHashLocked: boolean;
  onChangeCheckPermissions: (checked: boolean) => void;
  onChangeCheckNoNetwork: (checked: boolean) => void;
  onChangeCheckHashLocked: (checked: boolean) => void;
  installBusy: boolean;
  scanBusy: boolean;
  onApproveInstall: (input: {
    treeSha256: string;
    trustTier: "official-signed" | "reviewed-local";
  }) => Promise<void>;
  onInstallCatalog: (cat: CatalogPluginDTO) => Promise<void>;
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
}

function renderPermissionsTable(
  permissions: PluginPermissionsDTO,
  projectDataClass: DataClass,
) {
  const dataClassAllowed = permissions.dataClasses.includes(projectDataClass);
  return (
    <div className="kv-grid">
      <span className="kv-key">Filesystem</span>
      <span className="kv-val mono">
        read=[{permissions.files.read.join(", ") || "none"}] · write=[
        {permissions.files.write.join(", ") || "none"}]
      </span>
      <span className="kv-key">Network Egress</span>
      <span className="kv-val mono">
        allowed={String(permissions.network.allowed)}{" "}
        {permissions.network.allowed ? "(gated egress)" : "(air-gapped stdio)"}
      </span>
      <span className="kv-key">LLM Calls</span>
      <span className="kv-val mono">
        allowed={String(permissions.llmCalls.allowed)} (max $
        {permissions.llmCalls.maxUsdPerCall.toFixed(2)})
      </span>
      <span className="kv-key">Data Classes</span>
      <span className="kv-val mono">
        {permissions.dataClasses.join(", ")}{" "}
        {dataClassAllowed
          ? `(active ${projectDataClass} permitted)`
          : `(blocked for ${projectDataClass})`}
      </span>
      <span className="kv-key">Subscribed Events</span>
      <span className="kv-val mono">
        {permissions.events.length > 0
          ? permissions.events.join(", ")
          : "none (on-demand RPC only)"}
      </span>
    </div>
  );
}

export const PluginDetailTabs: React.FC<PluginDetailTabsProps> = ({
  activeTab,
  onSelectTab,
  target,
  installed,
  experiments,
  projectDataClass,
  scanReport,
  scanReportRef,
  ruleEvidence,
  checkPermissions,
  checkNoNetwork,
  checkHashLocked,
  onChangeCheckPermissions,
  onChangeCheckNoNetwork,
  onChangeCheckHashLocked,
  installBusy,
  scanBusy,
  onApproveInstall,
  onInstallCatalog,
  onInvokePlugin,
  onLookupRuleEvidence,
  onLinkRuleEvidence,
}) => {
  const approvedPlugins = useMemo(
    () => installed.filter((p) => p.status === "approved"),
    [installed],
  );

  // RPC Invoke Runner state
  const [invokeInstallId, setInvokeInstallId] = useState("");
  const [invokeMethod, setInvokeMethod] =
    useState<PluginInvokeMethod>("linter/check");
  const [invokeParamsText, setInvokeParamsText] = useState(() =>
    defaultParamsForMethod("linter/check"),
  );
  const [invokeOutput, setInvokeOutput] = useState<string | null>(null);
  const [invokeError, setInvokeError] = useState<string | null>(null);
  const [invokeBusy, setInvokeBusy] = useState(false);

  // Rule Evidence Lookup & Linker state
  const allRules = useMemo(
    () =>
      installed.flatMap((plg) =>
        (plg.rules ?? []).map((r) => ({
          pluginId: plg.pluginId,
          pluginVersionRef: plg.commitSha || plg.treeSha256,
          ruleId: r.id,
          title: r.title,
        })),
      ),
    [installed],
  );
  const [evPluginId, setEvPluginId] = useState("");
  const [evRuleId, setEvRuleId] = useState("");
  const [evVersionRef, setEvVersionRef] = useState("");
  const [evExpId, setEvExpId] = useState("");
  const [evArm, setEvArm] = useState<"A" | "B">("B");
  const [evDirection, setEvDirection] = useState<
    "supports" | "contradicts" | "withdrawn"
  >("supports");

  const selectedApprovedId =
    target?.kind === "installed" && target.installed.status === "approved"
      ? target.installed.installId
      : target?.kind === "catalog" &&
          target.installed?.status === "approved"
        ? target.installed.installId
        : "";

  const activeInvokeId =
    invokeInstallId &&
    approvedPlugins.some((p) => p.installId === invokeInstallId)
      ? invokeInstallId
      : selectedApprovedId || approvedPlugins[0]?.installId || "";

  const checklistComplete =
    checkPermissions && checkNoNetwork && checkHashLocked;

  const handleInvoke = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeInvokeId) return;
    let parsed: unknown = {};
    try {
      parsed = invokeParamsText.trim() ? JSON.parse(invokeParamsText) : {};
    } catch (err) {
      setInvokeError(
        `Invalid JSON params: ${err instanceof Error ? err.message : "parse error"}`,
      );
      return;
    }
    setInvokeError(null);
    setInvokeBusy(true);
    try {
      const res = await onInvokePlugin(activeInvokeId, invokeMethod, parsed);
      setInvokeOutput(res ? JSON.stringify(res, null, 2) : null);
    } finally {
      setInvokeBusy(false);
    }
  };

  const extensionPoints =
    target?.kind === "installed"
      ? target.installed.extensionPoints
      : target?.kind === "catalog"
        ? target.catalog.extensionPoints
        : target?.kind === "scan"
          ? target.report.manifest.extensionPoints
          : [];

  const uiContribution =
    target?.kind === "installed"
      ? target.installed.ui ?? target.catalog?.ui
      : target?.kind === "catalog"
        ? target.catalog.ui
        : undefined;

  const targetCategory = resolvePluginCategory(
    uiContribution?.category,
    extensionPoints,
  );
  const isAppearance =
    targetCategory === "Appearance" || extensionPoints.includes("theme");

  const targetRules =
    target?.kind === "installed"
      ? target.installed.rules ?? []
      : target?.kind === "catalog"
        ? target.installed?.rules ?? []
        : target?.kind === "scan"
          ? target.report.manifest.rules ?? []
          : [];

  const targetPermissions =
    target?.kind === "installed"
      ? target.installed.permissions
      : target?.kind === "catalog"
        ? target.installed?.permissions
        : target?.kind === "scan"
          ? target.report.requestedPermissions
          : undefined;

  return (
    <>
      <div
        className="stage-header"
        data-zone="plugins"
        data-testid="vsc-plugin-detail-tabs"
      >
        <UnderlineTabs
          accent="teal"
          ariaLabel="Plugin detail tabs"
          activeId={activeTab}
          onSelect={(id) => onSelectTab(id as PluginDetailTabId)}
          tabs={[
            {
              id: "details",
              label: "DETAILS",
              testId: "vsc-tab-details",
            },
            {
              id: "security",
              label: "PERMISSIONS & SECURITY",
              badge: scanReport ? (
                <StatusBadge
                  tone={
                    scanReport.verdict === "block"
                      ? "fail"
                      : scanReport.verdict === "warn"
                        ? "warn"
                        : "pass"
                  }
                  mono
                >
                  {scanReport.verdict}
                </StatusBadge>
              ) : undefined,
              testId: "vsc-tab-security",
            },
            {
              id: "methods",
              label: "METHODS & EVIDENCE",
              badge: allRules.length > 0 ? allRules.length : undefined,
              testId: "vsc-tab-methods",
            },
          ]}
        />
      </div>

      <div
        className="vsc-plugin-detail-body"
        data-testid="vsc-plugin-detail-body"
      >
        {activeTab === "details" && (
          <div className="stack-md" data-testid="vsc-panel-details">
            {scanReport && (
              <div
                className="banner-notice warn row-between"
                data-testid="vsc-pending-scan-banner"
              >
                <div className="row-inline">
                  <span className="dot dot-warn" aria-hidden="true" />
                  <span>
                    <strong>{scanReport.manifest.name}</strong> (v
                    {scanReport.manifest.version}) 정적 보안 스캔 결과가 준비되어
                    있습니다 (verdict:{" "}
                    <strong className="mono">{scanReport.verdict}</strong>).
                  </span>
                </div>
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  data-testid="vsc-goto-security-scan-btn"
                  onClick={() => onSelectTab("security")}
                >
                  <span>3-Layer 보안 스캔 결과 확인하기 →</span>
                </button>
              </div>
            )}

            {!target ? (
              <div className="empty-state-box">
                <p className="prose">
                  왼쪽 <strong>EXTENSIONS</strong> 목록에서 설치된 플러그인이나
                  기본 제공 카탈로그 항목을 선택하세요.
                </p>
              </div>
            ) : (
              <>
                <section className="ui-card stack-sm">
                  <h3 className="type-heading">Overview</h3>
                  <p className="prose">
                    {target.kind === "installed"
                      ? target.installed.ui?.summary ||
                        target.catalog?.description ||
                        `${target.installed.name} runs as an isolated stdio JSON-RPC subprocess verified by tree_sha256.`
                      : target.kind === "catalog"
                        ? target.catalog.description
                        : target.report.manifest.description}
                  </p>

                  {isAppearance && (
                    <div className="banner-notice pass row-inline">
                      <IconPalette size={14} />
                      <span>
                        테마 플러그인 · 네트워크/파일 권한 없음 · 59개 허용된
                        OKLCH 디자인 토큰만 안전하게 주입됩니다.
                      </span>
                    </div>
                  )}

                  {uiContribution?.whereUsed &&
                    uiContribution.whereUsed.length > 0 && (
                      <div className="row-inline">
                        <span className="type-micro muted">Where Used:</span>
                        {uiContribution.whereUsed.map((surface) => (
                          <StatusBadge key={surface} tone="neutral">
                            {surface}
                          </StatusBadge>
                        ))}
                      </div>
                    )}
                </section>

                <section className="ui-card stack-sm">
                  <h3 className="type-heading">
                    Capabilities &amp; Extension Points
                  </h3>
                  <div className="vsc-meta-tags">
                    {extensionPoints.map((ep) => (
                      <StatusBadge key={ep} tone="info" mono>
                        {ep}
                      </StatusBadge>
                    ))}
                  </div>

                  {uiContribution?.quickActions &&
                    uiContribution.quickActions.length > 0 && (
                      <table className="hairline-table">
                        <thead>
                          <tr>
                            <th>Action</th>
                            <th>RPC Method</th>
                            <th>Input Mode</th>
                          </tr>
                        </thead>
                        <tbody>
                          {uiContribution.quickActions.map((qa) => (
                            <tr key={qa.id}>
                              <td>{qa.label}</td>
                              <td className="mono type-micro">{qa.method}</td>
                              <td className="mono type-micro muted">
                                {qa.inputMode}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}

                  {targetRules.length > 0 && (
                    <div className="stack-sm">
                      <span className="type-micro secondary">
                        Declared Lint / Review Rules ({targetRules.length})
                      </span>
                      <table className="hairline-table">
                        <thead>
                          <tr>
                            <th>Rule ID</th>
                            <th>Title</th>
                            <th>Severity</th>
                            <th>Evidence</th>
                          </tr>
                        </thead>
                        <tbody>
                          {targetRules.map((rule) => (
                            <tr key={rule.id}>
                              <td className="mono type-micro">{rule.id}</td>
                              <td>{rule.title}</td>
                              <td>
                                <StatusBadge tone="warn" mono>
                                  {rule.defaultSeverity}
                                </StatusBadge>
                              </td>
                              <td>
                                <button
                                  type="button"
                                  className="btn btn-sm btn-ghost"
                                  onClick={() => {
                                    const pid =
                                      target.kind === "installed"
                                        ? target.installed.pluginId
                                        : target.kind === "catalog"
                                          ? target.catalog.id
                                          : target.report.manifest.id;
                                    const vref =
                                      target.kind === "installed"
                                        ? target.installed.commitSha ||
                                          target.installed.treeSha256
                                        : target.kind === "catalog"
                                          ? target.catalog.commitSha
                                          : target.report.treeSha256;
                                    setEvPluginId(pid);
                                    setEvRuleId(rule.id);
                                    setEvVersionRef(vref);
                                    onSelectTab("methods");
                                    void onLookupRuleEvidence(pid, rule.id, vref);
                                  }}
                                >
                                  <span>Inspect Evidence →</span>
                                </button>
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </section>

                {isAppearance && (
                  <section
                    className="theme-authoring-card"
                    data-testid="vsc-theme-authoring-guide"
                  >
                    <h3 className="type-heading">
                      Custom Theme Plugin Authoring Rules
                    </h3>
                    <div className="theme-authoring-rules-grid">
                      <div className="theme-authoring-rule">
                        <strong>59-Token OKLCH Allow-List</strong>
                        <span>
                          Only semantic workbench tokens via{" "}
                          <code>theme/getTokens</code> are applied; arbitrary CSS
                          is rejected.
                        </span>
                      </div>
                      <div className="theme-authoring-rule">
                        <strong>Contrast Floor (WCAG 4.5:1)</strong>
                        <span>
                          Keep lightness delta <code>|L1 - L2| &gt;= 0.42</code>{" "}
                          between canvas and primary text.
                        </span>
                      </div>
                      <div className="theme-authoring-rule">
                        <strong>Protected Privacy Indicators</strong>
                        <span>
                          <code>--state-privacy-*</code> tokens are host-locked
                          and cannot be overridden by plugins.
                        </span>
                      </div>
                      <div className="theme-authoring-rule">
                        <strong>Authoring Reference</strong>
                        <span>
                          Full guide:{" "}
                          <code>docs/guides/theme-plugin-authoring.md</code>
                        </span>
                      </div>
                    </div>
                  </section>
                )}

                <section className="ui-card stack-sm">
                  <h3 className="type-heading">Quick Usage &amp; Lifecycle</h3>
                  <p className="prose">
                    1. Run the 3-Layer Install Guard static scan and review
                    declared permissions in{" "}
                    <strong>PERMISSIONS &amp; SECURITY</strong>.
                  </p>
                  <p className="prose">
                    2. Approve the 3-point isolation &amp;{" "}
                    <span className="mono">tree_sha256</span> lock checklist to
                    mount the extension in the Left Navigation Rail.
                  </p>
                </section>
              </>
            )}
          </div>
        )}

        {activeTab === "security" && (
          <div className="stack-md" data-testid="vsc-panel-security">
            {scanReport && (
              <section
                ref={scanReportRef}
                className="ui-card plugin-guard-review stack-sm"
                data-testid="plugin-security-review-panel"
                data-severity={
                  scanReport.verdict === "block"
                    ? "error"
                    : scanReport.verdict === "warn"
                      ? "warn"
                      : "success"
                }
              >
                <div className="row-between">
                  <div className="row-inline">
                    <span
                      className={`dot ${
                        scanReport.verdict === "block"
                          ? "dot-fail"
                          : scanReport.verdict === "warn"
                            ? "dot-warn"
                            : "dot-pass"
                      }`}
                    />
                    <strong className="type-heading">
                      3-Layer 보안 가드 검토: {scanReport.manifest.name} (v
                      {scanReport.manifest.version})
                    </strong>
                  </div>
                  <div className="row-inline">
                    <StatusBadge
                      tone={
                        scanReport.verdict === "block"
                          ? "fail"
                          : scanReport.verdict === "warn"
                            ? "warn"
                            : "pass"
                      }
                      mono
                    >
                      verdict: {scanReport.verdict}
                    </StatusBadge>
                    <span className="mono type-micro muted">
                      tree_sha256: {scanReport.treeSha256.slice(0, 12)}
                    </span>
                  </div>
                </div>

                <div className="kv-grid">
                  <span className="kv-key">Extension Points</span>
                  <span className="kv-val mono">
                    {scanReport.manifest.extensionPoints.join(", ")}
                  </span>
                  <span className="kv-key">Entrypoint</span>
                  <span className="kv-val mono">
                    {scanReport.manifest.entrypoint.command}{" "}
                    {scanReport.manifest.entrypoint.args.join(" ")}
                  </span>
                  <span className="kv-key">Network</span>
                  <span className="kv-val mono">
                    allowed=
                    {String(scanReport.requestedPermissions.network.allowed)}
                  </span>
                  <span className="kv-key">Filesystem</span>
                  <span className="kv-val mono">
                    read=[
                    {scanReport.requestedPermissions.files.read.join(", ") ||
                      "none"}
                    ] · write=[
                    {scanReport.requestedPermissions.files.write.join(", ") ||
                      "none"}
                    ]
                  </span>
                  <span className="kv-key">LLM Calls</span>
                  <span className="kv-val mono">
                    allowed=
                    {String(scanReport.requestedPermissions.llmCalls.allowed)}{" "}
                    (max $
                    {scanReport.requestedPermissions.llmCalls.maxUsdPerCall.toFixed(
                      2,
                    )}
                    )
                  </span>
                  <span className="kv-key">Data Classes</span>
                  <span className="kv-val mono">
                    {scanReport.requestedPermissions.dataClasses.join(", ")}
                  </span>
                  <span className="kv-key">Events</span>
                  <span className="kv-val mono">
                    {scanReport.requestedPermissions.events.length > 0
                      ? scanReport.requestedPermissions.events.join(", ")
                      : "none"}
                  </span>
                </div>

                {scanReport.findings.length > 0 && (
                  <table className="hairline-table">
                    <thead>
                      <tr>
                        <th>Severity</th>
                        <th>Rule</th>
                        <th>Location</th>
                        <th>Finding</th>
                      </tr>
                    </thead>
                    <tbody>
                      {scanReport.findings.map((f, idx) => (
                        <tr key={`${f.rule}-${idx}`}>
                          <td>
                            <StatusBadge
                              tone={
                                f.severity === "block"
                                  ? "fail"
                                  : f.severity === "warn"
                                    ? "warn"
                                    : "info"
                              }
                              mono
                            >
                              {f.severity}
                            </StatusBadge>
                          </td>
                          <td className="mono type-micro">{f.rule}</td>
                          <td className="mono type-micro muted">
                            {f.file}:{f.line}
                          </td>
                          <td>{f.message}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}

                {scanReport.verdict !== "block" ? (
                  <div className="stack-sm">
                    <p className="type-micro secondary">
                      아래 3가지 보안 확인 항목에 모두 체크하면 플러그인이
                      설치되고 왼쪽 메뉴에 즉시 추가됩니다.
                    </p>
                    <label className="row-inline type-micro">
                      <input
                        type="checkbox"
                        data-testid="guard-check-layer1"
                        checked={checkPermissions}
                        onChange={(e) =>
                          onChangeCheckPermissions(e.target.checked)
                        }
                      />
                      <span>
                        [Layer 1] 요청된 권한(네트워크·LLM 호출·데이터 등급·이벤트)을
                        모두 검토했습니다.
                      </span>
                    </label>
                    <label className="row-inline type-micro">
                      <input
                        type="checkbox"
                        data-testid="guard-check-layer2"
                        checked={checkNoNetwork}
                        onChange={(e) => onChangeCheckNoNetwork(e.target.checked)}
                      />
                      <span>
                        [Layer 2] 플러그인이 호스트 외부 격리 프로세스(egress ·
                        rlimit · redaction 통제)로 실행됨을 이해했습니다.
                      </span>
                    </label>
                    <label className="row-inline type-micro">
                      <input
                        type="checkbox"
                        data-testid="guard-check-layer3"
                        checked={checkHashLocked}
                        onChange={(e) =>
                          onChangeCheckHashLocked(e.target.checked)
                        }
                      />
                      <span>
                        [Layer 3] 실행 전 무결성 해시를{" "}
                        <span className="mono">
                          {scanReport.treeSha256.slice(0, 16)}
                        </span>
                        로 잠금(Lock)하는 데 동의합니다.
                      </span>
                    </label>
                    <div>
                      <button
                        type="button"
                        className="btn btn-primary"
                        data-testid="guard-approve-install-btn"
                        disabled={!checklistComplete || installBusy}
                        onClick={() =>
                          void onApproveInstall({
                            treeSha256: scanReport.treeSha256,
                            trustTier: "reviewed-local",
                          })
                        }
                      >
                        <span>
                          {installBusy
                            ? "Approving & Installing..."
                            : "Approve & Install"}
                        </span>
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="banner-notice fail">
                    정적 보안 가드(Install Guard)에 의해 설치가 차단되었습니다.
                    차단(block) 항목을 해결한 뒤 다시 스캔해 주세요.
                  </div>
                )}
              </section>
            )}

            <section className="ui-card stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  Declared Permissions &amp; Isolation Boundary
                </h3>
                <StatusBadge tone="info" mono>
                  RT-10 · N-08
                </StatusBadge>
              </div>

              {targetPermissions ? (
                renderPermissionsTable(targetPermissions, projectDataClass)
              ) : target?.kind === "catalog" ? (
                <div className="stack-sm">
                  <p className="prose">
                    이 카탈로그 플러그인은 아직 로컬 보안 스캔 전입니다 (Pinned
                    commit:{" "}
                    <span className="mono">
                      {target.catalog.commitSha.slice(0, 12)}
                    </span>
                    ). 스캔을 실행하면 매니페스트 권한과 정적 분석 결과를 즉시
                    검증합니다.
                  </p>
                  <div>
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      disabled={scanBusy}
                      onClick={() => void onInstallCatalog(target.catalog)}
                    >
                      <span>Run 3-Layer Security Scan</span>
                    </button>
                  </div>
                </div>
              ) : (
                <p className="prose muted">
                  Select a plugin or run a static scan to inspect declared
                  permissions.
                </p>
              )}
            </section>

            <section className="ui-card stack-sm">
              <h3 className="type-heading">Host Security Invariants</h3>
              <div className="kv-grid">
                <span className="kv-key">RT-10 Isolation</span>
                <span className="kv-val">
                  Out-of-process stdio JSON-RPC worker with CPU/memory rlimits,
                  strict call timeout, and pre-spawn{" "}
                  <span className="mono">tree_sha256</span> verification.
                </span>
                <span className="kv-key">N-08 Secrets</span>
                <span className="kv-val">
                  Host API keys, cloud tokens, and SQLite paths are never
                  exposed to plugin environment variables or RPC payloads.
                </span>
              </div>
            </section>
          </div>
        )}

        {activeTab === "methods" && (
          <div className="stack-md" data-testid="vsc-panel-methods">
            <section className="ui-card stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  Live JSON-RPC Method Invoke ({ALL_INVOKE_METHODS.length}{" "}
                  Methods)
                </h3>
                <StatusBadge tone="neutral" mono>
                  stdio JSON-RPC
                </StatusBadge>
              </div>

              {approvedPlugins.length === 0 ? (
                <p className="prose muted">
                  설치 후 승인(approved) 상태인 플러그인이 있어야 Live JSON-RPC
                  메서드를 호출할 수 있습니다.
                </p>
              ) : (
                <form
                  className="stack-sm"
                  onSubmit={(e) => void handleInvoke(e)}
                >
                  <div className="row-inline">
                    <select
                      aria-label="Select installed plugin to invoke"
                      className="select-control mono"
                      value={activeInvokeId}
                      onChange={(e) => setInvokeInstallId(e.target.value)}
                    >
                      {approvedPlugins.map((plg) => (
                        <option key={plg.installId} value={plg.installId}>
                          {plg.name} ({plg.extensionPoints.join(",")})
                        </option>
                      ))}
                    </select>
                    <select
                      aria-label="Plugin JSON-RPC method"
                      className="select-control mono"
                      value={invokeMethod}
                      onChange={(e) => {
                        const m = e.target.value as PluginInvokeMethod;
                        setInvokeMethod(m);
                        setInvokeParamsText(defaultParamsForMethod(m));
                      }}
                    >
                      {ALL_INVOKE_METHODS.map((m) => (
                        <option key={m} value={m}>
                          {m}
                        </option>
                      ))}
                    </select>
                    <button
                      type="submit"
                      className="btn btn-sm btn-primary"
                      data-testid="vsc-rpc-invoke-btn"
                      disabled={invokeBusy || !activeInvokeId}
                    >
                      <span>{invokeBusy ? "Invoking..." : "Invoke"}</span>
                    </button>
                  </div>
                  <textarea
                    className="textarea-control"
                    aria-label="JSON-RPC method parameters"
                    value={invokeParamsText}
                    onChange={(e) => setInvokeParamsText(e.target.value)}
                  />
                  {invokeError && (
                    <div className="banner-notice fail">{invokeError}</div>
                  )}
                  {invokeOutput && (
                    <pre className="code-block">{invokeOutput}</pre>
                  )}
                </form>
              )}
            </section>

            <section className="ui-card stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  Rule Evidence Ledger &amp; Experiment Linker
                </h3>
                {ruleEvidence && (
                  <StatusBadge
                    tone={ruleEvidence.hasContradictions ? "warn" : "pass"}
                    mono
                  >
                    {ruleEvidence.ruleId} · {ruleEvidence.level}
                    {ruleEvidence.hasContradictions ? " (contradictions)" : ""}
                  </StatusBadge>
                )}
              </div>

              {allRules.length > 0 && (
                <div className="row-inline">
                  <span className="type-micro muted">Installed Rules:</span>
                  {allRules.map((r) => (
                    <button
                      key={`${r.pluginId}:${r.ruleId}`}
                      type="button"
                      className="filter-chip mono"
                      onClick={() => {
                        setEvPluginId(r.pluginId);
                        setEvRuleId(r.ruleId);
                        setEvVersionRef(r.pluginVersionRef);
                        void onLookupRuleEvidence(
                          r.pluginId,
                          r.ruleId,
                          r.pluginVersionRef,
                        );
                      }}
                    >
                      {r.ruleId}
                    </button>
                  ))}
                </div>
              )}

              <div className="row-inline">
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="Rule evidence plugin ID"
                  placeholder="pluginId"
                  value={evPluginId}
                  onChange={(e) => setEvPluginId(e.target.value)}
                />
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="Rule evidence rule ID"
                  placeholder="ruleId"
                  value={evRuleId}
                  onChange={(e) => setEvRuleId(e.target.value)}
                />
                <button
                  type="button"
                  className="btn btn-sm"
                  data-testid="vsc-load-rule-evidence-btn"
                  disabled={!evPluginId.trim() || !evRuleId.trim()}
                  onClick={() =>
                    void onLookupRuleEvidence(
                      evPluginId.trim(),
                      evRuleId.trim(),
                      evVersionRef.trim() || undefined,
                    )
                  }
                >
                  <span>Load Evidence</span>
                </button>
              </div>

              {experiments.length > 0 && (
                <div className="row-inline">
                  <select
                    aria-label="Experiment to link to lint rule"
                    className="select-control mono"
                    value={evExpId || experiments[0].id}
                    onChange={(e) => setEvExpId(e.target.value)}
                  >
                    {experiments.map((ex) => (
                      <option key={ex.id} value={ex.id}>
                        {ex.name} ({ex.id.slice(0, 8)})
                      </option>
                    ))}
                  </select>
                  <select
                    aria-label="Rule evidence direction"
                    className="select-control mono"
                    value={evDirection}
                    onChange={(e) =>
                      setEvDirection(
                        e.target.value as
                          | "supports"
                          | "contradicts"
                          | "withdrawn",
                      )
                    }
                  >
                    <option value="supports">supports</option>
                    <option value="contradicts">contradicts</option>
                    <option value="withdrawn">withdrawn</option>
                  </select>
                  <select
                    aria-label="Supported arm"
                    className="select-control mono"
                    value={evArm}
                    onChange={(e) => setEvArm(e.target.value as "A" | "B")}
                  >
                    <option value="B">Arm B</option>
                    <option value="A">Arm A</option>
                  </select>
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    data-testid="vsc-link-rule-evidence-btn"
                    disabled={!evPluginId.trim() || !evRuleId.trim()}
                    onClick={() =>
                      void onLinkRuleEvidence({
                        pluginId: evPluginId.trim(),
                        pluginVersionRef: evVersionRef.trim() || "local",
                        ruleId: evRuleId.trim(),
                        experimentId: evExpId || experiments[0].id,
                        supportedArm: evArm,
                        direction: evDirection,
                      })
                    }
                  >
                    <span>Link Rule Evidence</span>
                  </button>
                </div>
              )}

              {ruleEvidence ? (
                <table className="hairline-table">
                  <thead>
                    <tr>
                      <th>Experiment</th>
                      <th>Direction</th>
                      <th>Arm</th>
                      <th>Models</th>
                      <th>Version State</th>
                    </tr>
                  </thead>
                  <tbody>
                    {ruleEvidence.links.map((lnk) => (
                      <tr key={lnk.id}>
                        <td className="mono type-micro">
                          {lnk.experimentId.slice(0, 12)}
                        </td>
                        <td className="mono type-micro">
                          <span className="row-inline">
                            <span
                              className={`dot ${
                                lnk.direction === "supports"
                                  ? "dot-pass"
                                  : lnk.direction === "contradicts"
                                    ? "dot-warn"
                                    : "dot-muted"
                              }`}
                            />
                            <span>{lnk.direction}</span>
                          </span>
                        </td>
                        <td className="mono type-micro">
                          Arm {lnk.supportedArm}
                        </td>
                        <td className="mono type-micro">
                          {lnk.answeredModels.join(", ")}
                        </td>
                        <td className="mono type-micro muted">
                          {lnk.stale ? "stale (prior plugin sha)" : "current"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              ) : (
                <p className="prose muted">
                  설치된 규칙을 선택하거나 pluginId · ruleId를 입력해 실험 검증
                  근거 원장을 조회하세요.
                </p>
              )}
            </section>
          </div>
        )}
      </div>
    </>
  );
};
