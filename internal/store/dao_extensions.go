package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// --- Layered Guides (F-16) ---

// GuideEntry is an immutable content-addressed prompt-engineering guide entry in one of 3 layers:
// "common", "vendor/<vendor>", or "model/<model>".
type GuideEntry struct {
	Hash      string
	Layer     string // common | vendor/<vendor> | model/<model>
	SourceURL string
	FetchedAt string
	Quote     string
	TextBlob  string
}

// GuideSet is a composed deterministic set of GuideEntry hashes for a target model.
type GuideSet struct {
	ID          string
	TargetModel string
	EntryHashes string // JSON array of sorted guide_entry hashes
}

// PutGuideEntry idempotently inserts a guide_entry by content hash.
func (s *Store) PutGuideEntry(ctx context.Context, g GuideEntry) error {
	if g.FetchedAt == "" {
		g.FetchedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO guide_entry (hash, layer, source_url, fetched_at, quote, text_blob)
		VALUES (?, ?, ?, ?, ?, ?)`,
		g.Hash, g.Layer, g.SourceURL, g.FetchedAt, g.Quote, g.TextBlob,
	)
	return err
}

// ListGuideEntries lists guide entries filtered by layerPrefix:
// - "" returns all entries
// - "common" performs an exact match on layer = 'common'
// - trailing "/" (e.g. "vendor/", "model/") performs a prefix match on layer LIKE '<prefix>%'
// - any other value matches exact layer or sub-layer prefix "<layerPrefix>/%".
func (s *Store) ListGuideEntries(ctx context.Context, layerPrefix string) ([]GuideEntry, error) {
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case layerPrefix == "":
		rows, err = s.db.QueryContext(ctx, `
			SELECT hash, layer, source_url, fetched_at, quote, text_blob
			FROM guide_entry
			ORDER BY layer ASC, hash ASC`)
	case layerPrefix == "common":
		rows, err = s.db.QueryContext(ctx, `
			SELECT hash, layer, source_url, fetched_at, quote, text_blob
			FROM guide_entry
			WHERE layer = 'common'
			ORDER BY hash ASC`)
	case strings.HasSuffix(layerPrefix, "/"):
		pattern := escapeLike(layerPrefix) + "%"
		rows, err = s.db.QueryContext(ctx, `
			SELECT hash, layer, source_url, fetched_at, quote, text_blob
			FROM guide_entry
			WHERE layer LIKE ? ESCAPE '\'
			ORDER BY layer ASC, hash ASC`, pattern)
	default:
		pattern := escapeLike(layerPrefix) + "/%"
		rows, err = s.db.QueryContext(ctx, `
			SELECT hash, layer, source_url, fetched_at, quote, text_blob
			FROM guide_entry
			WHERE layer = ? OR layer LIKE ? ESCAPE '\'
			ORDER BY layer ASC, hash ASC`, layerPrefix, pattern)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GuideEntry
	for rows.Next() {
		var g GuideEntry
		if err := rows.Scan(&g.Hash, &g.Layer, &g.SourceURL, &g.FetchedAt, &g.Quote, &g.TextBlob); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// PutGuideSet idempotently inserts a composed guide_set.
func (s *Store) PutGuideSet(ctx context.Context, gs GuideSet) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO guide_set (id, target_model, entry_hashes)
		VALUES (?, ?, ?)`,
		gs.ID, gs.TargetModel, gs.EntryHashes,
	)
	return err
}

// GetGuideSet fetches a guide_set by ID.
func (s *Store) GetGuideSet(ctx context.Context, id string) (GuideSet, error) {
	var gs GuideSet
	err := s.db.QueryRowContext(ctx,
		`SELECT id, target_model, entry_hashes FROM guide_set WHERE id = ?`, id,
	).Scan(&gs.ID, &gs.TargetModel, &gs.EntryHashes)
	if errors.Is(err, sql.ErrNoRows) {
		return GuideSet{}, ErrNotFound
	}
	if err != nil {
		return GuideSet{}, err
	}
	return gs, nil
}

// --- Isolated Guide Reviews (F-17, F-18, F-19) ---

// ReviewCacheKey uniquely identifies a project-scoped cached review (F-19).
type ReviewCacheKey struct {
	ProjectID   string
	VersionID   string
	GuideSetID  string
	Model       string
	Effort      string
	LensVersion string
}

// Review records an isolated author-started guide review run.
type Review struct {
	ID          string
	ProjectID   string
	VersionID   string
	GuideSetID  string
	Model       string
	Effort      string
	LensVersion string
	OutputBlob  string
	CostUSD     float64
	CreatedAt   string
}

// ReviewFinding records one cited (or "uncited") finding produced by a Review.
type ReviewFinding struct {
	ReviewID     string
	Seq          int
	Range        string
	Severity     string // error | warning | info | hint
	EntryHash    string
	Message      string
	FixVersionID string
}

// FindCachedReview looks up the latest cached review matching key together with its findings (F-19).
func (s *Store) FindCachedReview(ctx context.Context, key ReviewCacheKey) (Review, []ReviewFinding, error) {
	var r Review
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, version_id, guide_set_id, model, effort, lens_version, output_blob, cost_usd, created_at
		FROM review
		WHERE project_id = ? AND version_id = ? AND guide_set_id = ? AND model = ? AND effort = ? AND lens_version = ?
		ORDER BY id DESC
		LIMIT 1`,
		key.ProjectID, key.VersionID, key.GuideSetID, key.Model, key.Effort, key.LensVersion,
	).Scan(
		&r.ID, &r.ProjectID, &r.VersionID, &r.GuideSetID,
		&r.Model, &r.Effort, &r.LensVersion, &r.OutputBlob, &r.CostUSD, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Review{}, nil, ErrNotFound
	}
	if err != nil {
		return Review{}, nil, err
	}

	findings, err := s.GetReviewFindings(ctx, r.ID)
	if err != nil {
		return Review{}, nil, err
	}
	return r, findings, nil
}

// SaveReview persists a review and all its review_finding rows in one append-only transaction.
// Callers needing the review ID should set r.ID = NewULID() beforehand (auto-generated if empty).
func (s *Store) SaveReview(ctx context.Context, r Review, findings []ReviewFinding) error {
	if r.ID == "" {
		r.ID = NewULID()
	}
	if r.CreatedAt == "" {
		r.CreatedAt = NowRFC3339()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO review (id, project_id, version_id, guide_set_id, model, effort, lens_version, output_blob, cost_usd, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProjectID, r.VersionID, r.GuideSetID, r.Model, r.Effort, r.LensVersion, r.OutputBlob, r.CostUSD, r.CreatedAt,
	); err != nil {
		return err
	}
	for _, f := range findings {
		rid := f.ReviewID
		if rid == "" {
			rid = r.ID
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO review_finding (review_id, seq, range, severity, entry_hash, message, fix_version_id)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			rid, f.Seq, f.Range, f.Severity, f.EntryHash, f.Message, nullStr(f.FixVersionID),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetReviewFindings returns all findings for reviewID ordered by seq ascending.
func (s *Store) GetReviewFindings(ctx context.Context, reviewID string) ([]ReviewFinding, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT review_id, seq, range, severity, entry_hash, message, COALESCE(fix_version_id, '')
		FROM review_finding
		WHERE review_id = ?
		ORDER BY seq ASC`, reviewID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ReviewFinding
	for rows.Next() {
		var f ReviewFinding
		if err := rows.Scan(&f.ReviewID, &f.Seq, &f.Range, &f.Severity, &f.EntryHash, &f.Message, &f.FixVersionID); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListProjectReviews lists reviews for projectID, optionally narrowed to versionID, newest-first.
func (s *Store) ListProjectReviews(ctx context.Context, projectID, versionID string) ([]Review, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if versionID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, project_id, version_id, guide_set_id, model, effort, lens_version, output_blob, cost_usd, created_at
			FROM review
			WHERE project_id = ? AND version_id = ?
			ORDER BY id DESC`, projectID, versionID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, project_id, version_id, guide_set_id, model, effort, lens_version, output_blob, cost_usd, created_at
			FROM review
			WHERE project_id = ?
			ORDER BY id DESC`, projectID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Review
	for rows.Next() {
		var r Review
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.VersionID, &r.GuideSetID,
			&r.Model, &r.Effort, &r.LensVersion, &r.OutputBlob, &r.CostUSD, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Lenses, Analyses, Claims & Rule Evidence (F-20..F-23, F-34, Q-04) ---

// Lens defines a versioned, data-only analysis lens (F-20).
type Lens struct {
	Name           string
	Version        string
	DefinitionBlob string
}

// PutLens idempotently registers a versioned lens.
func (s *Store) PutLens(ctx context.Context, l Lens) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO lens (name, version, definition_blob) VALUES (?, ?, ?)`,
		l.Name, l.Version, l.DefinitionBlob,
	)
	return err
}

// ListLenses returns all registered lenses ordered by name and version.
func (s *Store) ListLenses(ctx context.Context) ([]Lens, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, version, definition_blob FROM lens ORDER BY name ASC, version ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Lens
	for rows.Next() {
		var l Lens
		if err := rows.Scan(&l.Name, &l.Version, &l.DefinitionBlob); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetLens fetches a lens by (name, version).
func (s *Store) GetLens(ctx context.Context, name, version string) (Lens, error) {
	var l Lens
	err := s.db.QueryRowContext(ctx,
		`SELECT name, version, definition_blob FROM lens WHERE name = ? AND version = ?`,
		name, version,
	).Scan(&l.Name, &l.Version, &l.DefinitionBlob)
	if errors.Is(err, sql.ErrNoRows) {
		return Lens{}, ErrNotFound
	}
	if err != nil {
		return Lens{}, err
	}
	return l, nil
}

// Analysis records an experiment analysis run using a versioned lens (F-21).
type Analysis struct {
	ID           string
	ExperimentID string
	Lens         string
	LensVersion  string
	Model        string
	Effort       string
	InputsHash   string
	OutputBlob   string
	CostUSD      float64
	CreatedAt    string
}

// Claim records an evidence-backed claim emitted by an Analysis (F-22).
type Claim struct {
	ID         string
	AnalysisID string
	Text       string
	CitedRuns  string // JSON array of cited run IDs
	CreatedAt  string
}

// ClaimEvent records an append-only status transition for a Claim (hypothesis -> verified | refuted, F-22, D-18).
type ClaimEvent struct {
	ID                   string
	ClaimID              string
	Status               string // hypothesis | verified | refuted
	FollowupExperimentID string
	RuleBlob             string
	At                   string
}

// ClaimWithStatus pairs a Claim with its derived status, event history, and D-10f effective class.
type ClaimWithStatus struct {
	Claim                Claim
	ExperimentID         string
	Status               string
	FollowupExperimentID string
	LatestEvent          *ClaimEvent
	Events               []ClaimEvent
	EffectiveClass       DataClass
}

// SaveAnalysis atomically persists an analysis, its claims, and an initial 'hypothesis' claim_event
// for each claim in a single append-only transaction.
func (s *Store) SaveAnalysis(ctx context.Context, a Analysis, claims []Claim) error {
	if a.ID == "" {
		a.ID = NewULID()
	}
	if a.CreatedAt == "" {
		a.CreatedAt = NowRFC3339()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO analysis (id, experiment_id, lens, lens_version, model, effort, inputs_hash, output_blob, cost_usd, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ExperimentID, a.Lens, a.LensVersion, a.Model, a.Effort, a.InputsHash, a.OutputBlob, a.CostUSD, a.CreatedAt,
	); err != nil {
		return err
	}
	for _, c := range claims {
		if c.ID == "" {
			c.ID = NewULID()
		}
		if c.AnalysisID == "" {
			c.AnalysisID = a.ID
		}
		if c.CitedRuns == "" {
			c.CitedRuns = "[]"
		}
		if c.CreatedAt == "" {
			c.CreatedAt = a.CreatedAt
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO claim (id, analysis_id, text, cited_runs, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			c.ID, c.AnalysisID, c.Text, c.CitedRuns, c.CreatedAt,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO claim_event (id, claim_id, status, followup_experiment_id, rule_blob, at)
			VALUES (?, ?, 'hypothesis', NULL, '', ?)`,
			NewULID(), c.ID, c.CreatedAt,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListExperimentAnalyses lists all analyses recorded for expID ordered chronologically.
func (s *Store) ListExperimentAnalyses(ctx context.Context, expID string) ([]Analysis, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, experiment_id, lens, lens_version, model, effort, inputs_hash, output_blob, cost_usd, created_at
		FROM analysis
		WHERE experiment_id = ?
		ORDER BY id ASC`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Analysis
	for rows.Next() {
		var a Analysis
		if err := rows.Scan(
			&a.ID, &a.ExperimentID, &a.Lens, &a.LensVersion,
			&a.Model, &a.Effort, &a.InputsHash, &a.OutputBlob, &a.CostUSD, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AppendClaimEvent appends an immutable status transition event for a claim (D-18, F-22).
func (s *Store) AppendClaimEvent(ctx context.Context, ev ClaimEvent) (ClaimEvent, error) {
	if ev.ID == "" {
		ev.ID = NewULID()
	}
	if ev.At == "" {
		ev.At = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO claim_event (id, claim_id, status, followup_experiment_id, rule_blob, at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.ClaimID, ev.Status, nullStr(ev.FollowupExperimentID), ev.RuleBlob, ev.At,
	)
	if err != nil {
		return ClaimEvent{}, err
	}
	return ev, nil
}

// ListClaimEvents returns all append-only claim_event transitions for claimID ordered chronologically.
func (s *Store) ListClaimEvents(ctx context.Context, claimID string) ([]ClaimEvent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, claim_id, status, COALESCE(followup_experiment_id, ''), rule_blob, at
		FROM claim_event
		WHERE claim_id = ?
		ORDER BY id ASC`, claimID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ClaimEvent
	for rows.Next() {
		var ev ClaimEvent
		if err := rows.Scan(&ev.ID, &ev.ClaimID, &ev.Status, &ev.FollowupExperimentID, &ev.RuleBlob, &ev.At); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// GetClaim fetches a claim with its latest claim_event status, event history, and derived D-10f class.
func (s *Store) GetClaim(ctx context.Context, claimID string) (ClaimWithStatus, error) {
	var c Claim
	var expID string
	err := s.db.QueryRowContext(ctx, `
		SELECT c.id, c.analysis_id, c.text, c.cited_runs, c.created_at, a.experiment_id
		FROM claim c
		JOIN analysis a ON a.id = c.analysis_id
		WHERE c.id = ?`, claimID,
	).Scan(&c.ID, &c.AnalysisID, &c.Text, &c.CitedRuns, &c.CreatedAt, &expID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClaimWithStatus{}, ErrNotFound
	}
	if err != nil {
		return ClaimWithStatus{}, err
	}
	return s.hydrateClaimWithStatus(ctx, c, expID)
}

// ListProjectClaims lists all claims belonging to projectID with their latest derived status and D-10f class.
func (s *Store) ListProjectClaims(ctx context.Context, projectID string) ([]ClaimWithStatus, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.analysis_id, c.text, c.cited_runs, c.created_at, a.experiment_id
		FROM claim c
		JOIN analysis a ON a.id = c.analysis_id
		JOIN experiment e ON e.id = a.experiment_id
		WHERE e.project_id = ?
		ORDER BY c.id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	type claimRow struct {
		claim Claim
		expID string
	}
	var list []claimRow
	for rows.Next() {
		var r claimRow
		if err := rows.Scan(
			&r.claim.ID, &r.claim.AnalysisID, &r.claim.Text, &r.claim.CitedRuns, &r.claim.CreatedAt, &r.expID,
		); err != nil {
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

	out := make([]ClaimWithStatus, 0, len(list))
	for _, r := range list {
		cws, err := s.hydrateClaimWithStatus(ctx, r.claim, r.expID)
		if err != nil {
			return nil, err
		}
		out = append(out, cws)
	}
	return out, nil
}

func (s *Store) hydrateClaimWithStatus(ctx context.Context, c Claim, expID string) (ClaimWithStatus, error) {
	events, err := s.ListClaimEvents(ctx, c.ID)
	if err != nil {
		return ClaimWithStatus{}, err
	}
	cls, err := s.EffectiveClaimClass(ctx, c.ID)
	if err != nil {
		return ClaimWithStatus{}, err
	}
	status := "hypothesis"
	var followup string
	var latest *ClaimEvent
	if len(events) > 0 {
		cp := events[len(events)-1]
		latest = &cp
		status = cp.Status
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].FollowupExperimentID != "" {
				followup = events[i].FollowupExperimentID
				break
			}
		}
	}
	return ClaimWithStatus{
		Claim:                c,
		ExperimentID:         expID,
		Status:               status,
		FollowupExperimentID: followup,
		LatestEvent:          latest,
		Events:               events,
		EffectiveClass:       cls,
	}, nil
}

// RuleEvidence links an experiment (and optional claim) as host-computed evidence for a plugin rule (F-34, Q-04, 002_rule_evidence.sql).
type RuleEvidence struct {
	ID               string
	PluginID         string
	PluginVersionRef string
	RuleID           string
	ExperimentID     string
	ClaimID          string
	SupportedArm     string // A | B
	Direction        string // supports | contradicts | withdrawn
	CreatedAt        string
}

// AppendRuleEvidence appends an immutable rule_evidence row.
func (s *Store) AppendRuleEvidence(ctx context.Context, ev RuleEvidence) (RuleEvidence, error) {
	if ev.ID == "" {
		ev.ID = NewULID()
	}
	if ev.CreatedAt == "" {
		ev.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO rule_evidence
			(id, plugin_id, plugin_version_ref, rule_id, experiment_id, claim_id, supported_arm, direction, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.PluginID, ev.PluginVersionRef, ev.RuleID,
		ev.ExperimentID, nullStr(ev.ClaimID), ev.SupportedArm, ev.Direction, ev.CreatedAt,
	)
	if err != nil {
		return RuleEvidence{}, err
	}
	return ev, nil
}

// ListRuleEvidence lists append-only rule_evidence rows filtered by pluginID and optional ruleID.
func (s *Store) ListRuleEvidence(ctx context.Context, pluginID, ruleID string) ([]RuleEvidence, error) {
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case pluginID != "" && ruleID != "":
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, plugin_id, plugin_version_ref, rule_id, experiment_id, COALESCE(claim_id, ''), supported_arm, direction, created_at
			FROM rule_evidence
			WHERE plugin_id = ? AND rule_id = ?
			ORDER BY id ASC`, pluginID, ruleID)
	case pluginID != "":
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, plugin_id, plugin_version_ref, rule_id, experiment_id, COALESCE(claim_id, ''), supported_arm, direction, created_at
			FROM rule_evidence
			WHERE plugin_id = ?
			ORDER BY rule_id ASC, id ASC`, pluginID)
	default:
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, plugin_id, plugin_version_ref, rule_id, experiment_id, COALESCE(claim_id, ''), supported_arm, direction, created_at
			FROM rule_evidence
			ORDER BY plugin_id ASC, rule_id ASC, id ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RuleEvidence
	for rows.Next() {
		var ev RuleEvidence
		if err := rows.Scan(
			&ev.ID, &ev.PluginID, &ev.PluginVersionRef, &ev.RuleID,
			&ev.ExperimentID, &ev.ClaimID, &ev.SupportedArm, &ev.Direction, &ev.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// GetRuleEvidence fetches a single rule_evidence row by ID.
func (s *Store) GetRuleEvidence(ctx context.Context, id string) (RuleEvidence, error) {
	var ev RuleEvidence
	err := s.db.QueryRowContext(ctx, `
		SELECT id, plugin_id, plugin_version_ref, rule_id, experiment_id, COALESCE(claim_id, ''), supported_arm, direction, created_at
		FROM rule_evidence
		WHERE id = ?`, id,
	).Scan(
		&ev.ID, &ev.PluginID, &ev.PluginVersionRef, &ev.RuleID,
		&ev.ExperimentID, &ev.ClaimID, &ev.SupportedArm, &ev.Direction, &ev.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RuleEvidence{}, ErrNotFound
	}
	if err != nil {
		return RuleEvidence{}, err
	}
	return ev, nil
}

// --- Plugins, Security Reviews, Releases, Smoke Tests & Tutorials (F-28, F-42..F-49) ---

// PluginInstall represents an immutable installed plugin snapshot (table `plugin`).
type PluginInstall struct {
	InstallID    string
	PluginID     string
	Source       string
	CommitSHA    string
	TreeSHA256   string
	ManifestBlob string
	InstalledAt  string
}

// PluginEvent records an append-only lifecycle/permission transition for a plugin install (F-49, D-18).
type PluginEvent struct {
	ID                 string
	InstallID          string
	PluginID           string
	Action             string // approved | upgraded | disabled | quarantined | reenabled | revoked
	GrantedPermissions string // JSON object
	TrustTier          string // core | verified | reviewed-local | unverified
	Reason             string
	At                 string
}

// PluginReview records a security scan & author/community checklist audit of a plugin snapshot (F-49).
type PluginReview struct {
	ID             string
	PluginID       string
	CommitSHA      string
	TreeSHA256     string
	ScanReportBlob string
	ChecklistBlob  string
	Reviewer       string
	Verdict        string // pass | warn | block
	TrustTier      string // core | verified | reviewed-local | unverified
	Signature      string
	ReviewedAt     string
}

// PluginWithState pairs a PluginInstall with its latest append-only plugin_event state and latest review.
type PluginWithState struct {
	Install            PluginInstall
	Action             string
	GrantedPermissions string
	TrustTier          string
	Reason             string
	EventAt            string
	LatestEvent        *PluginEvent
	LatestReview       *PluginReview
}

// SavePluginInstall atomically persists a plugin install snapshot, its security review, and its initial
// plugin_event in a single append-only transaction (D-18, F-49).
func (s *Store) SavePluginInstall(ctx context.Context, p PluginInstall, rev PluginReview, ev PluginEvent) error {
	now := NowRFC3339()
	if p.InstallID == "" {
		p.InstallID = NewULID()
	}
	if p.InstalledAt == "" {
		p.InstalledAt = now
	}
	if rev.ID == "" {
		rev.ID = NewULID()
	}
	if rev.PluginID == "" {
		rev.PluginID = p.PluginID
	}
	if rev.CommitSHA == "" {
		rev.CommitSHA = p.CommitSHA
	}
	if rev.TreeSHA256 == "" {
		rev.TreeSHA256 = p.TreeSHA256
	}
	if rev.Reviewer == "" {
		rev.Reviewer = "author"
	}
	if rev.ReviewedAt == "" {
		rev.ReviewedAt = p.InstalledAt
	}
	if ev.ID == "" {
		ev.ID = NewULID()
	}
	if ev.InstallID == "" {
		ev.InstallID = p.InstallID
	}
	if ev.PluginID == "" {
		ev.PluginID = p.PluginID
	}
	if ev.GrantedPermissions == "" {
		ev.GrantedPermissions = "{}"
	}
	if ev.At == "" {
		ev.At = p.InstalledAt
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO plugin (install_id, plugin_id, source, commit_sha, tree_sha256, manifest_blob, installed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.InstallID, p.PluginID, p.Source, p.CommitSHA, p.TreeSHA256, p.ManifestBlob, p.InstalledAt,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO plugin_review
			(id, plugin_id, commit_sha, tree_sha256, scan_report_blob, checklist_blob, reviewer, verdict, trust_tier, signature, reviewed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rev.ID, rev.PluginID, rev.CommitSHA, rev.TreeSHA256, rev.ScanReportBlob, rev.ChecklistBlob,
		rev.Reviewer, rev.Verdict, rev.TrustTier, rev.Signature, rev.ReviewedAt,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO plugin_event (id, install_id, plugin_id, action, granted_permissions, trust_tier, reason, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.InstallID, ev.PluginID, ev.Action, ev.GrantedPermissions, ev.TrustTier, ev.Reason, ev.At,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// AppendPluginEvent appends an immutable lifecycle transition event (approved|upgraded|disabled|quarantined|reenabled|revoked).
func (s *Store) AppendPluginEvent(ctx context.Context, ev PluginEvent) (PluginEvent, error) {
	if ev.ID == "" {
		ev.ID = NewULID()
	}
	if ev.GrantedPermissions == "" {
		ev.GrantedPermissions = "{}"
	}
	if ev.At == "" {
		ev.At = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO plugin_event (id, install_id, plugin_id, action, granted_permissions, trust_tier, reason, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.InstallID, ev.PluginID, ev.Action, ev.GrantedPermissions, ev.TrustTier, ev.Reason, ev.At,
	)
	if err != nil {
		return PluginEvent{}, err
	}
	return ev, nil
}

// ListPluginsWithState returns every installed plugin paired with its latest plugin_event state and review.
func (s *Store) ListPluginsWithState(ctx context.Context) ([]PluginWithState, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT install_id, plugin_id, source, commit_sha, tree_sha256, manifest_blob, installed_at
		FROM plugin
		ORDER BY installed_at ASC, install_id ASC`)
	if err != nil {
		return nil, err
	}
	var installs []PluginInstall
	for rows.Next() {
		var p PluginInstall
		if err := rows.Scan(
			&p.InstallID, &p.PluginID, &p.Source, &p.CommitSHA,
			&p.TreeSHA256, &p.ManifestBlob, &p.InstalledAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		installs = append(installs, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]PluginWithState, 0, len(installs))
	for _, p := range installs {
		st, err := s.hydratePluginState(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// GetPluginWithState fetches one installed plugin paired with its latest plugin_event state and review.
func (s *Store) GetPluginWithState(ctx context.Context, installID string) (PluginWithState, error) {
	var p PluginInstall
	err := s.db.QueryRowContext(ctx, `
		SELECT install_id, plugin_id, source, commit_sha, tree_sha256, manifest_blob, installed_at
		FROM plugin
		WHERE install_id = ?`, installID,
	).Scan(
		&p.InstallID, &p.PluginID, &p.Source, &p.CommitSHA,
		&p.TreeSHA256, &p.ManifestBlob, &p.InstalledAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return PluginWithState{}, ErrNotFound
	}
	if err != nil {
		return PluginWithState{}, err
	}
	return s.hydratePluginState(ctx, p)
}

func (s *Store) hydratePluginState(ctx context.Context, p PluginInstall) (PluginWithState, error) {
	out := PluginWithState{Install: p}

	var ev PluginEvent
	err := s.db.QueryRowContext(ctx, `
		SELECT id, install_id, plugin_id, action, granted_permissions, trust_tier, reason, at
		FROM plugin_event
		WHERE install_id = ?
		ORDER BY id DESC
		LIMIT 1`, p.InstallID,
	).Scan(&ev.ID, &ev.InstallID, &ev.PluginID, &ev.Action, &ev.GrantedPermissions, &ev.TrustTier, &ev.Reason, &ev.At)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PluginWithState{}, err
	}
	if err == nil {
		out.Action = ev.Action
		out.GrantedPermissions = ev.GrantedPermissions
		out.TrustTier = ev.TrustTier
		out.Reason = ev.Reason
		out.EventAt = ev.At
		out.LatestEvent = &ev
	}

	var rev PluginReview
	err = s.db.QueryRowContext(ctx, `
		SELECT id, plugin_id, commit_sha, tree_sha256, scan_report_blob, checklist_blob, reviewer, verdict, trust_tier, signature, reviewed_at
		FROM plugin_review
		WHERE plugin_id = ? AND tree_sha256 = ?
		ORDER BY id DESC
		LIMIT 1`, p.PluginID, p.TreeSHA256,
	).Scan(
		&rev.ID, &rev.PluginID, &rev.CommitSHA, &rev.TreeSHA256,
		&rev.ScanReportBlob, &rev.ChecklistBlob, &rev.Reviewer,
		&rev.Verdict, &rev.TrustTier, &rev.Signature, &rev.ReviewedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRowContext(ctx, `
			SELECT id, plugin_id, commit_sha, tree_sha256, scan_report_blob, checklist_blob, reviewer, verdict, trust_tier, signature, reviewed_at
			FROM plugin_review
			WHERE plugin_id = ?
			ORDER BY id DESC
			LIMIT 1`, p.PluginID,
		).Scan(
			&rev.ID, &rev.PluginID, &rev.CommitSHA, &rev.TreeSHA256,
			&rev.ScanReportBlob, &rev.ChecklistBlob, &rev.Reviewer,
			&rev.Verdict, &rev.TrustTier, &rev.Signature, &rev.ReviewedAt,
		)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PluginWithState{}, err
	}
	if err == nil {
		out.LatestReview = &rev
	}
	return out, nil
}

// ListPluginReviews returns security reviews for pluginID (or all reviews if pluginID is empty), newest-first.
func (s *Store) ListPluginReviews(ctx context.Context, pluginID string) ([]PluginReview, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if pluginID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, plugin_id, commit_sha, tree_sha256, scan_report_blob, checklist_blob, reviewer, verdict, trust_tier, signature, reviewed_at
			FROM plugin_review
			WHERE plugin_id = ?
			ORDER BY reviewed_at DESC, id DESC`, pluginID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, plugin_id, commit_sha, tree_sha256, scan_report_blob, checklist_blob, reviewer, verdict, trust_tier, signature, reviewed_at
			FROM plugin_review
			ORDER BY reviewed_at DESC, id DESC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PluginReview
	for rows.Next() {
		var rev PluginReview
		if err := rows.Scan(
			&rev.ID, &rev.PluginID, &rev.CommitSHA, &rev.TreeSHA256,
			&rev.ScanReportBlob, &rev.ChecklistBlob, &rev.Reviewer,
			&rev.Verdict, &rev.TrustTier, &rev.Signature, &rev.ReviewedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}

// Release records an immutable packaged or GitHub-published release (F-42, F-43).
type Release struct {
	ID             string
	ProjectID      string
	VersionID      string
	TargetFormat   string // claude-plugin | codex-skill | agy-plugin
	RepoURL        string
	GitRef         string
	CommitSHA      string
	ProvenanceBlob string
	PublishedAt    string
}

// DeploymentSmokeTest records an opt-in live-client installation smoke test with undo command (F-44).
type DeploymentSmokeTest struct {
	ID            string
	ReleaseID     string
	ClientName    string
	ClientVersion string
	PriorState    string
	UndoCommand   string
	Status        string // passed | failed
	LogBlob       string
	TestedAt      string
}

// SaveRelease inserts an immutable release row.
func (s *Store) SaveRelease(ctx context.Context, r Release) error {
	if r.ID == "" {
		r.ID = NewULID()
	}
	if r.PublishedAt == "" {
		r.PublishedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO release
			(id, project_id, version_id, target_format, repo_url, git_ref, commit_sha, provenance_blob, published_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProjectID, r.VersionID, r.TargetFormat,
		r.RepoURL, r.GitRef, r.CommitSHA, r.ProvenanceBlob, r.PublishedAt,
	)
	return err
}

// ListProjectReleases lists releases for projectID ordered newest-first.
func (s *Store) ListProjectReleases(ctx context.Context, projectID string) ([]Release, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, version_id, target_format, repo_url, git_ref, commit_sha, provenance_blob, published_at
		FROM release
		WHERE project_id = ?
		ORDER BY id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Release
	for rows.Next() {
		var r Release
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.VersionID, &r.TargetFormat,
			&r.RepoURL, &r.GitRef, &r.CommitSHA, &r.ProvenanceBlob, &r.PublishedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveDeploymentSmokeTest inserts an immutable deployment_smoke_test row linked to a release (F-44).
func (s *Store) SaveDeploymentSmokeTest(ctx context.Context, sm DeploymentSmokeTest) error {
	if sm.ID == "" {
		sm.ID = NewULID()
	}
	if sm.TestedAt == "" {
		sm.TestedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO deployment_smoke_test
			(id, release_id, client_name, client_version, prior_state, undo_command, status, log_blob, tested_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sm.ID, sm.ReleaseID, sm.ClientName, sm.ClientVersion,
		sm.PriorState, sm.UndoCommand, sm.Status, sm.LogBlob, sm.TestedAt,
	)
	return err
}

// ListReleaseSmokeTests returns all deployment smoke tests recorded for releaseID ordered newest-first.
func (s *Store) ListReleaseSmokeTests(ctx context.Context, releaseID string) ([]DeploymentSmokeTest, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, release_id, client_name, client_version, prior_state, undo_command, status, log_blob, tested_at
		FROM deployment_smoke_test
		WHERE release_id = ?
		ORDER BY id DESC`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DeploymentSmokeTest
	for rows.Next() {
		var sm DeploymentSmokeTest
		if err := rows.Scan(
			&sm.ID, &sm.ReleaseID, &sm.ClientName, &sm.ClientVersion,
			&sm.PriorState, &sm.UndoCommand, &sm.Status, &sm.LogBlob, &sm.TestedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, sm)
	}
	return out, rows.Err()
}

// TutorialProgress records an append-only attempt on an interactive tutorial workshop step (F-45, D-15).
type TutorialProgress struct {
	ID         string
	WorkshopID string
	StepID     string
	VersionID  string
	RunID      string
	Status     string // in_progress | passed | failed
	RecordedAt string
}

// AppendTutorialProgress appends an immutable tutorial_progress attempt row.
func (s *Store) AppendTutorialProgress(ctx context.Context, tp TutorialProgress) (TutorialProgress, error) {
	if tp.ID == "" {
		tp.ID = NewULID()
	}
	if tp.RecordedAt == "" {
		tp.RecordedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO tutorial_progress (id, workshop_id, step_id, version_id, run_id, status, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tp.ID, tp.WorkshopID, tp.StepID, tp.VersionID, tp.RunID, tp.Status, tp.RecordedAt,
	)
	if err != nil {
		return TutorialProgress{}, err
	}
	return tp, nil
}

// ListTutorialProgress lists tutorial attempts for workshopID (or all workshops if empty) ordered chronologically.
func (s *Store) ListTutorialProgress(ctx context.Context, workshopID string) ([]TutorialProgress, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if workshopID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workshop_id, step_id, version_id, run_id, status, recorded_at
			FROM tutorial_progress
			WHERE workshop_id = ?
			ORDER BY id ASC`, workshopID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workshop_id, step_id, version_id, run_id, status, recorded_at
			FROM tutorial_progress
			ORDER BY workshop_id ASC, step_id ASC, id ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TutorialProgress
	for rows.Next() {
		var tp TutorialProgress
		if err := rows.Scan(&tp.ID, &tp.WorkshopID, &tp.StepID, &tp.VersionID, &tp.RunID, &tp.Status, &tp.RecordedAt); err != nil {
			return nil, err
		}
		out = append(out, tp)
	}
	return out, rows.Err()
}
