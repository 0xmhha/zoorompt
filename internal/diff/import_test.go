package diff

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestImportPath_ContentAddressingAndByteSensitivity(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	proj, err := st.CreateProject(ctx, "test-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	dir1 := t.TempDir()
	lfContent := []byte("---\nname: demo-skill\ndescription: Demo skill.\n---\n\nLine one.\nLine two.\n")
	if err := os.WriteFile(filepath.Join(dir1, "SKILL.md"), lfContent, 0o644); err != nil {
		t.Fatal(err)
	}

	// Import 1.
	rep1, err := ImportPath(ctx, st, proj.ID, dir1, "", "v1", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath 1: %v", err)
	}
	if rep1.Kind != KindSkill {
		t.Fatalf("expected kind=%q, got %q", KindSkill, rep1.Kind)
	}
	if len(rep1.Diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics for valid skill, got %+v", rep1.Diagnostics)
	}
	if rep1.VersionID != rep1.ManifestBlob {
		t.Fatalf("expected VersionID == ManifestBlob, got %s vs %s", rep1.VersionID, rep1.ManifestBlob)
	}

	// Import identical bytes from another directory -> identical SHA-256 VersionID.
	dir1Copy := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir1Copy, "SKILL.md"), lfContent, 0o644); err != nil {
		t.Fatal(err)
	}
	rep1Copy, err := ImportPath(ctx, st, proj.ID, dir1Copy, rep1.VersionID, "v1-reimport", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath copy: %v", err)
	}
	if rep1Copy.VersionID != rep1.VersionID {
		t.Fatalf("identical bytes must yield identical VersionID: %s != %s", rep1Copy.VersionID, rep1.VersionID)
	}

	// 1-byte difference -> new VersionID.
	dir1Byte := t.TempDir()
	oneByteDiff := append(append([]byte{}, lfContent...), ' ')
	if err := os.WriteFile(filepath.Join(dir1Byte, "SKILL.md"), oneByteDiff, 0o644); err != nil {
		t.Fatal(err)
	}
	rep1Byte, err := ImportPath(ctx, st, proj.ID, dir1Byte, rep1.VersionID, "v1-1byte", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath 1-byte: %v", err)
	}
	if rep1Byte.VersionID == rep1.VersionID {
		t.Fatalf("1-byte difference must produce a new VersionID")
	}

	// CRLF vs LF -> MUST NOT normalize CRLF; must produce a distinct VersionID and preserve exact bytes.
	dirCRLF := t.TempDir()
	crlfContent := bytes.ReplaceAll(lfContent, []byte("\n"), []byte("\r\n"))
	if err := os.WriteFile(filepath.Join(dirCRLF, "SKILL.md"), crlfContent, 0o644); err != nil {
		t.Fatal(err)
	}
	repCRLF, err := ImportPath(ctx, st, proj.ID, dirCRLF, rep1.VersionID, "v1-crlf", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath CRLF: %v", err)
	}
	if repCRLF.VersionID == rep1.VersionID {
		t.Fatalf("CRLF difference must produce a distinct VersionID (no line-ending normalization)")
	}

	// ReadVersionFiles preserves exact raw CRLF bytes.
	gotFiles, gotEntries, err := ReadVersionFiles(st, repCRLF.ManifestBlob)
	if err != nil {
		t.Fatalf("ReadVersionFiles: %v", err)
	}
	if len(gotEntries) != 1 || gotEntries[0].Path != "SKILL.md" || gotEntries[0].Size != int64(len(crlfContent)) {
		t.Fatalf("unexpected ReadVersionFiles entries: %+v", gotEntries)
	}
	if !bytes.Equal(gotFiles["SKILL.md"], crlfContent) {
		t.Fatalf("ReadVersionFiles did not preserve exact raw CRLF bytes")
	}

	// Single-file import sets kind = "file" and verifies lineage persisted.
	singleFile := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(singleFile, []byte("Be concise.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repSingle, err := ImportPath(ctx, st, proj.ID, singleFile, "", "single", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath single file: %v", err)
	}
	if repSingle.Kind != KindFile {
		t.Fatalf("expected kind=%q for single file, got %q", KindFile, repSingle.Kind)
	}
	if len(repSingle.Entries) != 1 || repSingle.Entries[0].Path != "prompt.md" {
		t.Fatalf("unexpected single-file entries: %+v", repSingle.Entries)
	}

	lineage, err := st.GetVersionLineage(ctx, proj.ID)
	if err != nil {
		t.Fatalf("GetVersionLineage: %v", err)
	}
	if len(lineage) != 5 {
		t.Fatalf("expected 5 lineage entries, got %d", len(lineage))
	}
}

func TestImportPath_ExcludesGitDSStoreAndPrivateUnread(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	proj, err := st.CreateProject(ctx, "excl-proj", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	skillMD := []byte("---\nname: excl-skill\ndescription: Tests exclusions.\n---\n\nSee `resources/helper.py`.\n")
	helperPy := []byte("print('ok')\n")
	secretPayload := []byte("TOP-SECRET-PII-DO-NOT-STORE")

	mustWrite := func(rel string, data []byte, mode os.FileMode) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, mode); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("SKILL.md", skillMD, 0o644)
	mustWrite("resources/helper.py", helperPy, 0o755)
	mustWrite(".git/HEAD", []byte("ref: refs/heads/main\n"), 0o644)
	mustWrite(".DS_Store", []byte("finder-junk"), 0o644)
	mustWrite("private/customers.csv", secretPayload, 0o600)
	mustWrite("nested/private/keys.txt", secretPayload, 0o600)

	rep, err := ImportPath(ctx, st, proj.ID, dir, "", "v1", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath: %v", err)
	}

	// Only SKILL.md and resources/helper.py should be in Entries (sorted by path).
	if len(rep.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %+v", rep.Entries)
	}
	if rep.Entries[0].Path != "SKILL.md" || rep.Entries[0].Mode != "0644" {
		t.Fatalf("unexpected entry 0: %+v", rep.Entries[0])
	}
	if rep.Entries[1].Path != "resources/helper.py" || rep.Entries[1].Mode != "0755" {
		t.Fatalf("unexpected entry 1: %+v", rep.Entries[1])
	}

	// Verify ExcludedPaths lists .DS_Store, .git/, nested/private/, private/.
	wantExcluded := map[string]bool{
		".DS_Store":       false,
		".git/":           false,
		"private/":        false,
		"nested/private/": false,
	}
	for _, p := range rep.ExcludedPaths {
		if _, ok := wantExcluded[p]; ok {
			wantExcluded[p] = true
		}
	}
	for k, seen := range wantExcluded {
		if !seen {
			t.Fatalf("expected %q in ExcludedPaths, got %v", k, rep.ExcludedPaths)
		}
	}

	// Verify secretPayload was NEVER stored in CAS blobs.
	if st.Blobs().Exists(store.HashBytes(secretPayload)) {
		t.Fatalf("private/ content must never be stored in CAS")
	}

	// Verify F-37 reported PRIVATE_PATH_EXCLUDED warnings (and zero errors).
	var privWarnings int
	for _, d := range rep.Diagnostics {
		if d.Severity == DiagError {
			t.Fatalf("unexpected error diagnostic: %+v", d)
		}
		if d.Code == "PRIVATE_PATH_EXCLUDED" && d.Severity == DiagWarning {
			privWarnings++
		}
	}
	if privWarnings != 2 {
		t.Fatalf("expected 2 PRIVATE_PATH_EXCLUDED warnings, got %d (%+v)", privWarnings, rep.Diagnostics)
	}
}

func TestImportPath_SymlinkEscapeAndPrivateSmugglingBlocked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test requires unix")
	}
	ctx := context.Background()
	st := openTestStore(t)
	proj, err := st.CreateProject(ctx, "sec-proj", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Symlink escaping outside version root -> blocked with osx.ErrPathTraversal.
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("secret outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	skillDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: s\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(skillDir, "leak.md")); err != nil {
		t.Fatal(err)
	}

	_, err = ImportPath(ctx, st, proj.ID, skillDir, "", "escape", OriginImport, false)
	if !errors.Is(err, osx.ErrPathTraversal) {
		t.Fatalf("expected osx.ErrPathTraversal for symlink escape, got %v", err)
	}

	// 2. Symlink smuggling a file from private/ under a public name -> blocked with osx.ErrPrivatePathRefused.
	smuggleDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(smuggleDir, "private"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(smuggleDir, "private", "secret.txt"), []byte("pii"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(smuggleDir, "SKILL.md"), []byte("---\nname: s\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(smuggleDir, "private", "secret.txt"), filepath.Join(smuggleDir, "innocent.txt")); err != nil {
		t.Fatal(err)
	}

	_, err = ImportPath(ctx, st, proj.ID, smuggleDir, "", "smuggle", OriginImport, false)
	if !errors.Is(err, osx.ErrPrivatePathRefused) {
		t.Fatalf("expected osx.ErrPrivatePathRefused for symlink into private/, got %v", err)
	}

	// 3. Direct import of a private/ directory is refused.
	_, err = ImportPath(ctx, st, proj.ID, filepath.Join(smuggleDir, "private"), "", "direct-private", OriginImport, false)
	if !errors.Is(err, osx.ErrPrivatePathRefused) {
		t.Fatalf("expected osx.ErrPrivatePathRefused for direct private/ dir import, got %v", err)
	}

	// 4. Symlinked directory inside skill root pointing outside -> blocked.
	dirSymSkill := t.TempDir()
	if err := os.Symlink(outsideDir, filepath.Join(dirSymSkill, "sub")); err != nil {
		t.Fatal(err)
	}
	_, err = ImportPath(ctx, st, proj.ID, dirSymSkill, "", "dir-escape", OriginImport, false)
	if !errors.Is(err, osx.ErrPathTraversal) {
		t.Fatalf("expected osx.ErrPathTraversal for escaped directory symlink, got %v", err)
	}

	// 5. Safe internal symlink to a regular non-private file inside skill root is allowed.
	safeSymDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(safeSymDir, "SKILL.md"), []byte("---\nname: safe\ndescription: ok\n---\n\nSee `alias.txt`.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(safeSymDir, "real.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(safeSymDir, "real.txt"), filepath.Join(safeSymDir, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	repSafe, err := ImportPath(ctx, st, proj.ID, safeSymDir, "", "safe-sym", OriginImport, false)
	if err != nil {
		t.Fatalf("expected safe internal symlink to succeed, got %v", err)
	}
	if len(repSafe.Entries) != 3 {
		t.Fatalf("expected 3 entries including internal symlink, got %+v", repSafe.Entries)
	}

	// 6. Single-file symlink pointing outside parent directory -> blocked.
	singleEscapeLink := filepath.Join(t.TempDir(), "escape-single.md")
	if err := os.Symlink(outsideFile, singleEscapeLink); err != nil {
		t.Fatal(err)
	}
	_, err = ImportPath(ctx, st, proj.ID, singleEscapeLink, "", "single-escape", OriginImport, false)
	if !errors.Is(err, osx.ErrPathTraversal) {
		t.Fatalf("expected osx.ErrPathTraversal for single-file symlink escape, got %v", err)
	}
}

func TestImport_D10fClassElevationConfirmationGate(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	projShare, err := st.CreateProject(ctx, "public-proj", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	projLocal, err := st.CreateProject(ctx, "secret-proj", store.ClassLocalOnly)
	if err != nil {
		t.Fatal(err)
	}

	files := map[string][]byte{
		"SKILL.md": []byte("---\nname: shared-skill\ndescription: Shared across projects.\n---\n\nAlways verify outputs.\n"),
	}

	// Step 1: Import into shareable project.
	repA, err := ImportInlineFiles(ctx, st, projShare.ID, KindSkill, files, "", "v1", OriginImport, "", false)
	if err != nil {
		t.Fatalf("ImportInlineFiles shareable: %v", err)
	}
	cls, err := st.EffectiveVersionClass(ctx, repA.VersionID)
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("expected initial effective class shareable, got %v (err=%v)", cls, err)
	}

	// Step 2: Import identical content into local-only project with confirmElevation=false.
	// MUST return ErrClassElevationConfirmRequired, populate ElevationImpact, and perform ZERO DB mutations.
	repBlocked, err := ImportInlineFiles(ctx, st, projLocal.ID, KindSkill, files, "", "reused", OriginImport, "", false)
	if !errors.Is(err, ErrClassElevationConfirmRequired) {
		t.Fatalf("expected ErrClassElevationConfirmRequired, got %v", err)
	}
	if !repBlocked.ElevationImpact.WouldElevate {
		t.Fatalf("expected ElevationImpact.WouldElevate=true")
	}
	if repBlocked.ElevationImpact.CurrentClass != store.ClassShareable || repBlocked.ElevationImpact.NewClass != store.ClassLocalOnly {
		t.Fatalf("unexpected class transition: %+v", repBlocked.ElevationImpact)
	}
	if len(repBlocked.ElevationImpact.AffectedProjects) != 1 || repBlocked.ElevationImpact.AffectedProjects[0].ID != projShare.ID {
		t.Fatalf("expected affected project %s, got %+v", projShare.ID, repBlocked.ElevationImpact.AffectedProjects)
	}

	// Verify ZERO DB mutation occurred on rejection!
	clsAfterReject, err := st.EffectiveVersionClass(ctx, repA.VersionID)
	if err != nil || clsAfterReject != store.ClassShareable {
		t.Fatalf("DB was mutated despite elevation rejection: effective class=%v err=%v", clsAfterReject, err)
	}
	localVers, err := st.ListProjectVersions(ctx, projLocal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(localVers) != 0 {
		t.Fatalf("expected 0 versions in local project before confirmation, got %d", len(localVers))
	}
	localLineage, err := st.GetVersionLineage(ctx, projLocal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(localLineage) != 0 {
		t.Fatalf("expected 0 lineage edges in local project before confirmation, got %d", len(localLineage))
	}

	// Step 3: Retry with confirmElevation=true -> succeeds and raises effective class to local-only.
	repConfirmed, err := ImportInlineFiles(ctx, st, projLocal.ID, KindSkill, files, "", "reused-confirmed", OriginImport, "", true)
	if err != nil {
		t.Fatalf("ImportInlineFiles confirmed: %v", err)
	}
	if repConfirmed.VersionID != repA.VersionID {
		t.Fatalf("expected same content-addressed VersionID, got %s vs %s", repConfirmed.VersionID, repA.VersionID)
	}
	clsAfterConfirm, err := st.EffectiveVersionClass(ctx, repA.VersionID)
	if err != nil || clsAfterConfirm != store.ClassLocalOnly {
		t.Fatalf("expected effective class local-only after confirmation, got %v (err=%v)", clsAfterConfirm, err)
	}
}

func TestValidateSkillStructure_F37ZeroCostChecks(t *testing.T) {
	// 1. Golden fixture v1/SKILL.md passes with zero diagnostics (no false positives on `report.html`, `pip install`, or URLs).
	v1Raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "diff", "v1", "SKILL.md"))
	if err != nil {
		t.Fatalf("read golden v1 SKILL.md: %v", err)
	}
	diags := ValidateSkillStructure(map[string][]byte{"SKILL.md": v1Raw}, nil)
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for golden v1/SKILL.md, got %+v", diags)
	}

	// 2. Invalid YAML frontmatter.
	badYAML := map[string][]byte{
		"SKILL.md": []byte("---\nname: [unclosed\n---\n\nBody.\n"),
	}
	diags = ValidateSkillStructure(badYAML, nil)
	if !hasDiagCode(diags, "FRONTMATTER_INVALID_YAML", DiagError) {
		t.Fatalf("expected FRONTMATTER_INVALID_YAML, got %+v", diags)
	}

	// 3. Missing name and empty description.
	missingFields := map[string][]byte{
		"SKILL.md": []byte("---\ndescription: \"   \"\n---\n\nBody.\n"),
	}
	diags = ValidateSkillStructure(missingFields, nil)
	if !hasDiagCode(diags, "FRONTMATTER_MISSING_NAME", DiagError) {
		t.Fatalf("expected FRONTMATTER_MISSING_NAME, got %+v", diags)
	}
	if !hasDiagCode(diags, "FRONTMATTER_MISSING_DESCRIPTION", DiagError) {
		t.Fatalf("expected FRONTMATTER_MISSING_DESCRIPTION, got %+v", diags)
	}

	// 4. Missing frontmatter entirely and unclosed frontmatter and valid CRLF frontmatter.
	noFM := map[string][]byte{
		"SKILL.md": []byte("# Plain markdown without frontmatter\n"),
	}
	diags = ValidateSkillStructure(noFM, nil)
	if !hasDiagCode(diags, "FRONTMATTER_MISSING", DiagError) {
		t.Fatalf("expected FRONTMATTER_MISSING, got %+v", diags)
	}
	unclosedFM := map[string][]byte{
		"SKILL.md": []byte("---\nname: x\ndescription: y\n# missing closing fence\n"),
	}
	diags = ValidateSkillStructure(unclosedFM, nil)
	if !hasDiagCode(diags, "FRONTMATTER_UNCLOSED", DiagError) {
		t.Fatalf("expected FRONTMATTER_UNCLOSED, got %+v", diags)
	}
	crlfFM := map[string][]byte{
		"skills/chart/SKILL.md": []byte("---\r\nname: crlf-skill\r\ndescription: Valid CRLF.\r\n---\r\n\r\nSee [guide](docs/guide.md#usage \"Usage Guide\").\r\n"),
		"skills/chart/docs/guide.md": []byte("# Usage\r\n"),
	}
	diags = ValidateSkillStructure(crlfFM, nil)
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid nested CRLF skill, got %+v", diags)
	}

	// 5. Markdown links, backticked relative paths, traversal, fenced code ignore, and private warnings.
	refFiles := map[string][]byte{
		"SKILL.md": []byte(strings.Join([]string{
			"---",
			"name: ref-skill",
			"description: Checks relative references.",
			"---",
			"",
			"Valid link: [guide](docs/guide.md) and external [site](https://example.com/a.md) and [sec](#notes).",
			"Missing link: [broken](docs/missing.md).",
			"Valid resource: `resources/template.html`.",
			"Missing resource: `resources/absent.html`.",
			"Traversal link: [escape](../outside.md).",
			"Private ref: `private/secret.csv`.",
			"Non-path prose slashes: `A/B`, `application/json`, `system/init`, `report.html`.",
			"```bash",
			"cat `resources/inside_code_fence_ignored.txt`",
			"```",
		}, "\n")),
		"docs/guide.md":           []byte("# Guide\n"),
		"resources/template.html": []byte("<html></html>\n"),
	}
	diags = ValidateSkillStructure(refFiles, []string{"private/secret.csv", ".git/"})

	// Expect exactly:
	// - PRIVATE_PATH_EXCLUDED (warning) for private/secret.csv (NOT for .git/)
	// - MISSING_REFERENCED_FILE (error) for docs/missing.md
	// - MISSING_REFERENCED_FILE (error) for resources/absent.html
	// - REF_PATH_TRAVERSAL (error) for ../outside.md
	// - REF_PRIVATE_PATH (warning) for private/secret.csv
	if !hasDiagCode(diags, "PRIVATE_PATH_EXCLUDED", DiagWarning) {
		t.Fatalf("missing PRIVATE_PATH_EXCLUDED: %+v", diags)
	}
	if !hasDiagCode(diags, "REF_PATH_TRAVERSAL", DiagError) {
		t.Fatalf("missing REF_PATH_TRAVERSAL: %+v", diags)
	}
	if !hasDiagCode(diags, "REF_PRIVATE_PATH", DiagWarning) {
		t.Fatalf("missing REF_PRIVATE_PATH: %+v", diags)
	}
	missingCount := 0
	for _, d := range diags {
		if d.Code == "MISSING_REFERENCED_FILE" {
			missingCount++
			if !strings.Contains(d.Message, "docs/missing.md") && !strings.Contains(d.Message, "resources/absent.html") {
				t.Fatalf("unexpected false-positive MISSING_REFERENCED_FILE: %+v", d)
			}
		}
		if strings.Contains(d.File, ".git") {
			t.Fatalf(".git should not emit PRIVATE_PATH_EXCLUDED: %+v", d)
		}
	}
	if missingCount != 2 {
		t.Fatalf("expected exactly 2 MISSING_REFERENCED_FILE diagnostics, got %d (%+v)", missingCount, diags)
	}
}

func TestImportInlineFiles_TraversalAndPluginKind(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	proj, err := st.CreateProject(ctx, "inline-proj", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}

	// Reject traversal paths.
	_, err = ImportInlineFiles(ctx, st, proj.ID, "", map[string][]byte{"../evil.md": []byte("x")}, "", "bad", OriginEdit, "", false)
	if !errors.Is(err, osx.ErrPathTraversal) {
		t.Fatalf("expected osx.ErrPathTraversal, got %v", err)
	}
	_, err = ImportInlineFiles(ctx, st, proj.ID, "", map[string][]byte{"/etc/passwd": []byte("x")}, "", "bad", OriginEdit, "", false)
	if !errors.Is(err, osx.ErrPathTraversal) {
		t.Fatalf("expected osx.ErrPathTraversal for absolute path, got %v", err)
	}

	// Plugin kind inference & inline private exclusion.
	rep, err := ImportInlineFiles(ctx, st, proj.ID, "", map[string][]byte{
		".claude-plugin/plugin.json": []byte(`{"name":"demo"}`),
		"private/local.env":          []byte("SECRET=1"),
	}, "", "p1", OriginEdit, "edit-1", false)
	if err != nil {
		t.Fatalf("ImportInlineFiles plugin: %v", err)
	}
	if rep.Kind != KindPlugin {
		t.Fatalf("expected inferred kind=%q, got %q", KindPlugin, rep.Kind)
	}
	if len(rep.ExcludedPaths) != 1 || rep.ExcludedPaths[0] != "private/local.env" {
		t.Fatalf("expected private/local.env excluded, got %v", rep.ExcludedPaths)
	}

	// ParseManifest rejects malformed input.
	if _, err := ParseManifest([]byte("bad-line-without-tabs\n")); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("expected ErrInvalidManifest, got %v", err)
	}
}

func hasDiagCode(diags []StructuralDiagnostic, code, severity string) bool {
	for _, d := range diags {
		if d.Code == code && d.Severity == severity {
			return true
		}
	}
	return false
}
