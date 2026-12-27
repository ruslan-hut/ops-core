# OpsCore — design policy

Applies to `web/`. The design system rules (tokens, themes, primitives, icons, layers) are in `CLAUDE.md`, section "Frontend design system rules"; this document holds what is not settled there or is settled differently. Where the two disagree on fonts, this document wins.

## 1. Fonts

### 1.1 Decision

The brand typeface is **Gilroy** (commercial). A free equivalent has been agreed with the product owner — **Montserrat** (SIL OFL 1.1).

| Role | Now | Target | Token |
|---|---|---|---|
| Text, interface | Fira Sans 400–700 | **Montserrat** | `--font-sans` |
| Headings, figures, metrics | Fira Sans Condensed 500–700 | **Montserrat** | `--font-display` |
| Compact controls | Fira Sans | **Fira Sans** (stays) | `--font-compact` |
| Dense data | Fira Sans Condensed | **Fira Sans Condensed** (stays) | `--font-compact-narrow` |
| Code, IDs, keys, logs, slugs | system (`ui-monospace`, SF Mono, Menlo, Consolas) | **JetBrains Mono** | `--font-mono` |
| Icons | Material Symbols Outlined | unchanged | — |

### 1.2 Montserrat

- Source: Google Fonts / `github.com/JulietaUla/Montserrat`, OFL 1.1 — may be self-hosted and embedded in the build.
- Full Cyrillic: `cyrillic` — U+0400–045F, U+0490–0491 (including the Ukrainian letters U+0456, U+0457, U+0454, U+0491), `cyrillic-ext` — U+20B4 (₴).
- Weights: 400, 500, 600, 700 (the same as Fira Sans now); 800 only if `.ds-display` turns out to need it. Italics are not loaded until a mockup uses them.
- Montserrat has no Condensed variant and is wider than Fira Sans — which is why compact text stays on Fira (§ 1.3).

### 1.3 Compact text — Fira

Montserrat is the brand typeface: headings, text, metrics. Where density matters, Fira stays — it is already in the build and it is narrow.

| Token | Font | Where |
|---|---|---|
| `--font-compact` | Fira Sans | buttons (`ds-button`), chips and badges (`ds-chip`, `ds-badge`), `ds-kbd`, tabs and segments, tooltips, menu and command palette items, the timer |
| `--font-compact-narrow` | Fira Sans Condensed | table headers and cells (`tasks-table`), meta on kanban cards, gantt and calendar labels, `ds-eyebrow` |

- The compact font is assigned by a primitive or a class, not by a feature: a button on any screen is Fira because `ds-button` says so.
- Input fields, task text, comments, descriptions are Montserrat: that is reading, not control.
- `.ds-caption` (391 places) and `.ds-hint` are Montserrat by default; if it doesn't fit at 11–13 px, decide it at the visual check for the class as a whole, not case by case.
- The target is an experiment: if the visual check shows that Montserrat fits in buttons and chips and looks more coherent, `--font-compact` moves to Montserrat with one line in `tokens.css`.

#### Administration — the whole section in Fira

The `/admin` section is a working surface for an experienced admin: dense tables, statuses, columns of numbers. Density and readable digits matter more there than the brand voice, so the section host (`features/admin/admin.component.ts`) overrides the roles for itself and everything below it:

- `--font-sans` and `--font-display` → `var(--font-compact)` (Fira Sans): text, headings, metrics, input fields;
- `font-variant-numeric: tabular-nums lining-nums` for the whole section — digits of one width, columns line up;
- `--font-compact-narrow` (tables) and `--font-mono` do not change.

This adds no new fonts: Fira is already in the build. The override is made only with variables on the host; a family name is still never written in components (§ 1.6.1). Whatever is mounted in `body` (the `ds-select` panel, the root confirm dialog) stays on Montserrat — acceptable, these are small overlays. Do not extend the exception to other sections: working screens use the brand typeface.

### 1.4 Monospace — JetBrains Mono

- OFL 1.1, has Cyrillic, weights 400 and 600.
- Only for machine strings: source code and JSON (`<pre>`/`<code>`, the `ds-file-viewer` file view), logs (`admin/logs`), IDs and keys (integrations, MCP, Telegram), project slugs, hashes. Text for people is never set in monospace.
- Ligatures are off: `font-variant-ligatures: none` — in code and keys `!=`, `->`, `==` must read as characters.
- Apply it with the `.ds-mono` class or `font-mono` (Tailwind), not with a `font-family` of your own.

### 1.5 Loading

- Self-hosted only, as Fira Sans is now: the PWA must work offline, and there are no third-party requests to Google Fonts.
- Files live in `web/src/styles/fonts/<family>/`, with `@font-face` in `<family>.css` beside them; they are wired in `angular.json` `styles[]` (both blocks: build and test).
- WOFF2 format, split by `unicode-range` into `latin`, `latin-ext`, `cyrillic`, `cyrillic-ext` — the browser loads only what it needs. `font-display: swap`.
- Fira Sans 400–700 and Fira Sans Condensed 500–700 stay (the compact role); they can be removed only if `--font-compact` and `--font-compact-narrow` are moved to Montserrat.

### 1.6 Rules for code

1. A font is set only by a token: `var(--font-sans)`, `var(--font-display)`, `var(--font-compact)`, `var(--font-compact-narrow)`, `var(--font-mono)` — or by a type-scale class (`.ds-h1`…`.ds-caption`, `.ds-metric`, `.ds-mono`), or by Tailwind `font-sans` / `font-display` / `font-compact` / `font-compact-narrow` / `font-mono`. A family name (`'Montserrat'`, `'Fira Sans'`, `monospace`) is written only in `tokens.css` and `styles/fonts/`.
2. The tokens are declared in `web/src/ui/tokens.css`; `tailwind.config.js` `fontFamily` and `ui/typography.css` read them rather than duplicating the stack.
3. A new font comes only through a change to this document.
4. Figures in tables, counters and deadlines — `.ds-tabular`, as before.

### 1.7 Surfaces outside `web/`

Emails (`api/internal/mailer/templates`), the OAuth sign-in page (`api/internal/oauth/authorize.go`) and the protocol PDF (`api/internal/reports`) cannot see the tokens in `tokens.css` — there the family name is written in code, and § 1.6.1 does not apply to them. The stack is `'Montserrat', Arial, sans-serif`; machine strings (a password, a confirmation code) use `'JetBrains Mono', Consolas, monospace`, like `--font-mono` on the web.

- **Emails.** No font file is loaded: most mail clients ignore `@font-face`. Whoever has Montserrat installed sees it, everyone else sees Arial. Accepted deliberately: embedding a base64 font in every message is not worth it for the sake of one email.
- **The OAuth sign-in page.** The font is not loaded here either. The page is self-contained by design — it must not depend on the Angular build, whose file names are hashed, and Google Fonts are ruled out by § 1.5. **Decided: keep the name without a file** — neither a copy of the WOFF2 at a stable path nor base64. Revisit only if the page becomes a face of the brand in its own right.
- **PDF.** The only one of the three where the font is really embedded (`//go:embed`, static TTFs) and therefore really rendered. The family name here must match the embedded file.

## 2. Audit before the transition (2026-11-13)

| What | Value |
|---|---|
| `--font-*` tokens | none; `var(--font-mono, monospace)` in 2 places refers to a token that does not exist (`projects`, `project-detail`) |
| `font-family` declarations | 125 (excluding icons and `inherit`) in 42 files; Fira Sans Condensed — 86, Fira Sans — 34, monospace — 5 |
| Hardcoded | 34 feature files (`tasks-table`, `task-new`, `today`, `shell`, `gantt`, `dashboard`, `calendar`, `projects`, `admin/*`, …) and in `ui/`: the primitives `button`, `chip`, `kbd`, `eyebrow`, `file-viewer`, `tooltip.css`, `typography.css` |
| Type-scale classes | `.ds-caption` 391, `.ds-tabular` 313, `.ds-hint` 121, `.ds-metric` 75, `.ds-h1` 42, `.ds-h3` 36, `.ds-h2` 26, `.ds-body` 26, `.ds-mono` 25 |
| `<pre>` / `<code>` | `file-viewer`, `admin/logs`, `graph`/`graph-drawer`/`graph-import`, `wiki-sections`, `mermaid`, `doc-import`, `user-detail` |
| `body` | `font-feature-settings: "ss01", "cv11"` — Fira Sans alternates; Montserrat does not have these sets |

## 3. Transition

Steps 1–4 and 6 were done in the `fonts-montserrat` branch (2026-11-13); step 5, the visual check, partly: local stand, light and dark theme, "Today", the table, kanban, timeline, dashboard.


1. The tokens `--font-sans` / `--font-display` / `--font-compact` / `--font-compact-narrow` / `--font-mono` in `tokens.css`; `tailwind.config.js` and `typography.css` move onto the tokens. The values are still Fira — nothing changes visually.
2. Replace the 125 hardcoded `font-family` declarations in primitives and features with tokens/classes; mark up the compact places along the way (§ 1.3) — `--font-compact` / `--font-compact-narrow`, the rest — `--font-sans` / `--font-display`.
3. A CI check in "Design-system lint guards" (`.github/workflows/ci.yml`): a literal `font-family:` with a family name outside `ui/tokens.css` and `styles/fonts/` is an error.
4. Add Montserrat and JetBrains Mono to `styles/fonts/`, switch `--font-sans`, `--font-display`, `--font-mono`; move Fira's `font-feature-settings` from `body` to the elements with `--font-compact*`.
5. Visual check in the light and dark theme, desktop and phone: task table, kanban, gantt, calendar, dashboard, task panel, administration, file view.
6. `CLAUDE.md`: replace rules 6–7 ("Fira Sans Condensed / Fira Sans", "Don't introduce a new font") with a reference to this document; the Stack line — "self-hosted Montserrat + Fira Sans (compact) + JetBrains Mono".

## 4. Open questions

- For the product owner: Montserrat is agreed as the replacement for Gilroy, which the brand book uses for every role. Fira in buttons, chips and dense data is our proposal, to be shown at the visual check.
- The brand book's tracking (−10…+30) — should a `letter-spacing` scale be introduced?

## 5. Marketing (the influence dashboard)

The section `web/src/app/features/influence` is exception Z2: it reproduces the look of the MVP dashboard and
follows neither the design system, nor the dark theme, nor rules R1–R9. Its own policy —
palette, typography, geometry, accepted deviations and the audit of what is built — is in
[`INFLUENCE_PULT_DESIGN.md`](INFLUENCE_PULT_DESIGN.md). The decision in § 1.1 (Montserrat instead of
Gilroy) applies there too — no second font is added for the section's sake, although the reference is set in
Manrope. § 1.3 and § 1.4 do not apply: the dashboard has one family, so `.infh` points
`--font-compact`, `--font-compact-narrow` and `--font-mono` at `--font-sans`, and the section has neither Fira nor
JetBrains Mono. This is the only permitted mention of these tokens inside the
section — the CI guard catches the rest.

## 6. Motion

### 6.1 General rules

- Duration and easing come only from the `tokens.css` tokens: `--motion-fast` (120ms — hover, colour, focus), `--motion-base` (180ms — an element appearing, a layout change), `--motion-slow` (320ms — a screen's first render, "landing" after an action), `--motion-ease`. A literal in `ms` is allowed in one place — the stagger step (`animation-delay`), see 6.2.
- Only appearance and state changes are animated: an element entered, a number changed, the layout rearranged. Disappearance is not animated — it can't be done without `@angular/animations`, and with it CDK drag-drop breaks.
- The entrance shift is 4–6px, the scale no less than 0.98. This is micro-animation: noticeable, but not a distraction from the data.
- A stagger must have a ceiling: the total delay is no more than ~120ms, however many elements appear.
- An animation starts only on a new DOM node. `@for` with `track` by id gives this for free; do not restart the animation on elements that stayed in place.
- Inside `cdkDrag` animate `translate` / `scale` / `opacity`, **not** `transform`: CDK writes `transform` inline while dragging, and an animation overrides it. CDK clones (`.cdk-drag-preview`, `.cdk-drag-placeholder`) are excluded from the animation.
- `prefers-reduced-motion` switches everything off globally in `tokens.css` — do not write separate rules in components.

### 6.2 Kanban (`features/kanban/kanban.component.ts`) — accepted decisions

Not violations but the reference for other boards:

| What | How |
|---|---|
| Columns on the first render | `kb-col-in`, `--motion-slow`, a 30ms stagger per column |
| A card entered a column (first render, brought back by a filter, moved) | `kb-card-in`: `opacity` + `translate: 0 6px` + `scale: 0.98`, `--motion-base`, stagger `min(index, 6) × 20ms` |
| A column's counter changed | `kb-count-tick`: the new number drops by 4px; the node is recreated through `@for (n of [count]; track n)` — an unchanged counter is not animated |
| An empty column (from 768px), and Draft / Closed / Archived until the reader opens them | a 44px strip with a count and a vertical heading (`writing-mode: vertical-rl`); a press on a strip with cards opens it, remembered per device (`kanban.openLanes`), and a search opens every lane with a match; the width is a `transition` on `--motion-base`; the heading fades in anew (`kb-head-in` / `kb-strip-in` — two names, so that the class change restarts the animation). It stays a drop target: no placeholder is drawn in it |
| A card is being dragged | the columns that take it get a dashed outline, the one under the pointer an accent one, the rest fade to 0.5; a drop on a column that doesn't take it says why |
| "Landing" after a move | `tcard-settle` in `task-card`, `--motion-slow` |

Expected side effects, not bugs: a cancelled drag plays the card's entrance in place; on a phone, switching the column tab plays the entrance of its cards (`display: none` → visible restarts CSS animations).
