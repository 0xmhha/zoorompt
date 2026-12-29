package plugins

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DefaultThemeID is the canonical default built-in workbench theme ID (F-50).
const DefaultThemeID = "builtin:archival-stone"

// ThemePack represents a resolved built-in or plugin-provided CSP-safe workbench theme pack (F-50).
type ThemePack struct {
	ID              string            `json:"id"`
	Source          string            `json:"source"` // "builtin" | "plugin"
	PluginInstallID *string           `json:"pluginInstallId"`
	PluginID        *string           `json:"pluginId"`
	ThemeID         string            `json:"themeId"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Author          string            `json:"author"`
	Version         string            `json:"version"`
	Appearance      string            `json:"appearance"` // "both" | "light" | "dark"
	PreviewSwatches []string          `json:"previewSwatches"`
	LightTokens     map[string]string `json:"lightTokens"`
	DarkTokens      map[string]string `json:"darkTokens"`
}

// AllowedThemeTokenKeys is the strict allow-list of CSS custom properties that
// theme plugins and built-in theme packs may customize (F-50, N-10, RT-10).
// Security-critical privacy tokens (--state-privacy-bg, --state-privacy-fg) and
// layout/font/URL tokens are intentionally excluded.
var AllowedThemeTokenKeys = map[string]struct{}{
	// Surfaces
	"--bg-canvas":    {},
	"--bg-rail":      {},
	"--bg-surface":   {},
	"--bg-elevated":  {},
	"--bg-inspector": {},
	"--bg-subtle":    {},
	"--bg-hover":     {},
	"--bg-active":    {},

	// Borders
	"--border-hairline": {},
	"--border-strong":   {},

	// Text
	"--text-primary":   {},
	"--text-secondary": {},
	"--text-muted":     {},

	// Actions & Brand
	"--action-primary-bg":        {},
	"--action-primary-fg":        {},
	"--brand-mark-fg":            {},
	"--action-primary-hover":     {},
	"--action-primary-highlight": {},

	// Semantic States & Focus (privacy badge tokens explicitly excluded)
	"--accent-focus":    {},
	"--accent-focus-bg": {},
	"--state-pass":      {},
	"--state-pass-bg":   {},
	"--state-pass-line": {},
	"--state-warn":      {},
	"--state-warn-bg":   {},
	"--state-warn-line": {},
	"--state-fail":      {},
	"--state-fail-bg":   {},
	"--state-fail-line": {},
	"--state-envfail":   {},
	"--state-envfail-bg": {},

	// Semantic Nav Zones (8 editorial OKLCH zone accents)
	"--zone-editor":     {},
	"--zone-playground": {},
	"--zone-timeline":   {},
	"--zone-playbook":   {},
	"--zone-plugins":    {},
	"--zone-publish":    {},
	"--zone-tutorials":  {},
	"--zone-settings":   {},

	// Context Ledger 9 Segments (F-47)
	"--seg-harness-system":   {},
	"--seg-author-prompt":    {},
	"--seg-skill-body":       {},
	"--seg-tool-definitions": {},
	"--seg-harness-reminder": {},
	"--seg-user-input":       {},
	"--seg-assistant-history": {},
	"--seg-tool-results":     {},
	"--seg-excluded-private": {},

	// Diff & Track
	"--diff-add-bg":   {},
	"--diff-add-word": {},
	"--diff-del-bg":   {},
	"--diff-del-word": {},
	"--diff-mod-bg":   {},
	"--diff-mod-word": {},
	"--track-shared":  {},

	// Radii
	"--radius-modal":   {},
	"--radius-panel":   {},
	"--radius-control": {},
	"--radius-micro":   {},
}

var (
	forbiddenPrivacyTokenKeys = map[string]struct{}{
		"--state-privacy-bg": {},
		"--state-privacy-fg": {},
	}

	reThemeID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

	// Bounded pixel radii: 0 or 0px..24px.
	reThemeRadius = regexp.MustCompile(`^(0|([0-9]|1[0-9]|2[0-4])px)$`)

	// Strict inset top-edge highlight grammar for --action-primary-highlight.
	reThemeHighlight = regexp.MustCompile(`^inset\s+0\s+1px\s+0\s+rgba\(\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*(0|1|0?\.[0-9]+)\s*\)$`)

	// Strict CSS color value grammars.
	reColorHex      = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	reColorOKLCH    = regexp.MustCompile(`^oklch\(\s*([0-9]+(?:\.[0-9]+)?%?)\s+([0-9]+(?:\.[0-9]+)?)\s+([0-9]+(?:\.[0-9]+)?(?:deg)?)(?:\s*/\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$`)
	reColorRGBComma = regexp.MustCompile(`^rgba?\(\s*([0-9]+(?:\.[0-9]+)?%?)\s*,\s*([0-9]+(?:\.[0-9]+)?%?)\s*,\s*([0-9]+(?:\.[0-9]+)?%?)(?:\s*,\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$`)
	reColorRGBSpace = regexp.MustCompile(`^rgba?\(\s*([0-9]+(?:\.[0-9]+)?%?)\s+([0-9]+(?:\.[0-9]+)?%?)\s+([0-9]+(?:\.[0-9]+)?%?)(?:\s*/\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$`)
	reColorHSLComma = regexp.MustCompile(`^hsla?\(\s*([0-9]+(?:\.[0-9]+)?(?:deg)?)\s*,\s*([0-9]+(?:\.[0-9]+)?)%\s*,\s*([0-9]+(?:\.[0-9]+)?)%(?:\s*,\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$`)
	reColorHSLSpace = regexp.MustCompile(`^hsla?\(\s*([0-9]+(?:\.[0-9]+)?(?:deg)?)\s+([0-9]+(?:\.[0-9]+)?)%\s+([0-9]+(?:\.[0-9]+)?)%(?:\s*/\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$`)

	dangerousCSSSubstrings = []string{
		"url(",
		"@import",
		"expression(",
		"javascript:",
		"data:",
		"http://",
		"https://",
		";",
		"{",
		"}",
		"</style",
		"/*",
		"*/",
		`\`,
		"<",
		">",
		"\n",
		"\r",
	}
)

const (
	maxThemeTokenValueLen = 96
	maxThemeNameRunes     = 80
	maxThemeDescRunes     = 400
	maxThemeMetaRunes     = 80
	minOKLCHLightnessDiff = 0.42
	minWCAGContrastRatio  = 4.5
)

type parsedColor struct {
	isOKLCH bool
	oklchL  float64 // [0, 1]
	oklchC  float64
	oklchH  float64 // degrees
	srgbR   float64 // [0, 1]
	srgbG   float64 // [0, 1]
	srgbB   float64 // [0, 1]
	alpha   float64 // [0, 1]
}

// SanitizeThemeTokens validates and normalizes a ThemeTokensResult against the
// CSP-safe allow-list, CSS value grammar, and readability contrast invariants (F-50, N-10, RT-10).
func SanitizeThemeTokens(raw ThemeTokensResult) (ThemeTokensResult, error) {
	themeID := strings.TrimSpace(raw.ThemeID)
	if !reThemeID.MatchString(themeID) {
		return ThemeTokensResult{}, fmt.Errorf("%w: invalid themeId %q (must match ^[a-z0-9][a-z0-9._-]{0,63}$)", ErrInvalidThemeTokens, themeID)
	}

	name := strings.TrimSpace(raw.Name)
	if name == "" {
		return ThemeTokensResult{}, fmt.Errorf("%w: theme name must not be empty", ErrInvalidThemeTokens)
	}
	if utf8.RuneCountInString(name) > maxThemeNameRunes || hasControlChars(name) {
		return ThemeTokensResult{}, fmt.Errorf("%w: theme name exceeds %d characters or contains control characters", ErrInvalidThemeTokens, maxThemeNameRunes)
	}

	description := strings.TrimSpace(raw.Description)
	if utf8.RuneCountInString(description) > maxThemeDescRunes || hasControlChars(description) {
		return ThemeTokensResult{}, fmt.Errorf("%w: theme description exceeds %d characters or contains control characters", ErrInvalidThemeTokens, maxThemeDescRunes)
	}

	author := strings.TrimSpace(raw.Author)
	if utf8.RuneCountInString(author) > maxThemeMetaRunes || hasControlChars(author) {
		return ThemeTokensResult{}, fmt.Errorf("%w: theme author exceeds %d characters or contains control characters", ErrInvalidThemeTokens, maxThemeMetaRunes)
	}

	version := strings.TrimSpace(raw.Version)
	if utf8.RuneCountInString(version) > maxThemeMetaRunes || hasControlChars(version) {
		return ThemeTokensResult{}, fmt.Errorf("%w: theme version exceeds %d characters or contains control characters", ErrInvalidThemeTokens, maxThemeMetaRunes)
	}

	appearance := strings.ToLower(strings.TrimSpace(raw.Appearance))
	if appearance == "" {
		appearance = "both"
	}
	switch appearance {
	case "both", "light", "dark":
	default:
		return ThemeTokensResult{}, fmt.Errorf("%w: invalid appearance %q (must be both, light, or dark)", ErrInvalidThemeTokens, appearance)
	}

	lightTokens, err := sanitizeTokenMap("lightTokens", raw.LightTokens)
	if err != nil {
		return ThemeTokensResult{}, err
	}
	darkTokens, err := sanitizeTokenMap("darkTokens", raw.DarkTokens)
	if err != nil {
		return ThemeTokensResult{}, err
	}

	var swatches []string
	if len(raw.PreviewSwatches) > 0 {
		if len(raw.PreviewSwatches) < 3 || len(raw.PreviewSwatches) > 6 {
			return ThemeTokensResult{}, fmt.Errorf("%w: previewSwatches must contain 3 to 6 valid CSS colors (got %d)", ErrInvalidThemeTokens, len(raw.PreviewSwatches))
		}
		swatches = make([]string, 0, len(raw.PreviewSwatches))
		for i, sw := range raw.PreviewSwatches {
			cleaned, err := sanitizeCSSColorValue(fmt.Sprintf("previewSwatches[%d]", i), sw)
			if err != nil {
				return ThemeTokensResult{}, err
			}
			swatches = append(swatches, cleaned)
		}
	} else {
		swatches = derivePreviewSwatches(lightTokens, darkTokens)
	}

	return ThemeTokensResult{
		ThemeID:         themeID,
		Name:            name,
		Description:     description,
		Author:          author,
		Version:         version,
		Appearance:      appearance,
		PreviewSwatches: swatches,
		LightTokens:     lightTokens,
		DarkTokens:      darkTokens,
	}, nil
}

func sanitizeTokenMap(mapLabel string, tokens map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(tokens))
	if len(tokens) == 0 {
		return out, nil
	}

	keys := make([]string, 0, len(tokens))
	for k := range tokens {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parsedColors := make(map[string]parsedColor, len(tokens))

	for _, key := range keys {
		if _, isPrivacy := forbiddenPrivacyTokenKeys[key]; isPrivacy {
			return nil, fmt.Errorf("%w: %s token %q is security-immutable and forbidden from theme override", ErrInvalidThemeTokens, mapLabel, key)
		}
		if _, allowed := AllowedThemeTokenKeys[key]; !allowed {
			return nil, fmt.Errorf("%w: %s contains disallowed CSS token %q", ErrInvalidThemeTokens, mapLabel, key)
		}

		val := strings.TrimSpace(tokens[key])
		if err := checkCommonCSSValueSafety(mapLabel+"."+key, val); err != nil {
			return nil, err
		}

		switch {
		case strings.HasPrefix(key, "--radius-"):
			if !reThemeRadius.MatchString(val) {
				return nil, fmt.Errorf("%w: %s.%s has invalid radius %q (expected 0 or 0px..24px)", ErrInvalidThemeTokens, mapLabel, key, val)
			}
		case key == "--action-primary-highlight":
			if val != "none" {
				if err := validateHighlightValue(val); err != nil {
					return nil, fmt.Errorf("%w: %s.%s: %v", ErrInvalidThemeTokens, mapLabel, key, err)
				}
			}
		default:
			pc, err := parseAndValidateCSSColor(val)
			if err != nil {
				return nil, fmt.Errorf("%w: %s.%s: %v", ErrInvalidThemeTokens, mapLabel, key, err)
			}
			parsedColors[key] = pc
		}

		out[key] = val
	}

	// Contrast safety checks: prevent invisible or unreadable text/background pairs (RT-10).
	if textCol, hasText := parsedColors["--text-primary"]; hasText {
		if bgCanvas, hasCanvas := parsedColors["--bg-canvas"]; hasCanvas {
			if err := verifyReadableContrast(mapLabel, "--bg-canvas", bgCanvas, "--text-primary", textCol); err != nil {
				return nil, err
			}
		}
		if bgSurface, hasSurface := parsedColors["--bg-surface"]; hasSurface {
			if err := verifyReadableContrast(mapLabel, "--bg-surface", bgSurface, "--text-primary", textCol); err != nil {
				return nil, err
			}
		}
	}

	return out, nil
}

func sanitizeCSSColorValue(label, raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if err := checkCommonCSSValueSafety(label, val); err != nil {
		return "", err
	}
	if _, err := parseAndValidateCSSColor(val); err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrInvalidThemeTokens, label, err)
	}
	return val, nil
}

func checkCommonCSSValueSafety(label, val string) error {
	if val == "" {
		return fmt.Errorf("%w: %s must not be empty", ErrInvalidThemeTokens, label)
	}
	if len(val) > maxThemeTokenValueLen {
		return fmt.Errorf("%w: %s exceeds maximum length of %d bytes", ErrInvalidThemeTokens, label, maxThemeTokenValueLen)
	}
	if hasControlChars(val) {
		return fmt.Errorf("%w: %s contains control characters", ErrInvalidThemeTokens, label)
	}
	lower := strings.ToLower(val)
	for _, bad := range dangerousCSSSubstrings {
		if strings.Contains(lower, bad) {
			return fmt.Errorf("%w: %s contains forbidden CSS sequence %q", ErrInvalidThemeTokens, label, bad)
		}
	}
	return nil
}

func validateHighlightValue(val string) error {
	m := reThemeHighlight.FindStringSubmatch(val)
	if m == nil {
		return fmt.Errorf("invalid highlight value %q", val)
	}
	for i := 1; i <= 3; i++ {
		n, err := strconv.Atoi(m[i])
		if err != nil || n < 0 || n > 255 {
			return fmt.Errorf("highlight RGB channel out of range: %q", m[i])
		}
	}
	a, err := strconv.ParseFloat(m[4], 64)
	if err != nil || a < 0 || a > 1 {
		return fmt.Errorf("highlight alpha out of range: %q", m[4])
	}
	return nil
}

func parseAndValidateCSSColor(val string) (parsedColor, error) {
	if m := reColorHex.FindStringSubmatch(val); m != nil {
		return parseHexColor(m[1])
	}
	if m := reColorOKLCH.FindStringSubmatch(val); m != nil {
		return parseOKLCHColor(m[1], m[2], m[3], m[4])
	}
	if m := reColorRGBComma.FindStringSubmatch(val); m != nil {
		return parseRGBColor(m[1], m[2], m[3], m[4])
	}
	if m := reColorRGBSpace.FindStringSubmatch(val); m != nil {
		return parseRGBColor(m[1], m[2], m[3], m[4])
	}
	if m := reColorHSLComma.FindStringSubmatch(val); m != nil {
		return parseHSLColor(m[1], m[2], m[3], m[4])
	}
	if m := reColorHSLSpace.FindStringSubmatch(val); m != nil {
		return parseHSLColor(m[1], m[2], m[3], m[4])
	}
	return parsedColor{}, fmt.Errorf("unsupported or malformed CSS color %q", val)
}

func parseHexColor(digits string) (parsedColor, error) {
	var r, g, b, a uint64
	var err error
	a = 255
	switch len(digits) {
	case 3:
		r, err = strconv.ParseUint(digits[0:1]+digits[0:1], 16, 8)
		if err != nil {
			return parsedColor{}, err
		}
		g, err = strconv.ParseUint(digits[1:2]+digits[1:2], 16, 8)
		if err != nil {
			return parsedColor{}, err
		}
		b, err = strconv.ParseUint(digits[2:3]+digits[2:3], 16, 8)
		if err != nil {
			return parsedColor{}, err
		}
	case 6, 8:
		r, err = strconv.ParseUint(digits[0:2], 16, 8)
		if err != nil {
			return parsedColor{}, err
		}
		g, err = strconv.ParseUint(digits[2:4], 16, 8)
		if err != nil {
			return parsedColor{}, err
		}
		b, err = strconv.ParseUint(digits[4:6], 16, 8)
		if err != nil {
			return parsedColor{}, err
		}
		if len(digits) == 8 {
			a, err = strconv.ParseUint(digits[6:8], 16, 8)
			if err != nil {
				return parsedColor{}, err
			}
		}
	default:
		return parsedColor{}, fmt.Errorf("invalid hex color length")
	}
	return parsedColor{
		srgbR: float64(r) / 255.0,
		srgbG: float64(g) / 255.0,
		srgbB: float64(b) / 255.0,
		alpha: float64(a) / 255.0,
	}, nil
}

func parseOKLCHColor(lStr, cStr, hStr, aStr string) (parsedColor, error) {
	lVal, err := parseUnitOrPercent(lStr, 1.0)
	if err != nil {
		return parsedColor{}, fmt.Errorf("invalid oklch lightness %q", lStr)
	}
	cVal, err := strconv.ParseFloat(cStr, 64)
	if err != nil || cVal < 0 || cVal > 0.5 {
		return parsedColor{}, fmt.Errorf("invalid oklch chroma %q (expected 0..0.5)", cStr)
	}
	hTrim := strings.TrimSuffix(hStr, "deg")
	hVal, err := strconv.ParseFloat(hTrim, 64)
	if err != nil || hVal < 0 || hVal > 360 {
		return parsedColor{}, fmt.Errorf("invalid oklch hue %q (expected 0..360)", hStr)
	}
	alpha := 1.0
	if aStr != "" {
		alpha, err = parseUnitOrPercent(aStr, 1.0)
		if err != nil {
			return parsedColor{}, fmt.Errorf("invalid oklch alpha %q", aStr)
		}
	}
	return parsedColor{
		isOKLCH: true,
		oklchL:  lVal,
		oklchC:  cVal,
		oklchH:  hVal,
		alpha:   alpha,
	}, nil
}

func parseRGBColor(rStr, gStr, bStr, aStr string) (parsedColor, error) {
	rVal, err := parseRGBChannel(rStr)
	if err != nil {
		return parsedColor{}, fmt.Errorf("invalid rgb red channel %q", rStr)
	}
	gVal, err := parseRGBChannel(gStr)
	if err != nil {
		return parsedColor{}, fmt.Errorf("invalid rgb green channel %q", gStr)
	}
	bVal, err := parseRGBChannel(bStr)
	if err != nil {
		return parsedColor{}, fmt.Errorf("invalid rgb blue channel %q", bStr)
	}
	alpha := 1.0
	if aStr != "" {
		alpha, err = parseUnitOrPercent(aStr, 1.0)
		if err != nil {
			return parsedColor{}, fmt.Errorf("invalid rgb alpha %q", aStr)
		}
	}
	return parsedColor{
		srgbR: rVal,
		srgbG: gVal,
		srgbB: bVal,
		alpha: alpha,
	}, nil
}

func parseHSLColor(hStr, sStr, lStr, aStr string) (parsedColor, error) {
	hTrim := strings.TrimSuffix(hStr, "deg")
	h, err := strconv.ParseFloat(hTrim, 64)
	if err != nil || h < 0 || h > 360 {
		return parsedColor{}, fmt.Errorf("invalid hsl hue %q", hStr)
	}
	s, err := strconv.ParseFloat(sStr, 64)
	if err != nil || s < 0 || s > 100 {
		return parsedColor{}, fmt.Errorf("invalid hsl saturation %q", sStr)
	}
	l, err := strconv.ParseFloat(lStr, 64)
	if err != nil || l < 0 || l > 100 {
		return parsedColor{}, fmt.Errorf("invalid hsl lightness %q", lStr)
	}
	alpha := 1.0
	if aStr != "" {
		alpha, err = parseUnitOrPercent(aStr, 1.0)
		if err != nil {
			return parsedColor{}, fmt.Errorf("invalid hsl alpha %q", aStr)
		}
	}
	r, g, b := hslToSRGB(h, s/100.0, l/100.0)
	return parsedColor{
		srgbR: r,
		srgbG: g,
		srgbB: b,
		alpha: alpha,
	}, nil
}

func parseRGBChannel(s string) (float64, error) {
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil || v < 0 || v > 100 {
			return 0, fmt.Errorf("percent out of range")
		}
		return v / 100.0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || v > 255 {
		return 0, fmt.Errorf("channel out of range")
	}
	return v / 255.0, nil
}

func parseUnitOrPercent(s string, maxUnit float64) (float64, error) {
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil || v < 0 || v > 100 {
			return 0, fmt.Errorf("percent out of range")
		}
		return (v / 100.0) * maxUnit, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || v > maxUnit {
		return 0, fmt.Errorf("value out of range")
	}
	return v, nil
}

func hslToSRGB(hDeg, s, l float64) (float64, float64, float64) {
	c := (1 - math.Abs(2*l-1)) * s
	hPrime := math.Mod(hDeg, 360) / 60.0
	x := c * (1 - math.Abs(math.Mod(hPrime, 2)-1))
	var r1, g1, b1 float64
	switch {
	case hPrime < 1:
		r1, g1, b1 = c, x, 0
	case hPrime < 2:
		r1, g1, b1 = x, c, 0
	case hPrime < 3:
		r1, g1, b1 = 0, c, x
	case hPrime < 4:
		r1, g1, b1 = 0, x, c
	case hPrime < 5:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	m := l - c/2.0
	return clamp01(r1 + m), clamp01(g1 + m), clamp01(b1 + m)
}

func verifyReadableContrast(mapLabel, bgKey string, bg parsedColor, fgKey string, fg parsedColor) error {
	if bg.alpha < 0.85 || fg.alpha < 0.85 {
		return fmt.Errorf("%w: %s %s/%s must be opaque (alpha >= 0.85) for contrast safety", ErrInvalidThemeTokens, mapLabel, bgKey, fgKey)
	}
	if bg.isOKLCH && fg.isOKLCH {
		diff := math.Abs(bg.oklchL - fg.oklchL)
		if diff < minOKLCHLightnessDiff {
			return fmt.Errorf("%w: %s contrast between %s and %s is unreadable (oklch |L1-L2|=%.3f < %.2f)", ErrInvalidThemeTokens, mapLabel, bgKey, fgKey, diff, minOKLCHLightnessDiff)
		}
		return nil
	}
	y1 := bg.relativeLuminance()
	y2 := fg.relativeLuminance()
	hi, lo := y1, y2
	if lo > hi {
		hi, lo = lo, hi
	}
	ratio := (hi + 0.05) / (lo + 0.05)
	if ratio < minWCAGContrastRatio {
		return fmt.Errorf("%w: %s contrast between %s and %s is unreadable (WCAG ratio %.2f < %.1f)", ErrInvalidThemeTokens, mapLabel, bgKey, fgKey, ratio, minWCAGContrastRatio)
	}
	return nil
}

func (c parsedColor) relativeLuminance() float64 {
	if c.isOKLCH {
		rad := c.oklchH * math.Pi / 180.0
		a := c.oklchC * math.Cos(rad)
		b := c.oklchC * math.Sin(rad)
		lPrime := c.oklchL + 0.3963377774*a + 0.2158037573*b
		mPrime := c.oklchL - 0.1055613458*a - 0.0638541728*b
		sPrime := c.oklchL - 0.0894841775*a - 1.2914855480*b
		l := lPrime * lPrime * lPrime
		m := mPrime * mPrime * mPrime
		s := sPrime * sPrime * sPrime
		rLin := clamp01(+4.0767416621*l - 3.3077115913*m + 0.2309699292*s)
		gLin := clamp01(-1.2684380046*l + 2.6097574011*m - 0.3413193965*s)
		bLin := clamp01(-0.0041960863*l - 0.7034186147*m + 1.7076147010*s)
		return 0.2126*rLin + 0.7152*gLin + 0.0722*bLin
	}
	return 0.2126*linearizeSRGB(c.srgbR) + 0.7152*linearizeSRGB(c.srgbG) + 0.0722*linearizeSRGB(c.srgbB)
}

func linearizeSRGB(v float64) float64 {
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func derivePreviewSwatches(lightTokens, darkTokens map[string]string) []string {
	candidates := []struct {
		m   map[string]string
		key string
	}{
		{lightTokens, "--bg-canvas"},
		{darkTokens, "--bg-canvas"},
		{lightTokens, "--action-primary-bg"},
		{darkTokens, "--action-primary-bg"},
		{lightTokens, "--accent-focus"},
		{darkTokens, "--accent-focus"},
		{lightTokens, "--state-pass"},
		{darkTokens, "--state-pass"},
		{lightTokens, "--zone-editor"},
		{darkTokens, "--zone-editor"},
	}
	out := make([]string, 0, 5)
	seen := make(map[string]bool, 5)
	for _, c := range candidates {
		if len(out) >= 5 {
			break
		}
		if v, ok := c.m[c.key]; ok && v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	defaults := []string{
		"oklch(0.972 0.004 80)",
		"oklch(0.135 0.003 260)",
		"#141416",
		"oklch(0.52 0.14 255)",
		"oklch(0.48 0.12 155)",
	}
	for _, d := range defaults {
		if len(out) >= 4 {
			break
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// BuiltinThemePacks returns the canonical set of built-in CSP-safe workbench theme packs (F-50).
// Every returned ThemePack carries defensive map/slice copies so callers cannot mutate defaults.
func BuiltinThemePacks() []ThemePack {
	return []ThemePack{
		{
			ID:              DefaultThemeID,
			Source:          "builtin",
			PluginInstallID: nil,
			PluginID:        nil,
			ThemeID:         "archival-stone",
			Name:            "Archival Stone",
			Description:     "Default warm archival paper-stone light & deep charcoal dark with restrained editorial OKLCH accents.",
			Author:          "zoorompt",
			Version:         "1.0.0",
			Appearance:      "both",
			PreviewSwatches: []string{
				"oklch(0.972 0.004 80)",
				"oklch(0.135 0.003 260)",
				"#141416",
				"oklch(0.52 0.14 255)",
				"oklch(0.48 0.12 155)",
			},
			LightTokens: map[string]string{},
			DarkTokens:  map[string]string{},
		},
		{
			ID:              "builtin:midnight-ink",
			Source:          "builtin",
			PluginInstallID: nil,
			PluginID:        nil,
			ThemeID:         "midnight-ink",
			Name:            "Midnight Ink",
			Description:     "Deep obsidian-indigo cockpit dark & cool ink-paper light with refined indigo, emerald, and amber accents.",
			Author:          "zoorompt",
			Version:         "1.0.0",
			Appearance:      "both",
			PreviewSwatches: []string{
				"oklch(0.142 0.020 268)",
				"oklch(0.968 0.008 258)",
				"#1A2138",
				"oklch(0.66 0.16 264)",
				"oklch(0.70 0.14 162)",
			},
			LightTokens: cloneStringMap(midnightInkLightTokens),
			DarkTokens:  cloneStringMap(midnightInkDarkTokens),
		},
		{
			ID:              "builtin:paper-studio",
			Source:          "builtin",
			PluginInstallID: nil,
			PluginID:        nil,
			ThemeID:         "paper-studio",
			Name:            "Paper Studio",
			Description:     "Daylight-first warm editorial paper & deep espresso-slate dark with crisp typographic contrast.",
			Author:          "zoorompt",
			Version:         "1.0.0",
			Appearance:      "both",
			PreviewSwatches: []string{
				"oklch(0.982 0.011 88)",
				"oklch(0.155 0.012 52)",
				"#2B2118",
				"oklch(0.52 0.13 42)",
				"oklch(0.46 0.11 152)",
			},
			LightTokens: cloneStringMap(paperStudioLightTokens),
			DarkTokens:  cloneStringMap(paperStudioDarkTokens),
		},
	}
}

var midnightInkLightTokens = map[string]string{
	"--bg-canvas":              "oklch(0.968 0.008 258)",
	"--bg-rail":                "oklch(0.946 0.011 258)",
	"--bg-surface":             "oklch(0.996 0.003 258)",
	"--bg-elevated":            "oklch(1 0 0)",
	"--bg-inspector":           "oklch(0.978 0.007 258)",
	"--bg-subtle":              "oklch(0.940 0.010 258)",
	"--bg-hover":               "oklch(0.930 0.012 258)",
	"--bg-active":              "oklch(0.912 0.016 258)",
	"--border-hairline":        "rgba(24, 32, 58, 0.09)",
	"--border-strong":          "rgba(24, 32, 58, 0.20)",
	"--text-primary":           "oklch(0.18 0.022 265)",
	"--text-secondary":         "oklch(0.43 0.024 262)",
	"--text-muted":             "oklch(0.56 0.018 260)",
	"--action-primary-bg":      "#1A2138",
	"--action-primary-fg":      "#F5F7FF",
	"--brand-mark-fg":          "#FFFFFF",
	"--action-primary-hover":   "#253052",
	"--action-primary-highlight": "inset 0 1px 0 rgba(255, 255, 255, 0.16)",
	"--accent-focus":           "oklch(0.52 0.16 264)",
	"--accent-focus-bg":        "rgba(58, 86, 212, 0.10)",
	"--state-pass":             "oklch(0.48 0.13 162)",
	"--state-pass-bg":          "rgba(18, 128, 92, 0.09)",
	"--state-pass-line":        "rgba(18, 128, 92, 0.26)",
	"--state-warn":             "oklch(0.57 0.14 70)",
	"--state-warn-bg":          "rgba(190, 118, 22, 0.10)",
	"--state-warn-line":        "rgba(190, 118, 22, 0.28)",
	"--state-fail":             "oklch(0.50 0.16 22)",
	"--state-fail-bg":          "rgba(190, 48, 52, 0.09)",
	"--state-fail-line":        "rgba(190, 48, 52, 0.26)",
	"--zone-editor":            "oklch(0.52 0.15 264)",
	"--zone-playground":        "oklch(0.50 0.14 195)",
	"--zone-timeline":          "oklch(0.49 0.13 162)",
	"--zone-playbook":          "oklch(0.54 0.14 70)",
	"--zone-plugins":           "oklch(0.52 0.14 300)",
	"--zone-publish":           "oklch(0.51 0.15 235)",
	"--zone-tutorials":         "oklch(0.52 0.13 145)",
	"--zone-settings":          "oklch(0.47 0.03 260)",
}

var midnightInkDarkTokens = map[string]string{
	"--bg-canvas":              "oklch(0.142 0.020 268)",
	"--bg-rail":                "oklch(0.120 0.022 268)",
	"--bg-surface":             "oklch(0.176 0.022 268)",
	"--bg-elevated":            "oklch(0.214 0.024 268)",
	"--bg-inspector":           "oklch(0.158 0.020 268)",
	"--bg-subtle":              "oklch(0.195 0.022 268)",
	"--bg-hover":               "oklch(0.242 0.026 268)",
	"--bg-active":              "oklch(0.272 0.030 268)",
	"--border-hairline":        "rgba(196, 210, 255, 0.09)",
	"--border-strong":          "rgba(196, 210, 255, 0.20)",
	"--text-primary":           "oklch(0.935 0.012 260)",
	"--text-secondary":         "oklch(0.71 0.020 262)",
	"--text-muted":             "oklch(0.57 0.018 262)",
	"--action-primary-bg":      "#E5EBFF",
	"--action-primary-fg":      "#0E1324",
	"--brand-mark-fg":          "#0E1324",
	"--action-primary-hover":   "#FFFFFF",
	"--action-primary-highlight": "inset 0 1px 0 rgba(255, 255, 255, 0.55)",
	"--accent-focus":           "oklch(0.72 0.14 262)",
	"--accent-focus-bg":        "rgba(116, 146, 248, 0.15)",
	"--state-pass":             "oklch(0.73 0.14 162)",
	"--state-pass-bg":          "rgba(66, 202, 148, 0.12)",
	"--state-pass-line":        "rgba(66, 202, 148, 0.30)",
	"--state-warn":             "oklch(0.78 0.14 75)",
	"--state-warn-bg":          "rgba(232, 174, 72, 0.13)",
	"--state-warn-line":        "rgba(232, 174, 72, 0.32)",
	"--state-fail":             "oklch(0.68 0.16 22)",
	"--state-fail-bg":          "rgba(240, 108, 104, 0.12)",
	"--state-fail-line":        "rgba(240, 108, 104, 0.30)",
	"--zone-editor":            "oklch(0.73 0.14 262)",
	"--zone-playground":        "oklch(0.74 0.12 195)",
	"--zone-timeline":          "oklch(0.73 0.14 162)",
	"--zone-playbook":          "oklch(0.77 0.13 75)",
	"--zone-plugins":           "oklch(0.74 0.13 300)",
	"--zone-publish":           "oklch(0.73 0.13 235)",
	"--zone-tutorials":         "oklch(0.74 0.13 145)",
	"--zone-settings":          "oklch(0.68 0.03 260)",
}

var paperStudioLightTokens = map[string]string{
	"--bg-canvas":              "oklch(0.982 0.011 88)",
	"--bg-rail":                "oklch(0.960 0.014 86)",
	"--bg-surface":             "oklch(0.997 0.005 90)",
	"--bg-elevated":            "oklch(1 0 0)",
	"--bg-inspector":           "oklch(0.974 0.010 88)",
	"--bg-subtle":              "oklch(0.952 0.013 86)",
	"--bg-hover":               "oklch(0.942 0.015 85)",
	"--bg-active":              "oklch(0.922 0.018 84)",
	"--border-hairline":        "rgba(43, 33, 24, 0.09)",
	"--border-strong":          "rgba(43, 33, 24, 0.21)",
	"--text-primary":           "oklch(0.20 0.018 52)",
	"--text-secondary":         "oklch(0.44 0.018 55)",
	"--text-muted":             "oklch(0.56 0.014 58)",
	"--action-primary-bg":      "#2B2118",
	"--action-primary-fg":      "#FAF6F0",
	"--brand-mark-fg":          "#FAF6F0",
	"--action-primary-hover":   "#3F3124",
	"--action-primary-highlight": "inset 0 1px 0 rgba(255, 248, 236, 0.16)",
	"--accent-focus":           "oklch(0.52 0.13 42)",
	"--accent-focus-bg":        "rgba(168, 88, 38, 0.10)",
	"--state-pass":             "oklch(0.46 0.11 152)",
	"--state-pass-bg":          "rgba(24, 118, 72, 0.085)",
	"--state-pass-line":        "rgba(24, 118, 72, 0.25)",
	"--state-warn":             "oklch(0.55 0.14 62)",
	"--state-warn-bg":          "rgba(182, 102, 20, 0.095)",
	"--state-warn-line":        "rgba(182, 102, 20, 0.28)",
	"--state-fail":             "oklch(0.48 0.15 26)",
	"--state-fail-bg":          "rgba(178, 46, 38, 0.085)",
	"--state-fail-line":        "rgba(178, 46, 38, 0.26)",
	"--zone-editor":            "oklch(0.50 0.13 42)",
	"--zone-playground":        "oklch(0.48 0.11 182)",
	"--zone-timeline":          "oklch(0.46 0.11 152)",
	"--zone-playbook":          "oklch(0.54 0.13 68)",
	"--zone-plugins":           "oklch(0.49 0.12 315)",
	"--zone-publish":           "oklch(0.49 0.12 248)",
	"--zone-tutorials":         "oklch(0.48 0.11 132)",
	"--zone-settings":          "oklch(0.46 0.02 60)",
}

var paperStudioDarkTokens = map[string]string{
	"--bg-canvas":              "oklch(0.155 0.012 52)",
	"--bg-rail":                "oklch(0.132 0.012 52)",
	"--bg-surface":             "oklch(0.188 0.014 54)",
	"--bg-elevated":            "oklch(0.224 0.015 55)",
	"--bg-inspector":           "oklch(0.168 0.012 52)",
	"--bg-subtle":              "oklch(0.205 0.014 54)",
	"--bg-hover":               "oklch(0.250 0.016 56)",
	"--bg-active":              "oklch(0.280 0.018 58)",
	"--border-hairline":        "rgba(250, 240, 224, 0.08)",
	"--border-strong":          "rgba(250, 240, 224, 0.18)",
	"--text-primary":           "oklch(0.935 0.012 82)",
	"--text-secondary":         "oklch(0.71 0.016 74)",
	"--text-muted":             "oklch(0.57 0.014 68)",
	"--action-primary-bg":      "#F3EAE0",
	"--action-primary-fg":      "#1A140F",
	"--brand-mark-fg":          "#1A140F",
	"--action-primary-hover":   "#FFF9F2",
	"--action-primary-highlight": "inset 0 1px 0 rgba(255, 255, 255, 0.50)",
	"--accent-focus":           "oklch(0.73 0.13 50)",
	"--accent-focus-bg":        "rgba(224, 146, 86, 0.14)",
	"--state-pass":             "oklch(0.72 0.12 152)",
	"--state-pass-bg":          "rgba(76, 190, 134, 0.11)",
	"--state-pass-line":        "rgba(76, 190, 134, 0.28)",
	"--state-warn":             "oklch(0.77 0.13 72)",
	"--state-warn-bg":          "rgba(226, 166, 76, 0.13)",
	"--state-warn-line":        "rgba(226, 166, 76, 0.30)",
	"--state-fail":             "oklch(0.68 0.15 26)",
	"--state-fail-bg":          "rgba(236, 108, 98, 0.11)",
	"--state-fail-line":        "rgba(236, 108, 98, 0.28)",
	"--zone-editor":            "oklch(0.74 0.13 50)",
	"--zone-playground":        "oklch(0.73 0.11 182)",
	"--zone-timeline":          "oklch(0.72 0.12 152)",
	"--zone-playbook":          "oklch(0.77 0.13 72)",
	"--zone-plugins":           "oklch(0.73 0.12 315)",
	"--zone-publish":           "oklch(0.72 0.12 248)",
	"--zone-tutorials":         "oklch(0.73 0.11 132)",
	"--zone-settings":          "oklch(0.68 0.02 68)",
}
