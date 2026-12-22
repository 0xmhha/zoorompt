---
title: zoorompt Design System (OKLCH Senior Craft)
mode: operate
theme: adaptive-light-dark
seed: seed:2a17c6c517d35faa
version: 1.0.0
---

# DESIGN.md — zoorompt Visual System (Linear / Geist / Swiss Precision Craft)

> **Product Truth**: [`PRODUCT.md`](PRODUCT.md) · **Senior Design Craft Checklist**: [`docs/specs/10-senior-design-craft-review.md`](docs/specs/10-senior-design-craft-review.md) · **Benchmarks & 6 Final Previews**: [`docs/specs/09-ui-ux-design-and-benchmarks.md`](docs/specs/09-ui-ux-design-and-benchmarks.md) · **Live Prototype**: [`docs/design/prototype/index.html`](docs/design/prototype/index.html)
> **Design Philosophy**: Built on **OKLCH perceptual neutrality**, **APCA luminance contrast**, **monochrome primary authority**, **subtractive hairline geometry**, and **90 / 8 / 2 chromatic restraint** (inspired by Linear, Vercel Geist, Zed IDE, Figma Dev Mode, and Swiss SBB Cartography). Zero Tailwind-default blue-slate dark mode, zero pill soup, zero box-in-box borders, zero unearned saturated buttons.

---

## 1. Visual Stance & Chromatic Budget (90 / 8 / 2 Rule)

- **90% Calm Achromatic Ground & Surfaces**: Warm archival paper-stone in Light Mode (`C <= 0.004`), true carbon-obsidian in Dark Mode (`C <= 0.004`). No muddy blue-navy dark tint; no jarring black sidebar slapped against a white canvas.
- **8% Quiet Secondary Ink & Hairlines**: Low-opacity `1px` borders (`rgba(17,17,19,0.08)` light / `rgba(255,255,255,0.07)` dark) and tonal plane shifts create structure without boxes inside boxes.
- **2% Surgical Semantic Color**: Editorial, desaturated OKLCH semantic inks appear **only** to encode real state — Pass/Add, Divergence/Warning, Fail/Block, and active focus — never as decorative buttons or rainbow badge clutter.
- **Monochrome Primary Actions**: Primary buttons use stark high-contrast monochrome (`#141416` on Light, `#F2F2F4` on Dark) with subtle inner top highlight (`1px inset`), letting semantic data colors own the user's attention exclusively.
- **One Signature Move**:
  - **Cartographic Decision Timeline (`F-40`)**: `1.5px` architectural precision tracks with clean `10px` circular station rings, quiet muted monospace timing (`142ms · 3.1k tok`), and one surgical double-ring **First Divergence Junction**.
  - **Centre-Rail Change-Unit Spine (`F-02`, `F-14`)**: `1px` vertical rail between `v1` and `v2` columns carrying tiny `16×16` hairline detents (`~`, `⇅`, `+`, `-`).

---

## 2. OKLCH Perceptual Palette & APCA Contrast Tokens (Light + Dark Parity)

Themes follow OS `prefers-color-scheme` automatically (`data-theme="light" | "dark"` override). Contrast verified against both **WCAG 2.1 AA (≥ 4.5:1)** and **APCA perceptual lightness (`|Lc| ≥ 75` primary, `|Lc| ≥ 55` secondary)**.

| Token | Role | Light Mode (OKLCH / Hex) | Dark Mode (OKLCH / Hex) | APCA / Craft Rule |
|---|---|---|---|---|
| `--bg-canvas` | Outer ground, explorer, rail | `oklch(0.972 0.004 80)` / `#F6F5F2` | `oklch(0.135 0.003 260)` / `#0B0B0D` | Warm paper-stone / Carbon near-black (`C ≤ 0.004`) |
| `--bg-rail` | Cohesive tonal Activity Rail | `oklch(0.952 0.005 80)` / `#EFEDE8` | `oklch(0.115 0.003 260)` / `#08080A` | Harmonized tonal step — never harsh navy clash |
| `--bg-surface` | Primary workspace / editor / timeline | `oklch(1 0 0)` / `#FFFFFF` | `oklch(0.168 0.004 260)` / `#111114` | Elevation via lightness lift, not heavy drop shadows |
| `--bg-elevated` | Popovers, drawers, blind modal | `oklch(1 0 0)` / `#FFFFFF` | `oklch(0.205 0.005 260)` / `#18181C` | Crisp hairline + subtle soft shadow |
| `--bg-hover` | Row / tab interactive hover | `oklch(0.945 0.004 80)` / `#ECEAE5` | `oklch(0.235 0.005 260)` / `#1F1F24` | Quiet tonal feedback |
| `--border-hairline` | Pane splits, table rules, rail | `rgba(18, 18, 20, 0.08)` | `rgba(255, 255, 255, 0.07)` | Subtractive 1px optical hairlines |
| `--border-strong` | Inputs, focus, selected row | `rgba(18, 18, 20, 0.18)` | `rgba(255, 255, 255, 0.16)` | Crisp without heavy dark outlines |
| `--text-primary` | Primary copy & headings | `oklch(0.17 0.004 260)` / `#141416` | `oklch(0.935 0.003 260)` / `#EDEDEF` | `Lc +102` / `Lc -89` (avoids `#FFF` OLED halation!) |
| `--text-secondary` | Labels, metadata, summaries | `oklch(0.45 0.006 260)` / `#57575F` | `oklch(0.69 0.005 260)` / `#9D9DA6` | `Lc +67` / `Lc -54` (scannable hierarchy) |
| `--text-muted` | Timestamps, muted prefix steps | `oklch(0.57 0.006 260)` / `#787882` | `oklch(0.56 0.005 260)` / `#767680` | Quiet metadata, never drops below legible floor |
| `--action-primary-bg` | Primary CTA background | `#141416` | `#F2F2F4` | **Monochrome authority button** (zero Tailwind blue) |
| `--action-primary-fg` | Primary CTA text | `#FAFAFA` | `#0B0B0D` | Crisp inverted ink |
| `--accent-focus` | Focus ring, active link, active tab bar | `oklch(0.52 0.14 255)` / `#2558B8` | `oklch(0.71 0.12 250)` / `#6EA3F2` | Desaturated editorial ink blue (`< 2%` surface area) |
| `--state-pass` | Pass verdict, Diff add, `shareable` dot | `oklch(0.48 0.12 155)` / `#16794B` | `oklch(0.72 0.13 152)` / `#4CC38A` | Editorial forest / muted mint |
| `--state-warn` | Divergence junction, Tool warn, `redacted` | `oklch(0.56 0.14 60)` / `#B85D14` | `oklch(0.76 0.13 70)` / `#E0A44B` | Ochre / burnished amber |
| `--state-fail` | Fail verdict, Block, Diff remove | `oklch(0.49 0.16 25)` / `#B82E28` | `oklch(0.67 0.16 24)` / `#EC6A63` | Editorial vermilion-crimson |
| `--state-envfail` | `env_failed` excluded state | `oklch(0.50 0.01 260)` / `#63636B` | `oklch(0.62 0.01 260)` / `#8B8B94` | Strictly neutral so env errors never look like model fails |
| `--state-privacy` | `local-only` privacy indicator | `#141416` lock icon on `#EFEDE8` hairline chip | `#EDEDEF` lock icon on `#1A1A1F` hairline chip | Calm architectural authority (never loud purple!) |

### Context Ledger 9-Segment Desaturated Data Palette (`F-47`)

Uniform OKLCH lightness (`L=0.56` light / `L=0.68` dark) and controlled chroma (`C=0.09–0.12`) prevent neon rainbow vibration across the stacked token bar:

| Segment | Light Hex | Dark Hex | Meaning |
|---|---:|---:|---|
| `harness_system` | `#64748B` | `#7C8EA6` | Harness base system prompt |
| `author_prompt` | `#2558B8` | `#6EA3F2` | Author's editable prompt |
| `skill_body` | `#5B52A3` | `#9B94E3` | Loaded `SKILL.md` instructions |
| `tool_definitions` | `#1F7A7A` | `#56B4B4` | Declared tool schemas |
| `harness_reminder` | `#B85D14` | `#E0A44B` | Injected harness reminders (Spike B) |
| `user_input` | `#16794B` | `#4CC38A` | Case / user prompt turn |
| `assistant_history` | `#2B6B8F` | `#6BB0D6` | Prior assistant turns |
| `tool_results` | `#7C4D8B` | `#B789C7` | Tool observations |
| `excluded_private` | Outlined `#B82E28` (`0 tok`) | Outlined `#EC6A63` (`0 tok`) | Confirmed excluded `private/` files |

---

## 3. Typography & Bilingual Korean-Latin Optical Craft (`typeset.md`)

All fonts are **100% self-hosted** inside `web/src/assets/fonts/` (`CSP: default-src 'self'`).

- **UI Sans**: `'Pretendard Variable', -apple-system, BlinkMacSystemFont, sans-serif` (tuned Hangul + Inter-derived Latin harmony; enables `font-feature-settings: "ss01", "cv01"`).
- **Code & Metrics Mono**: `'Geist Mono', 'JetBrains Mono', 'Pretendard Mono', monospace` with `font-variant-numeric: tabular-nums` on every token count, cost, duration, line number, and p-value.
- **Dark Mode Halation Compensation**:
  - Light text on dark uses `#EDEDEF` (never `#FFFFFF`), `-webkit-font-smoothing: antialiased`, `+0.005em` slight tracking lift on `12–13px` dark copy, and `1.55` line-height on mixed Korean/English code.
- **Optical Alignment**:
  - `text-box: trim-both cap alphabetic` on button and tab label `<span>`s so icons and mixed-case labels align optically.
  - `text-wrap: balance` on panel headings; `text-wrap: pretty` on plain-language timeline descriptions (`max-width: 65ch`).
- **Strict 6-Step Operational Scale** (zero arbitrary sizes):

| Token | Size / Line-Height | Weight | Tracking | Role |
|---|---:|---:|---:|---|
| `--type-title` | `18px` / `1.3` | 600 | `-0.022em` | Modal / view header |
| `--type-heading` | `14px` / `1.35` | 600 | `-0.015em` | Panel title, section header |
| `--type-body` | `13px` / `1.55` | 400 | `-0.005em` | Plain-language descriptions, prose |
| `--type-ui` | `12.5px` / `1.4` | 500 | `-0.005em` | Tabs, buttons, sidebar items, table cells |
| `--type-code` | `12.5px` / `1.6` | 400 | `0` | CodeMirror 6 editor, diff lines, JSON (`--font-mono`) |
| `--type-micro` | `11px` / `1.3` | 500 | `+0.01em` | Timestamps, keycaps, status metadata (`tabular-nums`) |

---

## 4. Geometry, Concentric Radii, Spacing & Subtraction Rules

- **Concentric Border Radius Math (`R_inner = R_outer - padding`)**:
  - Modal / outer dialog: `12px` (`padding: 4px` → inner panel `8px`).
  - Standard control / button / input: `6px`.
  - Nested tab pill / keycap / micro badge: `4px`.
  - Status dot: `50%` (`6px` diameter, optically centered to line-height).
- **Compact Chrome Proportions & Unified Shell Navigation (Mandatory Across All Screens)**:
  - **Canonical Brand Mark (`C-2` · 4-Toe Architectural Prompt Footprint — author-approved 2026-12-22)**:
    - Four-layer identity in one geometric monochrome mark: **Zoo** (living 4-toe pawprint representing the diverse personas a prompt creates), **Prompt** (carved `>` chevron inside the central pad), **Footsteps / Lineage** (append-only `v1 → v2 → v3` evolution trail), and **Stamp** (verified experimental proof; paired with the circular verified seal for `F-43` releases).
    - Four toes map cleanly to the 4-step scientific prompt loop: **Author · Run · Debug · Prove**.
    - Canonical SVG assets (`32×32` grid, `rx=7.5`, rendered at `22×22px` in Top Bar, `16×16px` favicon, `40–128px` app icon): [`docs/design/brand/zoorompt-mark-light.svg`](docs/design/brand/zoorompt-mark-light.svg) (`#141416`/`#FFFFFF`), [`docs/design/brand/zoorompt-mark-dark.svg`](docs/design/brand/zoorompt-mark-dark.svg) (`#F2F2F4`/`#0B0B0D`), and [`docs/design/brand/zoorompt-stamp-verified.svg`](docs/design/brand/zoorompt-stamp-verified.svg). Paired with `zoorompt` wordmark in `13.5px` semibold (`-0.02em` tracking). Identical on every single screen and modal.
  - **Top Bar (`40px` fixed)**: `[C-2 Paw Logo + zoorompt] / [Project] [Monochrome local-only lock chip] | [Runner/Mode selector] | [Cost/Cap] [⌘K] [Theme toggle]`.
  - **Unified Left Navigation (Collapsible `56px` ↔ Expandable `212px`, toggle `⌘\` or bottom/rail chevron)**:
    - **Top Group — Canonical 6 Lifecycle Items (fixed order & icons on EVERY screen)**:
      1. `Editor` (`⌘1` — file-edit icon)
      2. `Playground` (`⌘2` — terminal-play icon)
      3. `Timeline` (`⌘3` — branching-nodes icon; hosts Visual Decision Timeline & Synced `v1↔v2` Diff)
      4. `Plugins` (`⌘4` — four-square grid icon; hosts Catalog & 3-Layer Security Guard)
      5. `Publish` (`⌘5` — share-up icon; hosts Cross-Vendor Packager, GitHub Release, Live Check)
      6. `Tutorials` (`⌘6` — open-book icon; hosts Model-Specific Workshops)
    - **Bottom Utility Group (pinned to bottom of rail above 1px hairline)**:
      7. `Settings` (`⌘,` — crisp gear icon; hosts Keychain Secrets `N-08`, Runners & Loopback Ollama, Theme `Auto/Light/Dark`, Backup/Sync RLS, Egress Audit)
      8. **Rail Collapse / Expand Toggle** (`⌘\` — crisp sidebar-panel icon switching seamlessly between `56px` Collapsed Rail `[18px icon + 10px micro-label]` and `212px` Expanded Sidebar `[18px icon + 13px label + right-aligned ⌘ shortcut]` in `150ms ease-out-quart`).
  - **Secondary Explorer (`232px`, collapsible `⌘B`)** · **Right Inspector (`328px`, collapsible `⌘I`)** · **Bottom Telemetry Strip (`26px`)**.
- **Mandatory Anti-Slop Subtraction Checklist**:
  1. **Zero Pill Soup**: Never wrap more than 1–2 focal states in filled pills; render metadata (`5/5`, `p = 0.029`, `local-only`, `commit 8a4f21c9`) with `6px` status dots + clean typography + hairline dividers.
  2. **Zero Box-in-Box**: Sidebars, plugin lists, and grader checklists are flat rows separated by hairlines (`--border-hairline`), NEVER boxed mini-cards inside bordered panes.
  3. **Zero Saturated Primary Buttons**: Primary CTAs are crisp monochrome (`#141416` / `#F2F2F4`).
  4. **Zero Eyebrow Kickers, Gradients, Neon Glows, Glassmorphism, or Left-Edge Colored Accent Bars**.
  5. **Motion**: `150ms` `cubic-bezier(0.22, 1, 0.36, 1)` (`ease-out-quart`) strictly on state transitions; zero bounce, zero idle glow loops.
