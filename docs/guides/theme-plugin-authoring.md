# zoorompt Custom Theme Plugin Authoring Guide

> **Audience**: Theme designers, workspace power users, and plugin authors building custom workbench themes for **zoorompt** (`F-50`, `N-10`, `RT-10`).
> **Enforcement Source of Truth**:
> - Backend sanitizer: [`internal/plugins/theme.go`](../../internal/plugins/theme.go) (`SanitizeThemeTokens`, `AllowedThemeTokenKeys`)
> - Frontend runtime engine: [`web/src/utils/themeEngine.ts`](../../web/src/utils/themeEngine.ts) (`ALLOWED_THEME_TOKEN_KEYS`, `buildSafeThemeCSS`)
> - Built-in baseline tokens: [`web/src/styles/tokens.css`](../../web/src/styles/tokens.css)

---

## 1. Design Philosophy & Color Architecture (90 / 8 / 2 Rule)

zoorompt is a high-density prompt engineering workbench where code, diffs, execution timelines, and token ledgers compete for attention. Custom theme plugins **must** maintain visual calm and rapid scanability using the **90 / 8 / 2 chromatic budget**:

| Budget | Surface / Role | OKLCH Guidance | Purpose |
| :--- | :--- | :--- | :--- |
| **90%** | Canvas, Rail, Surface, Elevated cards | Neutral / barely-tinted paper or charcoal (`C <= 0.025`) | Keeps prompt text, markdown syntax, and diff badges effortless to read for long sessions. |
| **8%** | Hairlines, secondary text, muted metadata, hover/active states | Subtle tonal steps along the same neutral hue (`ΔL = 0.02–0.04` per elevation layer) | Establishes visual hierarchy without noisy drop shadows or thick borders. |
| **2%** | Semantic status (`pass`/`warn`/`fail`), active zone accents (`--zone-*`), focus ring, diff highlights | Desaturated editorial OKLCH (`0.10 <= C <= 0.16`) | Draws the eye *only* to meaningful signals (Pass/Fail verdicts, active tab/zone, changed diff words). |

### Why OKLCH is Strongly Recommended
- **Perceptually uniform lightness (`L`)**: Two accents at `oklch(0.50 0.13 265)` (blue-indigo) and `oklch(0.50 0.13 155)` (emerald) share the same visual weight and contrast against light paper — unlike HSL where yellow/green look dramatically brighter than blue at identical `L`.
- **Predictable Dark Mode inversion**: Invert surface `L` cleanly (`0.97 -> 0.14`), lift semantic accent `L` by `+0.22..+0.25` (`0.49 -> 0.73`), and keep `C` restrained (`0.11..0.15`) so dark mode never neon-glows.

### Recommended OKLCH Lightness Ladder

| Token Role | Light Mode `L` | Light Mode `C` | Dark Mode `L` | Dark Mode `C` |
| :--- | :---: | :---: | :---: | :---: |
| `--bg-rail` (outer chrome) | `0.945–0.960` | `0.004–0.020` | `0.110–0.135` | `0.003–0.022` |
| `--bg-canvas` (main backdrop) | `0.965–0.985` | `0.004–0.018` | `0.135–0.160` | `0.003–0.020` |
| `--bg-surface` (cards / editor) | `0.992–1.000` | `0.000–0.006` | `0.168–0.195` | `0.004–0.022` |
| `--bg-elevated` (popovers / modals) | `1.000` | `0.000` | `0.205–0.230` | `0.005–0.024` |
| `--text-primary` | `0.160–0.220` | `0.004–0.022` | `0.925–0.955` | `0.003–0.015` |
| `--text-secondary` | `0.400–0.470` | `0.006–0.024` | `0.680–0.740` | `0.005–0.020` |
| `--text-muted` | `0.530–0.580` | `0.006–0.018` | `0.540–0.600` | `0.005–0.018` |
| Semantic accents (`--zone-*`, `--state-*`) | `0.460–0.570` | `0.100–0.160` | `0.680–0.780` | `0.110–0.160` |

---

## 2. Hard Runtime Validation Rules (`RT-10` & `N-10` CSP)

Every theme returned by a plugin's `theme/getTokens` JSON-RPC method is validated twice — once by the Go plugin host (`SanitizeThemeTokens`) and again defensively in the browser (`themeEngine.ts`). **A theme failing any rule below is rejected with `ErrInvalidThemeTokens`.**

### 2.1 Readability & Contrast Invariants (Mandatory)
Whenever `--text-primary` is defined alongside `--bg-canvas` or `--bg-surface` in a token map (`lightTokens` or `darkTokens`):
1. **Opacity Floor**: Both background and foreground tokens **must** have `alpha >= 0.85` (semi-transparent body text or transparent canvases are rejected).
2. **OKLCH Pair Threshold**: If both tokens use `oklch(...)`, the absolute lightness difference **must** satisfy:
   $$|L_{\text{bg}} - L_{\text{fg}}| \ge 0.42$$
3. **sRGB / Mixed Pair Threshold**: If either token uses `#hex`, `rgb()/rgba()`, or `hsl()/hsla()`, the WCAG 2.1 relative luminance contrast ratio **must** satisfy:
   $$\text{Contrast Ratio} \ge 4.5 : 1$$

> **Tip**: Aim for `|L_bg - L_fg| >= 0.72` (roughly WCAG AAA `>= 10:1`) for `--text-primary` on `--bg-surface`, and `>= 0.45` (`>= 4.5:1`) for `--text-secondary`.

### 2.2 Strict CSS Value Grammar (Zero Injection Surface)
- **Maximum token value length**: `96` bytes.
- **Allowed color syntaxes**:
  - `oklch(L C H)` or `oklch(L C H / A)` where `L ∈ [0, 1]` (or `0%..100%`), `C ∈ [0, 0.5]`, `H ∈ [0, 360]` (optional `deg`), `A ∈ [0, 1]` (or `0%..100%`).
  - `#RGB`, `#RRGGBB`, `#RRGGBBAA`
  - `rgb(...)` / `rgba(...)` (comma or space-slash syntax)
  - `hsl(...)` / `hsla(...)` (comma or space-slash syntax)
- **Allowed radius syntax (`--radius-*` only)**: `0` or integer `0px` through `24px` (`^(0|([0-9]|1[0-9]|2[0-4])px)$`).
- **Allowed primary highlight syntax (`--action-primary-highlight` only)**:
  - `none`, OR
  - `inset 0 1px 0 rgba(R, G, B, A)` with `R,G,B ∈ 0..255` and `A ∈ [0, 1]`.
- **Forbidden sequences (hard reject)**: `url(`, `@import`, `expression(`, `javascript:`, `data:`, `http://`, `https://`, `;`, `{`, `}`, `</style`, `/*`, `*/`, `\`, `<`, `>`, CR/LF, or ASCII control characters (`< 0x20`, `0x7F`).
- **CSP runtime injection**: The browser applies validated tokens strictly via a single `<style id="zoorompt-plugin-theme" nonce="...">` sheet scoped to `:root[data-theme-pack="<id>"]` — zero inline `style=` attributes are ever used.

### 2.3 Security-Immutable Tokens (Explicitly Forbidden)
Theme plugins **cannot** override any key outside the 59-token allow-list. In particular, the following are strictly forbidden:
- **Privacy / Data-Classification Badges**: `--state-privacy-bg`, `--state-privacy-fg` (immutable so a malicious plugin can never disguise a `local-only` or `redacted` safety warning!).
- **Typography & Sizing**: `--font-sans`, `--font-mono`, `--type-*` (prevents layout spoofing and remote font exfiltration).
- **Shell Geometry & Z-Index**: `--topbar-height`, `--statusbar-height`, `--rail-width-*`, `--explorer-width`, `--inspector-width`, `--shadow-*`, `--backdrop-scrim`.

---

## 3. Complete 59-Token Allow-List Reference

All tokens are **optional** — any omitted token inherits cleanly from the default `Archival Stone` baseline in `tokens.css`.

### 3.1 Surfaces (8 tokens)
| Token | Role | Light Default | Dark Default |
| :--- | :--- | :--- | :--- |
| `--bg-canvas` | Main application backdrop | `oklch(0.972 0.004 80)` | `oklch(0.135 0.003 260)` |
| `--bg-rail` | Left navigation rail & explorer chrome | `oklch(0.952 0.005 80)` | `oklch(0.115 0.003 260)` |
| `--bg-surface` | Primary cards, editor, tables | `oklch(1 0 0)` | `oklch(0.168 0.004 260)` |
| `--bg-elevated` | Popovers, menus, dialogs | `oklch(1 0 0)` | `oklch(0.205 0.005 260)` |
| `--bg-inspector` | Right Inspector panel backdrop | `oklch(0.985 0.003 80)` | `oklch(0.150 0.003 260)` |
| `--bg-subtle` | Secondary wells, pills, code blocks | `oklch(0.949 0.004 80)` | `oklch(0.186 0.004 260)` |
| `--bg-hover` | Interactive hover surface | `oklch(0.945 0.004 80)` | `oklch(0.235 0.005 260)` |
| `--bg-active` | Active/selected list item fill | `oklch(0.928 0.004 80)` | `oklch(0.260 0.005 260)` |

### 3.2 Borders & Text (5 tokens)
| Token | Role | Light Default | Dark Default |
| :--- | :--- | :--- | :--- |
| `--border-hairline` | 1px structural dividers & card borders | `rgba(18, 18, 20, 0.08)` | `rgba(255, 255, 255, 0.07)` |
| `--border-strong` | Emphasized input & hover borders | `rgba(18, 18, 20, 0.18)` | `rgba(255, 255, 255, 0.16)` |
| `--text-primary` | Headings, prompt text, primary labels | `oklch(0.17 0.004 260)` | `oklch(0.935 0.003 260)` |
| `--text-secondary` | Descriptions, body prose, secondary labels | `oklch(0.45 0.006 260)` | `oklch(0.69 0.005 260)` |
| `--text-muted` | Micro labels, shortcuts, placeholders | `oklch(0.57 0.006 260)` | `oklch(0.56 0.005 260)` |

### 3.3 Primary Actions & Brand (5 tokens)
| Token | Role | Light Default | Dark Default |
| :--- | :--- | :--- | :--- |
| `--action-primary-bg` | Primary CTA button fill | `#141416` | `#F2F2F4` |
| `--action-primary-fg` | Primary CTA text & icon | `#FAFAFA` | `#0B0B0D` |
| `--brand-mark-fg` | Paw-print brand mark ink | `#FFFFFF` | `#0B0B0D` |
| `--action-primary-hover` | Primary CTA hover fill | `#26262A` | `#FFFFFF` |
| `--action-primary-highlight` | Crisp 1px top inset sheen (or `none`) | `inset 0 1px 0 rgba(255, 255, 255, 0.14)` | `inset 0 1px 0 rgba(255, 255, 255, 0.5)` |

### 3.4 Semantic Focus & Status States (13 tokens)
| Token | Role | Light Default | Dark Default |
| :--- | :--- | :--- | :--- |
| `--accent-focus` | Keyboard focus ring & active link ink | `oklch(0.52 0.14 255)` | `oklch(0.71 0.12 250)` |
| `--accent-focus-bg` | Soft focus/selection wash | `rgba(37, 88, 184, 0.09)` | `rgba(110, 163, 242, 0.12)` |
| `--state-pass` | Pass / Verified / Winner ink | `oklch(0.48 0.12 155)` | `oklch(0.72 0.13 152)` |
| `--state-pass-bg` | Pass badge & banner tint | `rgba(22, 121, 75, 0.085)` | `rgba(76, 195, 138, 0.11)` |
| `--state-pass-line` | Pass hairline border | `rgba(22, 121, 75, 0.24)` | `rgba(76, 195, 138, 0.28)` |
| `--state-warn` | Warning / Pending / Cost-cap ink | `oklch(0.56 0.14 60)` | `oklch(0.76 0.13 70)` |
| `--state-warn-bg` | Warning badge & banner tint | `rgba(184, 93, 20, 0.095)` | `rgba(224, 164, 75, 0.13)` |
| `--state-warn-line` | Warning hairline border | `rgba(184, 93, 20, 0.28)` | `rgba(224, 164, 75, 0.30)` |
| `--state-fail` | Fail / Regression / Error ink | `oklch(0.49 0.16 25)` | `oklch(0.67 0.16 24)` |
| `--state-fail-bg` | Fail badge & banner tint | `rgba(184, 46, 40, 0.085)` | `rgba(236, 106, 99, 0.11)` |
| `--state-fail-line` | Fail hairline border | `rgba(184, 46, 40, 0.25)` | `rgba(236, 106, 99, 0.28)` |
| `--state-envfail` | Environment/isolation failure ink | `oklch(0.50 0.01 260)` | `oklch(0.62 0.01 260)` |
| `--state-envfail-bg` | Environment failure badge tint | `rgba(99, 99, 107, 0.1)` | `rgba(139, 139, 148, 0.14)` |

### 3.5 Semantic Navigation Zones (8 tokens)
Each workbench zone tints its active rail icon, explorer accent bar, and underline tabs from its corresponding `--zone-*` token. Keep hues distinct across neighboring zones!
| Token | Workbench View | Light Default | Dark Default |
| :--- | :--- | :--- | :--- |
| `--zone-editor` | Editor (⌘1) | `oklch(0.49 0.14 265)` | `oklch(0.73 0.12 265)` |
| `--zone-playground` | A/B Lab / Playground (⌘2) | `oklch(0.57 0.14 68)` | `oklch(0.78 0.13 72)` |
| `--zone-timeline` | Synced Diff & Timeline (⌘3) | `oklch(0.48 0.12 158)` | `oklch(0.73 0.12 155)` |
| `--zone-playbook` | Playbook (⌘7) | `oklch(0.50 0.13 300)` | `oklch(0.74 0.12 300)` |
| `--zone-plugins` | Plugins Marketplace & Guard (⌘4) | `oklch(0.49 0.11 195)` | `oklch(0.73 0.11 195)` |
| `--zone-publish` | Publish & Releases (⌘5) | `oklch(0.50 0.13 235)` | `oklch(0.74 0.12 235)` |
| `--zone-tutorials` | Academy & Tutorials (⌘6) | `oklch(0.51 0.14 15)` | `oklch(0.74 0.13 16)` |
| `--zone-settings` | Settings & Security (⌘,) | `oklch(0.46 0.02 260)` | `oklch(0.70 0.02 260)` |

### 3.6 Context Ledger 9-Segment Data Palette (9 tokens)
Used by the Right Inspector Context Ledger stacked bar (`F-47`). Keep neighboring segments distinguishable even under deuteranopia / protanopia:
- `--seg-harness-system`, `--seg-author-prompt`, `--seg-skill-body`, `--seg-tool-definitions`, `--seg-harness-reminder`, `--seg-user-input`, `--seg-assistant-history`, `--seg-tool-results`, `--seg-excluded-private`

### 3.7 Diff, Track & Concentric Radii (11 tokens)
- **Diff & Track (7)**: `--diff-add-bg`, `--diff-add-word`, `--diff-del-bg`, `--diff-del-word`, `--diff-mod-bg`, `--diff-mod-word`, `--track-shared`
  - *Rule*: Keep `*-bg` translucent (`alpha 0.07–0.12`) and `*-word` slightly deeper (`alpha 0.18–0.26`) so code remains crystal-clear without harsh underlines.
- **Concentric Radii (4)**: `--radius-modal`, `--radius-panel`, `--radius-control`, `--radius-micro`
  - *Rule*: Maintain concentricity (`R_inner = max(0, R_outer - padding)`), bounded within `0px..24px`. Default ladder: `12px` → `8px` → `6px` → `4px`.

---

## 4. Packaging a Custom Theme Plugin

A zoorompt Theme Plugin requires **zero network permissions**, **zero file-write permissions**, and **zero process/exec permissions** — it simply implements the `theme/getTokens` JSON-RPC method over stdio!

### 4.1 Plugin Manifest (`manifest.json`)
```json
{
  "id": "theme-nordic-slate",
  "name": "Nordic Slate Theme",
  "version": "1.0.0",
  "apiVersion": "1",
  "runtime": "node",
  "entrypoint": "index.js",
  "extensionPoints": ["theme"],
  "permissions": {
    "filesystem": "none",
    "network": "none",
    "secrets": [],
    "egress": []
  },
  "ui": {
    "category": "Appearance",
    "sidebarLabel": "Nordic Slate",
    "sidebarIcon": "palette",
    "description": "Cool Scandinavian mist-slate light & fjord-indigo dark theme."
  }
}
```

### 4.2 JSON-RPC Handler (`theme/getTokens`)
When zoorompt loads approved theme plugins (`GET /api/themes`), it invokes `theme/getTokens` and validates the returned `ThemeTokensResult`:

```json
{
  "themeId": "nordic-slate",
  "name": "Nordic Slate",
  "description": "Cool Scandinavian mist-slate light & fjord-indigo dark palette.",
  "author": "your-handle",
  "version": "1.0.0",
  "appearance": "both",
  "previewSwatches": [
    "oklch(0.968 0.008 235)",
    "oklch(0.148 0.016 245)",
    "#1C2636",
    "oklch(0.52 0.13 240)",
    "oklch(0.49 0.12 162)"
  ],
  "lightTokens": {
    "--bg-canvas": "oklch(0.968 0.008 235)",
    "--bg-rail": "oklch(0.946 0.010 235)",
    "--bg-surface": "oklch(0.996 0.003 235)",
    "--bg-elevated": "oklch(1 0 0)",
    "--bg-subtle": "oklch(0.938 0.009 235)",
    "--text-primary": "oklch(0.19 0.018 245)",
    "--text-secondary": "oklch(0.44 0.018 245)",
    "--action-primary-bg": "#1C2636",
    "--action-primary-fg": "#F5F8FC",
    "--accent-focus": "oklch(0.52 0.13 240)"
  },
  "darkTokens": {
    "--bg-canvas": "oklch(0.148 0.016 245)",
    "--bg-rail": "oklch(0.124 0.018 245)",
    "--bg-surface": "oklch(0.182 0.018 245)",
    "--bg-elevated": "oklch(0.220 0.020 245)",
    "--bg-subtle": "oklch(0.200 0.018 245)",
    "--text-primary": "oklch(0.935 0.010 235)",
    "--text-secondary": "oklch(0.71 0.016 238)",
    "--action-primary-bg": "#E4ECF8",
    "--action-primary-fg": "#0F1622",
    "--accent-focus": "oklch(0.72 0.12 240)"
  }
}
```

### 4.3 Field Rules Summary
| Field | Constraints |
| :--- | :--- |
| `themeId` | Required. Regex: `^[a-z0-9][a-z0-9._-]{0,63}$` |
| `name` | Required. Non-empty, `<= 80` runes, no control chars |
| `description` | Optional, `<= 400` runes, no control chars |
| `author` / `version` | Optional, `<= 80` runes each |
| `appearance` | `"both"` (recommended), `"light"`, or `"dark"` |
| `previewSwatches` | Optional (auto-derived if omitted); if provided, **3 to 6** valid CSS colors |
| `lightTokens` / `darkTokens` | Map of keys strictly inside the 59-token allow-list |

---

## 5. Pre-Publish Author Checklist

1. **Contrast Verified**: Both Light and Dark `--text-primary` achieve `|L_bg - L_fg| >= 0.42` (target `>= 0.70`) against `--bg-canvas` and `--bg-surface`.
2. **No Privacy Overrides**: `--state-privacy-bg` and `--state-privacy-fg` are NOT present in either token map.
3. **Zone Distinctiveness**: `--zone-editor`, `--zone-playground`, `--zone-timeline`, `--zone-playbook`, and `--zone-plugins` are visually distinct in both Light and Dark mode.
4. **Zero Security Warnings**: Running the 3-layer Plugin Guard Scan on your theme directory produces **0 Critical / High findings** and requires zero network/secret permissions.
5. **Responsive & Swatch Verification**: Verify in `Settings → 외관 & 테마 (Appearance)` across Light, Dark, and Auto modes that cards, buttons, diffs, and the Zoo Mascot silhouette remain crisp and legible.
