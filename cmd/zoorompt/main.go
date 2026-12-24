// Command zoorompt is the single CGO-free local-first prompt engineering debugger and workbench binary.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/0xmhha/zoorompt/internal/api"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Version is overridden at link time via -ldflags "-X main.Version=...".
var Version = "0.1.0"

type checkStatus string

const (
	statusPass checkStatus = "PASS"
	statusWarn checkStatus = "WARN"
	statusFail checkStatus = "FAIL"
	statusInfo checkStatus = "INFO"
)

type doctorCheck struct {
	Name   string      `json:"name"`
	Status checkStatus `json:"status"`
	Detail string      `json:"detail"`
}

type doctorReport struct {
	Version string        `json:"version"`
	OS      string        `json:"os"`
	Arch    string        `json:"arch"`
	DataDir string        `json:"data_dir"`
	OK      bool          `json:"ok"`
	Checks  []doctorCheck `json:"checks"`
}

func main() {
	os.Exit(runWithIO(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runWithIO(args, os.Stdin, stdout, stderr)
}

func runWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	switch args[0] {
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "zoorompt %s (%s/%s, %s)\n", Version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return 0
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "open":
		return runOpen(args[1:], stdout, stderr)
	case "import":
		return runImport(args[1:], stdout, stderr)
	case "case":
		return runCaseCLI(args[1:], stdout, stderr)
	case "experiment":
		return runExperimentCreateCLI(args[1:], stdout, stderr)
	case "run":
		return runExperimentCLI(args[1:], stdout, stderr)
	case "status":
		return runStatus(args[1:], stdout, stderr)
	case "verdict":
		return runVerdict(args[1:], stdout, stderr)
	case "context":
		return runContext(args[1:], stdout, stderr)
	case "review":
		return runReviewCLI(args[1:], stdout, stderr)
	case "analyse":
		return runAnalyseCLI(args[1:], stdout, stderr)
	case "plugin":
		return runPluginCLI(args[1:], stdout, stderr)
	case "publish":
		return runPublishCLI(args[1:], stdout, stderr)
	case "tutorial":
		return runTutorialCLI(args[1:], stdout, stderr)
	case "backup":
		return runBackupCLI(args[1:], stdin, stdout, stderr)
	case "sync":
		return runSyncCLI(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "zoorompt: unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "zoorompt — local-first prompt engineering debugger & workbench")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  zoorompt serve [--data-dir PATH] [--concurrency N] [--browser APP] [--no-browser] [--offline] [--catalog PATH]")
	fmt.Fprintln(w, "                                                                     Launch 127.0.0.1 API + embedded Web UI")
	fmt.Fprintln(w, "  zoorompt open [--data-dir PATH] [--browser APP] [--no-browser] [--json]")
	fmt.Fprintln(w, "                                                                     Open/print fresh single-use #code URL for running serve")
	fmt.Fprintln(w, "  zoorompt import --project NAME --path PATH [--class CLASS]         Import prompt/skill version (F-01, F-37)")
	fmt.Fprintln(w, "  zoorompt case create --project ID --name NAME (--message TEXT | --eval-dir PATH)")
	fmt.Fprintln(w, "                                                                     Create test case or import eval suite (F-04)")
	fmt.Fprintln(w, "  zoorompt experiment create --project ID --a VER --b VER --criteria TEXT --runner R --model M")
	fmt.Fprintln(w, "                                                                     Create formal A/B experiment (F-09)")
	fmt.Fprintln(w, "  zoorompt run --experiment ID [--data-dir PATH]                     Execute formal A/B experiment (F-09)")
	fmt.Fprintln(w, "  zoorompt status [--project ID] [--experiment ID] [--json]          Inspect projects & experiment status")
	fmt.Fprintln(w, "  zoorompt verdict --experiment ID [--json]                          Display 9-4 & Fisher verdicts (F-11)")
	fmt.Fprintln(w, "  zoorompt context --run ID [--json]                                 Display per-turn context ledger (F-47)")
	fmt.Fprintln(w, "  zoorompt review --project ID --version SHA --target-model M --model M [--effort E]")
	fmt.Fprintln(w, "                                                                     Run isolated guide-cited prompt review (F-17)")
	fmt.Fprintln(w, "  zoorompt analyse --experiment ID --lens NAME --model M [--effort E]")
	fmt.Fprintln(w, "                                                                     Run versioned data-only lens analysis (F-20, F-21)")
	fmt.Fprintln(w, "  zoorompt plugin <list|scan|install|disable|revoke> [flags]         Manage 3-layer guarded stdio plugins (F-28, F-49)")
	fmt.Fprintln(w, "  zoorompt publish <package|github|live-check> [flags]               Package, publish to GitHub, or inspect live client (F-42..F-44)")
	fmt.Fprintln(w, "  zoorompt tutorial <list|import|check|export-step> [flags]          Manage interactive prompt workshops (F-45, F-46)")
	fmt.Fprintln(w, "  zoorompt backup <run|verify|restore|import-key> [flags]            Encrypted age/zstd backup & Tar-Slip-safe restore (F-26)")
	fmt.Fprintln(w, "  zoorompt sync run [--s3-endpoint URL --s3-bucket NAME ...]         RLS-verified Postgres + S3 cloud sync (F-27)")
	fmt.Fprintln(w, "  zoorompt doctor [--data-dir PATH] [--clean-slots] [--check-ollama] Environment & security diagnostics (INF-12)")
	fmt.Fprintln(w, "  zoorompt version                                                   Print binary version and runtime")
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	concurrency := fs.Int("concurrency", 2, "Maximum concurrent isolated execution slots")
	browserApp := fs.String("browser", "", "Optional macOS browser app name for auto-open (e.g. 'Google Chrome')")
	noBrowser := fs.Bool("no-browser", false, "Do not automatically open the system browser")
	offlineMode := fs.Bool("offline", false, "Start in offline mode (INF-14)")
	catalogPath := fs.String("catalog", "", "Optional path to commit-pinned plugin catalog JSON (F-41)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:     *dataDir,
		Concurrency: *concurrency,
		StartProxy:  true,
		OfflineMode: *offlineMode,
		CatalogPath: *catalogPath,
		WarnWriter:  stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt serve: %v\n", err)
		return 1
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = rt.Close(shutCtx)
	}()

	addr, bootstrapURL, err := rt.Server.Start(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt serve: bind failed: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "zoorompt %s listening on %s\n", Version, addr)
	fmt.Fprintf(stdout, "Bootstrap URL (single-use, 30s TTL): %s\n", bootstrapURL)
	if !*noBrowser {
		fmt.Fprintln(stdout, "Tip: Auto-opening browser consumes the first #code (D-18). To open in ANOTHER browser, press Enter here to print a fresh copyable URL (or run 'zoorompt open --no-browser' / 'zoorompt open --browser \"Google Chrome\"').")
	} else {
		fmt.Fprintln(stdout, "Tip: Paste the Bootstrap URL above into any browser within 30s (D-18). Press Enter here anytime for a fresh copyable URL, or run 'zoorompt open'.")
	}
	if len(rt.Cleaned) > 0 {
		fmt.Fprintf(stdout, "Cleaned %d orphaned run slot(s) unread (INF-04).\n", len(rt.Cleaned))
	}
	launchBrowserURL(bootstrapURL, *browserApp, *noBrowser)

	// When attached to an interactive terminal, pressing Enter mints a fresh single-use 30s bootstrap URL
	// WITHOUT auto-opening the default browser so the user can copy/paste it into any browser (D-18).
	// Typing 'o' + Enter opens the freshly minted URL in the configured browser.
	if isInteractiveTTY(os.Stdin) {
		go func() {
			scanner := bufio.NewScanner(os.Stdin)
			for scanner.Scan() {
				if ctx.Err() != nil {
					return
				}
				line := strings.ToLower(strings.TrimSpace(scanner.Text()))
				freshCode := rt.Server.NewBootstrapCode()
				freshURL := fmt.Sprintf("http://%s/#code=%s", addr, freshCode)
				if line == "o" || line == "open" {
					fmt.Fprintf(stdout, "Fresh Bootstrap URL (single-use, 30s TTL, opening browser): %s\n", freshURL)
					launchBrowserURL(freshURL, *browserApp, false)
				} else {
					fmt.Fprintf(stdout, "Fresh Bootstrap URL (single-use, 30s TTL, paste into any browser): %s\n", freshURL)
				}
			}
		}()
	}

	<-ctx.Done()
	fmt.Fprintln(stdout, "\nShutting down zoorompt cleanly...")
	return 0
}

func launchBrowserURL(targetURL, browserApp string, noBrowser bool) {
	if noBrowser || runtime.GOOS != "darwin" {
		return
	}
	openBin, err := exec.LookPath("open")
	if err != nil {
		return
	}
	if app := strings.TrimSpace(browserApp); app != "" {
		_ = exec.Command(openBin, "-a", app, targetURL).Start()
		return
	}
	_ = exec.Command(openBin, targetURL).Start()
}

func isInteractiveTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func runOpen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	browserApp := fs.String("browser", "", "Optional macOS browser app name (e.g. 'Google Chrome', 'Safari', 'Arc')")
	noBrowser := fs.Bool("no-browser", false, "Print fresh Bootstrap URL without opening browser")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	sessPath := filepath.Join(*dataDir, "session.json")
	raw, err := os.ReadFile(sessPath)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt open: no active local session found at %s (is 'zoorompt serve' running?): %v\n", sessPath, err)
		return 1
	}
	var sf api.SessionFile
	if err := json.Unmarshal(raw, &sf); err != nil || sf.Port <= 0 || strings.TrimSpace(sf.Token) == "" {
		fmt.Fprintf(stderr, "zoorompt open: invalid session file at %s\n", sessPath)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := egress.NewLoopbackHTTPClient(5*time.Second, nil)
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/api/auth/bootstrap-code", sf.Port)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, http.NoBody)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt open: build request: %v\n", err)
		return 1
	}
	req.Header.Set("Authorization", "Bearer "+sf.Token)
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt open: failed to reach running server at 127.0.0.1:%d (is 'zoorompt serve' still running?): %v\n", sf.Port, err)
		return 1
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "zoorompt open: server returned HTTP %d: %s\n", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
		return 1
	}

	var minted struct {
		BootstrapURL     string `json:"bootstrapUrl"`
		Code             string `json:"code"`
		ExpiresInSeconds int    `json:"expiresInSeconds"`
	}
	if err := json.Unmarshal(bodyBytes, &minted); err != nil || minted.BootstrapURL == "" {
		fmt.Fprintf(stderr, "zoorompt open: invalid response from server\n")
		return 1
	}

	if *asJSON {
		writeJSONOut(stdout, minted)
	} else {
		fmt.Fprintf(stdout, "Bootstrap URL (single-use, %ds TTL): %s\n", minted.ExpiresInSeconds, minted.BootstrapURL)
	}

	launchBrowserURL(minted.BootstrapURL, *browserApp, *noBrowser)
	return 0
}

func runImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	projectName := fs.String("project", "", "Project name or existing project ID (required)")
	classStr := fs.String("class", string(store.ClassLocalOnly), "Data class when creating a new project (shareable|redacted|local-only)")
	srcPath := fs.String("path", "", "Prompt file or skill/plugin directory path to import (required)")
	parentID := fs.String("parent", "", "Optional parent prompt_version ID")
	label := fs.String("label", "", "Optional version label (e.g. v1)")
	confirmElev := fs.Bool("confirm-elevation", false, "Confirm D-10f cross-project data class elevation")
	asJSON := fs.Bool("json", false, "Emit JSON report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*projectName) == "" || strings.TrimSpace(*srcPath) == "" {
		fmt.Fprintln(stderr, "zoorompt import: --project and --path are required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt import: %v\n", err)
		return 1
	}
	defer st.Close()

	// Reuse existing project by ID or name, or create a new project with the chosen data class.
	projID := ""
	if p, err := st.GetProject(ctx, *projectName); err == nil {
		projID = p.ID
	} else {
		projects, err := st.ListProjects(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt import: list projects: %v\n", err)
			return 1
		}
		for _, p := range projects {
			if p.Name == *projectName {
				projID = p.ID
				break
			}
		}
		if projID == "" {
			p, err := st.CreateProject(ctx, *projectName, store.DataClass(*classStr))
			if err != nil {
				fmt.Fprintf(stderr, "zoorompt import: create project: %v\n", err)
				return 1
			}
			projID = p.ID
		}
	}

	rep, err := diff.ImportPath(ctx, st, projID, *srcPath, *parentID, *label, diff.OriginImport, *confirmElev)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt import: %v\n", err)
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"projectId": projID,
			"report":    rep,
		})
		return 0
	}

	fmt.Fprintf(stdout, "Imported %s into project %s\n", rep.Kind, projID)
	fmt.Fprintf(stdout, "Version ID: %s\n", rep.VersionID)
	fmt.Fprintf(stdout, "Files: %d | Excluded: %d | Diagnostics (F-37): %d\n",
		len(rep.Entries), len(rep.ExcludedPaths), len(rep.Diagnostics))
	for _, d := range rep.Diagnostics {
		fmt.Fprintf(stdout, "  [%s] %s:%d (%s) %s\n", d.Severity, d.File, d.Line, d.Code, d.Message)
	}
	return 0
}

func runExperimentCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	expID := fs.String("experiment", "", "Experiment ULID to execute (required)")
	concurrency := fs.Int("concurrency", 2, "Maximum concurrent slots")
	asJSON := fs.Bool("json", false, "Emit JSON outcome")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*expID) == "" {
		fmt.Fprintln(stderr, "zoorompt run: --experiment is required")
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:     *dataDir,
		Concurrency: *concurrency,
		StartProxy:  true,
	})
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt run: %v\n", err)
		return 1
	}
	defer rt.Close(context.Background())

	outcome, err := rt.Engine.RunExperimentSync(ctx, *expID)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt run: %v\n", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(outcome)
		return 0
	}
	fmt.Fprintf(stdout, "Experiment %s finished: status=%s spent=$%.4f adoptionAllowed=%v verdicts=%d\n",
		outcome.ExperimentID, outcome.Status, outcome.SpentUSD, outcome.AdoptionAllowed, len(outcome.Verdicts))
	return 0
}

func runStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	projectID := fs.String("project", "", "Filter by project ID")
	expID := fs.String("experiment", "", "Inspect a single experiment ID")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt status: %v\n", err)
		return 1
	}
	defer st.Close()

	if strings.TrimSpace(*expID) != "" {
		exp, state, cases, err := st.GetExperiment(ctx, *expID)
		if err != nil {
			fmt.Fprintf(stderr, "zoorompt status: %v\n", err)
			return 1
		}
		runs, _ := st.ListExperimentRuns(ctx, *expID)
		if *asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"experiment": exp,
				"state":      state,
				"cases":      len(cases),
				"runs":       len(runs),
			})
			return 0
		}
		fmt.Fprintf(stdout, "Experiment %s: status=%s cap=$%.2f cases=%d runs=%d\n",
			exp.ID, state.Status, state.EffectiveCostCap, len(cases), len(runs))
		return 0
	}

	projects, err := st.ListProjects(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt status: %v\n", err)
		return 1
	}
	if strings.TrimSpace(*projectID) != "" {
		var filtered []store.Project
		for _, p := range projects {
			if p.ID == *projectID {
				filtered = append(filtered, p)
			}
		}
		projects = filtered
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"projects": projects})
		return 0
	}
	if len(projects) == 0 {
		fmt.Fprintln(stdout, "No projects found.")
		return 0
	}
	for _, p := range projects {
		exps, _ := st.ListProjectExperiments(ctx, p.ID)
		vers, _ := st.ListProjectVersions(ctx, p.ID)
		fmt.Fprintf(stdout, "%s  %-24s  class=%-10s  versions=%d  experiments=%d\n",
			p.ID, p.Name, p.DataClass, len(vers), len(exps))
	}
	return 0
}

func runVerdict(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verdict", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	expID := fs.String("experiment", "", "Experiment ULID (required)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*expID) == "" {
		fmt.Fprintln(stderr, "zoorompt verdict: --experiment is required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt verdict: %v\n", err)
		return 1
	}
	defer st.Close()

	verdicts, err := st.ListExperimentVerdicts(ctx, *expID)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt verdict: %v\n", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"experimentId": *expID, "verdicts": verdicts})
		return 0
	}
	if len(verdicts) == 0 {
		fmt.Fprintf(stdout, "No terminal verdicts recorded for experiment %s.\n", *expID)
		return 0
	}
	for _, v := range verdicts {
		scope := "case"
		if v.GraderID != "" {
			scope = "grader:" + v.GraderID
		}
		fmt.Fprintf(stdout, "%s [%s]  A=%d/%d  B=%d/%d  envFail=%d  verdict=%-13s  fisher_p=%.4f\n",
			v.CaseID, scope, v.KA, v.NA, v.KB, v.NB, v.EnvFailures, v.Result, v.FisherP)
	}
	return 0
}

func runContext(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("context", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	runID := fs.String("run", "", "Run ULID (required)")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*runID) == "" {
		fmt.Fprintln(stderr, "zoorompt context: --run is required")
		return 2
	}

	ctx := context.Background()
	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt context: %v\n", err)
		return 1
	}
	defer st.Close()

	turns, err := st.GetRunContextTurns(ctx, *runID)
	if err != nil {
		fmt.Fprintf(stderr, "zoorompt context: %v\n", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"runId": *runID, "turns": turns})
		return 0
	}
	if len(turns) == 0 {
		fmt.Fprintf(stdout, "No context turns recorded for run %s.\n", *runID)
		return 0
	}
	for _, t := range turns {
		fmt.Fprintf(stdout, "Turn %d: in=%d cached=%d out=%d sys=%s tools=%s\n",
			t.TurnSeq, t.TokensIn, t.TokensCached, t.TokensOut, shortHash(t.SystemPromptHash), shortHash(t.ToolsHash))
	}
	return 0
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultDir, _ := osx.DefaultDataDir()
	dataDir := fs.String("data-dir", defaultDir, "Path to zoorompt data directory")
	cleanSlots := fs.Bool("clean-slots", false, "Clean orphaned runs/slot-* directories unread (INF-04)")
	checkOllama := fs.Bool("check-ollama", false, "Probe local Ollama loopback endpoint (D-10d)")
	asJSON := fs.Bool("json", false, "Emit machine-readable JSON report")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	report := buildDoctorReport(*dataDir, *cleanSlots, *checkOllama)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		fmt.Fprintf(stdout, "zoorompt doctor (%s, %s/%s)\n", report.Version, report.OS, report.Arch)
		fmt.Fprintf(stdout, "Data directory: %s\n\n", report.DataDir)
		for _, c := range report.Checks {
			fmt.Fprintf(stdout, "[%-4s] %-22s %s\n", c.Status, c.Name, c.Detail)
		}
		fmt.Fprintln(stdout)
		if report.OK {
			fmt.Fprintln(stdout, "Doctor check passed.")
		} else {
			fmt.Fprintln(stdout, "Doctor check failed: resolve [FAIL] items before running zoorompt.")
		}
	}

	if !report.OK {
		return 1
	}
	return 0
}

func buildDoctorReport(dataDir string, cleanSlots, checkOllama bool) doctorReport {
	absDir := dataDir
	if abs, err := filepath.Abs(dataDir); err == nil {
		absDir = abs
	}

	report := doctorReport{
		Version: Version,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		DataDir: absDir,
		OK:      true,
	}
	add := func(name string, st checkStatus, detail string) {
		if st == statusFail {
			report.OK = false
		}
		report.Checks = append(report.Checks, doctorCheck{
			Name:   name,
			Status: st,
			Detail: detail,
		})
	}

	// 1. Platform support (D-08).
	if runtime.GOOS == "darwin" {
		add("platform", statusPass, fmt.Sprintf("macOS (%s) native target", runtime.GOARCH))
	} else {
		add("platform", statusWarn, fmt.Sprintf("%s/%s (macOS is primary Phase 1 target per D-08)", runtime.GOOS, runtime.GOARCH))
	}

	// 2. Data directory must never be inside a git repository (N-07).
	inGit, err := osx.IsInsideGitRepo(absDir)
	if err != nil {
		add("data_dir_not_git", statusFail, fmt.Sprintf("unable to check git ancestry: %v", err))
	} else if inGit {
		add("data_dir_not_git", statusFail, fmt.Sprintf("%s is inside a git repository (forbidden by N-07)", absDir))
	} else {
		add("data_dir_not_git", statusPass, "outside git repository (N-07)")
	}

	// 3. Data directory should live on a local non-synced volume (D-10b).
	remoteRes, err := osx.IsRemoteOrSyncedPath(absDir, "")
	if err != nil {
		add("data_dir_mount", statusWarn, fmt.Sprintf("mount inspection error: %v", err))
	} else if remoteRes.IsRemote {
		add("data_dir_mount", statusWarn, fmt.Sprintf("path resolves to synced/remote storage (%s); keep primary DB on local disk", remoteRes.Reason))
	} else {
		add("data_dir_mount", statusPass, fmt.Sprintf("local non-synced volume (%s)", remoteRes.Reason))
	}

	// 4. Data directory permissions (0700).
	info, statErr := os.Stat(absDir)
	switch {
	case os.IsNotExist(statErr):
		add("data_dir_perms", statusInfo, "not yet initialized (will be created with mode 0700 on first run)")
	case statErr != nil:
		add("data_dir_perms", statusFail, fmt.Sprintf("stat failed: %v", statErr))
	case !info.IsDir():
		add("data_dir_perms", statusFail, "path exists but is not a directory")
	default:
		perm := info.Mode().Perm()
		if perm&0o077 != 0 {
			add("data_dir_perms", statusWarn, fmt.Sprintf("permissions %#o are wider than 0700", perm))
		} else {
			add("data_dir_perms", statusPass, fmt.Sprintf("mode %#o", perm))
		}
	}

	// 5. Orphaned run slot hygiene (INF-04).
	if cleanSlots {
		cleaned, err := osx.CleanupOrphanSlots(absDir)
		if err != nil {
			add("orphan_slots", statusFail, fmt.Sprintf("cleanup failed: %v", err))
		} else if len(cleaned) == 0 {
			add("orphan_slots", statusPass, "no orphaned runs/slot-* directories found")
		} else {
			add("orphan_slots", statusPass, fmt.Sprintf("removed %d orphaned slot(s) unread: %s", len(cleaned), strings.Join(cleaned, ", ")))
		}
	} else {
		orphans := listOrphanSlots(absDir)
		if len(orphans) == 0 {
			add("orphan_slots", statusPass, "0 orphaned runs/slot-* directories")
		} else {
			add("orphan_slots", statusWarn, fmt.Sprintf("%d orphaned slot(s) found (%s); run `zoorompt doctor --clean-slots`", len(orphans), strings.Join(orphans, ", ")))
		}
	}

	// 6. Local Keychain availability check (N-08: never reads or prints any secret).
	kcPath, kcErr := osx.LoginKeychainPath()
	if kcErr != nil {
		add("keychain", statusWarn, fmt.Sprintf("login keychain unavailable: %v", kcErr))
	} else if _, err := os.Stat(kcPath); err != nil {
		add("keychain", statusWarn, fmt.Sprintf("login keychain not found at %s", kcPath))
	} else {
		add("keychain", statusPass, fmt.Sprintf("login keychain present (%s; non-synced)", filepath.Base(kcPath)))
	}

	// 7. External CLI harness & utility presence (informational; excludes broken terminal shims like cmux-cli-shims).
	cliTools := []string{"claude", "codex", "agy", "ollama", "git", "gh"}
	var found, missing []string
	for _, tool := range cliTools {
		if resolveRealCLIBinary(tool) != "" {
			found = append(found, tool)
		} else {
			missing = append(missing, tool)
		}
	}
	add("cli_tools", statusInfo, fmt.Sprintf("available=[%s] missing=[%s]", strings.Join(found, ","), strings.Join(missing, ",")))

	// 8. Optional Ollama loopback probe strictly via D-10d loopback client.
	if checkOllama {
		probeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		client := egress.NewLoopbackHTTPClient(2*time.Second, nil)
		req, _ := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://127.0.0.1:11434/api/tags", nil)
		resp, err := client.Do(req)
		if err != nil {
			add("ollama_loopback", statusInfo, "Ollama not reachable at http://127.0.0.1:11434 (optional, D-16)")
		} else {
			_ = resp.Body.Close()
			add("ollama_loopback", statusPass, fmt.Sprintf("Ollama loopback reachable (HTTP %d)", resp.StatusCode))
		}
	}

	return report
}

func listOrphanSlots(dataDir string) []string {
	entries, err := os.ReadDir(filepath.Join(dataDir, "runs"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "slot-") {
			out = append(out, e.Name())
		}
	}
	return out
}

// resolveRealCLIBinary resolves a CLI tool on PATH while verifying terminal wrapper shims
// (such as cmux-cli-shims) actually resolve to an installed underlying binary.
func resolveRealCLIBinary(tool string) string {
	pathEnv := os.Getenv("PATH")
	var shimCandidate string
	for _, dir := range filepath.SplitList(pathEnv) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, tool)
		info, err := os.Stat(cand)
		if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		if strings.Contains(cand, "cmux-cli-shims") {
			if shimCandidate == "" {
				shimCandidate = cand
			}
			continue
		}
		return cand
	}
	if shimCandidate != "" {
		// Verify whether the wrapper shim actually locates an installed underlying binary.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, shimCandidate, "--version")
		out, err := cmd.CombinedOutput()
		if err == nil && !strings.Contains(strings.ToLower(string(out)), "not found in path") {
			return shimCandidate
		}
		return ""
	}
	found, err := exec.LookPath(tool)
	if err != nil {
		return ""
	}
	return found
}
