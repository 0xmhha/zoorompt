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

	const wantTables = 40
	const wantRLSTables = 39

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

	// Verify Postgres enables Row Level Security on all 39 synced tables (all except machine-local audit).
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

	// Verify SQLite has BEFORE UPDATE immutability trigger on all 40 tables (N-04, D-18).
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
}
