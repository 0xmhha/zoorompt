import React, { useMemo } from "react";
import type { AgentProviderDTO } from "../../api/schemas";

export const OPEN_AGENT_CENTER_VALUE = "__open_agent_center__";

export interface VerifiedAgentSelectorProps {
  providers: AgentProviderDTO[];
  selectedProviderId: string;
  selectedModel: string;
  onSelectProvider: (providerId: string, defaultModel: string) => void;
  onOpenAgentCenter: () => void;
}

function defaultModelForProvider(p: AgentProviderDTO): string {
  if (p.verifiedModel && p.verifiedModel.trim().length > 0) {
    return p.verifiedModel.trim();
  }
  if (p.defaultModel && p.defaultModel.trim().length > 0) {
    return p.defaultModel.trim();
  }
  return p.recommendedModels[0]?.id ?? "";
}

function formatVerifiedOptionLabel(p: AgentProviderDTO): string {
  const suffix = p.loopbackOnly ? " (local)" : "";
  return `${p.name}${suffix}`;
}

function formatUnverifiedOptionLabel(p: AgentProviderDTO): string {
  const suffix = p.loopbackOnly ? " (local)" : "";
  return `${p.name}${suffix} · 미검증`;
}

export const VerifiedAgentSelector: React.FC<VerifiedAgentSelectorProps> = ({
  providers,
  selectedProviderId,
  selectedModel,
  onSelectProvider,
  onOpenAgentCenter,
}) => {
  const { verifiedClients, verifiedApis, unverifiedProviders } = useMemo(() => {
    const sorted = [...providers].sort((a, b) => a.priority - b.priority);
    return {
      verifiedClients: sorted.filter(
        (p) => p.category === "client" && p.verified === true,
      ),
      verifiedApis: sorted.filter(
        (p) => p.category === "api" && p.verified === true,
      ),
      unverifiedProviders: sorted.filter((p) => p.verified !== true),
    };
  }, [providers]);

  const verifiedAll = useMemo(
    () => [...verifiedClients, ...verifiedApis],
    [verifiedClients, verifiedApis],
  );
  const verifiedCount = verifiedAll.length;

  const selectedVerified = verifiedAll.find(
    (p) => p.id === selectedProviderId,
  );
  const selectValue = selectedVerified ? selectedVerified.id : "";

  const handleChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const nextValue = e.target.value;
    if (nextValue === OPEN_AGENT_CENTER_VALUE) {
      onOpenAgentCenter();
      return;
    }
    const target = verifiedAll.find((p) => p.id === nextValue);
    if (!target || !target.verified) {
      return;
    }
    const nextModel =
      target.id === selectedProviderId && selectedModel.trim().length > 0
        ? selectedModel.trim()
        : defaultModelForProvider(target);
    onSelectProvider(target.id, nextModel);
  };

  return (
    <div
      className="verified-agent-selector row"
      data-testid="verified-agent-selector"
    >
      <span
        className={`dot ${selectedVerified ? "dot-pass" : "dot-warn"}`}
        aria-hidden="true"
      />
      <label htmlFor="verified-agent-select" className="sr-only">
        검증된 AI 에이전트 선택
      </label>
      <select
        id="verified-agent-select"
        aria-label="검증된 AI 에이전트 선택"
        className="select-ghost mono verified-agent-select"
        value={selectValue}
        onChange={handleChange}
        data-testid="verified-agent-select"
      >
        {!selectedVerified && (
          <option value="" disabled>
            {verifiedCount === 0
              ? "미연결 · 테스트 필요"
              : "검증된 에이전트 선택..."}
          </option>
        )}

        {verifiedClients.length > 0 && (
          <optgroup label="검증된 AI Agent Clients (Verified)">
            {verifiedClients.map((p) => (
              <option key={p.id} value={p.id}>
                {formatVerifiedOptionLabel(p)}
              </option>
            ))}
          </optgroup>
        )}

        {verifiedApis.length > 0 && (
          <optgroup label="검증된 LLM APIs (Verified)">
            {verifiedApis.map((p) => (
              <option key={p.id} value={p.id}>
                {formatVerifiedOptionLabel(p)}
              </option>
            ))}
          </optgroup>
        )}

        {unverifiedProviders.length > 0 && (
          <optgroup label="미검증 · 연결 테스트 필요 (선택 불가)">
            {unverifiedProviders.map((p) => (
              <option key={p.id} value={p.id} disabled>
                {formatUnverifiedOptionLabel(p)}
              </option>
            ))}
          </optgroup>
        )}

        <option value={OPEN_AGENT_CENTER_VALUE}>
          ＋ 연결 설정 / 테스트 열기...
        </option>
      </select>

      {verifiedCount === 0 && (
        <button
          type="button"
          className="pill warn type-micro verified-agent-empty-cta"
          onClick={onOpenAgentCenter}
          data-testid="verified-agent-empty-cta"
        >
          연결 설정 →
        </button>
      )}
    </div>
  );
};
