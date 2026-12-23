package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical live agent client identifiers (F-44, D-14).
const (
	ClientClaude      = "claude"
	ClientCodex       = "codex"
	ClientAntigravity = "agy"
)

var (
	// ErrConfirmationRequired is returned when live install lacks ConfirmCommand=true or is event-triggered (F-44, D-14).
	ErrConfirmationRequired = errors.New("explicit author confirmation is required for live client install and event triggers are forbidden (F-44, D-14)")
	// ErrSlotContaminationRefused is returned whenever a live client target or backup overlaps runs/slot-* (F-44, D-14).
	ErrSlotContaminationRefused = errors.New("live agent client target must never touch isolated runs/slot-* directories (F-44, D-14)")
	// ErrUnsupportedClient is returned for unrecognized live agent client names.
	ErrUnsupportedClient = errors.New("unsupported live agent client name")
	// ErrSmokeCheckFailed is returned when post-install non-destructive verification fails.
	ErrSmokeCheckFailed = errors.New("live client post-install smoke check failed")
)

// LiveClientStatus reports the strictly read-only inspection result of a live agent client target directory (F-44).
type LiveClientStatus struct {
	ClientName       string   `json:"clientName"`
	ClientVersion    string   `json:"clientVersion"`
	TargetFormat     string   `json:"targetFormat"`
	TargetDir        string   `json:"targetDir"`
	Installed        bool     `json:"installed"`
	InstalledName    string   `json:"installedName,omitempty"`
	InstalledVersion string   `json:"installedVersion,omitempty"`
	InstalledDigest  string   `json:"installedDigest,omitempty"`
	Files            []string `json:"files"`
	ReadOnly         bool     `json:"readOnly"`
}

// LiveInstaller abstracts how a packaged bundle is installed into a live agent client target directory.
// When omitted on LiveInstallRequest, a contained deterministic filesystem copy installer is used.
type LiveInstaller interface {
	CommandPreview(clientName, packageDir, targetDir string) string
	UndoPreview(clientName, targetDir, backupDir string, prior LiveClientStatus) string
	Install(ctx context.Context, clientName, packageDir, targetDir string) (string, error)
}

// LiveInstallRequest configures an explicit opt-in live agent client install and smoke test (F-44, D-14).
type LiveInstallRequest struct {
	ReleaseID        string        `json:"releaseId"`
	ClientName       string        `json:"clientName"` // claude | codex | agy
	ClientVersion    string        `json:"clientVersion,omitempty"`
	PackageDir       string        `json:"packageDir"`
	TargetDir        string        `json:"targetDir"`
	BackupDir        string        `json:"backupDir,omitempty"`
	ConfirmCommand   bool          `json:"confirmCommand"`
	TriggeredByEvent bool          `json:"triggeredByEvent,omitempty"`
	Installer        LiveInstaller `json:"-"`
	CLIValidator     CLIValidator  `json:"-"`
}

// LiveInstallPlan is the read-only confirmation preview shown to the author before executing InstallLiveClient.
type LiveInstallPlan struct {
	ClientName     string `json:"clientName"`
	TargetFormat   string `json:"targetFormat"`
	TargetDir      string `json:"targetDir"`
	PriorState     string `json:"priorState"`
	InstallCommand string `json:"installCommand"`
	UndoCommand    string `json:"undoCommand"`
	BackupDir      string `json:"backupDir,omitempty"`
}

// NormalizeClientName maps supported client names/aliases to canonical (clientName, targetFormat).
func NormalizeClientName(clientName string) (normClient, targetFormat string, err error) {
	switch strings.ToLower(strings.TrimSpace(clientName)) {
	case ClientClaude, "claude-code", TargetClaudePlugin:
		return ClientClaude, TargetClaudePlugin, nil
	case ClientCodex, "codex-cli", TargetCodexSkill:
		return ClientCodex, TargetCodexSkill, nil
	case ClientAntigravity, "antigravity", TargetAgyPlugin:
		return ClientAntigravity, TargetAgyPlugin, nil
	default:
		return "", "", fmt.Errorf("%w: %q", ErrUnsupportedClient, clientName)
	}
}

// CheckLiveClient performs a strictly read-only inspection of targetDir for an installed plugin or skill (F-44).
// It NEVER creates directories, modifies files, or mutates filesystem timestamps.
func CheckLiveClient(_ context.Context, clientName, targetDir string) (LiveClientStatus, error) {
	normClient, targetFormat, err := NormalizeClientName(clientName)
	if err != nil {
		return LiveClientStatus{}, err
	}
	if strings.TrimSpace(targetDir) == "" {
		return LiveClientStatus{}, errors.New("targetDir is required")
	}

	status := LiveClientStatus{
		ClientName:    normClient,
		ClientVersion: "unknown",
		TargetFormat:  targetFormat,
		TargetDir:     targetDir,
		Installed:     false,
		Files:         []string{},
		ReadOnly:      true,
	}

	info, err := os.Lstat(targetDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return status, nil
		}
		return LiveClientStatus{}, fmt.Errorf("stat live client target dir: %w", err)
	}
	if !info.IsDir() {
		return LiveClientStatus{}, fmt.Errorf("live client target path is not a directory: %s", targetDir)
	}

	files, modes, err := readContainedDir(targetDir)
	if err != nil {
		return LiveClientStatus{}, fmt.Errorf("inspect live client directory: %w", err)
	}
	if len(files) == 0 {
		return status, nil
	}

	relPaths := sortedKeys(files)
	_, digest := summarizePackagedFiles(files, modes)
	meta := inspectInstalledMetadata(targetFormat, files)

	status.Installed = true
	status.InstalledName = meta.name
	status.InstalledVersion = meta.semVer
	status.InstalledDigest = digest
	status.Files = relPaths
	return status, nil
}

// PlanLiveInstall produces a read-only preview of prior_state, install command, and exact undo_command
// without mutating any files on disk (F-44, 02-design.md §15.1).
func PlanLiveInstall(ctx context.Context, req LiveInstallRequest) (LiveInstallPlan, error) {
	normClient, targetFormat, err := NormalizeClientName(req.ClientName)
	if err != nil {
		return LiveInstallPlan{}, err
	}
	if strings.TrimSpace(req.TargetDir) == "" {
		return LiveInstallPlan{}, errors.New("targetDir is required")
	}
	if strings.TrimSpace(req.PackageDir) == "" {
		return LiveInstallPlan{}, errors.New("packageDir is required")
	}
	if isSlotDirectory(req.TargetDir) {
		return LiveInstallPlan{}, fmt.Errorf("%w: %s", ErrSlotContaminationRefused, req.TargetDir)
	}
	if req.BackupDir != "" && isSlotDirectory(req.BackupDir) {
		return LiveInstallPlan{}, fmt.Errorf("%w: backupDir %s", ErrSlotContaminationRefused, req.BackupDir)
	}

	absTarget, err := filepath.Abs(req.TargetDir)
	if err != nil {
		return LiveInstallPlan{}, err
	}
	absPkg, err := filepath.Abs(req.PackageDir)
	if err != nil {
		return LiveInstallPlan{}, err
	}

	prior, err := CheckLiveClient(ctx, normClient, absTarget)
	if err != nil {
		return LiveInstallPlan{}, err
	}

	priorState := formatPriorState(prior)
	backupDir := resolveUndoBackupDir(absTarget, req.BackupDir, prior)
	if backupDir != "" && isSlotDirectory(backupDir) {
		return LiveInstallPlan{}, fmt.Errorf("%w: computed backupDir %s", ErrSlotContaminationRefused, backupDir)
	}

	installer := req.Installer
	if installer == nil {
		installer = defaultFSInstaller{}
	}

	return LiveInstallPlan{
		ClientName:     normClient,
		TargetFormat:   targetFormat,
		TargetDir:      absTarget,
		PriorState:     priorState,
		InstallCommand: installer.CommandPreview(normClient, absPkg, absTarget),
		UndoCommand:    installer.UndoPreview(normClient, absTarget, backupDir, prior),
		BackupDir:      backupDir,
	}, nil
}

// InstallLiveClient performs an explicit opt-in live agent client installation, runs a non-destructive
// smoke check comparing installed files and schema against the packaged digest, and persists a CAS log
// blob plus an immutable store.DeploymentSmokeTest row (F-44, D-14, N-04).
//
// Invariants enforced:
//   - Refuses if req.TriggeredByEvent == true or !req.ConfirmCommand (ErrConfirmationRequired).
//   - Refuses any TargetDir or BackupDir inside runs/slot-* (ErrSlotContaminationRefused).
//   - Captures prior_state and exact deterministic undo_command BEFORE writing a single byte.
func InstallLiveClient(
	ctx context.Context,
	st *store.Store,
	req LiveInstallRequest,
) (store.DeploymentSmokeTest, error) {
	if st == nil {
		return store.DeploymentSmokeTest{}, errors.New("store is nil")
	}
	// Hard opt-in & anti-automation guards BEFORE touching anything on disk.
	if req.TriggeredByEvent || !req.ConfirmCommand {
		return store.DeploymentSmokeTest{}, ErrConfirmationRequired
	}
	if strings.TrimSpace(req.ReleaseID) == "" {
		return store.DeploymentSmokeTest{}, errors.New("releaseID is required")
	}

	normClient, targetFormat, err := NormalizeClientName(req.ClientName)
	if err != nil {
		return store.DeploymentSmokeTest{}, err
	}
	if strings.TrimSpace(req.TargetDir) == "" {
		return store.DeploymentSmokeTest{}, errors.New("targetDir is required")
	}
	if strings.TrimSpace(req.PackageDir) == "" {
		return store.DeploymentSmokeTest{}, errors.New("packageDir is required")
	}

	// Refuse any overlap with isolated experiment runs/slot-* directories (F-44, D-14).
	if isSlotDirectory(req.TargetDir) {
		return store.DeploymentSmokeTest{}, fmt.Errorf("%w: %s", ErrSlotContaminationRefused, req.TargetDir)
	}
	if req.BackupDir != "" && isSlotDirectory(req.BackupDir) {
		return store.DeploymentSmokeTest{}, fmt.Errorf("%w: backupDir %s", ErrSlotContaminationRefused, req.BackupDir)
	}

	// Validate source package directory BEFORE mutating TargetDir.
	pkgFiles, pkgModes, err := readContainedDir(req.PackageDir)
	if err != nil {
		return store.DeploymentSmokeTest{}, fmt.Errorf("read packageDir: %w", err)
	}
	pkgValidation := ValidatePackage(targetFormat, pkgFiles)
	if !pkgValidation.Valid {
		return store.DeploymentSmokeTest{}, fmt.Errorf("%w: %s", ErrInvalidPackage, summarizeValidationErrors(pkgValidation.Issues))
	}
	_, expectedDigest := summarizePackagedFiles(pkgFiles, pkgModes)

	absTarget, err := filepath.Abs(req.TargetDir)
	if err != nil {
		return store.DeploymentSmokeTest{}, err
	}
	absPkg, err := filepath.Abs(req.PackageDir)
	if err != nil {
		return store.DeploymentSmokeTest{}, err
	}

	// Capture prior_state and exact deterministic undo_command BEFORE writing.
	prior, err := CheckLiveClient(ctx, normClient, absTarget)
	if err != nil {
		return store.DeploymentSmokeTest{}, err
	}
	priorState := formatPriorState(prior)
	backupDir := resolveUndoBackupDir(absTarget, req.BackupDir, prior)
	if backupDir != "" && isSlotDirectory(backupDir) {
		return store.DeploymentSmokeTest{}, fmt.Errorf("%w: backupDir %s", ErrSlotContaminationRefused, backupDir)
	}

	installer := req.Installer
	if installer == nil {
		installer = defaultFSInstaller{}
	}
	installCmd := installer.CommandPreview(normClient, absPkg, absTarget)
	undoCmd := installer.UndoPreview(normClient, absTarget, backupDir, prior)

	// If upgrading an existing install with the default FS installer or ExecLiveInstaller,
	// snapshot prior files into backupDir BEFORE overwriting so UndoCommand can restore cleanly (F-44).
	if shouldSnapshotPrior(installer) && prior.Installed && backupDir != "" {
		priorFiles, priorModes, err := readContainedDir(absTarget)
		if err != nil {
			return store.DeploymentSmokeTest{}, fmt.Errorf("snapshot prior live install: %w", err)
		}
		if err := writeContainedPackage(backupDir, priorFiles, priorModes); err != nil {
			return store.DeploymentSmokeTest{}, fmt.Errorf("write undo backup snapshot: %w", err)
		}
	}

	// Execute installation.
	installLog, installErr := installer.Install(ctx, normClient, absPkg, absTarget)

	// Execute non-destructive smoke check against installed TargetDir.
	smokeLog := smokeTestLog{
		ReleaseID:      req.ReleaseID,
		ClientName:     normClient,
		TargetFormat:   targetFormat,
		TargetDir:      absTarget,
		PriorState:     priorState,
		InstallCommand: installCmd,
		UndoCommand:    undoCmd,
		ExpectedDigest: expectedDigest,
		InstallLog:     installLog,
	}

	var smokeErr error
	if installErr != nil {
		smokeErr = fmt.Errorf("install failed: %w", installErr)
		smokeLog.Errors = append(smokeLog.Errors, smokeErr.Error())
	} else {
		after, checkErr := CheckLiveClient(ctx, normClient, absTarget)
		if checkErr != nil {
			smokeErr = fmt.Errorf("post-install check failed: %w", checkErr)
			smokeLog.Errors = append(smokeLog.Errors, smokeErr.Error())
		} else {
			smokeLog.InstalledDigest = after.InstalledDigest
			smokeLog.InstalledFiles = len(after.Files)
			if !after.Installed {
				smokeErr = fmt.Errorf("%w: target directory shows no installed files after install", ErrSmokeCheckFailed)
				smokeLog.Errors = append(smokeLog.Errors, smokeErr.Error())
			}
		}

		valRes, valErr := ValidatePackageDir(targetFormat, absTarget)
		smokeLog.Validation = &valRes
		if valErr != nil {
			errMsg := fmt.Sprintf("post-install validation read error: %v", valErr)
			smokeLog.Errors = append(smokeLog.Errors, errMsg)
			if smokeErr == nil {
				smokeErr = fmt.Errorf("%w: %s", ErrSmokeCheckFailed, errMsg)
			}
		} else if !valRes.Valid {
			errMsg := fmt.Sprintf("post-install schema validation failed: %s", summarizeValidationErrors(valRes.Issues))
			smokeLog.Errors = append(smokeLog.Errors, errMsg)
			if smokeErr == nil {
				smokeErr = fmt.Errorf("%w: %s", ErrSmokeCheckFailed, errMsg)
			}
		}

		if smokeLog.InstalledDigest != expectedDigest {
			errMsg := fmt.Sprintf("installed digest %s does not match packaged digest %s", smokeLog.InstalledDigest, expectedDigest)
			smokeLog.Errors = append(smokeLog.Errors, errMsg)
			if smokeErr == nil {
				smokeErr = fmt.Errorf("%w: %s", ErrSmokeCheckFailed, errMsg)
			}
		}

		if req.CLIValidator != nil {
			var (
				cliIssues []PackageValidationIssue
				cliErr    error
				usedCLI   bool
			)
			if rich, ok := req.CLIValidator.(RichCLIValidator); ok {
				cliRep, err := rich.ValidateDetailed(ctx, targetFormat, absTarget)
				cliIssues = cliRep.Issues
				usedCLI = cliRep.UsedCLI
				cliErr = err
			} else {
				cliIssues, cliErr = req.CLIValidator.Validate(ctx, targetFormat, absTarget)
				usedCLI = true
			}
			if usedCLI && smokeLog.Validation != nil {
				smokeLog.Validation.UsedCLI = true
				smokeLog.Validation.Validator = "builtin+" + req.CLIValidator.Name()
			}
			if cliErr != nil {
				errMsg := fmt.Sprintf("cli validator %s error: %v", req.CLIValidator.Name(), cliErr)
				smokeLog.Errors = append(smokeLog.Errors, errMsg)
				if smokeErr == nil {
					smokeErr = fmt.Errorf("%w: %s", ErrSmokeCheckFailed, errMsg)
				}
			} else {
				for _, iss := range cliIssues {
					if iss.Severity == "error" {
						errMsg := fmt.Sprintf("cli validator %s: %s(%s): %s", req.CLIValidator.Name(), iss.Code, iss.Path, iss.Message)
						smokeLog.Errors = append(smokeLog.Errors, errMsg)
						if smokeErr == nil {
							smokeErr = fmt.Errorf("%w: %s", ErrSmokeCheckFailed, errMsg)
						}
					}
				}
			}
		}
	}

	status := "passed"
	if smokeErr != nil {
		status = "failed"
	}
	smokeLog.Status = status

	logBytes, err := marshalCanonicalJSON(smokeLog)
	if err != nil {
		return store.DeploymentSmokeTest{}, fmt.Errorf("marshal smoke test log: %w", err)
	}
	logBlob, _, err := st.Blobs().Put(logBytes)
	if err != nil {
		return store.DeploymentSmokeTest{}, fmt.Errorf("store smoke test log blob: %w", err)
	}

	clientVer := strings.TrimSpace(req.ClientVersion)
	if clientVer == "" {
		clientVer = "local-fs"
	}

	sm := store.DeploymentSmokeTest{
		ID:            store.NewULID(),
		ReleaseID:     req.ReleaseID,
		ClientName:    normClient,
		ClientVersion: clientVer,
		PriorState:    priorState,
		UndoCommand:   undoCmd,
		Status:        status,
		LogBlob:       logBlob,
		TestedAt:      store.NowRFC3339(),
	}
	if err := st.SaveDeploymentSmokeTest(ctx, sm); err != nil {
		return store.DeploymentSmokeTest{}, fmt.Errorf("save deployment_smoke_test: %w", err)
	}
	return sm, smokeErr
}

type smokeTestLog struct {
	ReleaseID       string            `json:"releaseId"`
	ClientName      string            `json:"clientName"`
	TargetFormat    string            `json:"targetFormat"`
	TargetDir       string            `json:"targetDir"`
	PriorState      string            `json:"priorState"`
	InstallCommand  string            `json:"installCommand"`
	UndoCommand     string            `json:"undoCommand"`
	ExpectedDigest  string            `json:"expectedDigest"`
	InstalledDigest string            `json:"installedDigest"`
	InstalledFiles  int               `json:"installedFiles"`
	Status          string            `json:"status"`
	InstallLog      string            `json:"installLog,omitempty"`
	Validation      *ValidationResult `json:"validation,omitempty"`
	Errors          []string          `json:"errors,omitempty"`
}

// --- Concrete ExecLiveInstaller (Real CLI Wrapper + Contained FS Fallback, F-44, D-14) ---

const defaultLiveInstallTimeout = 60 * time.Second

// ExecLiveInstaller implements LiveInstaller by invoking a configured or PATH-discovered
// vendor agent CLI (e.g., `claude plugin install <packageDir>`) with dry-run command preview,
// prior-state backup support, exact undo command generation, clean minimal environment (zero
// leaked secrets, N-08), and bounded process-group timeout (INF-04). When the target CLI is
// unavailable or uses directory-only layout (`codex`, `agy` without an explicit override), it
// falls back gracefully to the contained filesystem installer (`defaultFSInstaller`).
type ExecLiveInstaller struct {
	// BinaryPaths optionally overrides executable paths per canonical client name
	// ("claude", "codex", "agy"). When omitted for "claude", exec.LookPath("claude") is checked.
	BinaryPaths map[string]string
	// InstallArgs optionally overrides CLI argument templates per canonical client name.
	// Placeholders "{packageDir}" and "{targetDir}" are expanded without shell interpolation.
	InstallArgs map[string][]string
	// UndoArgs optionally overrides undo CLI argument templates per canonical client name.
	// Placeholders "{targetDir}", "{backupDir}", and "{installedName}" are expanded.
	UndoArgs map[string][]string
	// Timeout caps CLI execution duration; defaults to 60s.
	Timeout time.Duration
	// PATH overrides the clean subprocess PATH; defaults to safe minimal PATH.
	PATH string
	// HomeDir optionally overrides HOME passed to the live CLI subprocess; defaults to os.Getenv("HOME").
	HomeDir string
	// DisableFallback, when true, returns an error instead of falling back to defaultFSInstaller
	// when a CLI binary is not available for the client.
	DisableFallback bool
}

// NewExecLiveInstaller constructs an ExecLiveInstaller with safe defaults and FS fallback enabled.
func NewExecLiveInstaller() *ExecLiveInstaller {
	return &ExecLiveInstaller{
		BinaryPaths: make(map[string]string),
		InstallArgs: make(map[string][]string),
		UndoArgs:    make(map[string][]string),
		Timeout:     defaultLiveInstallTimeout,
	}
}

func shouldSnapshotPrior(inst LiveInstaller) bool {
	if _, isDefault := inst.(defaultFSInstaller); isDefault {
		return true
	}
	if _, isExec := inst.(*ExecLiveInstaller); isExec {
		return true
	}
	return false
}

// UsesCLI reports whether ExecLiveInstaller will invoke a real CLI executable (and its resolved path)
// vs falling back to defaultFSInstaller for clientName.
func (e *ExecLiveInstaller) UsesCLI(clientName string) (binPath string, ok bool) {
	if e == nil {
		return "", false
	}
	normClient, _, err := NormalizeClientName(clientName)
	if err != nil {
		return "", false
	}
	if e.BinaryPaths != nil {
		if explicit, exists := e.BinaryPaths[normClient]; exists {
			if strings.TrimSpace(explicit) == "" {
				return "", false
			}
			return resolveExecutablePath(explicit)
		}
	}
	// Claude Code and Antigravity CLI both have empirically verified `plugin install` subcommands (Spike F, D-14).
	switch normClient {
	case ClientClaude:
		return resolveExecutablePath("claude")
	case ClientAntigravity:
		return resolveExecutablePath("agy")
	}
	return "", false
}

func (e *ExecLiveInstaller) buildInstallArgs(normClient, packageDir, targetDir string) []string {
	if e != nil && e.InstallArgs != nil {
		if tmpl, ok := e.InstallArgs[normClient]; ok && len(tmpl) > 0 {
			out := make([]string, len(tmpl))
			for i, arg := range tmpl {
				s := strings.ReplaceAll(arg, "{packageDir}", packageDir)
				s = strings.ReplaceAll(s, "{targetDir}", targetDir)
				out[i] = s
			}
			return out
		}
	}
	switch normClient {
	case ClientClaude:
		return []string{"plugin", "install", packageDir}
	case ClientCodex:
		return []string{"skills", "install", packageDir}
	case ClientAntigravity:
		return []string{"plugin", "install", packageDir}
	default:
		return []string{"install", packageDir}
	}
}

// CommandPreview returns the exact read-only command string shown to the author before confirmation (F-44).
func (e *ExecLiveInstaller) CommandPreview(clientName, packageDir, targetDir string) string {
	normClient, _, err := NormalizeClientName(clientName)
	if err != nil {
		return defaultFSInstaller{}.CommandPreview(clientName, packageDir, targetDir)
	}
	binPath, ok := e.UsesCLI(normClient)
	if !ok {
		return defaultFSInstaller{}.CommandPreview(normClient, packageDir, targetDir)
	}
	args := e.buildInstallArgs(normClient, packageDir, targetDir)
	return formatCommandPreview(binPath, args)
}

// UndoPreview returns the exact deterministic undo command capturing prior state & backupDir (F-44).
func (e *ExecLiveInstaller) UndoPreview(clientName, targetDir, backupDir string, prior LiveClientStatus) string {
	normClient, _, err := NormalizeClientName(clientName)
	if err != nil {
		return defaultFSInstaller{}.UndoPreview(clientName, targetDir, backupDir, prior)
	}
	binPath, ok := e.UsesCLI(normClient)
	if !ok {
		return defaultFSInstaller{}.UndoPreview(normClient, targetDir, backupDir, prior)
	}

	installedName := prior.InstalledName
	if installedName == "" {
		installedName = filepath.Base(targetDir)
	}

	if e.UndoArgs != nil {
		if tmpl, exists := e.UndoArgs[normClient]; exists && len(tmpl) > 0 {
			args := make([]string, len(tmpl))
			for i, arg := range tmpl {
				s := strings.ReplaceAll(arg, "{targetDir}", targetDir)
				s = strings.ReplaceAll(s, "{backupDir}", backupDir)
				s = strings.ReplaceAll(s, "{installedName}", installedName)
				args[i] = s
			}
			return formatCommandPreview(binPath, args)
		}
	}

	if !prior.Installed {
		if normClient == ClientClaude || normClient == ClientAntigravity {
			return fmt.Sprintf("%s && rm -rf -- %s",
				formatCommandPreview(binPath, []string{"plugin", "uninstall", installedName}),
				shellQuote(targetDir),
			)
		}
		return fmt.Sprintf("rm -rf -- %s", shellQuote(targetDir))
	}

	restoreFS := fmt.Sprintf("rm -rf -- %s && cp -R -- %s %s",
		shellQuote(targetDir), shellQuote(backupDir), shellQuote(targetDir))
	if normClient == ClientClaude || normClient == ClientAntigravity {
		return fmt.Sprintf("%s && %s",
			restoreFS,
			formatCommandPreview(binPath, []string{"plugin", "install", targetDir}),
		)
	}
	return restoreFS
}

// Install runs the resolved vendor CLI with clean minimal env and bounded timeout,
// or falls back to defaultFSInstaller when no CLI is available (unless DisableFallback is true).
func (e *ExecLiveInstaller) Install(ctx context.Context, clientName, packageDir, targetDir string) (string, error) {
	if isSlotDirectory(targetDir) {
		return "", fmt.Errorf("%w: %s", ErrSlotContaminationRefused, targetDir)
	}
	normClient, _, err := NormalizeClientName(clientName)
	if err != nil {
		return "", err
	}

	binPath, ok := e.UsesCLI(normClient)
	if !ok {
		if e != nil && e.DisableFallback {
			return "", fmt.Errorf("live client CLI binary for %q is not available", normClient)
		}
		return defaultFSInstaller{}.Install(ctx, normClient, packageDir, targetDir)
	}

	args := e.buildInstallArgs(normClient, packageDir, targetDir)
	homeDir := strings.TrimSpace(e.HomeDir)
	if homeDir == "" {
		homeDir = os.Getenv("HOME")
	}

	// Clean minimal environment: ZERO inherited API keys, GitHub tokens, or cloud credentials (N-08).
	env := []string{
		"PATH=" + publishSafePATH(e.PATH),
		"HOME=" + homeDir,
		"TMPDIR=" + os.TempDir(),
		"NO_COLOR=1",
		"ZOOROMPT_LIVE_CLIENT=" + normClient,
		"ZOOROMPT_LIVE_TARGET_DIR=" + targetDir,
		"ZOOROMPT_PACKAGE_DIR=" + packageDir,
	}

	timeout := e.Timeout
	if timeout <= 0 {
		timeout = defaultLiveInstallTimeout
	}

	outStr, timedOut, cancelled, execErr := runBoundedCLI(ctx, timeout, binPath, args, env)
	if cancelled {
		return outStr, fmt.Errorf("live client CLI %s cancelled: %w", normClient, context.Canceled)
	}
	if timedOut {
		return outStr, fmt.Errorf("live client CLI %s timed out after %s: %w", normClient, timeout, context.DeadlineExceeded)
	}
	if execErr != nil {
		if isShimMissingBinary(outStr) && (e == nil || !e.DisableFallback) {
			return defaultFSInstaller{}.Install(ctx, normClient, packageDir, targetDir)
		}
		if outStr != "" {
			return outStr, fmt.Errorf("live client CLI %s failed (%v): %s", normClient, execErr, outStr)
		}
		return "", fmt.Errorf("live client CLI %s failed: %w", normClient, execErr)
	}
	if outStr == "" {
		return fmt.Sprintf("cli(%s): installed %s into %s", filepath.Base(binPath), packageDir, targetDir), nil
	}
	return fmt.Sprintf("cli(%s): %s", filepath.Base(binPath), outStr), nil
}

// --- Default Safe Contained Filesystem Installer ---

type defaultFSInstaller struct{}

func (defaultFSInstaller) CommandPreview(clientName, packageDir, targetDir string) string {
	return fmt.Sprintf("zoorompt-install --client %s --from %s --to %s",
		shellQuote(clientName), shellQuote(packageDir), shellQuote(targetDir))
}

func (defaultFSInstaller) UndoPreview(_ string, targetDir, backupDir string, prior LiveClientStatus) string {
	if !prior.Installed {
		return fmt.Sprintf("rm -rf -- %s", shellQuote(targetDir))
	}
	return fmt.Sprintf("rm -rf -- %s && cp -R -- %s %s",
		shellQuote(targetDir), shellQuote(backupDir), shellQuote(targetDir))
}

func (defaultFSInstaller) Install(_ context.Context, _, packageDir, targetDir string) (string, error) {
	pkgFiles, pkgModes, err := readContainedDir(packageDir)
	if err != nil {
		return "", err
	}

	// Remove stale files inside existing targetDir (strictly contained, N-12) that are absent from the new bundle.
	if info, statErr := os.Lstat(targetDir); statErr == nil && info.IsDir() {
		existingFiles, _, readErr := readContainedDir(targetDir)
		if readErr != nil {
			return "", readErr
		}
		for _, oldRel := range sortedKeys(existingFiles) {
			if _, keep := pkgFiles[oldRel]; keep {
				continue
			}
			canonOld, cErr := osx.ContainPath(targetDir, filepath.FromSlash(oldRel))
			if cErr != nil {
				return "", cErr
			}
			if rmErr := os.Remove(canonOld); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return "", rmErr
			}
		}
		pruneEmptyDirs(targetDir)
	}

	if err := writeContainedPackage(targetDir, pkgFiles, pkgModes); err != nil {
		return "", err
	}
	return fmt.Sprintf("installed %d files into %s", len(pkgFiles), targetDir), nil
}

func pruneEmptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	// Remove deepest directories first; os.Remove only removes empty dirs.
	sort.Slice(dirs, func(i, j int) bool {
		return len(dirs[i]) > len(dirs[j])
	})
	for _, d := range dirs {
		_ = os.Remove(d)
	}
}

// --- Metadata, Slot Contamination & Shell Quoting Helpers ---

func inspectInstalledMetadata(targetFormat string, files map[string][]byte) extractedMeta {
	switch targetFormat {
	case TargetClaudePlugin:
		if raw, ok := files[".claude-plugin/plugin.json"]; ok {
			var pm claudePluginManifest
			if err := json.Unmarshal(raw, &pm); err == nil && pm.Name != "" {
				return extractedMeta{name: pm.Name, description: pm.Description, semVer: pm.Version}
			}
		}
	case TargetAgyPlugin:
		if raw, ok := files[".antigravity-plugin/plugin.json"]; ok {
			var am agyPluginManifest
			if err := json.Unmarshal(raw, &am); err == nil && am.Name != "" {
				return extractedMeta{name: am.Name, description: am.Description, semVer: am.Version}
			}
		}
	case TargetCodexSkill:
		for _, p := range sortedKeys(files) {
			if strings.HasPrefix(p, ".agents/skills/") && path.Base(p) == "SKILL.md" {
				fm := parseSkillFrontmatter(files[p])
				if fm.name != "" {
					return fm
				}
			}
		}
	}
	// Fallback to any SKILL.md frontmatter.
	for _, p := range sortedKeys(files) {
		if path.Base(p) == "SKILL.md" {
			fm := parseSkillFrontmatter(files[p])
			if fm.name != "" {
				return fm
			}
		}
	}
	return extractedMeta{}
}

func formatPriorState(prior LiveClientStatus) string {
	if !prior.Installed {
		return "absent"
	}
	name := prior.InstalledName
	if name == "" {
		name = "unknown"
	}
	ver := prior.InstalledVersion
	if ver == "" {
		ver = "unversioned"
	}
	digest := prior.InstalledDigest
	if len(digest) > 12 {
		digest = digest[:12]
	}
	return fmt.Sprintf("installed:%s@%s (digest=%s, files=%d)", name, ver, digest, len(prior.Files))
}

func resolveUndoBackupDir(absTargetDir, requestedBackupDir string, prior LiveClientStatus) string {
	if !prior.Installed {
		return ""
	}
	if strings.TrimSpace(requestedBackupDir) != "" {
		absBackup, err := filepath.Abs(requestedBackupDir)
		if err == nil {
			return absBackup
		}
		return requestedBackupDir
	}
	tag := prior.InstalledDigest
	if len(tag) > 12 {
		tag = tag[:12]
	}
	if tag == "" {
		tag = "prior"
	}
	return filepath.Join(filepath.Dir(absTargetDir), fmt.Sprintf(".zoorompt-undo-%s-%s", filepath.Base(absTargetDir), tag))
}

// isSlotDirectory detects whether targetPath (raw or after canonical symlink resolution)
// points to or resides inside any isolated experiment runs/slot-* directory (F-44, D-14).
func isSlotDirectory(targetPath string) bool {
	if strings.TrimSpace(targetPath) == "" {
		return false
	}
	candidates := []string{filepath.Clean(targetPath)}
	if abs, err := filepath.Abs(targetPath); err == nil {
		candidates = append(candidates, abs)
		if resolved := resolveCanonicalBestEffort(abs); resolved != "" {
			candidates = append(candidates, resolved)
		}
	}
	for _, c := range candidates {
		segs := strings.Split(filepath.ToSlash(c), "/")
		for i, seg := range segs {
			if strings.HasPrefix(seg, "slot-") && i > 0 && segs[i-1] == "runs" {
				return true
			}
		}
	}
	return false
}

func resolveCanonicalBestEffort(absPath string) string {
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		return resolved
	}
	var tail []string
	cur := absPath
	for {
		parent := filepath.Dir(cur)
		tail = append([]string{filepath.Base(cur)}, tail...)
		if parent == cur {
			return absPath
		}
		if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{resolvedParent}, tail...)
			return filepath.Join(parts...)
		}
		cur = parent
	}
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
