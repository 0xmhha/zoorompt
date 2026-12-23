-- zoorompt Postgres migration 003: append-only owner RLS policies (F-27, D-07, N-04).
-- Defines explicit authenticated-owner (zoorompt_authenticated_owner) RLS policies across
-- all 39 RLS-enabled synced tables (excludes machine-local `audit`).
-- Strictly append-only (N-04, D-18): ONLY SELECT and INSERT policies are granted;
-- mutations and deletions remain denied by RLS alongside BEFORE UPDATE triggers.

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'project', 'prompt_version', 'project_prompt', 'scenario', 'project_scenario',
        'case', 'project_case', 'version_lineage', 'version_floor', 'change',
        'sentence', 'change_unit', 'environment', 'experiment', 'experiment_event',
        'experiment_case', 'run', 'run_artifact', 'run_context_turn', 'trace_step',
        'grader_result', 'behaviour_event', 'verdict', 'vote', 'guide_entry',
        'guide_set', 'review', 'review_finding', 'lens', 'analysis',
        'claim', 'claim_event', 'rule_evidence', 'plugin', 'plugin_event',
        'plugin_review', 'release', 'deployment_smoke_test', 'tutorial_progress'
    ]
    LOOP
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_select ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_select ON %I FOR SELECT TO CURRENT_USER USING (true)', tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_insert ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_insert ON %I FOR INSERT TO CURRENT_USER WITH CHECK (true)', tbl);
    END LOOP;
END $$;
