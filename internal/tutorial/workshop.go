// Package tutorial implements interactive Git/local model-specific prompt-engineering
// workshops (F-45), untrusted workshop security guards (D-15, N-12), isolated learner
// grading (run_kind=tutorial, N-05), and shareable-only experiment-to-workshop step
// exporting (F-46, D-15).
//
// Strict package boundary: imports ONLY Go standard library, gopkg.in/yaml.v3, and
// internal/{osx,store,egress,diff,grade,engine}. Zero SQL UPDATE statements (N-04/D-18);
// pure Go (CGO_ENABLED=0, N-06).
package tutorial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical sentinel errors returned by internal/tutorial.
var (
	// ErrUnpinnedGitURL is returned when a Git workshop URL lacks an exact 40-hex commit SHA (D-15).
	ErrUnpinnedGitURL = errors.New("UNPINNED_GIT_URL: workshop git URL must pin an exact 40-hex commit SHA (D-15)")
	// ErrMCPServersForbidden is returned when a workshop or step declares mcp_servers (D-15).
	ErrMCPServersForbidden = errors.New("MCP_SERVERS_FORBIDDEN: workshops cannot declare mcp_servers (D-15)")
	// ErrUninstalledPluginGrader is returned when a step case references a plugin grader that is not
	// already installed and in approved/reenabled state; workshops never auto-install plugins (D-15).
	ErrUninstalledPluginGrader = errors.New("UNINSTALLED_PLUGIN_GRADER: workshop references uninstalled or unapproved plugin grader (D-15)")
	// ErrPrivatePathRefused aliases osx.ErrPrivatePathRefused so errors.Is matches both packages (N-12, D-15).
	ErrPrivatePathRefused = osx.ErrPrivatePathRefused
	// ErrPathTraversal aliases osx.ErrPathTraversal so errors.Is matches both packages (N-12).
	ErrPathTraversal = osx.ErrPathTraversal
	// ErrAllowedToolsApprovalRequired aliases engine.ErrAllowedToolsApprovalRequired (D-15).
	ErrAllowedToolsApprovalRequired = engine.ErrAllowedToolsApprovalRequired
	// ErrInvalidWorkshop indicates malformed config.yml or invalid workshop structure.
	ErrInvalidWorkshop = errors.New("invalid workshop")
	// ErrWorkshopNotFound indicates no imported workshop matches the requested ID.
	ErrWorkshopNotFound = errors.New("workshop not found")
	// ErrStepNotFound indicates no step within the workshop matches the requested step ID.
	ErrStepNotFound = errors.New("workshop step not found")
	// ErrInvalidCostCap enforces N-05 positive cost cap on tutorial checks.
	ErrInvalidCostCap = errors.New("cost cap must be > 0 USD (N-05)")
	// ErrGitClonerNotConfigured indicates a Git URL import was requested without a GitCloner configured.
	ErrGitClonerNotConfigured = errors.New("git cloner is not configured")
)

var (
	reHex40       = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	reSafeIdent   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	reTagSegment  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)
	validLevels   = map[string]bool{"": true, "beginner": true, "intermediate": true, "advanced": true}
	validLayers   = map[string]bool{"": true, "common": true, "vendor": true, "model": true}
)

// WorkshopConfig maps the declarative YAML manifest (`config.yml`) at the root of a workshop (F-45, D-15).
type WorkshopConfig struct {
	ID          string       `yaml:"id" json:"id"`
	Name        string       `yaml:"name" json:"name"`
	Description string       `yaml:"description" json:"description"`
	Level       string       `yaml:"level,omitempty" json:"level,omitempty"`
	Tags        []string     `yaml:"tags" json:"tags"` // common | vendor/* | model/* (F-16)
	Steps       []StepConfig `yaml:"steps" json:"steps"`
	MCPServers  []any        `yaml:"mcp_servers,omitempty" json:"mcp_servers,omitempty"` // MUST be empty (D-15)
}

// StepConfig maps one ordered step inside `config.yml` (F-45, D-15).
type StepConfig struct {
	ID              string   `yaml:"id" json:"id"`
	Title           string   `yaml:"title" json:"title"`
	Path            string   `yaml:"path" json:"path"`
	Layer           string   `yaml:"layer,omitempty" json:"layer,omitempty"` // optional: common | vendor | model
	Tags            []string `yaml:"tags,omitempty" json:"tags,omitempty"`   // optional: common | vendor/* | model/*
	TargetModel     string   `yaml:"target_model" json:"targetModel"`
	AllowedTools    []string `yaml:"allowed_tools,omitempty" json:"allowedTools,omitempty"`
	AllowedToolsCC  []string `yaml:"allowedTools,omitempty" json:"-"` // camelCase YAML compatibility
	MCPServers      []any    `yaml:"mcp_servers,omitempty" json:"mcp_servers,omitempty"` // MUST be empty (D-15)
	Hints           []string `yaml:"hints,omitempty" json:"hints,omitempty"`
	CostCapUSD      float64  `yaml:"cost_cap_usd,omitempty" json:"costCapUsd,omitempty"`
	EvidenceSummary string   `yaml:"evidence_summary,omitempty" json:"evidenceSummary,omitempty"`
}

// StepCase holds one parsed and validated grading case from a step's `cases/` folder.
type StepCase struct {
	ID         string             `json:"id"`
	Suite      string             `json:"suite"`
	Message    string             `json:"message"`
	InputFiles map[string][]byte  `json:"inputFiles,omitempty"`
	Graders    []grade.GraderSpec `json:"graders"`
}

// WorkshopStep is an immutable, security-validated loaded step of an imported workshop.
type WorkshopStep struct {
	Config           StepConfig        `json:"config"`
	Layer            string            `json:"layer"` // "common" | "vendor" | "model"
	Readme           string            `json:"readme"`
	StarterFiles     map[string][]byte `json:"starterFiles"`
	StarterVersionID string            `json:"starterVersionId,omitempty"`
	AnswerFiles      map[string][]byte `json:"answerFiles"`
	Cases            []StepCase        `json:"cases"`
	Hints            []string          `json:"hints"`
	EvidenceSummary  string            `json:"evidenceSummary,omitempty"`
}

// Workshop is a validated, imported interactive prompt-engineering workshop (F-45, D-15).
type Workshop struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Level       string         `json:"level"`
	Tags        []string       `json:"tags"`
	Source      string         `json:"source"`
	CommitSHA   string         `json:"commitSha"`
	ProjectID   string         `json:"projectId,omitempty"`
	ImportedAt  string         `json:"importedAt"`
	Steps       []WorkshopStep `json:"steps"`
}

// GitCloner abstracts cloning a commit-pinned workshop repository into a local temporary folder,
// keeping unit tests 100% offline and deterministic.
type GitCloner interface {
	CloneAtCommit(ctx context.Context, repoURL, commitSHA, destDir string) error
}

// ImportWorkshopRequest specifies either a local workshop directory or a 40-hex commit-pinned Git URL.
type ImportWorkshopRequest struct {
	LocalPath        string    `json:"localPath,omitempty"`
	GitURL           string    `json:"gitUrl,omitempty"`
	CommitSHA        string    `json:"commitSha,omitempty"` // optional separate 40-hex SHA paired with GitURL
	ProjectID        string    `json:"projectId,omitempty"` // optional existing project; defaults to auto-created shareable tutorial project
	ConfirmElevation bool      `json:"confirmElevation,omitempty"`
	Cloner           GitCloner `json:"-"` // optional per-request override of Manager.GitCloner
}

// ManagerConfig configures a tutorial Manager.
type ManagerConfig struct {
	Store        *store.Store
	Gate         *egress.Gate
	Engine       *engine.Engine
	WorkshopsDir string // under <dataDir>/workshops/ or t.TempDir(); memory-only when empty
	GitCloner    GitCloner
}

// Manager owns workshop loading, persistence under WorkshopsDir, isolated learner grading,
// and shareable-only experiment-to-workshop step export (F-45, F-46, D-15).
type Manager struct {
	Store        *store.Store
	Gate         *egress.Gate
	Engine       *engine.Engine
	WorkshopsDir string
	GitCloner    GitCloner

	mu        sync.RWMutex
	workshops map[string]Workshop
	loadedDir bool
}

// NewManager constructs a Manager and loads any persisted workshops from cfg.WorkshopsDir.
func NewManager(cfg ManagerConfig) (*Manager, error) {
	m := &Manager{
		Store:        cfg.Store,
		Gate:         cfg.Gate,
		Engine:       cfg.Engine,
		WorkshopsDir: strings.TrimSpace(cfg.WorkshopsDir),
		GitCloner:    cfg.GitCloner,
		workshops:    make(map[string]Workshop),
	}
	if m.WorkshopsDir != "" {
		if err := m.loadPersistedWorkshops(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// ValidateGitWorkshopURL verifies that rawURL is an https/ssh Git URL strictly pinned to an exact
// 40-character hexadecimal commit SHA via `#<40-hex>` (or trailing `@<40-hex>` in the URL path).
// Branch names, tags, short SHAs, unpinned URLs, insecure schemes, and embedded credentials are rejected (D-15, N-08).
func ValidateGitWorkshopURL(rawURL string) (repoURL, commitSHA string, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: empty git URL", ErrUnpinnedGitURL)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("%w: invalid URL: %v", ErrUnpinnedGitURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "ssh" && scheme != "git+ssh" {
		return "", "", fmt.Errorf("%w: unsupported git scheme %q (use https or ssh)", ErrUnpinnedGitURL, u.Scheme)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", "", fmt.Errorf("%w: missing repository host", ErrUnpinnedGitURL)
	}
	// Never permit embedded passwords/tokens inside https URLs (N-08).
	if scheme == "https" && u.User != nil {
		return "", "", fmt.Errorf("%w: embedded credentials in https URL are forbidden (N-08)", ErrUnpinnedGitURL)
	}
	if strings.Trim(u.Path, "/") == "" {
		return "", "", fmt.Errorf("%w: missing repository path", ErrUnpinnedGitURL)
	}

	// Primary canonical form: #<40-hex-sha>
	if frag := strings.TrimSpace(u.Fragment); frag != "" {
		if !reHex40.MatchString(frag) {
			return "", "", fmt.Errorf("%w: ref %q is not a full 40-hex commit SHA", ErrUnpinnedGitURL, frag)
		}
		u.Fragment = ""
		return u.String(), strings.ToLower(frag), nil
	}

	// Secondary form: trailing @<40-hex-sha> on the repository path.
	if idx := strings.LastIndex(u.Path, "@"); idx >= 0 {
		ref := strings.TrimSpace(u.Path[idx+1:])
		if !reHex40.MatchString(ref) {
			return "", "", fmt.Errorf("%w: ref %q is not a full 40-hex commit SHA", ErrUnpinnedGitURL, ref)
		}
		basePath := u.Path[:idx]
		if strings.Trim(basePath, "/") == "" {
			return "", "", fmt.Errorf("%w: missing repository path", ErrUnpinnedGitURL)
		}
		u.Path = basePath
		return u.String(), strings.ToLower(ref), nil
	}

	return "", "", fmt.Errorf("%w: missing 40-hex commit SHA pin", ErrUnpinnedGitURL)
}

// ValidateTag checks that tag follows the F-16 layered taxonomy: "common", "vendor/<name>", or "model/<name>".
func ValidateTag(tag string) error {
	t := strings.TrimSpace(tag)
	if t == "common" {
		return nil
	}
	if strings.HasPrefix(t, "vendor/") {
		rest := strings.TrimPrefix(t, "vendor/")
		if reTagSegment.MatchString(rest) {
			return nil
		}
	}
	if strings.HasPrefix(t, "model/") {
		rest := strings.TrimPrefix(t, "model/")
		if reTagSegment.MatchString(rest) {
			return nil
		}
	}
	return fmt.Errorf("%w: invalid workshop tag %q (expected common, vendor/*, or model/*)", ErrInvalidWorkshop, tag)
}

// ListWorkshops returns all imported workshops sorted deterministically by workshop ID.
func (m *Manager) ListWorkshops() []Workshop {
	m.ensureLoaded()
	m.mu.RLock()
	defer m.mu.RUnlock()

	ids := make([]string, 0, len(m.workshops))
	for id := range m.workshops {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := make([]Workshop, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneWorkshop(m.workshops[id]))
	}
	return out
}

// GetWorkshop returns a deep copy of the imported workshop matching workshopID.
func (m *Manager) GetWorkshop(workshopID string) (Workshop, error) {
	m.ensureLoaded()
	m.mu.RLock()
	defer m.mu.RUnlock()

	w, ok := m.workshops[strings.TrimSpace(workshopID)]
	if !ok {
		return Workshop{}, fmt.Errorf("%w: %s", ErrWorkshopNotFound, workshopID)
	}
	return cloneWorkshop(w), nil
}

// ImportWorkshop loads and validates an untrusted workshop from a local directory OR a 40-hex
// commit-pinned Git URL, enforcing ALL D-15 and N-12 security guards before persisting anything:
//   - Git URLs without an exact 40-hex commit SHA are rejected (ErrUnpinnedGitURL).
//   - ANY mcp_servers declaration at workshop or step level is rejected (ErrMCPServersForbidden).
//   - Every path in the workshop tree is validated through osx.ContainPath, refusing ANY symlink
//     escape (ErrPathTraversal) or private/ path (ErrPrivatePathRefused).
//   - Every step's cases/ graders are parsed via grade.DecodeGraderSpecs and every plugin grader
//     is verified against st.ListPluginsWithState(ctx); uninstalled or unapproved plugins are
//     refused (ErrUninstalledPluginGrader) and NEVER auto-installed.
func (m *Manager) ImportWorkshop(ctx context.Context, req ImportWorkshopRequest) (Workshop, error) {
	m.ensureLoaded()

	localPath := strings.TrimSpace(req.LocalPath)
	gitURL := strings.TrimSpace(req.GitURL)
	if localPath == "" && gitURL == "" {
		return Workshop{}, fmt.Errorf("%w: either localPath or gitUrl is required", ErrInvalidWorkshop)
	}
	if localPath != "" && gitURL != "" {
		return Workshop{}, fmt.Errorf("%w: specify either localPath or gitUrl, not both", ErrInvalidWorkshop)
	}

	var (
		sourceLabel string
		commitSHA   string
		rootDir     string
		cleanup     func()
	)

	if gitURL != "" {
		candidateURL := gitURL
		if sha := strings.TrimSpace(req.CommitSHA); sha != "" {
			if strings.Contains(candidateURL, "#") {
				// Both fragment and CommitSHA supplied: validate URL first and confirm exact match.
				repo, fragSHA, err := ValidateGitWorkshopURL(candidateURL)
				if err != nil {
					return Workshop{}, err
				}
				if !reHex40.MatchString(sha) || !strings.EqualFold(fragSHA, sha) {
					return Workshop{}, fmt.Errorf("%w: commitSha %q does not match URL ref %q", ErrUnpinnedGitURL, sha, fragSHA)
				}
				sourceLabel = repo
				commitSHA = fragSHA
			} else {
				candidateURL = candidateURL + "#" + sha
				repo, parsedSHA, err := ValidateGitWorkshopURL(candidateURL)
				if err != nil {
					return Workshop{}, err
				}
				sourceLabel = repo
				commitSHA = parsedSHA
			}
		} else {
			repo, parsedSHA, err := ValidateGitWorkshopURL(candidateURL)
			if err != nil {
				return Workshop{}, err
			}
			sourceLabel = repo
			commitSHA = parsedSHA
		}

		cloner := req.Cloner
		if cloner == nil {
			cloner = m.GitCloner
		}
		if cloner == nil {
			return Workshop{}, ErrGitClonerNotConfigured
		}

		tmpDir, err := os.MkdirTemp("", "zoorompt-workshop-*")
		if err != nil {
			return Workshop{}, fmt.Errorf("create temp clone dir: %w", err)
		}
		cleanup = func() { _ = os.RemoveAll(tmpDir) }
		defer cleanup()

		if err := cloner.CloneAtCommit(ctx, sourceLabel, commitSHA, tmpDir); err != nil {
			return Workshop{}, fmt.Errorf("clone workshop %s@%s: %w", sourceLabel, commitSHA, err)
		}
		rootDir = tmpDir
	} else {
		absLocal, err := filepath.Abs(localPath)
		if err != nil {
			return Workshop{}, fmt.Errorf("resolve localPath: %w", err)
		}
		if hasPrivateSegment(absLocal) {
			return Workshop{}, fmt.Errorf("%w: %s", ErrPrivatePathRefused, localPath)
		}
		sourceLabel = absLocal
		rootDir = absLocal
	}

	// Guard 1 (N-12, D-15): Scan the entire workshop tree before reading any file,
	// rejecting ANY private/ path, symlink escape, or symlinked directory.
	if err := scanWorkshopTreeSecurity(rootDir); err != nil {
		return Workshop{}, err
	}

	// Guard 2: Load & validate config.yml via osx.ContainPath, checking for mcp_servers BEFORE typed decode.
	cfgPath, err := osx.ContainPath(rootDir, "config.yml")
	if err != nil {
		return Workshop{}, err
	}
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		return Workshop{}, fmt.Errorf("%w: read config.yml: %v", ErrInvalidWorkshop, err)
	}
	cfg, err := parseAndValidateWorkshopConfig(rawCfg)
	if err != nil {
		return Workshop{}, err
	}

	// Pre-fetch installed plugins once so we can verify every plugin grader without auto-installing (D-15).
	var installedPlugins []store.PluginWithState
	var pluginsLoaded bool
	ensurePlugins := func() ([]store.PluginWithState, error) {
		if pluginsLoaded {
			return installedPlugins, nil
		}
		if m.Store == nil {
			return nil, ErrUninstalledPluginGrader
		}
		list, err := m.Store.ListPluginsWithState(ctx)
		if err != nil {
			return nil, fmt.Errorf("list installed plugins: %w", err)
		}
		installedPlugins = list
		pluginsLoaded = true
		return installedPlugins, nil
	}

	// Guard 3: Load every step's README.md, starter/, cases/, answer/, and hints via osx.ContainPath,
	// parsing all graders through grade.DecodeGraderSpecs and verifying plugin graders.
	steps := make([]WorkshopStep, 0, len(cfg.Steps))
	for _, sc := range cfg.Steps {
		step, err := loadWorkshopStep(rootDir, cfg.Tags, sc, ensurePlugins)
		if err != nil {
			return Workshop{}, fmt.Errorf("step %q: %w", sc.ID, err)
		}
		steps = append(steps, step)
	}

	// Compute deterministic content hash for local workshops if no git CommitSHA is present.
	if commitSHA == "" {
		commitSHA = computeWorkshopDigest(cfg, steps)
	}

	// Ensure isolated tutorial project and import starter versions into store (if Store configured).
	var projectID string
	if m.Store != nil {
		pid, err := m.resolveOrCreateTutorialProject(ctx, cfg.ID, req.ProjectID)
		if err != nil {
			return Workshop{}, err
		}
		projectID = pid

		for i := range steps {
			if len(steps[i].StarterFiles) == 0 {
				continue
			}
			rep, err := diff.ImportInlineFiles(
				ctx,
				m.Store,
				projectID,
				"",
				steps[i].StarterFiles,
				"",
				fmt.Sprintf("tutorial:%s/%s:starter", cfg.ID, steps[i].Config.ID),
				diff.OriginTutorial,
				fmt.Sprintf("%s/%s:starter", cfg.ID, steps[i].Config.ID),
				req.ConfirmElevation,
			)
			if err != nil {
				return Workshop{}, fmt.Errorf("import starter files for step %q: %w", steps[i].Config.ID, err)
			}
			steps[i].StarterVersionID = rep.VersionID
		}
	}

	w := Workshop{
		ID:          cfg.ID,
		Name:        cfg.Name,
		Description: cfg.Description,
		Level:       cfg.Level,
		Tags:        append([]string(nil), cfg.Tags...),
		Source:      sourceLabel,
		CommitSHA:   commitSHA,
		ProjectID:   projectID,
		ImportedAt:  store.NowRFC3339(),
		Steps:       steps,
	}

	// Persist manifest under WorkshopsDir (outside any git repo per N-07) if configured.
	if m.WorkshopsDir != "" {
		if err := m.persistWorkshop(w); err != nil {
			return Workshop{}, err
		}
	}

	m.mu.Lock()
	if m.workshops == nil {
		m.workshops = make(map[string]Workshop)
	}
	m.workshops[w.ID] = cloneWorkshop(w)
	m.mu.Unlock()

	return cloneWorkshop(w), nil
}

// --- Workshop Security & Parsing Helpers ---

func scanWorkshopTreeSecurity(rootDir string) error {
	linfo, err := os.Lstat(rootDir)
	if err != nil {
		return fmt.Errorf("stat workshop dir: %w", err)
	}
	if !linfo.IsDir() {
		if linfo.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(rootDir)
			if err != nil {
				return fmt.Errorf("%w: resolve workshop root: %v", ErrPathTraversal, err)
			}
			if hasPrivateSegment(resolved) {
				return fmt.Errorf("%w: %s", ErrPrivatePathRefused, rootDir)
			}
			fi, err := os.Stat(resolved)
			if err != nil || !fi.IsDir() {
				return fmt.Errorf("%w: workshop root is not a directory", ErrInvalidWorkshop)
			}
		} else {
			return fmt.Errorf("%w: workshop path is not a directory", ErrInvalidWorkshop)
		}
	}

	return filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if p == rootDir {
			return nil
		}
		name := d.Name()
		if name == ".git" || name == ".DS_Store" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		relOS, err := filepath.Rel(rootDir, p)
		if err != nil {
			return err
		}
		if strings.EqualFold(name, "private") || hasPrivateSegment(relOS) {
			return fmt.Errorf("%w: %s", ErrPrivatePathRefused, filepath.ToSlash(relOS))
		}

		// Check canonical containment via osx.ContainPath for every file, directory, and symlink (N-12).
		canon, err := osx.ContainPath(rootDir, relOS)
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			fi, err := os.Stat(canon)
			if err != nil {
				// Broken symlink inside an untrusted workshop is rejected fail-closed.
				return fmt.Errorf("%w: broken or escaped symlink %s", ErrPathTraversal, filepath.ToSlash(relOS))
			}
			if fi.IsDir() {
				return fmt.Errorf("%w: symlinked directory forbidden in workshop: %s", ErrPathTraversal, filepath.ToSlash(relOS))
			}
			if !fi.Mode().IsRegular() {
				return fmt.Errorf("%w: non-regular symlink target: %s", ErrInvalidWorkshop, filepath.ToSlash(relOS))
			}
		}
		return nil
	})
}

func parseAndValidateWorkshopConfig(raw []byte) (WorkshopConfig, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return WorkshopConfig{}, fmt.Errorf("%w: empty config.yml", ErrInvalidWorkshop)
	}

	// Inspect raw YAML AST first so ANY form of mcp_servers (sequence, map, scalar) at workshop or
	// step level is caught deterministically as ErrMCPServersForbidden before typed decoding (D-15).
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return WorkshopConfig{}, fmt.Errorf("%w: parse config.yml: %v", ErrInvalidWorkshop, err)
	}
	if err := checkNoMCPServersNode(&doc); err != nil {
		return WorkshopConfig{}, err
	}

	var cfg WorkshopConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return WorkshopConfig{}, fmt.Errorf("%w: decode config.yml: %v", ErrInvalidWorkshop, err)
	}
	return validateWorkshopConfig(cfg)
}

func unwrapYAMLAlias(n *yaml.Node) *yaml.Node {
	for depth := 0; n != nil && n.Kind == yaml.AliasNode && depth < 16; depth++ {
		n = n.Alias
	}
	return n
}

func checkNoMCPServersNode(doc *yaml.Node) error {
	if doc == nil {
		return nil
	}
	root := unwrapYAMLAlias(doc)
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = unwrapYAMLAlias(root.Content[0])
	}
	if root == nil || root.Kind != yaml.MappingNode {
		return fmt.Errorf("%w: config.yml root must be a YAML mapping", ErrInvalidWorkshop)
	}

	for i := 0; i+1 < len(root.Content); i += 2 {
		k := strings.TrimSpace(root.Content[i].Value)
		v := unwrapYAMLAlias(root.Content[i+1])
		if isMCPServersKey(k) && isNonEmptyYAMLNode(v) {
			return fmt.Errorf("%w: declared at workshop level (%s)", ErrMCPServersForbidden, k)
		}
		if k == "steps" && v != nil && v.Kind == yaml.SequenceNode {
			for idx, rawStepNode := range v.Content {
				stepNode := unwrapYAMLAlias(rawStepNode)
				if stepNode == nil || stepNode.Kind != yaml.MappingNode {
					continue
				}
				for j := 0; j+1 < len(stepNode.Content); j += 2 {
					sk := strings.TrimSpace(stepNode.Content[j].Value)
					sv := unwrapYAMLAlias(stepNode.Content[j+1])
					if isMCPServersKey(sk) && isNonEmptyYAMLNode(sv) {
						return fmt.Errorf("%w: declared at step[%d] (%s)", ErrMCPServersForbidden, idx, sk)
					}
				}
			}
		}
	}
	return nil
}

func isMCPServersKey(key string) bool {
	return key == "mcp_servers" || key == "mcpServers"
}

func isNonEmptyYAMLNode(n *yaml.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case yaml.SequenceNode:
		return len(n.Content) > 0
	case yaml.MappingNode:
		return len(n.Content) > 0
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			return false
		}
		return strings.TrimSpace(n.Value) != ""
	default:
		return true
	}
}

func validateWorkshopConfig(cfg WorkshopConfig) (WorkshopConfig, error) {
	if len(cfg.MCPServers) > 0 {
		return WorkshopConfig{}, fmt.Errorf("%w: workshop declares %d mcp_servers", ErrMCPServersForbidden, len(cfg.MCPServers))
	}
	cfg.ID = strings.TrimSpace(cfg.ID)
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.Description = strings.TrimSpace(cfg.Description)
	cfg.Level = strings.ToLower(strings.TrimSpace(cfg.Level))

	if !isSafeIdentifier(cfg.ID) {
		return WorkshopConfig{}, fmt.Errorf("%w: invalid workshop id %q", ErrInvalidWorkshop, cfg.ID)
	}
	if cfg.Name == "" {
		return WorkshopConfig{}, fmt.Errorf("%w: workshop name is required", ErrInvalidWorkshop)
	}
	if !validLevels[cfg.Level] {
		return WorkshopConfig{}, fmt.Errorf("%w: unsupported workshop level %q", ErrInvalidWorkshop, cfg.Level)
	}
	if cfg.Level == "" {
		cfg.Level = "beginner"
	}

	if len(cfg.Tags) == 0 {
		cfg.Tags = []string{"common"}
	}
	for i, t := range cfg.Tags {
		t = strings.TrimSpace(t)
		if err := ValidateTag(t); err != nil {
			return WorkshopConfig{}, err
		}
		cfg.Tags[i] = t
	}

	if len(cfg.Steps) == 0 {
		return WorkshopConfig{}, fmt.Errorf("%w: workshop must declare at least one step", ErrInvalidWorkshop)
	}

	seenSteps := make(map[string]struct{}, len(cfg.Steps))
	for i := range cfg.Steps {
		s := &cfg.Steps[i]
		if len(s.MCPServers) > 0 {
			return WorkshopConfig{}, fmt.Errorf("%w: step %q declares %d mcp_servers", ErrMCPServersForbidden, s.ID, len(s.MCPServers))
		}
		s.ID = strings.TrimSpace(s.ID)
		s.Title = strings.TrimSpace(s.Title)
		s.Path = strings.TrimSpace(s.Path)
		s.TargetModel = strings.TrimSpace(s.TargetModel)
		s.Layer = strings.ToLower(strings.TrimSpace(s.Layer))

		if !isSafeIdentifier(s.ID) {
			return WorkshopConfig{}, fmt.Errorf("%w: invalid step id %q", ErrInvalidWorkshop, s.ID)
		}
		if _, dup := seenSteps[s.ID]; dup {
			return WorkshopConfig{}, fmt.Errorf("%w: duplicate step id %q", ErrInvalidWorkshop, s.ID)
		}
		seenSteps[s.ID] = struct{}{}

		if s.Title == "" {
			return WorkshopConfig{}, fmt.Errorf("%w: step %q missing title", ErrInvalidWorkshop, s.ID)
		}
		if s.Path == "" {
			s.Path = path.Join("steps", s.ID)
		}
		if !validLayers[s.Layer] {
			return WorkshopConfig{}, fmt.Errorf("%w: step %q invalid layer %q", ErrInvalidWorkshop, s.ID, s.Layer)
		}
		for j, t := range s.Tags {
			t = strings.TrimSpace(t)
			if err := ValidateTag(t); err != nil {
				return WorkshopConfig{}, fmt.Errorf("step %q: %w", s.ID, err)
			}
			s.Tags[j] = t
		}
		// Merge camelCase allowedTools alias if provided.
		if len(s.AllowedToolsCC) > 0 {
			s.AllowedTools = dedupeNonEmptyStrings(append(s.AllowedTools, s.AllowedToolsCC...))
			s.AllowedToolsCC = nil
		} else {
			s.AllowedTools = dedupeNonEmptyStrings(s.AllowedTools)
		}
		if s.CostCapUSD < 0 {
			return WorkshopConfig{}, fmt.Errorf("%w: step %q negative cost_cap_usd", ErrInvalidWorkshop, s.ID)
		}
	}

	return cfg, nil
}

func loadWorkshopStep(
	workshopRoot string,
	workshopTags []string,
	sc StepConfig,
	getPlugins func() ([]store.PluginWithState, error),
) (WorkshopStep, error) {
	// Validate step directory via osx.ContainPath (N-12).
	stepDirCanon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(sc.Path))
	if err != nil {
		return WorkshopStep{}, err
	}
	fi, err := os.Stat(stepDirCanon)
	if err != nil {
		return WorkshopStep{}, fmt.Errorf("%w: step path %q: %v", ErrInvalidWorkshop, sc.Path, err)
	}
	if !fi.IsDir() {
		return WorkshopStep{}, fmt.Errorf("%w: step path %q is not a directory", ErrInvalidWorkshop, sc.Path)
	}

	// Read README.md strictly via osx.ContainPath.
	readmeRel := path.Join(sc.Path, "README.md")
	readmeCanon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(readmeRel))
	if err != nil {
		return WorkshopStep{}, err
	}
	readmeBytes, err := os.ReadFile(readmeCanon)
	if err != nil {
		return WorkshopStep{}, fmt.Errorf("%w: read %s: %v", ErrInvalidWorkshop, readmeRel, err)
	}

	// Read starter/ files strictly via osx.ContainPath (required, non-empty).
	starterRel := path.Join(sc.Path, "starter")
	starterFiles, err := readContainedDirFiles(workshopRoot, starterRel, true)
	if err != nil {
		return WorkshopStep{}, fmt.Errorf("starter/: %w", err)
	}
	if len(starterFiles) == 0 {
		return WorkshopStep{}, fmt.Errorf("%w: starter/ directory has no files", ErrInvalidWorkshop)
	}

	// Read answer/ files strictly via osx.ContainPath (optional if omitted, validated if present).
	answerRel := path.Join(sc.Path, "answer")
	answerFiles, err := readContainedDirFiles(workshopRoot, answerRel, false)
	if err != nil {
		return WorkshopStep{}, fmt.Errorf("answer/: %w", err)
	}

	// Read cases/ strictly via osx.ContainPath and verify all graders via grade.DecodeGraderSpecs
	// + installed/approved plugin check (D-15).
	casesRel := path.Join(sc.Path, "cases")
	cases, err := loadStepCases(workshopRoot, casesRel, sc.ID, getPlugins)
	if err != nil {
		return WorkshopStep{}, fmt.Errorf("cases/: %w", err)
	}
	if len(cases) == 0 {
		return WorkshopStep{}, fmt.Errorf("%w: step must declare at least one grading case", ErrInvalidWorkshop)
	}

	// Collect hints from config.yml plus optional hints.md / hints.txt / hints/ folder.
	hints := append([]string(nil), sc.Hints...)
	extraHints, err := loadOptionalStepHints(workshopRoot, sc.Path)
	if err != nil {
		return WorkshopStep{}, fmt.Errorf("hints: %w", err)
	}
	hints = append(hints, extraHints...)
	if hints == nil {
		hints = []string{}
	}

	layer := deriveStepLayer(sc, workshopTags)
	evidence := strings.TrimSpace(sc.EvidenceSummary)
	if evidence == "" {
		evidence = extractEvidenceSection(string(readmeBytes))
	}

	return WorkshopStep{
		Config:          sc,
		Layer:           layer,
		Readme:          string(readmeBytes),
		StarterFiles:    starterFiles,
		AnswerFiles:     answerFiles,
		Cases:           cases,
		Hints:           hints,
		EvidenceSummary: evidence,
	}, nil
}

func readContainedDirFiles(workshopRoot, dirRel string, required bool) (map[string][]byte, error) {
	canonDir, err := osx.ContainPath(workshopRoot, filepath.FromSlash(dirRel))
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(canonDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !required {
			return map[string][]byte{}, nil
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalidWorkshop, err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory", ErrInvalidWorkshop, dirRel)
	}

	files := make(map[string][]byte)
	err = filepath.WalkDir(canonDir, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if p == canonDir {
			return nil
		}
		name := d.Name()
		if name == ".git" || name == ".DS_Store" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		subRelOS, err := filepath.Rel(canonDir, p)
		if err != nil {
			return err
		}
		fullRel := filepath.Join(filepath.FromSlash(dirRel), subRelOS)
		if strings.EqualFold(name, "private") || hasPrivateSegment(fullRel) {
			return fmt.Errorf("%w: %s", ErrPrivatePathRefused, filepath.ToSlash(fullRel))
		}
		canonTarget, err := osx.ContainPath(workshopRoot, fullRel)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		tInfo, err := os.Stat(canonTarget)
		if err != nil {
			return err
		}
		if !tInfo.Mode().IsRegular() {
			return fmt.Errorf("%w: non-regular file %s", ErrInvalidWorkshop, filepath.ToSlash(fullRel))
		}
		data, err := os.ReadFile(canonTarget)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(subRelOS)] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func loadOptionalStepHints(workshopRoot, stepRel string) ([]string, error) {
	var hints []string
	for _, name := range []string{"hints.md", "hints.txt"} {
		rel := path.Join(stepRel, name)
		canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(canon)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		if txt := strings.TrimSpace(string(data)); txt != "" {
			hints = append(hints, txt)
		}
	}

	hintsDirRel := path.Join(stepRel, "hints")
	hintFiles, err := readContainedDirFiles(workshopRoot, hintsDirRel, false)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(hintFiles))
	for k := range hintFiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if txt := strings.TrimSpace(string(hintFiles[k])); txt != "" {
			hints = append(hints, txt)
		}
	}
	return hints, nil
}

// --- Step Cases & Grader Verification (D-15) ---

type rawWorkshopCaseSuite struct {
	Suite string            `json:"suite"`
	Cases []json.RawMessage `json:"cases"`
	Evals []json.RawMessage `json:"evals"`
}

type rawWorkshopCase struct {
	ID          string            `json:"id"`
	Suite       string            `json:"suite"`
	Message     string            `json:"message"`
	Prompt      string            `json:"prompt"`
	UserMessage string            `json:"user_message"`
	MessageFile string            `json:"message_file"`
	PromptFile  string            `json:"prompt_file"`
	Inputs      []json.RawMessage `json:"inputs"`
	InputFiles  []json.RawMessage `json:"input_files"`
	Files       []json.RawMessage `json:"files"`
	Graders     json.RawMessage   `json:"graders"`
}

func loadStepCases(
	workshopRoot, casesRel, defaultSuite string,
	getPlugins func() ([]store.PluginWithState, error),
) ([]StepCase, error) {
	canonCases, err := osx.ContainPath(workshopRoot, filepath.FromSlash(casesRel))
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(canonCases)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWorkshop, err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory", ErrInvalidWorkshop, casesRel)
	}

	var parsed []StepCase

	// Layout 1: cases/cases.json or cases/evals.json
	for _, suiteFile := range []string{"cases.json", "evals.json"} {
		rel := path.Join(casesRel, suiteFile)
		canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
		if err != nil {
			return nil, err
		}
		if _, err := os.Lstat(canon); err == nil {
			list, err := parseWorkshopCaseSuiteFile(workshopRoot, casesRel, canon, defaultSuite)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", suiteFile, err)
			}
			parsed = append(parsed, list...)
		}
	}

	// Layout 2: direct prompt + graders.json in cases/
	if len(parsed) == 0 && hasDirectStepCaseFiles(canonCases) {
		sc, err := loadStepCaseDir(workshopRoot, casesRel, defaultSuite, "case-1")
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, sc)
	}

	// Layout 3: individual *.json files and/or per-case subdirectories under cases/
	if len(parsed) == 0 {
		entries, err := os.ReadDir(canonCases)
		if err != nil {
			return nil, err
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})
		for idx, de := range entries {
			name := de.Name()
			if name == ".git" || name == ".DS_Store" || name == "inputs" {
				continue
			}
			if strings.EqualFold(name, "private") {
				return nil, fmt.Errorf("%w: %s", ErrPrivatePathRefused, path.Join(casesRel, name))
			}
			entryRel := path.Join(casesRel, name)
			canonEntry, err := osx.ContainPath(workshopRoot, filepath.FromSlash(entryRel))
			if err != nil {
				return nil, err
			}
			eInfo, err := os.Stat(canonEntry)
			if err != nil {
				return nil, err
			}
			if eInfo.IsDir() {
				sc, err := loadStepCaseDir(workshopRoot, entryRel, defaultSuite, name)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				parsed = append(parsed, sc)
			} else if strings.HasSuffix(strings.ToLower(name), ".json") && name != "graders.json" {
				raw, err := os.ReadFile(canonEntry)
				if err != nil {
					return nil, err
				}
				sc, err := parseSingleRawCase(workshopRoot, casesRel, defaultSuite, fmt.Sprintf("case-%d", idx+1), raw)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				parsed = append(parsed, sc)
			}
		}
	}

	// Security Guard (D-15): verify EVERY grader across every case; check plugin graders against
	// st.ListPluginsWithState(ctx) and refuse uninstalled/unapproved plugins (NEVER auto-install!).
	seenCaseIDs := make(map[string]struct{}, len(parsed))
	for i := range parsed {
		c := &parsed[i]
		if c.ID == "" {
			c.ID = fmt.Sprintf("case-%d", i+1)
		}
		if _, dup := seenCaseIDs[c.ID]; dup {
			return nil, fmt.Errorf("%w: duplicate case id %q", ErrInvalidWorkshop, c.ID)
		}
		seenCaseIDs[c.ID] = struct{}{}

		if len(c.Graders) == 0 {
			return nil, fmt.Errorf("%w: case %q must declare at least one grader", ErrInvalidWorkshop, c.ID)
		}
		if err := verifyStepCaseGraders(c.Graders, getPlugins); err != nil {
			return nil, fmt.Errorf("case %q: %w", c.ID, err)
		}
	}

	return parsed, nil
}

func parseWorkshopCaseSuiteFile(workshopRoot, baseRel, canonPath, defaultSuite string) ([]StepCase, error) {
	raw, err := os.ReadFile(canonPath)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty cases file", ErrInvalidWorkshop)
	}

	suite := defaultSuite
	var items []json.RawMessage
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("%w: parse cases array: %v", ErrInvalidWorkshop, err)
		}
	} else {
		var wrapper rawWorkshopCaseSuite
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			return nil, fmt.Errorf("%w: parse cases object: %v", ErrInvalidWorkshop, err)
		}
		if strings.TrimSpace(wrapper.Suite) != "" {
			suite = strings.TrimSpace(wrapper.Suite)
		}
		items = append(items, wrapper.Cases...)
		items = append(items, wrapper.Evals...)
	}

	out := make([]StepCase, 0, len(items))
	for i, item := range items {
		sc, err := parseSingleRawCase(workshopRoot, baseRel, suite, fmt.Sprintf("case-%d", i+1), item)
		if err != nil {
			return nil, fmt.Errorf("case[%d]: %w", i, err)
		}
		out = append(out, sc)
	}
	return out, nil
}

func hasDirectStepCaseFiles(dir string) bool {
	for _, name := range []string{"case.json", "eval.json", "prompt.txt", "prompt.md", "message.txt", "message.md", "graders.json"} {
		if fi, err := os.Lstat(filepath.Join(dir, name)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

func loadStepCaseDir(workshopRoot, caseRel, defaultSuite, defaultID string) (StepCase, error) {
	var rc rawWorkshopCase
	for _, meta := range []string{"case.json", "eval.json"} {
		rel := path.Join(caseRel, meta)
		canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
		if err != nil {
			return StepCase{}, err
		}
		if _, err := os.Lstat(canon); err == nil {
			b, err := os.ReadFile(canon)
			if err != nil {
				return StepCase{}, err
			}
			if err := json.Unmarshal(b, &rc); err != nil {
				return StepCase{}, fmt.Errorf("%w: parse %s: %v", ErrInvalidWorkshop, meta, err)
			}
			break
		}
	}

	if strings.TrimSpace(firstNonEmpty(rc.Message, rc.Prompt, rc.UserMessage, rc.MessageFile, rc.PromptFile)) == "" {
		for _, pName := range []string{"prompt.txt", "prompt.md", "message.txt", "message.md"} {
			rel := path.Join(caseRel, pName)
			canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
			if err != nil {
				return StepCase{}, err
			}
			if _, err := os.Lstat(canon); err == nil {
				b, err := os.ReadFile(canon)
				if err != nil {
					return StepCase{}, err
				}
				rc.Message = string(b)
				break
			}
		}
	}

	// Load graders.json if graders were not embedded in case.json.
	if len(strings.TrimSpace(string(rc.Graders))) == 0 {
		rel := path.Join(caseRel, "graders.json")
		canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
		if err != nil {
			return StepCase{}, err
		}
		if _, err := os.Lstat(canon); err == nil {
			b, err := os.ReadFile(canon)
			if err != nil {
				return StepCase{}, err
			}
			rc.Graders = json.RawMessage(b)
		}
	}

	sc, err := buildStepCase(workshopRoot, caseRel, defaultSuite, defaultID, rc)
	if err != nil {
		return StepCase{}, err
	}

	// Merge any `<caseDir>/inputs/` files strictly via osx.ContainPath.
	inputsRel := path.Join(caseRel, "inputs")
	dirInputs, err := readContainedDirFiles(workshopRoot, inputsRel, false)
	if err != nil {
		return StepCase{}, err
	}
	if len(dirInputs) > 0 {
		if sc.InputFiles == nil {
			sc.InputFiles = make(map[string][]byte, len(dirInputs))
		}
		for k, v := range dirInputs {
			sc.InputFiles[k] = v
		}
	}
	return sc, nil
}

func parseSingleRawCase(workshopRoot, baseRel, defaultSuite, defaultID string, raw json.RawMessage) (StepCase, error) {
	var rc rawWorkshopCase
	if err := json.Unmarshal(raw, &rc); err != nil {
		return StepCase{}, fmt.Errorf("%w: parse case JSON: %v", ErrInvalidWorkshop, err)
	}
	return buildStepCase(workshopRoot, baseRel, defaultSuite, defaultID, rc)
}

func buildStepCase(workshopRoot, baseRel, defaultSuite, defaultID string, rc rawWorkshopCase) (StepCase, error) {
	id := strings.TrimSpace(rc.ID)
	if id == "" {
		id = defaultID
	}
	suite := strings.TrimSpace(rc.Suite)
	if suite == "" {
		suite = defaultSuite
	}

	msg := firstNonEmpty(rc.Message, rc.Prompt, rc.UserMessage)
	if msg == "" {
		if f := firstNonEmpty(rc.MessageFile, rc.PromptFile); f != "" {
			rel := path.Join(baseRel, filepath.ToSlash(f))
			canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
			if err != nil {
				return StepCase{}, err
			}
			b, err := os.ReadFile(canon)
			if err != nil {
				return StepCase{}, fmt.Errorf("read message file %s: %w", f, err)
			}
			msg = string(b)
		}
	}
	if strings.TrimSpace(msg) == "" {
		return StepCase{}, fmt.Errorf("%w: case %q missing prompt/message", ErrInvalidWorkshop, id)
	}

	// Decode graders strictly via grade.DecodeGraderSpecs (F-04, D-15).
	graders, err := grade.DecodeGraderSpecs(rc.Graders)
	if err != nil {
		return StepCase{}, fmt.Errorf("decode graders: %w", err)
	}

	// Collect any declared input file references strictly via osx.ContainPath.
	inputs := make(map[string][]byte)
	allRefs := make([]json.RawMessage, 0, len(rc.Inputs)+len(rc.InputFiles)+len(rc.Files))
	allRefs = append(allRefs, rc.Inputs...)
	allRefs = append(allRefs, rc.InputFiles...)
	allRefs = append(allRefs, rc.Files...)
	for _, refRaw := range allRefs {
		if err := loadCaseInputRef(workshopRoot, baseRel, refRaw, inputs); err != nil {
			return StepCase{}, err
		}
	}

	return StepCase{
		ID:         id,
		Suite:      suite,
		Message:    msg,
		InputFiles: inputs,
		Graders:    graders,
	}, nil
}

func loadCaseInputRef(workshopRoot, baseRel string, refRaw json.RawMessage, dst map[string][]byte) error {
	trimmed := strings.TrimSpace(string(refRaw))
	var srcPath, destPath string
	if strings.HasPrefix(trimmed, `"`) {
		if err := json.Unmarshal(refRaw, &srcPath); err != nil {
			return fmt.Errorf("%w: invalid input ref: %v", ErrInvalidWorkshop, err)
		}
	} else {
		var obj struct {
			Src    string `json:"src"`
			Source string `json:"source"`
			Path   string `json:"path"`
			Dest   string `json:"dest"`
			Target string `json:"target"`
		}
		if err := json.Unmarshal(refRaw, &obj); err != nil {
			return fmt.Errorf("%w: invalid input ref object: %v", ErrInvalidWorkshop, err)
		}
		srcPath = firstNonEmpty(obj.Src, obj.Source, obj.Path)
		destPath = firstNonEmpty(obj.Dest, obj.Target)
	}
	if strings.TrimSpace(srcPath) == "" {
		return fmt.Errorf("%w: empty input file reference", ErrInvalidWorkshop)
	}
	if filepath.IsAbs(srcPath) {
		return fmt.Errorf("%w: absolute input path refused: %s", ErrPathTraversal, srcPath)
	}
	if hasPrivateSegment(srcPath) {
		return fmt.Errorf("%w: %s", ErrPrivatePathRefused, srcPath)
	}

	rel := path.Join(baseRel, filepath.ToSlash(srcPath))
	canon, err := osx.ContainPath(workshopRoot, filepath.FromSlash(rel))
	if err != nil {
		return err
	}
	fi, err := os.Stat(canon)
	if err != nil {
		return fmt.Errorf("input file %s: %w", srcPath, err)
	}
	if fi.IsDir() {
		subFiles, err := readContainedDirFiles(workshopRoot, rel, true)
		if err != nil {
			return err
		}
		for k, v := range subFiles {
			target := k
			if destPath != "" {
				cleanDest, err := sanitizeRelativePath(destPath)
				if err != nil {
					return err
				}
				target = path.Join(cleanDest, k)
			}
			dst[target] = v
		}
		return nil
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: input %s is not a regular file", ErrInvalidWorkshop, srcPath)
	}
	data, err := os.ReadFile(canon)
	if err != nil {
		return err
	}
	target := destPath
	if target == "" {
		norm := strings.TrimPrefix(path.Clean(filepath.ToSlash(srcPath)), "./")
		target = strings.TrimPrefix(norm, "inputs/")
	}
	cleanTarget, err := sanitizeRelativePath(target)
	if err != nil {
		return err
	}
	dst[cleanTarget] = data
	return nil
}

// verifyStepCaseGraders enforces D-15:
//   - Non-code kinds (`file`, `regex`, `behaviour`, `llm`) are permitted.
//   - `plugin` graders MUST reference a plugin that is ALREADY installed in st.ListPluginsWithState(ctx)
//     and currently in `approved` or `reenabled` state. Otherwise ErrUninstalledPluginGrader is returned.
func verifyStepCaseGraders(specs []grade.GraderSpec, getPlugins func() ([]store.PluginWithState, error)) error {
	for _, spec := range specs {
		if !grade.IsValidGraderKind(spec.Kind) {
			return fmt.Errorf("%w: grader %q has unsupported kind %q", ErrInvalidWorkshop, spec.ID, spec.Kind)
		}
		if spec.Kind != grade.KindPlugin {
			continue
		}

		pluginRef, err := extractPluginGraderRef(spec.Config)
		if err != nil {
			return fmt.Errorf("%w: grader %q: %v", ErrUninstalledPluginGrader, spec.ID, err)
		}

		installed, err := getPlugins()
		if err != nil {
			return fmt.Errorf("%w: grader %q (%s): %v", ErrUninstalledPluginGrader, spec.ID, pluginRef, err)
		}
		if !isPluginInstalledAndApproved(installed, pluginRef) {
			return fmt.Errorf("%w: grader %q requires plugin %q which is not installed and approved/reenabled",
				ErrUninstalledPluginGrader, spec.ID, pluginRef)
		}
	}
	return nil
}

func extractPluginGraderRef(rawCfg json.RawMessage) (string, error) {
	if len(strings.TrimSpace(string(rawCfg))) == 0 {
		return "", errors.New("missing plugin grader config")
	}
	var pcfg grade.PluginGraderConfig
	if err := json.Unmarshal(rawCfg, &pcfg); err != nil {
		return "", fmt.Errorf("invalid plugin grader config: %w", err)
	}
	ref := strings.TrimSpace(pcfg.InstallID)
	if ref != "" {
		return ref, nil
	}
	// Fallback check for plugin_id / pluginId / installId keys inside untrusted workshop JSON.
	var rawMap map[string]any
	if err := json.Unmarshal(rawCfg, &rawMap); err == nil {
		for _, k := range []string{"installId", "plugin_id", "pluginId"} {
			if s, ok := rawMap[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s), nil
			}
		}
	}
	return "", errors.New("missing install_id / plugin_id")
}

func isPluginInstalledAndApproved(installed []store.PluginWithState, ref string) bool {
	// First check exact InstallID match.
	for _, p := range installed {
		if p.Install.InstallID == ref {
			return p.Action == "approved" || p.Action == "reenabled"
		}
	}
	// Next check latest install matching PluginID (ListPluginsWithState is ordered installed_at ASC, install_id ASC).
	var latestMatch *store.PluginWithState
	for i := range installed {
		if installed[i].Install.PluginID == ref {
			latestMatch = &installed[i]
		}
	}
	if latestMatch != nil {
		return latestMatch.Action == "approved" || latestMatch.Action == "reenabled"
	}
	return false
}

// --- Persistence & Store Helpers ---

func (m *Manager) resolveOrCreateTutorialProject(ctx context.Context, workshopID, requestedProjectID string) (string, error) {
	if pid := strings.TrimSpace(requestedProjectID); pid != "" {
		if _, err := m.Store.GetProject(ctx, pid); err != nil {
			return "", fmt.Errorf("tutorial project %s: %w", pid, err)
		}
		return pid, nil
	}

	// Reuse existing project if workshop was previously imported in this manager.
	m.mu.RLock()
	existing, hasExisting := m.workshops[workshopID]
	m.mu.RUnlock()
	if hasExisting && existing.ProjectID != "" {
		if _, err := m.Store.GetProject(ctx, existing.ProjectID); err == nil {
			return existing.ProjectID, nil
		}
	}

	// Reuse existing shareable tutorial project by name if present, else create one.
	projName := "tutorial:" + workshopID
	projects, err := m.Store.ListProjects(ctx)
	if err == nil {
		for _, p := range projects {
			if p.Name == projName && p.DataClass == store.ClassShareable {
				return p.ID, nil
			}
		}
	}

	proj, err := m.Store.CreateProject(ctx, projName, store.ClassShareable)
	if err != nil {
		return "", fmt.Errorf("create tutorial project: %w", err)
	}
	return proj.ID, nil
}

func (m *Manager) ensureLoaded() {
	m.mu.Lock()
	if m.workshops == nil {
		m.workshops = make(map[string]Workshop)
	}
	already := m.loadedDir || strings.TrimSpace(m.WorkshopsDir) == ""
	m.mu.Unlock()
	if already {
		return
	}
	_ = m.loadPersistedWorkshops()
}

func (m *Manager) loadPersistedWorkshops() error {
	dir := strings.TrimSpace(m.WorkshopsDir)
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.mu.Lock()
			m.loadedDir = true
			m.mu.Unlock()
			return nil
		}
		return fmt.Errorf("read workshops dir: %w", err)
	}

	loaded := make(map[string]Workshop)
	for _, de := range entries {
		if !de.IsDir() || !isSafeIdentifier(de.Name()) {
			continue
		}
		rel := filepath.Join(de.Name(), "workshop.json")
		canon, err := osx.ContainPath(dir, rel)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(canon)
		if err != nil {
			continue
		}
		var w Workshop
		if err := json.Unmarshal(raw, &w); err != nil {
			continue
		}
		if isSafeIdentifier(w.ID) {
			loaded[w.ID] = w
		}
	}

	m.mu.Lock()
	if m.workshops == nil {
		m.workshops = make(map[string]Workshop)
	}
	for id, w := range loaded {
		if _, exists := m.workshops[id]; !exists {
			m.workshops[id] = w
		}
	}
	m.loadedDir = true
	m.mu.Unlock()
	return nil
}

func (m *Manager) persistWorkshop(w Workshop) error {
	dir := strings.TrimSpace(m.WorkshopsDir)
	if dir == "" {
		return nil
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve WorkshopsDir: %w", err)
	}
	inGit, err := osx.IsInsideGitRepo(absDir)
	if err != nil {
		return err
	}
	if inGit {
		return fmt.Errorf("%w: WorkshopsDir %s", osx.ErrDataDirInsideGit, absDir)
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return fmt.Errorf("create WorkshopsDir: %w", err)
	}
	rel := filepath.Join(w.ID, "workshop.json")
	target, err := osx.ContainPath(absDir, rel)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal workshop manifest: %w", err)
	}
	return osx.WriteFileAtomic0600(target, raw)
}

// --- Pure Utility Helpers ---

func deriveStepLayer(sc StepConfig, workshopTags []string) string {
	if sc.Layer != "" {
		return sc.Layer
	}
	checkTags := sc.Tags
	if len(checkTags) == 0 {
		checkTags = workshopTags
	}
	hasVendor := false
	for _, t := range checkTags {
		if strings.HasPrefix(t, "model/") {
			return "model"
		}
		if strings.HasPrefix(t, "vendor/") {
			hasVendor = true
		}
	}
	if sc.TargetModel != "" {
		return "model"
	}
	if hasVendor {
		return "vendor"
	}
	return "common"
}

func extractEvidenceSection(readme string) string {
	lines := strings.Split(readme, "\n")
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") && strings.Contains(strings.ToLower(trimmed), "evidence") {
			start = i + 1
			break
		}
	}
	if start < 0 || start >= len(lines) {
		return ""
	}
	var out []string
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "## ") {
			break
		}
		out = append(out, lines[i])
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func computeWorkshopDigest(cfg WorkshopConfig, steps []WorkshopStep) string {
	payload, _ := json.Marshal(struct {
		Config WorkshopConfig `json:"config"`
		Steps  []WorkshopStep `json:"steps"`
	}{Config: cfg, Steps: steps})
	return store.HashBytes(payload)
}

func isSafeIdentifier(id string) bool {
	if !reSafeIdent.MatchString(id) {
		return false
	}
	return !strings.EqualFold(id, "private") && id != "." && id != ".."
}

func sanitizeRelativePath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: empty path", ErrPathTraversal)
	}
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: NUL byte in path", ErrPathTraversal)
	}
	if strings.Contains(raw, "\\") {
		return "", fmt.Errorf("%w: backslash not allowed: %s", ErrPathTraversal, raw)
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("%w: absolute path not allowed: %s", ErrPathTraversal, raw)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: traversal not allowed: %s", ErrPathTraversal, raw)
		}
		if strings.EqualFold(seg, "private") {
			return "", fmt.Errorf("%w: %s", ErrPrivatePathRefused, raw)
		}
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: invalid relative path: %s", ErrPathTraversal, raw)
	}
	if hasPrivateSegment(cleaned) {
		return "", fmt.Errorf("%w: %s", ErrPrivatePathRefused, raw)
	}
	return cleaned, nil
}

func hasPrivateSegment(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func dedupeNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		t := strings.TrimSpace(s)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func cloneFilesMap(src map[string][]byte) map[string][]byte {
	dst := make(map[string][]byte, len(src))
	for k, v := range src {
		cp := make([]byte, len(v))
		copy(cp, v)
		dst[k] = cp
	}
	return dst
}

func cloneWorkshop(w Workshop) Workshop {
	cp := w
	if w.Tags != nil {
		cp.Tags = append([]string(nil), w.Tags...)
	}
	cp.Steps = make([]WorkshopStep, len(w.Steps))
	for i, s := range w.Steps {
		sc := s
		sc.Config.Tags = append([]string(nil), s.Config.Tags...)
		sc.Config.AllowedTools = append([]string(nil), s.Config.AllowedTools...)
		sc.Config.Hints = append([]string(nil), s.Config.Hints...)
		sc.StarterFiles = cloneFilesMap(s.StarterFiles)
		sc.AnswerFiles = cloneFilesMap(s.AnswerFiles)
		sc.Hints = append([]string(nil), s.Hints...)
		sc.Cases = make([]StepCase, len(s.Cases))
		for j, c := range s.Cases {
			cc := c
			cc.InputFiles = cloneFilesMap(c.InputFiles)
			cc.Graders = make([]grade.GraderSpec, len(c.Graders))
			for k, g := range c.Graders {
				gc := g
				if g.Config != nil {
					gc.Config = append(json.RawMessage(nil), g.Config...)
				}
				cc.Graders[k] = gc
			}
			sc.Cases[j] = cc
		}
		cp.Steps[i] = sc
	}
	return cp
}
