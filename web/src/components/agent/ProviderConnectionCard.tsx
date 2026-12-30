import React, { useEffect, useMemo, useState } from "react";
import type {
  AgentConnectionTestResultDTO,
  AgentProviderDTO,
  AgentProviderSettingsDTO,
  AgentTestConnectionRequest,
  ClientHomeInspectionDTO,
} from "../../api/schemas";
import { IconLock, IconPluginShield } from "../Icons";

export interface ProviderConnectionCardProps {
  provider: AgentProviderDTO;
  isSelectedDefault: boolean;
  workspaceDir: string;
  onTestConnection: (
    req: AgentTestConnectionRequest,
  ) => Promise<AgentConnectionTestResultDTO>;
  onSelectDefault: (providerId: string, model: string) => Promise<void>;
  onSaveProviderSettings: (
    providerId: string,
    settings: AgentProviderSettingsDTO,
  ) => Promise<void>;
  onSaveSecret: (secretKeyName: string, secretValue: string) => Promise<void>;
}

const CUSTOM_MODEL_VALUE = "__custom__";
const HF_ROUTER_URL = "https://router.huggingface.co/v1";
const HF_LOCAL_URL = "http://127.0.0.1:8000/v1";

function secretPlaceholderForKey(secretKeyName: string): string {
  switch (secretKeyName) {
    case "anthropic_api_key":
      return "sk-ant-... (OS Keychain에만 저장)";
    case "openai_api_key":
      return "sk-... (OS Keychain에만 저장)";
    case "huggingface_token":
      return "hf_... (OS Keychain에만 저장)";
    default:
      return "API 토큰 입력 (OS Keychain에만 저장)";
  }
}

function initialModelForProvider(provider: AgentProviderDTO): string {
  if (provider.verified && provider.verifiedModel?.trim()) {
    return provider.verifiedModel.trim();
  }
  if (provider.defaultModel.trim()) {
    return provider.defaultModel.trim();
  }
  return provider.recommendedModels[0]?.id ?? "";
}

export const ProviderConnectionCard: React.FC<ProviderConnectionCardProps> = ({
  provider,
  isSelectedDefault,
  workspaceDir,
  onTestConnection,
  onSelectDefault,
  onSaveProviderSettings,
  onSaveSecret,
}) => {
  const initialModel = initialModelForProvider(provider);
  const [selectedModel, setSelectedModel] = useState<string>(initialModel);
  const [customModelMode, setCustomModelMode] = useState<boolean>(
    () =>
      initialModel.length > 0 &&
      !provider.recommendedModels.some((m) => m.id === initialModel),
  );
  const [binaryDraft, setBinaryDraft] = useState<string>(
    provider.binaryPath || "",
  );
  const [clientHomeDraft, setClientHomeDraft] = useState<string>(
    provider.clientConfigDir || provider.defaultClientConfigDir || "",
  );
  const [baseUrlDraft, setBaseUrlDraft] = useState<string>(
    provider.baseUrl || provider.defaultBaseUrl || "",
  );
  const [endpointMode, setEndpointMode] = useState<string>(
    provider.endpointMode || "",
  );
  // N-08: Never initialize password input from any persisted value; clear on unmount.
  const [secretDraft, setSecretDraft] = useState<string>("");

  const [testing, setTesting] = useState<boolean>(false);
  const [savingSettings, setSavingSettings] = useState<boolean>(false);
  const [savingSecret, setSavingSecret] = useState<boolean>(false);
  const [selectingDefault, setSelectingDefault] = useState<boolean>(false);
  const [latestTest, setLatestTest] =
    useState<AgentConnectionTestResultDTO | null>(null);
  const [notice, setNotice] = useState<{
    kind: "pass" | "warn" | "fail";
    text: string;
  } | null>(null);

  useEffect(() => {
    setBinaryDraft(provider.binaryPath || "");
  }, [provider.binaryPath]);

  useEffect(() => {
    setClientHomeDraft(
      provider.clientConfigDir || provider.defaultClientConfigDir || "",
    );
  }, [provider.clientConfigDir, provider.defaultClientConfigDir]);

  useEffect(() => {
    setBaseUrlDraft(provider.baseUrl || provider.defaultBaseUrl || "");
  }, [provider.baseUrl, provider.defaultBaseUrl]);

  useEffect(() => {
    setEndpointMode(provider.endpointMode || "");
  }, [provider.endpointMode]);

  // N-08: Clear sensitive secret draft on unmount or provider change.
  useEffect(() => {
    return () => {
      setSecretDraft("");
    };
  }, [provider.id]);

  // Clear stale inline test state whenever the backend config fingerprint changes
  // (e.g., workspaceDir, Keychain secret, or endpoint updated).
  useEffect(() => {
    setLatestTest((prev) => {
      if (!prev) return null;
      if (
        prev.configFingerprint &&
        provider.configFingerprint &&
        prev.configFingerprint !== provider.configFingerprint
      ) {
        return null;
      }
      return prev;
    });
  }, [provider.configFingerprint]);

  const isKnownModel = useMemo(
    () => provider.recommendedModels.some((m) => m.id === selectedModel),
    [provider.recommendedModels, selectedModel],
  );

  const showCustomModelInput = customModelMode || (!isKnownModel && selectedModel.length > 0);
  const effectiveModel = selectedModel.trim();

  const latestTestMatches = Boolean(
    latestTest?.verified &&
      (!latestTest.configFingerprint ||
        !provider.configFingerprint ||
        latestTest.configFingerprint === provider.configFingerprint),
  );
  const isVerified = provider.verified || latestTestMatches;
  const verifiedModelDisplay =
    latestTestMatches && latestTest
      ? latestTest.answeredModel || latestTest.model
      : provider.verifiedModel || provider.defaultModel;
  const verifiedLatencyDisplay =
    latestTestMatches && latestTest
      ? latestTest.latencyMs
      : provider.verifiedLatencyMs;

  const clientHomeInspection: ClientHomeInspectionDTO | undefined =
    latestTest?.clientHome ?? provider.clientHome;

  const statusDotClass = isVerified
    ? "dot dot-pass"
    : provider.available
      ? "dot dot-warn"
      : "dot dot-fail";

  const handleTest = async () => {
    setTesting(true);
    setNotice(null);
    const req: AgentTestConnectionRequest = {
      providerId: provider.id,
      ...(effectiveModel ? { model: effectiveModel } : {}),
      ...(provider.category === "client" && binaryDraft.trim()
        ? { binaryPath: binaryDraft.trim() }
        : {}),
      ...(provider.category === "client" && clientHomeDraft.trim()
        ? { clientConfigDir: clientHomeDraft.trim() }
        : {}),
      ...(provider.category === "api" &&
      provider.supportsCustomEndpoint &&
      baseUrlDraft.trim()
        ? { baseUrl: baseUrlDraft.trim() }
        : {}),
      ...(provider.category === "api" &&
      provider.id === "huggingface" &&
      endpointMode.trim()
        ? { endpointMode: endpointMode.trim() }
        : {}),
      ...(workspaceDir.trim() ? { workspaceDir: workspaceDir.trim() } : {}),
    };

    try {
      const result = await onTestConnection(req);
      setLatestTest(result);
    } catch (err) {
      const message =
        err instanceof Error
          ? err.message
          : "연결 테스트 요청 중 오류가 발생했습니다.";
      setLatestTest({
        ok: false,
        providerId: provider.id,
        category: provider.category,
        model: effectiveModel,
        answeredModel: "",
        version: provider.version,
        latencyMs: 0,
        replyPreview: "",
        verified: false,
        error: message,
        remediation:
          provider.remediation ||
          provider.authHint ||
          "설치 경로, Endpoint URL 또는 인증 상태를 확인한 뒤 다시 테스트하세요.",
      });
    } finally {
      setTesting(false);
    }
  };

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingSettings(true);
    setNotice(null);
    const settings: AgentProviderSettingsDTO = {};
    if (provider.category === "client") {
      if (binaryDraft.trim()) {
        settings.binaryPath = binaryDraft.trim();
      }
      if (clientHomeDraft.trim()) {
        settings.clientConfigDir = clientHomeDraft.trim();
      }
    } else if (provider.supportsCustomEndpoint) {
      if (baseUrlDraft.trim()) {
        settings.baseUrl = baseUrlDraft.trim();
      }
      if (provider.id === "huggingface" && endpointMode.trim()) {
        settings.endpointMode = endpointMode.trim();
      }
    }
    if (effectiveModel) {
      settings.defaultModel = effectiveModel;
    }

    try {
      await onSaveProviderSettings(provider.id, settings);
      setLatestTest(null);
      setNotice({
        kind: "pass",
        text: "설정을 저장했습니다. 변경 사항 반영을 위해 연결 테스트를 다시 실행하세요.",
      });
    } catch (err) {
      setNotice({
        kind: "fail",
        text: err instanceof Error ? err.message : "설정 저장에 실패했습니다.",
      });
    } finally {
      setSavingSettings(false);
    }
  };

  const handleSaveSecretSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!provider.secretKeyName) return;
    const rawValue = secretDraft.trim();
    if (!rawValue) return;

    // N-08: Clear secret input draft immediately before awaiting async Keychain call.
    setSecretDraft("");
    setSavingSecret(true);
    setNotice(null);
    try {
      await onSaveSecret(provider.secretKeyName, rawValue);
      setLatestTest(null);
      setNotice({
        kind: "pass",
        text: `${provider.secretKeyName}를 OS Keychain에 저장했습니다 (값은 디스크나 UI에 저장되지 않습니다). 연결 테스트로 검증해 주세요.`,
      });
    } catch (err) {
      setNotice({
        kind: "fail",
        text:
          err instanceof Error ? err.message : "Keychain 저장에 실패했습니다.",
      });
    } finally {
      setSavingSecret(false);
    }
  };

  const handleSelectAsDefault = async () => {
    if (!isVerified) return;
    setSelectingDefault(true);
    setNotice(null);
    try {
      await onSelectDefault(provider.id, effectiveModel);
      setNotice({
        kind: "pass",
        text: `${provider.name} (${effectiveModel || "default"})을 기본 에이전트로 설정했습니다.`,
      });
    } catch (err) {
      setNotice({
        kind: "fail",
        text:
          err instanceof Error
            ? err.message
            : "기본 에이전트 선택에 실패했습니다.",
      });
    } finally {
      setSelectingDefault(false);
    }
  };

  const isHuggingFace = provider.id === "huggingface";
  const isRouterPresetActive = baseUrlDraft.trim() === HF_ROUTER_URL;
  const isLocalPresetActive = baseUrlDraft.trim() === HF_LOCAL_URL;

  return (
    <article
      className={`runner-card agent-provider-card${isSelectedDefault ? " active" : ""}${isVerified ? " verified" : ""}`}
      data-testid={`agent-provider-card-${provider.id}`}
    >
      <div className="runner-card-head">
        <div className="row minw-0">
          <span
            className={statusDotClass}
            aria-label={
              isVerified
                ? "연결 검증됨"
                : provider.available
                  ? "미검증"
                  : "미탐지"
            }
          />
          <span className="pill mono type-micro">#{provider.priority}</span>
          <h3 className="type-heading">{provider.name}</h3>
          <span className="mono type-micro muted">{provider.id}</span>
          <span className="pill mono type-micro">
            {provider.category === "client" ? "Client CLI" : "LLM API"}
          </span>
          {isSelectedDefault && (
            <span className="pill type-micro">기본 사용 중</span>
          )}
        </div>

        <div className="row">
          {provider.loopbackOnly && (
            <span className="pill mono type-micro">127.0.0.1</span>
          )}
          <span
            className={`pill type-micro agent-verified-badge ${
              isVerified ? "pass" : "warn"
            }`}
            data-testid={`agent-verified-badge-${provider.id}`}
          >
            <span
              className={`dot ${isVerified ? "dot-pass" : "dot-warn"}`}
            />
            <span>
              {isVerified
                ? `연결 검증됨 (Verified)${
                    verifiedModelDisplay ? ` · ${verifiedModelDisplay}` : ""
                  }${
                    typeof verifiedLatencyDisplay === "number" &&
                    verifiedLatencyDisplay > 0
                      ? ` · ${Math.round(verifiedLatencyDisplay)}ms`
                      : ""
                  }`
                : "미검증 · 테스트 필요"}
            </span>
          </span>
        </div>
      </div>

      <div className="stack-xs">
        <p className="prose">{provider.description}</p>
        <div className="row-between type-micro mono muted">
          <span>
            {provider.version
              ? `버전: ${provider.version}`
              : provider.available
                ? "탐지됨"
                : "미탐지"}
            {provider.resolvedPath ? ` · 경로: ${provider.resolvedPath}` : ""}
          </span>
          {provider.authHint && <span>{provider.authHint}</span>}
        </div>
      </div>

      {provider.category === "client" && (
        <form
          className="agent-provider-section stack-xs"
          onSubmit={(e) => void handleSaveSettings(e)}
        >
          <div className="agent-field-grid">
            <div className="stack-xs minw-0">
              <label
                htmlFor={`agent-binary-input-${provider.id}`}
                className="type-micro muted"
              >
                CLI 바이너리 경로 (Binary Path)
              </label>
              <input
                id={`agent-binary-input-${provider.id}`}
                type="text"
                className="input-control mono"
                placeholder={provider.defaultBinary || provider.id}
                value={binaryDraft}
                onChange={(e) => setBinaryDraft(e.target.value)}
                data-testid={`agent-binary-input-${provider.id}`}
              />
            </div>

            <div className="stack-xs minw-0">
              <label
                htmlFor={`agent-client-home-input-${provider.id}`}
                className="type-micro muted"
              >
                에이전트 설정 홈 (Client Home)
              </label>
              <input
                id={`agent-client-home-input-${provider.id}`}
                type="text"
                className="input-control mono"
                placeholder={provider.defaultClientConfigDir}
                value={clientHomeDraft}
                onChange={(e) => setClientHomeDraft(e.target.value)}
                data-testid={`agent-client-home-input-${provider.id}`}
              />
            </div>
          </div>

          <div className="row-between">
            <span className="type-micro muted">
              Client Home은 읽기 전용으로 지침 파일·Skills·Plugins만 점검합니다
              (워크스페이스 <code>{workspaceDir || "~/.zoorompt"}</code>와 분리).
            </span>
            <button
              type="submit"
              className="btn btn-secondary btn-sm"
              disabled={savingSettings}
            >
              <span>{savingSettings ? "저장 중..." : "경로 설정 저장"}</span>
            </button>
          </div>

          {clientHomeInspection && (
            <div
              className="client-home-chips row"
              data-testid={`agent-client-home-status-${provider.id}`}
            >
              <span
                className={`pill mono type-micro ${
                  clientHomeInspection.exists && clientHomeInspection.readable
                    ? "pass"
                    : "warn"
                }`}
              >
                <IconPluginShield size={12} />
                <span>
                  {clientHomeInspection.configuredPath ||
                    provider.defaultClientConfigDir}
                  {clientHomeInspection.exists ? " 감지됨" : " 미존재"}
                </span>
              </span>

              {clientHomeInspection.instructionFiles.length > 0 ? (
                clientHomeInspection.instructionFiles.map((fileName) => (
                  <span
                    key={fileName}
                    className="pill mono type-micro pass"
                  >
                    {fileName}
                  </span>
                ))
              ) : (
                <span className="pill mono type-micro muted">
                  지침 파일 없음
                </span>
              )}

              <span className="pill mono type-micro">
                Skills {clientHomeInspection.skillsCount}
              </span>
              <span className="pill mono type-micro">
                Plugins {clientHomeInspection.pluginsCount}
              </span>
              {clientHomeInspection.statusNote && (
                <span className="type-micro muted">
                  {clientHomeInspection.statusNote}
                </span>
              )}
            </div>
          )}
        </form>
      )}

      {provider.category === "api" && (
        <div className="agent-provider-section stack-xs">
          {provider.supportsCustomEndpoint && (
            <form
              className="stack-xs"
              onSubmit={(e) => void handleSaveSettings(e)}
            >
              {isHuggingFace && (
                <div
                  className="row agent-preset-chips"
                  role="group"
                  aria-label="HuggingFace 엔드포인트 프리셋"
                >
                  <span className="type-micro muted">빠른 프리셋:</span>
                  <button
                    type="button"
                    className={`runner-model-chip${
                      isRouterPresetActive ? " selected" : ""
                    }`}
                    aria-pressed={isRouterPresetActive}
                    onClick={() => {
                      setBaseUrlDraft(HF_ROUTER_URL);
                      setEndpointMode("router");
                    }}
                    data-testid="hf-preset-router"
                  >
                    HF Router (원격)
                  </button>
                  <button
                    type="button"
                    className={`runner-model-chip${
                      isLocalPresetActive ? " selected" : ""
                    }`}
                    aria-pressed={isLocalPresetActive}
                    onClick={() => {
                      setBaseUrlDraft(HF_LOCAL_URL);
                      setEndpointMode("local_openai");
                    }}
                    data-testid="hf-preset-local"
                  >
                    로컬 TGI/vLLM (127.0.0.1)
                  </button>
                </div>
              )}

              <div className="row">
                <label
                  htmlFor={`agent-baseurl-input-${provider.id}`}
                  className="type-micro muted"
                >
                  Base URL
                </label>
                <input
                  id={`agent-baseurl-input-${provider.id}`}
                  type="text"
                  className="input-control mono"
                  placeholder={provider.defaultBaseUrl}
                  value={baseUrlDraft}
                  onChange={(e) => setBaseUrlDraft(e.target.value)}
                  data-testid={`agent-baseurl-input-${provider.id}`}
                />
                <button
                  type="submit"
                  className="btn btn-secondary btn-sm"
                  disabled={savingSettings}
                >
                  <span>
                    {savingSettings ? "저장 중..." : "Endpoint 저장"}
                  </span>
                </button>
              </div>
            </form>
          )}

          {provider.secretKeyName && (
            <form
              className="row agent-secret-row"
              onSubmit={(e) => void handleSaveSecretSubmit(e)}
            >
              <span
                className={`pill type-micro ${
                  provider.secretConfigured ? "pass" : "warn"
                }`}
              >
                <IconLock size={12} />
                <span>
                  {provider.secretKeyName}:{" "}
                  {provider.secretConfigured ? "Keychain 등록됨" : "미등록"}
                </span>
              </span>
              <label
                htmlFor={`agent-secret-input-${provider.id}`}
                className="sr-only"
              >
                {provider.name} {provider.secretKeyName}
              </label>
              <input
                id={`agent-secret-input-${provider.id}`}
                type="password"
                autoComplete="off"
                className="input-control mono"
                placeholder={secretPlaceholderForKey(provider.secretKeyName)}
                value={secretDraft}
                onChange={(e) => setSecretDraft(e.target.value)}
                data-testid={`agent-secret-input-${provider.id}`}
              />
              <button
                type="submit"
                className="btn btn-secondary btn-sm"
                disabled={savingSecret || secretDraft.trim().length === 0}
                data-testid={`agent-secret-save-${provider.id}`}
              >
                <span>
                  {savingSecret ? "저장 중..." : "Keychain에 저장"}
                </span>
              </button>
            </form>
          )}
        </div>
      )}

      <div className="agent-provider-footer row-between">
        <div className="row minw-0 agent-model-picker">
          <label
            htmlFor={`agent-model-select-${provider.id}`}
            className="type-micro muted"
          >
            모델
          </label>
          <select
            id={`agent-model-select-${provider.id}`}
            className="select-control mono"
            value={showCustomModelInput ? CUSTOM_MODEL_VALUE : selectedModel}
            onChange={(e) => {
              const val = e.target.value;
              if (val === CUSTOM_MODEL_VALUE) {
                setCustomModelMode(true);
                return;
              }
              setCustomModelMode(false);
              setSelectedModel(val);
            }}
            data-testid={`agent-model-select-${provider.id}`}
          >
            {provider.recommendedModels.map((m) => (
              <option key={m.id} value={m.id}>
                {m.label} ({m.id}){m.recommended ? " ★" : ""}
              </option>
            ))}
            <option value={CUSTOM_MODEL_VALUE}>직접 입력 (Custom)...</option>
          </select>

          {showCustomModelInput && (
            <input
              type="text"
              className="input-control mono agent-model-custom-input"
              aria-label={`${provider.name} 커스텀 모델 ID`}
              placeholder="예: Qwen/Qwen2.5-72B-Instruct"
              value={selectedModel}
              onChange={(e) => setSelectedModel(e.target.value)}
              data-testid={`agent-model-custom-${provider.id}`}
            />
          )}
        </div>

        <div className="row">
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            disabled={testing}
            onClick={() => void handleTest()}
            data-testid={`agent-test-btn-${provider.id}`}
          >
            <span>
              {testing ? "연결 테스트 중..." : "연결 테스트 (Test Connection)"}
            </span>
          </button>
          <button
            type="button"
            className="btn btn-primary btn-sm"
            disabled={!isVerified || selectingDefault}
            title={
              isVerified
                ? "검증된 이 에이전트를 기본값으로 선택합니다"
                : "연결 테스트(Test Connection)를 통과한 뒤 선택할 수 있습니다"
            }
            onClick={() => void handleSelectAsDefault()}
            data-testid={`agent-use-btn-${provider.id}`}
          >
            <span>
              {selectingDefault ? "적용 중..." : "기본 에이전트로 선택"}
            </span>
          </button>
        </div>
      </div>

      {latestTest && (
        <div
          className={`runner-test-result ${latestTest.ok ? "pass" : "fail"}`}
          role="status"
          data-testid={`agent-test-result-${provider.id}`}
        >
          {latestTest.ok ? (
            <div className="stack-xs">
              <div className="runner-test-status-row mono type-micro">
                <span className="dot dot-pass" />
                <strong>
                  PASS · 응답 모델:{" "}
                  {latestTest.answeredModel || latestTest.model} ·{" "}
                  {Math.round(latestTest.latencyMs)}ms
                </strong>
              </div>
              {latestTest.replyPreview && (
                <p className="prose mono type-micro">
                  &ldquo;{latestTest.replyPreview}&rdquo;
                </p>
              )}
            </div>
          ) : (
            <div className="stack-xs">
              <div className="runner-test-status-row mono type-micro">
                <span className="dot dot-fail" />
                <strong>
                  FAIL ·{" "}
                  {latestTest.error || "에이전트 연결 테스트에 실패했습니다."}
                </strong>
              </div>
              {latestTest.remediation && (
                <p className="prose type-micro">
                  조치 방법: {latestTest.remediation}
                </p>
              )}
            </div>
          )}
        </div>
      )}

      {notice && (
        <div className={`banner-notice ${notice.kind}`} role="status">
          {notice.text}
        </div>
      )}
    </article>
  );
};
