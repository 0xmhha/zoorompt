package review

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	reSQLReviewTable        = regexp.MustCompile(`(?i)\b(FROM|JOIN|INTO|TABLE|UPDATE|DELETE\s+FROM)\s+["'` + "`" + `]?review["'` + "`" + `]?(\s|$|[,;(])`)
	reSQLReviewFindingTable = regexp.MustCompile(`(?i)\breview_finding\b`)
	reSQLUpdateStmt         = regexp.MustCompile(`(?i)\bUPDATE\s+["'` + "`" + `]?[a-z_][a-z0-9_]*["'` + "`" + `]?\s+SET\b`)
)

var forbiddenRunnerReviewSelectors = map[string]bool{
	"FindCachedReview":     true,
	"SaveReview":           true,
	"GetReviewFindings":    true,
	"ListProjectReviews":   true,
	"EffectiveReviewClass": true,
}

// TestReviewIsolationAST enforces F-18 compile-time & AST isolation invariants:
//  1. Every non-test .go file in ../runners/ (and ../engine/ if present) has ZERO imports
//     of internal/review, ZERO SQL references to review or review_finding tables, and ZERO
//     calls to review store DAO methods.
//  2. Every non-test .go file in internal/review has ZERO imports of internal/runners,
//     internal/engine, or internal/api, and ZERO SQL UPDATE statements (N-04, D-18).
func TestReviewIsolationAST(t *testing.T) {
	t.Run("runners_never_import_review_or_query_review_tables", func(t *testing.T) {
		runnersDir := filepath.Join("..", "runners")
		parsed := checkPackageNoReviewAccess(t, runnersDir)
		if parsed == 0 {
			t.Fatalf("expected non-test .go files in %s, found 0", runnersDir)
		}
	})

	t.Run("engine_never_imports_review_or_queries_review_tables", func(t *testing.T) {
		engineDir := filepath.Join("..", "engine")
		if _, err := os.Stat(engineDir); os.IsNotExist(err) {
			t.Logf("internal/engine not yet created (scheduled for Wave 2.3); skipping until present")
			return
		}
		checkPackageNoReviewAccess(t, engineDir)
	})

	t.Run("review_never_imports_runners_engine_api_and_zero_sql_updates", func(t *testing.T) {
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatalf("read internal/review dir: %v", err)
		}
		fset := token.NewFileSet()
		parsedCount := 0
		forbiddenImports := []string{
			"/internal/runners",
			"/internal/engine",
			"/internal/api",
		}

		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, ent.Name(), nil, parser.AllErrors)
			if err != nil {
				t.Fatalf("parse %s: %v", ent.Name(), err)
			}
			parsedCount++

			for _, imp := range f.Imports {
				impPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("unquote import in %s: %v", ent.Name(), err)
				}
				for _, bad := range forbiddenImports {
					if strings.HasSuffix(impPath, bad) || strings.Contains(impPath, bad+"/") {
						t.Errorf("F-18 VIOLATION: %s imports forbidden package %q", ent.Name(), impPath)
					}
				}
			}

			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				if reSQLUpdateStmt.MatchString(val) {
					pos := fset.Position(lit.Pos())
					t.Errorf("N-04/D-18 VIOLATION: SQL UPDATE literal found in %s:%d: %q", pos.Filename, pos.Line, val)
				}
				return true
			})
		}

		if parsedCount == 0 {
			t.Fatalf("expected non-test .go files in internal/review, found 0")
		}
	})
}

func checkPackageNoReviewAccess(t *testing.T, dir string) int {
	t.Helper()
	fset := token.NewFileSet()
	parsedCount := 0

	err := filepath.WalkDir(dir, func(fullPath string, ent os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, fullPath, nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("parse %s: %v", fullPath, err)
		}
		parsedCount++

		for _, imp := range f.Imports {
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("unquote import in %s: %v", fullPath, err)
			}
			if impPath == "github.com/0xmhha/zoorompt/internal/review" ||
				strings.HasSuffix(impPath, "/internal/review") ||
				strings.Contains(impPath, "/internal/review/") {
				t.Errorf("F-18 VIOLATION: %s imports internal/review (%q)", fullPath, impPath)
			}
		}

		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(node.Value)
				if err != nil {
					return true
				}
				if reSQLReviewFindingTable.MatchString(val) {
					pos := fset.Position(node.Pos())
					t.Errorf("F-18 VIOLATION: %s:%d references review_finding table in string literal: %q", pos.Filename, pos.Line, val)
				}
				if reSQLReviewTable.MatchString(val) {
					pos := fset.Position(node.Pos())
					t.Errorf("F-18 VIOLATION: %s:%d references review SQL table in string literal: %q", pos.Filename, pos.Line, val)
				}
			case *ast.SelectorExpr:
				if forbiddenRunnerReviewSelectors[node.Sel.Name] {
					pos := fset.Position(node.Pos())
					t.Errorf("F-18 VIOLATION: %s:%d accesses review store method %q", pos.Filename, pos.Line, node.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk dir %s: %v", dir, err)
	}
	return parsedCount
}
