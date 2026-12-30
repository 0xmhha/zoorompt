package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/config"
	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	defaultVersionProbeTimeout = 5 * time.Second
	defaultConnectionTimeout   = 25 * time.Second
	connectionProbePrompt      = "Reply with exactly OK."
	connectionProbeMaxTokens   = 32
	maxReplyPreviewRunes       = 120
)

type binaryPathSetter interface {
	SetBinaryPath(path string)
}

type resolvedPathGetter interface {
	ResolvedPath() string
}

// Manager is the thread-safe registry and lifecycle coordinator for local AI Agent CLI clients
// (ClaudeCodeClient, AntigravityClient, CodexClient).
type Manager struct {
	mu      sync.RWMutex
	reg     *runners.Registry
	clients map[string]contracts.AgentClient
}

// NewManager creates a Manager pre-populated with the 3 canonical CLI agent clients
// (claudecode, antigravity, codex) backed by reg.
func NewManager(reg *runners.Registry) *Manager {
	m := NewEmptyManager()
	m.reg = reg
	m.Register(NewClaudeCodeClient(reg))
	m.Register(NewAntigravityClient(reg))
	m.Register(NewCodexClient(reg))
	return m
}

// NewEmptyManager creates an empty Manager suitable for unit tests registering mock AgentClients.
func NewEmptyManager() *Manager {
	return &Manager{
		clients: make(map[string]contracts.AgentClient),
	}
}

// Register adds or replaces an AgentClient keyed by its normalized ID.
func (m *Manager) Register(c contracts.AgentClient) {
	if m == nil || c == nil {
		return
	}
	id := normalizeClientID(c.ID())
	if id == "" {
		return
	}
	m.mu.Lock()
	if m.clients == nil {
		m.clients = make(map[string]contracts.AgentClient)
	}
	m.clients[id] = c
	m.mu.Unlock()
}

// Get looks up a registered AgentClient by normalized ID.
func (m *Manager) Get(id string) (contracts.AgentClient, bool) {
	if m == nil {
		return nil, false
	}
	key := normalizeClientID(id)
	if key == "" {
		return nil, false
	}
	m.mu.RLock()
	c, ok := m.clients[key]
	m.mu.RUnlock()
	return c, ok
}

// List returns all registered AgentClients sorted deterministically by Metadata().Priority
// ascending, then ID() ascending.
func (m *Manager) List() []contracts.AgentClient {
	if m == nil {
		return []contracts.AgentClient{}
	}
	m.mu.RLock()
	out := make([]contracts.AgentClient, 0, len(m.clients))
	for _, c := range m.clients {
		out = append(out, c)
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

// ApplyBinaryOverride updates the live CLI binary override for the specified client ID
// and its underlying runners.Registry entry (when present) without restarting the server.
func (m *Manager) ApplyBinaryOverride(id, binaryPath string) {
	if m == nil {
		return
	}
	key := normalizeClientID(id)
	if key == "" {
		return
	}
	trimmedPath := expandBinaryOverride(binaryPath)

	m.mu.RLock()
	c := m.clients[key]
	reg := m.reg
	m.mu.RUnlock()

	if c != nil {
		if setter, ok := c.(binaryPathSetter); ok {
			setter.SetBinaryPath(trimmedPath)
			return
		}
	}
	if reg != nil {
		_ = reg.SetBinaryOverride(key, trimmedPath)
	}
}

func normalizeClientID(id string) string {
	return strings.ToLower(strings.TrimSpace(id))
}

func expandBinaryOverride(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "~") {
		if expanded, err := config.ExpandUserPath(trimmed); err == nil {
			return expanded
		}
	}
	return trimmed
}

func resolveBinaryForClient(defaultBinary, override string, r runners.Runner) (string, bool) {
	ov := expandBinaryOverride(override)
	if ov != "" {
		cand := runners.ResolveBinaryPath(defaultBinary, ov)
		if isExecutableFile(cand) {
			return cand, true
		}
		return cand, false
	}

	if r != nil {
		if rp, ok := r.(resolvedPathGetter); ok {
			if p := strings.TrimSpace(rp.ResolvedPath()); p != "" && isExecutableFile(p) {
				return p, true
			}
		}
	}

	cand := runners.ResolveBinaryPath(defaultBinary, "")
	if isExecutableFile(cand) {
		return cand, true
	}
	return "", false
}

func isExecutableFile(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	if !strings.ContainsRune(p, os.PathSeparator) && !strings.ContainsRune(p, '/') {
		return false
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

type clientAdapterRuntime struct {
	client          contracts.AgentClient
	resolveRunner   func() runners.Runner
	currentOverride func() string
	applyOverride   func(string)
	overrideMu      *sync.Mutex
	readyHint       string
	missingHint     string
}

func checkClientAvailability(
	ctx context.Context,
	rt clientAdapterRuntime,
	cfg contracts.ProviderSettings,
) contracts.AvailabilityStatus {
	reqOverride := expandBinaryOverride(cfg.BinaryPath)
	curOverride := expandBinaryOverride(rt.currentOverride())

	effectiveOverride := reqOverride
	if effectiveOverride == "" {
		effectiveOverride = curOverride
	}

	resolvedPath, found := rt.client.ResolveBinary(effectiveOverride)
	if reqOverride != "" && !found {
		return contracts.AvailabilityStatus{
			Available:    false,
			ResolvedPath: resolvedPath,
			AuthReady:    false,
			AuthHint:     rt.missingHint,
			Remediation:  clientProbeRemediation(rt.client.ID(), nil),
		}
	}

	if reqOverride != "" && reqOverride != curOverride && rt.applyOverride != nil {
		if rt.overrideMu != nil {
			rt.overrideMu.Lock()
			defer rt.overrideMu.Unlock()
		}
		prev := rt.currentOverride()
		rt.applyOverride(reqOverride)
		defer rt.applyOverride(prev)
	}

	r := rt.resolveRunner()
	if r == nil {
		return contracts.AvailabilityStatus{
			Available:    false,
			ResolvedPath: resolvedPath,
			AuthReady:    false,
			AuthHint:     rt.missingHint,
			Remediation:  clientProbeRemediation(rt.client.ID(), nil),
		}
	}

	verCtx, cancel := context.WithTimeout(ctx, defaultVersionProbeTimeout)
	ver, err := r.Version(verCtx)
	cancel()

	version := strings.TrimSpace(ver)
	available := err == nil && version != ""
	if resolvedPath == "" {
		if rp, ok := r.(resolvedPathGetter); ok {
			resolvedPath = strings.TrimSpace(rp.ResolvedPath())
		}
	}

	if available {
		return contracts.AvailabilityStatus{
			Available:    true,
			Version:      version,
			ResolvedPath: resolvedPath,
			AuthReady:    true,
			AuthHint:     rt.readyHint,
		}
	}

	return contracts.AvailabilityStatus{
		Available:    false,
		Version:      version,
		ResolvedPath: resolvedPath,
		AuthReady:    false,
		AuthHint:     rt.missingHint,
		Remediation:  clientProbeRemediation(rt.client.ID(), err),
	}
}

func probeClientConnection(
	ctx context.Context,
	rt clientAdapterRuntime,
	req contracts.ProbeRequest,
) (contracts.ConnectionTestResult, error) {
	start := time.Now()
	home := rt.client.InspectClientHome(ctx, req.Settings.ClientConfigDir)

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(req.Settings.DefaultModel)
	}
	if model == "" {
		model = rt.client.Metadata().DefaultModel
	}

	res := contracts.ConnectionTestResult{
		ProviderID: rt.client.ID(),
		Category:   contracts.CategoryClient,
		Model:      model,
		ClientHome: &home,
	}

	reqOverride := expandBinaryOverride(req.Settings.BinaryPath)
	curOverride := expandBinaryOverride(rt.currentOverride())

	if reqOverride != "" {
		if _, found := rt.client.ResolveBinary(reqOverride); !found {
			res.LatencyMS = time.Since(start).Milliseconds()
			res.OK = false
			res.Error = fmt.Sprintf("configured binary not found or not executable: %s", reqOverride)
			res.Remediation = clientProbeRemediation(rt.client.ID(), nil)
			return res, nil
		}
		if reqOverride != curOverride && rt.applyOverride != nil {
			if rt.overrideMu != nil {
				rt.overrideMu.Lock()
				defer rt.overrideMu.Unlock()
			}
			prev := rt.currentOverride()
			rt.applyOverride(reqOverride)
			defer rt.applyOverride(prev)
		}
	}

	r := rt.resolveRunner()
	if r == nil {
		res.LatencyMS = time.Since(start).Milliseconds()
		res.OK = false
		res.Error = fmt.Sprintf("client runner %q is not registered", rt.client.ID())
		res.Remediation = clientProbeRemediation(rt.client.ID(), nil)
		return res, nil
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultConnectionTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	verTimeout := defaultVersionProbeTimeout
	if timeout < verTimeout {
		verTimeout = timeout
	}
	verCtx, verCancel := context.WithTimeout(probeCtx, verTimeout)
	ver, verErr := r.Version(verCtx)
	verCancel()
	if verErr == nil {
		res.Version = strings.TrimSpace(ver)
	}

	if dmc, ok := r.(runners.DirectModelClient); ok {
		resp, err := dmc.Complete(probeCtx, runners.DirectRequest{
			Model:                  model,
			Effort:                 strings.TrimSpace(req.Effort),
			SystemPrompt:           "You are a connection health probe. " + connectionProbePrompt,
			UserPrompt:             connectionProbePrompt,
			MaxTokens:              connectionProbeMaxTokens,
			Purpose:                egress.PurposeReview,
			DataClass:              store.ClassShareable,
			Actor:                  "author",
			Target:                 "agent_probe:" + rt.client.ID(),
			AuthorConfirmedConsent: true,
			PreAuthorized:          true,
		})
		res.LatencyMS = time.Since(start).Milliseconds()
		if err != nil {
			res.OK = false
			res.Error = err.Error()
			res.Remediation = clientProbeRemediation(rt.client.ID(), err)
			return res, nil
		}
		res.OK = true
		res.AnsweredModel = strings.TrimSpace(resp.AnsweredModel)
		if res.AnsweredModel == "" {
			res.AnsweredModel = model
		}
		res.ReplyPreview = truncatePreview(resp.Text, maxReplyPreviewRunes)
		return res, nil
	}

	// Fallback when underlying CLI runner does not implement DirectModelClient (e.g., CodexRunner):
	// rely on the live CLI version probe.
	res.LatencyMS = time.Since(start).Milliseconds()
	if verErr != nil {
		res.OK = false
		res.Error = verErr.Error()
		res.Remediation = clientProbeRemediation(rt.client.ID(), verErr)
		return res, nil
	}
	if res.Version == "" {
		res.OK = false
		res.Error = fmt.Sprintf("%s version probe returned empty output", rt.client.ID())
		res.Remediation = clientProbeRemediation(rt.client.ID(), nil)
		return res, nil
	}

	res.OK = true
	res.AnsweredModel = model
	res.ReplyPreview = truncatePreview("CLI verified: "+res.Version, maxReplyPreviewRunes)
	return res, nil
}

func completeViaRunner(
	ctx context.Context,
	rt clientAdapterRuntime,
	req contracts.CompleteRequest,
) (contracts.CompleteResponse, error) {
	reqOverride := expandBinaryOverride(req.Settings.BinaryPath)
	curOverride := expandBinaryOverride(rt.currentOverride())

	if reqOverride != "" && reqOverride != curOverride && rt.applyOverride != nil {
		if _, found := rt.client.ResolveBinary(reqOverride); !found {
			return contracts.CompleteResponse{}, fmt.Errorf("configured binary not found or not executable: %s", reqOverride)
		}
		if rt.overrideMu != nil {
			rt.overrideMu.Lock()
			defer rt.overrideMu.Unlock()
		}
		prev := rt.currentOverride()
		rt.applyOverride(reqOverride)
		defer rt.applyOverride(prev)
	}

	r := rt.resolveRunner()
	if r == nil {
		return contracts.CompleteResponse{}, fmt.Errorf("client runner %q is not registered", rt.client.ID())
	}
	dmc, ok := r.(runners.DirectModelClient)
	if !ok {
		return contracts.CompleteResponse{}, fmt.Errorf("client %q does not support direct completion", rt.client.ID())
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(req.Settings.DefaultModel)
	}
	if model == "" {
		model = rt.client.Metadata().DefaultModel
	}

	purpose := req.Purpose
	if purpose == "" {
		purpose = egress.PurposeReview
	}
	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "author"
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		target = "agent_complete:" + rt.client.ID()
	}

	start := time.Now()
	resp, err := dmc.Complete(ctx, runners.DirectRequest{
		Model:                  model,
		Effort:                 strings.TrimSpace(req.Effort),
		SystemPrompt:           req.SystemPrompt,
		UserPrompt:             req.UserPrompt,
		MaxTokens:              req.MaxTokens,
		JSONMode:               req.JSONMode,
		Purpose:                purpose,
		DataClass:              req.DataClass,
		Actor:                  actor,
		Target:                 target,
		AuthorConfirmedConsent: req.AuthorConfirmedConsent,
		PreAuthorized:          req.PreAuthorized,
	})
	elapsedMS := time.Since(start).Milliseconds()
	if err != nil {
		return contracts.CompleteResponse{}, err
	}

	answered := strings.TrimSpace(resp.AnsweredModel)
	if answered == "" {
		answered = model
	}
	latencyMS := resp.DurationMS
	if latencyMS <= 0 {
		latencyMS = elapsedMS
	}

	return contracts.CompleteResponse{
		ProviderID:    rt.client.ID(),
		Text:          resp.Text,
		AnsweredModel: answered,
		TokensIn:      int(resp.TokensIn),
		TokensOut:     int(resp.TokensOut),
		LatencyMS:     latencyMS,
	}, nil
}

func executeViaRunner(
	ctx context.Context,
	rt clientAdapterRuntime,
	req contracts.ExecuteRequest,
) (contracts.ExecuteResponse, error) {
	reqOverride := expandBinaryOverride(req.Settings.BinaryPath)
	curOverride := expandBinaryOverride(rt.currentOverride())

	if reqOverride != "" && reqOverride != curOverride && rt.applyOverride != nil {
		if _, found := rt.client.ResolveBinary(reqOverride); !found {
			return contracts.ExecuteResponse{}, fmt.Errorf("configured binary not found or not executable: %s", reqOverride)
		}
		if rt.overrideMu != nil {
			rt.overrideMu.Lock()
			defer rt.overrideMu.Unlock()
		}
		prev := rt.currentOverride()
		rt.applyOverride(reqOverride)
		defer rt.applyOverride(prev)
	}

	r := rt.resolveRunner()
	if r == nil {
		return contracts.ExecuteResponse{}, fmt.Errorf("client runner %q is not registered", rt.client.ID())
	}

	prep, err := r.Prepare(ctx, req.Spec)
	if err != nil {
		return contracts.ExecuteResponse{}, err
	}

	sink := req.Sink
	if sink == nil {
		sink = runners.NopEventSink{}
	}
	runRes, err := r.Run(ctx, prep, sink)
	return contracts.ExecuteResponse{Result: runRes}, err
}

func truncatePreview(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= maxRunes {
		return cleaned
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

func clientProbeRemediation(providerID string, err error) string {
	if err != nil {
		msg := strings.ToLower(err.Error())
		switch {
		case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
			return "The connection probe timed out. Check network connectivity, CLI auth state, or try a faster model."
		case errors.Is(err, runners.ErrProviderKeyMissing) || strings.Contains(msg, "api key") || strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized"):
			return "Verify CLI authentication or configure a valid provider API key in Settings -> Secrets (local Keychain)."
		}
	}

	switch normalizeClientID(providerID) {
	case runners.RunnerClaudeCode:
		return "Verify `claude` is installed and authenticated (`claude --version`), or configure a custom binary path."
	case runners.RunnerAntigravity:
		return "Verify `agy` is installed and signed in (`agy --version`), or configure a custom binary path."
	case runners.RunnerCodex:
		return "Verify `codex` is installed and authenticated (`codex --version`), or configure a custom binary path."
	default:
		return "Verify the CLI binary path and authentication state, then retry the connection test."
	}
}
