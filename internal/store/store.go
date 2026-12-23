package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"sync"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/migrations"
	_ "modernc.org/sqlite"
)

var (
	// ErrNotFound indicates a requested record does not exist.
	ErrNotFound = errors.New("record not found")
	// ErrExperimentNotTerminal enforces LE-02: verdicts are appended once only after completed/cancelled.
	ErrExperimentNotTerminal = errors.New("experiment must reach terminal status (completed or cancelled) before appending verdict (LE-02)")
)

// Store provides strictly append-only persistence over SQLite + content-addressed blobs (N-04, D-18).
type Store struct {
	db      *sql.DB
	blobs   *BlobStore
	auditMu sync.Mutex
}

// Open initializes a local SQLite database and CAS blob store under dataDir (0700, outside git per N-07).
func Open(dataDir string) (*Store, error) {
	if err := osx.EnsureDataDir(dataDir); err != nil {
		return nil, err
	}
	blobs, err := NewBlobStore(filepath.Join(dataDir, "blobs"))
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "zoorompt.db")
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := applySQLiteMigrations(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, blobs: blobs}, nil
}

// OpenMemory opens an isolated in-memory SQLite database paired with a blob store at blobDir (for unit tests).
func OpenMemory(blobDir string) (*Store, error) {
	blobs, err := NewBlobStore(blobDir)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file::memory:?cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	// Keep a single connection for in-memory SQLite so schema and rows remain visible across goroutines.
	db.SetMaxOpenConns(1)
	if err := applySQLiteMigrations(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, blobs: blobs}, nil
}

func applySQLiteMigrations(db *sql.DB) error {
	entries, err := fs.Glob(migrations.SQLite, "sqlite/*.sql")
	if err != nil {
		return fmt.Errorf("glob sqlite migrations: %w", err)
	}
	sort.Strings(entries)
	for _, name := range entries {
		raw, err := migrations.SQLite.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read sqlite migration %s: %w", name, err)
		}
		if _, err := db.Exec(string(raw)); err != nil {
			return fmt.Errorf("exec sqlite migration %s: %w", name, err)
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

// Blobs exposes the content-addressed blob store.
func (s *Store) Blobs() *BlobStore { return s.blobs }

// DB returns the underlying sql.DB for low-level verification tests only.
func (s *Store) DB() *sql.DB { return s.db }

// AllTableNames returns all user table names defined in the active SQLite database.
func (s *Store) AllTableNames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// --- Projects ---

type Project struct {
	ID        string
	Name      string
	DataClass DataClass
	CreatedAt string
}

func (s *Store) CreateProject(ctx context.Context, name string, class DataClass) (Project, error) {
	if err := validateDataClass(class); err != nil {
		return Project{}, err
	}
	p := Project{
		ID:        NewULID(),
		Name:      name,
		DataClass: class,
		CreatedAt: NowRFC3339(),
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO project (id, name, data_class, created_at) VALUES (?, ?, ?, ?)`,
		p.ID, p.Name, string(p.DataClass), p.CreatedAt,
	)
	if err != nil {
		return Project{}, err
	}
	return p, nil
}

func (s *Store) GetProject(ctx context.Context, id string) (Project, error) {
	var p Project
	var cls string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, data_class, created_at FROM project WHERE id = ?`, id,
	).Scan(&p.ID, &p.Name, &cls, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	p.DataClass = DataClass(cls)
	return p, nil
}

// --- Prompt Versions, Lineage & D-10f Effective Data Class ---

type PromptVersion struct {
	ID           string
	Kind         string // file | skill | plugin
	ManifestBlob string
	CreatedAt    string
}

type VersionLineage struct {
	ID              string
	ProjectID       string
	VersionID       string
	ParentVersionID string
	Label           string
	OriginKind      string // import | edit | suggestion | fix | tutorial
	OriginID        string
	CreatedAt       string
}

// PutPromptVersion inserts a content-addressed prompt_version idempotently (same manifest hash -> same ID, F-01).
func (s *Store) PutPromptVersion(ctx context.Context, v PromptVersion) error {
	if v.CreatedAt == "" {
		v.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO prompt_version (id, kind, manifest_blob, created_at) VALUES (?, ?, ?, ?)`,
		v.ID, v.Kind, v.ManifestBlob, v.CreatedAt,
	)
	return err
}

// AddProjectPrompt associates a global content-addressed prompt_version with a project (D-10f).
func (s *Store) AddProjectPrompt(ctx context.Context, projectID, versionID string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO project_prompt (project_id, version_id, added_at) VALUES (?, ?, ?)`,
		projectID, versionID, NowRFC3339(),
	)
	return err
}

// AppendVersionLineage appends an immutable project-scoped lineage/label edge (D-18: supports reverts with zero UPDATEs).
func (s *Store) AppendVersionLineage(ctx context.Context, l VersionLineage) (VersionLineage, error) {
	if l.ID == "" {
		l.ID = NewULID()
	}
	if l.CreatedAt == "" {
		l.CreatedAt = NowRFC3339()
	}
	var parent any
	if l.ParentVersionID != "" {
		parent = l.ParentVersionID
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO version_lineage (id, project_id, version_id, parent_version_id, label, origin_kind, origin_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ProjectID, l.VersionID, parent, l.Label, l.OriginKind, l.OriginID, l.CreatedAt,
	)
	if err != nil {
		return VersionLineage{}, err
	}
	return l, nil
}

// AddVersionFloor records a minimum data class inherited from a suggestion's source claim/review (D-10f, F-23).
func (s *Store) AddVersionFloor(ctx context.Context, versionID, sourceKind, sourceID string, class DataClass) error {
	if err := validateDataClass(class); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO version_floor (version_id, source_kind, source_id, data_class, added_at)
		 VALUES (?, ?, ?, ?, ?)`,
		versionID, sourceKind, sourceID, string(class), NowRFC3339(),
	)
	return err
}

// EffectiveVersionClass dynamically computes max(project memberships, version_floor rows) per D-10f.
func (s *Store) EffectiveVersionClass(ctx context.Context, versionID string) (DataClass, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.data_class
		FROM project_prompt pp
		JOIN project p ON p.id = pp.project_id
		WHERE pp.version_id = ?
		UNION ALL
		SELECT vf.data_class
		FROM version_floor vf
		WHERE vf.version_id = ?`, versionID, versionID)
	if err != nil {
		return ClassLocalOnly, err
	}
	defer rows.Close()

	var classes []DataClass
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, DataClass(c))
	}
	if err := rows.Err(); err != nil {
		return ClassLocalOnly, err
	}
	if len(classes) == 0 {
		return ClassLocalOnly, ErrNotFound
	}
	return MaxClass(classes...), nil
}

// ClassElevationImpact reports other projects whose shared content would rise in effective class (D-10f confirmation gate).
type ClassElevationImpact struct {
	WouldElevate     bool
	CurrentClass     DataClass
	NewClass         DataClass
	AffectedProjects []Project
}

// CheckVersionClassElevation checks whether linking versionID into targetProjectID raises the effective class
// of existing projects that already hold versionID (D-10f).
func (s *Store) CheckVersionClassElevation(ctx context.Context, targetProjectID, versionID string) (ClassElevationImpact, error) {
	targetProj, err := s.GetProject(ctx, targetProjectID)
	if err != nil {
		return ClassElevationImpact{}, err
	}

	currentClass, err := s.EffectiveVersionClass(ctx, versionID)
	if errors.Is(err, ErrNotFound) {
		return ClassElevationImpact{
			WouldElevate: false,
			CurrentClass: targetProj.DataClass,
			NewClass:     targetProj.DataClass,
		}, nil
	}
	if err != nil {
		return ClassElevationImpact{}, err
	}

	newClass := MaxClass(currentClass, targetProj.DataClass)
	if newClass.Rank() <= currentClass.Rank() {
		return ClassElevationImpact{
			WouldElevate: false,
			CurrentClass: currentClass,
			NewClass:     currentClass,
		}, nil
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.data_class, p.created_at
		FROM project_prompt pp
		JOIN project p ON p.id = pp.project_id
		WHERE pp.version_id = ? AND p.id != ?`, versionID, targetProjectID)
	if err != nil {
		return ClassElevationImpact{}, err
	}
	defer rows.Close()

	var affected []Project
	for rows.Next() {
		var p Project
		var cls string
		if err := rows.Scan(&p.ID, &p.Name, &cls, &p.CreatedAt); err != nil {
			return ClassElevationImpact{}, err
		}
		p.DataClass = DataClass(cls)
		affected = append(affected, p)
	}
	return ClassElevationImpact{
		WouldElevate:     len(affected) > 0,
		CurrentClass:     currentClass,
		NewClass:         newClass,
		AffectedProjects: affected,
	}, rows.Err()
}

// --- Scenarios & Cases (D-10f & D-13) ---

type Scenario struct {
	ID             string
	Name           string
	TurnsBlob      string
	InputsManifest string
	MockToolsBlob  string
	CreatedAt      string
}

func (s *Store) PutScenario(ctx context.Context, sc Scenario, projectID string) error {
	if sc.CreatedAt == "" {
		sc.CreatedAt = NowRFC3339()
	}
	var mock any
	if sc.MockToolsBlob != "" {
		mock = sc.MockToolsBlob
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO scenario (id, name, turns_blob, inputs_manifest, mock_tools_blob, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		sc.ID, sc.Name, sc.TurnsBlob, sc.InputsManifest, mock, sc.CreatedAt,
	); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO project_scenario (project_id, scenario_id, added_at) VALUES (?, ?, ?)`,
		projectID, sc.ID, NowRFC3339(),
	)
	return err
}

type Case struct {
	ID             string
	Suite          string
	MessageBlob    string
	ScenarioID     string
	InputsManifest string
	GradersBlob    string
}

func (s *Store) PutCase(ctx context.Context, c Case, projectID string) error {
	var msg, sc any
	if c.MessageBlob != "" {
		msg = c.MessageBlob
	}
	if c.ScenarioID != "" {
		sc = c.ScenarioID
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO "case" (id, suite, message_blob, scenario_id, inputs_manifest, graders_blob)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		c.ID, c.Suite, msg, sc, c.InputsManifest, c.GradersBlob,
	); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO project_case (project_id, case_id, added_at) VALUES (?, ?, ?)`,
		projectID, c.ID, NowRFC3339(),
	)
	return err
}

// EffectiveCaseClass derives max(project_case memberships, wrapped scenario's projects) per D-10f & D-13.
func (s *Store) EffectiveCaseClass(ctx context.Context, caseID string) (DataClass, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.data_class
		FROM project_case pc
		JOIN project p ON p.id = pc.project_id
		WHERE pc.case_id = ?
		UNION ALL
		SELECT p.data_class
		FROM "case" c
		JOIN project_scenario ps ON ps.scenario_id = c.scenario_id
		JOIN project p ON p.id = ps.project_id
		WHERE c.id = ? AND c.scenario_id IS NOT NULL`, caseID, caseID)
	if err != nil {
		return ClassLocalOnly, err
	}
	defer rows.Close()

	var classes []DataClass
	for rows.Next() {
		var cls string
		if err := rows.Scan(&cls); err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, DataClass(cls))
	}
	if len(classes) == 0 {
		return ClassLocalOnly, ErrNotFound
	}
	return MaxClass(classes...), rows.Err()
}

// --- Experiments, Append-Only Events (LE-01), Atomic Run Commit (LE-03), Terminal Verdicts (LE-02) ---

type Change struct {
	ID        string
	AVersion  string
	BVersion  string
	CreatedAt string
}

func (s *Store) PutChange(ctx context.Context, ch Change) error {
	if ch.CreatedAt == "" {
		ch.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO change (id, a_version, b_version, created_at) VALUES (?, ?, ?, ?)`,
		ch.ID, ch.AVersion, ch.BVersion, ch.CreatedAt,
	)
	return err
}

type Environment struct {
	ID            string
	Runner        string
	RunnerVersion string
	Mode          string
	AuthMode      string
	Model         string
	Effort        string
	Tools         string
	SettingsHash  string
	AllowListHash string
	OS            string
}

func (s *Store) PutEnvironment(ctx context.Context, env Environment) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO environment
		 (id, runner, runner_version, mode, auth_mode, model, effort, tools, settings_hash, allow_list_hash, os)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		env.ID, env.Runner, env.RunnerVersion, env.Mode, env.AuthMode, env.Model,
		env.Effort, env.Tools, env.SettingsHash, env.AllowListHash, env.OS,
	)
	return err
}

type Experiment struct {
	ID            string
	ProjectID     string
	ChangeID      string
	EnvironmentID string
	CriteriaBlob  string
	RunsPerCase   int
	CostCap       float64
	CreatedAt     string
}

type ExperimentEvent struct {
	ID           string
	ExperimentID string
	Status       string   // draft | ready | running | paused_cost_cap | completed | cancelled
	CostCap      *float64 // nullable: raised cap on resume (LE-01)
	Reason       string
	At           string
}

type EffectiveExperimentState struct {
	Status           string
	EffectiveCostCap float64
}

func (s *Store) CreateExperiment(ctx context.Context, exp Experiment, caseIDs []string) (Experiment, error) {
	if exp.ID == "" {
		exp.ID = NewULID()
	}
	if exp.CreatedAt == "" {
		exp.CreatedAt = NowRFC3339()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Experiment{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO experiment (id, project_id, change_id, environment_id, criteria_blob, runs_per_case, cost_cap, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		exp.ID, exp.ProjectID, exp.ChangeID, exp.EnvironmentID, exp.CriteriaBlob, exp.RunsPerCase, exp.CostCap, exp.CreatedAt,
	); err != nil {
		return Experiment{}, err
	}
	for _, cid := range caseIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO experiment_case (experiment_id, case_id, is_target) VALUES (?, ?, 1)`,
			exp.ID, cid,
		); err != nil {
			return Experiment{}, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO experiment_event (id, experiment_id, status, cost_cap, reason, at) VALUES (?, ?, 'draft', NULL, 'created', ?)`,
		NewULID(), exp.ID, exp.CreatedAt,
	); err != nil {
		return Experiment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Experiment{}, err
	}
	return exp, nil
}

func (s *Store) AppendExperimentEvent(ctx context.Context, ev ExperimentEvent) (ExperimentEvent, error) {
	if ev.ID == "" {
		ev.ID = NewULID()
	}
	if ev.At == "" {
		ev.At = NowRFC3339()
	}
	var capVal any
	if ev.CostCap != nil {
		capVal = *ev.CostCap
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO experiment_event (id, experiment_id, status, cost_cap, reason, at) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.ExperimentID, ev.Status, capVal, ev.Reason, ev.At,
	)
	if err != nil {
		return ExperimentEvent{}, err
	}
	return ev, nil
}

// GetEffectiveExperimentState derives current lifecycle status and effective cost cap from append-only events (LE-01).
func (s *Store) GetEffectiveExperimentState(ctx context.Context, experimentID string) (EffectiveExperimentState, error) {
	var baseCap float64
	if err := s.db.QueryRowContext(ctx, `SELECT cost_cap FROM experiment WHERE id = ?`, experimentID).Scan(&baseCap); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return EffectiveExperimentState{}, ErrNotFound
		}
		return EffectiveExperimentState{}, err
	}

	var status string
	if err := s.db.QueryRowContext(ctx,
		`SELECT status FROM experiment_event WHERE experiment_id = ? ORDER BY id DESC LIMIT 1`, experimentID,
	).Scan(&status); err != nil {
		return EffectiveExperimentState{}, err
	}

	var overrideCap sql.NullFloat64
	_ = s.db.QueryRowContext(ctx,
		`SELECT cost_cap FROM experiment_event WHERE experiment_id = ? AND cost_cap IS NOT NULL ORDER BY id DESC LIMIT 1`,
		experimentID,
	).Scan(&overrideCap)

	effCap := baseCap
	if overrideCap.Valid {
		effCap = overrideCap.Float64
	}
	return EffectiveExperimentState{Status: status, EffectiveCostCap: effCap}, nil
}

// --- Atomic Run Commit (LE-03: terminal run + children in one SQL transaction, zero UPDATEs) ---

type Run struct {
	ID                   string
	RunKind              string // experiment | exploratory | tutorial
	ExperimentID         string
	ProjectID            string
	VersionID            string
	EnvironmentID        string
	CaseID               string
	ScenarioID           string
	Arm                  string
	Repeat               int
	Slot                 int
	Order                int
	Status               string // passed | failed | env_failed | cancelled
	EnvFailureReason     string
	ContextCaptureStatus string // full | partial | unknown
	SystemPromptHash     string
	ToolsHash            string
	AnsweredModels       string
	CostUSD              float64
	CostSource           string
	TokensIn             int
	TokensOut            int
	DurationMS           int64
	StartedAt            string
}

type RunArtifact struct {
	Kind string
	Path string
	Blob string
}

type RunContextTurn struct {
	TurnSeq          int
	SystemPromptHash string
	ToolsHash        string
	MessagesBlob     string
	SegmentsJSON     string
	TokensIn         int
	TokensCached     int
	TokensOut        int
	RecordedAt       string
}

type TraceStep struct {
	StepSeq    int
	TurnSeq    int
	Kind       string
	Title      string
	Summary    string
	DetailBlob string
	PromptRef  string
	DurationMS int64
	Tokens     int
	IsError    bool
}

type BehaviourEvent struct {
	Seq        int
	Kind       string
	Subject    string
	DetailHash string
	IsError    bool
}

type GraderResult struct {
	GraderID    string
	Result      string // pass | fail | error
	Reason      string
	JudgeModel  string
	JudgeEffort string
}

type RunBundle struct {
	Run             Run
	Artifacts       []RunArtifact
	ContextTurns    []RunContextTurn
	TraceSteps      []TraceStep
	BehaviourEvents []BehaviourEvent
	GraderResults   []GraderResult
}

// CommitRunAtomic persists a completed/cancelled run and all its child records in ONE atomic transaction (LE-03).
func (s *Store) CommitRunAtomic(ctx context.Context, b RunBundle) (string, error) {
	r := b.Run
	if r.ID == "" {
		r.ID = NewULID()
	}
	if r.StartedAt == "" {
		r.StartedAt = NowRFC3339()
	}
	if r.AnsweredModels == "" {
		r.AnsweredModels = "[]"
	}
	if r.CostSource == "" {
		r.CostSource = "reported"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO run (
			id, run_kind, experiment_id, project_id, version_id, environment_id,
			case_id, scenario_id, arm, repeat, slot, "order",
			status, env_failure_reason, context_capture_status,
			system_prompt_hash, tools_hash, answered_models,
			cost_usd, cost_source, tokens_in, tokens_out, duration_ms, started_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.RunKind, nullStr(r.ExperimentID), nullStr(r.ProjectID), nullStr(r.VersionID), nullStr(r.EnvironmentID),
		nullStr(r.CaseID), nullStr(r.ScenarioID), nullStr(r.Arm), r.Repeat, r.Slot, r.Order,
		r.Status, r.EnvFailureReason, r.ContextCaptureStatus,
		r.SystemPromptHash, r.ToolsHash, r.AnsweredModels,
		r.CostUSD, r.CostSource, r.TokensIn, r.TokensOut, r.DurationMS, r.StartedAt,
	); err != nil {
		return "", err
	}

	for _, a := range b.Artifacts {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO run_artifact (run_id, kind, path, blob) VALUES (?, ?, ?, ?)`,
			r.ID, a.Kind, a.Path, a.Blob,
		); err != nil {
			return "", err
		}
	}
	for _, ct := range b.ContextTurns {
		recAt := ct.RecordedAt
		if recAt == "" {
			recAt = NowRFC3339()
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO run_context_turn (run_id, turn_seq, system_prompt_hash, tools_hash, messages_blob, segments_json, tokens_in, tokens_cached, tokens_out, recorded_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, ct.TurnSeq, ct.SystemPromptHash, ct.ToolsHash, ct.MessagesBlob, ct.SegmentsJSON, ct.TokensIn, ct.TokensCached, ct.TokensOut, recAt,
		); err != nil {
			return "", err
		}
	}
	for _, ts := range b.TraceSteps {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO trace_step (run_id, step_seq, turn_seq, kind, title, summary, detail_blob, prompt_ref, duration_ms, tokens, is_error)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, ts.StepSeq, ts.TurnSeq, ts.Kind, ts.Title, ts.Summary, ts.DetailBlob, ts.PromptRef, ts.DurationMS, ts.Tokens, boolInt(ts.IsError),
		); err != nil {
			return "", err
		}
	}
	for _, be := range b.BehaviourEvents {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO behaviour_event (run_id, seq, kind, subject, detail_hash, is_error)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			r.ID, be.Seq, be.Kind, be.Subject, be.DetailHash, boolInt(be.IsError),
		); err != nil {
			return "", err
		}
	}
	for _, gr := range b.GraderResults {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO grader_result (run_id, grader_id, result, reason, judge_model, judge_effort)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			r.ID, gr.GraderID, gr.Result, gr.Reason, gr.JudgeModel, gr.JudgeEffort,
		); err != nil {
			return "", err
		}
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}
	return r.ID, nil
}

// --- Terminal Verdicts (LE-02) ---

type Verdict struct {
	ExperimentID string
	CaseID       string
	GraderID     string // "" (never NULL) for case-level verdict (D-07)
	KA           int
	NA           int
	KB           int
	NB           int
	EnvFailures  int
	Result       string
	FisherP      float64
}

// AppendVerdict persists a verdict row ONLY after the experiment has reached terminal state (completed|cancelled, LE-02).
func (s *Store) AppendVerdict(ctx context.Context, v Verdict) error {
	st, err := s.GetEffectiveExperimentState(ctx, v.ExperimentID)
	if err != nil {
		return err
	}
	if st.Status != "completed" && st.Status != "cancelled" {
		return fmt.Errorf("%w: current status is %q", ErrExperimentNotTerminal, st.Status)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO verdict (experiment_id, case_id, grader_id, k_a, n_a, k_b, n_b, env_failures, result, fisher_p)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ExperimentID, v.CaseID, v.GraderID, v.KA, v.NA, v.KB, v.NB, v.EnvFailures, v.Result, v.FisherP,
	)
	return err
}

// --- Machine-Local Audit Log (N-01, 02-design.md §13) ---

type AuditEntry struct {
	ID          string
	Seq         int64
	At          string
	Actor       string
	Action      string
	Target      string
	Destination string
	DataClass   string
	Outcome     string
}

// AppendAudit appends a monotonic machine-local audit row (excluded from cloud sync).
func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) (AuditEntry, error) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()

	var maxSeq sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(seq) FROM audit`).Scan(&maxSeq); err != nil {
		return AuditEntry{}, err
	}
	e.ID = NewULID()
	e.Seq = maxSeq.Int64 + 1
	if e.At == "" {
		e.At = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit (id, seq, at, actor, action, target, destination, data_class, outcome)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Seq, e.At, e.Actor, e.Action, e.Target, e.Destination, e.DataClass, e.Outcome,
	)
	if err != nil {
		return AuditEntry{}, err
	}
	return e, nil
}

// QueryAudit returns machine-local audit rows ordered by monotonic seq ascending.
func (s *Store) QueryAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, seq, at, actor, action, target, destination, data_class, outcome FROM audit ORDER BY seq ASC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.Seq, &e.At, &e.Actor, &e.Action, &e.Target, &e.Destination, &e.DataClass, &e.Outcome); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
