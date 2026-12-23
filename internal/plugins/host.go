package plugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// HostConfig configures a Host managing external stdio JSON-RPC 2.0 plugins.
type HostConfig struct {
	DataDir          string
	Store            *store.Store
	Gate             *egress.Gate
	LLM              LLMCompleter
	HomeDir          string
	ProgressSink     ProgressSink
	LogSink          LogSink
	DisableOSSandbox bool
	MethodTimeouts   map[string]time.Duration
	RateLimits       RateLimitConfig
	CrashBackoffBase time.Duration
	Clock            func() time.Time
}

// InstallPluginRequest holds the author's approval parameters for installing or upgrading a plugin.
type InstallPluginRequest struct {
	SourceDir          string
	GitURL             string
	TrustTier          string // verified | reviewed-local | unverified (defaults to reviewed-local)
	Checklist          map[string]any
	Reviewer           string
	OverrideUnverified bool
	ApproveEscalation  bool
}

type crashTracker struct {
	timestamps   []time.Time
	backoffUntil time.Time
}

type activeTask struct {
	method             string
	dataClass          store.DataClass
	llmPurpose         egress.Purpose
	runProvider        string
	runAuthMode        string
	authorConfirmed    bool
	triggeredByEvent   bool
	allowedBlobHashes  map[string]struct{}
	mu                 sync.Mutex
	spentUSD           float64
	llmCallCount       int
	blobReadCount      int
}

type pluginProcess struct {
	installID          string
	pluginID           string
	dataClass          store.DataClass
	stateDir           string
	tempDir            string
	manifest           Manifest
	grantedPermissions Permissions

	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stderr   *os.File
	writer   *FrameWriter
	reader   *FrameReader
	logLim   *slidingWindowLimiter
	revSem   chan struct{}

	nextID atomic.Int64

	callMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan rpcMessage

	taskMu         sync.RWMutex
	active         *activeTask
	lastEventBlobs map[string]struct{}

	stateMu      sync.Mutex
	shuttingDown bool
	fatalErr     error

	done     chan struct{}
	doneOnce sync.Once
}

func (p *pluginProcess) setActiveTask(t *activeTask) {
	p.taskMu.Lock()
	p.active = t
	if t != nil {
		p.lastEventBlobs = nil
	}
	p.taskMu.Unlock()
}

func (p *pluginProcess) getActiveTask() *activeTask {
	p.taskMu.RLock()
	defer p.taskMu.RUnlock()
	return p.active
}

func (p *pluginProcess) setLastEventBlobs(hashes map[string]struct{}) {
	p.taskMu.Lock()
	p.lastEventBlobs = hashes
	p.taskMu.Unlock()
}

func (p *pluginProcess) isBlobAllowed(normHash string) bool {
	p.taskMu.RLock()
	defer p.taskMu.RUnlock()
	if p.active != nil {
		_, ok := p.active.allowedBlobHashes[normHash]
		return ok
	}
	if p.lastEventBlobs != nil {
		_, ok := p.lastEventBlobs[normHash]
		return ok
	}
	return false
}

func (p *pluginProcess) markShuttingDown() {
	p.stateMu.Lock()
	p.shuttingDown = true
	p.stateMu.Unlock()
}

func (p *pluginProcess) isShuttingDown() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.shuttingDown
}

func (p *pluginProcess) closeDone(err error) {
	p.doneOnce.Do(func() {
		p.stateMu.Lock()
		if p.fatalErr == nil {
			p.fatalErr = err
		}
		p.stateMu.Unlock()
		close(p.done)
	})
}

func (p *pluginProcess) getFatalErr() error {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.fatalErr
}

func (p *pluginProcess) isAlive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// Host orchestrates plugin installation, lifecycle, 3-layer security guard,
// data-class process isolation, and JSON-RPC 2.0 invocations.
type Host struct {
	cfg        HostConfig
	homeDir    string
	rateLimits RateLimitConfig
	clock      func() time.Time
	backoff    time.Duration

	mu          sync.Mutex
	procs       map[string]*pluginProcess
	installLock map[string]*sync.Mutex
	crashes     map[string]*crashTracker
}

// NewHost initializes a plugin Host.
func NewHost(cfg HostConfig) *Host {
	home := cfg.HomeDir
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	clk := cfg.Clock
	if clk == nil {
		clk = time.Now
	}
	backoff := cfg.CrashBackoffBase
	if backoff <= 0 {
		backoff = time.Second
	}
	return &Host{
		cfg:         cfg,
		homeDir:     home,
		rateLimits:  cfg.RateLimits.withDefaults(),
		clock:       clk,
		backoff:     backoff,
		procs:       make(map[string]*pluginProcess),
		installLock: make(map[string]*sync.Mutex),
		crashes:     make(map[string]*crashTracker),
	}
}

func (h *Host) lockForInstall(installID string) *sync.Mutex {
	h.mu.Lock()
	defer h.mu.Unlock()
	m, ok := h.installLock[installID]
	if !ok {
		m = &sync.Mutex{}
		h.installLock[installID] = m
	}
	return m
}

// InstallDirFor returns the canonical on-disk snapshot directory for an installed plugin.
func (h *Host) InstallDirFor(pluginID, installID string) string {
	return filepath.Join(h.cfg.DataDir, "plugins", safePathSegment(pluginID), "install", safePathSegment(installID))
}

// StateDirFor returns the data-class-partitioned state directory (ZOOROMPT_DATA_DIR, D-10e).
func (h *Host) StateDirFor(pluginID string, dataClass store.DataClass) string {
	return filepath.Join(h.cfg.DataDir, "plugins", safePathSegment(pluginID), "state", string(dataClass))
}

// ScanInstall runs the Layer 1 Install Guard scanner against a candidate plugin source.
func (h *Host) ScanInstall(sourceDir, gitURL string) (ScanReport, error) {
	return ScanPluginSource(sourceDir, gitURL, h.homeDir)
}

// InstallPlugin runs Layer 1 Install Guard, validates trust tier and upgrade escalations,
// copies the snapshot immutably to <data>/plugins/<id>/install/<install_id>, locks tree_sha256,
// and records plugin + plugin_review + plugin_event + audit rows (F-28, F-49, D-17, D-18).
func (h *Host) InstallPlugin(ctx context.Context, req InstallPluginRequest) (store.PluginWithState, ScanReport, error) {
	if h.cfg.Store == nil {
		return store.PluginWithState{}, ScanReport{}, errors.New("plugin host store is nil")
	}

	report, scanErr := ScanPluginSource(req.SourceDir, req.GitURL, h.homeDir)
	if scanErr != nil || report.Verdict == "block" {
		target := report.Manifest.ID
		if target == "" {
			target = req.SourceDir
		}
		h.appendAudit(ctx, "author", "plugin.install", target, "plugin", "", "deny:INSTALL_BLOCKED")
		if scanErr != nil {
			return store.PluginWithState{}, report, scanErr
		}
		return store.PluginWithState{}, report, fmt.Errorf("%w: %s", ErrInstallBlocked, summarizeBlockRules(report.Findings))
	}

	commitSHA := ""
	sourceStr := req.SourceDir
	if strings.TrimSpace(req.GitURL) != "" {
		repoURL, sha, err := ValidateGitSourcePinned(req.GitURL)
		if err != nil {
			return store.PluginWithState{}, report, err
		}
		commitSHA = sha
		sourceStr = repoURL + "#" + sha
	}

	trustTier := req.TrustTier
	if trustTier == "" {
		trustTier = TrustReviewedLocal
	}
	switch trustTier {
	case TrustVerified:
		if report.Manifest.Publisher == nil || report.Manifest.Signature == nil {
			h.appendAudit(ctx, "author", "plugin.install", report.Manifest.ID, "plugin", "", "deny:MISSING_VERIFIED_SIGNATURE")
			return store.PluginWithState{}, report, fmt.Errorf("%w: verified trust tier requires publisher and signature", ErrInstallBlocked)
		}
	case TrustReviewedLocal:
		// Allowed when verdict != "block" (already enforced above).
	case TrustUnverified:
		if !req.OverrideUnverified {
			h.appendAudit(ctx, "author", "plugin.install", report.Manifest.ID, "plugin", "", "deny:UNVERIFIED_BLOCKED")
			return store.PluginWithState{}, report, fmt.Errorf("%w: unverified plugins are blocked by default (D-17)", ErrInstallBlocked)
		}
		if err := enforceUnverifiedBounds(report.Manifest.Permissions); err != nil {
			h.appendAudit(ctx, "author", "plugin.install", report.Manifest.ID, "plugin", "", "deny:UNVERIFIED_SCOPE_EXCEEDED")
			return store.PluginWithState{}, report, err
		}
	default:
		return store.PluginWithState{}, report, fmt.Errorf("%w: invalid trust tier %q", ErrInstallBlocked, trustTier)
	}

	// Check for existing install of same plugin_id to detect permission escalation on upgrade (§3.2).
	action := "approved"
	existing, err := h.cfg.Store.ListPluginsWithState(ctx)
	if err != nil {
		return store.PluginWithState{}, report, err
	}
	var latestOld *store.PluginWithState
	for i := range existing {
		if existing[i].Install.PluginID == report.Manifest.ID {
			cp := existing[i]
			latestOld = &cp
		}
	}
	if latestOld != nil {
		action = "upgraded"
		if oldManifest, mErr := h.loadManifest(latestOld.Install.ManifestBlob); mErr == nil {
			escalations := CheckUpgradePermissionEscalation(oldManifest, report.Manifest)
			if len(escalations) > 0 && !req.ApproveEscalation {
				h.appendAudit(ctx, "author", "plugin.upgrade", report.Manifest.ID, "plugin", "", "deny:UPGRADE_REAPPROVAL_REQUIRED")
				return store.PluginWithState{}, report, fmt.Errorf("%w: %s", ErrUpgradeReapprovalRequired, strings.Join(escalations, "; "))
			}
		}
	}

	installID := store.NewULID()
	dstDir := h.InstallDirFor(report.Manifest.ID, installID)
	if err := copyPluginTreeNoSymlinks(req.SourceDir, dstDir); err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, fmt.Errorf("copy plugin snapshot: %w", err)
	}

	copiedHash, err := ComputeTreeSHA256(dstDir)
	if err != nil || copiedHash != report.TreeSHA256 {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, fmt.Errorf("copied plugin tree hash mismatch: err=%v", err)
	}

	manifestBytes, err := json.Marshal(report.Manifest)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}
	manifestBlob, _, err := h.cfg.Store.Blobs().Put(manifestBytes)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}

	scanBytes, err := json.Marshal(report)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}
	scanBlob, _, err := h.cfg.Store.Blobs().Put(scanBytes)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}

	checklistObj := req.Checklist
	if checklistObj == nil {
		checklistObj = map[string]any{"reviewedByAuthor": true}
	}
	checklistBytes, err := json.Marshal(checklistObj)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}
	checklistBlob, _, err := h.cfg.Store.Blobs().Put(checklistBytes)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}

	grantedPermBytes, err := json.Marshal(report.Manifest.Permissions)
	if err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}

	sigStr := ""
	if report.Manifest.Signature != nil {
		if sb, mErr := json.Marshal(report.Manifest.Signature); mErr == nil {
			sigStr = string(sb)
		}
	}
	reviewer := req.Reviewer
	if reviewer == "" {
		reviewer = "author"
	}

	pInstall := store.PluginInstall{
		InstallID:    installID,
		PluginID:     report.Manifest.ID,
		Source:       sourceStr,
		CommitSHA:    commitSHA,
		TreeSHA256:   copiedHash,
		ManifestBlob: manifestBlob,
	}
	pReview := store.PluginReview{
		ID:             store.NewULID(),
		PluginID:       report.Manifest.ID,
		CommitSHA:      commitSHA,
		TreeSHA256:     copiedHash,
		ScanReportBlob: scanBlob,
		ChecklistBlob:  checklistBlob,
		Reviewer:       reviewer,
		Verdict:        report.Verdict,
		TrustTier:      trustTier,
		Signature:      sigStr,
	}
	pEvent := store.PluginEvent{
		ID:                 store.NewULID(),
		InstallID:          installID,
		PluginID:           report.Manifest.ID,
		Action:             action,
		GrantedPermissions: string(grantedPermBytes),
		TrustTier:          trustTier,
		Reason:             "installed and approved by author",
	}

	if err := h.cfg.Store.SavePluginInstall(ctx, pInstall, pReview, pEvent); err != nil {
		_ = os.RemoveAll(dstDir)
		return store.PluginWithState{}, report, err
	}

	h.appendAudit(ctx, reviewer, "plugin.install", report.Manifest.ID, "plugin", "", action+":"+trustTier)
	pws, err := h.cfg.Store.GetPluginWithState(ctx, installID)
	return pws, report, err
}

// DisablePlugin stops any active process and appends an immutable plugin_event(disabled).
func (h *Host) DisablePlugin(ctx context.Context, installID, reason string) error {
	pws, err := h.cfg.Store.GetPluginWithState(ctx, installID)
	if err != nil {
		return err
	}
	h.stopProcess(installID, false)
	if reason == "" {
		reason = "disabled by author"
	}
	if _, err := h.cfg.Store.AppendPluginEvent(ctx, store.PluginEvent{
		InstallID:          installID,
		PluginID:           pws.Install.PluginID,
		Action:             "disabled",
		GrantedPermissions: pws.GrantedPermissions,
		TrustTier:          pws.TrustTier,
		Reason:             reason,
	}); err != nil {
		return err
	}
	h.appendAudit(ctx, "author", "plugin.disable", pws.Install.PluginID, "plugin", "", "disabled")
	return nil
}

// ReenablePlugin re-verifies snapshot tree_sha256 before appending plugin_event(reenabled).
// Revoked or tampered plugins cannot be re-enabled.
func (h *Host) ReenablePlugin(ctx context.Context, installID, reason string) error {
	pws, err := h.cfg.Store.GetPluginWithState(ctx, installID)
	if err != nil {
		return err
	}
	if pws.Action == "revoked" {
		return fmt.Errorf("%w: %w", ErrPluginRevoked, &RPCError{Code: CodeIntegrityCheckFailed, Message: "revoked plugin cannot be re-enabled"})
	}
	installDir := h.InstallDirFor(pws.Install.PluginID, installID)
	gotHash, hashErr := ComputeTreeSHA256(installDir)
	if hashErr != nil || gotHash != pws.Install.TreeSHA256 {
		h.quarantineOnIntegrityFailure(ctx, pws, "", gotHash, hashErr)
		return &RPCError{Code: CodeIntegrityCheckFailed, Message: "cannot re-enable plugin: tree_sha256 integrity mismatch"}
	}

	h.mu.Lock()
	delete(h.crashes, installID)
	h.mu.Unlock()

	if reason == "" {
		reason = "re-enabled by author"
	}
	if _, err := h.cfg.Store.AppendPluginEvent(ctx, store.PluginEvent{
		InstallID:          installID,
		PluginID:           pws.Install.PluginID,
		Action:             "reenabled",
		GrantedPermissions: pws.GrantedPermissions,
		TrustTier:          pws.TrustTier,
		Reason:             reason,
	}); err != nil {
		return err
	}
	h.appendAudit(ctx, "author", "plugin.reenable", pws.Install.PluginID, "plugin", "", "reenabled")
	return nil
}

// RevokePlugin immediately kills any active process, appends plugin_event(revoked), and logs audit (F-49).
func (h *Host) RevokePlugin(ctx context.Context, installID, reason string) error {
	pws, err := h.cfg.Store.GetPluginWithState(ctx, installID)
	if err != nil {
		return err
	}
	h.stopProcess(installID, true)
	if reason == "" {
		reason = "revoked by author"
	}
	if _, err := h.cfg.Store.AppendPluginEvent(ctx, store.PluginEvent{
		InstallID:          installID,
		PluginID:           pws.Install.PluginID,
		Action:             "revoked",
		GrantedPermissions: pws.GrantedPermissions,
		TrustTier:          pws.TrustTier,
		Reason:             reason,
	}); err != nil {
		return err
	}
	h.appendAudit(ctx, "author", "plugin.revoke", pws.Install.PluginID, "plugin", "", "revoked")
	return nil
}

// ListCatalog reads a commit-pinned plugin catalog JSON file and validates every entry (F-41, §7.2).
func (h *Host) ListCatalog(catalogPath string) ([]CatalogEntry, error) {
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		return nil, err
	}
	var entries []CatalogEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		var wrapped struct {
			Plugins []CatalogEntry `json:"plugins"`
		}
		if wErr := json.Unmarshal(raw, &wrapped); wErr != nil {
			return nil, fmt.Errorf("parse plugin catalog: %w", err)
		}
		entries = wrapped.Plugins
	}
	validated := make([]CatalogEntry, 0, len(entries))
	for _, e := range entries {
		if e.APIVersion != 1 {
			return nil, fmt.Errorf("catalog entry %q has unsupported apiVersion %d", e.ID, e.APIVersion)
		}
		if _, _, err := ValidateGitSourcePinned(strings.TrimSuffix(e.RepoURL, "/") + "#" + e.CommitSHA); err != nil {
			return nil, fmt.Errorf("catalog entry %q failed commit pin verification: %w", e.ID, err)
		}
		for _, ep := range e.ExtensionPoints {
			if ep == "runner" {
				return nil, fmt.Errorf("catalog entry %q illegally declares runner extensionPoint (F-32)", e.ID)
			}
			if _, ok := validExtensionPoints[ep]; !ok {
				return nil, fmt.Errorf("catalog entry %q declares unknown extensionPoint %q", e.ID, ep)
			}
		}
		e.RequestedPermissions.Normalize()
		validated = append(validated, e)
	}
	return validated, nil
}

// ProcessInfo returns the currently active child process binding for installID, if running.
func (h *Host) ProcessInfo(installID string) (ProcessInfo, bool) {
	h.mu.Lock()
	proc := h.procs[installID]
	h.mu.Unlock()
	if proc == nil || !proc.isAlive() || proc.cmd == nil || proc.cmd.Process == nil {
		return ProcessInfo{}, false
	}
	return ProcessInfo{
		InstallID: proc.installID,
		PluginID:  proc.pluginID,
		PID:       proc.cmd.Process.Pid,
		DataClass: proc.dataClass,
		DataDir:   proc.stateDir,
	}, true
}

// Close cleanly shuts down every running plugin child process.
func (h *Host) Close(ctx context.Context) error {
	h.mu.Lock()
	ids := make([]string, 0, len(h.procs))
	for id := range h.procs {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	for _, id := range ids {
		h.stopProcess(id, false)
	}
	return nil
}

// --- Extension Point Invocations (04-plugin-api.md §5) ---

func (h *Host) InvokeLinter(ctx context.Context, installID string, dataClass store.DataClass, params LinterCheckParams) (LinterCheckResult, error) {
	var res LinterCheckResult
	if err := h.invokeRPC(ctx, installID, dataClass, "linter", "linter/check", params, nil, &res); err != nil {
		return LinterCheckResult{}, err
	}
	res.Diagnostics = sanitizeDiagnostics(res.Diagnostics)
	res.UICards = SanitizeUICards(res.UICards)
	return res, nil
}

func (h *Host) InvokeFormatter(ctx context.Context, installID string, dataClass store.DataClass, params FormatterParams) (FormatterResult, error) {
	var res FormatterResult
	if err := h.invokeRPC(ctx, installID, dataClass, "formatter", "formatter/format", params, nil, &res); err != nil {
		return FormatterResult{}, err
	}
	if res.Edits == nil {
		res.Edits = []TextEdit{}
	}
	res.SecurityFindings = ScanCandidateFixes(res.Edits)
	return res, nil
}

func (h *Host) InvokeReviewer(ctx context.Context, installID string, dataClass store.DataClass, params ReviewerParams, llmCtx ...LLMCallContext) (ReviewerResult, error) {
	allowed := make(map[string]struct{}, len(params.Files))
	for _, f := range params.Files {
		if norm, err := store.NormalizeBlobHash(f.BlobHash); err == nil {
			allowed[norm] = struct{}{}
		}
	}
	lctx := firstLLMCtx(llmCtx)
	task := &activeTask{
		method:            "reviewer/review",
		dataClass:         dataClass,
		llmPurpose:        egress.PurposeReview,
		runProvider:       lctx.RunProvider,
		runAuthMode:       lctx.RunAuthMode,
		authorConfirmed:   lctx.AuthorConfirmedConsent,
		triggeredByEvent:  lctx.TriggeredByEvent,
		allowedBlobHashes: allowed,
	}

	var res ReviewerResult
	if err := h.invokeRPC(ctx, installID, dataClass, "reviewer", "reviewer/review", params, task, &res); err != nil {
		return ReviewerResult{}, err
	}

	// Host citation verification (F-17): entryHash must exist in guideSet and quotedSpan must match verbatim.
	guideIndex := make(map[string]string, len(params.GuideSet.Entries))
	for _, entry := range params.GuideSet.Entries {
		guideIndex[entry.Hash] = entry.Text
		if norm, err := store.NormalizeBlobHash(entry.Hash); err == nil {
			guideIndex[norm] = entry.Text
			guideIndex["sha256:"+norm] = entry.Text
		}
	}
	for i := range res.Diagnostics {
		d := &res.Diagnostics[i]
		if d.Data == nil {
			d.Data = &DiagnosticData{Citation: &DiagnosticCitation{Uncited: true}}
			continue
		}
		c := d.Data.Citation
		if c == nil || c.Uncited {
			d.Data.Citation = &DiagnosticCitation{Uncited: true}
			continue
		}
		text, ok := guideIndex[c.EntryHash]
		if !ok || strings.TrimSpace(c.QuotedSpan) == "" || !strings.Contains(text, c.QuotedSpan) {
			d.Data.Citation = &DiagnosticCitation{Uncited: true}
		}
	}

	res.Diagnostics = sanitizeDiagnostics(res.Diagnostics)
	res.UICards = SanitizeUICards(res.UICards)
	return res, nil
}

func (h *Host) InvokeSnippetList(ctx context.Context, installID string, dataClass store.DataClass) (SnippetListResult, error) {
	var res SnippetListResult
	if err := h.invokeRPC(ctx, installID, dataClass, "snippet", "snippet/list", map[string]any{}, nil, &res); err != nil {
		return SnippetListResult{}, err
	}
	if res.Snippets == nil {
		res.Snippets = []SnippetItem{}
	}
	return res, nil
}

func (h *Host) InvokeSnippetExpand(ctx context.Context, installID string, dataClass store.DataClass, params SnippetExpandParams) (SnippetExpandResult, error) {
	var res SnippetExpandResult
	if err := h.invokeRPC(ctx, installID, dataClass, "snippet", "snippet/expand", params, nil, &res); err != nil {
		return SnippetExpandResult{}, err
	}
	return res, nil
}

func (h *Host) InvokeGuidePack(ctx context.Context, installID string, dataClass store.DataClass, params GuidePackExportParams) (GuidePackExportResult, error) {
	var res GuidePackExportResult
	if err := h.invokeRPC(ctx, installID, dataClass, "guidePack", "guidePack/export", params, nil, &res); err != nil {
		return GuidePackExportResult{}, err
	}
	if res.Entries == nil {
		res.Entries = []GuidePackEntry{}
	}
	return res, nil
}

func (h *Host) InvokeGrader(ctx context.Context, installID string, dataClass store.DataClass, params GraderParams, llmCtx ...LLMCallContext) (GraderResult, error) {
	// D-10a / RT-09: allow ONLY replyBlob, cleanedTraceBlob, and declared writtenFiles — NEVER raw trace!
	allowed := make(map[string]struct{})
	if norm, err := store.NormalizeBlobHash(params.Artifacts.ReplyBlob); err == nil {
		allowed[norm] = struct{}{}
	}
	if norm, err := store.NormalizeBlobHash(params.Artifacts.CleanedTraceBlob); err == nil {
		allowed[norm] = struct{}{}
	}
	for _, wf := range params.Artifacts.WrittenFiles {
		if norm, err := store.NormalizeBlobHash(wf.Blob); err == nil {
			allowed[norm] = struct{}{}
		}
	}

	lctx := firstLLMCtx(llmCtx)
	task := &activeTask{
		method:            "grader/grade",
		dataClass:         dataClass,
		llmPurpose:        egress.PurposeJudge,
		runProvider:       lctx.RunProvider,
		runAuthMode:       lctx.RunAuthMode,
		authorConfirmed:   lctx.AuthorConfirmedConsent,
		triggeredByEvent:  lctx.TriggeredByEvent,
		allowedBlobHashes: allowed,
	}

	var res GraderResult
	if err := h.invokeRPC(ctx, installID, dataClass, "grader", "grader/grade", params, task, &res); err != nil {
		return GraderResult{}, err
	}
	res.UICards = SanitizeUICards(res.UICards)
	return res, nil
}

func (h *Host) InvokeLens(ctx context.Context, installID string, dataClass store.DataClass, params LensParams, llmCtx ...LLMCallContext) (LensResult, error) {
	allowed := make(map[string]struct{}, len(params.RunRefs))
	validRunIDs := make(map[string]bool, len(params.RunRefs))
	for _, rr := range params.RunRefs {
		validRunIDs[rr.RunID] = true
		if norm, err := store.NormalizeBlobHash(rr.CleanedTraceBlob); err == nil {
			allowed[norm] = struct{}{}
		}
	}

	lctx := firstLLMCtx(llmCtx)
	task := &activeTask{
		method:            "lens/analyse",
		dataClass:         dataClass,
		llmPurpose:        egress.PurposeAnalyse,
		runProvider:       lctx.RunProvider,
		runAuthMode:       lctx.RunAuthMode,
		authorConfirmed:   lctx.AuthorConfirmedConsent,
		triggeredByEvent:  lctx.TriggeredByEvent,
		allowedBlobHashes: allowed,
	}

	var res LensResult
	if err := h.invokeRPC(ctx, installID, dataClass, "lens", "lens/analyse", params, task, &res); err != nil {
		return LensResult{}, err
	}
	// Verify every citedRun belongs to params.RunRefs (04-plugin-api.md §5.7).
	for i := range res.Claims {
		filtered := make([]string, 0, len(res.Claims[i].CitedRuns))
		for _, rid := range res.Claims[i].CitedRuns {
			if validRunIDs[rid] {
				filtered = append(filtered, rid)
			}
		}
		res.Claims[i].CitedRuns = filtered
	}
	for i := range res.SuggestedEdits {
		res.SuggestedEdits[i].SecurityFindings = ScanCandidateFixes(res.SuggestedEdits[i].Edits)
	}
	res.UICards = SanitizeUICards(res.UICards)
	return res, nil
}

func (h *Host) InvokeStoragePush(ctx context.Context, installID string, dataClass store.DataClass, params StoragePushParams, consentConfirmed bool) (StoragePushResult, error) {
	if h.cfg.Gate == nil {
		return StoragePushResult{}, errors.New("egress gate is required for storage/push")
	}
	// D-10b / D-10e: enforce encrypted archive & remote consent gate via egress Row 16 BEFORE calling storage plugin.
	if _, err := h.cfg.Gate.Prepare(ctx, egress.Request{
		Actor:                  "author",
		Target:                 params.ManifestHash,
		Destination:            "storage:" + installID,
		DestKind:               egress.DestBackupStoragePlugin,
		Purpose:                egress.PurposeBackup,
		DataClass:              dataClass,
		IsEncryptedArchive:     params.IsEncryptedArchive,
		AuthorConfirmedConsent: consentConfirmed,
		SkipSecretScan:         true,
	}, nil); err != nil {
		return StoragePushResult{}, err
	}

	// Storage plugins forbid plaintext "local-only" in manifest (D-10e); they operate on encrypted ciphertext
	// bound to ClassShareable (or ClassRedacted if declared).
	execClass := store.ClassShareable
	if dataClass == store.ClassRedacted {
		execClass = store.ClassRedacted
	}
	var res StoragePushResult
	if err := h.invokeRPC(ctx, installID, execClass, "storage", "storage/push", params, nil, &res); err != nil {
		return StoragePushResult{}, err
	}
	return res, nil
}

func (h *Host) InvokeStoragePull(ctx context.Context, installID string, dataClass store.DataClass, params StoragePullParams) (StoragePullResult, error) {
	execClass := store.ClassShareable
	if dataClass == store.ClassRedacted {
		execClass = store.ClassRedacted
	}
	var res StoragePullResult
	if err := h.invokeRPC(ctx, installID, execClass, "storage", "storage/pull", params, nil, &res); err != nil {
		return StoragePullResult{}, err
	}
	return res, nil
}

func (h *Host) InvokeStorageList(ctx context.Context, installID string, dataClass store.DataClass) (StorageListResult, error) {
	execClass := store.ClassShareable
	if dataClass == store.ClassRedacted {
		execClass = store.ClassRedacted
	}
	var res StorageListResult
	if err := h.invokeRPC(ctx, installID, execClass, "storage", "storage/list", map[string]any{}, nil, &res); err != nil {
		return StorageListResult{}, err
	}
	if res.Snapshots == nil {
		res.Snapshots = []StorageSnapshot{}
	}
	return res, nil
}

// InvokeRedactor runs a local fail-closed redactor plugin (network=false, llmCalls=false, D-12).
// Any failure, timeout, or unsupported MIME type returns ErrRedactionFailed (-32007).
func (h *Host) InvokeRedactor(ctx context.Context, installID string, params RedactorParams) (RedactorResult, error) {
	allowed := make(map[string]struct{})
	if params.BlobHash != "" {
		if norm, err := store.NormalizeBlobHash(params.BlobHash); err == nil {
			allowed[norm] = struct{}{}
		}
	}
	task := &activeTask{
		method:            "redactor/redact",
		dataClass:         store.ClassRedacted,
		llmPurpose:        "", // redactors may NEVER invoke host/requestLlmCall
		allowedBlobHashes: allowed,
	}

	var res RedactorResult
	err := h.invokeRPC(ctx, installID, store.ClassRedacted, "redactor", "redactor/redact", params, task, &res)
	if err != nil {
		return RedactorResult{}, fmt.Errorf("%w: %v", ErrRedactionFailed, err)
	}
	return res, nil
}

// --- Fail-Closed egress.Redactor Adapter (D-12) ---

// HostRedactorAdapter implements egress.Redactor by routing through an approved local redactor plugin.
// Missing redactor, plugin errors, timeouts, or unsupported content types fail closed (-32007).
type HostRedactorAdapter struct {
	Host      *Host
	InstallID string // optional; if empty, selects the first active approved redactor plugin
}

// Redact satisfies egress.Redactor fail-closed (D-12).
func (a *HostRedactorAdapter) Redact(ctx context.Context, contentType string, payload []byte) ([]byte, error) {
	if a == nil || a.Host == nil {
		return nil, fmt.Errorf("%w: redactor host not configured", ErrRedactionFailed)
	}
	installID := a.InstallID
	if installID == "" {
		var err error
		installID, err = a.Host.findActiveRedactor(ctx)
		if err != nil {
			a.Host.appendAudit(ctx, "host", "redactor.redact", "none", "plugin", string(store.ClassRedacted), "deny:REDACTION_FAILED:no_redactor")
			return nil, fmt.Errorf("%w: %v", ErrRedactionFailed, err)
		}
	}

	if strings.TrimSpace(contentType) == "" {
		contentType = "text/plain"
	}
	res, err := a.Host.InvokeRedactor(ctx, installID, RedactorParams{
		ContentType: contentType,
		Text:        string(payload),
	})
	if err != nil {
		a.Host.appendAudit(ctx, "host", "redactor.redact", installID, "plugin", string(store.ClassRedacted), "deny:REDACTION_FAILED")
		return nil, fmt.Errorf("%w: %v", ErrRedactionFailed, err)
	}
	a.Host.appendAudit(ctx, "host", "redactor.redact", installID, "plugin", string(store.ClassRedacted), fmt.Sprintf("allow:replacements=%d", res.Replacements))
	return []byte(res.RedactedText), nil
}

func (h *Host) findActiveRedactor(ctx context.Context) (string, error) {
	if h.cfg.Store == nil {
		return "", errors.New("store not configured")
	}
	plugins, err := h.cfg.Store.ListPluginsWithState(ctx)
	if err != nil {
		return "", err
	}
	for _, pws := range plugins {
		if !isPluginActiveAction(pws.Action) {
			continue
		}
		m, err := h.loadManifest(pws.Install.ManifestBlob)
		if err != nil {
			continue
		}
		if hasExtensionPoint(m, "redactor") && !m.Permissions.Network.Allowed && !m.Permissions.LLMCalls.Allowed {
			return pws.Install.InstallID, nil
		}
	}
	return "", errors.New("no active approved redactor plugin installed")
}

// --- Core RPC Execution & Process Lifecycle ---

func (h *Host) invokeRPC(
	ctx context.Context,
	installID string,
	dataClass store.DataClass,
	requiredExtPoint string,
	method string,
	params any,
	task *activeTask,
	outResult any,
) error {
	proc, _, manifest, err := h.ensureProcess(ctx, installID, dataClass, requiredExtPoint)
	if err != nil {
		return err
	}
	if requiredExtPoint == "redactor" {
		if manifest.Permissions.Network.Allowed || manifest.Permissions.LLMCalls.Allowed {
			return fmt.Errorf("%w: redactor manifest violates D-12 invariants", ErrRedactionFailed)
		}
	}

	if task == nil {
		task = &activeTask{
			method:            method,
			dataClass:         dataClass,
			allowedBlobHashes: map[string]struct{}{},
		}
	}

	proc.callMu.Lock()
	defer proc.callMu.Unlock()

	if !proc.isAlive() {
		// Process died between ensureProcess and acquiring callMu; respawn once.
		proc, _, _, err = h.ensureProcess(ctx, installID, dataClass, requiredExtPoint)
		if err != nil {
			return err
		}
	}

	proc.setActiveTask(task)
	defer proc.setActiveTask(nil)

	timeout := lookupMethodTimeout(method, h.cfg.MethodTimeouts)
	rawRes, err := h.sendRequest(ctx, proc, method, params, timeout)
	if err != nil {
		return err
	}
	if outResult != nil && len(rawRes) > 0 {
		if err := json.Unmarshal(rawRes, outResult); err != nil {
			return fmt.Errorf("decode %s result: %w", method, err)
		}
	}
	return nil
}

func (h *Host) ensureProcess(
	ctx context.Context,
	installID string,
	dataClass store.DataClass,
	requiredExtPoint string,
) (*pluginProcess, store.PluginWithState, Manifest, error) {
	if h.cfg.Store == nil {
		return nil, store.PluginWithState{}, Manifest{}, errors.New("plugin host store is nil")
	}
	if !dataClass.Valid() {
		return nil, store.PluginWithState{}, Manifest{}, fmt.Errorf("%w: invalid dataClass %q", ErrPermissionDenied, dataClass)
	}

	ilock := h.lockForInstall(installID)
	ilock.Lock()
	defer ilock.Unlock()

	pws, err := h.cfg.Store.GetPluginWithState(ctx, installID)
	if err != nil {
		return nil, store.PluginWithState{}, Manifest{}, err
	}

	// Layer 2 trust & lifecycle state check.
	switch pws.Action {
	case "revoked":
		h.appendAudit(ctx, "host", "plugin.spawn", pws.Install.PluginID, "plugin", string(dataClass), "deny:PLUGIN_REVOKED")
		return nil, pws, Manifest{}, fmt.Errorf("%w: %w", ErrPluginRevoked, &RPCError{Code: CodeIntegrityCheckFailed, Message: "plugin is revoked"})
	case "quarantined":
		h.appendAudit(ctx, "host", "plugin.spawn", pws.Install.PluginID, "plugin", string(dataClass), "deny:PLUGIN_QUARANTINED")
		return nil, pws, Manifest{}, fmt.Errorf("%w: %w", ErrPluginQuarantined, &RPCError{Code: CodeIntegrityCheckFailed, Message: "plugin is quarantined"})
	case "disabled":
		return nil, pws, Manifest{}, fmt.Errorf("%w: %s", ErrPluginDisabled, pws.Install.PluginID)
	case "approved", "upgraded", "reenabled":
		// Active.
	default:
		return nil, pws, Manifest{}, fmt.Errorf("%w: unexpected plugin state %q", ErrPermissionDenied, pws.Action)
	}

	manifest, err := h.loadManifest(pws.Install.ManifestBlob)
	if err != nil {
		return nil, pws, Manifest{}, fmt.Errorf("load plugin manifest: %w", err)
	}
	granted := parseGrantedPermissions(pws.GrantedPermissions, manifest.Permissions)

	if requiredExtPoint != "" && !hasExtensionPoint(manifest, requiredExtPoint) {
		return nil, pws, manifest, fmt.Errorf("%w: plugin %s does not declare extensionPoint %q", ErrPermissionDenied, pws.Install.PluginID, requiredExtPoint)
	}
	if !stringSliceContains(granted.DataClasses, string(dataClass)) {
		return nil, pws, manifest, fmt.Errorf("%w: plugin %s is not granted dataClass %q", ErrPermissionDenied, pws.Install.PluginID, dataClass)
	}
	if pws.TrustTier == TrustUnverified {
		if err := enforceUnverifiedBounds(granted); err != nil || dataClass != store.ClassShareable {
			return nil, pws, manifest, fmt.Errorf("%w: unverified plugin restricted to shareable + no-net + no-write", ErrPermissionDenied)
		}
	}

	// Pre-spawn (and pre-dispatch TOCTOU) integrity verification (F-49, RT-08).
	installDir := h.InstallDirFor(pws.Install.PluginID, installID)
	gotHash, hashErr := ComputeTreeSHA256(installDir)
	if hashErr != nil || gotHash != pws.Install.TreeSHA256 {
		h.stopProcessLocked(installID, true)
		h.quarantineOnIntegrityFailure(ctx, pws, dataClass, gotHash, hashErr)
		return nil, pws, manifest, &RPCError{
			Code:    CodeIntegrityCheckFailed,
			Message: fmt.Sprintf("pre-spawn tree_sha256 mismatch for %s (expected %s, got %s): plugin quarantined", pws.Install.PluginID, pws.Install.TreeSHA256, gotHash),
		}
	}

	// Reuse active process ONLY if alive AND bound to the exact same data_class (D-10e, RT-09).
	h.mu.Lock()
	existing := h.procs[installID]
	h.mu.Unlock()
	if existing != nil && existing.isAlive() {
		if existing.dataClass == dataClass {
			return existing, pws, manifest, nil
		}
		// Data class changed -> graceful shutdown & restart bound to new data class (D-10e).
		h.stopProcessLocked(installID, false)
	}

	// Respect crash exponential backoff (1s, 2s, 4s).
	if waitDur := h.remainingCrashBackoff(installID); waitDur > 0 {
		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, pws, manifest, ctx.Err()
		case <-timer.C:
		}
	}

	proc, err := h.spawnProcess(ctx, pws, manifest, granted, installDir, dataClass)
	if err != nil {
		h.recordCrash(ctx, pws, dataClass, fmt.Sprintf("spawn/initialize failed: %v", err))
		return nil, pws, manifest, err
	}

	h.mu.Lock()
	h.procs[installID] = proc
	h.mu.Unlock()
	return proc, pws, manifest, nil
}

func (h *Host) spawnProcess(
	ctx context.Context,
	pws store.PluginWithState,
	manifest Manifest,
	granted Permissions,
	installDir string,
	dataClass store.DataClass,
) (*pluginProcess, error) {
	// Defense-in-depth entrypoint verification before exec (B-08).
	entryFindings := validateCommandAndArgs(installDir, "entrypoint", manifest.Entrypoint.Command, manifest.Entrypoint.Args)
	for _, f := range entryFindings {
		if f.Severity == "block" {
			return nil, fmt.Errorf("%w: %s", ErrPermissionDenied, f.Message)
		}
	}

	stateDir := h.StateDirFor(pws.Install.PluginID, dataClass)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin state dir: %w", err)
	}
	_ = os.Chmod(stateDir, 0o700)

	tempDir := filepath.Join(h.cfg.DataDir, "plugins", safePathSegment(pws.Install.PluginID), "tmp", store.NewULID())
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin temp dir: %w", err)
	}
	_ = os.Chmod(tempDir, 0o700)

	logsDir := filepath.Join(h.cfg.DataDir, "logs")
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin logs dir: %w", err)
	}
	logPath := filepath.Join(logsDir, "plugin-"+safePathSegment(pws.Install.PluginID)+".log")
	stderrFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open plugin stderr log: %w", err)
	}

	execCmd := manifest.Entrypoint.Command
	execArgs := append([]string(nil), manifest.Entrypoint.Args...)

	// Resolve command binary to build minimal PATH without inheriting user shell env (N-08).
	minimalPath := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
	if resolved, lookErr := exec.LookPath(execCmd); lookErr == nil {
		binDir := filepath.Dir(resolved)
		if !strings.Contains(":"+minimalPath+":", ":"+binDir+":") {
			minimalPath = binDir + ":" + minimalPath
		}
	}

	if !h.cfg.DisableOSSandbox {
		execCmd, execArgs = osx.BuildPluginSandboxCommand(osx.PluginSandboxConfig{
			DataDir:        h.cfg.DataDir,
			InstallDir:     installDir,
			StateDir:       stateDir,
			TempDir:        tempDir,
			ReadScopes:     granted.Files.Read,
			WriteScopes:    granted.Files.Write,
			NetworkAllowed: granted.Network.Allowed,
		}, execCmd, execArgs)
	}

	cmd := exec.Command(execCmd, execArgs...)
	cmd.Dir = installDir
	// Clean environment built from scratch: ZERO inherited user env vars or secrets (N-08, 04-plugin-api.md §1).
	cmd.Env = []string{
		"PATH=" + minimalPath,
		"HOME=" + tempDir,
		"TMPDIR=" + tempDir,
		"ZOOROMPT_PLUGIN_ID=" + pws.Install.PluginID,
		"ZOOROMPT_API_VERSION=1",
		"ZOOROMPT_DATA_CLASS=" + string(dataClass),
		"ZOOROMPT_DATA_DIR=" + stateDir,
		"PYTHONDONTWRITEBYTECODE=1",
	}
	osx.ConfigureProcessGroup(cmd)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		_ = stderrFile.Close()
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		_ = stderrFile.Close()
		return nil, err
	}
	cmd.Stderr = stderrFile

	if err := cmd.Start(); err != nil {
		_ = stdinPipe.Close()
		_ = stderrFile.Close()
		return nil, fmt.Errorf("start plugin %s: %w", pws.Install.PluginID, err)
	}

	proc := &pluginProcess{
		installID:          pws.Install.InstallID,
		pluginID:           pws.Install.PluginID,
		dataClass:          dataClass,
		stateDir:           stateDir,
		tempDir:            tempDir,
		manifest:           manifest,
		grantedPermissions: granted,
		cmd:                cmd,
		stdin:              stdinPipe,
		stderr:             stderrFile,
		writer:             NewFrameWriter(stdinPipe),
		reader:             NewFrameReader(stdoutPipe),
		logLim:             newSlidingWindowLimiter(h.rateLimits.MaxLogsPerWindow, h.rateLimits.LogWindow),
		revSem:             make(chan struct{}, 4),
		pending:            make(map[string]chan rpcMessage),
		done:               make(chan struct{}),
	}

	go h.readLoop(proc, pws)

	// Handshake: initialize -> initialized (04-plugin-api.md §2.2).
	initTimeout := lookupMethodTimeout("initialize", h.cfg.MethodTimeouts)
	initParams := InitializeParams{
		APIVersion:         1,
		PluginID:           pws.Install.PluginID,
		DataClass:          string(dataClass),
		GrantedPermissions: granted,
	}
	rawInit, err := h.sendRequest(ctx, proc, "initialize", initParams, initTimeout)
	if err != nil {
		h.terminateProcess(proc, true)
		return nil, fmt.Errorf("plugin initialize failed: %w", err)
	}
	var initRes InitializeResult
	if len(rawInit) > 0 {
		_ = json.Unmarshal(rawInit, &initRes)
	}
	if err := h.sendNotification(proc, "initialized", map[string]any{}); err != nil {
		h.terminateProcess(proc, true)
		return nil, fmt.Errorf("plugin initialized notification failed: %w", err)
	}

	return proc, nil
}

func (h *Host) readLoop(proc *pluginProcess, pws store.PluginWithState) {
	var readErr error
	for {
		msg, err := proc.reader.ReadMessage()
		if err != nil {
			readErr = err
			break
		}

		// Case 1: Response to a host-initiated request.
		if msg.Method == "" && msg.hasID() {
			key := normalizeRPCID(msg.ID)
			proc.pendingMu.Lock()
			ch, ok := proc.pending[key]
			if ok {
				delete(proc.pending, key)
			}
			proc.pendingMu.Unlock()
			if ok {
				ch <- msg
			}
			continue
		}

		// Case 2: Notification from plugin (e.g. $/progress).
		if msg.Method != "" && !msg.hasID() {
			if msg.Method == "$/progress" && h.cfg.ProgressSink != nil {
				var p ProgressUpdate
				if err := json.Unmarshal(msg.Params, &p); err == nil {
					p.PluginID = proc.pluginID
					h.cfg.ProgressSink(p)
				}
			}
			continue
		}

		// Case 3: Reverse-RPC request from plugin (host/readBlob, host/requestLlmCall, host/log).
		if msg.Method != "" && msg.hasID() {
			select {
			case proc.revSem <- struct{}{}:
				go func(req rpcMessage) {
					defer func() { <-proc.revSem }()
					h.handleReverseRPC(proc, req)
				}(msg)
			default:
				_ = proc.writer.WriteMessage(rpcMessage{
					JSONRPC: "2.0",
					ID:      msg.ID,
					Error: &RPCError{
						Code:    CodeRateLimitExceeded,
						Message: "too many concurrent reverse-RPC requests",
					},
				})
			}
		}
	}

	// Fail fast on framing violation: immediately terminate process group (04-plugin-api.md §2.1).
	framingViolation := errors.Is(readErr, ErrFramingViolation)
	if framingViolation && proc.cmd != nil && proc.cmd.Process != nil {
		_ = osx.KillProcessGroup(proc.cmd.Process.Pid)
	}

	waitErr := proc.cmd.Wait()
	_ = proc.stdin.Close()
	if proc.stderr != nil {
		_ = proc.stderr.Close()
	}

	finalErr := readErr
	if finalErr == nil || errors.Is(finalErr, io.EOF) {
		if waitErr != nil {
			finalErr = waitErr
		} else {
			finalErr = io.EOF
		}
	}

	proc.closeDone(finalErr)
	proc.failAllPending(finalErr)

	// Remove from live map if still registered.
	h.mu.Lock()
	if h.procs[proc.installID] == proc {
		delete(h.procs, proc.installID)
	}
	h.mu.Unlock()

	if !proc.isShuttingDown() {
		reason := fmt.Sprintf("unexpected exit: %v", finalErr)
		if framingViolation {
			reason = fmt.Sprintf("framing violation: %v", readErr)
		}
		h.recordCrash(context.Background(), pws, proc.dataClass, reason)
	}
}

func (p *pluginProcess) failAllPending(err error) {
	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()
	for id, ch := range p.pending {
		ch <- rpcMessage{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: CodeInternalError, Message: fmt.Sprintf("plugin process terminated: %v", err)},
		}
		delete(p.pending, id)
	}
}

func (h *Host) sendRequest(ctx context.Context, proc *pluginProcess, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	idNum := proc.nextID.Add(1)
	idRaw := json.RawMessage(fmt.Sprintf("%d", idNum))
	key := normalizeRPCID(idRaw)

	rawParams, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	respCh := make(chan rpcMessage, 1)
	proc.pendingMu.Lock()
	proc.pending[key] = respCh
	proc.pendingMu.Unlock()

	cleanupPending := func() {
		proc.pendingMu.Lock()
		delete(proc.pending, key)
		proc.pendingMu.Unlock()
	}

	if err := proc.writer.WriteMessage(rpcMessage{
		JSONRPC: "2.0",
		ID:      idRaw,
		Method:  method,
		Params:  rawParams,
	}); err != nil {
		cleanupPending()
		return nil, err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case resp := <-respCh:
		if resp.Error != nil {
			if errors.Is(proc.getFatalErr(), ErrFramingViolation) {
				return nil, fmt.Errorf("%w: %v", ErrFramingViolation, proc.getFatalErr())
			}
			return nil, resp.Error
		}
		return resp.Result, nil

	case <-proc.done:
		cleanupPending()
		fErr := proc.getFatalErr()
		if errors.Is(fErr, ErrFramingViolation) {
			return nil, fErr
		}
		return nil, fmt.Errorf("plugin %s exited during %s: %v", proc.pluginID, method, fErr)

	case <-timer.C:
		cleanupPending()
		_ = h.sendNotification(proc, "$/cancelRequest", map[string]any{"id": idNum})
		return nil, &RPCError{
			Code:    CodeTimeoutExceeded,
			Message: fmt.Sprintf("plugin %s timed out on %s after %s", proc.pluginID, method, timeout),
		}

	case <-ctx.Done():
		cleanupPending()
		_ = h.sendNotification(proc, "$/cancelRequest", map[string]any{"id": idNum})
		return nil, ctx.Err()
	}
}

func (h *Host) sendNotification(proc *pluginProcess, method string, params any) error {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return proc.writer.WriteMessage(rpcMessage{
		JSONRPC: "2.0",
		Method:  method,
		Params:  rawParams,
	})
}

func (h *Host) stopProcess(installID string, force bool) {
	ilock := h.lockForInstall(installID)
	ilock.Lock()
	defer ilock.Unlock()
	h.stopProcessLocked(installID, force)
}

func (h *Host) stopProcessLocked(installID string, force bool) {
	h.mu.Lock()
	proc := h.procs[installID]
	delete(h.procs, installID)
	h.mu.Unlock()
	if proc != nil {
		h.terminateProcess(proc, force)
	}
}

func (h *Host) terminateProcess(proc *pluginProcess, force bool) {
	if proc == nil {
		return
	}
	proc.markShuttingDown()

	if !force && proc.isAlive() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = h.sendRequest(shutdownCtx, proc, "shutdown", map[string]any{}, 3*time.Second)
		cancel()
		_ = h.sendNotification(proc, "exit", map[string]any{})

		select {
		case <-proc.done:
			_ = os.RemoveAll(proc.tempDir)
			return
		case <-time.After(2 * time.Second):
		}
		if proc.cmd != nil && proc.cmd.Process != nil {
			_ = osx.TerminateProcess(proc.cmd.Process.Pid)
			select {
			case <-proc.done:
				_ = os.RemoveAll(proc.tempDir)
				return
			case <-time.After(2 * time.Second):
			}
		}
	}

	if proc.cmd != nil && proc.cmd.Process != nil {
		_ = osx.KillProcessGroup(proc.cmd.Process.Pid)
	}
	select {
	case <-proc.done:
	case <-time.After(2 * time.Second):
	}
	_ = os.RemoveAll(proc.tempDir)
}

// --- Reverse-RPC Handler (04-plugin-api.md §6, RT-09) ---

func (h *Host) handleReverseRPC(proc *pluginProcess, req rpcMessage) {
	reply := func(result any, rpcErr *RPCError) {
		msg := rpcMessage{
			JSONRPC: "2.0",
			ID:      req.ID,
		}
		if rpcErr != nil {
			msg.Error = rpcErr
		} else {
			raw, err := json.Marshal(result)
			if err != nil {
				msg.Error = &RPCError{Code: CodeInternalError, Message: err.Error()}
			} else {
				msg.Result = raw
			}
		}
		_ = proc.writer.WriteMessage(msg)
	}

	switch req.Method {
	case "host/readBlob":
		var params struct {
			Hash   string `json:"hash"`
			Offset int    `json:"offset"`
			Limit  int    `json:"limit"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			reply(nil, &RPCError{Code: CodeInvalidParams, Message: "invalid host/readBlob params"})
			return
		}
		task := proc.getActiveTask()
		if task != nil {
			task.mu.Lock()
			if task.blobReadCount >= h.rateLimits.MaxBlobReadsPerRequest {
				task.mu.Unlock()
				reply(nil, &RPCError{Code: CodeRateLimitExceeded, Message: "host/readBlob rate limit exceeded"})
				return
			}
			task.blobReadCount++
			task.mu.Unlock()
		}

		normHash, err := store.NormalizeBlobHash(params.Hash)
		if err != nil || !proc.isBlobAllowed(normHash) {
			reply(nil, &RPCError{Code: CodeBlobOutOfScope, Message: "blob hash is not referenced in active request or event"})
			return
		}
		data, err := h.cfg.Store.Blobs().Get(normHash)
		if err != nil {
			reply(nil, &RPCError{Code: CodeBlobOutOfScope, Message: fmt.Sprintf("blob unavailable: %v", err)})
			return
		}
		offset := params.Offset
		if offset < 0 {
			offset = 0
		}
		if offset > len(data) {
			offset = len(data)
		}
		limit := params.Limit
		if limit <= 0 || limit > MaxBlobReadChunkBytes {
			limit = MaxBlobReadChunkBytes
		}
		end := offset + limit
		if end > len(data) {
			end = len(data)
		}
		chunk := data[offset:end]
		reply(map[string]any{
			"dataBase64": base64.StdEncoding.EncodeToString(chunk),
			"totalBytes": len(data),
			"eof":        end >= len(data),
		}, nil)

	case "host/requestLlmCall":
		ctx := context.Background()
		task := proc.getActiveTask()
		// RT-09 / D-10e: outside active request -> egress Row 23 + audit + -32006 NoActiveRequest!
		if task == nil {
			if h.cfg.Gate != nil {
				_, _ = h.cfg.Gate.Prepare(ctx, egress.Request{
					Actor:                      "plugin:" + proc.pluginID,
					Target:                     "host/requestLlmCall",
					Destination:                "plugin",
					DestKind:                   egress.DestPlugin,
					Purpose:                    egress.PurposePluginLLM,
					DataClass:                  proc.dataClass,
					PluginOutsideActiveRequest: true,
				}, nil)
			} else {
				h.appendAudit(ctx, "plugin:"+proc.pluginID, "egress.plugin_llm", "host/requestLlmCall", "plugin", string(proc.dataClass), "deny:"+egress.CodePluginLLMOutsideReq)
			}
			reply(nil, &RPCError{Code: CodeNoActiveRequest, Message: "host/requestLlmCall is forbidden outside an active host request (-32006)"})
			return
		}

		if !proc.grantedPermissions.LLMCalls.Allowed {
			reply(nil, &RPCError{Code: CodePermissionDenied, Message: "plugin lacks permissions.llmCalls.allowed grant"})
			return
		}
		if task.llmPurpose == "" {
			reply(nil, &RPCError{Code: CodePermissionDenied, Message: fmt.Sprintf("method %s is not permitted to invoke host/requestLlmCall", task.method)})
			return
		}

		var params struct {
			Provider  string       `json:"provider"`
			Model     string       `json:"model"`
			Effort    string       `json:"effort"`
			Messages  []LLMMessage `json:"messages"`
			MaxTokens int          `json:"maxTokens"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Model == "" {
			reply(nil, &RPCError{Code: CodeInvalidParams, Message: "invalid host/requestLlmCall params"})
			return
		}

		task.mu.Lock()
		if task.llmCallCount >= h.rateLimits.MaxLLMCallsPerRequest {
			task.mu.Unlock()
			reply(nil, &RPCError{Code: CodeRateLimitExceeded, Message: "host/requestLlmCall rate limit exceeded"})
			return
		}
		maxUSD := proc.grantedPermissions.LLMCalls.MaxUSDPerCall
		if maxUSD <= 0 || task.spentUSD >= maxUSD {
			task.mu.Unlock()
			reply(nil, &RPCError{Code: CodeCostCapExceeded, Message: "plugin maxUsdPerCall budget exhausted"})
			return
		}
		task.llmCallCount++
		task.mu.Unlock()

		// Dispatch STRICTLY via host-derived (DestModelProvider|DestLoopbackModel, PurposeJudge|PurposeReview|PurposeAnalyse) (Rows 3-11).
		// NEVER uses (DestPlugin, PurposePluginLLM) for active requests!
		destKind := egress.DestModelProvider
		if isLoopbackProvider(params.Provider) {
			destKind = egress.DestLoopbackModel
		}
		sameProvider := task.runProvider != "" && strings.EqualFold(task.runProvider, params.Provider)
		sameAuth := sameProvider && task.runAuthMode != ""

		msgBytes, _ := json.Marshal(params.Messages)
		if h.cfg.Gate == nil {
			reply(nil, &RPCError{Code: CodePermissionDenied, Message: "egress gate not configured"})
			return
		}
		prepared, err := h.cfg.Gate.Prepare(ctx, egress.Request{
			Actor:                  "plugin:" + proc.pluginID,
			Target:                 params.Model,
			Destination:            params.Provider,
			DestKind:               destKind,
			Purpose:                task.llmPurpose,
			DataClass:              task.dataClass,
			SameProvider:           sameProvider,
			SameAuthMode:           sameAuth,
			TriggeredByEvent:       task.triggeredByEvent,
			AuthorConfirmedConsent: task.authorConfirmed,
			ContentType:            "application/json",
		}, msgBytes)
		if err != nil {
			if errors.Is(err, egress.ErrRedactionFailed) {
				reply(nil, &RPCError{Code: CodeRedactionFailed, Message: err.Error()})
				return
			}
			reply(nil, &RPCError{Code: CodePermissionDenied, Message: err.Error()})
			return
		}

		messages := params.Messages
		if prepared.Redacted {
			var redactedMsgs []LLMMessage
			if uErr := json.Unmarshal(prepared.Payload, &redactedMsgs); uErr == nil && len(redactedMsgs) > 0 {
				messages = redactedMsgs
			} else {
				messages = []LLMMessage{{Role: "user", Content: string(prepared.Payload)}}
			}
		}

		if h.cfg.LLM == nil {
			reply(nil, &RPCError{Code: CodeInternalError, Message: "host LLMCompleter is not configured"})
			return
		}
		llmResp, err := h.cfg.LLM.Complete(ctx, LLMRequest{
			Provider:  params.Provider,
			Model:     params.Model,
			Effort:    params.Effort,
			Messages:  messages,
			MaxTokens: params.MaxTokens,
		})
		if err != nil {
			reply(nil, &RPCError{Code: CodeInternalError, Message: err.Error()})
			return
		}

		task.mu.Lock()
		task.spentUSD += llmResp.CostUSD
		overCap := llmResp.CostUSD > maxUSD || task.spentUSD > maxUSD
		task.mu.Unlock()
		if overCap {
			reply(nil, &RPCError{Code: CodeCostCapExceeded, Message: fmt.Sprintf("LLM call cost %.4f exceeded maxUsdPerCall %.4f", llmResp.CostUSD, maxUSD)})
			return
		}

		reply(llmResp, nil)

	case "host/log":
		if !proc.logLim.Allow(h.clock()) {
			reply(nil, &RPCError{Code: CodeRateLimitExceeded, Message: "host/log rate limit exceeded"})
			return
		}
		var params struct {
			Level   string         `json:"level"`
			Message string         `json:"message"`
			Fields  map[string]any `json:"fields"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			reply(nil, &RPCError{Code: CodeInvalidParams, Message: "invalid host/log params"})
			return
		}
		if proc.stderr != nil {
			line, _ := json.Marshal(map[string]any{
				"at":      h.clock().UTC().Format(time.RFC3339Nano),
				"plugin":  proc.pluginID,
				"level":   params.Level,
				"message": params.Message,
				"fields":  params.Fields,
			})
			_, _ = proc.stderr.Write(append(line, '\n'))
		}
		if h.cfg.LogSink != nil {
			h.cfg.LogSink(proc.pluginID, params.Level, params.Message, params.Fields)
		}
		reply(map[string]any{"ok": true}, nil)

	default:
		reply(nil, &RPCError{Code: CodeMethodNotFound, Message: fmt.Sprintf("unknown host reverse-RPC method %q", req.Method)})
	}
}

// --- Crash Backoff, Quarantine & Audit Helpers ---

func (h *Host) recordCrash(ctx context.Context, pws store.PluginWithState, dataClass store.DataClass, reason string) {
	now := h.clock()
	h.mu.Lock()
	ct, ok := h.crashes[pws.Install.InstallID]
	if !ok {
		ct = &crashTracker{}
		h.crashes[pws.Install.InstallID] = ct
	}
	cutoff := now.Add(-60 * time.Second)
	kept := ct.timestamps[:0]
	for _, ts := range ct.timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	ct.timestamps = kept
	count := len(kept)
	// Exponential backoff: 1s, 2s, 4s (scaled by CrashBackoffBase).
	shift := count - 1
	if shift > 2 {
		shift = 2
	}
	ct.backoffUntil = now.Add(h.backoff << shift)
	h.mu.Unlock()

	if count >= 3 && h.cfg.Store != nil {
		_, _ = h.cfg.Store.AppendPluginEvent(ctx, store.PluginEvent{
			InstallID:          pws.Install.InstallID,
			PluginID:           pws.Install.PluginID,
			Action:             "quarantined",
			GrantedPermissions: pws.GrantedPermissions,
			TrustTier:          pws.TrustTier,
			Reason:             fmt.Sprintf("auto-quarantined after %d crashes in 60s (%s)", count, reason),
		})
		h.appendAudit(ctx, "host", "plugin.quarantine", pws.Install.PluginID, "plugin", string(dataClass), "quarantined:crash_loop")
	}
}

func (h *Host) remainingCrashBackoff(installID string) time.Duration {
	now := h.clock()
	h.mu.Lock()
	ct := h.crashes[installID]
	var until time.Time
	if ct != nil {
		until = ct.backoffUntil
	}
	h.mu.Unlock()
	if until.After(now) {
		return until.Sub(now)
	}
	return 0
}

func (h *Host) quarantineOnIntegrityFailure(ctx context.Context, pws store.PluginWithState, dataClass store.DataClass, gotHash string, hashErr error) {
	reason := fmt.Sprintf("pre-spawn tree_sha256 mismatch: expected %s got %s", pws.Install.TreeSHA256, gotHash)
	if hashErr != nil {
		reason = fmt.Sprintf("pre-spawn integrity error: %v", hashErr)
	}
	if h.cfg.Store != nil {
		_, _ = h.cfg.Store.AppendPluginEvent(ctx, store.PluginEvent{
			InstallID:          pws.Install.InstallID,
			PluginID:           pws.Install.PluginID,
			Action:             "quarantined",
			GrantedPermissions: pws.GrantedPermissions,
			TrustTier:          pws.TrustTier,
			Reason:             reason,
		})
	}
	h.appendAudit(ctx, "host", "plugin.integrity_check", pws.Install.PluginID, "plugin", string(dataClass), "deny:PLUGIN_INTEGRITY_FAILED")
}

func (h *Host) appendAudit(ctx context.Context, actor, action, target, destination, dataClass, outcome string) {
	if h.cfg.Store == nil {
		return
	}
	_, _ = h.cfg.Store.AppendAudit(ctx, store.AuditEntry{
		Actor:       actor,
		Action:      action,
		Target:      target,
		Destination: destination,
		DataClass:   dataClass,
		Outcome:     outcome,
	})
}

func (h *Host) loadManifest(manifestBlob string) (Manifest, error) {
	raw, err := h.cfg.Store.Blobs().Get(manifestBlob)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, err
	}
	m.Normalize()
	return m, nil
}

func parseGrantedPermissions(raw string, fallback Permissions) Permissions {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		fallback.Normalize()
		return fallback
	}
	var p Permissions
	if err := json.Unmarshal([]byte(trimmed), &p); err != nil {
		fallback.Normalize()
		return fallback
	}
	p.Normalize()
	return p
}

func enforceUnverifiedBounds(p Permissions) error {
	if p.Network.Allowed {
		return fmt.Errorf("%w: unverified plugin must declare network.allowed=false", ErrInstallBlocked)
	}
	if len(p.Files.Write) > 0 {
		return fmt.Errorf("%w: unverified plugin must declare empty files.write", ErrInstallBlocked)
	}
	for _, dc := range p.DataClasses {
		if dc != string(store.ClassShareable) {
			return fmt.Errorf("%w: unverified plugin may only access shareable data class (found %q)", ErrInstallBlocked, dc)
		}
	}
	return nil
}

func copyPluginTreeNoSymlinks(srcDir, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}
	var copyDir func(curSrc, curDst string) error
	copyDir = func(curSrc, curDst string) error {
		entries, err := os.ReadDir(curSrc)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			sPath := filepath.Join(curSrc, entry.Name())
			dPath := filepath.Join(curDst, entry.Name())
			info, err := os.Lstat(sPath)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: %s", ErrSymlinkForbiddenInPlugin, entry.Name())
			}
			if info.IsDir() {
				if err := os.MkdirAll(dPath, 0o700); err != nil {
					return err
				}
				if err := copyDir(sPath, dPath); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("non-regular file rejected during plugin install: %s", entry.Name())
			}
			data, err := os.ReadFile(sPath)
			if err != nil {
				return err
			}
			mode := info.Mode().Perm() & 0o700
			if mode == 0 {
				mode = 0o600
			}
			if err := os.WriteFile(dPath, data, mode); err != nil {
				return err
			}
		}
		return nil
	}
	return copyDir(srcDir, dstDir)
}

func safePathSegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	out = strings.ReplaceAll(out, "..", "_")
	if out == "" || out == "." {
		return "plugin"
	}
	return out
}

func hasExtensionPoint(m Manifest, ep string) bool {
	for _, x := range m.ExtensionPoints {
		if x == ep {
			return true
		}
	}
	return false
}

func stringSliceContains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func isPluginActiveAction(action string) bool {
	return action == "approved" || action == "upgraded" || action == "reenabled"
}

func isLoopbackProvider(provider string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	return p == "ollama" || p == "loopback" || p == "local"
}

func firstLLMCtx(items []LLMCallContext) LLMCallContext {
	if len(items) == 0 {
		return LLMCallContext{}
	}
	return items[0]
}

func summarizeBlockRules(findings []ScanFinding) string {
	var rules []string
	for _, f := range findings {
		if f.Severity == "block" {
			rules = append(rules, f.Rule)
		}
	}
	if len(rules) == 0 {
		return "blocked"
	}
	return strings.Join(rules, ", ")
}
