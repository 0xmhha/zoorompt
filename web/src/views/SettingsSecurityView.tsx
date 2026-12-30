import React, { useEffect, useState } from "react";
import { ApiError, type ZooromptClient } from "../api/client";
import type {
  AuditEntryDTO,
  BackupConfigDTO,
  BackupRunResponseDTO,
  ContributionPreviewDTO,
  ContributionReceiptDTO,
  ContributionSourceKind,
  DataClass,
  DoctorCheckDTO,
  EnvironmentDTO,
  PrivacyConfigDTO,
  RestoreResultDTO,
  RunnerInfoDTO,
  SecretStatusItem,
  SyncConfigDTO,
  SyncReportDTO,
  ThemePackDTO,
  VerifyReportDTO,
} from "../api/schemas";
import { AttestationPanel } from "../components/AttestationPanel";
import {
  IconCoffee,
  IconFeedback,
  IconPalette,
  IconSettings,
  ThemeSwatches,
} from "../components/Icons";
import { ZooMascotSettingsCard } from "../components/settings/ZooMascotSettingsCard";
import type { ThemeMode } from "../state/workspaceReducer";
import {
  loadMascotPreference,
  saveMascotPreference,
  type StoredMascotPreference,
} from "../utils/mascotRegistry";
import { BUILTIN_FALLBACK_THEME, DEFAULT_THEME_ID } from "../utils/themeEngine";

export type SettingsTab = "appearance" | "security" | "backup" | "support";

export interface AuditFilterInput {
  action?: string;
  destination?: string;
  outcome?: string;
}

export interface SettingsSecurityViewProps {
  client?: ZooromptClient;
  activeProjectId?: string | null;
  activeProjectDataClass?: DataClass;
  activeExperimentId?: string | null;
  theme: ThemeMode;
  themes?: ThemePackDTO[];
  activeThemeId?: string;
  themeWarnings?: string[];
  mascotPreference?: StoredMascotPreference;
  onChangeMascotPreference?: (next: StoredMascotPreference) => void;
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

const DEFAULT_PRIVACY_CONFIG: PrivacyConfigDTO = {
  optInContributionEnabled: false,
  communityFeedEnabled: false,
  hideSponsorshipLinks: false,
  sponsorshipUrl: "https://buymeacoffee.com/zoorompt",
  updatedAt: "",
};

const CONTRIBUTION_SOURCE_KINDS: ReadonlyArray<{
  value: Extract<
    ContributionSourceKind,
    "feedback" | "experiment" | "placement_sweep"
  >;
  label: string;
}> = [
  { value: "feedback", label: "제품 피드백 (feedback)" },
  { value: "experiment", label: "실험 결과 요약 (experiment)" },
  { value: "placement_sweep", label: "배치 스윕 요약 (placement_sweep)" },
];

const CONTRIBUTION_CATEGORIES: ReadonlyArray<{
  value: "ux" | "feature" | "bug" | "benchmark";
  label: string;
}> = [
  { value: "ux", label: "UX 개선 (ux)" },
  { value: "feature", label: "기능 제안 (feature)" },
  { value: "bug", label: "버그 제보 (bug)" },
  { value: "benchmark", label: "익명 벤치마크 (benchmark)" },
];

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

function formatContributionError(err: unknown): {
  code: string;
  message: string;
} {
  if (err instanceof ApiError) {
    return { code: err.code, message: err.message };
  }
  return {
    code: "CONTRIBUTION_ERROR",
    message: err instanceof Error ? err.message : "Unexpected error",
  };
}

/**
 * Settings & Security View (⌘,).
 * 4-Tab Hub: Appearance, Security & Keys, Backup & Sync, Doctor/Feedback/Support.
 * N-08: Only displays boolean configured status for Keychain secrets; NEVER echoes or persists keys.
 * N-10: Zero inline style attributes; CSP-safe SVG swatches only.
 */
export const SettingsSecurityView: React.FC<SettingsSecurityViewProps> = ({
  client,
  activeProjectId = null,
  activeProjectDataClass = "local-only",
  activeExperimentId = null,
  theme,
  themes,
  activeThemeId = DEFAULT_THEME_ID,
  themeWarnings = [],
  mascotPreference,
  onChangeMascotPreference,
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
  const [localMascotPref, setLocalMascotPref] =
    useState<StoredMascotPreference>(() => loadMascotPreference());

  useEffect(() => {
    setActiveTab(initialTab);
  }, [initialTab]);

  const effectiveMascotPref = mascotPreference ?? localMascotPref;
  const handleMascotPrefChange = (next: StoredMascotPreference) => {
    if (mascotPreference !== undefined && onChangeMascotPreference) {
      onChangeMascotPreference(next);
      return;
    }
    setLocalMascotPref(next);
    saveMascotPreference(next);
    onChangeMascotPreference?.(next);
  };

  // F-53 / F-54: Live Privacy Config & Opt-In Contribution Gate (strictly default: false)
  const [privacyConfig, setPrivacyConfig] = useState<PrivacyConfigDTO>(
    DEFAULT_PRIVACY_CONFIG,
  );
  const [privacyLoading, setPrivacyLoading] = useState(false);
  const [privacySaving, setPrivacySaving] = useState(false);
  const [privacyError, setPrivacyError] = useState<{
    code: string;
    message: string;
  } | null>(null);

  const [contributionReceipts, setContributionReceipts] = useState<
    ContributionReceiptDTO[]
  >([]);
  const [contribSourceKind, setContribSourceKind] = useState<
    "feedback" | "experiment" | "placement_sweep"
  >("feedback");
  const [contribSourceId, setContribSourceId] = useState<string>(
    activeExperimentId ?? "",
  );
  const [contribCategory, setContribCategory] = useState<
    "ux" | "feature" | "bug" | "benchmark"
  >("ux");
  const [contribFeedbackNote, setContribFeedbackNote] = useState("");
  const [contribPreview, setContribPreview] =
    useState<ContributionPreviewDTO | null>(null);
  const [contribPreviewBusy, setContribPreviewBusy] = useState(false);
  const [contribPreviewError, setContribPreviewError] = useState<{
    code: string;
    message: string;
  } | null>(null);
  const [contribConfirmChecked, setContribConfirmChecked] = useState(false);
  const [contribSubmitBusy, setContribSubmitBusy] = useState(false);
  const [contribSubmitError, setContribSubmitError] = useState<{
    code: string;
    message: string;
  } | null>(null);
  const [contribSubmittedReceipt, setContribSubmittedReceipt] =
    useState<ContributionReceiptDTO | null>(null);

  // Keep experiment sourceId synced when switching to experiment kind
  useEffect(() => {
    if (contribSourceKind === "experiment" && !contribSourceId && activeExperimentId) {
      setContribSourceId(activeExperimentId);
    }
  }, [contribSourceKind, contribSourceId, activeExperimentId]);

  // Load live privacy config & append-only receipts on mount and when opening Tab 4 (support)
  useEffect(() => {
    if (!client) {
      setPrivacyConfig(DEFAULT_PRIVACY_CONFIG);
      setContributionReceipts([]);
      return;
    }
    let cancelled = false;
    setPrivacyLoading(true);
    setPrivacyError(null);

    void Promise.allSettled([
      client.getPrivacyConfig(),
      client.listContributionReceipts(20),
    ]).then(([cfgRes, recRes]) => {
      if (cancelled) return;
      setPrivacyLoading(false);
      if (cfgRes.status === "fulfilled") {
        setPrivacyConfig(cfgRes.value);
      } else {
        setPrivacyError(formatContributionError(cfgRes.reason));
      }
      if (recRes.status === "fulfilled") {
        setContributionReceipts(recRes.value.items);
      }
    });

    return () => {
      cancelled = true;
    };
  }, [client, activeTab]);

  const invalidateContributionPreview = () => {
    setContribPreview(null);
    setContribConfirmChecked(false);
    setContribPreviewError(null);
    setContribSubmitError(null);
  };

  const handleToggleOptInContribution = async (next: boolean) => {
    setPrivacyError(null);
    if (!client) {
      setPrivacyConfig((prev) => ({
        ...prev,
        optInContributionEnabled: next,
      }));
      return;
    }
    setPrivacySaving(true);
    try {
      const updated = await client.updatePrivacyConfig({
        optInContributionEnabled: next,
      });
      setPrivacyConfig(updated);
    } catch (err) {
      setPrivacyError(formatContributionError(err));
    } finally {
      setPrivacySaving(false);
    }
  };

  const handleToggleCommunityFeed = async (next: boolean) => {
    setPrivacyError(null);
    if (!client) {
      setPrivacyConfig((prev) => ({
        ...prev,
        communityFeedEnabled: next,
      }));
      return;
    }
    setPrivacySaving(true);
    try {
      const updated = await client.updatePrivacyConfig({
        communityFeedEnabled: next,
      });
      setPrivacyConfig(updated);
    } catch (err) {
      setPrivacyError(formatContributionError(err));
    } finally {
      setPrivacySaving(false);
    }
  };

  const handleToggleHideSponsorship = async (next: boolean) => {
    setPrivacyError(null);
    if (!client) {
      setPrivacyConfig((prev) => ({
        ...prev,
        hideSponsorshipLinks: next,
      }));
      return;
    }
    setPrivacySaving(true);
    try {
      const updated = await client.updatePrivacyConfig({
        hideSponsorshipLinks: next,
      });
      setPrivacyConfig(updated);
    } catch (err) {
      setPrivacyError(formatContributionError(err));
    } finally {
      setPrivacySaving(false);
    }
  };

  const resolveEffectiveSourceId = (): string => {
    if (contribSourceKind === "feedback") {
      return "general";
    }
    if (contribSourceKind === "experiment") {
      return contribSourceId.trim() || activeExperimentId || "";
    }
    return contribSourceId.trim();
  };

  const handlePreviewContribution = async () => {
    if (!client) {
      setContribPreviewError({
        code: "CLIENT_UNAVAILABLE",
        message: "로컬 API 클라이언트가 연결되어 있지 않습니다.",
      });
      return;
    }
    const effectiveSourceId = resolveEffectiveSourceId();
    if (contribSourceKind !== "feedback" && !effectiveSourceId) {
      setContribPreviewError({
        code: "VALIDATION_ERROR",
        message: `${contribSourceKind} 미리보기를 생성하려면 Source ID를 입력해야 합니다.`,
      });
      return;
    }

    setContribPreviewBusy(true);
    setContribPreviewError(null);
    setContribSubmitError(null);
    setContribSubmittedReceipt(null);
    setContribConfirmChecked(false);
    setContribPreview(null);

    try {
      const preview = await client.previewContribution({
        sourceKind: contribSourceKind,
        sourceId: effectiveSourceId,
        projectId: activeProjectId ?? undefined,
        feedbackNote: contribFeedbackNote.trim() || undefined,
        category: contribCategory,
      });
      setContribPreview(preview);
    } catch (err) {
      setContribPreviewError(formatContributionError(err));
    } finally {
      setContribPreviewBusy(false);
    }
  };

  const handleSubmitContribution = async () => {
    if (
      !client ||
      !contribPreview ||
      !contribConfirmChecked ||
      !privacyConfig.optInContributionEnabled
    ) {
      return;
    }

    setContribSubmitBusy(true);
    setContribSubmitError(null);
    try {
      const receipt = await client.submitContribution({
        sourceKind: contribPreview.sourceKind,
        sourceId: contribPreview.sourceId,
        projectId: activeProjectId ?? undefined,
        feedbackNote: contribFeedbackNote.trim() || undefined,
        category: contribCategory,
        authorConfirmedConsent: true,
        consentPayloadSha256: contribPreview.payloadSha256,
      });
      setContribSubmittedReceipt(receipt);
      setContribPreview(null);
      setContribConfirmChecked(false);
      setContribFeedbackNote("");
      try {
        const list = await client.listContributionReceipts(20);
        setContributionReceipts(list.items);
      } catch {
        setContributionReceipts((prev) => [receipt, ...prev]);
      }
    } catch (err) {
      setContribSubmitError(formatContributionError(err));
    } finally {
      setContribSubmitBusy(false);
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

            <ZooMascotSettingsCard
              preference={effectiveMascotPref}
              onChangePreference={handleMascotPrefChange}
            />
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

            {/* F-53: Live Opt-In User Feedback & Result Contribution Gate (Strictly Default: OFF) */}
            <section
              className="optin-privacy-card stack-sm"
              data-testid="optin-feedback-card"
            >
              <div className="row-between">
                <div className="row-inline">
                  <IconFeedback size={18} />
                  <h3 className="type-heading">
                    사용자 피드백 &amp; 익명 벤치마크 기여 (Opt-In Gate · F-53)
                  </h3>
                </div>
                <span className="badge-mono">
                  {privacyConfig.optInContributionEnabled
                    ? "Opt-In 활성 (수동 미리보기 필수)"
                    : "기본값 OFF"}
                </span>
              </div>

              <div className="banner-notice pass">
                기본값 OFF · 백엔드 <span className="mono">/api/privacy/config</span>{" "}
                기준으로 관리되며, 바이트 단위 미리보기 및 SHA-256 명시적 동의
                없이는 어떠한 데이터도 기록·전송되지 않습니다.
              </div>

              {privacyError && (
                <div className="banner-notice fail" role="alert">
                  <strong className="mono">{privacyError.code}:</strong>{" "}
                  {privacyError.message}
                </div>
              )}

              <label
                className="optin-switch-row"
                htmlFor="optin-feedback-toggle"
              >
                <input
                  id="optin-feedback-toggle"
                  type="checkbox"
                  checked={privacyConfig.optInContributionEnabled}
                  disabled={privacyLoading || privacySaving}
                  onChange={(e) =>
                    void handleToggleOptInContribution(e.target.checked)
                  }
                />
                <span>
                  익명화된 <span className="mono">shareable</span> /{" "}
                  <span className="mono">redacted</span> 피드백 및 벤치마크
                  기여 기능 활성화 (자동 전송 없음 · 매번 SHA-256 수동 동의 필수)
                </span>
              </label>

              <label
                className="optin-switch-row"
                htmlFor="optin-community-feed-toggle"
              >
                <input
                  id="optin-community-feed-toggle"
                  data-testid="optin-community-feed-toggle"
                  type="checkbox"
                  checked={privacyConfig.communityFeedEnabled}
                  disabled={privacyLoading || privacySaving}
                  onChange={(e) =>
                    void handleToggleCommunityFeed(e.target.checked)
                  }
                />
                <span className="stack-xs">
                  <strong>
                    원격 커뮤니티 추천 피드 수신 허용 (Opt-In Community Feed ·
                    기본값 OFF)
                  </strong>
                  <span className="type-micro secondary">
                    오프라인 Ed25519 서명 추천 번들(12개 패턴)은 이 옵션이
                    OFF여도 100% 로컬에서 동작합니다. ON으로 전환하면 향후
                    명시적 동의 시에만 읽기 전용(Zero-PII) 원격 서명 피드
                    갱신을 허용합니다.
                  </span>
                </span>
              </label>

              {/* Interactive Byte-Exact Contribution Composer */}
              <div className="ui-card stack-sm">
                <div className="row-between">
                  <strong className="type-heading">
                    피드백 / 익명 벤치마크 기여 미리보기 (Byte-Exact Preview)
                  </strong>
                  <span className="badge-mono">
                    현재 프로젝트 등급: {activeProjectDataClass}
                  </span>
                </div>

                <p className="type-micro secondary">
                  현재 활성 프로젝트의 데이터 등급은{" "}
                  <span className="mono">{activeProjectDataClass}</span>입니다.{" "}
                  <span className="mono">local-only</span> 등급 프로젝트는
                  백엔드 이그레스 가드(D-10c, D-24)에 의해 무조건 차단됩니다(
                  <span className="mono">403 EGRESS_DENIED</span>).
                </p>

                <div className="split-2">
                  <div className="field-group">
                    <label
                      className="field-label"
                      htmlFor="contribution-source-kind"
                    >
                      기여 유형 (sourceKind)
                    </label>
                    <select
                      id="contribution-source-kind"
                      className="select-control mono"
                      value={contribSourceKind}
                      onChange={(e) => {
                        const nextKind = e.target.value as
                          | "feedback"
                          | "experiment"
                          | "placement_sweep";
                        setContribSourceKind(nextKind);
                        if (nextKind === "experiment" && activeExperimentId) {
                          setContribSourceId(activeExperimentId);
                        }
                        invalidateContributionPreview();
                      }}
                    >
                      {CONTRIBUTION_SOURCE_KINDS.map((item) => (
                        <option key={item.value} value={item.value}>
                          {item.label}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="field-group">
                    <label
                      className="field-label"
                      htmlFor="contribution-category"
                    >
                      분류 (category)
                    </label>
                    <select
                      id="contribution-category"
                      className="select-control mono"
                      value={contribCategory}
                      onChange={(e) => {
                        setContribCategory(
                          e.target.value as
                            | "ux"
                            | "feature"
                            | "bug"
                            | "benchmark",
                        );
                        invalidateContributionPreview();
                      }}
                    >
                      {CONTRIBUTION_CATEGORIES.map((item) => (
                        <option key={item.value} value={item.value}>
                          {item.label}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                {contribSourceKind !== "feedback" && (
                  <div className="field-group">
                    <label
                      className="field-label"
                      htmlFor="contribution-source-id"
                    >
                      대상 ID (sourceId —{" "}
                      {contribSourceKind === "experiment"
                        ? "Experiment ID"
                        : "Placement Sweep ID"}
                      )
                    </label>
                    <input
                      id="contribution-source-id"
                      type="text"
                      className="input-control mono"
                      placeholder={
                        contribSourceKind === "experiment"
                          ? "활성 실험 ID (ULID)"
                          : "배치 스윕 ID"
                      }
                      value={contribSourceId}
                      onChange={(e) => {
                        setContribSourceId(e.target.value);
                        invalidateContributionPreview();
                      }}
                    />
                  </div>
                )}

                <div className="field-group">
                  <label
                    className="field-label"
                    htmlFor="contribution-feedback-note"
                  >
                    메모 / 피드백 내용 (feedbackNote · 시크릿·API 키 포함 시
                    자동 차단)
                  </label>
                  <textarea
                    id="contribution-feedback-note"
                    className="textarea-control"
                    rows={3}
                    placeholder="개선 아이디어, 사용성 피드백 또는 익명 벤치마크 참고 메모를 입력하세요. (local-only 프로젝트 및 시크릿 패턴은 403 fail-closed 차단됩니다)"
                    value={contribFeedbackNote}
                    onChange={(e) => {
                      setContribFeedbackNote(e.target.value);
                      invalidateContributionPreview();
                    }}
                  />
                </div>

                <div className="row-inline">
                  <button
                    type="button"
                    className="btn btn-secondary"
                    disabled={contribPreviewBusy || !client}
                    onClick={() => void handlePreviewContribution()}
                  >
                    <span>
                      {contribPreviewBusy
                        ? "미리보기 생성 중..."
                        : "바이트 단위 페이로드 미리보기 (Preview Payload)"}
                    </span>
                  </button>
                  {!client && (
                    <span className="type-micro muted">
                      백엔드 API 클라이언트 연결 시 활성화됩니다.
                    </span>
                  )}
                </div>

                {/* Fail-Closed Error Box (403 EGRESS_DENIED / SECRET_DETECTED / REDACTION_FAILED) */}
                {contribPreviewError && (
                  <div
                    className="banner-notice fail"
                    role="alert"
                    data-testid="contribution-preview-error"
                  >
                    <strong className="mono">{contribPreviewError.code}:</strong>{" "}
                    {contribPreviewError.message}
                  </div>
                )}

                {/* Byte-Exact Preview Box + Explicit SHA-256 Consent Gate */}
                {contribPreview && (
                  <div
                    className="contribution-preview-box stack-sm"
                    data-testid="contribution-preview-box"
                  >
                    <div className="row-between">
                      <strong className="type-heading">
                        전송/기록 예정 바이트 페이로드 (Byte-Exact Preview)
                      </strong>
                      <span className="badge-mono">
                        {contribPreview.byteSize.toLocaleString()} bytes
                      </span>
                    </div>

                    <div className="kv-grid">
                      <span className="kv-key">dataClass</span>
                      <span className="kv-val mono">
                        {contribPreview.dataClass}
                      </span>
                      <span className="kv-key">redacted</span>
                      <span className="kv-val mono">
                        {contribPreview.redacted
                          ? `true${contribPreview.redactorVersion ? ` (${contribPreview.redactorVersion})` : ""}`
                          : "false"}
                      </span>
                      <span className="kv-key">secretScanPassed</span>
                      <span className="kv-val mono">
                        {contribPreview.secretScanPassed ? "true" : "false"}
                      </span>
                      <span className="kv-key">payloadSha256</span>
                      <span className="kv-val mono">
                        {contribPreview.payloadSha256}
                      </span>
                    </div>

                    <pre className="contribution-json-pre">
                      {contribPreview.payloadJson}
                    </pre>

                    {!privacyConfig.optInContributionEnabled && (
                      <div className="banner-notice warn">
                        상단의 Opt-In 스위치가 꺼져 있습니다. 영수증을 기록하려면
                        먼저 Opt-In 기여 기능을 활성화하세요.
                      </div>
                    )}

                    <label
                      className="optin-switch-row"
                      htmlFor="contribution-confirm-checkbox"
                    >
                      <input
                        id="contribution-confirm-checkbox"
                        type="checkbox"
                        checked={contribConfirmChecked}
                        onChange={(e) =>
                          setContribConfirmChecked(e.target.checked)
                        }
                      />
                      <span>
                        위 JSON 바이트 내용과 SHA-256 해시를 확인했으며, 익명
                        기여 영수증 기록에 동의합니다
                      </span>
                    </label>

                    {contribSubmitError && (
                      <div className="banner-notice fail" role="alert">
                        <strong className="mono">
                          {contribSubmitError.code}:
                        </strong>{" "}
                        {contribSubmitError.message}
                      </div>
                    )}

                    <div className="row-inline">
                      <button
                        type="button"
                        className="btn btn-primary"
                        disabled={
                          !privacyConfig.optInContributionEnabled ||
                          !contribConfirmChecked ||
                          !contribPreview ||
                          contribSubmitBusy
                        }
                        onClick={() => void handleSubmitContribution()}
                      >
                        <span>
                          {contribSubmitBusy
                            ? "영수증 기록 중..."
                            : "동의 및 기록 (Submit with SHA-256 Consent)"}
                        </span>
                      </button>
                    </div>
                  </div>
                )}

                {contribSubmittedReceipt && (
                  <div
                    className="banner-notice pass"
                    role="status"
                    data-testid="contribution-submit-success"
                  >
                    기여 영수증이 append-only 로그에 안전하게 기록되었습니다 ·{" "}
                    <span className="mono">
                      {contribSubmittedReceipt.remoteReceiptId ||
                        contribSubmittedReceipt.id}
                    </span>{" "}
                    (SHA-256:{" "}
                    <span className="mono">
                      {contribSubmittedReceipt.payloadSha256.slice(0, 12)}
                    </span>
                    )
                  </div>
                )}
              </div>

              {/* Append-Only Contribution Receipts Table */}
              <div className="stack-xs">
                <div className="row-between">
                  <h4 className="type-heading">
                    기여 영수증 이력 ({contributionReceipts.length})
                  </h4>
                  <span className="mono type-micro muted">
                    append-only · SHA-256 verified
                  </span>
                </div>

                {contributionReceipts.length === 0 ? (
                  <p className="type-micro muted">
                    아직 기록된 기여 영수증이 없습니다.
                  </p>
                ) : (
                  <div className="contribution-receipts-wrap">
                    <table
                      className="hairline-table contribution-receipts-table"
                      data-testid="contribution-receipts-table"
                    >
                      <thead>
                        <tr>
                          <th>Source</th>
                          <th>Class</th>
                          <th>Payload SHA-256</th>
                          <th>Receipt ID</th>
                          <th>Created At</th>
                        </tr>
                      </thead>
                      <tbody>
                        {contributionReceipts.map((rec) => (
                          <tr key={rec.id}>
                            <td className="mono type-micro">
                              {rec.sourceKind}
                            </td>
                            <td className="mono type-micro">{rec.dataClass}</td>
                            <td className="mono type-micro">
                              {rec.payloadSha256.slice(0, 12)}
                            </td>
                            <td className="mono type-micro">
                              {rec.remoteReceiptId || "—"}
                            </td>
                            <td className="mono type-micro muted">
                              {rec.createdAt}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </div>
            </section>

            {/* F-56 (D-26): Cryptographic Proof-of-Execution Attestation & Offline Verifier */}
            <AttestationPanel
              client={client ?? null}
              optInEnabled={privacyConfig.optInContributionEnabled}
              onContributionSubmitted={(receipt) => {
                setContributionReceipts((prev) => [receipt, ...prev]);
              }}
            />

            {/* F-54: Enterprise Sponsorship Toggle & CoffeeWithMe Card */}
            <section className="stack-sm">
              <label
                className="enterprise-toggle-row"
                htmlFor="hide-sponsorship-toggle"
              >
                <input
                  id="hide-sponsorship-toggle"
                  type="checkbox"
                  checked={privacyConfig.hideSponsorshipLinks}
                  disabled={privacyLoading || privacySaving}
                  onChange={(e) =>
                    void handleToggleHideSponsorship(e.target.checked)
                  }
                />
                <span>
                  엔터프라이즈 모드: CoffeeWithMe 후원 배너 숨기기 (
                  <span className="mono">hideSponsorshipLinks</span>)
                </span>
              </label>

              {!privacyConfig.hideSponsorshipLinks && (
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
                    워크벤치입니다. 프로젝트의 지속적인 발전과
                    아카데미/레벨테스트 확장을 위해 커피 한 잔으로 후원하실 수
                    있습니다.
                  </p>

                  <div className="row-inline">
                    <a
                      className="btn btn-secondary"
                      href={
                        privacyConfig.sponsorshipUrl ||
                        "https://buymeacoffee.com/zoorompt"
                      }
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
              )}
            </section>
          </div>
        )}
      </div>
    </div>
  );
};
