import React, { useEffect, useState } from "react";
import type {
  AuditEntryDTO,
  BackupConfigDTO,
  BackupRunResponseDTO,
  DoctorCheckDTO,
  EnvironmentDTO,
  RestoreResultDTO,
  RunnerInfoDTO,
  SecretStatusItem,
  SyncConfigDTO,
  SyncReportDTO,
  VerifyReportDTO,
} from "../api/schemas";
import type { ThemeMode } from "../state/workspaceReducer";

export interface AuditFilterInput {
  action?: string;
  destination?: string;
  outcome?: string;
}

export interface SettingsSecurityViewProps {
  theme: ThemeMode;
  secretsStatus: SecretStatusItem[];
  runners: RunnerInfoDTO[];
  environments?: EnvironmentDTO[];
  doctorChecks: DoctorCheckDTO[];
  auditLog: AuditEntryDTO[];
  backupConfig: BackupConfigDTO | null;
  syncConfig: SyncConfigDTO | null;
  onSetTheme: (theme: ThemeMode) => void;
  onSaveSecret: (provider: string, secretValue: string) => Promise<void>;
  onDeleteSecret: (provider: string) => Promise<void>;
  onRefreshDoctor: () => Promise<void>;
  onSaveBackupConfig: (cfg: BackupConfigDTO) => Promise<BackupConfigDTO | null>;
  onRunBackup: (input: {
    targetPath?: string;
    useDrive?: boolean;
    driveFolderId?: string;
    confirmedRemoteAndRecovery?: boolean;
  }) => Promise<BackupRunResponseDTO | null>;
  onVerifyBackup: (archivePath: string) => Promise<VerifyReportDTO | null>;
  onImportRecoveryCode: (
    recoveryCode: string,
  ) => Promise<{ recipientPublicKey: string } | null>;
  onRestoreBackup: (input: {
    archivePath: string;
    targetDataDir: string;
    overwrite: boolean;
    recoveryCode?: string;
    importIdentity?: boolean;
  }) => Promise<RestoreResultDTO | null>;
  onSaveSyncConfig: (cfg: SyncConfigDTO) => Promise<SyncConfigDTO | null>;
  onRunCloudSync: (input: {
    pushOnly?: boolean;
    pullOnly?: boolean;
    s3Endpoint?: string;
    s3Bucket?: string;
    s3Region?: string;
  }) => Promise<SyncReportDTO | null>;
  onRefreshAudit: (filter: AuditFilterInput) => Promise<void>;
  onEmergencyStop: () => void;
}

const DEFAULT_SECRET_PROVIDERS = [
  "anthropic_api_key",
  "openai_api_key",
  "github_token",
  "google_drive_token",
  "cloud_postgres_url",
  "cloud_s3_access_key",
  "cloud_s3_secret_key",
];

/**
 * Settings & Security View (⌘,).
 * N-08: Only displays boolean configured status for Keychain secrets; NEVER echoes or persists keys.
 */
export const SettingsSecurityView: React.FC<SettingsSecurityViewProps> = ({
  theme,
  secretsStatus,
  runners,
  environments = [],
  doctorChecks,
  auditLog,
  backupConfig,
  syncConfig,
  onSetTheme,
  onSaveSecret,
  onDeleteSecret,
  onRefreshDoctor,
  onSaveBackupConfig,
  onRunBackup,
  onVerifyBackup,
  onImportRecoveryCode,
  onRestoreBackup,
  onSaveSyncConfig,
  onRunCloudSync,
  onRefreshAudit,
  onEmergencyStop,
}) => {
  const providerList =
    secretsStatus.length > 0
      ? secretsStatus.map((s) => s.provider)
      : DEFAULT_SECRET_PROVIDERS;

  const [selectedProvider, setSelectedProvider] = useState(
    providerList[0] ?? "anthropic_api_key",
  );
  const [secretInput, setSecretInput] = useState("");
  const [secretBusy, setSecretBusy] = useState(false);

  const [doctorBusy, setDoctorBusy] = useState(false);

  // Backup config & operations state (F-26)
  const [backupTargetPath, setBackupTargetPath] = useState(
    backupConfig?.targetPath ?? "",
  );
  const [backupUseDrive, setBackupUseDrive] = useState(
    backupConfig?.useDrive ?? false,
  );
  const [backupDriveFolderId, setBackupDriveFolderId] = useState(
    backupConfig?.driveFolderId ?? "",
  );
  const [backupInterval, setBackupInterval] = useState(
    String(backupConfig?.intervalMinutes ?? 0),
  );
  const [confirmRemoteBackup, setConfirmRemoteBackup] = useState(false);
  const [backupBusy, setBackupBusy] = useState(false);
  const [lastBackupRun, setLastBackupRun] =
    useState<BackupRunResponseDTO | null>(null);
  const [recoveryCodeOnce, setRecoveryCodeOnce] = useState<string | null>(null);

  // Verify & Restore state (F-26)
  const [verifyArchivePath, setVerifyArchivePath] = useState("");
  const [verifyReport, setVerifyReport] = useState<VerifyReportDTO | null>(null);
  const [verifyBusy, setVerifyBusy] = useState(false);

  const [importCodeInput, setImportCodeInput] = useState("");
  const [importedRecipient, setImportedRecipient] = useState<string | null>(null);

  const [restoreArchivePath, setRestoreArchivePath] = useState("");
  const [restoreTargetDir, setRestoreTargetDir] = useState("");
  const [restoreOverwrite, setRestoreOverwrite] = useState(false);
  const [restoreRecoveryCode, setRestoreRecoveryCode] = useState("");
  const [restoreResult, setRestoreResult] = useState<RestoreResultDTO | null>(
    null,
  );
  const [restoreBusy, setRestoreBusy] = useState(false);

  // Cloud Sync state (F-27)
  const [s3Endpoint, setS3Endpoint] = useState(syncConfig?.s3Endpoint ?? "");
  const [s3Bucket, setS3Bucket] = useState(syncConfig?.s3Bucket ?? "");
  const [s3Region, setS3Region] = useState(syncConfig?.s3Region ?? "");
  const [syncDirection, setSyncDirection] = useState<"both" | "push" | "pull">(
    "both",
  );
  const [syncBusy, setSyncBusy] = useState(false);
  const [syncReport, setSyncReport] = useState<SyncReportDTO | null>(null);

  // Audit Log filter state
  const [auditAction, setAuditAction] = useState("");
  const [auditDestination, setAuditDestination] = useState("");
  const [auditOutcome, setAuditOutcome] = useState("");
  const [auditBusy, setAuditBusy] = useState(false);

  useEffect(() => {
    if (backupConfig) {
      setBackupTargetPath(backupConfig.targetPath);
      setBackupUseDrive(backupConfig.useDrive);
      setBackupDriveFolderId(backupConfig.driveFolderId ?? "");
      setBackupInterval(String(backupConfig.intervalMinutes));
    }
  }, [backupConfig]);

  useEffect(() => {
    if (syncConfig) {
      setS3Endpoint(syncConfig.s3Endpoint);
      setS3Bucket(syncConfig.s3Bucket);
      setS3Region(syncConfig.s3Region ?? "");
    }
  }, [syncConfig]);

  useEffect(() => {
    if (
      providerList.length > 0 &&
      !providerList.includes(selectedProvider)
    ) {
      setSelectedProvider(providerList[0]);
    }
  }, [providerList, selectedProvider]);

  const handleSaveSecretSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const val = secretInput.trim();
    if (!val) return;
    setSecretBusy(true);
    // N-08: Clear secret input from React state immediately before/on submission.
    setSecretInput("");
    try {
      await onSaveSecret(selectedProvider, val);
    } finally {
      setSecretBusy(false);
    }
  };

  const handleRunBackupClick = async () => {
    setBackupBusy(true);
    try {
      const res = await onRunBackup({
        targetPath: backupTargetPath.trim() || undefined,
        useDrive: backupUseDrive,
        driveFolderId: backupDriveFolderId.trim() || undefined,
        confirmedRemoteAndRecovery: confirmRemoteBackup,
      });
      if (res) {
        setLastBackupRun(res);
        if (res.summary.archivePath) {
          setVerifyArchivePath(res.summary.archivePath);
          setRestoreArchivePath(res.summary.archivePath);
        }
        if (res.summary.createdNewKey && res.recoveryCodeOnce) {
          setRecoveryCodeOnce(res.recoveryCodeOnce);
        }
      }
    } finally {
      setBackupBusy(false);
    }
  };

  const handleVerifyClick = async () => {
    const path = verifyArchivePath.trim();
    if (!path) return;
    setVerifyBusy(true);
    try {
      const report = await onVerifyBackup(path);
      if (report) setVerifyReport(report);
    } finally {
      setVerifyBusy(false);
    }
  };

  const handleImportRecoverySubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const code = importCodeInput.trim();
    if (!code) return;
    setImportCodeInput("");
    const res = await onImportRecoveryCode(code);
    if (res) {
      setImportedRecipient(res.recipientPublicKey);
    }
  };

  const handleRestoreSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!restoreArchivePath.trim() || !restoreTargetDir.trim()) return;
    const code = restoreRecoveryCode.trim();
    setRestoreRecoveryCode("");
    setRestoreBusy(true);
    try {
      const res = await onRestoreBackup({
        archivePath: restoreArchivePath.trim(),
        targetDataDir: restoreTargetDir.trim(),
        overwrite: restoreOverwrite,
        recoveryCode: code || undefined,
        importIdentity: Boolean(code),
      });
      if (res) setRestoreResult(res);
    } finally {
      setRestoreBusy(false);
    }
  };

  const handleRunSyncClick = async () => {
    setSyncBusy(true);
    try {
      const rep = await onRunCloudSync({
        pushOnly: syncDirection === "push",
        pullOnly: syncDirection === "pull",
        s3Endpoint: s3Endpoint.trim() || undefined,
        s3Bucket: s3Bucket.trim() || undefined,
        s3Region: s3Region.trim() || undefined,
      });
      if (rep) setSyncReport(rep);
    } finally {
      setSyncBusy(false);
    }
  };

  const handleRefreshAuditSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    setAuditBusy(true);
    try {
      await onRefreshAudit({
        action: auditAction.trim() || undefined,
        destination: auditDestination.trim() || undefined,
        outcome: auditOutcome.trim() || undefined,
      });
    } finally {
      setAuditBusy(false);
    }
  };

  const doctorPassCount = doctorChecks.filter((c) => c.status === "pass").length;

  return (
    <div className="main-stage" data-testid="settings-security-view">
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">
            Settings, Keychain &amp; Egress Security
          </h2>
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

      {/* One-Time Age Recovery Code Disclosure Modal/Banner (F-26, D-10b, N-08) */}
      {recoveryCodeOnce && (
        <div
          className="modal-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="One-time backup recovery code"
          data-testid="recovery-code-once-modal"
        >
          <div className="modal-panel-sm">
            <div className="stage-header">
              <h2 className="type-heading">
                Save Your One-Time Backup Recovery Code (D-10b)
              </h2>
            </div>
            <div className="modal-body">
              <div className="banner-notice warn">
                A new <span className="mono">age</span> encryption identity was
                created in your local Keychain. This recovery code is shown{" "}
                <strong>ONCE ONLY</strong> and is never logged or persisted to disk.
                Store it offline in a password manager before dismissing.
              </div>
              <pre className="code-block">{recoveryCodeOnce}</pre>
            </div>
            <div className="modal-footer">
              <button
                type="button"
                className="btn"
                onClick={() => {
                  void navigator.clipboard?.writeText(recoveryCodeOnce);
                }}
              >
                <span>Copy Code</span>
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => setRecoveryCodeOnce(null)}
              >
                <span>I Stored It Safely — Dismiss</span>
              </button>
            </div>
          </div>
        </div>
      )}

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
                        className={`dot ${
                          item.configured ? "dot-pass" : "dot-muted"
                        }`}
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
                        disabled={secretBusy}
                        onClick={() => {
                          setSecretBusy(true);
                          void onDeleteSecret(item.provider).finally(() =>
                            setSecretBusy(false),
                          );
                        }}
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

          <form
            className="row-inline"
            onSubmit={(e) => void handleSaveSecretSubmit(e)}
          >
            <select
              aria-label="Secret provider"
              className="select-control mono"
              value={selectedProvider}
              onChange={(e) => setSelectedProvider(e.target.value)}
            >
              {providerList.map((p) => (
                <option key={p} value={p}>
                  {p}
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
              disabled={secretBusy || secretInput.trim().length === 0}
            >
              <span>{secretBusy ? "Saving..." : "Store in Keychain"}</span>
            </button>
          </form>
        </section>

        {/* Runners, Loopback Ollama & First-Run Doctor Checklist (INF-12) */}
        <div className="split-2">
          <section className="stack-sm">
            <h3 className="type-heading">Runners &amp; Loopback Ollama (F-48)</h3>
            {runners.length === 0 ? (
              <p className="prose muted">No runner capabilities reported.</p>
            ) : (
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
                            className={`dot ${
                              r.available ? "dot-pass" : "dot-fail"
                            }`}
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
            )}
            {environments.length > 0 && (
              <div className="hairline-row stack-sm">
                <h4 className="type-heading">
                  Pinned Environment Fingerprints ({environments.length} · F-08)
                </h4>
                <table className="hairline-table">
                  <thead>
                    <tr>
                      <th>ID</th>
                      <th>Runner / Mode</th>
                      <th>Model / Effort</th>
                      <th>Auth</th>
                    </tr>
                  </thead>
                  <tbody>
                    {environments.slice(0, 8).map((env) => (
                      <tr key={env.id}>
                        <td className="mono type-micro">{env.id.slice(0, 10)}</td>
                        <td className="mono type-micro">
                          {env.runner} ({env.mode})
                        </td>
                        <td className="mono type-micro">
                          {env.model} · {env.effort || "default"}
                        </td>
                        <td className="mono type-micro muted">{env.authMode}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>

          <section className="stack-sm">
            <div className="row-between">
              <h3 className="type-heading">
                First-Run Doctor Checklist ({doctorPassCount}/{doctorChecks.length}{" "}
                pass · INF-12)
              </h3>
              <button
                type="button"
                className="btn btn-sm"
                disabled={doctorBusy}
                onClick={() => {
                  setDoctorBusy(true);
                  void onRefreshDoctor().finally(() => setDoctorBusy(false));
                }}
              >
                <span>{doctorBusy ? "Checking..." : "Refresh Doctor"}</span>
              </button>
            </div>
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
                  {chk.remediation && (
                    <div className="banner-notice warn">
                      <strong>Remediation:</strong> {chk.remediation}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </section>
        </div>

        {/* Encrypted Backup & Restore (F-26) + Cloud RLS Sync (F-27) */}
        <div className="split-2">
          <section className="hairline-row stack-sm">
            <h3 className="type-heading">
              Encrypted Backup &amp; Restore (F-26)
            </h3>
            <p className="prose">
              Consistent <span className="mono">VACUUM INTO</span> snapshot +{" "}
              <span className="mono">zstd</span> + <span className="mono">age</span>{" "}
              encryption with Tar-Slip-safe restore verification.
            </p>

            {/* Backup Config (GET/PUT /api/backup/config) */}
            <div className="ui-card stack-sm">
              <span className="type-micro muted">Backup Target &amp; Schedule Config</span>
              <input
                type="text"
                className="input-control mono"
                aria-label="Backup target path"
                placeholder="Target dir (optional; defaults to dataDir/backups)"
                value={backupTargetPath}
                onChange={(e) => setBackupTargetPath(e.target.value)}
              />
              <div className="row-inline">
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={backupUseDrive}
                    onChange={(e) => setBackupUseDrive(e.target.checked)}
                  />
                  <span>Upload ciphertext to Google Drive</span>
                </label>
                <label className="type-micro mono">
                  Interval (min):{" "}
                  <input
                    type="number"
                    min={0}
                    className="select-control select-compact mono"
                    value={backupInterval}
                    onChange={(e) => setBackupInterval(e.target.value)}
                  />
                </label>
              </div>
              {backupUseDrive && (
                <input
                  type="text"
                  className="input-control mono"
                  placeholder="Drive Folder ID (optional)"
                  value={backupDriveFolderId}
                  onChange={(e) => setBackupDriveFolderId(e.target.value)}
                />
              )}
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() =>
                    void onSaveBackupConfig({
                      targetPath: backupTargetPath.trim(),
                      useDrive: backupUseDrive,
                      driveFolderId: backupDriveFolderId.trim() || undefined,
                      intervalMinutes: Number.parseInt(backupInterval, 10) || 0,
                      remoteActive: backupUseDrive,
                    })
                  }
                >
                  <span>Save Backup Config</span>
                </button>
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={confirmRemoteBackup}
                    onChange={(e) => setConfirmRemoteBackup(e.target.checked)}
                  />
                  <span>Confirm remote target &amp; recovery code (D-10b)</span>
                </label>
              </div>
              <div>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={backupBusy}
                  onClick={() => void handleRunBackupClick()}
                >
                  <span>
                    {backupBusy ? "Running Backup..." : "Run Encrypted Backup"}
                  </span>
                </button>
              </div>
            </div>

            {lastBackupRun && (
              <div className="banner-notice pass">
                Backup <span className="mono">{lastBackupRun.summary.backupId.slice(0, 10)}</span>{" "}
                completed ({lastBackupRun.summary.archiveSizeBytes.toLocaleString()} B) →{" "}
                <span className="mono">{lastBackupRun.summary.archivePath}</span>
              </div>
            )}

            {/* Verify Backup (POST /api/backup/verify with real archivePath) */}
            <div className="ui-card stack-sm">
              <span className="type-micro muted">Verify Restore Archive (Tar-Slip &amp; SHA-256)</span>
              <div className="row-inline">
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="Backup archive path to verify"
                  placeholder="/path/to/zoorompt-backup.tar.zst.age"
                  value={verifyArchivePath}
                  onChange={(e) => setVerifyArchivePath(e.target.value)}
                />
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={!verifyArchivePath.trim() || verifyBusy}
                  onClick={() => void handleVerifyClick()}
                >
                  <span>{verifyBusy ? "Verifying..." : "Verify Restore"}</span>
                </button>
              </div>
              {verifyReport && (
                <div className="banner-notice pass">
                  Verified: {verifyReport.blobsVerified} blobs · SQLite integrity{" "}
                  {verifyReport.integrityCheckOk ? "OK" : "FAILED"} ·{" "}
                  {verifyReport.totalBytesRead.toLocaleString()} bytes read.
                </div>
              )}
            </div>

            {/* Import Recovery Code (POST /api/backup/import-recovery-code) */}
            <form
              className="ui-card stack-sm"
              onSubmit={(e) => void handleImportRecoverySubmit(e)}
            >
              <span className="type-micro muted">
                Import Age Recovery Code into Keychain
              </span>
              <div className="row-inline">
                <input
                  type="password"
                  autoComplete="off"
                  className="input-control mono"
                  aria-label="Age recovery code"
                  placeholder="AGE-SECRET-KEY-1..."
                  value={importCodeInput}
                  onChange={(e) => setImportCodeInput(e.target.value)}
                />
                <button
                  type="submit"
                  className="btn btn-sm"
                  disabled={!importCodeInput.trim()}
                >
                  <span>Import Code</span>
                </button>
              </div>
              {importedRecipient && (
                <div className="banner-notice pass mono type-micro">
                  Imported key · recipient: {importedRecipient}
                </div>
              )}
            </form>

            {/* Restore Backup to Dir (POST /api/backup/restore) */}
            <form
              className="ui-card stack-sm"
              onSubmit={(e) => void handleRestoreSubmit(e)}
            >
              <span className="type-micro muted">
                Restore Encrypted Backup to Local Directory (N-07 / N-12)
              </span>
              <input
                type="text"
                className="input-control mono"
                placeholder="Archive path (.tar.zst.age)"
                value={restoreArchivePath}
                onChange={(e) => setRestoreArchivePath(e.target.value)}
              />
              <input
                type="text"
                className="input-control mono"
                placeholder="Target data directory (must be outside git)"
                value={restoreTargetDir}
                onChange={(e) => setRestoreTargetDir(e.target.value)}
              />
              <input
                type="password"
                autoComplete="off"
                className="input-control mono"
                placeholder="Optional recovery code (uses Keychain if blank)"
                value={restoreRecoveryCode}
                onChange={(e) => setRestoreRecoveryCode(e.target.value)}
              />
              <div className="row-between">
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={restoreOverwrite}
                    onChange={(e) => setRestoreOverwrite(e.target.checked)}
                  />
                  <span>Allow overwrite non-empty target dir</span>
                </label>
                <button
                  type="submit"
                  className="btn btn-sm"
                  disabled={
                    restoreBusy ||
                    !restoreArchivePath.trim() ||
                    !restoreTargetDir.trim()
                  }
                >
                  <span>
                    {restoreBusy ? "Restoring..." : "Restore Backup"}
                  </span>
                </button>
              </div>
              {restoreResult && (
                <div className="banner-notice pass">
                  Restored to <span className="mono">{restoreResult.targetDataDir}</span>{" "}
                  ({restoreResult.blobsRestored} blobs, integrity{" "}
                  {restoreResult.integrityCheckOk ? "OK" : "FAILED"}).
                </div>
              )}
            </form>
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

            {/* Non-secret S3 config backed by GET/PUT /api/sync/config */}
            <div className="ui-card stack-sm">
              <span className="type-micro muted">
                S3 Object Store Configuration (Non-Secret; Keys Live in Keychain)
              </span>
              <input
                type="text"
                className="input-control mono"
                aria-label="S3 HTTPS endpoint"
                placeholder="https://s3.us-east-1.amazonaws.com (HTTPS required)"
                value={s3Endpoint}
                onChange={(e) => setS3Endpoint(e.target.value)}
              />
              <div className="row-inline">
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="S3 bucket name"
                  placeholder="S3 bucket"
                  value={s3Bucket}
                  onChange={(e) => setS3Bucket(e.target.value)}
                />
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="S3 region"
                  placeholder="region (e.g. us-east-1)"
                  value={s3Region}
                  onChange={(e) => setS3Region(e.target.value)}
                />
              </div>
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={!s3Endpoint.trim() || !s3Bucket.trim()}
                  onClick={() =>
                    void onSaveSyncConfig({
                      s3Endpoint: s3Endpoint.trim(),
                      s3Bucket: s3Bucket.trim(),
                      s3Region: s3Region.trim() || undefined,
                    })
                  }
                >
                  <span>Save Sync Config</span>
                </button>
                <select
                  aria-label="Sync direction"
                  className="select-control select-compact mono"
                  value={syncDirection}
                  onChange={(e) =>
                    setSyncDirection(
                      e.target.value as "both" | "push" | "pull",
                    )
                  }
                >
                  <option value="both">Push &amp; Pull</option>
                  <option value="push">Push Only</option>
                  <option value="pull">Pull Only</option>
                </select>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={syncBusy}
                  onClick={() => void handleRunSyncClick()}
                >
                  <span>
                    {syncBusy ? "Syncing..." : "Run RLS-Verified Sync"}
                  </span>
                </button>
              </div>
            </div>

            {syncReport && (
              <div className="ui-card stack-sm" data-severity="success">
                <div className="row-between">
                  <strong className="type-heading">
                    Sync Completed · RLS{" "}
                    {syncReport.rlsVerified ? "VERIFIED" : "UNVERIFIED"}
                  </strong>
                  <span className="mono type-micro">
                    {syncReport.tablesChecked} tables checked
                  </span>
                </div>
                <div className="kv-grid">
                  <span className="kv-key">pushed</span>
                  <span className="kv-val mono">
                    {syncReport.rowsPushed} rows / {syncReport.blobsPushed} blobs
                    ({syncReport.redactedRowsPushed} redacted)
                  </span>
                  <span className="kv-key">pulled</span>
                  <span className="kv-val mono">
                    {syncReport.rowsPulled} rows / {syncReport.blobsPulled} blobs
                  </span>
                  <span className="kv-key">skipped</span>
                  <span className="kv-val mono">
                    {syncReport.skippedLocalOnly} local-only ·{" "}
                    {syncReport.skippedRedactedPull} redacted pull
                  </span>
                </div>
              </div>
            )}
          </section>
        </div>

        {/* Egress Audit Log Viewer with Live Filters */}
        <section className="stack-sm">
          <div className="row-between">
            <h3 className="type-heading">
              Machine-Local Egress Audit Log ({auditLog.length})
            </h3>
            <span className="mono type-micro muted">
              append-only · never synced to cloud
            </span>
          </div>

          <form
            className="row-inline"
            onSubmit={(e) => void handleRefreshAuditSubmit(e)}
          >
            <input
              type="text"
              className="input-control select-compact mono"
              placeholder="Filter action (e.g. egress.run)"
              value={auditAction}
              onChange={(e) => setAuditAction(e.target.value)}
            />
            <input
              type="text"
              className="input-control select-compact mono"
              placeholder="Filter destination"
              value={auditDestination}
              onChange={(e) => setAuditDestination(e.target.value)}
            />
            <select
              aria-label="Filter audit outcome"
              className="select-control select-compact mono"
              value={auditOutcome}
              onChange={(e) => setAuditOutcome(e.target.value)}
            >
              <option value="">outcome: all</option>
              <option value="allow">allow</option>
              <option value="deny">deny</option>
            </select>
            <button
              type="submit"
              className="btn btn-sm"
              disabled={auditBusy}
            >
              <span>{auditBusy ? "Loading..." : "Refresh Audit"}</span>
            </button>
          </form>

          {auditLog.length === 0 ? (
            <p className="prose muted">No audit records match the current filter.</p>
          ) : (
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
                {auditLog.map((row) => {
                  const allowed = row.outcome.toLowerCase().startsWith("allow");
                  return (
                    <tr key={row.seq}>
                      <td className="mono type-micro">#{row.seq}</td>
                      <td className="mono type-micro">{row.action}</td>
                      <td className="mono type-micro">{row.destination}</td>
                      <td className="mono type-micro">{row.dataClass}</td>
                      <td className="mono type-micro">
                        <span className="row-inline">
                          <span
                            className={`dot ${
                              allowed ? "dot-pass" : "dot-fail"
                            }`}
                          />
                          <span>{row.outcome}</span>
                        </span>
                      </td>
                      <td className="type-micro secondary">{row.reason}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
        </section>
      </div>
    </div>
  );
};
