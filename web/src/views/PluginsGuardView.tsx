import React, { useMemo, useState } from "react";
import type {
  CatalogPluginDTO,
  DataClass,
  ExperimentSummaryDTO,
  InstalledPluginDTO,
  PluginScanReportDTO,
  RuleEvidenceSummaryDTO,
} from "../api/schemas";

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
  | "redactor/redact";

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
}

const COMMIT_SHA_RE = /^[0-9a-f]{40}$/;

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
];

function defaultParamsForMethod(method: PluginInvokeMethod): string {
  switch (method) {
    case "linter/check":
      return JSON.stringify(
        {
          projectId: "",
          versionId: "",
          files: [{ path: "SKILL.md", text: "- 가능하면 표준 라이브러리만 사용합니다.\n" }],
        },
        null,
        2,
      );
    case "formatter/format":
      return JSON.stringify(
        { file: "SKILL.md", text: "## Rules\n-  item   \n" },
        null,
        2,
      );
    case "redactor/redact":
      return JSON.stringify(
        { text: "Contact user@example.com or 010-1234-5678.", dataClass: "redacted" },
        null,
        2,
      );
    case "snippet/list":
    case "storage/list":
    case "guidePack/export":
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
}) => {
  const [sourcePath, setSourcePath] = useState("examples/plugins/linter-python");
  const [commitSha, setCommitSha] = useState("");
  const [scanError, setScanError] = useState<string | null>(null);
  const [scanBusy, setScanBusy] = useState(false);
  const [installBusy, setInstallBusy] = useState(false);

  const [checkPermissions, setCheckPermissions] = useState(false);
  const [checkNoNetwork, setCheckNoNetwork] = useState(false);
  const [checkHashLocked, setCheckHashLocked] = useState(false);

  // Plugin Invoke Test Runner state (F-29)
  const approvedPlugins = useMemo(
    () => installed.filter((p) => p.status === "approved"),
    [installed],
  );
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

  const checklistComplete = checkPermissions && checkNoNetwork && checkHashLocked;
  const activeInvokeId =
    invokeInstallId && approvedPlugins.some((p) => p.installId === invokeInstallId)
      ? invokeInstallId
      : approvedPlugins[0]?.installId ?? "";

  const handleScan = async (e: React.FormEvent) => {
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
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">Plugins &amp; 3-Layer Security Guard</h2>
          <span className="type-micro mono muted">
            Layer 1 Static Scan · Layer 2 Trust Tiers · Layer 3 Pre-Spawn tree_sha256 Lock
          </span>
        </div>
      </div>

      <div className="stage-scroll stack-md">
        {/* Layer 1: Install Guard Scan Form */}
        <section className="stack-sm">
          <h3 className="type-heading">1. Install Guard Static Scanner (F-49)</h3>
          <form className="row-inline" onSubmit={(e) => void handleScan(e)}>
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
        </section>

        {/* Risk Report & Author Checklist */}
        {scanReport && (
          <section
            className="ui-card"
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
                  Risk Report: {scanReport.manifest.name} ({scanReport.manifest.version})
                </strong>
              </div>
              <span className="mono type-micro">
                verdict: {scanReport.verdict} · tree_sha256:{" "}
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
                allowed={String(scanReport.requestedPermissions.llmCalls.allowed)}{" "}
                (max $
                {scanReport.requestedPermissions.llmCalls.maxUsdPerCall.toFixed(2)})
              </span>
              <span className="kv-key">Data Classes</span>
              <span className="kv-val mono">
                {scanReport.requestedPermissions.dataClasses.join(", ")}
              </span>
              <span className="kv-key">Events</span>
              <span className="kv-val mono">
                {scanReport.requestedPermissions.events.join(", ")}
              </span>
            </div>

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

            {scanReport.verdict !== "block" ? (
              <div className="stack-sm">
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={checkPermissions}
                    onChange={(e) => setCheckPermissions(e.target.checked)}
                  />
                  <span>I reviewed all requested permissions and data classes.</span>
                </label>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={checkNoNetwork}
                    onChange={(e) => setCheckNoNetwork(e.target.checked)}
                  />
                  <span>
                    I understand plugins run out-of-process with host-enforced
                    egress, rlimit, &amp; redaction.
                  </span>
                </label>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={checkHashLocked}
                    onChange={(e) => setCheckHashLocked(e.target.checked)}
                  />
                  <span>
                    Lock pre-spawn integrity to{" "}
                    <span className="mono">
                      {scanReport.treeSha256.slice(0, 16)}
                    </span>
                    .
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
                        ? "Installing..."
                        : "Approve & Install Plugin"}
                    </span>
                  </button>
                </div>
              </div>
            ) : (
              <div className="banner-notice fail">
                Installation blocked by Static Install Guard. Resolve blocking
                findings before retrying.
              </div>
            )}
          </section>
        )}

        {/* Installed Plugins & Lifecycle */}
        <section className="stack-sm">
          <h3 className="type-heading">
            2. Installed Plugins &amp; Trust Tiers ({installed.length})
          </h3>
          {installed.length === 0 ? (
            <div className="empty-state-box">
              <p className="prose">
                No plugins installed yet. Scan an entry from the Commit-Pinned
                Catalog below or provide a local plugin folder path above.
              </p>
            </div>
          ) : (
            <table className="hairline-table">
              <thead>
                <tr>
                  <th>Plugin</th>
                  <th>Trust Tier</th>
                  <th>Status</th>
                  <th>tree_sha256</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {installed.map((plg) => (
                  <tr key={plg.installId}>
                    <td>
                      <div>
                        <strong>{plg.name}</strong>{" "}
                        <span className="mono type-micro muted">
                          {plg.version}
                        </span>
                      </div>
                      <div className="mono type-micro muted">
                        {plg.extensionPoints.join(", ")} · commit{" "}
                        {plg.commitSha ? plg.commitSha.slice(0, 8) : "local"}
                      </div>
                    </td>
                    <td className="mono type-micro">{plg.trustTier}</td>
                    <td>
                      <span className="row-inline mono type-micro">
                        <span
                          className={`dot ${
                            plg.status === "approved"
                              ? "dot-pass"
                              : plg.status === "quarantined" ||
                                  plg.status === "revoked"
                                ? "dot-fail"
                                : "dot-warn"
                          }`}
                        />
                        <span>{plg.status}</span>
                      </span>
                    </td>
                    <td className="mono type-micro">
                      {plg.treeSha256.slice(0, 12)}
                    </td>
                    <td>
                      <div className="row-inline">
                        {plg.status === "approved" ? (
                          <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() =>
                              void onTransitionPlugin(plg.installId, "disable")
                            }
                          >
                            <span>Disable</span>
                          </button>
                        ) : plg.status !== "revoked" ? (
                          <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() =>
                              void onTransitionPlugin(plg.installId, "reenable")
                            }
                          >
                            <span>Re-enable</span>
                          </button>
                        ) : null}
                        {plg.status !== "revoked" && (
                          <button
                            type="button"
                            className="btn btn-sm btn-danger"
                            onClick={() =>
                              void onTransitionPlugin(plg.installId, "revoke")
                            }
                          >
                            <span>Revoke</span>
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>

        {/* Plugin Invoke Test Runner (F-29, POST /api/plugins/{installId}/invoke) */}
        <section className="hairline-row stack-sm">
          <div className="row-between">
            <h3 className="type-heading">
              3. Plugin JSON-RPC Invoke Runner (F-29 · 11 Methods)
            </h3>
            <span className="mono type-micro muted">
              dataClass: {projectDataClass}
            </span>
          </div>
          {approvedPlugins.length === 0 ? (
            <p className="prose muted">
              Install and approve a plugin to test JSON-RPC methods interactively.
            </p>
          ) : (
            <form className="stack-sm" onSubmit={(e) => void handleInvoke(e)}>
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
              {invokeOutput && <pre className="code-block">{invokeOutput}</pre>}
            </form>
          )}
        </section>

        {/* Commit-Pinned Catalog (using real localPath / commitSha) */}
        <section className="stack-sm">
          <h3 className="type-heading">
            4. Commit-Pinned Plugin Catalog ({catalog.length} · F-41)
          </h3>
          {catalog.length === 0 ? (
            <p className="prose muted">
              No catalog entries returned by <span className="mono">/api/plugins/catalog</span>.
            </p>
          ) : (
            <table className="hairline-table">
              <thead>
                <tr>
                  <th>Catalog Entry</th>
                  <th>Source</th>
                  <th>Commit SHA</th>
                  <th>Trust</th>
                  <th>Scan</th>
                </tr>
              </thead>
              <tbody>
                {catalog.map((cat) => (
                  <tr key={cat.id}>
                    <td>
                      <div>
                        <strong>{cat.name}</strong>{" "}
                        <span className="mono type-micro muted">
                          {cat.version}
                        </span>
                      </div>
                      <div className="type-micro secondary">
                        {cat.description}
                      </div>
                    </td>
                    <td className="mono type-micro muted">
                      {cat.localPath ?? cat.id}
                    </td>
                    <td className="mono type-micro">
                      {cat.commitSha.slice(0, 12)}
                    </td>
                    <td className="mono type-micro">{cat.trustTier}</td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-sm"
                        disabled={scanBusy}
                        onClick={() => {
                          setScanBusy(true);
                          const src = cat.localPath
                            ? { localPath: cat.localPath }
                            : {
                                gitUrl: cat.id.includes("://") ? cat.id : undefined,
                                localPath: cat.id.includes("://")
                                  ? undefined
                                  : cat.id,
                                commitSha: cat.commitSha,
                              };
                          void onScanSource(src).finally(() =>
                            setScanBusy(false),
                          );
                        }}
                      >
                        <span>Scan Risk</span>
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>

        {/* Host-Computed Rule Evidence Ledger & Linker (F-34, Q-04, ADR-002) */}
        <section className="hairline-row stack-sm">
          <div className="row-between">
            <h3 className="type-heading">5. Rule Evidence Ledger &amp; Linker (F-34)</h3>
            {ruleEvidence && (
              <span className="mono type-micro">
                {ruleEvidence.ruleId} · level:{" "}
                <strong>{ruleEvidence.level}</strong>
                {ruleEvidence.hasContradictions ? " · contradictions present" : ""}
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
                    e.target.value as "supports" | "contradicts" | "withdrawn",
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
                    <td className="mono type-micro">Arm {lnk.supportedArm}</td>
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
              Select an installed rule or enter pluginId &amp; ruleId to inspect
              host-computed evidence links.
            </p>
          )}
        </section>
      </div>
    </div>
  );
};
