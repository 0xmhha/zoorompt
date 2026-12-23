package store

import (
	"context"
	"database/sql"
	"errors"
)

// Complete D-10f dynamic data-class lattice derivations and cross-project elevation gates.
// Every derivation fails closed to ClassLocalOnly if any required parent reference is missing
// or cannot be resolved (02-db-schema-and-data-access.md §4, D-10f).

// EffectiveScenarioClass computes max(project.data_class via project_scenario) per D-10f.
func (s *Store) EffectiveScenarioClass(ctx context.Context, scenarioID string) (DataClass, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.data_class
		FROM project_scenario ps
		JOIN project p ON p.id = ps.project_id
		WHERE ps.scenario_id = ?`, scenarioID)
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
		return ClassLocalOnly, ErrNotFound
	}
	return MaxClass(classes...), nil
}

// EffectiveChangeClass computes max(EffectiveVersionClass(a_version), EffectiveVersionClass(b_version)) per D-10f.
func (s *Store) EffectiveChangeClass(ctx context.Context, changeID string) (DataClass, error) {
	var aVer, bVer string
	err := s.db.QueryRowContext(ctx,
		`SELECT a_version, b_version FROM change WHERE id = ?`, changeID,
	).Scan(&aVer, &bVer)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}
	clsA, err := s.EffectiveVersionClass(ctx, aVer)
	if err != nil {
		return ClassLocalOnly, err
	}
	clsB, err := s.EffectiveVersionClass(ctx, bVer)
	if err != nil {
		return ClassLocalOnly, err
	}
	return MaxClass(clsA, clsB), nil
}

// EffectiveSentenceClass computes max(EffectiveChangeClass(cu.change_id)) across all change_units
// referencing textHash (mandatory for F-27 cloud sync to prevent leaking local-only sentences).
func (s *Store) EffectiveSentenceClass(ctx context.Context, textHash string) (DataClass, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT change_id
		FROM change_unit
		WHERE a_text_hash = ? OR b_text_hash = ?`, textHash, textHash)
	if err != nil {
		return ClassLocalOnly, err
	}
	var changeIDs []string
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			rows.Close()
			return ClassLocalOnly, err
		}
		changeIDs = append(changeIDs, cid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ClassLocalOnly, err
	}
	rows.Close()

	if len(changeIDs) == 0 {
		return ClassLocalOnly, ErrNotFound
	}
	classes := make([]DataClass, 0, len(changeIDs))
	for _, cid := range changeIDs {
		cls, err := s.EffectiveChangeClass(ctx, cid)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, cls)
	}
	return MaxClass(classes...), nil
}

// EffectiveExperimentClass computes max(project.data_class, EffectiveChangeClass(change_id),
// max(EffectiveCaseClass(c) for all experiment_case rows)) per D-10f.
func (s *Store) EffectiveExperimentClass(ctx context.Context, expID string) (DataClass, error) {
	var projectID, changeID string
	err := s.db.QueryRowContext(ctx,
		`SELECT project_id, change_id FROM experiment WHERE id = ?`, expID,
	).Scan(&projectID, &changeID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}

	proj, err := s.GetProject(ctx, projectID)
	if err != nil {
		return ClassLocalOnly, err
	}
	changeCls, err := s.EffectiveChangeClass(ctx, changeID)
	if err != nil {
		return ClassLocalOnly, err
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT case_id FROM experiment_case WHERE experiment_id = ?`, expID,
	)
	if err != nil {
		return ClassLocalOnly, err
	}
	var caseIDs []string
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			rows.Close()
			return ClassLocalOnly, err
		}
		caseIDs = append(caseIDs, cid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ClassLocalOnly, err
	}
	rows.Close()

	classes := make([]DataClass, 0, 2+len(caseIDs))
	classes = append(classes, proj.DataClass, changeCls)
	for _, cid := range caseIDs {
		cCls, err := s.EffectiveCaseClass(ctx, cid)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, cCls)
	}
	return MaxClass(classes...), nil
}

// EffectiveRunClass computes the D-10f class of a run:
//   - run_kind='experiment': EffectiveExperimentClass(experiment_id)
//   - run_kind IN ('exploratory','tutorial'): max(project.data_class, EffectiveVersionClass(version_id),
//     EffectiveCaseClass(case_id) if present, EffectiveScenarioClass(scenario_id) if present).
func (s *Store) EffectiveRunClass(ctx context.Context, runID string) (DataClass, error) {
	var runKind, expID, projectID, versionID, caseID, scenarioID string
	err := s.db.QueryRowContext(ctx, `
		SELECT run_kind,
		       COALESCE(experiment_id, ''),
		       COALESCE(project_id, ''),
		       COALESCE(version_id, ''),
		       COALESCE(case_id, ''),
		       COALESCE(scenario_id, '')
		FROM run
		WHERE id = ?`, runID,
	).Scan(&runKind, &expID, &projectID, &versionID, &caseID, &scenarioID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}

	if runKind == "experiment" {
		return s.EffectiveExperimentClass(ctx, expID)
	}

	proj, err := s.GetProject(ctx, projectID)
	if err != nil {
		return ClassLocalOnly, err
	}
	verCls, err := s.EffectiveVersionClass(ctx, versionID)
	if err != nil {
		return ClassLocalOnly, err
	}
	classes := []DataClass{proj.DataClass, verCls}
	if caseID != "" {
		cCls, err := s.EffectiveCaseClass(ctx, caseID)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, cCls)
	}
	if scenarioID != "" {
		scCls, err := s.EffectiveScenarioClass(ctx, scenarioID)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, scCls)
	}
	return MaxClass(classes...), nil
}

// EffectiveReviewClass computes max(project.data_class, EffectiveVersionClass(review.version_id)) per D-10f.
func (s *Store) EffectiveReviewClass(ctx context.Context, reviewID string) (DataClass, error) {
	var projectID, versionID string
	err := s.db.QueryRowContext(ctx,
		`SELECT project_id, version_id FROM review WHERE id = ?`, reviewID,
	).Scan(&projectID, &versionID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}
	proj, err := s.GetProject(ctx, projectID)
	if err != nil {
		return ClassLocalOnly, err
	}
	verCls, err := s.EffectiveVersionClass(ctx, versionID)
	if err != nil {
		return ClassLocalOnly, err
	}
	return MaxClass(proj.DataClass, verCls), nil
}

// EffectiveAnalysisClass computes EffectiveExperimentClass(analysis.experiment_id) per D-10f.
func (s *Store) EffectiveAnalysisClass(ctx context.Context, analysisID string) (DataClass, error) {
	var expID string
	err := s.db.QueryRowContext(ctx,
		`SELECT experiment_id FROM analysis WHERE id = ?`, analysisID,
	).Scan(&expID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}
	return s.EffectiveExperimentClass(ctx, expID)
}

// EffectiveClaimClass computes max(EffectiveAnalysisClass(claim.analysis_id),
// max(EffectiveExperimentClass(ce.followup_experiment_id) for all claim_events with non-null followup))
// per D-10f, preventing F-22 follow-up experiments from leaking into shareable releases/exports.
func (s *Store) EffectiveClaimClass(ctx context.Context, claimID string) (DataClass, error) {
	var analysisID string
	err := s.db.QueryRowContext(ctx,
		`SELECT analysis_id FROM claim WHERE id = ?`, claimID,
	).Scan(&analysisID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}

	anaCls, err := s.EffectiveAnalysisClass(ctx, analysisID)
	if err != nil {
		return ClassLocalOnly, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT followup_experiment_id
		FROM claim_event
		WHERE claim_id = ? AND followup_experiment_id IS NOT NULL AND followup_experiment_id != ''`,
		claimID,
	)
	if err != nil {
		return ClassLocalOnly, err
	}
	var followupIDs []string
	for rows.Next() {
		var fid string
		if err := rows.Scan(&fid); err != nil {
			rows.Close()
			return ClassLocalOnly, err
		}
		followupIDs = append(followupIDs, fid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ClassLocalOnly, err
	}
	rows.Close()

	classes := make([]DataClass, 0, 1+len(followupIDs))
	classes = append(classes, anaCls)
	for _, fid := range followupIDs {
		fCls, err := s.EffectiveExperimentClass(ctx, fid)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, fCls)
	}
	return MaxClass(classes...), nil
}

// EffectiveRuleEvidenceClass computes max(EffectiveExperimentClass(experiment_id),
// EffectiveClaimClass(claim_id) if non-null) per D-10f and Q-04.
func (s *Store) EffectiveRuleEvidenceClass(ctx context.Context, evidenceID string) (DataClass, error) {
	var expID, claimID string
	err := s.db.QueryRowContext(ctx,
		`SELECT experiment_id, COALESCE(claim_id, '') FROM rule_evidence WHERE id = ?`, evidenceID,
	).Scan(&expID, &claimID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}

	expCls, err := s.EffectiveExperimentClass(ctx, expID)
	if err != nil {
		return ClassLocalOnly, err
	}
	if claimID == "" {
		return expCls, nil
	}
	claimCls, err := s.EffectiveClaimClass(ctx, claimID)
	if err != nil {
		return ClassLocalOnly, err
	}
	return MaxClass(expCls, claimCls), nil
}

// ReleaseCitations enumerates every object cited by a release's provenance or a tutorial step export (D-10f, F-43, F-46).
type ReleaseCitations struct {
	ExperimentIDs []string `json:"experimentIds,omitempty"`
	ClaimIDs      []string `json:"claimIds,omitempty"`
	CaseIDs       []string `json:"caseIds,omitempty"`
	ScenarioIDs   []string `json:"scenarioIds,omitempty"`
	RunIDs        []string `json:"runIds,omitempty"`
}

// EffectiveReleaseClass computes max(project.data_class, EffectiveVersionClass(versionID),
// max(class of every cited experiment, claim, case, scenario, or run)) per D-10f.
// Must equal ClassShareable before F-43 GitHub publish or F-46 tutorial step export.
func (s *Store) EffectiveReleaseClass(ctx context.Context, projectID, versionID string, cited ReleaseCitations) (DataClass, error) {
	proj, err := s.GetProject(ctx, projectID)
	if err != nil {
		return ClassLocalOnly, err
	}
	verCls, err := s.EffectiveVersionClass(ctx, versionID)
	if err != nil {
		return ClassLocalOnly, err
	}

	classes := []DataClass{proj.DataClass, verCls}
	for _, id := range cited.ExperimentIDs {
		c, err := s.EffectiveExperimentClass(ctx, id)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, c)
	}
	for _, id := range cited.ClaimIDs {
		c, err := s.EffectiveClaimClass(ctx, id)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, c)
	}
	for _, id := range cited.CaseIDs {
		c, err := s.EffectiveCaseClass(ctx, id)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, c)
	}
	for _, id := range cited.ScenarioIDs {
		c, err := s.EffectiveScenarioClass(ctx, id)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, c)
	}
	for _, id := range cited.RunIDs {
		c, err := s.EffectiveRunClass(ctx, id)
		if err != nil {
			return ClassLocalOnly, err
		}
		classes = append(classes, c)
	}
	return MaxClass(classes...), nil
}

// EffectiveSavedReleaseClass computes EffectiveReleaseClass for an already-persisted release row.
func (s *Store) EffectiveSavedReleaseClass(ctx context.Context, releaseID string, cited ReleaseCitations) (DataClass, error) {
	var projectID, versionID string
	err := s.db.QueryRowContext(ctx,
		`SELECT project_id, version_id FROM release WHERE id = ?`, releaseID,
	).Scan(&projectID, &versionID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}
	return s.EffectiveReleaseClass(ctx, projectID, versionID, cited)
}

// EffectiveTutorialProgressClass computes max(EffectiveVersionClass(version_id), EffectiveRunClass(run_id)) per D-10f.
func (s *Store) EffectiveTutorialProgressClass(ctx context.Context, progressID string) (DataClass, error) {
	var versionID, runID string
	err := s.db.QueryRowContext(ctx,
		`SELECT version_id, run_id FROM tutorial_progress WHERE id = ?`, progressID,
	).Scan(&versionID, &runID)
	if errors.Is(err, sql.ErrNoRows) {
		return ClassLocalOnly, ErrNotFound
	}
	if err != nil {
		return ClassLocalOnly, err
	}
	verCls, err := s.EffectiveVersionClass(ctx, versionID)
	if err != nil {
		return ClassLocalOnly, err
	}
	runCls, err := s.EffectiveRunClass(ctx, runID)
	if err != nil {
		return ClassLocalOnly, err
	}
	return MaxClass(verCls, runCls), nil
}

// --- Cross-Project Elevation Gates (D-10f) ---

// CheckCaseClassElevation checks whether linking caseID into targetProjectID raises the effective
// data class of existing projects that already hold caseID (D-10f confirmation gate).
func (s *Store) CheckCaseClassElevation(ctx context.Context, targetProjectID, caseID string) (ClassElevationImpact, error) {
	targetProj, err := s.GetProject(ctx, targetProjectID)
	if err != nil {
		return ClassElevationImpact{}, err
	}

	currentClass, err := s.EffectiveCaseClass(ctx, caseID)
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
		FROM project_case pc
		JOIN project p ON p.id = pc.project_id
		WHERE pc.case_id = ? AND p.id != ?
		ORDER BY p.id ASC`, caseID, targetProjectID)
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
	if err := rows.Err(); err != nil {
		return ClassElevationImpact{}, err
	}
	return ClassElevationImpact{
		WouldElevate:     len(affected) > 0,
		CurrentClass:     currentClass,
		NewClass:         newClass,
		AffectedProjects: affected,
	}, nil
}

// CheckScenarioClassElevation checks whether linking scenarioID into targetProjectID raises the
// effective data class of existing projects holding scenarioID directly (project_scenario) OR
// indirectly via cases wrapping scenarioID (project_case JOIN "case").
func (s *Store) CheckScenarioClassElevation(ctx context.Context, targetProjectID, scenarioID string) (ClassElevationImpact, error) {
	targetProj, err := s.GetProject(ctx, targetProjectID)
	if err != nil {
		return ClassElevationImpact{}, err
	}

	currentClass, err := s.EffectiveScenarioClass(ctx, scenarioID)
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

	// 1. Direct scenario memberships in other projects.
	seen := make(map[string]Project)
	directRows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.data_class, p.created_at
		FROM project_scenario ps
		JOIN project p ON p.id = ps.project_id
		WHERE ps.scenario_id = ? AND p.id != ?
		ORDER BY p.id ASC`, scenarioID, targetProjectID)
	if err != nil {
		return ClassElevationImpact{}, err
	}
	for directRows.Next() {
		var p Project
		var cls string
		if err := directRows.Scan(&p.ID, &p.Name, &cls, &p.CreatedAt); err != nil {
			directRows.Close()
			return ClassElevationImpact{}, err
		}
		p.DataClass = DataClass(cls)
		seen[p.ID] = p
	}
	if err := directRows.Err(); err != nil {
		directRows.Close()
		return ClassElevationImpact{}, err
	}
	directRows.Close()

	// 2. Wrapping cases in other projects whose effective case class would rise.
	type wrapRow struct {
		caseID string
		proj   Project
	}
	wrapRows, err := s.db.QueryContext(ctx, `
		SELECT c.id, p.id, p.name, p.data_class, p.created_at
		FROM "case" c
		JOIN project_case pc ON pc.case_id = c.id
		JOIN project p ON p.id = pc.project_id
		WHERE c.scenario_id = ? AND p.id != ?
		ORDER BY p.id ASC`, scenarioID, targetProjectID)
	if err != nil {
		return ClassElevationImpact{}, err
	}
	var wraps []wrapRow
	for wrapRows.Next() {
		var wr wrapRow
		var cls string
		if err := wrapRows.Scan(&wr.caseID, &wr.proj.ID, &wr.proj.Name, &cls, &wr.proj.CreatedAt); err != nil {
			wrapRows.Close()
			return ClassElevationImpact{}, err
		}
		wr.proj.DataClass = DataClass(cls)
		wraps = append(wraps, wr)
	}
	if err := wrapRows.Err(); err != nil {
		wrapRows.Close()
		return ClassElevationImpact{}, err
	}
	wrapRows.Close()

	for _, wr := range wraps {
		if _, already := seen[wr.proj.ID]; already {
			continue
		}
		caseCls, err := s.EffectiveCaseClass(ctx, wr.caseID)
		if err != nil {
			return ClassElevationImpact{}, err
		}
		if caseCls.Rank() < newClass.Rank() {
			seen[wr.proj.ID] = wr.proj
		}
	}

	affected := make([]Project, 0, len(seen))
	for _, p := range seen {
		affected = append(affected, p)
	}
	// Deterministic order by project ID.
	for i := 0; i < len(affected); i++ {
		for j := i + 1; j < len(affected); j++ {
			if affected[j].ID < affected[i].ID {
				affected[i], affected[j] = affected[j], affected[i]
			}
		}
	}

	return ClassElevationImpact{
		WouldElevate:     len(affected) > 0,
		CurrentClass:     currentClass,
		NewClass:         newClass,
		AffectedProjects: affected,
	}, nil
}
