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

<!-- impeccable:design-map -->
Name: OpsCore
Colors: primary: accent #B8541F; neutral: surface-canvas #FAFAF7; semantic: status-draft-fg #5C5852; primary: accent-hover #A04818; primary: accent-fg #FFFFFF; primary: accent-dark #E8743A (+27 more in the sidecar)
Fonts: Montserrat (display, headline, title, body, body-sm, caption); Fira Sans (control); Fira Sans Condensed (table)
Type sizes: display 2.25rem, headline 1.5rem, title 1.125rem, body 0.9375rem, body-sm 0.8125rem, caption 0.6875rem, control 0.875rem, table 0.8125rem
Spacing: gutter 1rem, section 1.5rem, page 1rem, row-y 0.5625rem, card-y 0.625rem
Radius: sm 4px, md 8px, lg 14px, pill 999px
North Star: "Refined editorial"
Elevation:
- Card: --shadow-card
- Popover: --shadow-2
Don't:
- Don't pair a border with `--shadow-1`: in dark it draws the edge twice.
- Don't use a colour mark as text, or a free colour anywhere.
- Don't carry the Marketing look outside its section.
Do:
- Do take every colour, font, radius, shadow and layer from a token.
- Do use the `<ds-*>` primitives and extend them when something is missing.
Components (15): Buttons, Chips, Cards, Progress, Inputs and selects, Navigation, Focus, Primary Button, Secondary Button, Ghost Button, Input, Status Chip, Card, Segmented Control, Navigation Item
Map: web/src/ui/
Map: CLAUDE.md
Map: docs/DESIGN_POLICY.md
Map: web/src/ui/tokens.css
Map: web/src/app/features/influence
Map: docs/INFLUENCE_PULT_DESIGN.md
Full: .impeccable/design-full.md (read a section when you need its detail)
