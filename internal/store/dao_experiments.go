package store

import (
	"context"
	"database/sql"
	"errors"
)

// ExperimentState is an alias for EffectiveExperimentState for ergonomic API/engine usage (LE-01).
type ExperimentState = EffectiveExperimentState

// ExperimentCase links a case to an experiment and marks whether it is a target vs regression case.
type ExperimentCase struct {
	ExperimentID string
	CaseID       string
	IsTarget     bool
}

// ExperimentSummary aggregates an experiment's immutable definition, latest append-only lifecycle state,
// derived D-10f data class, run counts/spend, and terminal verdicts.
type ExperimentSummary struct {
	Experiment     Experiment
	State          ExperimentState
	EffectiveClass DataClass
	CaseCount      int
	RunCount       int
	CompletedRuns  int
	EnvFailures    int
	SpentUSD       float64
	Verdicts       []Verdict
}

// CreateExperimentWithCases creates an experiment, attaches explicit target/regression cases, and appends
// the initial 'draft' experiment_event in a single append-only transaction.
func (s *Store) CreateExperimentWithCases(ctx context.Context, exp Experiment, cases []ExperimentCase) (Experiment, error) {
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

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO experiment (id, project_id, change_id, environment_id, criteria_blob, runs_per_case, cost_cap, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		exp.ID, exp.ProjectID, exp.ChangeID, exp.EnvironmentID, exp.CriteriaBlob, exp.RunsPerCase, exp.CostCap, exp.CreatedAt,
	); err != nil {
		return Experiment{}, err
	}
	for _, ec := range cases {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO experiment_case (experiment_id, case_id, is_target) VALUES (?, ?, ?)`,
			exp.ID, ec.CaseID, boolInt(ec.IsTarget),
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

// ListProjectExperiments returns summaries for all experiments in projectID ordered newest-first.
func (s *Store) ListProjectExperiments(ctx context.Context, projectID string) ([]ExperimentSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, change_id, environment_id, criteria_blob, runs_per_case, cost_cap, created_at
		FROM experiment
		WHERE project_id = ?
		ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	var exps []Experiment
	for rows.Next() {
		var e Experiment
		if err := rows.Scan(
			&e.ID, &e.ProjectID, &e.ChangeID, &e.EnvironmentID,
			&e.CriteriaBlob, &e.RunsPerCase, &e.CostCap, &e.CreatedAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		exps = append(exps, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]ExperimentSummary, 0, len(exps))
	for _, e := range exps {
		st, err := s.GetEffectiveExperimentState(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		cls, err := s.EffectiveExperimentClass(ctx, e.ID)
		if err != nil {
			return nil, err
		}

		var caseCount int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM experiment_case WHERE experiment_id = ?`, e.ID,
		).Scan(&caseCount); err != nil {
			return nil, err
		}

		var runCount, completedRuns, envFailures int
		var spentUSD float64
		if err := s.db.QueryRowContext(ctx, `
			SELECT COUNT(*),
			       COALESCE(SUM(CASE WHEN status IN ('passed', 'failed') THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN status = 'env_failed' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(cost_usd), 0)
			FROM run
			WHERE experiment_id = ? AND run_kind = 'experiment'`, e.ID,
		).Scan(&runCount, &completedRuns, &envFailures, &spentUSD); err != nil {
			return nil, err
		}

		verdicts, err := s.ListExperimentVerdicts(ctx, e.ID)
		if err != nil {
			return nil, err
		}

		out = append(out, ExperimentSummary{
			Experiment:     e,
			State:          st,
			EffectiveClass: cls,
			CaseCount:      caseCount,
			RunCount:       runCount,
			CompletedRuns:  completedRuns,
			EnvFailures:    envFailures,
			SpentUSD:       spentUSD,
			Verdicts:       verdicts,
		})
	}
	return out, nil
}

// GetExperiment fetches an experiment, its derived lifecycle state & effective cost cap (LE-01),
// and its associated experiment_case entries.
func (s *Store) GetExperiment(ctx context.Context, expID string) (Experiment, ExperimentState, []ExperimentCase, error) {
	var e Experiment
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, change_id, environment_id, criteria_blob, runs_per_case, cost_cap, created_at
		FROM experiment
		WHERE id = ?`, expID,
	).Scan(
		&e.ID, &e.ProjectID, &e.ChangeID, &e.EnvironmentID,
		&e.CriteriaBlob, &e.RunsPerCase, &e.CostCap, &e.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Experiment{}, ExperimentState{}, nil, ErrNotFound
	}
	if err != nil {
		return Experiment{}, ExperimentState{}, nil, err
	}

	st, err := s.GetEffectiveExperimentState(ctx, expID)
	if err != nil {
		return Experiment{}, ExperimentState{}, nil, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT experiment_id, case_id, is_target
		FROM experiment_case
		WHERE experiment_id = ?
		ORDER BY is_target DESC, case_id ASC`, expID)
	if err != nil {
		return Experiment{}, ExperimentState{}, nil, err
	}
	defer rows.Close()

	var cases []ExperimentCase
	for rows.Next() {
		var ec ExperimentCase
		var isTarget int
		if err := rows.Scan(&ec.ExperimentID, &ec.CaseID, &isTarget); err != nil {
			return Experiment{}, ExperimentState{}, nil, err
		}
		ec.IsTarget = isTarget != 0
		cases = append(cases, ec)
	}
	if err := rows.Err(); err != nil {
		return Experiment{}, ExperimentState{}, nil, err
	}
	return e, st, cases, nil
}

// ListExperimentEvents returns all append-only lifecycle events for expID ordered chronologically.
func (s *Store) ListExperimentEvents(ctx context.Context, expID string) ([]ExperimentEvent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, experiment_id, status, cost_cap, reason, at
		FROM experiment_event
		WHERE experiment_id = ?
		ORDER BY id ASC`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ExperimentEvent
	for rows.Next() {
		var ev ExperimentEvent
		var capVal sql.NullFloat64
		if err := rows.Scan(&ev.ID, &ev.ExperimentID, &ev.Status, &capVal, &ev.Reason, &ev.At); err != nil {
			return nil, err
		}
		if capVal.Valid {
			v := capVal.Float64
			ev.CostCap = &v
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// --- Runs, Context Ledger, Timelines, Artifacts, Behaviour Events & Grader Results ---

const runSelectCols = `
	id, run_kind, COALESCE(experiment_id, ''), COALESCE(project_id, ''),
	COALESCE(version_id, ''), COALESCE(environment_id, ''), COALESCE(case_id, ''), COALESCE(scenario_id, ''),
	COALESCE(arm, ''), repeat, slot, "order",
	status, env_failure_reason, context_capture_status,
	system_prompt_hash, tools_hash, answered_models,
	cost_usd, cost_source, tokens_in, tokens_out, duration_ms, started_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRun(sc rowScanner) (Run, error) {
	var r Run
	err := sc.Scan(
		&r.ID, &r.RunKind, &r.ExperimentID, &r.ProjectID,
		&r.VersionID, &r.EnvironmentID, &r.CaseID, &r.ScenarioID,
		&r.Arm, &r.Repeat, &r.Slot, &r.Order,
		&r.Status, &r.EnvFailureReason, &r.ContextCaptureStatus,
		&r.SystemPromptHash, &r.ToolsHash, &r.AnsweredModels,
		&r.CostUSD, &r.CostSource, &r.TokensIn, &r.TokensOut, &r.DurationMS, &r.StartedAt,
	)
	return r, err
}

// GetRun loads a committed run together with all child artifacts, context turns, trace steps,
// behaviour events, and grader results.
func (s *Store) GetRun(ctx context.Context, runID string) (RunBundle, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, `SELECT `+runSelectCols+` FROM run WHERE id = ?`, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return RunBundle{}, ErrNotFound
	}
	if err != nil {
		return RunBundle{}, err
	}

	artifacts, err := s.GetRunArtifacts(ctx, runID)
	if err != nil {
		return RunBundle{}, err
	}
	turns, err := s.GetRunContextTurns(ctx, runID)
	if err != nil {
		return RunBundle{}, err
	}
	steps, err := s.GetRunTraceSteps(ctx, runID)
	if err != nil {
		return RunBundle{}, err
	}
	behaviours, err := s.GetRunBehaviourEvents(ctx, runID)
	if err != nil {
		return RunBundle{}, err
	}
	graders, err := s.GetRunGraderResults(ctx, runID)
	if err != nil {
		return RunBundle{}, err
	}

	return RunBundle{
		Run:             r,
		Artifacts:       artifacts,
		ContextTurns:    turns,
		TraceSteps:      steps,
		BehaviourEvents: behaviours,
		GraderResults:   graders,
	}, nil
}

// ListExperimentRuns returns all formal experiment runs (run_kind='experiment') ordered by execution order.
func (s *Store) ListExperimentRuns(ctx context.Context, expID string) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+runSelectCols+` FROM run WHERE experiment_id = ? AND run_kind = 'experiment' ORDER BY "order" ASC, id ASC`,
		expID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListProjectExploratoryRuns returns recent playground/exploratory runs (run_kind='exploratory', D-13)
// for projectID ordered newest-first.
func (s *Store) ListProjectExploratoryRuns(ctx context.Context, projectID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+runSelectCols+` FROM run WHERE run_kind = 'exploratory' AND project_id = ? ORDER BY id DESC LIMIT ?`,
		projectID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRunContextTurns returns the ordered per-turn context ledger for runID (F-47).
func (s *Store) GetRunContextTurns(ctx context.Context, runID string) ([]RunContextTurn, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT turn_seq, system_prompt_hash, tools_hash, messages_blob, segments_json,
		       tokens_in, tokens_cached, tokens_out, recorded_at
		FROM run_context_turn
		WHERE run_id = ?
		ORDER BY turn_seq ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RunContextTurn
	for rows.Next() {
		var ct RunContextTurn
		if err := rows.Scan(
			&ct.TurnSeq, &ct.SystemPromptHash, &ct.ToolsHash, &ct.MessagesBlob, &ct.SegmentsJSON,
			&ct.TokensIn, &ct.TokensCached, &ct.TokensOut, &ct.RecordedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, ct)
	}
	return out, rows.Err()
}

// GetRunTraceSteps returns the ordered 6-kind visual timeline steps for runID (F-40).
func (s *Store) GetRunTraceSteps(ctx context.Context, runID string) ([]TraceStep, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT step_seq, turn_seq, kind, title, summary, detail_blob, prompt_ref, duration_ms, tokens, is_error
		FROM trace_step
		WHERE run_id = ?
		ORDER BY step_seq ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TraceStep
	for rows.Next() {
		var ts TraceStep
		var isErr int
		if err := rows.Scan(
			&ts.StepSeq, &ts.TurnSeq, &ts.Kind, &ts.Title, &ts.Summary,
			&ts.DetailBlob, &ts.PromptRef, &ts.DurationMS, &ts.Tokens, &isErr,
		); err != nil {
			return nil, err
		}
		ts.IsError = isErr != 0
		out = append(out, ts)
	}
	return out, rows.Err()
}

// GetRunArtifacts returns all stored run_artifact records for runID.
func (s *Store) GetRunArtifacts(ctx context.Context, runID string) ([]RunArtifact, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT kind, path, blob
		FROM run_artifact
		WHERE run_id = ?
		ORDER BY kind ASC, path ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RunArtifact
	for rows.Next() {
		var a RunArtifact
		if err := rows.Scan(&a.Kind, &a.Path, &a.Blob); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetRunBehaviourEvents returns all ordered behaviour_event records for runID (F-12).
func (s *Store) GetRunBehaviourEvents(ctx context.Context, runID string) ([]BehaviourEvent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT seq, kind, subject, detail_hash, is_error
		FROM behaviour_event
		WHERE run_id = ?
		ORDER BY seq ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BehaviourEvent
	for rows.Next() {
		var be BehaviourEvent
		var isErr int
		if err := rows.Scan(&be.Seq, &be.Kind, &be.Subject, &be.DetailHash, &isErr); err != nil {
			return nil, err
		}
		be.IsError = isErr != 0
		out = append(out, be)
	}
	return out, rows.Err()
}

// GetRunGraderResults returns all grader_result records for runID.
func (s *Store) GetRunGraderResults(ctx context.Context, runID string) ([]GraderResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT grader_id, result, reason, judge_model, judge_effort
		FROM grader_result
		WHERE run_id = ?
		ORDER BY grader_id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GraderResult
	for rows.Next() {
		var gr GraderResult
		if err := rows.Scan(&gr.GraderID, &gr.Result, &gr.Reason, &gr.JudgeModel, &gr.JudgeEffort); err != nil {
			return nil, err
		}
		out = append(out, gr)
	}
	return out, rows.Err()
}

// --- Verdicts & Blind Pairwise Votes ---

// ListExperimentVerdicts returns all terminal verdicts persisted for expID (LE-02).
func (s *Store) ListExperimentVerdicts(ctx context.Context, expID string) ([]Verdict, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT experiment_id, case_id, grader_id, k_a, n_a, k_b, n_b, env_failures, result, fisher_p
		FROM verdict
		WHERE experiment_id = ?
		ORDER BY case_id ASC, grader_id ASC`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Verdict
	for rows.Next() {
		var v Verdict
		if err := rows.Scan(
			&v.ExperimentID, &v.CaseID, &v.GraderID,
			&v.KA, &v.NA, &v.KB, &v.NB, &v.EnvFailures, &v.Result, &v.FisherP,
		); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Vote represents an immutable server-unmasked blind pairwise vote (F-13).
type Vote struct {
	ID           string
	ExperimentID string
	CaseID       string
	Pair         string
	ShownFirst   string // A | B
	Choice       string // A | B | tie
	Voter        string
	At           string
}

// AppendVote appends an immutable blind vote row.
func (s *Store) AppendVote(ctx context.Context, v Vote) (Vote, error) {
	if v.ID == "" {
		v.ID = NewULID()
	}
	if v.Voter == "" {
		v.Voter = "author"
	}
	if v.At == "" {
		v.At = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO vote (id, experiment_id, case_id, pair, shown_first, choice, voter, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.ExperimentID, v.CaseID, v.Pair, v.ShownFirst, v.Choice, v.Voter, v.At,
	)
	if err != nil {
		return Vote{}, err
	}
	return v, nil
}

// ListExperimentVotes returns all blind votes recorded for expID in chronological ULID order.
func (s *Store) ListExperimentVotes(ctx context.Context, expID string) ([]Vote, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, experiment_id, case_id, pair, shown_first, choice, voter, at
		FROM vote
		WHERE experiment_id = ?
		ORDER BY id ASC`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Vote
	for rows.Next() {
		var v Vote
		if err := rows.Scan(
			&v.ID, &v.ExperimentID, &v.CaseID, &v.Pair,
			&v.ShownFirst, &v.Choice, &v.Voter, &v.At,
		); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
