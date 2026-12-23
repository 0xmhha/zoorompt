package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/api"
	"github.com/0xmhha/zoorompt/internal/backup"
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
	zsync "github.com/0xmhha/zoorompt/internal/sync"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

const maxRecoveryCodeInputBytes = 4096

// --- Shared CLI Helpers ---

func writeJSONOut(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func resolveProjectID(ctx context.Context, st *store.Store, idOrName string) (string, error) {
	trimmed := strings.TrimSpace(idOrName)
	if trimmed == "" {
		return "", errors.New("project ID or name is required")
	}
	if p, err := st.GetProject(ctx, trimmed); err == nil {
		return p.ID, nil
	}
	projects, err := st.ListProjects(ctx)
	if err != nil {
		return "", fmt.Errorf("list projects: %w", err)
	}
	for _, p := range projects {
		if p.Name == trimmed {
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("project %q not found", trimmed)
}

func splitCSVFlag(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// readRecoveryCodeSecure reads an age recovery code strictly from a file or stdin (NEVER from argv, N-08).
func readRecoveryCodeSecure(codeFile string, stdin io.Reader) (string, error) {
	var raw []byte
	var err error
	if strings.TrimSpace(codeFile) != "" {
		f, oErr := os.Open(strings.TrimSpace(codeFile))
		if oErr != nil {
			return "", fmt.Errorf("open recovery code file: %w", oErr)
		}
		defer f.Close()
		raw, err = io.ReadAll(io.LimitReader(f, maxRecoveryCodeInputBytes))
		if err != nil {
			return "", fmt.Errorf("read recovery code file: %w", err)
		}
	} else {
		if stdin == nil {
			return "", errors.New("no stdin provided; pass recovery code via stdin or --code-file")
		}
		raw, err = io.ReadAll(io.LimitReader(stdin, maxRecoveryCodeInputBytes))
		if err != nil {
			return "", fmt.Errorf("read recovery code from stdin: %w", err)
		}
	}
	code := strings.TrimSpace(string(raw))
	if code == "" {
		return "", errors.New("recovery code input is empty")
	}
	return code, nil
}

func loadPersistedSyncConfig(dataDir string) api.SyncConfigDTO {
	if strings.TrimSpace(dataDir) == "" {
		return api.SyncConfigDTO{}
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "sync_config.json"))
	if err != nil {
		return api.SyncConfigDTO{}
	}
	var cfg api.SyncConfigDTO
	if json.Unmarshal(raw, &cfg) != nil {
		return api.SyncConfigDTO{}
	}
	return cfg
}

// ============================================================================
// 1. zoorompt backup <run|verify|restore|import-key> (F-26, D-10b, N-08, N-12)
// ============================================================================

func printBackupUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt backup <run|verify|restore|import-key> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  run         Create an encrypted age/zstd snapshot archive (prints recovery code ONCE on first key)")
	fmt.Fprintln(w, "  verify      Run a clean temporary Tar-Slip-safe restore verification against an archive")
	fmt.Fprintln(w, "  restore     Decrypt, verify, and restore an archive into a target data directory outside git")
	fmt.Fprintln(w, "  import-key  Import a recovery code from stdin or --code-file into Keychain (NEVER via CLI argv)")
}

func runBackupCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printBackupUsage(stdout)
		return 0
	}
	switch args[0] {
	case "run":
		return runBackupCreate(args[1:], stdout, stderr)
	case "verify":
		return runBackupVerify(args[1:], stdin, stdout, stderr)
	case "restore":
		return runBackupRestore(args[1:], stdin, stdout, stderr)
	case "import-key":
		return runBackupImportKey(args[1:], stdin, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "zoorompt backup: unknown subcommand %q\n\n", args[0])
		printBackupUsage(stderr)
		return 2
	}
}

func runBackupCreate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("backup run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	target := fs.String("target", "", "Output .tar.zst.age file or directory (defaults to saved config or <data-dir>/backups)")
	confirmRemote := fs.Bool("confirm-remote", false, "Confirm D-10b remote/synced backup target & recovery code custody")
	useDrive := fs.Bool("use-drive", false, "Upload locally age-encrypted archive to Google Drive (drive.file scope)")
	driveFolder := fs.String("drive-folder", "", "Optional Google Drive folder ID")
	storagePlugin := fs.String("storage-plugin", "", "Optional storage plugin install ID")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup run: %v\n", err)
		return 1
	}
	defer st.Close()

	kc, _ := openKeychain(nil, stderr)
	sec := secrets.NewStore(kc, "")
	gate := egress.NewGate(st, nil, nil)

	savedCfg, _ := loadPersistedBackupConfig(*dataDir)
	targetPath := strings.TrimSpace(*target)
	if targetPath == "" {
		targetPath = strings.TrimSpace(savedCfg.TargetPath)
	}
	if targetPath == "" && !*useDrive && strings.TrimSpace(*storagePlugin) == "" {
		targetPath = filepath.Join(*dataDir, "backups")
	}
	if targetPath != "" && !strings.HasSuffix(strings.ToLower(targetPath), ".age") {
		if _, statErr := os.Stat(targetPath); os.IsNotExist(statErr) {
			if mkErr := os.MkdirAll(targetPath, 0o700); mkErr != nil {
				fmt.Fprintf(stderr, "zoorompt backup run: create target dir: %v\n", mkErr)
				return 1
			}
		}
	}

	var pluginHost *plugins.Host
	var invoker plugins.PluginInvoker
	if strings.TrimSpace(*storagePlugin) != "" {
		pluginHost = plugins.NewHost(plugins.HostConfig{
			DataDir: *dataDir,
			Store:   st,
			Gate:    gate,
		})
		defer pluginHost.Close(ctx)
		invoker = pluginHost
	}

	var driveUploader backup.DriveUploader
	folderID := strings.TrimSpace(*driveFolder)
	if *useDrive {
		if folderID == "" {
			folderID = savedCfg.DriveFolderID
		}
		du, duErr := backup.NewHTTPDriveUploader(gate, sec, backup.HTTPDriveConfig{})
		if duErr != nil {
			fmt.Fprintf(stderr, "zoorompt backup run: %v\n", duErr)
			return 1
		}
		driveUploader = du
	}

	summary, err := backup.RunBackup(ctx, st, gate, sec, backup.BackupRequest{
		Actor:                      "author",
		TargetPath:                 targetPath,
		DataDir:                    *dataDir,
		BlobDir:                    filepath.Join(*dataDir, "blobs"),
		ConfirmedRemoteAndRecovery: *confirmRemote,
		StoragePluginInstallID:     strings.TrimSpace(*storagePlugin),
		PluginInvoker:              invoker,
		DriveUploader:              driveUploader,
		DriveFolderID:              folderID,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup run: %v\n", err)
		return 1
	}

	if *asJSON {
		out := struct {
			OK               bool                 `json:"ok"`
			Summary          backup.BackupSummary `json:"summary"`
			RecoveryCodeOnce string               `json:"recoveryCodeOnce,omitempty"`
		}{
			OK:      true,
			Summary: summary,
		}
		// 02-design.md §14 / N-08: expose one-time recovery code ONLY when a brand-new key was generated.
		if summary.CreatedNewKey && summary.RecoveryCode != "" {
			out.RecoveryCodeOnce = summary.RecoveryCode
		}
		writeJSONOut(stdout, out)
		return 0
	}

	fmt.Fprintf(stdout, "Backup created: %s\n", summary.BackupID)
	if summary.ArchivePath != "" {
		fmt.Fprintf(stdout, "Archive: %s (%d bytes, sha256=%s)\n", summary.ArchivePath, summary.ArchiveSizeBytes, shortHash(summary.ArchiveSHA256))
	}
	fmt.Fprintf(stdout, "Blobs: %d included, %d skipped | Max class: %s | Verified: %v\n",
		len(summary.Manifest.IncludedBlobHashes), len(summary.Manifest.SkippedBlobHashes), summary.Manifest.MaxDataClass, summary.Verified)
	if summary.CreatedNewKey && summary.RecoveryCode != "" {
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "=========================================================================")
		fmt.Fprintln(stdout, "IMPORTANT — SAVE THIS ONE-TIME RECOVERY CODE NOW (02-design.md §14):")
		fmt.Fprintln(stdout, "  "+summary.RecoveryCode)
		fmt.Fprintln(stdout, "This code is printed ONLY ONCE and is never written to disk or logs.")
		fmt.Fprintln(stdout, "Store it in an offline password manager to restore backups on a new Mac.")
		fmt.Fprintln(stdout, "=========================================================================")
	}
	if summary.ArchivePath != "" {
		fmt.Fprintf(stdout, "Next: verify archive with `zoorompt backup verify --archive %s`\n", summary.ArchivePath)
	}
	return 0
}

func runBackupVerify(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("backup verify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	archivePath := fs.String("archive", "", "Path to .tar.zst.age backup archive (required)")
	baseBlobDir := fs.String("base-blob-dir", "", "Optional base blobs directory for incremental backup verification")
	codeFile := fs.String("code-file", "", "Optional file containing age recovery code (instead of Keychain)")
	codeStdin := fs.Bool("code-stdin", false, "Read age recovery code from stdin instead of Keychain (N-08)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "zoorompt backup verify: unexpected positional arguments (never pass recovery codes via argv, N-08)")
		return 2
	}
	if strings.TrimSpace(*archivePath) == "" {
		fmt.Fprintln(stderr, "zoorompt backup verify: --archive is required")
		return 2
	}

	ctx := context.Background()
	var identity *age.X25519Identity
	var err error
	if strings.TrimSpace(*codeFile) != "" || *codeStdin {
		code, rErr := readRecoveryCodeSecure(*codeFile, stdin)
		if rErr != nil {
			fmt.Fprintf(stderr, "zoorompt backup verify: %v\n", rErr)
			return 1
		}
		identity, err = backup.ParseRecoveryCode(code)
	} else {
		kc, _ := openKeychain(nil, stderr)
		sec := secrets.NewStore(kc, "")
		identity, err = backup.LoadIdentity(ctx, sec)
	}
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup verify: %v\n", err)
		return 1
	}

	blobsDir := strings.TrimSpace(*baseBlobDir)
	if blobsDir == "" && strings.TrimSpace(*dataDir) != "" {
		blobsDir = filepath.Join(*dataDir, "blobs")
	}

	report, err := backup.VerifyRestore(ctx, strings.TrimSpace(*archivePath), identity, blobsDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup verify: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, report)
		return 0
	}
	fmt.Fprintf(stdout, "Backup verified: %s\n", report.ArchivePath)
	fmt.Fprintf(stdout, "Integrity OK: %v | Tables: %d | Blobs verified: %d (base: %d) | Bytes read: %d\n",
		report.IntegrityCheckOK, len(report.TableCounts), report.BlobsVerified, report.BaseBlobsVerified, report.TotalBytesRead)
	return 0
}

func runBackupRestore(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("backup restore", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to existing zoorompt data directory (for optional base blobs)")
	archivePath := fs.String("archive", "", "Path to .tar.zst.age backup archive (required)")
	targetDir := fs.String("target-dir", "", "Target data directory to restore into (must be outside git, N-07; required)")
	overwrite := fs.Bool("overwrite", false, "Allow overwriting a non-empty target directory")
	codeFile := fs.String("code-file", "", "Optional file containing age recovery code (N-08)")
	codeStdin := fs.Bool("code-stdin", false, "Read age recovery code from stdin (N-08)")
	importIdentity := fs.Bool("import-identity", false, "Import provided recovery code into local Keychain after restore")
	baseBlobDir := fs.String("base-blob-dir", "", "Optional base blobs directory for incremental archives")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "zoorompt backup restore: unexpected positional arguments (never pass recovery codes via argv, N-08)")
		return 2
	}
	if strings.TrimSpace(*archivePath) == "" || strings.TrimSpace(*targetDir) == "" {
		fmt.Fprintln(stderr, "zoorompt backup restore: --archive and --target-dir are required")
		return 2
	}

	var recoveryCode string
	if strings.TrimSpace(*codeFile) != "" || *codeStdin {
		code, err := readRecoveryCodeSecure(*codeFile, stdin)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt backup restore: %v\n", err)
			return 1
		}
		recoveryCode = code
	}

	kc, _ := openKeychain(nil, stderr)
	sec := secrets.NewStore(kc, "")

	blobsDir := strings.TrimSpace(*baseBlobDir)
	if blobsDir == "" && strings.TrimSpace(*dataDir) != "" {
		blobsDir = filepath.Join(*dataDir, "blobs")
	}

	res, err := backup.RestoreToDir(context.Background(), backup.RestoreRequest{
		ArchivePath:    strings.TrimSpace(*archivePath),
		TargetDataDir:  strings.TrimSpace(*targetDir),
		Overwrite:      *overwrite,
		RecoveryCode:   recoveryCode,
		Secrets:        sec,
		ImportIdentity: *importIdentity,
		BaseBlobDir:    blobsDir,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup restore: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, res)
		return 0
	}
	fmt.Fprintf(stdout, "Restored backup into %s\n", res.TargetDataDir)
	fmt.Fprintf(stdout, "DB: %s | Integrity OK: %v | Blobs restored: %d (base copied: %d)\n",
		res.DBPath, res.IntegrityCheckOK, res.BlobsRestored, res.BaseBlobsCopied)
	return 0
}

func runBackupImportKey(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("backup import-key", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	_ = fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	codeFile := fs.String("code-file", "", "Optional path to file containing recovery code (reads from stdin when omitted)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	// N-08: NEVER accept recovery code as a CLI positional argument or flag.
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "zoorompt backup import-key: recovery code must NOT be passed as a CLI argument (N-08); pipe via stdin or use --code-file")
		return 2
	}

	code, err := readRecoveryCodeSecure(*codeFile, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup import-key: %v\n", err)
		return 1
	}

	kc, _ := openKeychain(nil, stderr)
	sec := secrets.NewStore(kc, "")
	id, err := backup.ImportRecoveryCode(context.Background(), sec, code)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt backup import-key: %v\n", err)
		return 1
	}

	pub := id.Recipient().String()
	if *asJSON {
		writeJSONOut(stdout, map[string]any{
			"ok":                 true,
			"imported":           true,
			"recipientPublicKey": pub,
		})
		return 0
	}
	fmt.Fprintf(stdout, "Imported backup recovery identity into Keychain (recipient=%s)\n", pub)
	return 0
}

// ============================================================================
// 2. zoorompt sync run (F-27, D-07, D-12, N-08)
// ============================================================================

func printSyncUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt sync run [--data-dir PATH] [--s3-endpoint URL] [--s3-bucket NAME] [--s3-region REGION] [--push-only] [--pull-only] [--json]")
}

func runSyncCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printSyncUsage(stdout)
		return 0
	}
	if args[0] != "run" {
		fmt.Fprintf(stderr, "zoorompt sync: unknown subcommand %q\n\n", args[0])
		printSyncUsage(stderr)
		return 2
	}

	fs := flag.NewFlagSet("sync run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	s3Endpoint := fs.String("s3-endpoint", "", "S3-compatible object store HTTPS endpoint")
	s3Bucket := fs.String("s3-bucket", "", "S3 bucket name")
	s3Region := fs.String("s3-region", "", "S3 region (default us-east-1)")
	pushOnly := fs.Bool("push-only", false, "Only push local rows/blobs to cloud")
	pullOnly := fs.Bool("pull-only", false, "Only pull remote shareable rows/blobs")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	saved := loadPersistedSyncConfig(*dataDir)
	ep := strings.TrimSpace(*s3Endpoint)
	if ep == "" {
		ep = strings.TrimSpace(saved.S3Endpoint)
	}
	bucket := strings.TrimSpace(*s3Bucket)
	if bucket == "" {
		bucket = strings.TrimSpace(saved.S3Bucket)
	}
	region := strings.TrimSpace(*s3Region)
	if region == "" {
		region = strings.TrimSpace(saved.S3Region)
	}

	syncCfg := zsync.SyncConfig{
		S3Endpoint: ep,
		S3Bucket:   bucket,
		S3Region:   region,
		PushOnly:   *pushOnly,
		PullOnly:   *pullOnly,
		Actor:      "author",
	}
	if err := syncCfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "zoorompt sync run: %v\n", zsync.RedactSyncError(err))
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt sync run: %v\n", err)
		return 1
	}
	defer st.Close()

	kc, _ := openKeychain(nil, stderr)
	sec := secrets.NewStore(kc, "")
	gate := egress.NewGate(st, nil, nil)
	pluginHost := plugins.NewHost(plugins.HostConfig{
		DataDir: *dataDir,
		Store:   st,
		Gate:    gate,
	})
	defer pluginHost.Close(ctx)
	gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}

	pg, err := zsync.ConnectPGXFromSecrets(ctx, sec)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt sync run: %v\n", zsync.RedactSyncError(err))
		return 1
	}
	defer pg.Close(context.Background())

	s3Obj, err := zsync.NewHTTPObjectStoreFromSecrets(ctx, zsync.HTTPObjectStoreConfig{
		Endpoint: ep,
		Bucket:   bucket,
		Region:   region,
		Gate:     gate,
	}, sec)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt sync run: %v\n", zsync.RedactSyncError(err))
		return 1
	}

	report, err := zsync.RunSync(ctx, zsync.SyncRequest{
		Store:    st,
		Gate:     gate,
		Remote:   pg,
		Objects:  s3Obj,
		Actor:    "author",
		PushOnly: *pushOnly,
		PullOnly: *pullOnly,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt sync run: %v\n", zsync.RedactSyncError(err))
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, report)
		return 0
	}
	fmt.Fprintf(stdout, "Sync completed (RLS verified across %d tables)\n", report.TablesChecked)
	fmt.Fprintf(stdout, "Pushed: %d rows (%d redacted), %d blobs (%d redacted) | Pulled: %d rows, %d blobs | Skipped local-only: %d\n",
		report.TotalRowsPushed(), report.RedactedRowsPushed, report.TotalBlobsPushed(), report.RedactedBlobsPushed,
		report.RowsPulled, report.BlobsPulled, report.SkippedLocalOnly)
	return 0
}

// ============================================================================
// 3. zoorompt plugin <list|scan|install|disable|revoke> (F-28, F-41, F-49)
// ============================================================================

func printPluginUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt plugin <list|scan|install|disable|revoke> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  list     List installed plugins (add --catalog to inspect commit-pinned catalog)")
	fmt.Fprintln(w, "  scan     Run Layer 1 Install Guard static scan on --dir or --git <url>#<40-hex-sha>")
	fmt.Fprintln(w, "  install  Scan and install a plugin (prints Risk Report; requires explicit --approve)")
	fmt.Fprintln(w, "  disable  Stop and disable an installed plugin by --install-id")
	fmt.Fprintln(w, "  revoke   Immediately kill and permanently revoke an installed plugin by --install-id")
}

func runPluginCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printPluginUsage(stdout)
		return 0
	}
	switch args[0] {
	case "list":
		return runPluginList(args[1:], stdout, stderr)
	case "scan":
		return runPluginScan(args[1:], stdout, stderr)
	case "install":
		return runPluginInstall(args[1:], stdout, stderr)
	case "disable":
		return runPluginToggle(args[1:], false, stdout, stderr)
	case "revoke":
		return runPluginToggle(args[1:], true, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "zoorompt plugin: unknown subcommand %q\n\n", args[0])
		printPluginUsage(stderr)
		return 2
	}
}

func printPluginRiskReport(w io.Writer, report plugins.ScanReport) {
	fmt.Fprintf(w, "Plugin Risk Report\n")
	fmt.Fprintf(w, "  Verdict:     %s\n", report.Verdict)
	fmt.Fprintf(w, "  Plugin ID:   %s (version=%s, apiVersion=%d)\n", report.Manifest.ID, report.Manifest.Version, report.Manifest.APIVersion)
	fmt.Fprintf(w, "  Tree SHA256: %s\n", report.TreeSHA256)
	fmt.Fprintf(w, "  Extensions:  %s\n", strings.Join(report.Manifest.ExtensionPoints, ", "))
	fmt.Fprintf(w, "  Permissions: network=%v llmCalls=%v (maxUsd=%.2f) dataClasses=[%s] events=[%s]\n",
		report.RequestedPermissions.Network.Allowed,
		report.RequestedPermissions.LLMCalls.Allowed,
		report.RequestedPermissions.LLMCalls.MaxUSDPerCall,
		strings.Join(report.RequestedPermissions.DataClasses, ","),
		strings.Join(report.RequestedPermissions.Events, ","))
	fmt.Fprintf(w, "  Findings:    %d\n", len(report.Findings))
	for _, f := range report.Findings {
		fmt.Fprintf(w, "    [%s] %s (%s:%d) %s\n", f.Severity, f.Rule, f.File, f.Line, f.Message)
	}
}

func runPluginList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plugin list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	showCatalog := fs.Bool("catalog", false, "Also list commit-pinned catalog entries (F-41)")
	catalogPath := fs.String("catalog-path", "", "Optional explicit catalog JSON path")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt plugin list: %v\n", err)
		return 1
	}
	defer st.Close()

	installed, err := st.ListPluginsWithState(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt plugin list: %v\n", err)
		return 1
	}

	var catalog []plugins.CatalogEntry
	if *showCatalog {
		catPath, cErr := resolveCatalogPath(*catalogPath, *dataDir)
		if cErr != nil {
			fmt.Fprintf(stderr, "zoorompt plugin list: %v\n", cErr)
			return 1
		}
		host := plugins.NewHost(plugins.HostConfig{DataDir: *dataDir, Store: st})
		catalog, err = host.ListCatalog(catPath)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt plugin list: load catalog: %v\n", err)
			return 1
		}
	}

	if *asJSON {
		out := map[string]any{"installed": installed}
		if *showCatalog {
			out["catalog"] = catalog
		}
		writeJSONOut(stdout, out)
		return 0
	}

	if len(installed) == 0 {
		fmt.Fprintln(stdout, "No installed plugins.")
	} else {
		for _, p := range installed {
			fmt.Fprintf(stdout, "%s  %-36s  state=%-10s  trust=%-14s  tree=%s\n",
				p.Install.InstallID, p.Install.PluginID, p.Action, p.TrustTier, shortHash(p.Install.TreeSHA256))
		}
	}
	if *showCatalog {
		fmt.Fprintf(stdout, "\nCatalog entries (%d):\n", len(catalog))
		for _, c := range catalog {
			fmt.Fprintf(stdout, "  %-38s  ext=[%s]  commit=%s\n",
				c.ID, strings.Join(c.ExtensionPoints, ","), shortHash(c.CommitSHA))
		}
	}
	return 0
}

func runPluginScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plugin scan", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	srcDir := fs.String("dir", "", "Local plugin source directory")
	gitURL := fs.String("git", "", "Commit-pinned Git plugin URL (<url>#<40-hex-sha>)")
	asJSON := fs.Bool("json", false, "Emit JSON Risk Report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*srcDir) == "" && strings.TrimSpace(*gitURL) == "" {
		fmt.Fprintln(stderr, "zoorompt plugin scan: --dir or --git is required")
		return 2
	}

	host := plugins.NewHost(plugins.HostConfig{DataDir: *dataDir})
	report, err := host.ScanSource(context.Background(), *srcDir, *gitURL)
	if *asJSON {
		out := map[string]any{"report": report}
		if err != nil {
			out["error"] = err.Error()
		}
		writeJSONOut(stdout, out)
	} else {
		printPluginRiskReport(stdout, report)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt plugin scan: %v\n", err)
		}
	}
	if err != nil || report.Verdict == "block" {
		return 1
	}
	return 0
}

func runPluginInstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plugin install", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	srcDir := fs.String("dir", "", "Local plugin source directory")
	gitURL := fs.String("git", "", "Commit-pinned Git plugin URL (<url>#<40-hex-sha>)")
	trustTier := fs.String("trust-tier", plugins.TrustReviewedLocal, "Trust tier (reviewed-local|unverified)")
	approve := fs.Bool("approve", false, "Explicitly approve installation after reviewing the Risk Report (required)")
	overrideUnverified := fs.Bool("override-unverified", false, "Explicitly override unverified default block (D-17)")
	approveEscalation := fs.Bool("approve-escalation", false, "Explicitly approve permission escalation on upgrade")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*srcDir) == "" && strings.TrimSpace(*gitURL) == "" {
		fmt.Fprintln(stderr, "zoorompt plugin install: --dir or --git is required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt plugin install: %v\n", err)
		return 1
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)
	host := plugins.NewHost(plugins.HostConfig{
		DataDir: *dataDir,
		Store:   st,
		Gate:    gate,
	})
	defer host.Close(ctx)

	// Always scan and print Risk Report first.
	scanReport, scanErr := host.ScanSource(ctx, *srcDir, *gitURL)
	if !*asJSON {
		printPluginRiskReport(stdout, scanReport)
	}
	if scanErr != nil || scanReport.Verdict == "block" {
		if *asJSON {
			writeJSONOut(stdout, map[string]any{"ok": false, "report": scanReport, "error": fmt.Sprint(scanErr)})
		} else if scanErr != nil {
			fmt.Fprintf(stderr, "zoorompt plugin install: scan failed: %v\n", scanErr)
		}
		return 1
	}
	if !*approve {
		msg := "installation aborted: review the Risk Report above and re-run with --approve to confirm"
		if *asJSON {
			writeJSONOut(stdout, map[string]any{"ok": false, "approvalRequired": true, "report": scanReport, "message": msg})
		} else {
			fmt.Fprintln(stderr, "zoorompt plugin install: "+msg)
		}
		return 2
	}

	pws, report, err := host.InstallPlugin(ctx, plugins.InstallPluginRequest{
		SourceDir:          strings.TrimSpace(*srcDir),
		GitURL:             strings.TrimSpace(*gitURL),
		TrustTier:          strings.TrimSpace(*trustTier),
		Checklist:          map[string]any{"reviewedRiskReport": true, "approvedViaCLI": true},
		Reviewer:           "author",
		OverrideUnverified: *overrideUnverified,
		ApproveEscalation:  *approveEscalation,
	})
	if err != nil {
		if *asJSON {
			writeJSONOut(stdout, map[string]any{"ok": false, "report": report, "error": err.Error()})
		} else {
			fmt.Fprintf(stderr, "zoorompt plugin install: %v\n", err)
		}
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, map[string]any{"ok": true, "plugin": pws, "report": report})
		return 0
	}
	fmt.Fprintf(stdout, "Installed plugin %s (installId=%s, trust=%s, tree=%s)\n",
		pws.Install.PluginID, pws.Install.InstallID, pws.TrustTier, shortHash(pws.Install.TreeSHA256))
	return 0
}

func runPluginToggle(args []string, revoke bool, stdout, stderr io.Writer) int {
	verb := "disable"
	if revoke {
		verb = "revoke"
	}
	fs := flag.NewFlagSet("plugin "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	installID := fs.String("install-id", "", "Plugin install ULID (required)")
	reason := fs.String("reason", "", "Optional audit reason")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	id := strings.TrimSpace(*installID)
	if id == "" && fs.NArg() > 0 {
		id = strings.TrimSpace(fs.Arg(0))
	}
	if id == "" {
		fmt.Fprintf(stderr, "zoorompt plugin %s: --install-id is required\n", verb)
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt plugin %s: %v\n", verb, err)
		return 1
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)
	host := plugins.NewHost(plugins.HostConfig{DataDir: *dataDir, Store: st, Gate: gate})
	defer host.Close(ctx)

	if revoke {
		err = host.RevokePlugin(ctx, id, *reason)
	} else {
		err = host.DisablePlugin(ctx, id, *reason)
	}
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt plugin %s: %v\n", verb, err)
		return 1
	}

	status := "disabled"
	if revoke {
		status = "revoked"
	}
	if *asJSON {
		writeJSONOut(stdout, map[string]any{"ok": true, "installId": id, "status": status})
		return 0
	}
	fmt.Fprintf(stdout, "Plugin %s marked %s.\n", id, status)
	return 0
}

// ============================================================================
// 4. zoorompt publish <package|github|live-check> (F-42, F-43, F-44, D-14)
// ============================================================================

func printPublishUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt publish <package|github|live-check> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  package     Build & validate a cross-vendor bundle (claude-plugin|codex-skill|agy-plugin)")
	fmt.Fprintln(w, "  github      Publish a shareable-only release via GitHub PR, Tag, or Release (D-14)")
	fmt.Fprintln(w, "  live-check  Read-only inspection of an installed plugin/skill in a live agent client (F-44)")
}

func runPublishCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printPublishUsage(stdout)
		return 0
	}
	switch args[0] {
	case "package":
		return runPublishPackage(args[1:], stdout, stderr)
	case "github":
		return runPublishGitHub(args[1:], stdout, stderr)
	case "live-check":
		return runPublishLiveCheck(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "zoorompt publish: unknown subcommand %q\n\n", args[0])
		printPublishUsage(stderr)
		return 2
	}
}

func runPublishPackage(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("publish package", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	project := fs.String("project", "", "Optional project ID or name (records immutable local release when set)")
	versionID := fs.String("version", "", "Prompt version SHA-256 ID (required)")
	target := fs.String("target", "", "Target format: claude-plugin|codex-skill|agy-plugin (required)")
	outDir := fs.String("out-dir", "", "Output directory for packaged bundle (required unless --dry-run)")
	skillName := fs.String("skill-name", "", "Optional skill/plugin slug override")
	description := fs.String("description", "", "Optional package description")
	semVer := fs.String("semver", "", "Optional semantic version (e.g. 1.0.0)")
	publisher := fs.String("publisher", "", "Optional publisher name")
	dryRun := fs.Bool("dry-run", false, "Build & validate in memory without writing to --out-dir")
	recordRelease := fs.Bool("record-release", false, "Persist immutable store.Release row (requires --project)")
	asJSON := fs.Bool("json", false, "Emit JSON report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*versionID) == "" || strings.TrimSpace(*target) == "" {
		fmt.Fprintln(stderr, "zoorompt publish package: --version and --target are required")
		return 2
	}
	if !*dryRun && strings.TrimSpace(*outDir) == "" {
		fmt.Fprintln(stderr, "zoorompt publish package: --out-dir is required unless --dry-run is set")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt publish package: %v\n", err)
		return 1
	}
	defer st.Close()

	var projectID string
	if strings.TrimSpace(*project) != "" {
		projectID, err = resolveProjectID(ctx, st, *project)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt publish package: %v\n", err)
			return 1
		}
	} else if *recordRelease {
		fmt.Fprintln(stderr, "zoorompt publish package: --project is required with --record-release")
		return 2
	}

	gate := egress.NewGate(st, nil, nil)
	report, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
		VersionID:    strings.TrimSpace(*versionID),
		TargetFormat: strings.TrimSpace(*target),
		OutDir:       strings.TrimSpace(*outDir),
		SkillName:    strings.TrimSpace(*skillName),
		Description:  strings.TrimSpace(*description),
		SemVer:       strings.TrimSpace(*semVer),
		Publisher:    strings.TrimSpace(*publisher),
		Actor:        "author",
		DryRun:       *dryRun,
		CLIValidator: publish.NewExecCLIValidator(""),
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt publish package: %v\n", err)
		return 1
	}

	var releaseRow *store.Release
	if projectID != "" && (!*dryRun || *recordRelease) {
		rel, rErr := publish.RecordLocalRelease(ctx, st, projectID, report)
		if rErr != nil {
			fmt.Fprintf(stderr, "zoorompt publish package: record release: %v\n", rErr)
			return 1
		}
		releaseRow = &rel
	}

	if *asJSON {
		out := map[string]any{"ok": true, "report": report}
		if releaseRow != nil {
			out["release"] = releaseRow
		}
		writeJSONOut(stdout, out)
		return 0
	}
	fmt.Fprintf(stdout, "Packaged %s (%s) -> %s\n", report.SkillName, report.TargetFormat, report.OutDir)
	fmt.Fprintf(stdout, "Digest: %s | Files: %d | Valid: %v (validator=%s, usedCli=%v)\n",
		shortHash(report.PackageDigest), len(report.Files), report.Validation.Valid, report.Validation.Validator, report.Validation.UsedCLI)
	if releaseRow != nil {
		fmt.Fprintf(stdout, "Recorded release: %s\n", releaseRow.ID)
	}
	return 0
}

func runPublishGitHub(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("publish github", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	project := fs.String("project", "", "Project ID or name (required)")
	versionID := fs.String("version", "", "Prompt version SHA-256 ID (required)")
	target := fs.String("target", publish.TargetClaudePlugin, "Target format: claude-plugin|codex-skill|agy-plugin")
	ownerRepo := fs.String("owner-repo", "", "GitHub repository <owner>/<repo> (required)")
	mode := fs.String("mode", publish.PublishModePR, "Publish mode: pr|tag|release")
	branch := fs.String("branch", "", "Feature branch name for mode=pr (never main/master)")
	baseBranch := fs.String("base-branch", "main", "Base branch for mode=pr")
	tagName := fs.String("tag", "", "Tag name for mode=tag|release")
	commitSHA := fs.String("commit-sha", "", "40-hex merged commit SHA for mode=tag|release")
	title := fs.String("title", "", "PR title")
	body := fs.String("body", "", "PR or Release body")
	releaseName := fs.String("release-name", "", "GitHub Release title")
	citeExps := fs.String("cite-experiments", "", "Comma-separated shareable experiment IDs to cite in provenance")
	citeClaims := fs.String("cite-claims", "", "Comma-separated shareable claim IDs to cite in provenance")
	citeCases := fs.String("cite-cases", "", "Comma-separated shareable case IDs to cite in provenance")
	excludedCount := fs.Int("excluded-count", 0, "Anonymous count of non-shareable experiments omitted from provenance")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*project) == "" || strings.TrimSpace(*versionID) == "" || strings.TrimSpace(*ownerRepo) == "" {
		fmt.Fprintln(stderr, "zoorompt publish github: --project, --version, and --owner-repo are required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt publish github: %v\n", err)
		return 1
	}
	defer st.Close()

	projectID, err := resolveProjectID(ctx, st, *project)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt publish github: %v\n", err)
		return 1
	}

	kc, _ := openKeychain(nil, stderr)
	sec := secrets.NewStore(kc, "")
	gate := egress.NewGate(st, nil, nil)
	ghClient := publish.NewHTTPGitHubClient(sec, "")

	rel, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
		Store:        st,
		Gate:         gate,
		Client:       ghClient,
		ProjectID:    projectID,
		VersionID:    strings.TrimSpace(*versionID),
		TargetFormat: strings.TrimSpace(*target),
		OwnerRepo:    strings.TrimSpace(*ownerRepo),
		Mode:         strings.TrimSpace(*mode),
		BaseBranch:   strings.TrimSpace(*baseBranch),
		Branch:       strings.TrimSpace(*branch),
		Title:        strings.TrimSpace(*title),
		Body:         strings.TrimSpace(*body),
		TagName:      strings.TrimSpace(*tagName),
		CommitSHA:    strings.TrimSpace(*commitSHA),
		ReleaseName:  strings.TrimSpace(*releaseName),
		Actor:        "author",
		Citations: store.ReleaseCitations{
			ExperimentIDs: splitCSVFlag(*citeExps),
			ClaimIDs:      splitCSVFlag(*citeClaims),
			CaseIDs:       splitCSVFlag(*citeCases),
		},
		ExcludedNonShareableCount: *excludedCount,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt publish github: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, map[string]any{"ok": true, "release": rel})
		return 0
	}
	fmt.Fprintf(stdout, "Published GitHub release %s: repo=%s ref=%s commit=%s\n",
		rel.ID, rel.RepoURL, rel.GitRef, shortHash(rel.CommitSHA))
	return 0
}

func runPublishLiveCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("publish live-check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	_ = fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	client := fs.String("client", "", "Live agent client: claude|codex|agy (required)")
	targetDir := fs.String("target-dir", "", "Live client target plugin/skill directory to inspect read-only (required)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*client) == "" || strings.TrimSpace(*targetDir) == "" {
		fmt.Fprintln(stderr, "zoorompt publish live-check: --client and --target-dir are required")
		return 2
	}

	status, err := publish.CheckLiveClient(context.Background(), strings.TrimSpace(*client), strings.TrimSpace(*targetDir))
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt publish live-check: %v\n", err)
		return 1
	}
	if *asJSON {
		writeJSONOut(stdout, status)
		return 0
	}
	fmt.Fprintf(stdout, "Live client %s (%s) [read-only]: installed=%v target=%s\n",
		status.ClientName, status.TargetFormat, status.Installed, status.TargetDir)
	if status.Installed {
		fmt.Fprintf(stdout, "  Name=%s Version=%s Digest=%s Files=%d\n",
			status.InstalledName, status.InstalledVersion, shortHash(status.InstalledDigest), len(status.Files))
	}
	return 0
}

// ============================================================================
// 5. zoorompt tutorial <list|import|check|export-step> (F-45, F-46, D-15)
// ============================================================================

func printTutorialUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt tutorial <list|import|check|export-step> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  list         List imported interactive prompt-engineering workshops")
	fmt.Fprintln(w, "  import       Import a workshop from --dir or commit-pinned --git <url>#<40-hex-sha>")
	fmt.Fprintln(w, "  check        Grade a learner prompt edit against a workshop step in isolated slot-k")
	fmt.Fprintln(w, "  export-step  Export a shareable verified experiment into a re-importable workshop step")
}

func runTutorialCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printTutorialUsage(stdout)
		return 0
	}
	switch args[0] {
	case "list":
		return runTutorialList(args[1:], stdout, stderr)
	case "import":
		return runTutorialImport(args[1:], stdout, stderr)
	case "check":
		return runTutorialCheck(args[1:], stdout, stderr)
	case "export-step":
		return runTutorialExportStep(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "zoorompt tutorial: unknown subcommand %q\n\n", args[0])
		printTutorialUsage(stderr)
		return 2
	}
}

func runTutorialList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tutorial list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial list: %v\n", err)
		return 1
	}
	defer st.Close()

	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		WorkshopsDir: filepath.Join(*dataDir, "workshops"),
		GitCloner:    tutorial.NewExecGitCloner(),
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial list: %v\n", err)
		return 1
	}

	workshops := mgr.ListWorkshops()
	if *asJSON {
		writeJSONOut(stdout, map[string]any{"workshops": workshops})
		return 0
	}
	if len(workshops) == 0 {
		fmt.Fprintln(stdout, "No imported workshops.")
		return 0
	}
	for _, ws := range workshops {
		fmt.Fprintf(stdout, "%-24s  %-32s  steps=%d  commit=%s\n",
			ws.ID, ws.Name, len(ws.Steps), shortHash(ws.CommitSHA))
	}
	return 0
}

func runTutorialImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tutorial import", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	localDir := fs.String("dir", "", "Local workshop directory containing config.yml")
	gitURL := fs.String("git", "", "Commit-pinned Git workshop URL (<url>#<40-hex-sha>)")
	commitSHA := fs.String("commit-sha", "", "Optional 40-hex commit SHA paired with --git")
	project := fs.String("project", "", "Optional existing project ID or name")
	confirmElevation := fs.Bool("confirm-elevation", false, "Confirm D-10f data class elevation")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*localDir) == "" && strings.TrimSpace(*gitURL) == "" {
		fmt.Fprintln(stderr, "zoorompt tutorial import: --dir or --git is required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial import: %v\n", err)
		return 1
	}
	defer st.Close()

	var projectID string
	if strings.TrimSpace(*project) != "" {
		projectID, err = resolveProjectID(ctx, st, *project)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt tutorial import: %v\n", err)
			return 1
		}
	}

	gate := egress.NewGate(st, nil, nil)
	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		WorkshopsDir: filepath.Join(*dataDir, "workshops"),
		GitCloner:    tutorial.NewExecGitCloner(),
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial import: %v\n", err)
		return 1
	}

	ws, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
		LocalPath:        strings.TrimSpace(*localDir),
		GitURL:           strings.TrimSpace(*gitURL),
		CommitSHA:        strings.TrimSpace(*commitSHA),
		ProjectID:        projectID,
		ConfirmElevation: *confirmElevation,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial import: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, ws)
		return 0
	}
	fmt.Fprintf(stdout, "Imported workshop %s (%s): %d step(s), project=%s\n", ws.ID, ws.Name, len(ws.Steps), ws.ProjectID)
	return 0
}

func loadLearnerFilesFromPath(srcPath string) (map[string][]byte, error) {
	abs, err := filepath.Abs(srcPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		raw, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		return map[string][]byte{filepath.Base(abs): raw}, nil
	}
	files := make(map[string][]byte)
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == abs {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink refused in learner files: %s", p)
		}
		if d.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(abs, p)
		if rErr != nil {
			return rErr
		}
		contained, cErr := osx.ContainPath(abs, rel)
		if cErr != nil {
			return cErr
		}
		raw, rErr := os.ReadFile(contained)
		if rErr != nil {
			return rErr
		}
		files[filepath.ToSlash(rel)] = raw
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func runTutorialCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tutorial check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	workshopID := fs.String("workshop", "", "Workshop ID (required)")
	stepID := fs.String("step", "", "Step ID (required)")
	filePath := fs.String("file", "", "Path to edited learner prompt file or directory (required)")
	runner := fs.String("runner", runners.RunnerClaudeCode, "Runner name")
	model := fs.String("model", "", "Target model override (defaults to step target_model)")
	mode := fs.String("mode", runners.ModeHarness, "Execution mode (harness|controlled)")
	authMode := fs.String("auth-mode", "", "Auth mode (api_key|oauth|local)")
	costCap := fs.Float64("cost-cap", 0.50, "Positive USD cost cap (N-05)")
	approveTools := fs.Bool("approve-tools", false, "Explicitly approve step allowedTools (D-15)")
	answerDiff := fs.Bool("answer-diff", false, "Include ChangeUnit diff against verified reference answer")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*workshopID) == "" || strings.TrimSpace(*stepID) == "" || strings.TrimSpace(*filePath) == "" {
		fmt.Fprintln(stderr, "zoorompt tutorial check: --workshop, --step, and --file are required")
		return 2
	}

	learnerFiles, err := loadLearnerFilesFromPath(*filePath)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial check: load learner files: %v\n", err)
		return 1
	}

	ctx := context.Background()
	startProxy := *runner == runners.RunnerClaudeCode || *runner == runners.RunnerCodex || *runner == runners.RunnerAntigravity
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:    *dataDir,
		StartProxy: startProxy,
		WarnWriter: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial check: %v\n", err)
		return 1
	}
	defer rt.Close(context.Background())

	am := strings.TrimSpace(*authMode)
	if am == "" {
		if *runner == runners.RunnerOllama {
			am = runners.AuthModeLocal
		} else {
			am = runners.AuthModeAPIKey
		}
	}

	res, err := rt.Tutorial.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:   strings.TrimSpace(*workshopID),
		StepID:       strings.TrimSpace(*stepID),
		LearnerFiles: learnerFiles,
		Environment: engine.EnvironmentSpec{
			Runner:   strings.TrimSpace(*runner),
			Mode:     strings.TrimSpace(*mode),
			AuthMode: am,
			Model:    strings.TrimSpace(*model),
		},
		CostCapUSD:          *costCap,
		ApproveAllowedTools: *approveTools,
		IncludeAnswerDiff:   *answerDiff,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial check: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, res)
		return 0
	}
	fmt.Fprintf(stdout, "Tutorial check %s/%s: status=%s passed=%v cost=$%.4f cases=%d\n",
		res.WorkshopID, res.StepID, res.Status, res.Passed, res.TotalCostUSD, len(res.CaseResults))
	for _, fb := range res.Feedback {
		fmt.Fprintf(stdout, "  - %s\n", fb)
	}
	return 0
}

func runTutorialExportStep(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tutorial export-step", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	expID := fs.String("experiment", "", "Shareable experiment ULID to export (required)")
	outDir := fs.String("out-dir", "", "Output directory for exported workshop step (required)")
	claimID := fs.String("claim", "", "Optional shareable claim ULID")
	workshopID := fs.String("workshop-id", "", "Optional workshop ID")
	workshopName := fs.String("workshop-name", "", "Optional workshop name")
	stepID := fs.String("step-id", "", "Optional step ID (default step-01)")
	stepTitle := fs.String("step-title", "", "Optional step title")
	level := fs.String("level", "intermediate", "Difficulty level (beginner|intermediate|advanced)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*expID) == "" || strings.TrimSpace(*outDir) == "" {
		fmt.Fprintln(stderr, "zoorompt tutorial export-step: --experiment and --out-dir are required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial export-step: %v\n", err)
		return 1
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)
	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		WorkshopsDir: filepath.Join(*dataDir, "workshops"),
		GitCloner:    tutorial.NewExecGitCloner(),
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial export-step: %v\n", err)
		return 1
	}

	exp, err := mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: strings.TrimSpace(*expID),
		ClaimID:      strings.TrimSpace(*claimID),
		WorkshopID:   strings.TrimSpace(*workshopID),
		WorkshopName: strings.TrimSpace(*workshopName),
		StepID:       strings.TrimSpace(*stepID),
		StepTitle:    strings.TrimSpace(*stepTitle),
		Level:        strings.TrimSpace(*level),
		OutDir:       strings.TrimSpace(*outDir),
		Actor:        "author",
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt tutorial export-step: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, exp)
		return 0
	}
	fmt.Fprintf(stdout, "Exported shareable workshop step %s/%s -> %s (%d files)\n",
		exp.WorkshopID, exp.StepID, exp.OutDir, len(exp.FilesWritten))
	return 0
}

// ============================================================================
// 6. zoorompt review (F-17, F-18, F-19)
// ============================================================================

func runReviewCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	project := fs.String("project", "", "Project ID or name (required)")
	versionID := fs.String("version", "", "Prompt version SHA-256 ID (required)")
	targetModel := fs.String("target-model", "", "Target model whose 3-layer guide set is composed")
	vendor := fs.String("vendor", "", "Optional target vendor override")
	guideSetID := fs.String("guide-set", "", "Optional pre-composed guide_set ID")
	model := fs.String("model", "", "Reviewer model name (required)")
	provider := fs.String("provider", "", "Optional reviewer provider override (anthropic|openai|ollama)")
	effort := fs.String("effort", "", "Optional reasoning effort level")
	lensVersion := fs.String("lens-version", "", "Optional review lens version")
	maxCost := fs.Float64("max-cost", 0, "Optional maximum USD cost bound")
	forceRefresh := fs.Bool("force-refresh", false, "Bypass per-project review cache (F-19)")
	loopback := fs.Bool("loopback", false, "Force local loopback Ollama egress classification")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*project) == "" || strings.TrimSpace(*versionID) == "" || strings.TrimSpace(*model) == "" {
		fmt.Fprintln(stderr, "zoorompt review: --project, --version, and --model are required")
		return 2
	}

	ctx := context.Background()
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:    *dataDir,
		StartProxy: false,
		WarnWriter: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt review: %v\n", err)
		return 1
	}
	defer rt.Close(context.Background())

	projectID, err := resolveProjectID(ctx, rt.Store, *project)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt review: %v\n", err)
		return 1
	}

	resolvedRunner, _ := rt.router.resolveRunner(ctx, *provider, *model)
	isLoopback := *loopback || resolvedRunner == runners.RunnerOllama

	res, err := review.RunReview(ctx, rt.Store, rt.Gate, reviewLLMAdapter{router: rt.router}, review.ReviewRequest{
		ProjectID:    projectID,
		VersionID:    strings.TrimSpace(*versionID),
		TargetModel:  strings.TrimSpace(*targetModel),
		Vendor:       strings.TrimSpace(*vendor),
		GuideSetID:   strings.TrimSpace(*guideSetID),
		Provider:     strings.TrimSpace(*provider),
		Model:        strings.TrimSpace(*model),
		Effort:       strings.TrimSpace(*effort),
		LensVersion:  strings.TrimSpace(*lensVersion),
		MaxCostUSD:   *maxCost,
		IsLoopback:   isLoopback,
		ForceRefresh: *forceRefresh,
		Actor:        "author",
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt review: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, res)
		return 0
	}
	fmt.Fprintf(stdout, "Review %s (model=%s, cached=%v, cost=$%.4f, findings=%d)\n",
		res.Review.ID, res.Review.Model, res.Cached, res.Review.CostUSD, len(res.VerifiedFindings))
	if res.Summary != "" {
		fmt.Fprintf(stdout, "Summary: %s\n", res.Summary)
	}
	for _, f := range res.VerifiedFindings {
		cite := f.EntryHash
		if f.Uncited {
			cite = "uncited"
		}
		fmt.Fprintf(stdout, "  [%s] %s (%s) cite=%s: %s\n", f.Severity, f.File, f.Range, shortHash(cite), f.Message)
	}
	return 0
}

// ============================================================================
// 7. zoorompt analyse (F-20, F-21, F-22)
// ============================================================================

func runAnalyseCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("analyse", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	expID := fs.String("experiment", "", "Experiment ULID to analyse (required)")
	lensFlag := fs.String("lens", "", "Versioned lens name (or name@version, required)")
	lensVerFlag := fs.String("lens-version", "", "Optional lens version (auto-resolved if omitted)")
	model := fs.String("model", "", "Analyser model name (required)")
	provider := fs.String("provider", "", "Optional provider override (ollama|openai|anthropic)")
	effort := fs.String("effort", "", "Optional reasoning effort level")
	maxCost := fs.Float64("max-cost", 0, "Optional maximum USD cost bound")
	loopback := fs.Bool("loopback", false, "Force local loopback Ollama egress classification (Row 9)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*expID) == "" || strings.TrimSpace(*lensFlag) == "" || strings.TrimSpace(*model) == "" {
		fmt.Fprintln(stderr, "zoorompt analyse: --experiment, --lens, and --model are required")
		return 2
	}

	ctx := context.Background()
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:    *dataDir,
		StartProxy: false,
		WarnWriter: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt analyse: %v\n", err)
		return 1
	}
	defer rt.Close(context.Background())

	lensName := strings.TrimSpace(*lensFlag)
	lensVersion := strings.TrimSpace(*lensVerFlag)
	if idx := strings.Index(lensName, "@"); idx > 0 {
		if lensVersion == "" {
			lensVersion = strings.TrimSpace(lensName[idx+1:])
		}
		lensName = strings.TrimSpace(lensName[:idx])
	}
	if lensVersion == "" {
		if defs, lErr := analyse.ListLensDefinitions(ctx, rt.Store); lErr == nil {
			for _, d := range defs {
				if d.Name == lensName {
					lensVersion = d.Version
				}
			}
		}
		if lensVersion == "" {
			lensVersion = analyse.DefaultLensVersion
		}
	}

	resolvedRunner, _ := rt.router.resolveRunner(ctx, *provider, *model)
	isLocal := *loopback || resolvedRunner == runners.RunnerOllama

	res, err := analyse.RunAnalysis(ctx, rt.Store, rt.Gate, analyseLLMAdapter{router: rt.router}, analyse.AnalysisRequest{
		ExperimentID:    strings.TrimSpace(*expID),
		LensName:        lensName,
		LensVersion:     lensVersion,
		Provider:        strings.TrimSpace(*provider),
		Model:           strings.TrimSpace(*model),
		Effort:          strings.TrimSpace(*effort),
		IsLocalLoopback: isLocal,
		MaxCostUSD:      *maxCost,
		Actor:           "author",
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt analyse: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, res)
		return 0
	}
	fmt.Fprintf(stdout, "Analysis %s (lens=%s@%s, model=%s, cost=$%.4f, claims=%d, edits=%d)\n",
		res.Analysis.ID, res.Analysis.Lens, res.Analysis.LensVersion, res.Analysis.Model, res.Analysis.CostUSD, len(res.Claims), len(res.SuggestedEdits))
	if res.Summary != "" {
		fmt.Fprintf(stdout, "Summary: %s\n", res.Summary)
	}
	for _, c := range res.Claims {
		fmt.Fprintf(stdout, "  [claim %s] %s\n", c.ID, c.Text)
	}
	return 0
}

// ============================================================================
// 8. zoorompt case create (F-04)
// ============================================================================

func printCaseUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt case create --project ID_OR_NAME --name SUITE (--message TEXT | --eval-dir PATH) [--graders JSON] [--data-dir PATH] [--json]")
}

func runCaseCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printCaseUsage(stdout)
		return 0
	}
	if args[0] != "create" {
		fmt.Fprintf(stderr, "zoorompt case: unknown subcommand %q\n\n", args[0])
		printCaseUsage(stderr)
		return 2
	}

	fs := flag.NewFlagSet("case create", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	project := fs.String("project", "", "Project ID or name (required)")
	name := fs.String("name", "default", "Case suite/label name")
	message := fs.String("message", "", "Single-turn user prompt message (mutually exclusive with --eval-dir)")
	evalDir := fs.String("eval-dir", "", "Path to claude plugin eval folder to import (mutually exclusive with --message)")
	gradersJSONFlag := fs.String("graders", "", "Optional JSON array of grade.GraderSpec")
	gradersFile := fs.String("graders-file", "", "Optional JSON file path containing grade.GraderSpec array")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	hasMsg := strings.TrimSpace(*message) != ""
	hasEval := strings.TrimSpace(*evalDir) != ""
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(stderr, "zoorompt case create: --project is required")
		return 2
	}
	if hasMsg == hasEval {
		fmt.Fprintln(stderr, "zoorompt case create: specify exactly one of --message or --eval-dir")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: %v\n", err)
		return 1
	}
	defer st.Close()

	projectID, err := resolveProjectID(ctx, st, *project)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: %v\n", err)
		return 1
	}

	if hasEval {
		imported, err := grade.ImportClaudeEvalFolder(ctx, st, projectID, strings.TrimSpace(*evalDir))
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt case create: import eval-dir: %v\n", err)
			return 1
		}
		if *asJSON {
			writeJSONOut(stdout, map[string]any{"ok": true, "projectId": projectID, "cases": imported})
			return 0
		}
		fmt.Fprintf(stdout, "Imported %d case(s) from %s into project %s\n", len(imported), *evalDir, projectID)
		for _, c := range imported {
			fmt.Fprintf(stdout, "  %s  suite=%s\n", c.ID, c.Suite)
		}
		return 0
	}

	var specs []grade.GraderSpec
	rawGraders := strings.TrimSpace(*gradersJSONFlag)
	if rawGraders == "" && strings.TrimSpace(*gradersFile) != "" {
		b, rErr := os.ReadFile(strings.TrimSpace(*gradersFile))
		if rErr != nil {
			fmt.Fprintf(stderr, "zoorompt case create: read --graders-file: %v\n", rErr)
			return 1
		}
		rawGraders = strings.TrimSpace(string(b))
	}
	if rawGraders != "" {
		if err := json.Unmarshal([]byte(rawGraders), &specs); err != nil {
			fmt.Fprintf(stderr, "zoorompt case create: parse graders JSON: %v\n", err)
			return 2
		}
	}

	msgBlob, _, err := st.Blobs().Put([]byte(strings.TrimSpace(*message)))
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: store message blob: %v\n", err)
		return 1
	}
	gradersEncoded, err := grade.EncodeGraderSpecs(specs)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: encode graders: %v\n", err)
		return 2
	}
	gradersBlob, _, err := st.Blobs().Put(gradersEncoded)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: store graders blob: %v\n", err)
		return 1
	}
	inputsBlob, _, err := st.Blobs().Put([]byte{})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: store inputs manifest: %v\n", err)
		return 1
	}

	suite := strings.TrimSpace(*name)
	if suite == "" {
		suite = "default"
	}
	caseID := grade.ComputeCaseID(msgBlob, "", inputsBlob, gradersBlob)
	c := store.Case{
		ID:             caseID,
		Suite:          suite,
		MessageBlob:    msgBlob,
		InputsManifest: inputsBlob,
		GradersBlob:    gradersBlob,
	}
	if err := st.PutCase(ctx, c, projectID); err != nil {
		fmt.Fprintf(stderr, "zoorompt case create: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, map[string]any{"ok": true, "projectId": projectID, "case": c})
		return 0
	}
	fmt.Fprintf(stdout, "Created case %s (suite=%s, project=%s, graders=%d)\n", c.ID, c.Suite, projectID, len(specs))
	return 0
}

// ============================================================================
// 9. zoorompt experiment create (F-09, D-09)
// ============================================================================

func printExperimentUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: zoorompt experiment create --project ID_OR_NAME --a VER_A --b VER_B --criteria TEXT --runner RUNNER --model MODEL [flags]")
}

func runExperimentCreateCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printExperimentUsage(stdout)
		return 0
	}
	if args[0] != "create" {
		fmt.Fprintf(stderr, "zoorompt experiment: unknown subcommand %q\n\n", args[0])
		printExperimentUsage(stderr)
		return 2
	}

	fs := flag.NewFlagSet("experiment create", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	project := fs.String("project", "", "Project ID or name (required)")
	verA := fs.String("a", "", "Baseline Arm A prompt_version ID (required)")
	verB := fs.String("b", "", "Candidate Arm B prompt_version ID (required)")
	criteriaFlag := fs.String("criteria", "", "Pre-run pass line or JSON Criteria object (required)")
	question := fs.String("question", "", "Optional experiment question (defaults to --criteria)")
	decisionRule := fs.String("decision-rule", "9-4", "Decision rule (default 9-4)")
	runner := fs.String("runner", "", "Runner name: claudecode|claudeapi|ollama|openai|codex|antigravity (required)")
	model := fs.String("model", "", "Model name (required)")
	mode := fs.String("mode", runners.ModeControlled, "Execution mode: controlled|harness")
	authMode := fs.String("auth-mode", "", "Auth mode: api_key|oauth|api_key_helper|local (auto-defaults by runner)")
	effort := fs.String("effort", "", "Optional reasoning effort level")
	runsPerCase := fs.Int("runs-per-case", 1, "Repeats per case per arm")
	costCap := fs.Float64("cost-cap", 5.0, "Positive USD cost cap (N-05)")
	casesCSV := fs.String("cases", "", "Optional comma-separated case IDs (defaults to all project cases)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	if strings.TrimSpace(*project) == "" ||
		strings.TrimSpace(*verA) == "" ||
		strings.TrimSpace(*verB) == "" ||
		strings.TrimSpace(*criteriaFlag) == "" ||
		strings.TrimSpace(*runner) == "" ||
		strings.TrimSpace(*model) == "" {
		fmt.Fprintln(stderr, "zoorompt experiment create: --project, --a, --b, --criteria, --runner, and --model are required")
		return 2
	}

	var crit engine.Criteria
	rawCrit := strings.TrimSpace(*criteriaFlag)
	if strings.HasPrefix(rawCrit, "{") {
		if err := json.Unmarshal([]byte(rawCrit), &crit); err != nil {
			fmt.Fprintf(stderr, "zoorompt experiment create: parse --criteria JSON: %v\n", err)
			return 2
		}
	} else {
		q := strings.TrimSpace(*question)
		if q == "" {
			q = rawCrit
		}
		crit = engine.Criteria{
			Question:     q,
			PassLine:     rawCrit,
			DecisionRule: strings.TrimSpace(*decisionRule),
		}
	}
	if err := crit.Validate(); err != nil {
		fmt.Fprintf(stderr, "zoorompt experiment create: %v\n", err)
		return 2
	}

	ctx := context.Background()
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:    *dataDir,
		StartProxy: false,
		WarnWriter: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt experiment create: %v\n", err)
		return 1
	}
	defer rt.Close(context.Background())

	projectID, err := resolveProjectID(ctx, rt.Store, *project)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt experiment create: %v\n", err)
		return 1
	}

	caseIDs := splitCSVFlag(*casesCSV)
	if len(caseIDs) == 0 {
		projCases, err := rt.Store.ListProjectCases(ctx, projectID)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt experiment create: list project cases: %v\n", err)
			return 1
		}
		for _, pc := range projCases {
			caseIDs = append(caseIDs, pc.ID)
		}
	}

	am := strings.TrimSpace(*authMode)
	if am == "" {
		if strings.TrimSpace(*runner) == runners.RunnerOllama {
			am = runners.AuthModeLocal
		} else {
			am = runners.AuthModeAPIKey
		}
	}

	exp, err := rt.Engine.CreateExperiment(ctx, engine.CreateExperimentRequest{
		ProjectID:   projectID,
		AVersionID:  strings.TrimSpace(*verA),
		BVersionID:  strings.TrimSpace(*verB),
		CaseIDs:     caseIDs,
		Criteria:    crit,
		RunsPerCase: *runsPerCase,
		CostCap:     *costCap,
		Environment: engine.EnvironmentSpec{
			Runner:   strings.TrimSpace(*runner),
			Mode:     strings.TrimSpace(*mode),
			AuthMode: am,
			Model:    strings.TrimSpace(*model),
			Effort:   strings.TrimSpace(*effort),
		},
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt experiment create: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, map[string]any{
			"ok":           true,
			"experiment":   exp,
			"experimentId": exp.ID,
			"projectId":    projectID,
			"caseCount":    len(caseIDs),
		})
		return 0
	}
	fmt.Fprintf(stdout, "Created experiment %s (project=%s, change=%s, cases=%d, runs/case=%d, cap=$%.2f)\n",
		exp.ID, projectID, exp.ChangeID, len(caseIDs), exp.RunsPerCase, exp.CostCap)
	return 0
}
