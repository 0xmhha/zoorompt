// Package review implements the 3-layer prompt-engineering guide library & composer (F-16),
// guidePack plugin importer (F-30), isolated zero-tool prompt reviewer (F-18), strict verbatim
// citation/span verifier with "uncited" fallback (F-17), per-project review cache (F-19),
// and candidate-fix static security scanner integration (N-11).
//
// CRITICAL ISOLATION INVARIANT (F-18):
//   - internal/review MUST NEVER import internal/runners, internal/engine, or internal/api.
//   - internal/runners MUST NEVER import internal/review or query review/review_finding tables.
package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

var (
	// ErrInvalidGuideLayer indicates a guide layer outside "common", "vendor/<vendor>", or "model/<model>".
	ErrInvalidGuideLayer = errors.New("invalid guide layer: must be 'common', 'vendor/<vendor>', or 'model/<model>'")
	// ErrEmptyGuideText indicates a guide entry was submitted with empty or whitespace-only text.
	ErrEmptyGuideText = errors.New("guide entry text must not be empty")
	// ErrInvalidTargetModel indicates an empty or malformed target model identifier.
	ErrInvalidTargetModel = errors.New("invalid target model")
	// ErrGuideSetNotFound indicates a referenced guide_set or one of its guide entries does not exist.
	ErrGuideSetNotFound = errors.New("guide set or referenced guide entry not found")
)

// RegisterGuideInput defines the input for registering an immutable content-addressed guide entry (F-16).
type RegisterGuideInput struct {
	Layer     string `json:"layer"`               // "common" | "vendor/<vendor>" | "model/<model>"
	Title     string `json:"title,omitempty"`     // optional human title metadata
	SourceURL string `json:"sourceUrl"`           // provenance URL (F-16)
	FetchedAt string `json:"fetchedAt,omitempty"` // RFC3339 timestamp; defaults to store.NowRFC3339()
	Quote     string `json:"quote,omitempty"`     // representative verbatim quote; defaults to trimmed first line of Text
	Text      string `json:"text"`                // full guide entry text stored in CAS text_blob
}

// GuideEntryContent pairs a stored GuideEntry with its hydrated CAS text body.
type GuideEntryContent struct {
	Entry store.GuideEntry `json:"entry"`
	Text  string           `json:"text"`
}

// ValidateGuideLayer validates that layer strictly matches "common", "vendor/<vendor>",
// or "model/<model>" with a clean, single-segment non-empty suffix.
func ValidateGuideLayer(layer string) error {
	_, err := normalizeGuideLayer(layer)
	return err
}

func normalizeGuideLayer(layer string) (string, error) {
	if layer == "" || strings.TrimSpace(layer) != layer {
		return "", fmt.Errorf("%w: %q", ErrInvalidGuideLayer, layer)
	}
	if layer == "common" {
		return "common", nil
	}
	if strings.HasPrefix(layer, "vendor/") {
		seg := strings.TrimPrefix(layer, "vendor/")
		if !isValidLayerSegment(seg) {
			return "", fmt.Errorf("%w: %q", ErrInvalidGuideLayer, layer)
		}
		return "vendor/" + strings.ToLower(seg), nil
	}
	if strings.HasPrefix(layer, "model/") {
		seg := strings.TrimPrefix(layer, "model/")
		if !isValidLayerSegment(seg) {
			return "", fmt.Errorf("%w: %q", ErrInvalidGuideLayer, layer)
		}
		return "model/" + seg, nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidGuideLayer, layer)
}

func isValidLayerSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	if strings.Contains(seg, "/") || strings.Contains(seg, "\\") || strings.Contains(seg, "..") {
		return false
	}
	for _, r := range seg {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// RegisterGuideEntry validates in.Layer ("common", "vendor/<vendor>", or "model/<model>"),
// stores in.Text in CAS, computes a deterministic SHA-256 content hash, and persists the
// entry append-only via st.PutGuideEntry (F-16, N-04).
func RegisterGuideEntry(ctx context.Context, st *store.Store, in RegisterGuideInput) (store.GuideEntry, error) {
	if st == nil {
		return store.GuideEntry{}, errors.New("store is nil")
	}
	layer, err := normalizeGuideLayer(strings.TrimSpace(in.Layer))
	if err != nil {
		return store.GuideEntry{}, err
	}
	if strings.TrimSpace(in.Text) == "" {
		return store.GuideEntry{}, ErrEmptyGuideText
	}

	textBlob, _, err := st.Blobs().Put([]byte(in.Text))
	if err != nil {
		return store.GuideEntry{}, fmt.Errorf("store guide text blob: %w", err)
	}

	sourceURL := strings.TrimSpace(in.SourceURL)
	quote := in.Quote
	if quote == "" {
		quote = defaultGuideQuote(in.Text)
	}

	fetchedAt := strings.TrimSpace(in.FetchedAt)
	if fetchedAt == "" {
		fetchedAt = store.NowRFC3339()
	}

	// Deterministic content hash excludes fetchedAt so re-importing the same guide
	// on a later date produces the exact same entry hash and stable guide_set IDs.
	hashPayload := layer + "\x00" + sourceURL + "\x00" + quote + "\x00" + textBlob
	entryHash := store.HashBytes([]byte(hashPayload))

	entry := store.GuideEntry{
		Hash:      entryHash,
		Layer:     layer,
		SourceURL: sourceURL,
		FetchedAt: fetchedAt,
		Quote:     quote,
		TextBlob:  textBlob,
	}
	if err := st.PutGuideEntry(ctx, entry); err != nil {
		return store.GuideEntry{}, fmt.Errorf("put guide entry: %w", err)
	}
	return entry, nil
}

func defaultGuideQuote(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		runes := []rune(trimmed)
		if len(runes) > 240 {
			return string(runes[:240])
		}
		return trimmed
	}
	return ""
}

// InferVendorForModel infers the canonical vendor layer name for targetModel (F-16):
//   - claude-* -> "anthropic"
//   - gpt-*, o1*, o3*, o4*, codex* -> "openai"
//   - gemini-*, agy* -> "google"
//   - llama*, qwen*, mistral*, deepseek* -> "ollama"
//
// Returns "" if the vendor cannot be inferred (caller may pass an explicit vendor to ComposeGuideSet).
func InferVendorForModel(targetModel string) string {
	m := strings.ToLower(strings.TrimSpace(targetModel))
	if m == "" {
		return ""
	}
	if idx := strings.IndexByte(m, '/'); idx > 0 {
		prefix := m[:idx]
		switch prefix {
		case "anthropic", "openai", "google", "ollama":
			return prefix
		}
		m = m[idx+1:]
	}
	switch {
	case strings.HasPrefix(m, "claude-"), m == "claude":
		return "anthropic"
	case strings.HasPrefix(m, "gpt-"),
		m == "gpt",
		strings.HasPrefix(m, "o1"),
		strings.HasPrefix(m, "o3"),
		strings.HasPrefix(m, "o4"),
		strings.HasPrefix(m, "codex"):
		return "openai"
	case strings.HasPrefix(m, "gemini-"),
		m == "gemini",
		strings.HasPrefix(m, "agy"):
		return "google"
	case strings.HasPrefix(m, "llama"),
		strings.HasPrefix(m, "qwen"),
		strings.HasPrefix(m, "mistral"),
		strings.HasPrefix(m, "deepseek"):
		return "ollama"
	default:
		return ""
	}
}

// ComposeGuideSet deterministically composes the exact 3 guide layers for targetModel (F-16):
//  1. "common"
//  2. "vendor/<vendor>" (using explicit vendor if non-empty, else InferVendorForModel(targetModel))
//  3. "model/<targetModel>"
//
// Entry hashes are sorted deterministically, guide_set.id = sha256(targetModel + "\n" + json(sortedHashes)),
// persisted append-only via st.PutGuideSet, and returned along with the exact matching GuideEntry slice.
func ComposeGuideSet(ctx context.Context, st *store.Store, targetModel, vendor string) (store.GuideSet, []store.GuideEntry, error) {
	if st == nil {
		return store.GuideSet{}, nil, errors.New("store is nil")
	}
	model := strings.TrimSpace(targetModel)
	if !isValidLayerSegment(model) {
		return store.GuideSet{}, nil, fmt.Errorf("%w: %q", ErrInvalidTargetModel, targetModel)
	}

	v := strings.ToLower(strings.TrimSpace(vendor))
	if v == "" {
		v = InferVendorForModel(model)
	}
	if v != "" && !isValidLayerSegment(v) {
		return store.GuideSet{}, nil, fmt.Errorf("%w: vendor %q", ErrInvalidGuideLayer, vendor)
	}

	collected := make([]store.GuideEntry, 0)
	seen := make(map[string]struct{})
	appendExact := func(layer string) error {
		rows, err := st.ListGuideEntries(ctx, layer)
		if err != nil {
			return err
		}
		for _, g := range rows {
			if g.Layer != layer {
				continue
			}
			if _, dup := seen[g.Hash]; dup {
				continue
			}
			seen[g.Hash] = struct{}{}
			collected = append(collected, g)
		}
		return nil
	}

	if err := appendExact("common"); err != nil {
		return store.GuideSet{}, nil, fmt.Errorf("list common guides: %w", err)
	}
	if v != "" {
		if err := appendExact("vendor/" + v); err != nil {
			return store.GuideSet{}, nil, fmt.Errorf("list vendor guides: %w", err)
		}
	}
	if err := appendExact("model/" + model); err != nil {
		return store.GuideSet{}, nil, fmt.Errorf("list model guides: %w", err)
	}

	sortGuideEntriesLayered(collected)

	sortedHashes := make([]string, 0, len(collected))
	for _, g := range collected {
		sortedHashes = append(sortedHashes, g.Hash)
	}
	sort.Strings(sortedHashes)

	hashesJSON, err := json.Marshal(sortedHashes)
	if err != nil {
		return store.GuideSet{}, nil, fmt.Errorf("marshal entry hashes: %w", err)
	}

	setID := store.HashBytes([]byte(model + "\n" + string(hashesJSON)))
	gs := store.GuideSet{
		ID:          setID,
		TargetModel: model,
		EntryHashes: string(hashesJSON),
	}
	if err := st.PutGuideSet(ctx, gs); err != nil {
		return store.GuideSet{}, nil, fmt.Errorf("put guide set: %w", err)
	}
	return gs, collected, nil
}

// LoadGuideSetEntries fetches a persisted GuideSet and resolves every referenced GuideEntry.
func LoadGuideSetEntries(ctx context.Context, st *store.Store, guideSetID string) (store.GuideSet, []store.GuideEntry, error) {
	if st == nil {
		return store.GuideSet{}, nil, errors.New("store is nil")
	}
	gs, err := st.GetGuideSet(ctx, guideSetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.GuideSet{}, nil, fmt.Errorf("%w: %s", ErrGuideSetNotFound, guideSetID)
		}
		return store.GuideSet{}, nil, err
	}

	var hashes []string
	if err := json.Unmarshal([]byte(gs.EntryHashes), &hashes); err != nil {
		return store.GuideSet{}, nil, fmt.Errorf("decode guide_set entry_hashes: %w", err)
	}
	if len(hashes) == 0 {
		return gs, []store.GuideEntry{}, nil
	}

	all, err := st.ListGuideEntries(ctx, "")
	if err != nil {
		return store.GuideSet{}, nil, fmt.Errorf("list guide entries: %w", err)
	}
	byHash := make(map[string]store.GuideEntry, len(all))
	for _, g := range all {
		byHash[g.Hash] = g
	}

	entries := make([]store.GuideEntry, 0, len(hashes))
	for _, h := range hashes {
		g, ok := byHash[h]
		if !ok {
			return store.GuideSet{}, nil, fmt.Errorf("%w: missing guide_entry %s in guide_set %s", ErrGuideSetNotFound, h, gs.ID)
		}
		entries = append(entries, g)
	}
	sortGuideEntriesLayered(entries)
	return gs, entries, nil
}

// LoadGuideEntryContents hydrates the CAS text_blob for each GuideEntry.
func LoadGuideEntryContents(st *store.Store, entries []store.GuideEntry) ([]GuideEntryContent, error) {
	if st == nil {
		return nil, errors.New("store is nil")
	}
	out := make([]GuideEntryContent, 0, len(entries))
	for _, e := range entries {
		normBlob, err := store.NormalizeBlobHash(e.TextBlob)
		if err != nil {
			return nil, fmt.Errorf("invalid text_blob hash for guide %s: %w", e.Hash, err)
		}
		raw, err := st.Blobs().Get(normBlob)
		if err != nil {
			return nil, fmt.Errorf("read text_blob %s for guide %s: %w", normBlob, e.Hash, err)
		}
		out = append(out, GuideEntryContent{
			Entry: e,
			Text:  string(raw),
		})
	}
	return out, nil
}

// ImportFromGuidePack invokes a guidePack plugin (F-30, 04-plugin-api.md §5.5), validates all
// returned entries, and registers them append-only into the local guide library.
func ImportFromGuidePack(ctx context.Context, st *store.Store, invoker plugins.PluginInvoker, installID string) ([]store.GuideEntry, error) {
	return ImportFromGuidePackSince(ctx, st, invoker, installID, nil)
}

// ImportFromGuidePackSince invokes guidePack/export with an optional since cursor and registers
// all returned guide entries append-only into the local store.
func ImportFromGuidePackSince(ctx context.Context, st *store.Store, invoker plugins.PluginInvoker, installID string, since *string) ([]store.GuideEntry, error) {
	if st == nil {
		return nil, errors.New("store is nil")
	}
	if invoker == nil {
		return nil, errors.New("plugin invoker is nil")
	}
	if strings.TrimSpace(installID) == "" {
		return nil, errors.New("installID is required")
	}

	// Guide packs contain public/reference prompt-engineering rules (shareable).
	res, err := invoker.InvokeGuidePack(ctx, installID, store.ClassShareable, plugins.GuidePackExportParams{
		Since: since,
	})
	if err != nil {
		return nil, fmt.Errorf("invoke guidePack %s: %w", installID, err)
	}

	// Pre-validate every entry so an invalid pack fails cleanly before mutating the store.
	inputs := make([]RegisterGuideInput, 0, len(res.Entries))
	for i, pe := range res.Entries {
		if _, err := normalizeGuideLayer(strings.TrimSpace(pe.Layer)); err != nil {
			return nil, fmt.Errorf("guidePack entry %d: %w", i, err)
		}
		if strings.TrimSpace(pe.Text) == "" {
			return nil, fmt.Errorf("guidePack entry %d: %w", i, ErrEmptyGuideText)
		}
		inputs = append(inputs, RegisterGuideInput{
			Layer:     pe.Layer,
			Title:     pe.Title,
			SourceURL: pe.SourceURL,
			FetchedAt: pe.FetchedAt,
			Quote:     pe.Quote,
			Text:      pe.Text,
		})
	}

	out := make([]store.GuideEntry, 0, len(inputs))
	for i, in := range inputs {
		entry, err := RegisterGuideEntry(ctx, st, in)
		if err != nil {
			return nil, fmt.Errorf("register guidePack entry %d: %w", i, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

func guideLayerRank(layer string) int {
	switch {
	case layer == "common":
		return 0
	case strings.HasPrefix(layer, "vendor/"):
		return 1
	case strings.HasPrefix(layer, "model/"):
		return 2
	default:
		return 3
	}
}

func sortGuideEntriesLayered(entries []store.GuideEntry) {
	sort.Slice(entries, func(i, j int) bool {
		ri, rj := guideLayerRank(entries[i].Layer), guideLayerRank(entries[j].Layer)
		if ri != rj {
			return ri < rj
		}
		if entries[i].Layer != entries[j].Layer {
			return entries[i].Layer < entries[j].Layer
		}
		return entries[i].Hash < entries[j].Hash
	})
}
