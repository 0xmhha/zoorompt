import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type {
  AgentConfigDTO,
  AgentProviderDTO,
  WorkspaceCheckResultDTO,
} from "../../api/schemas";
import {
  AgentCenterModal,
  OPEN_AGENT_CENTER_VALUE,
  ProviderConnectionCard,
  VerifiedAgentSelector,
  WorkspaceConfigBar,
} from "./index";

function makeProvider(
  overrides: Partial<AgentProviderDTO> & Pick<AgentProviderDTO, "id" | "name" | "category">,
): AgentProviderDTO {
  return {
    priority: 1,
    description: `${overrides.name} provider`,
    available: true,
    version: "1.0.0",
    resolvedPath: "",
    authReady: true,
    authKind: overrides.category === "client" ? "cli_session" : "api_key",
    authHint: "",
    authModes: [],
    secretKeyName: "",
    secretConfigured: false,
    defaultModel: "default-model",
    recommendedModels: [
      {
        id: "default-model",
        label: "Default Model",
        tier: "standard",
        recommended: true,
      },
    ],
    supportsHarness: overrides.category === "client",
    supportsControlled: true,
    supportsCustomEndpoint: overrides.category === "api",
    loopbackOnly: false,
    binaryPath: "",
    defaultBinary: overrides.category === "client" ? overrides.id : "",
    clientConfigDir: "",
    defaultClientConfigDir: "",
    baseUrl: "",
    defaultBaseUrl: "",
    endpointMode: "",
    verified: false,
    configFingerprint: "fp-test-0001",
    ...overrides,
  };
}

const CLAUDE_CODE_VERIFIED = makeProvider({
  id: "claudecode",
  name: "Claude Code",
  category: "client",
  priority: 1,
  resolvedPath: "/Users/dev/.local/bin/claude",
  defaultBinary: "claude",
  clientConfigDir: "~/.claude",
  defaultClientConfigDir: "~/.claude",
  defaultModel: "sonnet",
  verified: true,
  verifiedAt: "2026-12-30T01:00:00Z",
  verifiedModel: "sonnet",
  verifiedLatencyMs: 185,
  recommendedModels: [
    { id: "opus", label: "Claude Opus", tier: "flagship", recommended: true },
    { id: "sonnet", label: "Claude Sonnet", tier: "balanced", recommended: true },
  ],
  clientHome: {
    configuredPath: "~/.claude",
    resolvedPath: "/Users/dev/.claude",
    exists: true,
    readable: true,
    instructionFiles: ["CLAUDE.md"],
    skillsCount: 4,
    pluginsCount: 2,
    statusNote: "정상 감지됨",
  },
});

const CODEX_UNVERIFIED = makeProvider({
  id: "codex",
  name: "Codex CLI",
  category: "client",
  priority: 3,
  defaultBinary: "codex",
  clientConfigDir: "~/.codex",
  defaultClientConfigDir: "~/.codex",
  defaultModel: "o4-mini",
  verified: false,
  available: true,
  authReady: false,
  clientHome: {
    configuredPath: "~/.codex",
    resolvedPath: "/Users/dev/.codex",
    exists: true,
    readable: true,
    instructionFiles: ["AGENTS.md"],
    skillsCount: 1,
    pluginsCount: 0,
    statusNote: "",
  },
});

const HUGGINGFACE_VERIFIED = makeProvider({
  id: "huggingface",
  name: "HuggingFace / TGI·vLLM",
  category: "api",
  priority: 6,
  authKind: "hf_token",
  secretKeyName: "huggingface_token",
  secretConfigured: true,
  supportsCustomEndpoint: true,
  baseUrl: "https://router.huggingface.co/v1",
  defaultBaseUrl: "https://router.huggingface.co/v1",
  endpointMode: "router",
  defaultModel: "Qwen/Qwen2.5-72B-Instruct",
  verified: true,
  verifiedAt: "2026-12-30T01:05:00Z",
  verifiedModel: "Qwen/Qwen2.5-72B-Instruct",
  verifiedLatencyMs: 240,
  recommendedModels: [
    {
      id: "Qwen/Qwen2.5-72B-Instruct",
      label: "Qwen 2.5 72B Instruct",
      tier: "flagship",
      recommended: true,
    },
    {
      id: "meta-llama/Llama-3.3-70B-Instruct",
      label: "Llama 3.3 70B",
      tier: "flagship",
      recommended: true,
    },
  ],
});

const OPENAI_UNVERIFIED = makeProvider({
  id: "openai",
  name: "OpenAI API",
  category: "api",
  priority: 5,
  authKind: "api_key",
  secretKeyName: "openai_api_key",
  secretConfigured: false,
  supportsCustomEndpoint: true,
  baseUrl: "https://api.openai.com/v1",
  defaultBaseUrl: "https://api.openai.com/v1",
  defaultModel: "gpt-4.1",
  verified: false,
  authReady: false,
});

const SAMPLE_CONFIG: AgentConfigDTO = {
  defaultCategory: "client",
  defaultProviderId: "claudecode",
  defaultModel: "sonnet",
  defaultEffort: "medium",
  workspaceDir: "~/.zoorompt",
  providers: {},
  verifiedConnections: {},
  updatedAt: "2026-12-30T01:00:00Z",
};

describe("VerifiedAgentSelector (AM-UI-01 / Author Decision A1)", () => {
  it("disables all unverified providers and shows empty CTA when 0 providers are verified", () => {
    const html = renderToStaticMarkup(
      React.createElement(VerifiedAgentSelector, {
        providers: [CODEX_UNVERIFIED, OPENAI_UNVERIFIED],
        selectedProviderId: "codex",
        selectedModel: "o4-mini",
        onSelectProvider: vi.fn(),
        onOpenAgentCenter: vi.fn(),
      }),
    );

    expect(html).toContain('data-testid="verified-agent-selector"');
    expect(html).toContain('data-testid="verified-agent-select"');
    expect(html).toContain('data-testid="verified-agent-empty-cta"');
    expect(html).toContain("미연결 · 테스트 필요");

    // No verified optgroups when 0 verified
    expect(html).not.toContain('label="검증된 AI Agent Clients (Verified)"');
    expect(html).not.toContain('label="검증된 LLM APIs (Verified)"');

    // Placeholder option is disabled
    expect(html).toMatch(/<option value="" disabled=""[^>]*>미연결 · 테스트 필요<\/option>/);

    // Unverified optgroup has both options disabled
    expect(html).toContain('label="미검증 · 연결 테스트 필요 (선택 불가)"');
    expect(html).toMatch(/<option value="codex" disabled=""/);
    expect(html).toMatch(/<option value="openai" disabled=""/);

    // Bottom actionable option to open Agent Connection Center
    expect(html).toContain(`value="${OPEN_AGENT_CENTER_VALUE}"`);
    expect(html).toContain("＋ 연결 설정 / 테스트 열기...");
  });

  it("renders verified client/API optgroups enabled and unverified optgroup disabled in mixed state", () => {
    const html = renderToStaticMarkup(
      React.createElement(VerifiedAgentSelector, {
        providers: [
          CLAUDE_CODE_VERIFIED,
          CODEX_UNVERIFIED,
          HUGGINGFACE_VERIFIED,
          OPENAI_UNVERIFIED,
        ],
        selectedProviderId: "claudecode",
        selectedModel: "sonnet",
        onSelectProvider: vi.fn(),
        onOpenAgentCenter: vi.fn(),
      }),
    );

    expect(html).not.toContain('data-testid="verified-agent-empty-cta"');

    // Exact verified optgroups
    expect(html).toContain('label="검증된 AI Agent Clients (Verified)"');
    expect(html).toContain('label="검증된 LLM APIs (Verified)"');
    expect(html).toContain('label="미검증 · 연결 테스트 필요 (선택 불가)"');

    // Verified options are NOT disabled
    expect(html).toMatch(/<option value="claudecode"(?: selected="")?>Claude Code<\/option>/);
    expect(html).toMatch(/<option value="huggingface">HuggingFace \/ TGI·vLLM<\/option>/);

    // Unverified options ARE disabled
    expect(html).toMatch(/<option value="codex" disabled=""/);
    expect(html).toMatch(/<option value="openai" disabled=""/);

    // Actionable CTA option always present
    expect(html).toContain(`value="${OPEN_AGENT_CENTER_VALUE}"`);
  });
});

describe("AgentCenterModal & ProviderConnectionCard (AM-UI-02..04 / A2 / A3)", () => {
  const modalBaseProps = {
    open: true,
    providers: [
      CLAUDE_CODE_VERIFIED,
      CODEX_UNVERIFIED,
      HUGGINGFACE_VERIFIED,
      OPENAI_UNVERIFIED,
    ],
    agentConfig: SAMPLE_CONFIG,
    selectedModel: "sonnet",
    onClose: vi.fn(),
    onRefresh: vi.fn(async () => {}),
    onSaveConfig: vi.fn(async (cfg: AgentConfigDTO) => cfg),
    onTestConnection: vi.fn(async () => ({
      ok: true,
      providerId: "claudecode",
      category: "client" as const,
      model: "sonnet",
      answeredModel: "sonnet",
      version: "1.0.0",
      latencyMs: 120,
      replyPreview: "OK",
      verified: true,
    })),
    onCheckWorkspace: vi.fn(async (path: string): Promise<WorkspaceCheckResultDTO> => ({
      configuredPath: path,
      resolvedPath: "/Users/dev/.zoorompt",
      exists: true,
      writable: true,
      created: false,
      isDefault: true,
      statusNote: "ok",
    })),
    onSaveSecret: vi.fn(async () => {}),
    onSelectActiveProvider: vi.fn(),
  };

  it("renders WorkspaceConfigBar (~/.zoorompt), both tabs, and Client Home inspection chips for claudecode", () => {
    const html = renderToStaticMarkup(
      React.createElement(AgentCenterModal, {
        ...modalBaseProps,
        selectedProviderId: "claudecode",
      }),
    );

    expect(html).toContain('data-testid="agent-center-modal"');
    expect(html).toContain('data-testid="agent-verified-summary"');
    expect(html).toContain("검증된 연결 2개");

    // WorkspaceConfigBar
    expect(html).toContain('data-testid="workspace-config-bar"');
    expect(html).toContain('data-testid="workspace-dir-input"');
    expect(html).toContain('value="~/.zoorompt"');
    expect(html).toContain('data-testid="workspace-check-btn"');
    expect(html).toContain('data-testid="workspace-create-btn"');
    expect(html).toContain('data-testid="workspace-check-status"');

    // Both category tabs
    expect(html).toContain('data-testid="agent-tab-client"');
    expect(html).toContain('data-testid="agent-tab-api"');
    expect(html).toContain("AI Agent Clients (CLI)");
    expect(html).toContain("LLM API Providers");

    // Client ProviderConnectionCard for claudecode
    expect(html).toContain('data-testid="agent-provider-card-claudecode"');
    expect(html).toContain('data-testid="agent-verified-badge-claudecode"');
    expect(html).toContain("연결 검증됨 (Verified)");
    expect(html).toContain('data-testid="agent-binary-input-claudecode"');
    expect(html).toContain('data-testid="agent-client-home-input-claudecode"');
    expect(html).toContain('data-testid="agent-client-home-status-claudecode"');
    expect(html).toContain("CLAUDE.md");
    expect(html).toContain("Skills 4");
    expect(html).toContain("Plugins 2");

    // Unverified codex card has disabled Use as Default button
    expect(html).toContain('data-testid="agent-provider-card-codex"');
    expect(html).toContain("미검증 · 테스트 필요");
    expect(html).toMatch(/disabled=""[^>]*data-testid="agent-use-btn-codex"/);
  });

  it("renders HuggingFace presets, baseUrl input, and Keychain password input on API tab", () => {
    const html = renderToStaticMarkup(
      React.createElement(AgentCenterModal, {
        ...modalBaseProps,
        selectedProviderId: "huggingface",
        selectedModel: "Qwen/Qwen2.5-72B-Instruct",
      }),
    );

    expect(html).toContain('data-testid="agent-provider-card-huggingface"');
    expect(html).toContain('data-testid="hf-preset-router"');
    expect(html).toContain("HF Router (원격)");
    expect(html).toContain('data-testid="hf-preset-local"');
    expect(html).toContain("로컬 TGI/vLLM (127.0.0.1)");
    expect(html).toContain('data-testid="agent-baseurl-input-huggingface"');
    expect(html).toContain('value="https://router.huggingface.co/v1"');

    // N-08 secret input hygiene: type="password", autoComplete="off", empty initial value
    const secretInputMatch = html.match(
      /<input[^>]*data-testid="agent-secret-input-huggingface"[^>]*\/>/,
    );
    expect(secretInputMatch).not.toBeNull();
    const secretInputTag = secretInputMatch![0];
    expect(secretInputTag).toContain('type="password"');
    expect(secretInputTag).toMatch(/autocomplete="off"/i);
    expect(secretInputTag).toContain('value=""');
    expect(html).toContain('data-testid="agent-secret-save-huggingface"');
    expect(html).toContain("huggingface_token");
  });

  it("renders nothing when AgentCenterModal is closed", () => {
    const html = renderToStaticMarkup(
      React.createElement(AgentCenterModal, {
        ...modalBaseProps,
        open: false,
        selectedProviderId: "claudecode",
      }),
    );
    expect(html).toBe("");
  });
});

describe("N-10 Strict CSP compliance across all 4 atomic components (AM-UI-05)", () => {
  it("emits ZERO inline style= attributes across all rendered component states", () => {
    const snippets = [
      renderToStaticMarkup(
        React.createElement(WorkspaceConfigBar, {
          workspaceDir: "~/.zoorompt",
          onSaveWorkspaceDir: vi.fn(async () => {}),
          onCheckWorkspace: vi.fn(async () => ({
            configuredPath: "~/.zoorompt",
            resolvedPath: "/Users/dev/.zoorompt",
            exists: true,
            writable: true,
            created: false,
            isDefault: true,
            statusNote: "ok",
          })),
        }),
      ),
      renderToStaticMarkup(
        React.createElement(ProviderConnectionCard, {
          provider: CLAUDE_CODE_VERIFIED,
          isSelectedDefault: true,
          workspaceDir: "~/.zoorompt",
          onTestConnection: vi.fn(async () => ({
            ok: true,
            providerId: "claudecode",
            category: "client" as const,
            model: "sonnet",
            answeredModel: "sonnet",
            version: "1.0.0",
            latencyMs: 100,
            replyPreview: "ok",
            verified: true,
          })),
          onSelectDefault: vi.fn(async () => {}),
          onSaveProviderSettings: vi.fn(async () => {}),
          onSaveSecret: vi.fn(async () => {}),
        }),
      ),
      renderToStaticMarkup(
        React.createElement(ProviderConnectionCard, {
          provider: HUGGINGFACE_VERIFIED,
          isSelectedDefault: false,
          workspaceDir: "~/.zoorompt",
          onTestConnection: vi.fn(async () => ({
            ok: true,
            providerId: "huggingface",
            category: "api" as const,
            model: "Qwen/Qwen2.5-72B-Instruct",
            answeredModel: "Qwen/Qwen2.5-72B-Instruct",
            version: "router",
            latencyMs: 210,
            replyPreview: "ok",
            verified: true,
          })),
          onSelectDefault: vi.fn(async () => {}),
          onSaveProviderSettings: vi.fn(async () => {}),
          onSaveSecret: vi.fn(async () => {}),
        }),
      ),
      renderToStaticMarkup(
        React.createElement(AgentCenterModal, {
          open: true,
          providers: [
            CLAUDE_CODE_VERIFIED,
            CODEX_UNVERIFIED,
            HUGGINGFACE_VERIFIED,
            OPENAI_UNVERIFIED,
          ],
          agentConfig: SAMPLE_CONFIG,
          selectedProviderId: "claudecode",
          selectedModel: "sonnet",
          onClose: vi.fn(),
          onRefresh: vi.fn(async () => {}),
          onSaveConfig: vi.fn(async (cfg) => cfg),
          onTestConnection: vi.fn(async () => ({
            ok: true,
            providerId: "claudecode",
            category: "client" as const,
            model: "sonnet",
            answeredModel: "sonnet",
            version: "1.0.0",
            latencyMs: 100,
            replyPreview: "ok",
            verified: true,
          })),
          onCheckWorkspace: vi.fn(async () => ({
            configuredPath: "~/.zoorompt",
            resolvedPath: "/Users/dev/.zoorompt",
            exists: true,
            writable: true,
            created: false,
            isDefault: true,
            statusNote: "ok",
          })),
          onSaveSecret: vi.fn(async () => {}),
          onSelectActiveProvider: vi.fn(),
        }),
      ),
      renderToStaticMarkup(
        React.createElement(VerifiedAgentSelector, {
          providers: [
            CLAUDE_CODE_VERIFIED,
            CODEX_UNVERIFIED,
            HUGGINGFACE_VERIFIED,
            OPENAI_UNVERIFIED,
          ],
          selectedProviderId: "claudecode",
          selectedModel: "sonnet",
          onSelectProvider: vi.fn(),
          onOpenAgentCenter: vi.fn(),
        }),
      ),
      renderToStaticMarkup(
        React.createElement(VerifiedAgentSelector, {
          providers: [CODEX_UNVERIFIED, OPENAI_UNVERIFIED],
          selectedProviderId: "codex",
          selectedModel: "o4-mini",
          onSelectProvider: vi.fn(),
          onOpenAgentCenter: vi.fn(),
        }),
      ),
    ];

    for (const html of snippets) {
      expect(html).not.toMatch(/\bstyle=/i);
    }
  });
});
