package api

import (
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
)

// ManagerConfig configures AgentAPIManager (Manager) and its shared OpenAICompatClient.
type ManagerConfig struct {
	Registry  *runners.Registry
	Gate      *egress.Gate
	Secrets   *secrets.Store
	Transport http.RoundTripper
}

// Manager (AgentAPIManager) owns and resolves all registered contracts.ModelAPIProvider
// implementations in deterministic priority order.
type Manager struct {
	mu        sync.RWMutex
	providers map[string]contracts.ModelAPIProvider
	client    *OpenAICompatClient
}

// NewEmptyManager creates an empty AgentAPIManager with no pre-registered providers.
func NewEmptyManager() *Manager {
	return &Manager{
		providers: make(map[string]contracts.ModelAPIProvider),
	}
}

// NewManager constructs an AgentAPIManager pre-registered with all 4 canonical
// LLM API providers in priority order: claudeapi (4), openai (5), ollama (6), huggingface (7).
func NewManager(cfg ManagerConfig) *Manager {
	sharedClient := NewOpenAICompatClient(cfg.Gate, cfg.Secrets, cfg.Transport)
	m := &Manager{
		providers: make(map[string]contracts.ModelAPIProvider, 4),
		client:    sharedClient,
	}
	m.Register(NewAnthropicAPIProvider(cfg.Registry, cfg.Secrets))
	m.Register(NewOpenAIAPIProvider(cfg.Registry, sharedClient, cfg.Secrets))
	m.Register(NewOllamaAPIProvider(cfg.Registry, sharedClient))
	m.Register(NewHuggingFaceAPIProvider(sharedClient, cfg.Secrets))
	return m
}

// Client returns the shared OpenAICompatClient owned by the manager (may be nil on NewEmptyManager).
func (m *Manager) Client() *OpenAICompatClient {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client
}

// Register adds or replaces a contracts.ModelAPIProvider keyed by its canonical ID.
func (m *Manager) Register(p contracts.ModelAPIProvider) {
	if m == nil || p == nil {
		return
	}
	id := strings.TrimSpace(p.ID())
	if id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.providers == nil {
		m.providers = make(map[string]contracts.ModelAPIProvider)
	}
	m.providers[id] = p
}

// Get looks up a registered ModelAPIProvider by ID.
func (m *Manager) Get(id string) (contracts.ModelAPIProvider, bool) {
	if m == nil {
		return nil, false
	}
	key := strings.TrimSpace(id)
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.providers[key]
	return p, ok
}

// List returns all registered ModelAPIProviders sorted deterministically by
// Metadata().Priority ascending, then ID ascending.
func (m *Manager) List() []contracts.ModelAPIProvider {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	out := make([]contracts.ModelAPIProvider, 0, len(m.providers))
	for _, p := range m.providers {
		out = append(out, p)
	}
	m.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		pi := out[i].Metadata().Priority
		pj := out[j].Metadata().Priority
		if pi != pj {
			return pi < pj
		}
		return out[i].ID() < out[j].ID()
	})
	return out
}
