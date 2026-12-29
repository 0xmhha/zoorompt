import React, { useEffect, useMemo, useRef, useState } from "react";
import type {
  CatalogPluginDTO,
  DataClass,
  ExperimentSummaryDTO,
  InstalledPluginDTO,
  PluginScanReportDTO,
  RuleEvidenceSummaryDTO,
} from "../api/schemas";
import { HelpTip } from "../components/HelpTip";
import { IconPalette, IconPlugins, PluginIcon } from "../components/Icons";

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

const COMMIT_SHA_RE = /^[0-9a-f]{40}$/;

const CANONICAL_CATEGORIES = [
  "Appearance",
  "Editor Assistant",
  "Knowledge",
  "Evaluation",
  "Security & Data",
] as const;

function formatCategoryLabel(catName: string): string {
  if (catName === "Appearance") return "Appearance (테마)";
  return catName;
}

const ALL_INVOKE_METHODS: PluginInvokeMethod[] = [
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

function defaultParamsForMethod(method: PluginInvokeMethod): string {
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
  const [sourcePath, setSourcePath] = useState("examples/plugins/linter-python");
  const [commitSha, setCommitSha] = useState("");
  const [scanError, setScanError] = useState<string | null>(null);
  const [scanBusy, setScanBusy] = useState(false);
  const [scanningCatalogId, setScanningCatalogId] = useState<string | null>(
    null,
  );
  const [installBusy, setInstallBusy] = useState(false);
  const [transitionBusyId, setTransitionBusyId] = useState<string | null>(null);
  const [selectedCategory, setSelectedCategory] = useState<string>(
    initialCategory || "all",
  );

  useEffect(() => {
    if (initialCategory) {
      setSelectedCategory(initialCategory);
    }
  }, [initialCategory]);

  const [checkPermissions, setCheckPermissions] = useState(false);
  const [checkNoNetwork, setCheckNoNetwork] = useState(false);
  const [checkHashLocked, setCheckHashLocked] = useState(false);

  const scanReportRef = useRef<HTMLElement | null>(null);
  const lastReportShaRef = useRef<string | null>(null);

  // Reset checklist & smoothly scroll to 3-Layer Security Guard panel whenever a new scanReport arrives
  useEffect(() => {
    if (!scanReport) {
      lastReportShaRef.current = null;
      return;
    }
    if (lastReportShaRef.current !== scanReport.treeSha256) {
      lastReportShaRef.current = scanReport.treeSha256;
      setCheckPermissions(false);
      setCheckNoNetwork(false);
      setCheckHashLocked(false);
      scanReportRef.current?.scrollIntoView?.({
        behavior: "smooth",
        block: "nearest",
      });
    }
  }, [scanReport]);

  // Approved plugins shown in Left Nav Rail
  const approvedPlugins = useMemo(
    () => installed.filter((p) => p.status === "approved"),
    [installed],
  );

  // Map pluginId -> active/non-revoked installed record for quick catalog badge lookup
  const installedByPluginId = useMemo(() => {
    const map = new Map<string, InstalledPluginDTO>();
    for (const plg of installed) {
      if (plg.status !== "revoked") {
        map.set(plg.pluginId, plg);
      }
    }
    return map;
  }, [installed]);

  // Ordered categories for catalog filter tabs (always includes Appearance & canonical tabs)
  const catalogCategories = useMemo(() => {
    const ordered: string[] = [...CANONICAL_CATEGORIES];
    const seen = new Set<string>(ordered);
    for (const item of catalog) {
      const cat = item.ui?.category;
      if (cat && !seen.has(cat)) {
        seen.add(cat);
        ordered.push(cat);
      }
    }
    return ordered;
  }, [catalog]);

  const filteredCatalog = useMemo(() => {
    if (selectedCategory === "all") return catalog;
    if (selectedCategory === "Appearance") {
      return catalog.filter(
        (c) =>
          c.ui?.category === "Appearance" ||
          c.extensionPoints.includes("theme"),
      );
    }
    return catalog.filter((c) => c.ui?.category === selectedCategory);
  }, [catalog, selectedCategory]);

  // Plugin Invoke Test Runner state (F-29)
  const [invokeInstallId, setInvokeInstallId] = useState("");
  const [invokeMethod, setInvokeMethod] =
    useState<PluginInvokeMethod>("linter/check");
  const [invokeParamsText, setInvokeParamsText] = useState(() =>
    defaultParamsForMethod("linter/check"),
  );
  const [invokeOutput, setInvokeOutput] = useState<string | null>(null);
  const [invokeError, setInvokeError] = useState<string | null>(null);
  const [invokeBusy, setInvokeBusy] = useState(false);

  // Dynamic Rule Evidence Viewer & Linker (F-34)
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

  const checklistComplete =
    checkPermissions && checkNoNetwork && checkHashLocked;
  const activeInvokeId =
    invokeInstallId &&
    approvedPlugins.some((p) => p.installId === invokeInstallId)
      ? invokeInstallId
      : approvedPlugins[0]?.installId ?? "";

  const handleScanManual = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = sourcePath.trim();
    if (!trimmed) return;
    if (trimmed.includes("://") || trimmed.startsWith("git@")) {
      if (!COMMIT_SHA_RE.test(commitSha.trim())) {
        setScanError(
          "UNPINNED_GIT_URL: External Git plugins MUST specify an exact 40-hex commit SHA (D-17).",
        );
        return;
      }
      setScanError(null);
      setScanBusy(true);
      try {
        await onScanSource({ gitUrl: trimmed, commitSha: commitSha.trim() });
      } finally {
        setScanBusy(false);
      }
      return;
    }
    setScanError(null);
    setScanBusy(true);
    try {
      await onScanSource({ localPath: trimmed });
    } finally {
      setScanBusy(false);
    }
  };

  const handleScanCatalogEntry = async (cat: CatalogPluginDTO) => {
    setScanError(null);
    setScanBusy(true);
    setScanningCatalogId(cat.id);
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

  return (
    <div className="main-stage" data-testid="plugins-guard-view">
      {/* Header */}
      <div className="stage-header">
        <div className="stage-header-group">
          <span className="zone-header-badge" data-zone="plugins">
            <IconPlugins size={14} />
          </span>
          <h2 className="type-heading">Plugins &amp; 3-Layer Security Guard</h2>
          <HelpTip
            title="zoorompt 플러그인 & 3-Layer 보안 가드"
            body="플러그인은 호스트와 분리된 격리 프로세스(stdio JSON-RPC)로 실행됩니다. 설치 전 정적 위험 스캔(Layer 1), 신뢰 등급(Layer 2), 실행 직전 tree_sha256 무결성 검증(Layer 3)을 모두 통과해야 동작합니다."
            impact="승인(ON)된 플러그인은 Remix IDE처럼 왼쪽 네비게이션 레일에 전용 아이콘으로 추가되어 원클릭 워크벤치 패널을 열 수 있습니다."
            align="left"
          />
        </div>
        <span className="badge-mono">dataClass: {projectDataClass}</span>
      </div>

      <div className="stage-scroll stack-md">
        {/* 1. Top Status Summary Banner */}
        <section
          className="banner-notice pass row-between plugin-summary-banner"
          aria-label="플러그인 상태 요약"
        >
          <div className="row-inline">
            <span className="dot dot-pass" aria-hidden="true" />
            <strong>
              설치됨 {installed.length}개 · 왼쪽 메뉴 활성화{" "}
              {approvedPlugins.length}개
            </strong>
            <span className="type-micro secondary">
              (Layer 1 정적 스캔 · Layer 2 신뢰 등급 · Layer 3 실행 전 해시 잠금)
            </span>
          </div>
          <span className="mono type-micro muted">
            Catalog {catalog.length} plugins
          </span>
        </section>

        {/* 2. Installed Plugins Section (Remix IDE Cards with ON/OFF & Open Panel) */}
        <section className="stack-sm" aria-label="설치된 플러그인">
          <div className="row-between">
            <h3 className="type-heading">
              설치된 플러그인 ({installed.length})
            </h3>
            <span className="type-micro muted">
              스위치를 켜면 왼쪽 메뉴에 아이콘이 즉시 나타납니다
            </span>
          </div>

          {installed.length === 0 ? (
            <div className="empty-state-box">
              <p className="prose">
                아직 설치된 플러그인이 없습니다. 아래 기본 제공 카탈로그에서
                원하는 플러그인의 <strong>“스캔 &amp; 설치 준비”</strong> 버튼을
                클릭하면 경로 입력 없이 바로 보안 검증 후 설치할 수 있습니다.
              </p>
            </div>
          ) : (
            <div className="plugin-card-grid stack-sm">
              {installed.map((plg) => {
                const isApproved = plg.status === "approved";
                const isRevoked = plg.status === "revoked";
                const isBusy = transitionBusyId === plg.installId;
                const isThemePlugin = plg.extensionPoints.includes("theme");
                const isAppliedTheme =
                  isThemePlugin && activeThemeId === `plugin:${plg.installId}`;

                return (
                  <article
                    key={plg.installId}
                    className="ui-card plugin-card"
                    data-plugin-status={plg.status}
                  >
                    <div className="row-between">
                      <div className="row-inline minw-0">
                        <span className="plugin-card-icon">
                          <PluginIcon icon={plg.ui?.sidebarIcon} size={19} />
                        </span>
                        <strong className="type-heading">{plg.name}</strong>
                        <span className="badge-mono">v{plg.version}</span>
                        {plg.ui?.category && (
                          <span className="badge-mono">{plg.ui.category}</span>
                        )}
                        <span className="badge-mono">{plg.trustTier}</span>
                      </div>

                      <div className="row-inline">
                        {isApproved && isThemePlugin && onApplyThemePlugin && (
                          <button
                            type="button"
                            className={`btn btn-sm${isAppliedTheme ? " btn-secondary" : " btn-primary"}`}
                            aria-pressed={isAppliedTheme}
                            disabled={isAppliedTheme}
                            onClick={() => onApplyThemePlugin(plg.installId)}
                          >
                            <span>
                              {isAppliedTheme
                                ? "현재 적용 중 ✓"
                                : "이 테마 적용"}
                            </span>
                          </button>
                        )}

                        {!isRevoked && (
                          <button
                            type="button"
                            role="switch"
                            aria-checked={isApproved}
                            className={`toggle-switch btn btn-sm${isApproved ? " is-on" : ""}`}
                            disabled={isBusy}
                            onClick={() => {
                              setTransitionBusyId(plg.installId);
                              void onTransitionPlugin(
                                plg.installId,
                                isApproved ? "disable" : "reenable",
                              ).finally(() => setTransitionBusyId(null));
                            }}
                          >
                            <span
                              className={`dot ${
                                isApproved
                                  ? "dot-pass"
                                  : plg.status === "quarantined"
                                    ? "dot-fail"
                                    : "dot-warn"
                              }`}
                              aria-hidden="true"
                            />
                            <span>
                              {isApproved
                                ? "활성 (왼쪽 메뉴 표시됨)"
                                : "비활성"}
                            </span>
                          </button>
                        )}

                        {isApproved && onOpenPluginPanel && (
                          <button
                            type="button"
                            className={`btn btn-sm${isThemePlugin ? " btn-secondary" : " btn-primary"}`}
                            onClick={() => onOpenPluginPanel(plg.installId)}
                          >
                            <span>패널 열기 →</span>
                          </button>
                        )}

                        {!isRevoked && (
                          <button
                            type="button"
                            className="btn btn-sm btn-danger"
                            disabled={isBusy}
                            onClick={() => {
                              setTransitionBusyId(plg.installId);
                              void onTransitionPlugin(
                                plg.installId,
                                "revoke",
                              ).finally(() => setTransitionBusyId(null));
                            }}
                          >
                            <span>Revoke</span>
                          </button>
                        )}
                      </div>
                    </div>

                    {plg.ui?.summary && (
                      <p className="prose">{plg.ui.summary}</p>
                    )}

                    <div className="row-between">
                      <div className="row-inline">
                        {isThemePlugin ? (
                          <span className="badge-mono">
                            <IconPalette size={12} /> 테마 플러그인 ·
                            네트워크/파일 권한 없음
                          </span>
                        ) : (
                          <span className="type-micro muted">
                            {plg.ui?.whereUsed && plg.ui.whereUsed.length > 0
                              ? plg.ui.whereUsed.join(" · ")
                              : plg.extensionPoints.join(", ")}
                          </span>
                        )}
                      </div>
                      <span className="mono type-micro muted">
                        tree_sha256: {plg.treeSha256.slice(0, 12)} ·{" "}
                        {plg.commitSha ? plg.commitSha.slice(0, 8) : "local"}
                      </span>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {/* 3. Bundled Catalog Section (1-Click Scan & Install) */}
        <section className="stack-sm" aria-label="기본 제공 플러그인 카탈로그">
          <div className="row-between">
            <div className="row-inline">
              <h3 className="type-heading">
                기본 제공 플러그인 카탈로그 ({catalog.length})
              </h3>
              <span className="type-micro muted">
                경로 입력 없이 원클릭 보안 스캔 후 설치
              </span>
            </div>

            {catalogCategories.length > 0 && (
              <div className="filter-group">
                <button
                  type="button"
                  className={`filter-chip${selectedCategory === "all" ? " active" : ""}`}
                  onClick={() => setSelectedCategory("all")}
                >
                  전체 ({catalog.length})
                </button>
                {catalogCategories.map((catName) => (
                  <button
                    key={catName}
                    type="button"
                    className={`filter-chip${selectedCategory === catName ? " active" : ""}`}
                    onClick={() => setSelectedCategory(catName)}
                  >
                    {formatCategoryLabel(catName)}
                  </button>
                ))}
              </div>
            )}
          </div>

          {catalog.length === 0 ? (
            <p className="prose muted">
              <span className="mono">/api/plugins/catalog</span>에서 반환된
              카탈로그 항목이 없습니다.
            </p>
          ) : filteredCatalog.length === 0 ? (
            <div className="empty-state-box">
              <p className="prose muted">
                선택한 카테고리({formatCategoryLabel(selectedCategory)})에
                해당하는 플러그인이 없습니다.
              </p>
            </div>
          ) : (
            <div className="plugin-catalog-grid stack-sm">
              {filteredCatalog.map((cat) => {
                const existing = installedByPluginId.get(cat.id);
                const isScanningThis = scanningCatalogId === cat.id;
                const isThemeEntry = cat.extensionPoints.includes("theme");
                const isAppliedTheme =
                  isThemeEntry &&
                  existing !== undefined &&
                  activeThemeId === `plugin:${existing.installId}`;

                return (
                  <article
                    key={cat.id}
                    className="ui-card plugin-catalog-card"
                    data-catalog-plugin-id={cat.id}
                  >
                    <div className="row-between">
                      <div className="row-inline minw-0">
                        <span className="plugin-card-icon">
                          <PluginIcon
                            icon={
                              cat.ui?.sidebarIcon ??
                              (isThemeEntry ? "palette" : undefined)
                            }
                            size={19}
                          />
                        </span>
                        <strong className="type-heading">{cat.name}</strong>
                        <span className="badge-mono">v{cat.version}</span>
                        <span className="badge-mono">
                          {cat.ui?.category ??
                            (isThemeEntry ? "Appearance" : cat.extensionPoints[0])}
                        </span>
                        <span className="badge-mono">{cat.trustTier}</span>
                      </div>

                      <div className="row-inline">
                        {existing ? (
                          <>
                            <span className="badge-mono pass">설치됨 ✓</span>
                            {existing.status === "approved" &&
                              isThemeEntry &&
                              onApplyThemePlugin && (
                                <button
                                  type="button"
                                  className="btn btn-sm btn-secondary"
                                  aria-pressed={isAppliedTheme}
                                  disabled={isAppliedTheme}
                                  onClick={() =>
                                    onApplyThemePlugin(existing.installId)
                                  }
                                >
                                  <span>
                                    {isAppliedTheme
                                      ? "현재 적용 중 ✓"
                                      : "이 테마 적용"}
                                  </span>
                                </button>
                              )}
                            {existing.status === "approved" &&
                              onOpenPluginPanel && (
                                <button
                                  type="button"
                                  className="btn btn-sm btn-secondary"
                                  onClick={() =>
                                    onOpenPluginPanel(existing.installId)
                                  }
                                >
                                  <span>패널 열기 →</span>
                                </button>
                              )}
                          </>
                        ) : (
                          <button
                            type="button"
                            className="btn btn-sm btn-secondary"
                            disabled={scanBusy}
                            onClick={() => void handleScanCatalogEntry(cat)}
                          >
                            <span>
                              {isScanningThis
                                ? "보안 스캔 중..."
                                : "스캔 & 설치 준비"}
                            </span>
                          </button>
                        )}
                      </div>
                    </div>

                    <p className="prose">
                      {isThemeEntry || cat.id === "zoorompt.storage.gdrive"
                        ? cat.description || cat.ui?.summary
                        : cat.ui?.summary ?? cat.description}
                    </p>

                    <div className="row-between">
                      <div className="row-inline">
                        {isThemeEntry ? (
                          <span className="badge-mono">
                            <IconPalette size={12} /> 테마 플러그인 ·
                            네트워크/파일 권한 없음
                          </span>
                        ) : (
                          <span className="type-micro muted">
                            {cat.ui?.whereUsed && cat.ui.whereUsed.length > 0
                              ? cat.ui.whereUsed.join(" · ")
                              : cat.extensionPoints.join(", ")}
                          </span>
                        )}
                      </div>
                      <span className="mono type-micro muted">
                        commit {cat.commitSha.slice(0, 10)}
                      </span>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {/* 4. 3-Layer Security Guard Review Panel (highlighted right below when scanReport is ready) */}
        {scanReport && (
          <section
            ref={scanReportRef}
            className="ui-card plugin-guard-review"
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
              <span className="mono type-micro">
                verdict: <strong>{scanReport.verdict}</strong> · tree_sha256:{" "}
                {scanReport.treeSha256.slice(0, 12)}
              </span>
            </div>

            <div className="kv-grid">
              <span className="kv-key">Extension Points</span>
              <span className="kv-val mono">
                {scanReport.manifest.extensionPoints.join(", ")}
              </span>
              <span className="kv-key">Network</span>
              <span className="kv-val mono">
                allowed={String(scanReport.requestedPermissions.network.allowed)}
              </span>
              <span className="kv-key">LLM Calls</span>
              <span className="kv-val mono">
                allowed=
                {String(scanReport.requestedPermissions.llmCalls.allowed)} (max
                $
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
              <div>
                {scanReport.findings.map((f, idx) => (
                  <div key={idx} className="hairline-row row-between">
                    <div>
                      <span className="mono type-micro">
                        [{f.severity}] {f.rule} ({f.file}:{f.line})
                      </span>
                      <p className="prose">{f.message}</p>
                    </div>
                  </div>
                ))}
              </div>
            )}

            {scanReport.verdict !== "block" ? (
              <div className="stack-sm">
                <p className="type-micro secondary">
                  아래 3가지 보안 확인 항목에 모두 체크하면 플러그인이 설치되고
                  왼쪽 메뉴에 즉시 추가됩니다.
                </p>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={checkPermissions}
                    onChange={(e) => setCheckPermissions(e.target.checked)}
                  />
                  <span>
                    [Layer 1] 요청된 권한(네트워크·LLM 호출·데이터 등급·이벤트)을
                    모두 검토했습니다.
                  </span>
                </label>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={checkNoNetwork}
                    onChange={(e) => setCheckNoNetwork(e.target.checked)}
                  />
                  <span>
                    [Layer 2] 플러그인이 호스트 외부 격리 프로세스(egress ·
                    rlimit · redaction 통제)로 실행됨을 이해했습니다.
                  </span>
                </label>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={checkHashLocked}
                    onChange={(e) => setCheckHashLocked(e.target.checked)}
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
                    disabled={!checklistComplete || installBusy}
                    onClick={() => {
                      setInstallBusy(true);
                      void onApproveInstall({
                        treeSha256: scanReport.treeSha256,
                        trustTier: "reviewed-local",
                      }).finally(() => setInstallBusy(false));
                    }}
                  >
                    <span>
                      {installBusy
                        ? "설치 중..."
                        : "승인 & 설치 (왼쪽 메뉴에 추가)"}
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

        {/* 5. Collapsible: Manual Custom Local Folder / Git URL Scanner */}
        <details className="plugin-dev-details ui-card">
          <summary className="type-heading">
            커스텀 로컬 폴더 / Git URL 직접 스캔 (Install Guard)
          </summary>
          <div className="stack-sm mt-6">
            <p className="type-micro secondary">
              직접 작성한 로컬 플러그인 디렉터리나 40자리 커밋 SHA가 고정된 외부
              Git 저장소를 스캔합니다.
            </p>
            <form
              className="row-inline"
              onSubmit={(e) => void handleScanManual(e)}
            >
              <input
                type="text"
                className="input-control"
                aria-label="Plugin local path or Git repository"
                placeholder="Local plugin folder or Git repo"
                value={sourcePath}
                onChange={(e) => setSourcePath(e.target.value)}
              />
              <input
                type="text"
                className="input-control mono"
                aria-label="40-hex pinned commit SHA"
                placeholder="40-hex commit SHA (required for Git)"
                value={commitSha}
                onChange={(e) => setCommitSha(e.target.value)}
              />
              <button
                type="submit"
                className="btn btn-primary"
                disabled={scanBusy}
              >
                <span>{scanBusy ? "Scanning..." : "Run Static Scan"}</span>
              </button>
            </form>
            {scanError && <div className="banner-notice fail">{scanError}</div>}
          </div>
        </details>

        {/* 6. Collapsible: Developer Raw JSON-RPC Test Runner */}
        <details className="plugin-dev-details ui-card">
          <summary className="type-heading">
            개발자용 Raw JSON-RPC 테스트 ({ALL_INVOKE_METHODS.length} Methods)
          </summary>
          <div className="stack-sm mt-6">
            {approvedPlugins.length === 0 ? (
              <p className="prose muted">
                플러그인을 설치하고 활성화(ON)하면 Raw JSON-RPC 메서드를 직접
                테스트할 수 있습니다.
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
                    disabled={invokeBusy || !activeInvokeId}
                  >
                    <span>{invokeBusy ? "Invoking..." : "Invoke Plugin"}</span>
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
          </div>
        </details>

        {/* 7. Collapsible: Rule Evidence Ledger & Linker */}
        <details className="plugin-dev-details ui-card">
          <summary className="type-heading">
            규칙 근거 원장 &amp; 실험 연결 (Rule Evidence Ledger)
          </summary>
          <div className="stack-sm mt-6">
            <div className="row-between">
              <span className="type-micro secondary">
                린트 규칙이 실제 A/B 실험에서 입증(supports) 또는
                반박(contradicts)된 근거를 연결합니다.
              </span>
              {ruleEvidence && (
                <span className="mono type-micro">
                  {ruleEvidence.ruleId} · level:{" "}
                  <strong>{ruleEvidence.level}</strong>
                  {ruleEvidence.hasContradictions
                    ? " · contradictions present"
                    : ""}
                </span>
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
                placeholder="pluginId"
                value={evPluginId}
                onChange={(e) => setEvPluginId(e.target.value)}
              />
              <input
                type="text"
                className="input-control mono"
                placeholder="ruleId"
                value={evRuleId}
                onChange={(e) => setEvRuleId(e.target.value)}
              />
              <button
                type="button"
                className="btn btn-sm"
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
                설치된 린트 규칙을 선택하거나 pluginId·ruleId를 입력해 호스트
                검증 근거 원장을 조회하세요.
              </p>
            )}
          </div>
        </details>
      </div>
    </div>
  );
};
