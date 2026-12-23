package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/api"
	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
	"github.com/0xmhha/zoorompt/internal/webui"
)

// RuntimeOptions configures the unified zoorompt local workbench DI container.
type RuntimeOptions struct {
	DataDir          string
	Concurrency      int
	Keychain         osx.Keychain // optional override (e.g., secrets.NewMemoryKeychain in tests)
	DisableOSSandbox bool
	StartProxy       bool
}

// AppRuntime owns all initialized layers (L1–L4) and provides clean lifecycle teardown.
type AppRuntime struct {
	DataDir  string
	Store    *store.Store
	Secrets  *secrets.Store
	Gate     *egress.Gate
	Proxy    *capture.Proxy
	Runners  *runners.Registry
	Plugins  *plugins.Host
	Engine   *engine.Engine
	Tutorial *tutorial.Manager
	Server   *api.Server
	Cleaned  []string
}

// NewAppRuntime initializes the full local-first stack strictly outside git (N-07).
func NewAppRuntime(ctx context.Context, opts RuntimeOptions) (*AppRuntime, error) {
	if strings.TrimSpace(opts.DataDir) == "" {
		def, err := osx.DefaultDataDir()
		if err != nil {
			return nil, fmt.Errorf("resolve default data dir: %w", err)
		}
		opts.DataDir = def
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 2
	}

	st, err := store.Open(opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	closeStore := true
	defer func() {
		if closeStore {
			_ = st.Close()
		}
	}()

	// INF-04 crash-recovery hygiene: clean any orphaned runs/slot-* unread on startup.
	cleaned, _ := osx.CleanupOrphanSlots(opts.DataDir)

	// Seed default data-only analysis lenses idempotently (F-20).
	_ = analyse.EnsureDefaultLenses(ctx, st)

	kc := opts.Keychain
	if kc == nil {
		if dkc, kcErr := osx.NewDefaultKeychain(); kcErr == nil {
			kc = dkc
		} else {
			kc = secrets.NewMemoryKeychain()
		}
	}
	sec := secrets.NewStore(kc, "")
	gate := egress.NewGate(st, nil, nil)

	var proxy *capture.Proxy
	if opts.StartProxy {
		p, pErr := capture.NewProxy(st, gate, sec, false)
		if pErr != nil {
			return nil, fmt.Errorf("init capture proxy: %w", pErr)
		}
		if _, sErr := p.Start(); sErr != nil {
			return nil, fmt.Errorf("start capture proxy: %w", sErr)
		}
		proxy = p
	}

	reg := runners.NewDefaultRegistry(runners.DefaultRegistryConfig{
		Store:   st,
		Gate:    gate,
		Secrets: sec,
		Proxy:   proxy,
	})

	router := &directModelRouter{registry: reg}

	pluginHost := plugins.NewHost(plugins.HostConfig{
		DataDir:          opts.DataDir,
		Store:            st,
		Gate:             gate,
		LLM:              pluginLLMAdapter{router: router},
		DisableOSSandbox: opts.DisableOSSandbox,
	})
	// Wire fail-closed local redactor plugin adapter into the single egress gate (D-12, QA1-M01, SEC-02).
	gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}

	eng, err := engine.New(engine.Config{
		Store:       st,
		Gate:        gate,
		Runners:     reg,
		Proxy:       proxy,
		Plugins:     pluginHost,
		LLM:         gradeLLMAdapter{router: router},
		DataDir:     opts.DataDir,
		Concurrency: opts.Concurrency,
	})
	if err != nil {
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init engine: %w", err)
	}

	tutMgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: filepath.Join(opts.DataDir, "workshops"),
	})
	if err != nil {
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init tutorial manager: %w", err)
	}

	staticFS, err := webui.DistFS()
	if err != nil {
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("mount embedded webui: %w", err)
	}

	ghClient := publish.NewHTTPGitHubClient(sec, "")

	srv, err := api.NewServer(api.Dependencies{
		Store:         st,
		Gate:          gate,
		Secrets:       sec,
		Runners:       reg,
		Engine:        eng,
		Plugins:       pluginHost,
		PluginInvoker: pluginHost,
		Tutorial:      tutMgr,
		ReviewLLM:     reviewLLMAdapter{router: router},
		AnalyseLLM:    analyseLLMAdapter{router: router},
		GitHubClient:  ghClient,
		DataDir:       opts.DataDir,
		Version:       Version,
		StaticFS:      staticFS,
	})
	if err != nil {
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init api server: %w", err)
	}

	closeStore = false
	return &AppRuntime{
		DataDir:  opts.DataDir,
		Store:    st,
		Secrets:  sec,
		Gate:     gate,
		Proxy:    proxy,
		Runners:  reg,
		Plugins:  pluginHost,
		Engine:   eng,
		Tutorial: tutMgr,
		Server:   srv,
		Cleaned:  cleaned,
	}, nil
}

// Close tears down active runs, API server, plugin host, capture proxy, and SQLite cleanly.
func (r *AppRuntime) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if r.Engine != nil {
		_ = r.Engine.EmergencyStopAll(ctx)
	}
	var firstErr error
	if r.Server != nil {
		if err := r.Server.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Plugins != nil {
		if err := r.Plugins.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Proxy != nil {
		if err := r.Proxy.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Store != nil {
		if err := r.Store.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// --- Thin DI Adapters Bridging runners.DirectModelClient to Consumer-Owned LLMCompleters ---

type directModelRouter struct {
	registry *runners.Registry
}

func (d *directModelRouter) complete(ctx context.Context, provider string, req runners.DirectRequest) (runners.DirectResponse, error) {
	if d == nil || d.registry == nil {
		return runners.DirectResponse{}, fmt.Errorf("runner registry not configured")
	}
	name := resolveDirectRunnerName(provider, req.Model)
	r, ok := d.registry.Get(name)
	if !ok {
		return runners.DirectResponse{}, fmt.Errorf("%w: %s", runners.ErrRunnerNotFound, name)
	}
	client, ok := r.(runners.DirectModelClient)
	if !ok {
		return runners.DirectResponse{}, fmt.Errorf("runner %q does not support direct zero-tool completions", name)
	}
	return client.Complete(ctx, req)
}

func resolveDirectRunnerName(provider, model string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case p == "ollama" || p == "local" || strings.HasPrefix(m, "llama") || strings.HasPrefix(m, "qwen") || strings.HasPrefix(m, "mistral") || strings.HasPrefix(m, "deepseek"):
		return runners.RunnerOllama
	case p == "openai" || strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
		return runners.RunnerOpenAI
	default:
		return runners.RunnerClaudeAPI
	}
}

type gradeLLMAdapter struct{ router *directModelRouter }

func (a gradeLLMAdapter) Complete(ctx context.Context, req grade.LLMRequest) (grade.LLMResponse, error) {
	msgs := make([]runners.DirectMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		msgs = append(msgs, runners.DirectMessage{Role: m.Role, Content: m.Content})
	}
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		SystemPrompt:  req.SystemPrompt,
		Messages:      msgs,
		MaxTokens:     req.MaxTokens,
		JSONMode:      req.JSONMode,
		Purpose:       egress.PurposeJudge,
		PreAuthorized: true, // internal/grade already enforced egress Rows 3-6 + D-12 + audit
	})
	if err != nil {
		return grade.LLMResponse{}, err
	}
	return grade.LLMResponse{
		Text:      resp.Text,
		Model:     resp.AnsweredModel,
		TokensIn:  int(resp.TokensIn),
		TokensOut: int(resp.TokensOut),
		CostUSD:   resp.CostUSD,
	}, nil
}

type reviewLLMAdapter struct{ router *directModelRouter }

func (a reviewLLMAdapter) Complete(ctx context.Context, req review.LLMRequest) (review.LLMResponse, error) {
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		SystemPrompt:  req.SystemPrompt,
		UserPrompt:    req.UserPrompt,
		MaxTokens:     req.MaxTokens,
		JSONMode:      req.JSONMode,
		Purpose:       egress.PurposeReview,
		DataClass:     req.DataClass,
		MaxCostUSD:    req.MaxCostUSD,
		PreAuthorized: true, // internal/review already enforced egress Rows 7-8 + audit
	})
	if err != nil {
		return review.LLMResponse{}, err
	}
	return review.LLMResponse{
		Text:          resp.Text,
		AnsweredModel: resp.AnsweredModel,
		TokensIn:      resp.TokensIn,
		TokensOut:     resp.TokensOut,
		CostUSD:       resp.CostUSD,
	}, nil
}

type analyseLLMAdapter struct{ router *directModelRouter }

func (a analyseLLMAdapter) Complete(ctx context.Context, req analyse.LLMRequest) (analyse.LLMResponse, error) {
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		SystemPrompt:  req.SystemPrompt,
		UserPrompt:    req.UserPrompt,
		MaxTokens:     req.MaxTokens,
		JSONMode:      req.JSONMode,
		Purpose:       egress.PurposeAnalyse,
		DataClass:     req.DataClass,
		MaxCostUSD:    req.MaxCostUSD,
		PreAuthorized: true, // internal/analyse already enforced egress Rows 9-10 + D-12 + audit
	})
	if err != nil {
		return analyse.LLMResponse{}, err
	}
	return analyse.LLMResponse{
		Text:          resp.Text,
		AnsweredModel: resp.AnsweredModel,
		TokensIn:      resp.TokensIn,
		TokensOut:     resp.TokensOut,
		CostUSD:       resp.CostUSD,
	}, nil
}

type pluginLLMAdapter struct{ router *directModelRouter }

func (a pluginLLMAdapter) Complete(ctx context.Context, req plugins.LLMRequest) (plugins.LLMResponse, error) {
	msgs := make([]runners.DirectMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		msgs = append(msgs, runners.DirectMessage{Role: m.Role, Content: m.Content})
	}
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		Messages:      msgs,
		MaxTokens:     req.MaxTokens,
		PreAuthorized: true, // internal/plugins Host already enforced host-derived egress Rows 3-11 + audit
	})
	if err != nil {
		return plugins.LLMResponse{}, err
	}
	return plugins.LLMResponse{
		Text:      resp.Text,
		Model:     resp.AnsweredModel,
		TokensIn:  int(resp.TokensIn),
		TokensOut: int(resp.TokensOut),
		CostUSD:   resp.CostUSD,
	}, nil
}
