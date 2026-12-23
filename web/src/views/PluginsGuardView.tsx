import React, { useState } from "react";
import type {
  CatalogPluginDTO,
  InstalledPluginDTO,
  PluginScanReportDTO,
  RuleEvidenceSummaryDTO,
} from "../api/schemas";

export interface PluginsGuardViewProps {
  installed: InstalledPluginDTO[];
  catalog: CatalogPluginDTO[];
  scanReport: PluginScanReportDTO | null;
  ruleEvidence: RuleEvidenceSummaryDTO | null;
  onScanSource: (input: { localPath?: string; gitUrl?: string; commitSha?: string }) => void;
  onApproveInstall: (treeSha256: string, trustTier: "official-signed" | "reviewed-local") => void;
  onTransitionPlugin: (installId: string, action: "disable" | "reenable" | "revoke") => void;
}

const COMMIT_SHA_RE = /^[0-9a-f]{40}$/;

export const PluginsGuardView: React.FC<PluginsGuardViewProps> = ({
  installed,
  catalog,
  scanReport,
  ruleEvidence,
  onScanSource,
  onApproveInstall,
  onTransitionPlugin,
}) => {
  const [sourcePath, setSourcePath] = useState("examples/plugins/linter-python");
  const [commitSha, setCommitSha] = useState("");
  const [scanError, setScanError] = useState<string | null>(null);
  const [checkPermissions, setCheckPermissions] = useState(false);
  const [checkNoNetwork, setCheckNoNetwork] = useState(false);
  const [checkHashLocked, setCheckHashLocked] = useState(false);

  const checklistComplete = checkPermissions && checkNoNetwork && checkHashLocked;

  const handleScan = (e: React.FormEvent) => {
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
      onScanSource({ gitUrl: trimmed, commitSha: commitSha.trim() });
      return;
    }
    setScanError(null);
    onScanSource({ localPath: trimmed });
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
          <form className="row-inline" onSubmit={handleScan}>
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
            <button type="submit" className="btn btn-primary">
              <span>Run Static Scan</span>
            </button>
          </form>
          {scanError && <div className="banner-notice fail">{scanError}</div>}
        </section>

        {/* Risk Report & Author Checklist */}
        {scanReport && (
          <section className="ui-card" data-severity={scanReport.verdict === "block" ? "error" : scanReport.verdict === "warn" ? "warn" : "success"}>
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
                verdict: {scanReport.verdict} · tree_sha256: {scanReport.treeSha256.slice(0, 12)}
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
                allowed={String(scanReport.requestedPermissions.llmCalls.allowed)} (max $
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
                    I understand plugins run out-of-process with host-enforced egress &amp; redaction.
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
                    <span className="mono">{scanReport.treeSha256.slice(0, 16)}</span>.
                  </span>
                </label>
                <div>
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={!checklistComplete}
                    onClick={() =>
                      onApproveInstall(
                        scanReport.treeSha256,
                        scanReport.manifest.signature
                          ? "official-signed"
                          : "reviewed-local",
                      )
                    }
                  >
                    <span>Approve &amp; Install Plugin</span>
                  </button>
                </div>
              </div>
            ) : (
              <div className="banner-notice fail">
                Installation blocked by Static Install Guard. Resolve blocking findings before retrying.
              </div>
            )}
          </section>
        )}

        {/* Installed Plugins & Lifecycle */}
        <section className="stack-sm">
          <h3 className="type-heading">
            2. Installed Plugins &amp; Trust Tiers ({installed.length})
          </h3>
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
                      <span className="mono type-micro muted">{plg.version}</span>
                    </div>
                    <div className="mono type-micro muted">
                      {plg.extensionPoints.join(", ")} · commit {plg.commitSha.slice(0, 8)}
                    </div>
                  </td>
                  <td className="mono type-micro">{plg.trustTier}</td>
                  <td>
                    <span className="row-inline mono type-micro">
                      <span
                        className={`dot ${
                          plg.status === "approved"
                            ? "dot-pass"
                            : plg.status === "quarantined" || plg.status === "revoked"
                              ? "dot-fail"
                              : "dot-warn"
                        }`}
                      />
                      <span>{plg.status}</span>
                    </span>
                  </td>
                  <td className="mono type-micro">{plg.treeSha256.slice(0, 12)}</td>
                  <td>
                    <div className="row-inline">
                      {plg.status === "approved" ? (
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => onTransitionPlugin(plg.installId, "disable")}
                        >
                          <span>Disable</span>
                        </button>
                      ) : plg.status !== "revoked" ? (
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => onTransitionPlugin(plg.installId, "reenable")}
                        >
                          <span>Re-enable</span>
                        </button>
                      ) : null}
                      {plg.status !== "revoked" && (
                        <button
                          type="button"
                          className="btn btn-sm btn-danger"
                          onClick={() => onTransitionPlugin(plg.installId, "revoke")}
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
        </section>

        {/* Commit-Pinned Catalog */}
        <section className="stack-sm">
          <h3 className="type-heading">3. Commit-Pinned Plugin Catalog (F-41)</h3>
          <table className="hairline-table">
            <thead>
              <tr>
                <th>Catalog Entry</th>
                <th>Commit SHA (40-hex)</th>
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
                      <span className="mono type-micro muted">{cat.version}</span>
                    </div>
                    <div className="type-micro secondary">{cat.description}</div>
                  </td>
                  <td className="mono type-micro">{cat.commitSha.slice(0, 12)}</td>
                  <td className="mono type-micro">{cat.trustTier}</td>
                  <td>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() =>
                        onScanSource({
                          localPath: `catalog/${cat.id}`,
                          commitSha: cat.commitSha,
                        })
                      }
                    >
                      <span>Scan Risk</span>
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>

        {/* Host-Computed Rule Evidence Table (F-34, Q-04, ADR-002) */}
        {ruleEvidence && (
          <section className="stack-sm">
            <div className="row-between">
              <h3 className="type-heading">4. Rule Evidence Ledger (F-34)</h3>
              <span className="mono type-micro">
                {ruleEvidence.ruleId} · level: <strong>{ruleEvidence.level}</strong>
                {ruleEvidence.hasContradictions ? " · contradictions present" : ""}
              </span>
            </div>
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
                    <td className="mono type-micro">{lnk.experimentId.slice(0, 12)}</td>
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
          </section>
        )}
      </div>
    </div>
  );
};
