package runners

import (
	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

// DefaultRegistryConfig wires shared dependencies for all 6 compiled-in core runners (F-32, F-35, F-36, F-48).
type DefaultRegistryConfig struct {
	Store   *store.Store
	Gate    *egress.Gate
	Secrets *secrets.Store
	Proxy   *capture.Proxy

	ClaudeBinaryPath      string
	ClaudeAPIBaseURL      string
	OllamaBaseURL         string
	OllamaOpenAICompat    bool
	OpenAIBaseURL         string
	CodexBinaryPath       string
	AntigravityBinaryPath string
	OSVersion             string
}

// NewDefaultRegistry registers all 6 compiled-in core runners in deterministic display order
// for engine execution and GET /api/runners discovery:
// claudecode, claudeapi, ollama, openai, codex, antigravity.
func NewDefaultRegistry(cfg DefaultRegistryConfig) *Registry {
	reg := NewRegistry()
	reg.Register(NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath: cfg.ClaudeBinaryPath,
		Store:      cfg.Store,
		Gate:       cfg.Gate,
		Secrets:    cfg.Secrets,
		Proxy:      cfg.Proxy,
		OSVersion:  cfg.OSVersion,
	}))
	reg.Register(NewClaudeAPIRunner(ClaudeAPIConfig{
		Store:     cfg.Store,
		Gate:      cfg.Gate,
		Secrets:   cfg.Secrets,
		BaseURL:   cfg.ClaudeAPIBaseURL,
		OSVersion: cfg.OSVersion,
	}))
	reg.Register(NewOllamaRunner(OllamaConfig{
		BaseURL:         cfg.OllamaBaseURL,
		Store:           cfg.Store,
		Gate:            cfg.Gate,
		UseOpenAICompat: cfg.OllamaOpenAICompat,
		OSVersion:       cfg.OSVersion,
	}))
	reg.Register(NewOpenAIRunner(OpenAIConfig{
		Store:     cfg.Store,
		Gate:      cfg.Gate,
		Secrets:   cfg.Secrets,
		BaseURL:   cfg.OpenAIBaseURL,
		OSVersion: cfg.OSVersion,
	}))
	reg.Register(NewCodexRunner(CodexConfig{
		BinaryPath: ResolveBinaryPath("codex", cfg.CodexBinaryPath),
		Store:      cfg.Store,
		Gate:       cfg.Gate,
		Secrets:    cfg.Secrets,
		Proxy:      cfg.Proxy,
		OSVersion:  cfg.OSVersion,
	}))
	reg.Register(NewAntigravityRunner(AntigravityConfig{
		BinaryPath: cfg.AntigravityBinaryPath,
		Store:      cfg.Store,
		Gate:       cfg.Gate,
		OSVersion:  cfg.OSVersion,
	}))
	return reg
}
