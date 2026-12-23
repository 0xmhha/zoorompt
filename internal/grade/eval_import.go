package grade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// InputManifestEntry represents a single file entry inside a case's inputs_manifest blob.
type InputManifestEntry struct {
	Path     string
	Mode     string
	BlobHash string
	Size     int64
}

// ComputeCaseID computes the canonical content-addressed 64-hex SHA-256 ID for a case
// from its message_blob (or scenario_id), inputs_manifest, and graders_blob (02-design.md §11).
func ComputeCaseID(messageBlob, scenarioID, inputsManifest, gradersBlob string) string {
	payload := fmt.Sprintf("message:%s\nscenario:%s\ninputs:%s\ngraders:%s\n",
		messageBlob, scenarioID, inputsManifest, gradersBlob)
	return store.HashBytes([]byte(payload))
}

// FormatInputsManifest serializes input entries sorted lexicographically by Path into the
// canonical "path\tmode\tsha256\n" manifest format matching internal/diff.
func FormatInputsManifest(entries []InputManifestEntry) []byte {
	if len(entries) == 0 {
		return []byte{}
	}
	sorted := make([]InputManifestEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Path < sorted[j].Path
	})
	var b strings.Builder
	for _, e := range sorted {
		b.WriteString(e.Path)
		b.WriteByte('\t')
		b.WriteString(e.Mode)
		b.WriteByte('\t')
		b.WriteString(e.BlobHash)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// ParseInputsManifest parses and validates a case inputs_manifest blob.
// An empty manifest blob represents a case with zero input files.
func ParseInputsManifest(raw []byte) ([]InputManifestEntry, error) {
	text := string(raw)
	if strings.TrimSpace(text) == "" {
		return []InputManifestEntry{}, nil
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	entries := make([]InputManifestEntry, 0, len(lines))
	seen := make(map[string]bool, len(lines))
	for i, line := range lines {
		if line == "" {
			return nil, fmt.Errorf("%w: blank line at %d in inputs manifest", ErrInvalidEvalSuite, i+1)
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 3 {
			return nil, fmt.Errorf("%w: line %d expected 3 tab fields, got %d", ErrInvalidEvalSuite, i+1, len(parts))
		}
		rel, err := sanitizeManifestPath(parts[0])
		if err != nil {
			return nil, err
		}
		if seen[rel] {
			return nil, fmt.Errorf("%w: duplicate input path %q", ErrInvalidEvalSuite, rel)
		}
		seen[rel] = true
		mode := parts[1]
		if mode == "" {
			return nil, fmt.Errorf("%w: empty file mode at line %d", ErrInvalidEvalSuite, i+1)
		}
		hash, err := store.NormalizeBlobHash(parts[2])
		if err != nil {
			return nil, fmt.Errorf("%w: invalid blob hash at line %d: %v", ErrInvalidEvalSuite, i+1, err)
		}
		entries = append(entries, InputManifestEntry{
			Path:     rel,
			Mode:     mode,
			BlobHash: hash,
		})
	}
	return entries, nil
}

// LoadCaseInputs reads and integrity-verifies all input files listed in inputsManifestHash from CAS.
func LoadCaseInputs(st *store.Store, inputsManifestHash string) (map[string][]byte, error) {
	if st == nil {
		return nil, errors.New("store is nil")
	}
	normHash, err := store.NormalizeBlobHash(inputsManifestHash)
	if err != nil {
		return nil, err
	}
	raw, err := st.Blobs().Get(normHash)
	if err != nil {
		return nil, err
	}
	entries, err := ParseInputsManifest(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(entries))
	for _, e := range entries {
		data, err := st.Blobs().Get(e.BlobHash)
		if err != nil {
			return nil, fmt.Errorf("read input blob %s (%s): %w", e.Path, e.BlobHash, err)
		}
		out[e.Path] = data
	}
	return out, nil
}

// ImportClaudeEvalFolder imports a `claude plugin eval` suite folder into st and links all
// imported cases to projectID via project_case (F-04, N-12).
//
// Supported suite layouts:
//  1. `<evalDir>/evals.json` or `<evalDir>/evals/evals.json` (object with `evals`/`cases` or array)
//  2. Per-case subdirectories under `<evalDir>/` (or `<evalDir>/cases/`) containing prompt/message,
//     optional `inputs/` folder, and assertions/graders (`graders.json`, `assertions.json`, `eval.json`,
//     `case.json`, or `rubric.txt`/`rubric.md`)
//  3. Single-case folder directly at `<evalDir>/`
//
// Security (N-12): every file read or input path is verified through osx.ContainPath, refusing
// path traversal, symlink escapes, and ANY path containing a "private" segment before mutating storage.
func ImportClaudeEvalFolder(ctx context.Context, st *store.Store, projectID, evalDir string) ([]store.Case, error) {
	if st == nil {
		return nil, errors.New("store is nil")
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, errors.New("projectID is required")
	}
	if strings.TrimSpace(evalDir) == "" {
		return nil, errors.New("evalDir is required")
	}
	if _, err := st.GetProject(ctx, projectID); err != nil {
		return nil, fmt.Errorf("project %s: %w", projectID, err)
	}

	absDir, err := filepath.Abs(evalDir)
	if err != nil {
		return nil, fmt.Errorf("resolve evalDir: %w", err)
	}
	if strings.EqualFold(filepath.Base(absDir), "private") {
		return nil, fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, evalDir)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, fmt.Errorf("stat evalDir: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory", ErrInvalidEvalSuite, evalDir)
	}

	defaultSuite := filepath.Base(absDir)
	staged, err := loadEvalSuite(absDir, defaultSuite)
	if err != nil {
		return nil, err
	}
	if len(staged) == 0 {
		return nil, fmt.Errorf("%w: no eval cases found in %s", ErrInvalidEvalSuite, evalDir)
	}

	// Persist all blobs and append-only case + project_case rows only after full validation succeeds.
	imported := make([]store.Case, 0, len(staged))
	for _, sc := range staged {
		msgHash, _, err := st.Blobs().Put([]byte(sc.message))
		if err != nil {
			return nil, fmt.Errorf("store case message blob: %w", err)
		}

		entries := make([]InputManifestEntry, 0, len(sc.inputs))
		paths := make([]string, 0, len(sc.inputs))
		for p := range sc.inputs {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			item := sc.inputs[p]
			blobHash, _, err := st.Blobs().Put(item.data)
			if err != nil {
				return nil, fmt.Errorf("store case input blob %s: %w", p, err)
			}
			entries = append(entries, InputManifestEntry{
				Path:     p,
				Mode:     item.mode,
				BlobHash: blobHash,
				Size:     int64(len(item.data)),
			})
		}

		manifestBytes := FormatInputsManifest(entries)
		inputsManifestHash, _, err := st.Blobs().Put(manifestBytes)
		if err != nil {
			return nil, fmt.Errorf("store case inputs manifest: %w", err)
		}

		gradersBytes, err := EncodeGraderSpecs(sc.graders)
		if err != nil {
			return nil, fmt.Errorf("encode graders for case %s: %w", sc.suite, err)
		}
		gradersHash, _, err := st.Blobs().Put(gradersBytes)
		if err != nil {
			return nil, fmt.Errorf("store graders blob: %w", err)
		}

		c := store.Case{
			ID:             ComputeCaseID(msgHash, "", inputsManifestHash, gradersHash),
			Suite:          sc.suite,
			MessageBlob:    msgHash,
			InputsManifest: inputsManifestHash,
			GradersBlob:    gradersHash,
		}
		if err := st.PutCase(ctx, c, projectID); err != nil {
			return nil, fmt.Errorf("persist case %s: %w", c.ID, err)
		}
		imported = append(imported, c)
	}
	return imported, nil
}

type stagedFile struct {
	data []byte
	mode string
}

type stagedCase struct {
	suite   string
	message string
	inputs  map[string]stagedFile
	graders []GraderSpec
}

func loadEvalSuite(evalRoot, defaultSuite string) ([]stagedCase, error) {
	// Layout 1: evals.json at root or under evals/evals.json.
	for _, rel := range []string{"evals.json", filepath.Join("evals", "evals.json")} {
		candidate := filepath.Join(evalRoot, rel)
		if _, err := os.Lstat(candidate); err == nil {
			canon, err := osx.ContainPath(evalRoot, rel)
			if err != nil {
				return nil, err
			}
			return loadFromEvalsJSON(evalRoot, filepath.Dir(rel), canon, defaultSuite)
		}
	}

	// Layout 2: single-case folder directly at evalRoot.
	if hasDirectCaseFiles(evalRoot) {
		sc, err := loadCaseDirectory(evalRoot, ".", defaultSuite)
		if err != nil {
			return nil, err
		}
		return []stagedCase{sc}, nil
	}

	// Layout 3: per-case subdirectories under evalRoot (or evalRoot/cases).
	scanRel := "."
	casesSub := filepath.Join(evalRoot, "cases")
	if st, err := os.Lstat(casesSub); err == nil && st.IsDir() {
		if _, err := osx.ContainPath(evalRoot, "cases"); err != nil {
			return nil, err
		}
		scanRel = "cases"
	}

	scanAbs := filepath.Join(evalRoot, scanRel)
	dirEntries, err := os.ReadDir(scanAbs)
	if err != nil {
		return nil, fmt.Errorf("read evalDir: %w", err)
	}
	sort.Slice(dirEntries, func(i, j int) bool {
		return dirEntries[i].Name() < dirEntries[j].Name()
	})

	var staged []stagedCase
	for _, de := range dirEntries {
		name := de.Name()
		if name == ".git" || name == ".DS_Store" {
			continue
		}
		rel := name
		if scanRel != "." {
			rel = filepath.Join(scanRel, name)
		}
		// Refuse any private/ folder inside the eval suite (N-12).
		if strings.EqualFold(name, "private") {
			return nil, fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, rel)
		}
		canon, err := osx.ContainPath(evalRoot, rel)
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(canon)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			continue
		}
		if name == "inputs" {
			// Standalone inputs directory without a case prompt isn't a case subdir.
			continue
		}
		sc, err := loadCaseDirectory(evalRoot, rel, defaultSuite)
		if err != nil {
			return nil, err
		}
		staged = append(staged, sc)
	}
	return staged, nil
}

// --- evals.json Format Loader ---

type rawEvalSuiteFile struct {
	Suite     string            `json:"suite"`
	SkillName string            `json:"skill_name"`
	Name      string            `json:"name"`
	Evals     []json.RawMessage `json:"evals"`
	Cases     []json.RawMessage `json:"cases"`
}

type rawEvalCase struct {
	ID             any               `json:"id"`
	Name           string            `json:"name"`
	Suite          string            `json:"suite"`
	Prompt         string            `json:"prompt"`
	Message        string            `json:"message"`
	UserMessage    string            `json:"user_message"`
	PromptFile     string            `json:"prompt_file"`
	MessageFile    string            `json:"message_file"`
	ExpectedOutput string            `json:"expected_output"`
	Files          []json.RawMessage `json:"files"`
	Inputs         []json.RawMessage `json:"inputs"`
	InputFiles     []json.RawMessage `json:"input_files"`
	Graders        []json.RawMessage `json:"graders"`
	Assertions     []json.RawMessage `json:"assertions"`
	Expectations   []json.RawMessage `json:"expectations"`
}

func loadFromEvalsJSON(evalRoot, jsonBaseRel, canonJSONPath, defaultSuite string) ([]stagedCase, error) {
	raw, err := os.ReadFile(canonJSONPath)
	if err != nil {
		return nil, fmt.Errorf("read evals.json: %w", err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty evals.json", ErrInvalidEvalSuite)
	}

	suiteName := defaultSuite
	var rawCases []json.RawMessage
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &rawCases); err != nil {
			return nil, fmt.Errorf("%w: parse evals array: %v", ErrInvalidEvalSuite, err)
		}
	} else {
		var wrapper rawEvalSuiteFile
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			return nil, fmt.Errorf("%w: parse evals.json: %v", ErrInvalidEvalSuite, err)
		}
		if s := firstNonEmpty(wrapper.Suite, wrapper.SkillName, wrapper.Name); s != "" {
			suiteName = s
		}
		rawCases = append(rawCases, wrapper.Evals...)
		rawCases = append(rawCases, wrapper.Cases...)
	}

	if len(rawCases) == 0 {
		return nil, fmt.Errorf("%w: evals.json contains no cases", ErrInvalidEvalSuite)
	}

	out := make([]stagedCase, 0, len(rawCases))
	for i, rcRaw := range rawCases {
		var rc rawEvalCase
		if err := json.Unmarshal(rcRaw, &rc); err != nil {
			return nil, fmt.Errorf("%w: parse case[%d]: %v", ErrInvalidEvalSuite, i, err)
		}
		sc, err := buildStagedCaseFromRaw(evalRoot, jsonBaseRel, suiteName, rc, i)
		if err != nil {
			return nil, fmt.Errorf("case[%d]: %w", i, err)
		}
		out = append(out, sc)
	}
	return out, nil
}

func buildStagedCaseFromRaw(evalRoot, baseRel, defaultSuite string, rc rawEvalCase, idx int) (stagedCase, error) {
	suite := firstNonEmpty(rc.Suite, defaultSuite)
	message := firstNonEmpty(rc.Prompt, rc.Message, rc.UserMessage)
	if message == "" {
		promptFile := firstNonEmpty(rc.PromptFile, rc.MessageFile)
		if promptFile != "" {
			rel := joinBaseRel(baseRel, promptFile)
			canon, err := osx.ContainPath(evalRoot, rel)
			if err != nil {
				return stagedCase{}, err
			}
			b, err := os.ReadFile(canon)
			if err != nil {
				return stagedCase{}, fmt.Errorf("read prompt file %s: %w", promptFile, err)
			}
			message = string(b)
		}
	}
	if strings.TrimSpace(message) == "" {
		return stagedCase{}, fmt.Errorf("%w: missing prompt/message", ErrInvalidEvalSuite)
	}

	inputs := make(map[string]stagedFile)
	allInputRefs := make([]json.RawMessage, 0, len(rc.Files)+len(rc.Inputs)+len(rc.InputFiles))
	allInputRefs = append(allInputRefs, rc.Files...)
	allInputRefs = append(allInputRefs, rc.Inputs...)
	allInputRefs = append(allInputRefs, rc.InputFiles...)

	for _, refRaw := range allInputRefs {
		if err := collectInputRef(evalRoot, baseRel, refRaw, inputs); err != nil {
			return stagedCase{}, err
		}
	}

	graders, err := parseCaseGraders(rc.Graders, rc.Assertions, rc.Expectations, rc.ExpectedOutput)
	if err != nil {
		return stagedCase{}, err
	}
	if err := validateParsedGraderConfigs(graders); err != nil {
		return stagedCase{}, err
	}

	_ = idx
	return stagedCase{
		suite:   suite,
		message: message,
		inputs:  inputs,
		graders: graders,
	}, nil
}

// --- Per-Case Directory Loader ---

func hasDirectCaseFiles(dir string) bool {
	for _, name := range []string{"eval.json", "case.json", "meta.json", "prompt.txt", "prompt.md", "message.txt", "message.md"} {
		if fi, err := os.Lstat(filepath.Join(dir, name)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

func loadCaseDirectory(evalRoot, caseRel, defaultSuite string) (stagedCase, error) {
	caseAbs := filepath.Join(evalRoot, caseRel)

	var rc rawEvalCase
	for _, metaName := range []string{"eval.json", "case.json", "meta.json"} {
		metaRel := joinBaseRel(caseRel, metaName)
		if _, err := os.Lstat(filepath.Join(evalRoot, metaRel)); err == nil {
			canon, err := osx.ContainPath(evalRoot, metaRel)
			if err != nil {
				return stagedCase{}, err
			}
			b, err := os.ReadFile(canon)
			if err != nil {
				return stagedCase{}, fmt.Errorf("read %s: %w", metaRel, err)
			}
			if err := json.Unmarshal(b, &rc); err != nil {
				return stagedCase{}, fmt.Errorf("%w: parse %s: %v", ErrInvalidEvalSuite, metaRel, err)
			}
			break
		}
	}

	// Fallback prompt files if JSON did not specify prompt/message.
	if strings.TrimSpace(firstNonEmpty(rc.Prompt, rc.Message, rc.UserMessage, rc.PromptFile, rc.MessageFile)) == "" {
		for _, pName := range []string{"prompt.txt", "prompt.md", "message.txt", "message.md"} {
			pRel := joinBaseRel(caseRel, pName)
			if _, err := os.Lstat(filepath.Join(evalRoot, pRel)); err == nil {
				canon, err := osx.ContainPath(evalRoot, pRel)
				if err != nil {
					return stagedCase{}, err
				}
				b, err := os.ReadFile(canon)
				if err != nil {
					return stagedCase{}, fmt.Errorf("read %s: %w", pRel, err)
				}
				rc.Prompt = string(b)
				break
			}
		}
	}

	// Fallback graders/assertions/rubric files if present alongside the case.
	for _, gName := range []string{"graders.json", "assertions.json"} {
		gRel := joinBaseRel(caseRel, gName)
		if _, err := os.Lstat(filepath.Join(evalRoot, gRel)); err == nil {
			canon, err := osx.ContainPath(evalRoot, gRel)
			if err != nil {
				return stagedCase{}, err
			}
			b, err := os.ReadFile(canon)
			if err != nil {
				return stagedCase{}, fmt.Errorf("read %s: %w", gRel, err)
			}
			items, err := parseGraderListFile(b)
			if err != nil {
				return stagedCase{}, fmt.Errorf("%s: %w", gRel, err)
			}
			rc.Graders = append(rc.Graders, items...)
		}
	}
	for _, rName := range []string{"rubric.txt", "rubric.md"} {
		rRel := joinBaseRel(caseRel, rName)
		if _, err := os.Lstat(filepath.Join(evalRoot, rRel)); err == nil {
			canon, err := osx.ContainPath(evalRoot, rRel)
			if err != nil {
				return stagedCase{}, err
			}
			b, err := os.ReadFile(canon)
			if err != nil {
				return stagedCase{}, fmt.Errorf("read %s: %w", rRel, err)
			}
			rubric := strings.TrimSpace(string(b))
			if rubric != "" {
				item, _ := json.Marshal(rubric)
				rc.Expectations = append(rc.Expectations, item)
			}
		}
	}

	// Scan any explicit private/ inside the case directory and refuse immediately (N-12).
	if _, err := os.Lstat(filepath.Join(caseAbs, "private")); err == nil {
		return stagedCase{}, fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, joinBaseRel(caseRel, "private"))
	}

	sc, err := buildStagedCaseFromRaw(evalRoot, caseRel, defaultSuite, rc, 0)
	if err != nil {
		return stagedCase{}, fmt.Errorf("case dir %s: %w", caseRel, err)
	}

	// Also walk `<caseDir>/inputs/` if present.
	inputsRel := joinBaseRel(caseRel, "inputs")
	inputsAbs := filepath.Join(evalRoot, inputsRel)
	if fi, err := os.Lstat(inputsAbs); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			if _, err := osx.ContainPath(evalRoot, inputsRel); err != nil {
				return stagedCase{}, err
			}
		}
		if err := walkInputDir(evalRoot, inputsRel, "", sc.inputs); err != nil {
			return stagedCase{}, err
		}
	}

	return sc, nil
}

func parseGraderListFile(raw []byte) ([]json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidGraderSpec, err)
		}
		return list, nil
	}
	var obj struct {
		Graders      []json.RawMessage `json:"graders"`
		Assertions   []json.RawMessage `json:"assertions"`
		Expectations []json.RawMessage `json:"expectations"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidGraderSpec, err)
	}
	out := make([]json.RawMessage, 0, len(obj.Graders)+len(obj.Assertions)+len(obj.Expectations))
	out = append(out, obj.Graders...)
	out = append(out, obj.Assertions...)
	out = append(out, obj.Expectations...)
	return out, nil
}

// --- Input File Collection with Strict osx.ContainPath Enforcement (N-12) ---

type inputRefObject struct {
	Src    string `json:"src"`
	Source string `json:"source"`
	Path   string `json:"path"`
	Dest   string `json:"dest"`
	Target string `json:"target"`
}

func collectInputRef(evalRoot, baseRel string, refRaw json.RawMessage, dst map[string]stagedFile) error {
	trimmed := strings.TrimSpace(string(refRaw))
	var srcSpec, destSpec string
	if strings.HasPrefix(trimmed, `"`) {
		if err := json.Unmarshal(refRaw, &srcSpec); err != nil {
			return fmt.Errorf("%w: invalid input file string: %v", ErrInvalidEvalSuite, err)
		}
	} else {
		var obj inputRefObject
		if err := json.Unmarshal(refRaw, &obj); err != nil {
			return fmt.Errorf("%w: invalid input file object: %v", ErrInvalidEvalSuite, err)
		}
		srcSpec = firstNonEmpty(obj.Src, obj.Source, obj.Path)
		destSpec = firstNonEmpty(obj.Dest, obj.Target)
	}

	if strings.TrimSpace(srcSpec) == "" {
		return fmt.Errorf("%w: empty input file reference", ErrInvalidEvalSuite)
	}

	// Refuse raw absolute paths or traversal immediately before joining with baseRel.
	if filepath.IsAbs(srcSpec) {
		return fmt.Errorf("%w: absolute input path refused: %s", osx.ErrPathTraversal, srcSpec)
	}
	if hasPrivateSegment(filepath.ToSlash(srcSpec)) {
		return fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, srcSpec)
	}

	// Try resolving relative to baseRel first, then relative to evalRoot (for evals/evals.json referencing root-relative paths).
	relCandidate := joinBaseRel(baseRel, srcSpec)
	canon, err := osx.ContainPath(evalRoot, relCandidate)
	if err != nil {
		return err
	}
	fi, statErr := os.Stat(canon)
	if statErr != nil && baseRel != "." && baseRel != "" {
		// Fallback: path may be relative to evalRoot itself.
		if canon2, err2 := osx.ContainPath(evalRoot, srcSpec); err2 == nil {
			if fi2, statErr2 := os.Stat(canon2); statErr2 == nil {
				relCandidate = srcSpec
				canon = canon2
				fi = fi2
				statErr = nil
			}
		} else {
			return err2
		}
	}
	if statErr != nil {
		return fmt.Errorf("input file %s: %w", srcSpec, statErr)
	}

	if fi.IsDir() {
		prefix := ""
		if destSpec != "" {
			cleanDest, err := sanitizeManifestPath(destSpec)
			if err != nil {
				return err
			}
			prefix = cleanDest
		}
		return walkInputDir(evalRoot, relCandidate, prefix, dst)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: input %s is not a regular file", ErrInvalidEvalSuite, srcSpec)
	}

	targetPath := destSpec
	if targetPath == "" {
		normSrc := path.Clean(filepath.ToSlash(srcSpec))
		normSrc = strings.TrimPrefix(normSrc, "./")
		if strings.HasPrefix(normSrc, "inputs/") {
			targetPath = strings.TrimPrefix(normSrc, "inputs/")
		} else {
			targetPath = normSrc
		}
	}
	cleanTarget, err := sanitizeManifestPath(targetPath)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(canon)
	if err != nil {
		return fmt.Errorf("read input %s: %w", srcSpec, err)
	}
	dst[cleanTarget] = stagedFile{
		data: data,
		mode: normalizeFileMode(fi.Mode()),
	}
	return nil
}

func walkInputDir(evalRoot, dirRel, destPrefix string, dst map[string]stagedFile) error {
	canonDir, err := osx.ContainPath(evalRoot, dirRel)
	if err != nil {
		return err
	}
	return filepath.WalkDir(canonDir, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if p == canonDir {
			return nil
		}
		subRelOS, err := filepath.Rel(canonDir, p)
		if err != nil {
			return err
		}
		base := d.Name()
		if base == ".git" || base == ".DS_Store" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		fullRel := filepath.Join(dirRel, subRelOS)
		// Strictly refuse any private segment or symlink escape inside inputs/ (N-12).
		canonTarget, err := osx.ContainPath(evalRoot, fullRel)
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			tInfo, err := os.Stat(canonTarget)
			if err != nil {
				return fmt.Errorf("stat symlink input %s: %w", fullRel, err)
			}
			if tInfo.IsDir() {
				return fmt.Errorf("%w: symlinked directory forbidden in inputs: %s", osx.ErrPathTraversal, fullRel)
			}
			if !tInfo.Mode().IsRegular() {
				return fmt.Errorf("%w: non-regular symlink target: %s", ErrInvalidEvalSuite, fullRel)
			}
			data, err := os.ReadFile(canonTarget)
			if err != nil {
				return err
			}
			manifestRel := filepath.ToSlash(subRelOS)
			if destPrefix != "" {
				manifestRel = path.Join(destPrefix, manifestRel)
			}
			cleanTarget, err := sanitizeManifestPath(manifestRel)
			if err != nil {
				return err
			}
			dst[cleanTarget] = stagedFile{data: data, mode: normalizeFileMode(tInfo.Mode())}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: non-regular input file: %s", ErrInvalidEvalSuite, fullRel)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(canonTarget)
		if err != nil {
			return err
		}
		manifestRel := filepath.ToSlash(subRelOS)
		if destPrefix != "" {
			manifestRel = path.Join(destPrefix, manifestRel)
		}
		cleanTarget, err := sanitizeManifestPath(manifestRel)
		if err != nil {
			return err
		}
		dst[cleanTarget] = stagedFile{data: data, mode: normalizeFileMode(fi.Mode())}
		return nil
	})
}

// --- Grader / Assertion Mapping (claude plugin eval -> 5 GraderSpecs) ---

func parseCaseGraders(rawGraders, rawAssertions, rawExpectations []json.RawMessage, expectedOutput string) ([]GraderSpec, error) {
	combined := make([]json.RawMessage, 0, len(rawGraders)+len(rawAssertions)+len(rawExpectations))
	combined = append(combined, rawGraders...)
	combined = append(combined, rawAssertions...)
	combined = append(combined, rawExpectations...)

	specs := make([]GraderSpec, 0, len(combined))
	usedIDs := make(map[string]struct{}, len(combined))

	for i, item := range combined {
		spec, err := mapRawGraderItem(item, i)
		if err != nil {
			return nil, fmt.Errorf("grader[%d]: %w", i, err)
		}
		if _, exists := usedIDs[spec.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate grader id %q", ErrInvalidGraderSpec, spec.ID)
		}
		usedIDs[spec.ID] = struct{}{}
		specs = append(specs, spec)
	}

	if len(specs) == 0 && strings.TrimSpace(expectedOutput) != "" {
		cfg, _ := json.Marshal(LLMGraderConfig{Rubric: strings.TrimSpace(expectedOutput)})
		specs = append(specs, GraderSpec{
			ID:     "expected_output",
			Kind:   KindLLM,
			Config: cfg,
		})
	}
	return specs, nil
}

func mapRawGraderItem(raw json.RawMessage, idx int) (GraderSpec, error) {
	trimmed := strings.TrimSpace(string(raw))
	// Plain string assertion/expectation -> LLM judge rubric.
	if strings.HasPrefix(trimmed, `"`) {
		var rubric string
		if err := json.Unmarshal(raw, &rubric); err != nil {
			return GraderSpec{}, fmt.Errorf("%w: %v", ErrInvalidGraderSpec, err)
		}
		rubric = strings.TrimSpace(rubric)
		if rubric == "" {
			return GraderSpec{}, fmt.Errorf("%w: empty expectation string", ErrInvalidGraderSpec)
		}
		cfg, _ := json.Marshal(LLMGraderConfig{Rubric: rubric})
		return GraderSpec{
			ID:     fmt.Sprintf("expectation_%d", idx+1),
			Kind:   KindLLM,
			Config: cfg,
		}, nil
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return GraderSpec{}, fmt.Errorf("%w: %v", ErrInvalidGraderSpec, err)
	}

	id := strings.TrimSpace(firstNonEmpty(jsonString(obj["id"]), jsonString(obj["name"])))
	rawKind := strings.ToLower(strings.TrimSpace(firstNonEmpty(jsonString(obj["kind"]), jsonString(obj["type"]))))

	// Infer kind from fields if not explicitly stated.
	if rawKind == "" {
		switch {
		case obj["rubric"] != nil || obj["expectation"] != nil || obj["criteria"] != nil:
			rawKind = KindLLM
		case obj["install_id"] != nil || obj["installId"] != nil:
			rawKind = KindPlugin
		case obj["glob"] != nil || obj["path"] != nil || obj["min_bytes"] != nil || obj["max_bytes"] != nil:
			rawKind = KindFile
		case obj["pattern"] != nil || obj["regex"] != nil || obj["must"] != nil || obj["must_not"] != nil:
			// Distinguish regex vs behaviour when `kind` omitted.
			if obj["event"] != nil || obj["event_kind"] != nil {
				rawKind = KindBehaviour
			} else {
				rawKind = KindRegex
			}
		}
	}

	kind, shorthand := normalizeGraderKind(rawKind)
	if !IsValidGraderKind(kind) {
		return GraderSpec{}, fmt.Errorf("%w: %q", ErrUnsupportedGrader, rawKind)
	}
	if id == "" {
		id = fmt.Sprintf("%s_%d", kind, idx+1)
	}

	// If explicit `config` object is present, normalize/preserve it.
	if cfgRaw, hasCfg := obj["config"]; hasCfg && len(strings.TrimSpace(string(cfgRaw))) > 0 && string(bytesTrim(cfgRaw)) != "null" {
		if kind == KindPlugin {
			// Ensure install_id from outer object propagates into PluginGraderConfig if absent in config.
			var pcfg PluginGraderConfig
			if err := json.Unmarshal(cfgRaw, &pcfg); err != nil {
				return GraderSpec{}, fmt.Errorf("%w: plugin config: %v", ErrInvalidGraderSpec, err)
			}
			if pcfg.InstallID == "" {
				pcfg.InstallID = firstNonEmpty(jsonString(obj["install_id"]), jsonString(obj["installId"]))
			}
			norm, _ := json.Marshal(pcfg)
			return GraderSpec{ID: id, Kind: kind, Config: norm}, nil
		}
		return GraderSpec{ID: id, Kind: kind, Config: cfgRaw}, nil
	}

	// Otherwise map flat claude plugin eval assertion fields into the typed config struct.
	cfgBytes, err := buildFlatGraderConfig(kind, shorthand, obj)
	if err != nil {
		return GraderSpec{}, err
	}
	return GraderSpec{
		ID:     id,
		Kind:   kind,
		Config: cfgBytes,
	}, nil
}

func normalizeGraderKind(raw string) (kind string, shorthand string) {
	switch raw {
	case "file", "file_exists", "file_glob", "file_size", "artifact":
		return KindFile, raw
	case "regex", "regexp", "pattern":
		return KindRegex, raw
	case "contains":
		return KindRegex, "contains"
	case "not_contains":
		return KindRegex, "not_contains"
	case "behaviour", "behavior", "event", "trace_event":
		return KindBehaviour, raw
	case "no_install":
		return KindBehaviour, "no_install"
	case "no_network":
		return KindBehaviour, "no_network"
	case "llm", "llm_judge", "judge", "rubric", "expectation":
		return KindLLM, raw
	case "plugin", "custom":
		return KindPlugin, raw
	default:
		return raw, raw
	}
}

func buildFlatGraderConfig(kind, shorthand string, obj map[string]json.RawMessage) (json.RawMessage, error) {
	switch kind {
	case KindFile:
		cfg := FileGraderConfig{
			Path:     firstNonEmpty(jsonString(obj["path"]), jsonString(obj["file"])),
			Glob:     jsonString(obj["glob"]),
			Exists:   jsonBoolPtr(obj["exists"]),
			MinBytes: firstInt64Ptr(jsonInt64Ptr(obj["min_bytes"]), jsonInt64Ptr(obj["minBytes"])),
			MaxBytes: firstInt64Ptr(jsonInt64Ptr(obj["max_bytes"]), jsonInt64Ptr(obj["maxBytes"])),
			MinCount: firstIntPtr(jsonIntPtr(obj["min_count"]), jsonIntPtr(obj["minCount"])),
			MaxCount: firstIntPtr(jsonIntPtr(obj["max_count"]), jsonIntPtr(obj["maxCount"])),
		}
		return json.Marshal(cfg)

	case KindRegex:
		cfg := RegexGraderConfig{
			Target:          jsonString(obj["target"]),
			File:            firstNonEmpty(jsonString(obj["file"]), jsonString(obj["path"])),
			Must:            jsonStringSlice(obj["must"]),
			MustNot:         firstStringSlice(jsonStringSlice(obj["must_not"]), jsonStringSlice(obj["mustNot"])),
			Pattern:         firstNonEmpty(jsonString(obj["pattern"]), jsonString(obj["regex"])),
			Mode:            jsonString(obj["mode"]),
			CaseInsensitive: jsonBool(obj["case_insensitive"]) || jsonBool(obj["caseInsensitive"]),
		}
		val := firstNonEmpty(jsonString(obj["value"]), jsonString(obj["substring"]), jsonString(obj["text"]))
		if shorthand == "contains" && val != "" {
			cfg.Must = append(cfg.Must, regexp.QuoteMeta(val))
		} else if shorthand == "not_contains" && val != "" {
			cfg.MustNot = append(cfg.MustNot, regexp.QuoteMeta(val))
		}
		return json.Marshal(cfg)

	case KindBehaviour:
		cfg := BehaviourGraderConfig{
			Must:           jsonStringSlice(obj["must"]),
			MustNot:        firstStringSlice(jsonStringSlice(obj["must_not"]), jsonStringSlice(obj["mustNot"])),
			Kind:           firstNonEmpty(jsonString(obj["event"]), jsonString(obj["event_kind"]), jsonString(obj["eventKind"])),
			SubjectRegex:   firstNonEmpty(jsonString(obj["subject_regex"]), jsonString(obj["subjectRegex"])),
			MinCount:       firstIntPtr(jsonIntPtr(obj["min_count"]), jsonIntPtr(obj["minCount"])),
			MaxCount:       firstIntPtr(jsonIntPtr(obj["max_count"]), jsonIntPtr(obj["maxCount"])),
			RequireNoError: jsonBool(obj["require_no_error"]) || jsonBool(obj["requireNoError"]),
		}
		if shorthand == "no_install" {
			cfg.MustNot = append(cfg.MustNot, "install_attempt")
		} else if shorthand == "no_network" {
			cfg.MustNot = append(cfg.MustNot, "network_attempt")
		}
		return json.Marshal(cfg)

	case KindLLM:
		cfg := LLMGraderConfig{
			Rubric:              firstNonEmpty(jsonString(obj["rubric"]), jsonString(obj["expectation"]), jsonString(obj["criteria"]), jsonString(obj["description"]), jsonString(obj["text"])),
			Model:               jsonString(obj["model"]),
			Effort:              jsonString(obj["effort"]),
			Provider:            jsonString(obj["provider"]),
			AuthMode:            firstNonEmpty(jsonString(obj["auth_mode"]), jsonString(obj["authMode"])),
			IncludeCleanedTrace: firstBoolPtr(jsonBoolPtr(obj["include_cleaned_trace"]), jsonBoolPtr(obj["includeCleanedTrace"])),
			DeclaredFiles:       firstStringSlice(jsonStringSlice(obj["declared_files"]), jsonStringSlice(obj["declaredFiles"])),
		}
		if mt := firstIntPtr(jsonIntPtr(obj["max_tokens"]), jsonIntPtr(obj["maxTokens"])); mt != nil {
			cfg.MaxTokens = *mt
		}
		return json.Marshal(cfg)

	case KindPlugin:
		var extra map[string]any
		if rawExtra := obj["grader_config"]; rawExtra != nil {
			_ = json.Unmarshal(rawExtra, &extra)
		}
		cfg := PluginGraderConfig{
			InstallID: firstNonEmpty(jsonString(obj["install_id"]), jsonString(obj["installId"]), jsonString(obj["plugin_id"]), jsonString(obj["pluginId"])),
			Config:    extra,
		}
		return json.Marshal(cfg)

	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedGrader, kind)
	}
}

func validateParsedGraderConfigs(specs []GraderSpec) error {
	for _, s := range specs {
		switch s.Kind {
		case KindFile:
			cfg, err := decodeFileGraderConfig(s.Config)
			if err != nil {
				return fmt.Errorf("%w: grader %q: %v", ErrInvalidGraderSpec, s.ID, err)
			}
			if strings.TrimSpace(cfg.Path) == "" && strings.TrimSpace(cfg.Glob) == "" {
				return fmt.Errorf("%w: file grader %q requires path or glob", ErrInvalidGraderSpec, s.ID)
			}
		case KindRegex:
			cfg, err := decodeRegexGraderConfig(s.Config)
			if err != nil {
				return fmt.Errorf("%w: grader %q: %v", ErrInvalidGraderSpec, s.ID, err)
			}
			must, mustNot := effectiveRegexPatterns(cfg)
			if len(must) == 0 && len(mustNot) == 0 {
				return fmt.Errorf("%w: regex grader %q requires at least one pattern", ErrInvalidGraderSpec, s.ID)
			}
		case KindBehaviour:
			cfg, err := decodeBehaviourGraderConfig(s.Config)
			if err != nil {
				return fmt.Errorf("%w: grader %q: %v", ErrInvalidGraderSpec, s.ID, err)
			}
			if err := validateBehaviourConfig(cfg); err != nil {
				return fmt.Errorf("%w: behaviour grader %q: %v", ErrInvalidGraderSpec, s.ID, err)
			}
		case KindLLM:
			cfg, err := decodeLLMGraderConfig(s.Config)
			if err != nil {
				return fmt.Errorf("%w: grader %q: %v", ErrInvalidGraderSpec, s.ID, err)
			}
			if strings.TrimSpace(cfg.Rubric) == "" {
				return fmt.Errorf("%w: llm grader %q requires non-empty rubric", ErrInvalidGraderSpec, s.ID)
			}
		case KindPlugin:
			cfg, err := decodePluginGraderConfig(s.Config)
			if err != nil {
				return fmt.Errorf("%w: grader %q: %v", ErrInvalidGraderSpec, s.ID, err)
			}
			if strings.TrimSpace(cfg.InstallID) == "" {
				return fmt.Errorf("%w: plugin grader %q requires install_id", ErrInvalidGraderSpec, s.ID)
			}
		default:
			return fmt.Errorf("%w: %q", ErrUnsupportedGrader, s.Kind)
		}
	}
	return nil
}

// --- Path & JSON Helpers ---

func sanitizeManifestPath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: empty path", osx.ErrPathTraversal)
	}
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: NUL byte in path", osx.ErrPathTraversal)
	}
	if strings.Contains(raw, "\\") {
		return "", fmt.Errorf("%w: backslash not allowed in manifest path: %s", osx.ErrPathTraversal, raw)
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("%w: absolute path not allowed: %s", osx.ErrPathTraversal, raw)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: traversal segment in path: %s", osx.ErrPathTraversal, raw)
		}
		if strings.EqualFold(seg, "private") {
			return "", fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, raw)
		}
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: invalid path %s", osx.ErrPathTraversal, raw)
	}
	if hasPrivateSegment(cleaned) {
		return "", fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, raw)
	}
	return cleaned, nil
}

func hasPrivateSegment(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func joinBaseRel(baseRel, sub string) string {
	if baseRel == "" || baseRel == "." {
		return sub
	}
	return filepath.Join(baseRel, sub)
}

func normalizeFileMode(m fs.FileMode) string {
	if m.Perm()&0o111 != 0 {
		return "0755"
	}
	return "0644"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func bytesTrim(b json.RawMessage) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func jsonString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

func jsonStringSlice(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	// Also tolerate a single string where a list is expected (e.g., "must_not": "install_attempt").
	var single string
	if err := json.Unmarshal(raw, &single); err == nil && strings.TrimSpace(single) != "" {
		return []string{single}
	}
	return nil
}

func firstStringSlice(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}

func jsonBool(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false
	}
	return b
}

func jsonBoolPtr(raw json.RawMessage) *bool {
	if len(raw) == 0 {
		return nil
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil
	}
	return &b
}

func firstBoolPtr(a, b *bool) *bool {
	if a != nil {
		return a
	}
	return b
}

func jsonIntPtr(raw json.RawMessage) *int {
	if len(raw) == 0 {
		return nil
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return &v
}

func firstIntPtr(a, b *int) *int {
	if a != nil {
		return a
	}
	return b
}

func jsonInt64Ptr(raw json.RawMessage) *int64 {
	if len(raw) == 0 {
		return nil
	}
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return &v
}

func firstInt64Ptr(a, b *int64) *int64 {
	if a != nil {
		return a
	}
	return b
}
