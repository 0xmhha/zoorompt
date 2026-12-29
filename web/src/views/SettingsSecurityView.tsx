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
  ThemePackDTO,
  VerifyReportDTO,
} from "../api/schemas";
import {
  IconCoffee,
  IconFeedback,
  IconPalette,
  IconSettings,
  ThemeSwatches,
} from "../components/Icons";
import type { ThemeMode } from "../state/workspaceReducer";
import { BUILTIN_FALLBACK_THEME, DEFAULT_THEME_ID } from "../utils/themeEngine";

export type SettingsTab = "appearance" | "security" | "backup" | "support";

export interface AuditFilterInput {
  action?: string;
  destination?: string;
  outcome?: string;
}

export interface SettingsSecurityViewProps {
  theme: ThemeMode;
  themes?: ThemePackDTO[];
  activeThemeId?: string;
  themeWarnings?: string[];
  initialTab?: SettingsTab;
  secretsStatus: SecretStatusItem[];
  runners: RunnerInfoDTO[];
  environments?: EnvironmentDTO[];
  doctorChecks: DoctorCheckDTO[];
  auditLog: AuditEntryDTO[];
  backupConfig: BackupConfigDTO | null;
  syncConfig: SyncConfigDTO | null;
  onSetTheme: (theme: ThemeMode) => void;
  onSelectTheme?: (themeId: string) => void;
  onOpenThemePlugins?: () => void;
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
  onEmergencyStop?: () => void;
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

const OPTIN_FEEDBACK_STORAGE_KEY = "zoorompt_optin_feedback_pref";

const SETTINGS_TABS: ReadonlyArray<{ id: SettingsTab; label: string }> = [
  { id: "appearance", label: "외관 & 테마 (Appearance)" },
  { id: "security", label: "보안 & 키체인 (Security & Keys)" },
  { id: "backup", label: "백업 · 드라이브 · 동기화 (Backup & Sync)" },
  { id: "support", label: "진단 · 피드백 · 후원 (Doctor, Feedback & Support)" },
];

const COLOR_SCHEME_OPTIONS: ReadonlyArray<{ mode: ThemeMode; label: string }> = [
  { mode: "auto", label: "Auto (OS)" },
  { mode: "light", label: "Light" },
  { mode: "dark", label: "Dark" },
];

function readOptInFeedbackPreference(): boolean {
  try {
    if (typeof localStorage === "undefined") return false;
    return localStorage.getItem(OPTIN_FEEDBACK_STORAGE_KEY) === "true";
  } catch {
    return false;
  }
}

/**
 * Settings & Security View (⌘,).
 * 4-Tab Hub: Appearance, Security & Keys, Backup & Sync, Doctor/Feedback/Support.
 * N-08: Only displays boolean configured status for Keychain secrets; NEVER echoes or persists keys.
 * N-10: Zero inline style attributes; CSP-safe SVG swatches only.
 */
export const SettingsSecurityView: React.FC<SettingsSecurityViewProps> = ({
  theme,
  themes,
  activeThemeId = DEFAULT_THEME_ID,
  themeWarnings = [],
  initialTab = "appearance",
  secretsStatus,
  runners,
  environments = [],
  doctorChecks,
  auditLog,
  backupConfig,
  syncConfig,
  onSetTheme,
  onSelectTheme,
  onOpenThemePlugins,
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
}) => {
  const [activeTab, setActiveTab] = useState<SettingsTab>(initialTab);

  useEffect(() => {
    setActiveTab(initialTab);
  }, [initialTab]);

  // Opt-In Feedback & Benchmark Contribution preference — strictly default OFF (false), local-only pref
  const [optInFeedbackPref, setOptInFeedbackPref] = useState<boolean>(() =>
    readOptInFeedbackPreference(),
  );

  const handleToggleOptInFeedback = (checked: boolean) => {
    setOptInFeedbackPref(checked);
    try {
      if (typeof localStorage !== "undefined") {
        localStorage.setItem(
          OPTIN_FEEDBACK_STORAGE_KEY,
          checked ? "true" : "false",
        );
      }
    } catch {
      // Ignore restricted storage environments.
    }
  };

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

  // Backup config & operations state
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

  // Verify & Restore state
  const [verifyArchivePath, setVerifyArchivePath] = useState("");
  const [verifyReport, setVerifyReport] = useState<VerifyReportDTO | null>(null);
  const [verifyBusy, setVerifyBusy] = useState(false);

  const [importCodeInput, setImportCodeInput] = useState("");
  const [importedRecipient, setImportedRecipient] = useState<string | null>(
    null,
  );

  const [restoreArchivePath, setRestoreArchivePath] = useState("");
  const [restoreTargetDir, setRestoreTargetDir] = useState("");
  const [restoreOverwrite, setRestoreOverwrite] = useState(false);
  const [restoreRecoveryCode, setRestoreRecoveryCode] = useState("");
  const [restoreResult, setRestoreResult] = useState<RestoreResultDTO | null>(
    null,
  );
  const [restoreBusy, setRestoreBusy] = useState(false);

  // Cloud Sync state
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
    if (providerList.length > 0 && !providerList.includes(selectedProvider)) {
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

  const displayThemes =
    themes && themes.length > 0 ? themes : [BUILTIN_FALLBACK_THEME];
  const doctorPassCount = doctorChecks.filter(
    (c) => c.status === "pass",
  ).length;

  return (
    <div className="main-stage" data-testid="settings-security-view">
      {/* Header */}
      <div className="stage-header">
        <div className="stage-header-group">
          <span className="zone-header-badge" data-zone="settings">
            <IconSettings size={14} />
          </span>
          <h2 className="type-heading">Settings &amp; Security</h2>
          <span className="type-micro muted">
            외관 테마 · OS 키체인 보안 · 암호화 백업 · 진단 및 후원
          </span>
        </div>
      </div>

      {/* 4-Tab Bar */}
      <div
        className="settings-tabs"
        role="tablist"
        aria-label="Settings sections"
      >
        {SETTINGS_TABS.map((tab) => {
          const isSelected = activeTab === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              id={`settings-tab-${tab.id}`}
              aria-selected={isSelected}
              aria-controls={`settings-panel-${tab.id}`}
              className={`settings-tab${isSelected ? " active" : ""}`}
              onClick={() => setActiveTab(tab.id)}
            >
              {tab.label}
            </button>
          );
        })}
      </div>

      {/* One-Time Age Recovery Code Disclosure Modal (N-08) */}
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
                Save Your One-Time Backup Recovery Code
              </h2>
            </div>
            <div className="modal-body">
              <div className="banner-notice warn">
                A new <span className="mono">age</span> encryption identity was
                created in your local Keychain. This recovery code is shown{" "}
                <strong>ONCE ONLY</strong> and is never logged or persisted to
                disk. Store it offline in a password manager before dismissing.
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

      <div
        className="stage-scroll stack-md"
        role="tabpanel"
        id={`settings-panel-${activeTab}`}
        aria-labelledby={`settings-tab-${activeTab}`}
      >
        {/* ==================== Tab 1: Appearance & Theme Gallery ==================== */}
        {activeTab === "appearance" && (
          <div className="stack-md" data-testid="settings-tab-appearance">
            {/* Color Scheme Toggle */}
            <section className="ui-card stack-sm">
              <div className="row-between">
                <div className="stack-xs">
                  <h3 className="type-heading">색상 모드 (Color Scheme)</h3>
                  <span className="type-micro muted">
                    OS 시스템 설정을 따르거나 라이트 / 다크 모드를 직접 고정합니다.
                  </span>
                </div>
                <div className="row-inline">
                  {COLOR_SCHEME_OPTIONS.map((opt) => (
                    <button
                      key={opt.mode}
                      type="button"
                      className={`filter-chip${theme === opt.mode ? " active" : ""}`}
                      aria-pressed={theme === opt.mode}
                      onClick={() => onSetTheme(opt.mode)}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              </div>
            </section>

            {/* Visual Theme Gallery */}
            <section className="stack-sm">
              <div className="row-between">
                <div className="row-inline">
                  <IconPalette size={16} />
                  <h3 className="type-heading">
                    워크벤치 테마 갤러리 ({displayThemes.length})
                  </h3>
                </div>
                <span className="type-micro muted">
                  내장 테마 및 승인된 테마 플러그인 · Privacy 보안 배지 토큰 잠금
                </span>
              </div>

              {themeWarnings.length > 0 && (
                <div className="banner-notice warn" role="status">
                  <strong>테마 로드 안내:</strong>{" "}
                  {themeWarnings.join(" · ")}
                </div>
              )}

              <div className="theme-gallery-grid">
                {displayThemes.map((t) => {
                  const isActive = t.id === activeThemeId;
                  const lightCount = Object.keys(t.lightTokens ?? {}).length;
                  const darkCount = Object.keys(t.darkTokens ?? {}).length;
                  const tokenSummary =
                    lightCount === 0 && darkCount === 0
                      ? "기본 내장 OKLCH 팔레트"
                      : `Light ${lightCount} · Dark ${darkCount} tokens`;

                  return (
                    <article
                      key={t.id}
                      className={`theme-card${isActive ? " active" : ""}`}
                      data-theme-card-id={t.id}
                    >
                      <div className="theme-card-head">
                        <div className="row-inline minw-0">
                          <strong className="type-heading">{t.name}</strong>
                        </div>
                        <span className="badge-mono">
                          {t.source === "plugin" ? "플러그인" : "기본 제공"}
                        </span>
                      </div>

                      <p className="prose">{t.description}</p>

                      <div className="theme-card-meta">
                        <ThemeSwatches
                          swatches={t.previewSwatches}
                          size={15}
                          label={`${t.name} color palette`}
                        />
                        <span className="mono type-micro muted">
                          {tokenSummary}
                        </span>
                      </div>

                      <div className="theme-card-actions">
                        <span className="mono type-micro muted">
                          v{t.version} · {t.appearance === "both" ? "light & dark" : t.appearance}
                        </span>
                        <button
                          type="button"
                          className={`btn btn-sm${isActive ? " btn-primary" : " btn-secondary"}`}
                          aria-pressed={isActive}
                          disabled={isActive || !onSelectTheme}
                          onClick={() => onSelectTheme?.(t.id)}
                        >
                          <span>{isActive ? "적용 중 ✓" : "적용"}</span>
                        </button>
                      </div>
                    </article>
                  );
                })}
              </div>

              {/* Install More Theme Plugins CTA */}
              <div className="ui-card row-between">
                <div className="stack-xs">
                  <strong className="type-heading">
                    더 많은 워크벤치 테마가 필요하신가요?
                  </strong>
                  <span className="type-micro secondary">
                    Nordic Slate, Solarized Atelier, High Contrast Lab 등 권한
                    격리된 테마 플러그인을 카탈로그에서 원클릭으로 설치할 수
                    있습니다.
                  </span>
                </div>
                {onOpenThemePlugins && (
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={onOpenThemePlugins}
                  >
                    <span>플러그인 카탈로그에서 새 테마 설치하기 →</span>
                  </button>
                )}
              </div>
            </section>
          </div>
        )}

        {/* ==================== Tab 2: Security & Keys ==================== */}
        {activeTab === "security" && (
          <div className="stack-md" data-testid="settings-tab-security">
            {/* Keychain Status (Boolean Only, NEVER Echoes Secret Values) */}
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  Keychain Credentials Status (Boolean Only)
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
                          <span>
                            {item.configured ? "configured" : "not set"}
                          </span>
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

            {/* Runners & Loopback Ollama */}
            <section className="hairline-row stack-sm">
              <h3 className="type-heading">Runners &amp; Loopback Ollama</h3>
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
                          {r.loopbackOnly && r.endpoint
                            ? ` · ${r.endpoint}`
                            : ""}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}

              {environments.length > 0 && (
                <div className="hairline-row stack-sm">
                  <h4 className="type-heading">
                    Pinned Environment Fingerprints ({environments.length})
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
                          <td className="mono type-micro">
                            {env.id.slice(0, 10)}
                          </td>
                          <td className="mono type-micro">
                            {env.runner} ({env.mode})
                          </td>
                          <td className="mono type-micro">
                            {env.model} · {env.effort || "default"}
                          </td>
                          <td className="mono type-micro muted">
                            {env.authMode}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            {/* Machine-Local Egress Audit Log */}
            <section className="hairline-row stack-sm">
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
                <p className="prose muted">
                  No audit records match the current filter.
                </p>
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
                      const allowed = row.outcome
                        .toLowerCase()
                        .startsWith("allow");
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
        )}

        {/* ==================== Tab 3: Backup, Drive & Cloud Sync ==================== */}
        {activeTab === "backup" && (
          <div className="split-2" data-testid="settings-tab-backup">
            <section className="stack-sm">
              <h3 className="type-heading">
                Encrypted Local Backup &amp; Restore (age)
              </h3>
              <p className="prose">
                Consistent <span className="mono">VACUUM INTO</span> snapshot +{" "}
                <span className="mono">zstd</span> +{" "}
                <span className="mono">age</span> encryption with Tar-Slip-safe
                restore verification.
              </p>

              {/* Backup Config */}
              <div className="ui-card stack-sm">
                <span className="type-micro muted">
                  Backup Target &amp; Schedule Config
                </span>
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
                <span className="type-micro muted">
                  Google Drive 백업: 플러그인 확장 아키텍처로 분리 예정 · 호스트
                  암호화 후 안전 업로드
                </span>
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
                        intervalMinutes:
                          Number.parseInt(backupInterval, 10) || 0,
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
                    <span>Confirm remote target &amp; recovery code</span>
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
                      {backupBusy
                        ? "Running Backup..."
                        : "Run Encrypted Backup"}
                    </span>
                  </button>
                </div>
              </div>

              {lastBackupRun && (
                <div className="banner-notice pass">
                  Backup{" "}
                  <span className="mono">
                    {lastBackupRun.summary.backupId.slice(0, 10)}
                  </span>{" "}
                  completed (
                  {lastBackupRun.summary.archiveSizeBytes.toLocaleString()} B) →{" "}
                  <span className="mono">
                    {lastBackupRun.summary.archivePath}
                  </span>
                </div>
              )}

              {/* Verify Backup */}
              <div className="ui-card stack-sm">
                <span className="type-micro muted">
                  Verify Restore Archive (Tar-Slip &amp; SHA-256)
                </span>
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
                    <span>
                      {verifyBusy ? "Verifying..." : "Verify Restore"}
                    </span>
                  </button>
                </div>
                {verifyReport && (
                  <div className="banner-notice pass">
                    Verified: {verifyReport.blobsVerified} blobs · SQLite
                    integrity {verifyReport.integrityCheckOk ? "OK" : "FAILED"}{" "}
                    · {verifyReport.totalBytesRead.toLocaleString()} bytes read.
                  </div>
                )}
              </div>

              {/* Import Recovery Code */}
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

              {/* Restore Backup */}
              <form
                className="ui-card stack-sm"
                onSubmit={(e) => void handleRestoreSubmit(e)}
              >
                <span className="type-micro muted">
                  Restore Encrypted Backup to Local Directory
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
                    Restored to{" "}
                    <span className="mono">{restoreResult.targetDataDir}</span>{" "}
                    ({restoreResult.blobsRestored} blobs, integrity{" "}
                    {restoreResult.integrityCheckOk ? "OK" : "FAILED"}).
                  </div>
                )}
              </form>
            </section>

            <section className="stack-sm">
              <h3 className="type-heading">
                Cloud Postgres &amp; S3 RLS Sync (39 RLS Tables)
              </h3>
              <p className="prose">
                Verifies Postgres Row-Level Security across all 39 synced tables
                before pushing a single row.{" "}
                <span className="mono">local-only</span> projects are strictly
                denied by <span className="mono">internal/egress</span>.
              </p>

              {/* Non-secret S3 config */}
              <div className="ui-card stack-sm">
                <span className="type-micro muted">
                  S3 Object Store Configuration (Non-Secret; Keys Live in
                  Keychain)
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
                      {syncReport.rowsPushed} rows / {syncReport.blobsPushed}{" "}
                      blobs ({syncReport.redactedRowsPushed} redacted)
                    </span>
                    <span className="kv-key">pulled</span>
                    <span className="kv-val mono">
                      {syncReport.rowsPulled} rows / {syncReport.blobsPulled}{" "}
                      blobs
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
        )}

        {/* ==================== Tab 4: Doctor, Opt-In Feedback & CoffeeWithMe Support ==================== */}
        {activeTab === "support" && (
          <div className="stack-md" data-testid="settings-tab-support">
            {/* First-Run Doctor Checklist */}
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  First-Run Doctor Checklist ({doctorPassCount}/
                  {doctorChecks.length} pass)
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

            {/* Opt-In User Feedback & Result Contribution Card (Strictly Default: OFF) */}
            <section
              className="optin-privacy-card stack-sm"
              data-testid="optin-feedback-card"
            >
              <div className="row-between">
                <div className="row-inline">
                  <IconFeedback size={18} />
                  <h3 className="type-heading">
                    사용자 피드백 &amp; 익명 벤치마크 기여 (Opt-In)
                  </h3>
                </div>
                <span className="badge-mono">
                  {optInFeedbackPref ? "기여 의향 ON (전송 전 미리보기)" : "기본값 OFF"}
                </span>
              </div>

              <div className="banner-notice pass">
                기본값 OFF · 동의 없이는 어떠한 프롬프트나 결과도 외부로
                전송되지 않습니다
              </div>

              <p className="prose">
                향후 익명화된 <span className="mono">shareable</span> 등급
                벤치마크 결과 공유 및 제품 개선 피드백 기능에 참여할 의향을
                미리 설정합니다. <span className="mono">local-only</span>{" "}
                프로젝트는 호스트 이그레스 가드에 의해 항상 차단되며, 향후 실제
                제출 시에는 매번 전송 직전 전체 바이트 단위 마스킹(redaction)
                미리보기와 명시적 확인 절차를 거칩니다. 현재는 백그라운드
                네트워크 전송이 전혀 수행되지 않습니다.
              </p>

              <label
                className="row-inline type-micro"
                htmlFor="optin-feedback-toggle"
              >
                <input
                  id="optin-feedback-toggle"
                  type="checkbox"
                  checked={optInFeedbackPref}
                  onChange={(e) => handleToggleOptInFeedback(e.target.checked)}
                />
                <span>
                  익명화된 <span className="mono">shareable</span> 벤치마크
                  기여 및 피드백 제안 받기 (로컬 설정만 저장 · 자동 전송 없음)
                </span>
              </label>
            </section>

            {/* CoffeeWithMe Creator Support Card (Static External Link, Zero Tracking) */}
            <section
              className="support-card stack-sm"
              data-testid="coffeewithme-support-card"
            >
              <div className="row-between">
                <div className="row-inline">
                  <IconCoffee size={18} />
                  <h3 className="type-heading">
                    zoorompt 오픈소스 개발 응원하기 (CoffeeWithMe)
                  </h3>
                </div>
                <span className="badge-mono">Local-First · Open Source</span>
              </div>

              <p className="prose">
                zoorompt는 로컬 우선·무료 오픈소스 프롬프트 엔지니어링
                워크벤치입니다. 프로젝트의 지속적인 발전과 아카데미/레벨테스트
                확장을 위해 커피 한 잔으로 후원하실 수 있습니다.
              </p>

              <div className="row-inline">
                <a
                  className="btn btn-secondary"
                  href="https://buymeacoffee.com/zoorompt"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <span>CoffeeWithMe로 후원하기 ↗</span>
                </a>
                <span className="type-micro muted">
                  외부 새 탭으로 이동합니다 · 추적 스크립트 및 임베드 없음
                </span>
              </div>
            </section>
          </div>
        )}
      </div>
    </div>
  );
};
