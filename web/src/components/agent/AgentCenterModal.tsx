import React, { useEffect, useMemo, useState } from "react";
import type {
  AgentCategory,
  AgentConfigDTO,
  AgentConnectionTestResultDTO,
  AgentProviderDTO,
  AgentProviderSettingsDTO,
  AgentTestConnectionRequest,
  WorkspaceCheckResultDTO,
} from "../../api/schemas";
import { HelpTip } from "../HelpTip";
import { IconAgent } from "../Icons";
import { ProviderConnectionCard } from "./ProviderConnectionCard";
import { WorkspaceConfigBar } from "./WorkspaceConfigBar";

export interface AgentCenterModalProps {
  open: boolean;
  providers: AgentProviderDTO[];
  agentConfig: AgentConfigDTO | null;
  selectedProviderId: string;
  selectedModel: string;
  loading?: boolean;
  onClose: () => void;
  onRefresh: () => Promise<void>;
  onSaveConfig: (cfg: AgentConfigDTO) => Promise<AgentConfigDTO | null>;
  onTestConnection: (
    req: AgentTestConnectionRequest,
  ) => Promise<AgentConnectionTestResultDTO>;
  onCheckWorkspace: (
    path: string,
    createIfMissing?: boolean,
  ) => Promise<WorkspaceCheckResultDTO>;
  onSaveSecret: (secretKeyName: string, secretValue: string) => Promise<void>;
  onSelectActiveProvider: (providerId: string, model: string) => void;
}

const DEFAULT_WORKSPACE_DIR = "~/.zoorompt";

function buildBaseConfig(
  agentConfig: AgentConfigDTO | null,
  selectedProviderId: string,
  selectedModel: string,
  providers: AgentProviderDTO[],
): AgentConfigDTO {
  const matched = providers.find((p) => p.id === selectedProviderId);
  return {
    defaultCategory:
      agentConfig?.defaultCategory ?? matched?.category ?? "client",
    defaultProviderId: agentConfig?.defaultProviderId ?? selectedProviderId,
    defaultModel: agentConfig?.defaultModel ?? selectedModel,
    defaultEffort: agentConfig?.defaultEffort ?? "medium",
    workspaceDir: agentConfig?.workspaceDir || DEFAULT_WORKSPACE_DIR,
    providers: { ...(agentConfig?.providers ?? {}) },
    verifiedConnections: { ...(agentConfig?.verifiedConnections ?? {}) },
    updatedAt: agentConfig?.updatedAt ?? "",
  };
}

export const AgentCenterModal: React.FC<AgentCenterModalProps> = ({
  open,
  providers,
  agentConfig,
  selectedProviderId,
  selectedModel,
  loading = false,
  onClose,
  onRefresh,
  onSaveConfig,
  onTestConnection,
  onCheckWorkspace,
  onSaveSecret,
  onSelectActiveProvider,
}) => {
  const initialCategory: AgentCategory = useMemo(() => {
    const selected = providers.find((p) => p.id === selectedProviderId);
    if (selected) return selected.category;
    if (agentConfig?.defaultCategory) return agentConfig.defaultCategory;
    return "client";
  }, [providers, selectedProviderId, agentConfig?.defaultCategory]);

  const [activeTab, setActiveTab] = useState<AgentCategory>(initialCategory);
  const [refreshing, setRefreshing] = useState<boolean>(false);
  const [savingWorkspace, setSavingWorkspace] = useState<boolean>(false);

  useEffect(() => {
    if (!open) return;
    setActiveTab(initialCategory);
  }, [open, initialCategory]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  const sortedProviders = useMemo(
    () => [...providers].sort((a, b) => a.priority - b.priority),
    [providers],
  );

  const clientProviders = useMemo(
    () => sortedProviders.filter((p) => p.category === "client"),
    [sortedProviders],
  );

  const apiProviders = useMemo(
    () => sortedProviders.filter((p) => p.category === "api"),
    [sortedProviders],
  );

  const verifiedClientCount = useMemo(
    () => clientProviders.filter((p) => p.verified).length,
    [clientProviders],
  );
  const verifiedApiCount = useMemo(
    () => apiProviders.filter((p) => p.verified).length,
    [apiProviders],
  );
  const totalVerifiedCount = verifiedClientCount + verifiedApiCount;

  // Unmounting children when closed ensures any unsaved password drafts are cleared (N-08).
  if (!open) return null;

  const workspaceDir = agentConfig?.workspaceDir || DEFAULT_WORKSPACE_DIR;
  const visibleProviders =
    activeTab === "client" ? clientProviders : apiProviders;

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await onRefresh();
    } finally {
      setRefreshing(false);
    }
  };

  const handleSaveWorkspaceDir = async (nextPath: string) => {
    setSavingWorkspace(true);
    try {
      const baseCfg = buildBaseConfig(
        agentConfig,
        selectedProviderId,
        selectedModel,
        providers,
      );
      await onSaveConfig({
        ...baseCfg,
        workspaceDir: nextPath,
      });
    } finally {
      setSavingWorkspace(false);
    }
  };

  const handleSaveProviderSettings = async (
    providerId: string,
    settings: AgentProviderSettingsDTO,
  ) => {
    const baseCfg = buildBaseConfig(
      agentConfig,
      selectedProviderId,
      selectedModel,
      providers,
    );
    const nextCfg: AgentConfigDTO = {
      ...baseCfg,
      providers: {
        ...baseCfg.providers,
        [providerId]: {
          ...(baseCfg.providers[providerId] ?? {}),
          ...settings,
        },
      },
    };
    await onSaveConfig(nextCfg);
  };

  const handleSelectDefault = async (providerId: string, model: string) => {
    const target = providers.find((p) => p.id === providerId);
    const baseCfg = buildBaseConfig(
      agentConfig,
      selectedProviderId,
      selectedModel,
      providers,
    );
    const nextCfg: AgentConfigDTO = {
      ...baseCfg,
      defaultCategory: target?.category ?? baseCfg.defaultCategory,
      defaultProviderId: providerId,
      defaultModel: model,
    };
    onSelectActiveProvider(providerId, model);
    await onSaveConfig(nextCfg);
  };

  const handleTest = async (
    req: AgentTestConnectionRequest,
  ): Promise<AgentConnectionTestResultDTO> => {
    return onTestConnection(req);
  };

  const handleSaveSecretAndRefresh = async (
    secretKeyName: string,
    secretValue: string,
  ) => {
    await onSaveSecret(secretKeyName, secretValue);
  };

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="agent-center-modal-title"
      data-testid="agent-center-modal"
      onClick={onClose}
    >
      <div
        className="modal-dialog agent-modal agent-center-modal"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="stage-header">
          <div className="stack-xs minw-0">
            <div className="row">
              <IconAgent size={18} />
              <h2 id="agent-center-modal-title" className="type-title">
                AI Agent Connection Center
              </h2>
              <span
                className={`pill type-micro ${
                  totalVerifiedCount > 0 ? "pass" : "warn"
                }`}
                data-testid="agent-verified-summary"
              >
                <span
                  className={`dot ${
                    totalVerifiedCount > 0 ? "dot-pass" : "dot-warn"
                  }`}
                />
                <span>
                  검증된 연결 {totalVerifiedCount}개 · Client{" "}
                  {verifiedClientCount}/{clientProviders.length} · API{" "}
                  {verifiedApiCount}/{apiProviders.length}
                </span>
              </span>
              <HelpTip
                title="검증된 연결만 선택 노출 (Verified-Only)"
                body="실제 연결 테스트(Test Connection)를 통과한 에이전트만 상단 선택 목록에서 활성화됩니다. 바이너리 경로·Client Home·Endpoint URL·API 키·워크스페이스를 변경하면 기존 검증은 자동 무효화됩니다."
                impact="실행 실패를 사전에 차단하고 검증된 프로바이더로만 A/B 실험과 최적화를 수행합니다."
                align="left"
              />
            </div>
            <p className="prose type-micro muted">
              로컬 <strong>AI Agent Clients (CLI)</strong>와{" "}
              <strong>LLM API Providers</strong>(Anthropic · OpenAI · Ollama ·
              HuggingFace / TGI·vLLM)를 통합 관리합니다.
            </p>
          </div>

          <div className="row">
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={refreshing || loading}
              onClick={() => void handleRefresh()}
            >
              <span>{refreshing ? "재탐지 중..." : "새로고침"}</span>
            </button>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={onClose}
              aria-label="AI Agent Connection Center 닫기"
            >
              <span>닫기 (Esc)</span>
            </button>
          </div>
        </div>

        <div className="modal-body stack-md">
          <WorkspaceConfigBar
            workspaceDir={workspaceDir}
            onSaveWorkspaceDir={handleSaveWorkspaceDir}
            onCheckWorkspace={onCheckWorkspace}
            busy={savingWorkspace}
          />

          <div
            className="tab-bar agent-category-tabs"
            role="tablist"
            aria-label="에이전트 프로바이더 분류"
          >
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === "client"}
              className={`tab-btn${activeTab === "client" ? " active" : ""}`}
              onClick={() => setActiveTab("client")}
              data-testid="agent-tab-client"
            >
              <span>AI Agent Clients (CLI)</span>
              <span className="pill mono type-micro">
                {verifiedClientCount}/{clientProviders.length}
              </span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === "api"}
              className={`tab-btn${activeTab === "api" ? " active" : ""}`}
              onClick={() => setActiveTab("api")}
              data-testid="agent-tab-api"
            >
              <span>LLM API Providers</span>
              <span className="pill mono type-micro">
                {verifiedApiCount}/{apiProviders.length}
              </span>
            </button>
          </div>

          {loading && providers.length === 0 ? (
            <div className="skeleton-stack" aria-busy="true">
              <div className="skeleton-bar skeleton-bar-med" />
              <div className="skeleton-bar" />
              <div className="skeleton-bar skeleton-bar-short" />
              <p className="prose type-micro muted">
                에이전트 및 LLM API 연결 상태를 탐지하고 있습니다...
              </p>
            </div>
          ) : visibleProviders.length === 0 ? (
            <div className="empty-state-box">
              <h3 className="type-heading">
                {activeTab === "client"
                  ? "등록된 AI Agent Client가 없습니다"
                  : "등록된 LLM API Provider가 없습니다"}
              </h3>
              <p className="prose">
                새로고침을 눌러 로컬 CLI 또는 API 프로바이더 상태를 다시
                탐지하세요.
              </p>
              <div className="row">
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  onClick={() => void handleRefresh()}
                >
                  <span>다시 탐지</span>
                </button>
              </div>
            </div>
          ) : (
            <div
              className="stack-sm"
              role="tabpanel"
              aria-label={
                activeTab === "client"
                  ? "AI Agent Clients 목록"
                  : "LLM API Providers 목록"
              }
            >
              {visibleProviders.map((provider) => (
                <ProviderConnectionCard
                  key={provider.id}
                  provider={provider}
                  isSelectedDefault={provider.id === selectedProviderId}
                  workspaceDir={workspaceDir}
                  onTestConnection={handleTest}
                  onSelectDefault={handleSelectDefault}
                  onSaveProviderSettings={handleSaveProviderSettings}
                  onSaveSecret={handleSaveSecretAndRefresh}
                />
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
