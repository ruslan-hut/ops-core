---
name: OpsCore
description: Refined editorial operations tool — warm neutrals, one signal colour, surfaces instead of lines
colors:
  accent: "#B8541F"
  accent-hover: "#A04818"
  accent-fg: "#FFFFFF"
  accent-dark: "#E8743A"
  surface-canvas: "#FAFAF7"
  surface-raised: "#FFFFFF"
  surface-sunken: "#F3F2EE"
  surface-lane: "#EFEDE6"
  surface-chrome: "#F1F0EB"
  surface-canvas-dark: "#0E0F11"
  surface-raised-dark: "#16181B"
  surface-sunken-dark: "#0A0B0D"
  surface-lane-dark: "#07080A"
  text-primary: "#1A1814"
  text-secondary: "#5C5852"
  text-muted: "#6E6960"
  text-primary-dark: "#EDEAE3"
  text-secondary-dark: "#A4A099"
  text-muted-dark: "#918C83"
  border-subtle: "#E8E6E0"
  border-strong: "#CFCCC4"
  status-draft-fg: "#5C5852"
  status-draft-bg: "#EEEDE8"
  status-start-fg: "#1F4E8C"
  status-start-bg: "#DCE7F5"
  status-progress-fg: "#3A3F8C"
  status-progress-bg: "#DDDFEF"
  status-blocked-fg: "#9C2A2A"
  status-blocked-bg: "#F4D9D9"
  status-review-fg: "#8A5A12"
  status-review-bg: "#F5E7C9"
  status-closed-fg: "#1F6B43"
  status-closed-bg: "#D2E8DA"
typography:
  display:
    fontFamily: "Montserrat, system-ui, sans-serif"
    fontSize: "2.25rem"
    fontWeight: 700
    lineHeight: 1.1
    letterSpacing: "-0.02em"
  headline:
    fontFamily: "Montserrat, system-ui, sans-serif"
    fontSize: "1.5rem"
    fontWeight: 600
    lineHeight: 1.2
    letterSpacing: "-0.015em"
  title:
    fontFamily: "Montserrat, system-ui, sans-serif"
    fontSize: "1.125rem"
    fontWeight: 600
    lineHeight: 1.3
    letterSpacing: "-0.01em"
  body:
    fontFamily: "Montserrat, system-ui, sans-serif"
    fontSize: "0.9375rem"
    fontWeight: 400
    lineHeight: 1.5
  body-sm:
    fontFamily: "Montserrat, system-ui, sans-serif"
    fontSize: "0.8125rem"
    fontWeight: 400
    lineHeight: 1.45
  caption:
    fontFamily: "Montserrat, system-ui, sans-serif"
    fontSize: "0.6875rem"
    fontWeight: 600
    lineHeight: 1.2
    letterSpacing: "0.08em"
  control:
    fontFamily: "Fira Sans, system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 500
  table:
    fontFamily: "Fira Sans Condensed, Fira Sans, system-ui, sans-serif"
    fontSize: "0.8125rem"
    fontWeight: 400
rounded:
  sm: "4px"
  md: "8px"
  lg: "14px"
  pill: "999px"
spacing:
  gutter: "1rem"
  section: "1.5rem"
  page: "1rem"
  row-y: "0.5625rem"
  card-y: "0.625rem"
components:
  button-primary:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.accent-fg}"
    typography: "{typography.control}"
    rounded: "{rounded.md}"
    padding: "0 0.875rem"
    height: "36px"
  button-primary-hover:
    backgroundColor: "{colors.accent-hover}"
  button-secondary:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text-primary}"
    typography: "{typography.control}"
    rounded: "{rounded.md}"
    padding: "0 0.875rem"
    height: "36px"
  button-secondary-hover:
    backgroundColor: "{colors.surface-sunken}"
  button-ghost:
    textColor: "{colors.text-secondary}"
    typography: "{typography.control}"
    rounded: "{rounded.md}"
    padding: "0 0.875rem"
    height: "36px"
  input:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text-primary}"
    rounded: "{rounded.md}"
    padding: "0 0.625rem"
    height: "38px"
  chip-status:
    backgroundColor: "{colors.status-progress-bg}"
    textColor: "{colors.status-progress-fg}"
    rounded: "{rounded.pill}"
    padding: "0.125rem 0.625rem"
    height: "22px"
  card:
    backgroundColor: "{colors.surface-raised}"
    rounded: "{rounded.md}"
    padding: "1rem"
---

# Design System: OpsCore

> A snapshot of `web/src/ui/` for design tools, not a source of rules. Where it
> differs, [`CLAUDE.md`](CLAUDE.md) ("Frontend design system rules") and
> [`docs/DESIGN_POLICY.md`](docs/DESIGN_POLICY.md) are right, and for values
> `web/src/ui/tokens.css` is. The Marketing section
> (`web/src/app/features/influence`) is a deliberate exception with its own look:
> [`docs/INFLUENCE_PULT_DESIGN.md`](docs/INFLUENCE_PULT_DESIGN.md).

## Overview

**Creative North Star: "Refined editorial"**

Warm paper neutrals, a single burnt-orange signal and quiet type: the page
recedes and the person's work stands out.

**Key Characteristics:**
- Regions are told apart by surface value, not by lines.
- One accent; every other hue has a fixed meaning (status, priority, domain, colour mark).
- Every screen works from 360px.

## Colors

Warm neutrals with one saturated signal. Frontmatter names follow
`tokens.css`; the `-dark` suffix is the value under `[data-theme="dark"]`.
The rest, dark pairs included, is in `tokens.css`.

### Primary
- **Burnt orange** (`accent`): primary buttons, links, the active state, focus. Text on its soft wash uses `--accent-soft-fg`, not the accent.

### Neutral
- **Paper** (`surface-canvas`): the page. **Raised** is a thing on it, **sunken** a thing recessed into it, **lane** a well holding a column of cards, **chrome** the sidebar and bars.
- **Ink** (`text-primary`, `text-secondary`, `text-muted`): content, supporting text, hints and dates.
- **Rules** (`border-subtle`, `border-strong`): dividers inside a region and the edges of controls.

### Semantic
- **Status**: a `-bg` / `-fg` / `-border` triple per status; awaiting acceptance shares the review hue.
- **Priority**: a mark whose shape carries the level: ring, nothing, dot, dot with a halo. Filled only when critical.
- **Domain**: one hue per navigation section, on its header, eyebrow and active item; text on the chrome or on the hue's wash uses `--domain-*-fg`.
- **Colour mark**: eight fixed hues for projects, through `ds-mark-*`; a stripe or a dot, never text.

## Typography

**Display / body:** Montserrat. **Controls:** Fira Sans. **Tables and dense labels:** Fira Sans Condensed. **IDs, code, logs:** JetBrains Mono. All self-hosted, reached only through the `--font-*` tokens.

The scale is in the frontmatter; classes are `.ds-display`, `.ds-h1`, `.ds-h2`, `.ds-body`, `.ds-caption`, `.ds-mono`. Figures that line up take `.ds-tabular`.

## Layout

Mobile-first; the main step is 768px, with 1024px for two panes. Below 768px
tables become card lists, the sidebar becomes a bottom bar, and the board shows
one lane at a time. A page is one header row, one toolbar row, then content.

`<ds-page>` is that frame: a 32px gutter (16px on a phone), content from the
left gutter to the right one with no width cap, and from a 1400px work area the
open record in a column of its own, 480 to 640px. Active filters are chips in
the toolbar row.

A canvas (board, calendar, timeline, graph) takes the window's height and
scrolls inside itself. A record has the way back to its list before its title,
its content in the main column and its properties in a 340px column that
stays below the pinned header while scrolling. Tall panels scroll internally.
On a narrow page properties follow the content in normal flow. Actions past
the second are behind a More menu. Text
is capped at 48rem. On wide pages, `.ds-record--reading` centers the text
and reference column together with a 1.5rem gap. The wiki guide uses a
41rem text track.

A summary is a strip of figures over a grid of blocks, 420px at least each. A
form keeps its fields to 44rem with its properties and actions in a 340px column
beside them; on a narrow page the actions are a sticky bar at the foot.

## Elevation & Depth

Tonal first, lifted second. Light uses soft shadows; in dark `--shadow-1` to
`--shadow-4` carry an inset hairline, because a shadow does not read there.

### Shadow Vocabulary
- **Card** (`--shadow-card`, `--shadow-card-hover`): borderless raised things; none in dark at rest.
- **Popover** (`--shadow-2`), **toast** (`--shadow-3`), **dialog** (`--shadow-4`).

## Shapes

Gently rounded: 4px inside controls, 8px for controls and cards, 14px for
dialogs and table wells, full pills for chips.

## Components

### Buttons
Compact and flat. `primary`, `secondary` (outlined), `ghost`, `danger` (outlined red), `link`. Heights 28 / 36 / 44px; `toolbar` and `icon` are 32px, 40px on a phone. Hover changes the fill; disabled fades to half and can explain itself.

### Chips
Pills of 18 or 22px in Fira Sans; status and priority take their token pair, neutral is sunken.

### Cards
White on paper with no border; an interactive card rises by one pixel. A footer is a sunken strip, a muted card is sunken as a whole.

### Progress
Use `ds-progress` as a bar by default. Project cards use `[ring]="true"` for a 3rem ring with a centered percentage in the upper right. Omit the ring when completion is unknown.

### Inputs and selects
A strong border is the affordance. Focus turns it accent with a 3px soft halo; an invalid field does the same in the blocked hue.

### Navigation
A quiet sidebar grouped by domain; the active item takes the domain's hue and wash. On a phone, a bottom bar with four destinations and "More".

### Focus
A 2px `--focus-ring` outline, offset by 2px, for keyboard focus only.

## Do's and Don'ts

### Do:
- **Do** take every colour, font, radius, shadow and layer from a token.
- **Do** use the `<ds-*>` primitives and extend them when something is missing.

### Don't:
- **Don't** pair a border with `--shadow-1`: in dark it draws the edge twice.
- **Don't** use a colour mark as text, or a free colour anywhere.
- **Don't** carry the Marketing look outside its section.
