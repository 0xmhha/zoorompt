package store

import (
	"io/fs"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/migrations"
)

func parseCreateTables(sqlText string) map[string][]string {
	reTable := regexp.MustCompile(`(?is)CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+"?([a-z_]+)"?\s*\((.*?)\);`)
	out := make(map[string][]string)
	for _, m := range reTable.FindAllStringSubmatch(sqlText, -1) {
		tbl := m[1]
		body := m[2]
		var cols []string
		for _, rawLine := range strings.Split(body, "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "--") {
				continue
			}
			upper := strings.ToUpper(line)
			if strings.HasPrefix(upper, "PRIMARY KEY") ||
				strings.HasPrefix(upper, "FOREIGN KEY") ||
				strings.HasPrefix(upper, "CHECK ") ||
				strings.HasPrefix(upper, "CHECK(") ||
				strings.HasPrefix(upper, "UNIQUE") ||
				strings.HasPrefix(upper, "(") ||
				strings.HasPrefix(upper, ")") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			col := strings.Trim(fields[0], `"`)
			cols = append(cols, col)
		}
		sort.Strings(cols)
		out[tbl] = cols
	}
	return out
}

func readAllMigrations(t *testing.T, fsys fs.FS, pattern string) string {
	t.Helper()
	files, err := fs.Glob(fsys, pattern)
	if err != nil {
		t.Fatalf("glob %s: %v", pattern, err)
	}
	sort.Strings(files)
	var sb strings.Builder
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		sb.Write(raw)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func TestSQLiteAndPostgresMigrationParity(t *testing.T) {
	sqRaw := readAllMigrations(t, migrations.SQLite, "sqlite/*.sql")
	pgRaw := readAllMigrations(t, migrations.Postgres, "postgres/*.sql")

	sqTables := parseCreateTables(sqRaw)
	pgTables := parseCreateTables(pgRaw)

	const wantTables = 43
	const wantRLSTables = 42

	if len(sqTables) != wantTables {
		t.Fatalf("expected %d SQLite tables, got %d", wantTables, len(sqTables))
	}
	if len(pgTables) != wantTables {
		t.Fatalf("expected %d Postgres tables, got %d", wantTables, len(pgTables))
	}

	for tbl, sqCols := range sqTables {
		pgCols, ok := pgTables[tbl]
		if !ok {
			t.Fatalf("table %q exists in SQLite but missing in Postgres", tbl)
		}
		if !reflect.DeepEqual(sqCols, pgCols) {
			t.Fatalf("column mismatch on table %q:\n  sqlite:   %v\n  postgres: %v", tbl, sqCols, pgCols)
		}
	}

	// Verify Postgres enables Row Level Security on all 42 synced tables (all except machine-local audit).
	reRLS := regexp.MustCompile(`(?i)ALTER\s+TABLE\s+"?([a-z_]+)"?\s+ENABLE\s+ROW\s+LEVEL\s+SECURITY;`)
	rlsSet := make(map[string]bool)
	for _, m := range reRLS.FindAllStringSubmatch(pgRaw, -1) {
		rlsSet[m[1]] = true
	}
	if len(rlsSet) != wantRLSTables {
		t.Fatalf("expected %d Postgres RLS tables (%d minus audit), got %d", wantRLSTables, wantTables, len(rlsSet))
	}
	if rlsSet["audit"] {
		t.Fatalf("machine-local audit table must not be in synced RLS set")
	}
	for tbl := range pgTables {
		if tbl == "audit" {
			continue
		}
		if !rlsSet[tbl] {
			t.Fatalf("synced table %q missing ENABLE ROW LEVEL SECURITY in postgres migration", tbl)
		}
	}

	// Verify SQLite has BEFORE UPDATE immutability trigger on all 43 tables (N-04, D-18).
	reTrg := regexp.MustCompile(`(?i)CREATE\s+TRIGGER\s+IF\s+NOT\s+EXISTS\s+trg_no_update_[a-z_]+\s+BEFORE\s+UPDATE\s+ON\s+"?([a-z_]+)"?`)
	trgSet := make(map[string]bool)
	for _, m := range reTrg.FindAllStringSubmatch(sqRaw, -1) {
		trgSet[m[1]] = true
	}
	if len(trgSet) != wantTables {
		t.Fatalf("expected %d SQLite BEFORE UPDATE triggers, got %d", wantTables, len(trgSet))
	}

	// Verify Postgres 001 trigger loop safely quotes reserved keyword "case" without producing trg_no_update_"case" (QA1-B01).
	if strings.Contains(pgRaw, "trg_no_update_%I") {
		t.Fatalf("postgres migration must not use trg_no_update_%%I (produces invalid trg_no_update_\"case\" on reserved table name)")
	}
	if !strings.Contains(pgRaw, "'trg_no_update_' || tbl") {
		t.Fatalf("postgres migration must construct trigger identifier as 'trg_no_update_' || tbl")
	}

	// Verify 1:1 mirrored migration file names between sqlite/ and postgres/.
	sqFiles, err := fs.Glob(migrations.SQLite, "sqlite/*.sql")
	if err != nil {
		t.Fatalf("glob sqlite migrations: %v", err)
	}
	pgFiles, err := fs.Glob(migrations.Postgres, "postgres/*.sql")
	if err != nil {
		t.Fatalf("glob postgres migrations: %v", err)
	}
	sort.Strings(sqFiles)
	sort.Strings(pgFiles)
	if len(sqFiles) != len(pgFiles) {
		t.Fatalf("migration file count mismatch: sqlite=%v postgres=%v", sqFiles, pgFiles)
	}
	for i := range sqFiles {
		sqBase := strings.TrimPrefix(sqFiles[i], "sqlite/")
		pgBase := strings.TrimPrefix(pgFiles[i], "postgres/")
		if sqBase != pgBase {
			t.Fatalf("migration file numbering mismatch at index %d: sqlite=%q postgres=%q", i, sqBase, pgBase)
		}
	}

	// Verify Postgres migrations define explicit append-only CREATE POLICY (FOR SELECT + FOR INSERT,
	// ZERO FOR UPDATE / FOR DELETE / FOR ALL) covering all 42 RLS-enabled tables (F-27, D-07, N-04).
	pgCode := stripSQLComments(pgRaw)
	reSelectPolicy := regexp.MustCompile(`(?i)CREATE\s+POLICY\s+zoorompt_owner_select\s+ON\s+%I\s+FOR\s+SELECT\s+TO\s+CURRENT_USER\s+USING\s*\(\s*true\s*\)`)
	reInsertPolicy := regexp.MustCompile(`(?i)CREATE\s+POLICY\s+zoorompt_owner_insert\s+ON\s+%I\s+FOR\s+INSERT\s+TO\s+CURRENT_USER\s+WITH\s+CHECK\s*\(\s*true\s*\)`)
	if !reSelectPolicy.MatchString(pgCode) {
		t.Fatalf("postgres migrations missing CREATE POLICY zoorompt_owner_select FOR SELECT TO CURRENT_USER USING (true)")
	}
	if !reInsertPolicy.MatchString(pgCode) {
		t.Fatalf("postgres migrations missing CREATE POLICY zoorompt_owner_insert FOR INSERT TO CURRENT_USER WITH CHECK (true)")
	}

	reForbiddenPolicy := regexp.MustCompile(`(?i)CREATE\s+POLICY\s+[^;]*\bFOR\s+(UPDATE|DELETE|ALL)\b`)
	if m := reForbiddenPolicy.FindString(pgCode); m != "" {
		t.Fatalf("N-04 VIOLATION: forbidden mutating/deleting RLS policy in postgres migrations: %s", m)
	}

	policyTables := parseAllPolicyLoopTables(t, migrations.Postgres, "postgres/*.sql", reSelectPolicy, reInsertPolicy)
	if len(policyTables) != wantRLSTables {
		t.Fatalf("expected %d RLS policy tables across postgres/*.sql, got %d", wantRLSTables, len(policyTables))
	}
	if policyTables["audit"] {
		t.Fatalf("machine-local audit table must not have cloud RLS policies")
	}
	if !reflect.DeepEqual(policyTables, rlsSet) {
		t.Fatalf("RLS policy table set across postgres/*.sql does not match ENABLE ROW LEVEL SECURITY table set:\n  policies: %v\n  rls:      %v", policyTables, rlsSet)
	}
}

func stripSQLComments(sqlText string) string {
	var sb strings.Builder
	for _, line := range strings.Split(sqlText, "\n") {
		if idx := strings.Index(line, "--"); idx >= 0 {
			line = line[:idx]
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func parseAllPolicyLoopTables(t *testing.T, fsys fs.FS, pattern string, reSelect, reInsert *regexp.Regexp) map[string]bool {
	t.Helper()
	files, err := fs.Glob(fsys, pattern)
	if err != nil {
		t.Fatalf("glob %s: %v", pattern, err)
	}
	sort.Strings(files)

	reDoBlock := regexp.MustCompile(`(?is)DO\s+\$\$(.*?)\$\$;`)
	reArr := regexp.MustCompile(`(?is)FOREACH\s+tbl\s+IN\s+ARRAY\s+ARRAY\s*\[(.*?)\]`)
	reItem := regexp.MustCompile(`'([a-z_]+)'`)

	out := make(map[string]bool)
	for _, filePath := range files {
		raw, err := fs.ReadFile(fsys, filePath)
		if err != nil {
			t.Fatalf("read %s: %v", filePath, err)
		}
		code := stripSQLComments(string(raw))
		for _, bm := range reDoBlock.FindAllStringSubmatch(code, -1) {
			block := bm[1]
			if !strings.Contains(strings.ToUpper(block), "CREATE POLICY") {
				continue
			}
			if !reSelect.MatchString(block) || !reInsert.MatchString(block) {
				t.Fatalf("%s policy DO block missing required SELECT/INSERT owner policies", filePath)
			}
			m := reArr.FindStringSubmatch(block)
			if len(m) < 2 {
				t.Fatalf("%s policy DO block missing FOREACH tbl IN ARRAY ARRAY[...] loop", filePath)
			}
			for _, im := range reItem.FindAllStringSubmatch(m[1], -1) {
				if out[im[1]] {
					t.Fatalf("duplicate table %q across postgres RLS policy loops (seen again in %s)", im[1], filePath)
				}
				out[im[1]] = true
			}
		}
	}
	return out
}
