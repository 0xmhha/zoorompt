package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// --- Projects, Versions, Lineage & Floors ---

// ListProjects returns all projects ordered chronologically by ULID ascending.
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, data_class, created_at FROM project ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Project
	for rows.Next() {
		var p Project
		var cls string
		if err := rows.Scan(&p.ID, &p.Name, &cls, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.DataClass = DataClass(cls)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListAllProjectClasses returns the strictest DataClass across all projects for the D-10b backup gate.
// When no projects exist yet, returns ClassShareable. Any unrecognized class fails closed to ClassLocalOnly.
func (s *Store) ListAllProjectClasses(ctx context.Context) (DataClass, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT data_class FROM project`)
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
	if err := rows.Err(); err != nil {
		return ClassLocalOnly, err
	}
	if len(classes) == 0 {
		return ClassShareable, nil
	}
	return MaxClass(classes...), nil
}

// ListAllTableCounts returns exact row counts for every user table in SQLite (used by internal/backup restore verification).
func (s *Store) ListAllTableCounts(ctx context.Context) (map[string]int64, error) {
	tables, err := s.AllTableNames(ctx)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(tables))
	for _, tbl := range tables {
		if !isSafeSQLIdent(tbl) {
			return nil, fmt.Errorf("unsafe table identifier %q", tbl)
		}
		var n int64
		if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM "%s"`, tbl)).Scan(&n); err != nil {
			return nil, fmt.Errorf("count table %s: %w", tbl, err)
		}
		counts[tbl] = n
	}
	return counts, nil
}

func isSafeSQLIdent(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

// VersionFloor represents an append-only minimum data_class floor on a prompt_version (D-10f, F-23).
type VersionFloor struct {
	VersionID  string
	SourceKind string // claim | review | suggestion | analysis
	SourceID   string
	DataClass  DataClass
	AddedAt    string
}

// VersionWithLineage pairs a project's prompt_version with its dynamically derived D-10f class,
// project-scoped lineage history, and version_floor records.
type VersionWithLineage struct {
	Version        PromptVersion
	EffectiveClass DataClass
	LatestLineage  *VersionLineage
	Lineage        []VersionLineage
	Floors         []VersionFloor
}

// GetPromptVersion fetches an immutable prompt_version by its content-hash ID.
func (s *Store) GetPromptVersion(ctx context.Context, versionID string) (PromptVersion, error) {
	var v PromptVersion
	err := s.db.QueryRowContext(ctx,
		`SELECT id, kind, manifest_blob, created_at FROM prompt_version WHERE id = ?`,
		versionID,
	).Scan(&v.ID, &v.Kind, &v.ManifestBlob, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PromptVersion{}, ErrNotFound
	}
	if err != nil {
		return PromptVersion{}, err
	}
	return v, nil
}

// GetVersionLineage returns all append-only version_lineage edges for projectID ordered by ULID ascending.
func (s *Store) GetVersionLineage(ctx context.Context, projectID string) ([]VersionLineage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, version_id, COALESCE(parent_version_id, ''), label, origin_kind, origin_id, created_at
		FROM version_lineage
		WHERE project_id = ?
		ORDER BY id ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []VersionLineage
	for rows.Next() {
		var l VersionLineage
		if err := rows.Scan(
			&l.ID, &l.ProjectID, &l.VersionID, &l.ParentVersionID,
			&l.Label, &l.OriginKind, &l.OriginID, &l.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetVersionFloors returns all version_floor rows attached to versionID.
func (s *Store) GetVersionFloors(ctx context.Context, versionID string) ([]VersionFloor, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT version_id, source_kind, source_id, data_class, added_at
		FROM version_floor
		WHERE version_id = ?
		ORDER BY added_at ASC, source_kind ASC, source_id ASC`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []VersionFloor
	for rows.Next() {
		var vf VersionFloor
		var cls string
		if err := rows.Scan(&vf.VersionID, &vf.SourceKind, &vf.SourceID, &cls, &vf.AddedAt); err != nil {
			return nil, err
		}
		vf.DataClass = DataClass(cls)
		out = append(out, vf)
	}
	return out, rows.Err()
}

// ListProjectVersions lists all prompt versions linked to projectID along with derived D-10f classes,
// project-scoped lineage history, and version floors.
func (s *Store) ListProjectVersions(ctx context.Context, projectID string) ([]VersionWithLineage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT pv.id, pv.kind, pv.manifest_blob, pv.created_at
		FROM project_prompt pp
		JOIN prompt_version pv ON pv.id = pp.version_id
		WHERE pp.project_id = ?
		ORDER BY pp.added_at ASC, pv.id ASC`, projectID)
	if err != nil {
		return nil, err
	}
	var versions []PromptVersion
	for rows.Next() {
		var v PromptVersion
		if err := rows.Scan(&v.ID, &v.Kind, &v.ManifestBlob, &v.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	allLineage, err := s.GetVersionLineage(ctx, projectID)
	if err != nil {
		return nil, err
	}
	lineageByVersion := make(map[string][]VersionLineage, len(versions))
	for _, l := range allLineage {
		lineageByVersion[l.VersionID] = append(lineageByVersion[l.VersionID], l)
	}

	out := make([]VersionWithLineage, 0, len(versions))
	for _, v := range versions {
		cls, err := s.EffectiveVersionClass(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		floors, err := s.GetVersionFloors(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		lin := lineageByVersion[v.ID]
		var latest *VersionLineage
		if len(lin) > 0 {
			cp := lin[len(lin)-1]
			latest = &cp
		}
		out = append(out, VersionWithLineage{
			Version:        v,
			EffectiveClass: cls,
			LatestLineage:  latest,
			Lineage:        lin,
			Floors:         floors,
		})
	}
	return out, nil
}

// --- Changes, Change Units & Sentence History Search (F-02, F-24) ---

// ChangeUnit represents a single deterministic diff unit between two prompt versions (F-02).
type ChangeUnit struct {
	ChangeID  string
	Seq       int
	Kind      string // add | remove | modify | reorder | format
	Scope     string // word | sentence | structure
	File      string
	ARange    string
	BRange    string
	ATextHash string
	BTextHash string
}

// Sentence indexes a normalized sentence blob for F-24 cross-experiment history search.
type Sentence struct {
	TextHash string
	TextBlob string
	Lang     string
}

// SaveChangeWithUnits atomically and idempotently persists a change, its sentences, and all change_units
// in a single SQL transaction using strictly append-only INSERT OR IGNORE statements (F-02, D-18).
func (s *Store) SaveChangeWithUnits(ctx context.Context, ch Change, units []ChangeUnit, sentences []Sentence) error {
	if ch.ID == "" {
		ch.ID = HashBytes([]byte(ch.AVersion + ch.BVersion))
	}
	if ch.CreatedAt == "" {
		ch.CreatedAt = NowRFC3339()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO change (id, a_version, b_version, created_at) VALUES (?, ?, ?, ?)`,
		ch.ID, ch.AVersion, ch.BVersion, ch.CreatedAt,
	); err != nil {
		return err
	}
	for _, sent := range sentences {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO sentence (text_hash, text_blob, lang) VALUES (?, ?, ?)`,
			sent.TextHash, sent.TextBlob, sent.Lang,
		); err != nil {
			return err
		}
	}
	for _, u := range units {
		cid := u.ChangeID
		if cid == "" {
			cid = ch.ID
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO change_unit
				(change_id, seq, kind, scope, file, a_range, b_range, a_text_hash, b_text_hash)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			cid, u.Seq, u.Kind, u.Scope, u.File, u.ARange, u.BRange, u.ATextHash, u.BTextHash,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetChange fetches a change and its ordered change_units by (aVersion, bVersion).
func (s *Store) GetChange(ctx context.Context, aVersion, bVersion string) (Change, []ChangeUnit, error) {
	var ch Change
	err := s.db.QueryRowContext(ctx,
		`SELECT id, a_version, b_version, created_at FROM change WHERE a_version = ? AND b_version = ? ORDER BY created_at ASC LIMIT 1`,
		aVersion, bVersion,
	).Scan(&ch.ID, &ch.AVersion, &ch.BVersion, &ch.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Change{}, nil, ErrNotFound
	}
	if err != nil {
		return Change{}, nil, err
	}
	units, err := s.listChangeUnits(ctx, ch.ID)
	if err != nil {
		return Change{}, nil, err
	}
	return ch, units, nil
}

// GetChangeByID fetches a change and its ordered change_units by change ID.
func (s *Store) GetChangeByID(ctx context.Context, changeID string) (Change, []ChangeUnit, error) {
	var ch Change
	err := s.db.QueryRowContext(ctx,
		`SELECT id, a_version, b_version, created_at FROM change WHERE id = ?`,
		changeID,
	).Scan(&ch.ID, &ch.AVersion, &ch.BVersion, &ch.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Change{}, nil, ErrNotFound
	}
	if err != nil {
		return Change{}, nil, err
	}
	units, err := s.listChangeUnits(ctx, ch.ID)
	if err != nil {
		return Change{}, nil, err
	}
	return ch, units, nil
}

func (s *Store) listChangeUnits(ctx context.Context, changeID string) ([]ChangeUnit, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT change_id, seq, kind, scope, file, a_range, b_range, a_text_hash, b_text_hash
		FROM change_unit
		WHERE change_id = ?
		ORDER BY seq ASC`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var units []ChangeUnit
	for rows.Next() {
		var u ChangeUnit
		if err := rows.Scan(
			&u.ChangeID, &u.Seq, &u.Kind, &u.Scope, &u.File,
			&u.ARange, &u.BRange, &u.ATextHash, &u.BTextHash,
		); err != nil {
			return nil, err
		}
		units = append(units, u)
	}
	return units, rows.Err()
}

// SearchHistoryFilter configures F-24 sentence/word/change-unit history search across experiments.
type SearchHistoryFilter struct {
	Query            string // case-insensitive substring match against sentence blobs (or file/hash)
	TextHash         string // optional exact sentence text_hash match on a_text_hash or b_text_hash
	ProjectID        string // optional project scope filter
	Kind             string // optional change_unit.kind filter (add|remove|modify|reorder|format)
	Scope            string // optional change_unit.scope filter (word|sentence|structure)
	Model            string // optional model filter (environment.model or run.answered_models)
	IncludeTutorials bool   // default false: excludes tutorial-origin versions and tutorial runs (D-15)
	Limit            int    // max results (default 100)
}

// HistoryHit summarizes one matching change_unit in an experiment (or tutorial run when IncludeTutorials=true).
type HistoryHit struct {
	ChangeID       string
	Seq            int
	Kind           string
	Scope          string
	File           string
	ARange         string
	BRange         string
	ATextHash      string
	BTextHash      string
	AText          string
	BText          string
	Lang           string
	AVersion       string
	BVersion       string
	ExperimentID   string
	ProjectID      string
	Model          string
	AnsweredModels []string
	VerdictResult  string
	FisherP        float64
	HasVerdict     bool
	RunCount       int
	IsTutorial     bool
	CreatedAt      string
}

type sentenceInfo struct {
	text string
	lang string
}

// SearchSentenceHistory searches change_units joined with sentence blobs, changes, experiments,
// environments, runs, and verdicts, respecting IncludeTutorials (F-24, D-15).
func (s *Store) SearchSentenceHistory(ctx context.Context, filter SearchHistoryFilter) ([]HistoryHit, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}

	sentMap, err := s.loadSentenceMap(ctx)
	if err != nil {
		return nil, err
	}

	qTrim := strings.TrimSpace(filter.Query)
	qLower := strings.ToLower(qTrim)
	modelLower := strings.ToLower(strings.TrimSpace(filter.Model))

	// 1. Query experiment-backed change units.
	var where []string
	var args []any
	if filter.TextHash != "" {
		where = append(where, `(cu.a_text_hash = ? OR cu.b_text_hash = ?)`)
		args = append(args, filter.TextHash, filter.TextHash)
	}
	if filter.ProjectID != "" {
		where = append(where, `e.project_id = ?`)
		args = append(args, filter.ProjectID)
	}
	if filter.Kind != "" {
		where = append(where, `cu.kind = ?`)
		args = append(args, filter.Kind)
	}
	if filter.Scope != "" {
		where = append(where, `cu.scope = ?`)
		args = append(args, filter.Scope)
	}

	sqlStr := `
		SELECT cu.change_id, cu.seq, cu.kind, cu.scope, cu.file,
		       cu.a_range, cu.b_range, cu.a_text_hash, cu.b_text_hash,
		       c.a_version, c.b_version,
		       e.id, e.project_id, e.created_at,
		       env.model
		FROM change_unit cu
		JOIN change c ON c.id = cu.change_id
		JOIN experiment e ON e.change_id = c.id
		JOIN environment env ON env.id = e.environment_id`
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY e.id DESC, cu.change_id ASC, cu.seq ASC"

	type expCandidate struct {
		unit       ChangeUnit
		aVersion   string
		bVersion   string
		expID      string
		projectID  string
		createdAt  string
		envModel   string
	}
	rows, err := s.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	var cands []expCandidate
	for rows.Next() {
		var cand expCandidate
		if err := rows.Scan(
			&cand.unit.ChangeID, &cand.unit.Seq, &cand.unit.Kind, &cand.unit.Scope, &cand.unit.File,
			&cand.unit.ARange, &cand.unit.BRange, &cand.unit.ATextHash, &cand.unit.BTextHash,
			&cand.aVersion, &cand.bVersion,
			&cand.expID, &cand.projectID, &cand.createdAt,
			&cand.envModel,
		); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, cand)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Cache per-experiment run & verdict summaries so multi-unit changes avoid redundant queries.
	metaCache := make(map[string]experimentHistoryMeta)

	var hits []HistoryHit
	for _, cand := range cands {
		aInfo := sentMap[cand.unit.ATextHash]
		bInfo := sentMap[cand.unit.BTextHash]
		if qLower != "" && !matchesHistoryQuery(qTrim, qLower, aInfo.text, bInfo.text, cand.unit) {
			continue
		}

		meta, ok := metaCache[cand.expID]
		if !ok {
			m, err := s.loadExperimentHistoryMeta(ctx, cand.expID, cand.projectID, cand.aVersion, cand.bVersion)
			if err != nil {
				return nil, err
			}
			meta = m
			metaCache[cand.expID] = meta
		}

		if meta.isTutorial && !filter.IncludeTutorials {
			continue
		}
		if modelLower != "" && !matchesModelFilter(modelLower, cand.envModel, meta.answeredModels) {
			continue
		}

		lang := bInfo.lang
		if lang == "" {
			lang = aInfo.lang
		}
		hits = append(hits, HistoryHit{
			ChangeID:       cand.unit.ChangeID,
			Seq:            cand.unit.Seq,
			Kind:           cand.unit.Kind,
			Scope:          cand.unit.Scope,
			File:           cand.unit.File,
			ARange:         cand.unit.ARange,
			BRange:         cand.unit.BRange,
			ATextHash:      cand.unit.ATextHash,
			BTextHash:      cand.unit.BTextHash,
			AText:          aInfo.text,
			BText:          bInfo.text,
			Lang:           lang,
			AVersion:       cand.aVersion,
			BVersion:       cand.bVersion,
			ExperimentID:   cand.expID,
			ProjectID:      cand.projectID,
			Model:          cand.envModel,
			AnsweredModels: meta.answeredModels,
			VerdictResult:  meta.verdictResult,
			FisherP:        meta.fisherP,
			HasVerdict:     meta.hasVerdict,
			RunCount:       meta.runCount,
			IsTutorial:     meta.isTutorial,
			CreatedAt:      cand.createdAt,
		})
	}

	// 2. When IncludeTutorials is true, also include standalone tutorial runs linked to a change's b_version.
	if filter.IncludeTutorials {
		tutHits, err := s.searchTutorialRunHistory(ctx, filter, qTrim, qLower, modelLower, sentMap)
		if err != nil {
			return nil, err
		}
		hits = append(hits, tutHits...)
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].CreatedAt != hits[j].CreatedAt {
			return hits[i].CreatedAt > hits[j].CreatedAt
		}
		if hits[i].ExperimentID != hits[j].ExperimentID {
			return hits[i].ExperimentID > hits[j].ExperimentID
		}
		if hits[i].ChangeID != hits[j].ChangeID {
			return hits[i].ChangeID < hits[j].ChangeID
		}
		return hits[i].Seq < hits[j].Seq
	})

	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func (s *Store) loadSentenceMap(ctx context.Context) (map[string]sentenceInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT text_hash, text_blob, lang FROM sentence`)
	if err != nil {
		return nil, err
	}
	type rawSent struct {
		hash string
		blob string
		lang string
	}
	var list []rawSent
	for rows.Next() {
		var r rawSent
		if err := rows.Scan(&r.hash, &r.blob, &r.lang); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make(map[string]sentenceInfo, len(list))
	for _, r := range list {
		var txt string
		if s.blobs != nil && r.blob != "" {
			if data, err := s.blobs.Get(r.blob); err == nil {
				txt = string(data)
			}
		}
		out[r.hash] = sentenceInfo{text: txt, lang: r.lang}
	}
	return out, nil
}

func matchesHistoryQuery(qTrim, qLower, aText, bText string, u ChangeUnit) bool {
	if strings.Contains(strings.ToLower(aText), qLower) || strings.Contains(strings.ToLower(bText), qLower) {
		return true
	}
	if strings.Contains(strings.ToLower(u.File), qLower) {
		return true
	}
	return u.ATextHash == qTrim || u.BTextHash == qTrim
}

func matchesModelFilter(modelLower, envModel string, answered []string) bool {
	if strings.Contains(strings.ToLower(envModel), modelLower) {
		return true
	}
	for _, am := range answered {
		if strings.Contains(strings.ToLower(am), modelLower) {
			return true
		}
	}
	return false
}

type experimentHistoryMeta struct {
	runCount       int
	answeredModels []string
	hasVerdict     bool
	verdictResult  string
	fisherP        float64
	isTutorial     bool
}

func (s *Store) loadExperimentHistoryMeta(ctx context.Context, expID, projectID, aVersion, bVersion string) (experimentHistoryMeta, error) {
	var m experimentHistoryMeta

	// Check if either version originated from a tutorial or is referenced in tutorial_progress.
	var tutCount int
	if err := s.db.QueryRowContext(ctx, `
		SELECT (
			SELECT COUNT(*) FROM version_lineage
			WHERE project_id = ? AND version_id IN (?, ?) AND origin_kind = 'tutorial'
		) + (
			SELECT COUNT(*) FROM tutorial_progress
			WHERE version_id IN (?, ?)
		)`, projectID, aVersion, bVersion, aVersion, bVersion,
	).Scan(&tutCount); err != nil {
		return m, err
	}
	m.isTutorial = tutCount > 0

	// Aggregate experiment runs & answered_models.
	runRows, err := s.db.QueryContext(ctx,
		`SELECT answered_models FROM run WHERE experiment_id = ? AND run_kind = 'experiment'`,
		expID,
	)
	if err != nil {
		return m, err
	}
	modelSet := make(map[string]struct{})
	for runRows.Next() {
		m.runCount++
		var rawModels string
		if err := runRows.Scan(&rawModels); err != nil {
			runRows.Close()
			return m, err
		}
		for _, am := range parseJSONStringSlice(rawModels) {
			modelSet[am] = struct{}{}
		}
	}
	if err := runRows.Err(); err != nil {
		runRows.Close()
		return m, err
	}
	runRows.Close()

	if len(modelSet) > 0 {
		m.answeredModels = make([]string, 0, len(modelSet))
		for am := range modelSet {
			m.answeredModels = append(m.answeredModels, am)
		}
		sort.Strings(m.answeredModels)
	}

	// Aggregate verdicts (preferring case-level grader_id == '').
	verdicts, err := s.ListExperimentVerdicts(ctx, expID)
	if err != nil {
		return m, err
	}
	var chosen []Verdict
	for _, v := range verdicts {
		if v.GraderID == "" {
			chosen = append(chosen, v)
		}
	}
	if len(chosen) == 0 {
		chosen = verdicts
	}
	if len(chosen) > 0 {
		m.hasVerdict = true
		m.fisherP = chosen[0].FisherP
		seenRes := make(map[string]bool)
		var resList []string
		for _, v := range chosen {
			if v.FisherP < m.fisherP {
				m.fisherP = v.FisherP
			}
			if v.Result != "" && !seenRes[v.Result] {
				seenRes[v.Result] = true
				resList = append(resList, v.Result)
			}
		}
		m.verdictResult = strings.Join(resList, ", ")
	}
	return m, nil
}

func (s *Store) searchTutorialRunHistory(
	ctx context.Context,
	filter SearchHistoryFilter,
	qTrim, qLower, modelLower string,
	sentMap map[string]sentenceInfo,
) ([]HistoryHit, error) {
	var where []string
	var args []any
	where = append(where, `r.run_kind = 'tutorial'`)
	if filter.TextHash != "" {
		where = append(where, `(cu.a_text_hash = ? OR cu.b_text_hash = ?)`)
		args = append(args, filter.TextHash, filter.TextHash)
	}
	if filter.ProjectID != "" {
		where = append(where, `r.project_id = ?`)
		args = append(args, filter.ProjectID)
	}
	if filter.Kind != "" {
		where = append(where, `cu.kind = ?`)
		args = append(args, filter.Kind)
	}
	if filter.Scope != "" {
		where = append(where, `cu.scope = ?`)
		args = append(args, filter.Scope)
	}

	sqlStr := `
		SELECT cu.change_id, cu.seq, cu.kind, cu.scope, cu.file,
		       cu.a_range, cu.b_range, cu.a_text_hash, cu.b_text_hash,
		       c.a_version, c.b_version,
		       COALESCE(r.project_id, ''), r.started_at, r.answered_models, r.status,
		       env.model
		FROM change_unit cu
		JOIN change c ON c.id = cu.change_id
		JOIN run r ON r.version_id = c.b_version
		JOIN environment env ON env.id = r.environment_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY r.id DESC, cu.change_id ASC, cu.seq ASC`

	rows, err := s.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []HistoryHit
	for rows.Next() {
		var u ChangeUnit
		var aVer, bVer, projID, startedAt, rawAnswered, runStatus, envModel string
		if err := rows.Scan(
			&u.ChangeID, &u.Seq, &u.Kind, &u.Scope, &u.File,
			&u.ARange, &u.BRange, &u.ATextHash, &u.BTextHash,
			&aVer, &bVer,
			&projID, &startedAt, &rawAnswered, &runStatus,
			&envModel,
		); err != nil {
			return nil, err
		}
		aInfo := sentMap[u.ATextHash]
		bInfo := sentMap[u.BTextHash]
		if qLower != "" && !matchesHistoryQuery(qTrim, qLower, aInfo.text, bInfo.text, u) {
			continue
		}
		answered := parseJSONStringSlice(rawAnswered)
		if modelLower != "" && !matchesModelFilter(modelLower, envModel, answered) {
			continue
		}
		lang := bInfo.lang
		if lang == "" {
			lang = aInfo.lang
		}
		out = append(out, HistoryHit{
			ChangeID:       u.ChangeID,
			Seq:            u.Seq,
			Kind:           u.Kind,
			Scope:          u.Scope,
			File:           u.File,
			ARange:         u.ARange,
			BRange:         u.BRange,
			ATextHash:      u.ATextHash,
			BTextHash:      u.BTextHash,
			AText:          aInfo.text,
			BText:          bInfo.text,
			Lang:           lang,
			AVersion:       aVer,
			BVersion:       bVer,
			ProjectID:      projID,
			Model:          envModel,
			AnsweredModels: answered,
			VerdictResult:  runStatus,
			HasVerdict:     false,
			RunCount:       1,
			IsTutorial:     true,
			CreatedAt:      startedAt,
		})
	}
	return out, rows.Err()
}

func parseJSONStringSlice(raw string) []string {
	if raw == "" || raw == "[]" {
		return nil
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	return items
}

// --- Cases, Scenarios & Environments ---

// AddProjectCase links an existing global content-addressed case into projectID (D-10f).
func (s *Store) AddProjectCase(ctx context.Context, projectID, caseID string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO project_case (project_id, case_id, added_at) VALUES (?, ?, ?)`,
		projectID, caseID, NowRFC3339(),
	)
	return err
}

// AddProjectScenario links an existing global content-addressed scenario into projectID (D-10f).
func (s *Store) AddProjectScenario(ctx context.Context, projectID, scenarioID string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO project_scenario (project_id, scenario_id, added_at) VALUES (?, ?, ?)`,
		projectID, scenarioID, NowRFC3339(),
	)
	return err
}

// ListProjectCases lists all cases belonging to projectID.
func (s *Store) ListProjectCases(ctx context.Context, projectID string) ([]Case, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.suite, COALESCE(c.message_blob, ''), COALESCE(c.scenario_id, ''), c.inputs_manifest, c.graders_blob
		FROM project_case pc
		JOIN "case" c ON c.id = pc.case_id
		WHERE pc.project_id = ?
		ORDER BY pc.added_at ASC, c.id ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Case
	for rows.Next() {
		var c Case
		if err := rows.Scan(&c.ID, &c.Suite, &c.MessageBlob, &c.ScenarioID, &c.InputsManifest, &c.GradersBlob); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCase fetches a case by its content-hash ID.
func (s *Store) GetCase(ctx context.Context, caseID string) (Case, error) {
	var c Case
	err := s.db.QueryRowContext(ctx, `
		SELECT id, suite, COALESCE(message_blob, ''), COALESCE(scenario_id, ''), inputs_manifest, graders_blob
		FROM "case"
		WHERE id = ?`, caseID,
	).Scan(&c.ID, &c.Suite, &c.MessageBlob, &c.ScenarioID, &c.InputsManifest, &c.GradersBlob)
	if errors.Is(err, sql.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	if err != nil {
		return Case{}, err
	}
	return c, nil
}

// ListProjectScenarios lists all multi-turn scenarios belonging to projectID.
func (s *Store) ListProjectScenarios(ctx context.Context, projectID string) ([]Scenario, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT sc.id, sc.name, sc.turns_blob, sc.inputs_manifest, COALESCE(sc.mock_tools_blob, ''), sc.created_at
		FROM project_scenario ps
		JOIN scenario sc ON sc.id = ps.scenario_id
		WHERE ps.project_id = ?
		ORDER BY ps.added_at ASC, sc.id ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Scenario
	for rows.Next() {
		var sc Scenario
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.TurnsBlob, &sc.InputsManifest, &sc.MockToolsBlob, &sc.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// GetScenario fetches a scenario by its content-hash ID.
func (s *Store) GetScenario(ctx context.Context, scenarioID string) (Scenario, error) {
	var sc Scenario
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, turns_blob, inputs_manifest, COALESCE(mock_tools_blob, ''), created_at
		FROM scenario
		WHERE id = ?`, scenarioID,
	).Scan(&sc.ID, &sc.Name, &sc.TurnsBlob, &sc.InputsManifest, &sc.MockToolsBlob, &sc.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Scenario{}, ErrNotFound
	}
	if err != nil {
		return Scenario{}, err
	}
	return sc, nil
}

// ListEnvironments returns all saved environment fingerprints ordered deterministically.
func (s *Store) ListEnvironments(ctx context.Context) ([]Environment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, runner, runner_version, mode, auth_mode, model, effort, tools, settings_hash, allow_list_hash, os
		FROM environment
		ORDER BY runner ASC, model ASC, id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Environment
	for rows.Next() {
		var env Environment
		if err := rows.Scan(
			&env.ID, &env.Runner, &env.RunnerVersion, &env.Mode, &env.AuthMode, &env.Model,
			&env.Effort, &env.Tools, &env.SettingsHash, &env.AllowListHash, &env.OS,
		); err != nil {
			return nil, err
		}
		out = append(out, env)
	}
	return out, rows.Err()
}

// GetEnvironment fetches a saved environment fingerprint by ID.
func (s *Store) GetEnvironment(ctx context.Context, envID string) (Environment, error) {
	var env Environment
	err := s.db.QueryRowContext(ctx, `
		SELECT id, runner, runner_version, mode, auth_mode, model, effort, tools, settings_hash, allow_list_hash, os
		FROM environment
		WHERE id = ?`, envID,
	).Scan(
		&env.ID, &env.Runner, &env.RunnerVersion, &env.Mode, &env.AuthMode, &env.Model,
		&env.Effort, &env.Tools, &env.SettingsHash, &env.AllowListHash, &env.OS,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Environment{}, ErrNotFound
	}
	if err != nil {
		return Environment{}, err
	}
	return env, nil
}
