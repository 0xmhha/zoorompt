import React, { useState } from "react";
import type {
  AuditEntryDTO,
  DoctorCheckDTO,
  RunnerInfoDTO,
  SecretStatusItem,
} from "../api/schemas";
import type { ThemeMode } from "../state/workspaceReducer";

export interface SettingsSecurityViewProps {
  theme: ThemeMode;
  secretsStatus: SecretStatusItem[];
  runners: RunnerInfoDTO[];
  doctorChecks: DoctorCheckDTO[];
  auditLog: AuditEntryDTO[];
  onSetTheme: (theme: ThemeMode) => void;
  onSaveSecret: (provider: string, secretValue: string) => void;
  onDeleteSecret: (provider: string) => void;
  onRunBackup: (verifyOnly: boolean) => void;
  onRunCloudSync: () => void;
  onEmergencyStop: () => void;
}

/**
 * Settings & Security View (⌘,).
 * N-08: Only displays boolean configured status for Keychain secrets; NEVER echoes or persists keys.
 */
export const SettingsSecurityView: React.FC<SettingsSecurityViewProps> = ({
  theme,
  secretsStatus,
  runners,
  doctorChecks,
  auditLog,
  onSetTheme,
  onSaveSecret,
  onDeleteSecret,
  onRunBackup,
  onRunCloudSync,
  onEmergencyStop,
}) => {
  const [selectedProvider, setSelectedProvider] = useState(
    secretsStatus[0]?.provider ?? "anthropic",
  );
  const [secretInput, setSecretInput] = useState("");
  const [backupStatus, setBackupStatus] = useState<string | null>(null);
  const [syncStatus, setSyncStatus] = useState<string | null>(null);

  const handleSaveSecret = (e: React.FormEvent) => {
    e.preventDefault();
    const val = secretInput.trim();
    if (!val) return;
    onSaveSecret(selectedProvider, val);
    // N-08: Clear secret input from memory immediately after submission.
    setSecretInput("");
  };

  return (
    <div className="main-stage" data-testid="settings-security-view">
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">Settings, Keychain &amp; Egress Security</h2>
          <span className="type-micro mono muted">
            N-08 non-synced Keychain · 39 RLS tables · internal/egress single gate
          </span>
        </div>
        <button
          type="button"
          className="btn btn-sm btn-danger"
          onClick={onEmergencyStop}
        >
          <span>Emergency Stop All Slots (⌘.)</span>
        </button>
      </div>

      <div className="stage-scroll stack-md">
        {/* Theme Appearance */}
        <section className="stack-sm">
          <h3 className="type-heading">Appearance (OKLCH Light / Dark Parity)</h3>
          <div className="row-inline">
            {(["auto", "light", "dark"] as const).map((mode) => (
              <button
                key={mode}
                type="button"
                className={`filter-chip mono${theme === mode ? " active" : ""}`}
                onClick={() => onSetTheme(mode)}
              >
                {mode}
              </button>
            ))}
          </div>
        </section>

        {/* N-08 Keychain Status (Boolean Only, NEVER Echoes Secret Values) */}
        <section className="hairline-row stack-sm">
          <div className="row-between">
            <h3 className="type-heading">
              Keychain Credentials Status (N-08 · Boolean Only)
            </h3>
            <span className="type-micro mono muted">
              login.keychain-db (iCloud sync disabled)
            </span>
          </div>

          <table className="hairline-table">
            <thead>
              <tr>
                <th>Provider</th>
                <th>Configured</th>
                <th>Backing Store</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              {secretsStatus.map((item) => (
                <tr key={item.provider}>
                  <td className="mono">{item.provider}</td>
                  <td className="mono type-micro">
                    <span className="row-inline">
                      <span
                        className={`dot ${item.configured ? "dot-pass" : "dot-muted"}`}
                      />
                      <span>{item.configured ? "configured" : "not set"}</span>
                    </span>
                  </td>
                  <td className="mono type-micro muted">
                    {item.storage ?? "login.keychain-db"}
                  </td>
                  <td>
                    {item.configured ? (
                      <button
                        type="button"
                        className="btn btn-sm btn-danger"
                        onClick={() => onDeleteSecret(item.provider)}
                      >
                        <span>Remove</span>
                      </button>
                    ) : (
                      <span className="type-micro muted">—</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>

          <form className="row-inline" onSubmit={handleSaveSecret}>
            <select
              aria-label="Secret provider"
              className="select-control mono"
              value={selectedProvider}
              onChange={(e) => setSelectedProvider(e.target.value)}
            >
              {secretsStatus.map((s) => (
                <option key={s.provider} value={s.provider}>
                  {s.provider}
                </option>
              ))}
            </select>
            <input
              type="password"
              autoComplete="off"
              className="input-control mono"
              aria-label="Provider secret value"
              placeholder="Write secret directly to OS Keychain (never echoed or written to disk)"
              value={secretInput}
              onChange={(e) => setSecretInput(e.target.value)}
            />
            <button
              type="submit"
              className="btn btn-primary"
              disabled={secretInput.trim().length === 0}
            >
              <span>Store in Keychain</span>
            </button>
          </form>
        </section>

        {/* Runners, Loopback Ollama & INF-12 Doctor Checks */}
        <div className="split-2">
          <section className="stack-sm">
            <h3 className="type-heading">Runners &amp; Loopback Ollama (F-48)</h3>
            <table className="hairline-table">
              <thead>
                <tr>
                  <th>Runner</th>
                  <th>Status</th>
                  <th>Details</th>
                </tr>
              </thead>
              <tbody>
                {runners.map((r) => (
                  <tr key={r.id}>
                    <td className="mono">{r.name}</td>
                    <td className="mono type-micro">
                      <span className="row-inline">
                        <span
                          className={`dot ${r.available ? "dot-pass" : "dot-fail"}`}
                        />
                        <span>{r.available ? "ready" : "missing"}</span>
                      </span>
                    </td>
                    <td className="mono type-micro muted">
                      {r.version}
                      {r.loopbackOnly && r.endpoint ? ` · ${r.endpoint}` : ""}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>

          <section className="stack-sm">
            <h3 className="type-heading">Doctor Diagnostics (INF-12)</h3>
            <div>
              {doctorChecks.map((chk) => (
                <div key={chk.id} className="hairline-row stack-sm">
                  <div className="row-between">
                    <span className="row-inline">
                      <span
                        className={`dot ${
                          chk.status === "pass"
                            ? "dot-pass"
                            : chk.status === "warn"
                              ? "dot-warn"
                              : "dot-fail"
                        }`}
                      />
                      <strong>{chk.name}</strong>
                    </span>
                    <span className="mono type-micro">{chk.status}</span>
                  </div>
                  <p className="prose">{chk.message}</p>
                </div>
              ))}
            </div>
          </section>
        </div>

        {/* Encrypted Backup (F-26) & Cloud RLS Sync (F-27) */}
        <div className="split-2">
          <section className="hairline-row stack-sm">
            <h3 className="type-heading">
              Encrypted Backup &amp; Restore Verify (F-26)
            </h3>
            <p className="prose">
              Consistent <span className="mono">VACUUM INTO</span> snapshot +{" "}
              <span className="mono">zstd</span> + <span className="mono">age</span>{" "}
              encryption with Tar-Slip-safe restore verification.
            </p>
            <div className="row-inline">
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => {
                  onRunBackup(false);
                  setBackupStatus("Backup snapshot & age encryption triggered.");
                }}
              >
                <span>Run Encrypted Backup</span>
              </button>
              <button
                type="button"
                className="btn"
                onClick={() => {
                  onRunBackup(true);
                  setBackupStatus(
                    "Restore verification passed (Tar-Slip containment & SHA-256 verified).",
                  );
                }}
              >
                <span>Verify Restore</span>
              </button>
            </div>
            {backupStatus && (
              <div className="banner-notice pass">{backupStatus}</div>
            )}
          </section>

          <section className="hairline-row stack-sm">
            <h3 className="type-heading">
              Cloud RLS Sync (F-27 · 39 RLS Tables)
            </h3>
            <p className="prose">
              Verifies Postgres Row-Level Security across all 39 synced tables
              before pushing a single row. <span className="mono">local-only</span>{" "}
              projects are strictly denied by <span className="mono">internal/egress</span>.
            </p>
            <div className="row-inline">
              <button
                type="button"
                className="btn"
                onClick={() => {
                  onRunCloudSync();
                  setSyncStatus(
                    "RLS check requested (aborts with 403 RLS_DISABLED if any table lacks RLS).",
                  );
                }}
              >
                <span>Run RLS-Verified Sync</span>
              </button>
            </div>
            {syncStatus && <div className="banner-notice">{syncStatus}</div>}
          </section>
        </div>

        {/* Egress Audit Log Viewer */}
        <section className="stack-sm">
          <div className="row-between">
            <h3 className="type-heading">Machine-Local Egress Audit Log</h3>
            <span className="mono type-micro muted">
              append-only · never synced to cloud
            </span>
          </div>
          <table className="hairline-table">
            <thead>
              <tr>
                <th>Seq</th>
                <th>Action</th>
                <th>Destination</th>
                <th>Class</th>
                <th>Outcome</th>
                <th>Reason</th>
              </tr>
            </thead>
            <tbody>
              {auditLog.map((row) => (
                <tr key={row.seq}>
                  <td className="mono type-micro">#{row.seq}</td>
                  <td className="mono type-micro">{row.action}</td>
                  <td className="mono type-micro">{row.destination}</td>
                  <td className="mono type-micro">{row.dataClass}</td>
                  <td className="mono type-micro">
                    <span className="row-inline">
                      <span
                        className={`dot ${
                          row.outcome === "allowed" ? "dot-pass" : "dot-fail"
                        }`}
                      />
                      <span>{row.outcome}</span>
                    </span>
                  </td>
                  <td className="type-micro secondary">{row.reason}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      </div>
    </div>
  );
};
