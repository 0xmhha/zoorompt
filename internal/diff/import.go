package diff

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// ImportPath imports a single prompt file or a skill/plugin directory from disk into the
// content-addressed store (F-01, N-12, F-37, D-10f).
//
// Invariants enforced:
//   - Raw file bytes are hashed verbatim without CRLF normalization.
//   - Manifest lines are sorted lexicographically by POSIX path: "path\tmode\tsha256(bytes)\n".
//   - .git/, .DS_Store, and any path containing a "private" segment are skipped unread and listed in ExcludedPaths.
//   - Symlink escapes and symlinks resolving into private/ are rejected via osx.ContainPath (N-12).
//   - Phase 1 zero-cost structural checks (F-37) populate ImportReport.Diagnostics.
//   - If linking the version into projectID would raise another project's D-10f class and confirmElevation is false,
//     ErrClassElevationConfirmRequired is returned with ElevationImpact populated and ZERO DB/blob mutations.
func ImportPath(
	ctx context.Context,
	st *store.Store,
	projectID, srcPath, parentID, label, originKind string,
	confirmElevation bool,
) (ImportReport, error) {
	if st == nil {
		return ImportReport{}, errors.New("store is nil")
	}
	if strings.TrimSpace(projectID) == "" {
		return ImportReport{}, errors.New("projectID is required")
	}
	if strings.TrimSpace(srcPath) == "" {
		return ImportReport{}, errors.New("srcPath is required")
	}
	if originKind == "" {
		originKind = OriginImport
	}
	if err := validateOriginKind(originKind); err != nil {
		return ImportReport{}, err
	}

	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		return ImportReport{}, fmt.Errorf("resolve source path: %w", err)
	}
	// Refuse directly importing a directory/file named "private" (case-insensitive for APFS, SEC-03).
	if strings.EqualFold(filepath.Base(absSrc), "private") || strings.EqualFold(filepath.Base(filepath.Dir(absSrc)), "private") {
		return ImportReport{}, fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, srcPath)
	}

	linfo, err := os.Lstat(absSrc)
	if err != nil {
		return ImportReport{}, fmt.Errorf("stat source path: %w", err)
	}

	files := make(map[string][]byte)
	modes := make(map[string]string)
	var excluded []string
	var kind string

	if linfo.Mode()&os.ModeSymlink != 0 {
		// Check single-path symlink containment inside its parent directory.
		canon, err := osx.ContainPath(filepath.Dir(absSrc), filepath.Base(absSrc))
		if err != nil {
			return ImportReport{}, err
		}
		targetInfo, err := os.Stat(canon)
		if err != nil {
			return ImportReport{}, fmt.Errorf("stat symlink target: %w", err)
		}
		if targetInfo.IsDir() {
			absSrc = canon
			linfo = targetInfo
		} else if targetInfo.Mode().IsRegular() {
			name := filepath.Base(absSrc)
			if isExcludedBase(name) {
				excluded = append(excluded, name)
			} else {
				data, err := os.ReadFile(canon)
				if err != nil {
					return ImportReport{}, fmt.Errorf("read %s: %w", name, err)
				}
				files[name] = data
				modes[name] = normalizeFileMode(targetInfo.Mode())
			}
			kind = KindFile
		} else {
			return ImportReport{}, fmt.Errorf("unsupported file type at %s", srcPath)
		}
	}

	if kind == "" && !linfo.IsDir() {
		if !linfo.Mode().IsRegular() {
			return ImportReport{}, fmt.Errorf("unsupported file type at %s", srcPath)
		}
		parentDir := filepath.Dir(absSrc)
		baseName := filepath.Base(absSrc)
		canon, err := osx.ContainPath(parentDir, baseName)
		if err != nil {
			return ImportReport{}, err
		}
		if isExcludedBase(baseName) {
			excluded = append(excluded, baseName)
		} else {
			data, err := os.ReadFile(canon)
			if err != nil {
				return ImportReport{}, fmt.Errorf("read %s: %w", baseName, err)
			}
			files[baseName] = data
			modes[baseName] = normalizeFileMode(linfo.Mode())
		}
		kind = KindFile
	} else if kind == "" && linfo.IsDir() {
		walkErr := filepath.WalkDir(absSrc, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if p == absSrc {
				return nil
			}
			relOS, err := filepath.Rel(absSrc, p)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(relOS)
			base := d.Name()

			// Skip .git/, .DS_Store, and any private/ directory or item WITHOUT reading them.
			if base == ".git" {
				if d.IsDir() {
					excluded = append(excluded, rel+"/")
					return fs.SkipDir
				}
				excluded = append(excluded, rel)
				return nil
			}
			if base == ".DS_Store" {
				excluded = append(excluded, rel)
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if strings.EqualFold(base, "private") || hasPrivateSegment(rel) {
				if d.IsDir() {
					excluded = append(excluded, rel+"/")
					return fs.SkipDir
				}
				excluded = append(excluded, rel)
				return nil
			}

			// Enforce canonical symlink containment for every non-excluded entry (N-12).
			canonTarget, err := osx.ContainPath(absSrc, relOS)
			if err != nil {
				return err
			}

			if d.Type()&os.ModeSymlink != 0 {
				tInfo, err := os.Stat(canonTarget)
				if err != nil {
					return fmt.Errorf("stat symlink target %s: %w", rel, err)
				}
				if tInfo.IsDir() {
					return fmt.Errorf("%w: symlinked directory not allowed: %s", osx.ErrPathTraversal, rel)
				}
				if !tInfo.Mode().IsRegular() {
					return fmt.Errorf("unsupported symlink target type: %s", rel)
				}
				data, err := os.ReadFile(canonTarget)
				if err != nil {
					return fmt.Errorf("read %s: %w", rel, err)
				}
				files[rel] = data
				modes[rel] = normalizeFileMode(tInfo.Mode())
				return nil
			}

			if d.IsDir() {
				return nil
			}

			if !d.Type().IsRegular() {
				return fmt.Errorf("unsupported non-regular file: %s", rel)
			}

			info, err := d.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(canonTarget)
			if err != nil {
				return fmt.Errorf("read %s: %w", rel, err)
			}
			files[rel] = data
			modes[rel] = normalizeFileMode(info.Mode())
			return nil
		})
		if walkErr != nil {
			return ImportReport{}, walkErr
		}
		kind = inferDirKind(files)
	}

	return persistVersionFiles(ctx, st, projectID, kind, files, modes, excluded, parentID, label, originKind, "", confirmElevation)
}

// ImportInlineFiles imports an in-memory map of relative POSIX paths to exact raw file bytes
// (used for UI editor saves, accepted suggestions, candidate fixes, and tutorial steps).
func ImportInlineFiles(
	ctx context.Context,
	st *store.Store,
	projectID, kind string,
	files map[string][]byte,
	parentID, label, originKind, originID string,
	confirmElevation bool,
) (ImportReport, error) {
	if st == nil {
		return ImportReport{}, errors.New("store is nil")
	}
	if strings.TrimSpace(projectID) == "" {
		return ImportReport{}, errors.New("projectID is required")
	}
	if originKind == "" {
		originKind = OriginEdit
	}
	if err := validateOriginKind(originKind); err != nil {
		return ImportReport{}, err
	}

	cleanFiles := make(map[string][]byte, len(files))
	modes := make(map[string]string, len(files))
	var excluded []string

	// Sort incoming keys so duplicate normalized paths behave deterministically.
	rawKeys := make([]string, 0, len(files))
	for k := range files {
		rawKeys = append(rawKeys, k)
	}
	sort.Strings(rawKeys)

	for _, rawPath := range rawKeys {
		normPath, err := sanitizeRelativePOSIXPath(rawPath)
		if err != nil {
			return ImportReport{}, err
		}
		if isExcludedRelPath(normPath) {
			excluded = append(excluded, normPath)
			continue
		}
		// Copy raw bytes untouched (no CRLF normalization).
		rawBytes := files[rawPath]
		cp := make([]byte, len(rawBytes))
		copy(cp, rawBytes)
		cleanFiles[normPath] = cp
		modes[normPath] = "0644"
	}

	if kind == "" {
		kind = inferInlineKind(cleanFiles)
	}
	if err := validateVersionKind(kind); err != nil {
		return ImportReport{}, err
	}

	return persistVersionFiles(ctx, st, projectID, kind, cleanFiles, modes, excluded, parentID, label, originKind, originID, confirmElevation)
}

func persistVersionFiles(
	ctx context.Context,
	st *store.Store,
	projectID, kind string,
	files map[string][]byte,
	modes map[string]string,
	excluded []string,
	parentID, label, originKind, originID string,
	confirmElevation bool,
) (ImportReport, error) {
	sort.Strings(excluded)
	if excluded == nil {
		excluded = []string{}
	}

	if len(files) == 0 {
		return ImportReport{
			Kind:          kind,
			Entries:       []ManifestEntry{},
			ExcludedPaths: excluded,
			Diagnostics:   ValidateSkillStructure(files, filterPrivatePaths(excluded)),
		}, ErrEmptyImport
	}

	// Build sorted manifest entries and hash raw bytes in memory before mutating storage.
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	entries := make([]ManifestEntry, 0, len(paths))
	for _, p := range paths {
		data := files[p]
		mode := modes[p]
		if mode == "" {
			mode = "0644"
		}
		entries = append(entries, ManifestEntry{
			Path:     p,
			Mode:     mode,
			BlobHash: store.HashBytes(data),
			Size:     int64(len(data)),
		})
	}

	manifestBytes := FormatManifest(entries)
	versionID := store.HashBytes(manifestBytes)

	// Run Phase 1 zero-cost structural checks (F-37).
	diags := ValidateSkillStructure(files, filterPrivatePaths(excluded))

	report := ImportReport{
		VersionID:     versionID,
		Kind:          kind,
		ManifestBlob:  versionID,
		Entries:       entries,
		ExcludedPaths: excluded,
		Diagnostics:   diags,
	}

	// Verify target project exists and check D-10f class elevation BEFORE any DB/blob writes.
	impact, err := st.CheckVersionClassElevation(ctx, projectID, versionID)
	if err != nil {
		return report, err
	}
	report.ElevationImpact = impact
	if impact.WouldElevate && !confirmElevation {
		return report, ErrClassElevationConfirmRequired
	}

	// Verify parent version exists (if provided) before mutating DB so errors leave zero partial rows.
	if parentID != "" {
		if _, err := st.GetPromptVersion(ctx, parentID); err != nil {
			return report, fmt.Errorf("parent version %s: %w", parentID, err)
		}
	}

	// Persist file blobs and manifest blob into CAS.
	for _, e := range entries {
		if _, _, err := st.Blobs().Put(files[e.Path]); err != nil {
			return report, fmt.Errorf("store blob for %s: %w", e.Path, err)
		}
	}
	manifestBlob, _, err := st.Blobs().Put(manifestBytes)
	if err != nil {
		return report, fmt.Errorf("store manifest blob: %w", err)
	}
	report.ManifestBlob = manifestBlob

	// Append-only DB persistence: prompt_version + project_prompt + version_lineage.
	if err := st.PutPromptVersion(ctx, store.PromptVersion{
		ID:           versionID,
		Kind:         kind,
		ManifestBlob: manifestBlob,
	}); err != nil {
		return report, fmt.Errorf("put prompt_version: %w", err)
	}
	if err := st.AddProjectPrompt(ctx, projectID, versionID); err != nil {
		return report, fmt.Errorf("link project_prompt: %w", err)
	}
	if _, err := st.AppendVersionLineage(ctx, store.VersionLineage{
		ProjectID:       projectID,
		VersionID:       versionID,
		ParentVersionID: parentID,
		Label:           label,
		OriginKind:      originKind,
		OriginID:        originID,
	}); err != nil {
		return report, fmt.Errorf("append version_lineage: %w", err)
	}

	return report, nil
}

// ReadVersionFiles loads and integrity-verifies all files referenced by manifestBlob from the CAS blob store.
// Reusable helper for diff, publish, review, and api layers.
func ReadVersionFiles(st *store.Store, manifestBlob string) (map[string][]byte, []ManifestEntry, error) {
	if st == nil {
		return nil, nil, errors.New("store is nil")
	}
	normHash, err := store.NormalizeBlobHash(manifestBlob)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	raw, err := st.Blobs().Get(normHash)
	if err != nil {
		return nil, nil, fmt.Errorf("read manifest blob %s: %w", normHash, err)
	}
	entries, err := ParseManifest(raw)
	if err != nil {
		return nil, nil, err
	}

	files := make(map[string][]byte, len(entries))
	for i := range entries {
		data, err := st.Blobs().Get(entries[i].BlobHash)
		if err != nil {
			return nil, nil, fmt.Errorf("read file blob %s (%s): %w", entries[i].Path, entries[i].BlobHash, err)
		}
		entries[i].Size = int64(len(data))
		files[entries[i].Path] = data
	}
	return files, entries, nil
}

// FormatManifest serializes entries sorted lexicographically by Path into the canonical
// newline-terminated "path\tmode\tsha256\n" manifest format (F-01).
func FormatManifest(entries []ManifestEntry) []byte {
	sorted := make([]ManifestEntry, len(entries))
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

// ParseManifest parses and validates a canonical "path\tmode\tsha256\n" version manifest.
func ParseManifest(raw []byte) ([]ManifestEntry, error) {
	text := string(raw)
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("%w: empty manifest", ErrInvalidManifest)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	entries := make([]ManifestEntry, 0, len(lines))
	seen := make(map[string]bool, len(lines))
	for i, line := range lines {
		if line == "" {
			return nil, fmt.Errorf("%w: blank line at %d", ErrInvalidManifest, i+1)
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 3 {
			return nil, fmt.Errorf("%w: line %d expected 3 tab-separated fields, got %d", ErrInvalidManifest, i+1, len(parts))
		}
		relPath, err := sanitizeRelativePOSIXPath(parts[0])
		if err != nil {
			return nil, fmt.Errorf("%w: line %d invalid path: %v", ErrInvalidManifest, i+1, err)
		}
		if hasPrivateSegment(relPath) {
			return nil, fmt.Errorf("%w: line %d private path not allowed in manifest: %s", ErrInvalidManifest, i+1, relPath)
		}
		if seen[relPath] {
			return nil, fmt.Errorf("%w: duplicate path %q", ErrInvalidManifest, relPath)
		}
		seen[relPath] = true

		mode := parts[1]
		if mode == "" {
			return nil, fmt.Errorf("%w: line %d empty mode", ErrInvalidManifest, i+1)
		}
		blobHash, err := store.NormalizeBlobHash(parts[2])
		if err != nil {
			return nil, fmt.Errorf("%w: line %d invalid hash: %v", ErrInvalidManifest, i+1, err)
		}
		entries = append(entries, ManifestEntry{
			Path:     relPath,
			Mode:     mode,
			BlobHash: blobHash,
		})
	}
	return entries, nil
}

func sanitizeRelativePOSIXPath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: empty path", osx.ErrPathTraversal)
	}
	if strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: NUL byte in path", osx.ErrPathTraversal)
	}
	if strings.Contains(raw, "\\") {
		return "", fmt.Errorf("%w: backslash not allowed in POSIX path: %s", osx.ErrPathTraversal, raw)
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("%w: absolute path not allowed: %s", osx.ErrPathTraversal, raw)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: parent traversal not allowed: %s", osx.ErrPathTraversal, raw)
		}
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: invalid relative path: %s", osx.ErrPathTraversal, raw)
	}
	return cleaned, nil
}

func isExcludedBase(base string) bool {
	return base == ".git" || base == ".DS_Store" || strings.EqualFold(base, "private")
}

func isExcludedRelPath(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".git" || seg == ".DS_Store" || strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func filterPrivatePaths(excluded []string) []string {
	var out []string
	for _, p := range excluded {
		if hasPrivateSegment(p) {
			out = append(out, p)
		}
	}
	return out
}

func normalizeFileMode(m fs.FileMode) string {
	if m.Perm()&0o111 != 0 {
		return "0755"
	}
	return "0644"
}

func inferDirKind(files map[string][]byte) string {
	if hasPluginManifestFile(files) {
		return KindPlugin
	}
	return KindSkill
}

func inferInlineKind(files map[string][]byte) string {
	if hasPluginManifestFile(files) {
		return KindPlugin
	}
	for p := range files {
		if path.Base(p) == "SKILL.md" {
			return KindSkill
		}
	}
	if len(files) == 1 {
		return KindFile
	}
	return KindSkill
}

func hasPluginManifestFile(files map[string][]byte) bool {
	for p := range files {
		if p == "plugin.json" || p == ".claude-plugin/plugin.json" || p == ".antigravity-plugin/plugin.json" {
			return true
		}
	}
	return false
}

func validateVersionKind(kind string) error {
	switch kind {
	case KindFile, KindSkill, KindPlugin:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidKind, kind)
	}
}

func validateOriginKind(origin string) error {
	switch origin {
	case OriginImport, OriginEdit, OriginSuggestion, OriginFix, OriginTutorial:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidOriginKind, origin)
	}
}
