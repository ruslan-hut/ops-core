# Marketing (the influence dashboard) — section design policy

Applies to `web/src/app/features/influence/` and to the backend answers that this
section draws. It is exception Z2 to the general rules (`CLAUDE.md`, "Frontend design system
rules" → "The Marketing section is the one exception"); this document says **exactly how**
the section differs and where the boundary lies.

The task has one goal: **the section must look like the MVP dashboard** the marketing team
uses every day. Not "in the spirit of", not "on the same palette" — the same. Any decision
that can't be backed by a line from the reference is a deviation and needs a record in § 7.

## 1. The reference

| | |
|---|---|
| Source | `index.html` of the MVP copy, kept locally in `local/` and not in the repository — a working copy of the MVP, one file, 765 KB |
| Live dashboard | a Claude artifact (not reachable from code: only its owner can read it, in a browser) |
| What in it is the truth | the `<style>` block (lines 6–778) and the static header markup (lines 779+) |
| Icons | `icons/*.svg` of the same local copy; those already carried over are in `web/public/assets/influence/` |

The reference opens without data: the header, tabs, background and filter row are drawn
statically, the sections are empty. That is enough to compare the chrome; comparing tables
takes the dashboard itself, in the marketing lead's browser.

**Comparison rule:** when changing the section's looks, open the reference alongside and compare the specific spot, not
your memory of it. The values below are quotes from its `:root` and classes, not "matched" ones.

## 2. How it is done now (the approach)

1. **The section is outside the shell.** `/influence` is mounted in `app.routes.ts` outside `shell`:
   `InfluenceComponent` is the whole page, with no rail, top bar or mobile navigation.
   The toast and confirm hosts live above `router-outlet`, so they work; the global
   quick-create (the `C` key) does not, and that is right: the dashboard has its own "Add" button.
2. **Tokens are overridden on the host.** `.infh` overrides `--surface-*`,
   `--text-*`, `--border-*`, `--accent*`, `--radius-*`, `--shadow-card*`. Because of this the
   primitives (`ds-card`, `ds-chip`, `ds-input`, `ds-select`, `ds-button`) repaint
   themselves, with no fork — this is the section's main architectural decision and it must be kept.
3. **`ViewEncapsulation.None` on the host** + the `.infh__*` prefix on every rule, plus
   `body.op-marketing` (the class is set in the constructor and removed in `ngOnDestroy`) — so that
   the beige reaches the window edges on overscroll.
4. **The header is written by hand**, following the dashboard's markup: the brand line, the tabs in the order of
   2026-10-27, then the "more" and "+" icons.
5. **The block header is `op-inf-head`** (mark + name in capitals + subtitle line).
6. **There are more tabs than screens**: six views answer with `op-influence-stub` — "this
   screen isn't built yet, the task is such-and-such". The decision on record: looks first, content
   afterwards.

The approach is right and should not change. The gaps with the reference are not in it but in the values (§ 6).

## 3. Palette

The only source is the reference's `:root`. In the section these values are assigned **through the design
system tokens on `.infh`**, not as literals in place.

| Role in the dashboard | Value | Token in the section |
|---|---|---|
| Page background (Pantone 4755C) | `#E0CEC5` | `--surface-canvas`, `body.op-marketing` |
| Panel ("glass") | `rgba(255,255,255,.92)` + the `--glass-hi` gradient + `blur(18px) saturate(170%)` | `--surface-raised` |
| Band (section) | `rgba(246,246,246,.94)` | — (needs its own, see § 6.4) |
| Input field | `#F6F6F6`, border `rgba(0,0,0,.14)` | `--surface-sunken`, `--border-strong` |
| Selected | `#E8E8E8` | `--surface-lane` |
| Tile under an icon | `#EDEDED` | — |
| Text | `#000000` | `--text-primary` |
| Secondary text | `#6B635D` | `--text-secondary` |
| Muted | `rgba(107,99,93,.55)` | `--text-muted` |
| Table lines | `rgba(0,0,0,.1)`, grid `rgba(0,0,0,.08)` | `--border-subtle` |
| Accent (brand) | `#A71F1F`, background `rgba(167,31,31,.09)` | `--accent`, `--accent-soft`, `--domain-marketing` |
| Chart beige | `#D8C2B6` | — (`--bar2`, `--neutral`) |

**Colour semantics are not those of OpsCore:**

- "good" is **black** (`--ok: #000`, background `rgba(0,0,0,.07)`), not green;
- "bad" is the **brand red** `#A71F1F`, background `rgba(167,31,31,.1)`;
- "attention" is the grey-brown `#6B635D` on beige `rgba(216,194,182,.55)`;
- a warning block has red text, background `#F6E1E1`, border `rgba(167,31,31,.35)`.

Green `#1B6E34` on `#E1F0E5` does exist in the reference — but only in four values:
"updated today", "material received", "yes" in a choice cell and a positive ROMI.
The `:root` comment says "we don't use green" — that is about statuses and charts, and the
contradiction should be read as: **green = a fact has happened**, an evaluation is black or red.

The app's status tokens (`--status-*`, `--priority-*`) are **not used** in the section:
`#9C2A2A` instead of `#A71F1F` is already a different red.

## 4. Typography

**The family is Montserrat, by the product owner's decision.** The reference declares the stack
`Gilroy → Manrope → Montserrat`: there is no Gilroy licence, and the team sees the dashboard in
Manrope. The product owner agreed on Montserrat as the replacement for Gilroy across the whole product
(`DESIGN_POLICY.md` § 1.1), and the section makes no exception of itself: **no second font
is added to OpsCore for its sake**. The consequence we knowingly live with:
Montserrat in the build is a variable font at 400–700, so the dashboard's 300 and 800 are not available.
400 stands in for the light weight, 700 for the extra bold. This is the only place where the
section deliberately falls short of the reference, and it shows in the capitalised labels:
they are slightly denser than in the dashboard.

| | Reference | In the section |
|---|---|---|
| Family | `Gilroy` → `Manrope` → `Montserrat` | Montserrat (`--font-sans`) in every role |
| Base | `300 13px/1.45` | `400 13px/1.45` on `.infh` |
| Bold | `800` | `700` (Montserrat's ceiling) |
| Label / table header | `800 9.5px`, capitals, `letter-spacing: .1em`, colour `--ink2` | |
| Tab | `800 11px`, capitals, `.06em` | |
| Button | `800 10.5px`, capitals, `.06em` | |
| Block name (`h3`) | `800 14px`, capitals, `.04em` | |
| Table text | `300 13px`, `font-variant-numeric: tabular-nums` on the whole table | digits — Fira (`--font-figures`), the rest Montserrat |
| KPI metric | `800 26px/1.1`, tabular | |
| Small print ("tiny") | `11.5px`, `--ink2` | |

Rules:

0. **Digits are Fira (the product owner's decision, 2026-11-20).** Montserrat is wider than Gilroy, and a row of
   prices did not fit the dashboard's width. Numeric values in tables are set in Fira Sans —
   a font OpsCore already has: the section token `--font-figures` is taken on
   `body.op-marketing`, where `--font-compact` is still Fira, and applies to `.inf-tbl .inf-num`,
   the numeric columns of "Who runs the ads / report" (No., date, prices, views, ER, price per
   view, sales) and their fields. The CI guard allows this one line. Labels, headers and
   text stay Montserrat. Checked at 1456px: the table went 1459 → 1442px (Condensed —
   1428px); the width is mostly held by the headers and selects, not the digits.
1. **Text and labels are one font.** `.infh` points `--font-compact`,
   `--font-compact-narrow` and `--font-mono` at `var(--font-sans)`, so the section has no narrow or
   monospace font, neither of its own nor in the primitives — not in tables, not in buttons
   and chips, not on country codes and request numbers. No separate family is added for the
   section; the family name is still written only in `tokens.css` (CI guard).
2. **Font sizes are in `px`.** The section's base is 13px, while `rem` measures the root 16px: `0.6875rem`
   gives 11px only by accident. All of the section's own rules are written in pixels.
3. **Digits are aligned by the table, not by a class.** `.inf-tbl` and the KPIs carry
   `font-variant-numeric: tabular-nums` as a whole, like `.tbl` in the reference — `.ds-tabular`
   per cell is not needed in the section.

## 5. Geometry, surfaces, elements

**Radii:** band 28 · card 20 · table wrapper 20 · KPI 18 · icon tile 14 ·
field 12 · cell field 10 · pills and buttons 999 · header bottom 22 · drawer 26
on the left.

**Shadows:** `--rim` (an inner white 1px edge) + `--lift`
(`0 1px 2px rgba(0,0,0,.05), 0 6px 18px rgba(0,0,0,.06)`); on hover the lift grows
to `0 10px 24px rgba(40,30,30,.1)`. The shadow never replaces the rim — in the dashboard they go together.

**Grid:** `max-width: 1320px`, side padding `max(16px, safe-area)`, vertical rhythm
between bands 20px, inner band padding 18px.

**Elements:**

- the `.opt` tab is a glass pill; active = `#E8E8E8` fill **and** red text;
  the four coloured tabs (`#DCDCDC` / `#E6F4EA` / `#FFE9D6` / `#E3F0FF`, three of them
  in italics) fill with **black** with white text when active;
- the `.btn` button is a glass pill in capitals; `.solid` is a black fill (the main action
  in forms), "+ Add" is a red fill;
- the `.pill` pill is `800 11px`, radius 999, variants ok/warn/bad/acc/dark per § 3;
- the `.meter` bar is 8px high (5px in a row), black fill, beige for comparison,
  red on overspend;
- the `.tbl` table: `th` in 9.5px capitals on a transparent background with a bottom line, `td` with 9–10px of
  padding and a bottom line on **every** row (none on the last), hover paints the row
  `#F6F6F6`, the total row has a `2px solid #000` top line and a `#F6F6F6` background,
  numeric columns go right; a grey header and vertical lines belong only to the `.sep` variant;
- the filter row is not bare selects but `.fblock` pills: a 9.5px capitalised label on the left,
  the control inside the same glass pill;
- the block header (`.bhead.bhe`) has its mark **on one line with the name**: a 26px icon
  (`vertical-align: -7px`) or a 17px emoji, the name in 14px capitals `.04em`, below it a 12px
  line on what the block is for, and on the right a zone where the block writes its own things ("Last updated",
  sorting). The 42×42 tile (`.itile`) in the reference's CSS is left over from an earlier version:
  on 2026-10-27 the dashboard's owner asked to remove the square above the name, and `band()` no longer
  draws it — don't reproduce it;
- closing a card is a 36px circle, a 2px black border, background `#E3F0FF`.

The drawer (blogger/ad card): width `min(600px, 100%)`, white, a sticky
header, a `rgba(0,0,0,.28)` backdrop, `#F6F6F6` fields with a `rgba(0,0,0,.2)` border, sections in a
1px border with a beige heading strip.
Ours is `op-inf-drawer` (`drawer.component.ts`, Tc67db046): it opens the ad card
from "Who runs the ads / report" and the blogger card from the list; the form's sections are
`.inf-fbox` + `.inf-fbox__h`, fields two to a row — `.inf-form`. The actions are in the panel's sticky
footer. It closes by the circle, a click on the backdrop and Esc. The `/influence/bloggers/:id`
and `/new` pages remain for links.

The shell was compared with the reference's `openDrawer` at 1440px (Tc67db046, 2026-11-25) and repeats it:
the `.glass` frame (1px `rgba(0,0,0,.08)`, `--rim` + `--lift`, not a cast shadow); the panel is a
block, not a flex column, so on a short card the footer stands right below it, and a card without a footer
has 24px at the bottom; the footer buttons are the dashboard's `.btn` (a glass pill, `.solid`, `.ghost`,
`.danger`, height 30px); on opening, focus goes to the first field (quietly — the field's hint does not
cover the header); leaving with changes (circle, backdrop, Esc) does not close but shows a
red strip "There are unsaved changes." with "Save" / "Don't save"; deletion asks in
the same strip (`ask`), not in a dialog; after saving the card closes. The ad's footer:
"Save" · "Blogger card ↗" (a new window) · "Delete" (for us this cancels the ad, the server
does not delete). The scrollbars of the page and the panel are the browser's (`scrollbar-width: thin`), not the
app's 10px ones: on a Mac they overlay, and the panel stands flush with the window edge, as in the dashboard.

**Two levels, not one.** A block in the dashboard is a grey band, and the table inside it is a
separate white glass panel. A screen that puts a table straight into a white
card loses exactly the layering the dashboard is recognised by:

```
section.inf-band            ← grey, radius 28, 18px of breathing room inside
  op-inf-head               ← mark + name + purpose line, its own things on the right
  div.inf-wrap              ← white glass panel, radius 20, its own scroll
    table.inf-tbl
```

## 5a. The section's shared classes

The dashboard's rules live **in the host** (`influence.component.ts`), which has
`ViewEncapsulation.None`; every selector starts with `.infh`. A screen takes a class and does not
keep a copy of the rules — before this, six screens had grown six nearly identical tables.

| Class | What it is |
|---|---|
| `.inf-band` | a band block (grey, 28px) |
| `.inf-wrap` | the white glass panel around a table, with its own horizontal scroll |
| `.inf-tbl` | the dashboard's table; `.inf-num` — a numeric column, `tr.inf-click` — a link row, `tfoot` — the total under a black line |
| `.inf-tbl--top` | the variant with `vertical-align: top` (multi-line cells) |
| `.inf-kpis` / `.inf-kpi` (`.k`, `.v`, `.d`) | the KPI row |
| `.inf-filters` / `.inf-fblock` / `.inf-flbl` / `.inf-grow` | the filter row as pills |
| `.inf-sub`, `.inf-tiny`, `.inf-muted`, `.inf-na`, `.inf-ok`, `.inf-bad`, `.inf-warnbox` | text roles and colour semantics |
| `.inf-card` | a white window (form, card): inside it `ds-section` gets a border, a beige heading strip and grey fields |
| `.inf-empty` | "nothing here" as in the dashboard: a white panel, text on the left, actions below it |
| `.inf-onpage` | text directly on the beige — black (the dashboard's rule) |
| `.inf-state`, `.inf-block` | a centred "nothing here" and a block's prose answer under its header |
| `.inf-sort`, `.inf-opts`, `.inf-opt` (`--on`) | choice pills in the right zone of a block header: a mini variant of the tab (12px, no capitals), the active one has a grey fill |
| `.inf-form` (`--inline`), `.inf-w2`, `.inf-fbox` (`--top`), `.inf-sect` | the card form in the drawer — the dashboard's `.form` / `.form.inline` / `.fbox` / `.sect`: a 2-column grid, a section in a light border with a beige heading strip, in `--inline` the label on the left at 38% of the half; the fields are native, `.inf-hint` below a field, `.inf-roval` — a read-only value, `.inf-roin` — a total field, `label.inf-miss` — a required empty one |
| `.inf-lblock` / `.inf-ro-val`, `.inf-banner` (`--bad`), `.inf-chips`, `.inf-pill` (`--ok/--warn/--bad/--acc/--dark`), `.inf-mwarn`, `.inf-romi`, `.inf-stamp`, `.inf-msg`, `.inf-pubwrap`, `.inf-opts--mini` | the other elements of the dashboard's cards under the same name |

A screen keeps only what is its own: column and field widths, its own
cells. A new screen of the section starts from these classes, not from a table of its own.

## 6. What is already done — audit and fixes (2026-11-15)

The audit was done by reading the section's code against the reference; the discrepancies found were
fixed the same day and **looked at in the running app** (local stand, demo data,
1440×900): "Plan / fact", "Bloggers", "Countries", "Products", "Transfer", the blogger
card and a stub. Items 14–17 were found in that very look-through.

### 6.1 What was right from the start

- The route outside the shell, the beige up to the window edges, the class on `body` removed on leaving.
- Overriding tokens on the host instead of forking primitives.
- The brand line, the tab order and their colours — exactly as in the reference, including the italics and
  the black fill of an active coloured tab.
- The red "+" button: `.btn.addmain` is red in the reference too.
- The mark on one line with the block name — that very change to the reference of 2026-10-27.
- Emoji and the lack of a mobile layout do not break CI: the emoji guard excludes the folder,
  the Cyrillic guard passes — all copy goes through i18n.
- Stubs instead of dead tabs.

### 6.2 What was fixed

| # | What | Before | After |
|---|---|---|---|
| 1 | Font in tables | Fira Sans Condensed | Montserrat: `--font-compact*` and `--font-mono` on `.infh` point at `--font-sans` |
| 2 | Monospace | JetBrains Mono on the country code, request number, promo code, article, waybill number | the same Montserrat |
| 3 | Base font size | 16px (inherited) | 13px/1.45 on `.infh`, the section's own rules in px |
| 4 | Radii | `--radius-md: 16px`, `--radius-lg` left alone | field 12, cell 10, panel 20, band 28; the button is a pill, the card is 20 |
| 5 | "Glass" | flat white .92 | the `--mk-glass-hi` gradient + `backdrop-filter: blur(18px) saturate(170%)` on the header, tabs, panels, KPIs and filters |
| 6 | Active tab | only red text | red text **and** the `#E8E8E8` fill |
| 7 | The red for "bad" | `--status-blocked-*` (`#9C2A2A`) | `--accent` / `--accent-soft` (`#A71F1F`) — three places: an expensive ad and a broken ER, stock below three weeks, card errors |
| 8 | Block structure | a table straight in a white card | band → white glass panel → table |
| 9 | Block header | 20px icon, no right zone | 26px icon / 17px emoji, the name in 14px capitals, a 12px subtitle, a slot on the right (`ng-content`) |
| 10 | Six copies of the table | its own CSS in every screen | one `.inf-tbl` in the host; only the widths stay with the screen |
| 11 | Table | the header always grey, lines only between rows | a 9.5px capitalised header on transparent, a line on every row, none on the last, the total — a 2px black line and a grey strip |
| 12 | Filter row | bare selects in a row | `.inf-fblock` pills with a capitalised label; a field inside a pill loses its own border |
| 13 | Rhythm | `gap: 1rem` between blocks | 20px, like the band's `margin-top` in the reference |
| 14 | Block mark | the icon landed **above** the name: Tailwind preflight makes `img` a block | `display: inline-block` — the mark on one line with the name, as the dashboard's owner asked on 2026-10-27 |
| 15 | "Nothing here" | a white card with a centred 32px icon | a white panel, the phrase on the left, the button below it (the reference's `.empty`); six Material icons left the data along the way |
| 16 | Blogger card | the form stood directly on the beige | a white `.inf-card` window: bordered sections with a beige heading strip, `#F6F6F6` fields with a border |
| 17 | Text on the beige | grey `--text-secondary` | black — the reference's rule "text directly on the beige is only black" |
| 18 | `.ds-tabular` per cell | 7 places (blogger and product counters, the blogger card's figures) | removed: `.inf-tbl` and `.be__value` align their own digits (§ 4.3); the class is forbidden by the guard |

The new i18n key is `influence.filter.search` ("Search"), the label of the search pill;
it was added to both dictionaries.

### 6.3 What remains open

- **The KPI block** (`.inf-kpis`) is written, but no screen shows it yet: the numbers
  that stand in the KPI row in the dashboard live in the "Goals" table here. It will appear together with
  "Content" and "Competitors".
- **`--toph`** (the header height in a CSS variable) and sticky table headers will be needed by
  "Content"; they don't exist now.
- **Weights 300/800** are not available in Montserrat (see § 4).
- **The reference's mobile breakpoints** (960 / 760 / 560) exist only on the KPIs; the rest of the
  section is desktop.

### 6.4 Risks of the approach (not gaps, but worth recording)

- `ViewEncapsulation.None` on the host: the rules stay in `<head>` after leaving the section.
  Only the prefix saves us — **every** selector in the section's files starts with `.infh`,
  `.op-marketing` or the component's own class. Tag selectors (`table`, `h3`)
  are forbidden in the section.
- Overriding `--radius-md` and `--font-*` on the host affects **all** of the section's
  primitives. That is the desired behaviour; they must not be changed in place inside a feature — only on
  `.infh`.
- Two of the section's rules reach into the primitives' inner classes (`.ds-btn`,
  `.ds-card`, `.ds-field__control`, `.ds-select__control`, `.ds-sb`) — where
  a token can't express the shape: the button pill, the panel radius, a borderless field inside a
  filter pill. That is the whole list; it does not grow without a record here.
- One selector goes above `body`: `html:has(> body.op-marketing)` — the browser scrollbar
  of the page while the section is open (§ 5, the drawer).

## 6.5 Side-by-side comparison in two windows (2026-11-15, evening)

The reference was served at `http://127.0.0.1:8777` (static files from the MVP copy, kept locally in `local/` and not in the repository), the section —
on the local stand, both windows 1440×900. "Plan / fact", "Bloggers", "Countries" and
"Products" were compared. It turned out that without data the reference draws more than the chrome: it has empty states of
its own, and those were exactly what differed.

The chrome matched by computed values: band `rgba(246,246,246,.94)`, radius 28, padding 18,
`--page #E0CEC5`, tab `800 11px`/`.06em`/`7px 14px`/`#E8E8E8`+red text, block
header 14px `.04em` — one to one. Only the font weights differed (§ 4).

| # | What | Before | After |
|---|---|---|---|
| 19 | Empty screen | the band and block header were drawn **only when there were rows**: "Bloggers", "Countries", "Products" and "Parcels" without data showed a bare white panel with no block name | the band and `op-inf-head` are always drawn, the empty state lives inside them — as in the reference |
| 20 | Empty panel | one grey phrase | a `800 15px` heading in capitals `.02em` + a hint below it (the reference's `.empty h2`); every screen has its own text |
| 21 | Empty "Goals" | prose on the band | a white panel with a heading — in the reference this block is the only one of the four in a panel, the other three write prose |
| 22 | Block marks | the emoji 👥 🌍 📦 🚚 📌 | the reference's icons: `band()` knows exactly six — `flag`, `target`, `chart`, `bulb`, `box`, `funnel`, and it has no emoji in block headers. "Bloggers" and "Who runs the ads" — `funnel`, "Countries" and "Parcels" — `flag`, "Products" — `box`; the stubs "Content" — `box`, "Competitors" — `target`, "Rules" — `bulb` |
| 23 | Subtitles | on four screens the header had no purpose line | added; "Countries" got a counter in its name — "Countries in play · N", as in the reference |
| 24 | A bare field in the filter row | the "Code" field on "Countries" stood without a pill | in `.inf-fblock` with a label |
| 25 | Sorting the ads | the right zone of the "Who runs the ads" header was empty, the row order was whatever the server sent | "Sort" and the reference's four pills: Fact price (the default) · Fact views · Claude score · Date added. The choice lives in `localStorage`, as in the reference |

The icons `flag`, `funnel`, `box`, `bulb` were added to `web/public/assets/influence/` — all six
are there now.

### Sorting the ads (row 25) — a rule, not just an order

The reference sorts **bloggers**, not rows: rows are grouped by the pair "country +
blogger", a group takes its blogger's best figure (the cheapest price, the most
views, the highest score), and the order is set by groups. One blogger's ads
must not be split up — a month is planned by bloggers, not by separate publications.

A group without the figure goes to the end and is sorted there by date added: it is not
"the worst", it is "not known yet", and placing it among the expensive ones would say something
the data doesn't. A zero price or zero views reads as "nothing happened", a zero Claude
score as a real verdict.

The rule is extracted into `ad-sort.ts` as the pure function `sortAds(ads, key)` and covered by tests —
only the pills and remembering the choice stay in the component.

### What the comparison found — the product owner's decisions (2026-11-17)

1. **"Period" as in the reference — done.** The "range" recorded above was a mistake: in
   the reference it is a dropdown of months (from 2025 — only months with data, plus
   every month from the current one to the end of 2027), grouped by year under a bold "Year
   YYYY"; the current month is marked "· now". Ours is the same list (`periodOptions` in
   `month-options.ts`, past months — `GET /influence/ads/months`). A year is a **selectable**
   item (`strong` on `ds-select`: bold in the list and in the field), as in the reference — the sum of
   its months, read only (Tb04ee219): "Goals" add up the months' plans (the target price is
   the year's budget ÷ the year's views, weighted), the table shows the ads of every month
   of the year without input fields and without "Add", "Dynamics" shows the twelve months of that year.
   Even within a year, each ad is evaluated against its own month and its own country.
2. **"Dynamics" for one country, as in the reference — done.** The country comes from the filter; with
   "All countries" there are pills of the countries with published ads, and the choice is remembered in `localStorage`.
   The columns are the months with published ads over the 12 months up to the selected one and "Total", the rows are
   the reference's (ads published, bloggers, views, budget, avg. price per view), a click on a
   month selects it. The server computes the figures (`GET /influence/ads/dynamics`,
   `Dynamics()` in `ad.go`), the price per view is weighted (`FactCPVOf`).
3. **The "Goals" table is wider than the window** at 1440 — the panel's scroll stays; compare with data
   when there is some.
4. **The reference's filter pills stretch across the row**, ours fit their content. With
   two controls there is nothing to stretch; come back to it when there are as many filters.
5. **The "Plan / fact" filter row**: on the right are "Blogger" and a red "+ Ad", which the
   reference doesn't have — they stay (this is where we add ads).

## 7. Accepted deviations from the reference

These are not debts — it was decided so; change them only with a new decision by the product owner.

1. **"+ Add" is an icon, not a word.** In the reference the button has words; our tab row
   is longer (our own views), so the button is collapsed into a red round icon. The colour is kept.
2. **Our own views under the "more" icon.** The 1C catalogue and the MVP data transfer are not dashboard tabs,
   so they and the exit from the section are tucked into a menu at the end of the row.
3. **Primitives instead of a copy of the markup.** Forms and buttons are `ds-*` repainted with tokens,
   not the dashboard's CSS copied over. The look is copied, not the code.
4. **Material Symbols** only in two chrome icons ("more", "+"). There are no icons from the
   set in the data: a block mark is the dashboard's SVG or an emoji.
5. **The light theme is fixed.** The section doesn't follow the app's theme: the dashboard has one light theme for
   everyone.
6. **Montserrat instead of Gilroy/Manrope** and weights 400/700 instead of 300/800 — the product
   owner's decision for the whole product (`DESIGN_POLICY.md` § 1.1). No second font is added to the
   build for the section's sake.
7. **"Who runs the ads / report" (Ta187cbf4, 2026-11-20).** The table is the dashboard's `.tbl.whot`:
   19 columns in its order, countries by their Ukrainian name, the blogger's number within the country,
   cancelled ones not shown, the band wider than the page column (`.wideband`), the "Total" row
   from the server (`summary.table`). Deviations:
   - the fields and selects in cells are **native** `input`/`select`, painted as in the dashboard:
     ds-* can't be a coloured pill in a cell (a departure from item 3, for this table only);
   - **"Promo code"** is read only: there is one code per blogger (C9), edited in the blogger card;
   - **the blogger payment column** is read only: 1C confirms the payment (F1), a click can't set it;
   - in the header the tracking is `.04em` instead of `.1em`, the "Total" labels are 10.5px instead of 11.5px —
     Montserrat is wider than Gilroy;
   - "+ Add to plan" is below the table, as in the dashboard, but the blogger is picked from a list next to the
     button (the list holds the bloggers of the filter's country), not in a popup window;
   - blogger groups without a fact are ordered by the date they were added in OpsCore, not in the dashboard: the date
     added is not part of the dashboard's export, and the transfer created all the ads at one moment;
   - there is no Claude tracking "!" beside the score (handle, "not tagged", "not found"): its source is the
     Claude tracker and the blogger's `needsCheck`, which will come with the Instagram agent (T99c116e0).
     The "!" for lateness and for the brand page beside the date, the grey rows of moved ads, and packages are done
     (Tb0506767, item 9).

8. **Ad and blogger cards (T2a046db6, 2026-11-25).** The contents, order, labels,
   hints, layout and footer are as in the dashboard's `openIntegration` / `openBlogger`; the fields are
   native (item 3 does not apply to card forms — ds-* can't put a label on the left at 38%).
   Deviations:
   - in the ad card, after "Publication", the evaluation day's likes and comments and the
     "ER snapshot" are entered by hand: in the dashboard Claude writes them, and we have no Instagram agent yet (T99c116e0),
     so "Actual views" is a field, not a value;
   - "Ad price" is stored in the currency of the agreement. The card shows its equivalent at the section's rate;
   - "Promo code / link" in the ad is for reference, sales are counted by the blogger's permanent
     code (C9); the code itself is a field in "Terms" of the blogger card;
   - "Delivery details" are encrypted (I4): they are opened by a button that leaves a trace in the
     journal; "Use" parses the message in the browser by the dashboard's rules
     (`parseShipLocal` → `shared/ship-parse.ts`), there is no second pass by Claude;
   - "Ask Claude to analyse the page" and the new card's checkbox are in place, the
     analysis itself will come with the Instagram agent (T99c116e0); "Avg views (Claude's estimate)" is "—";
   - after "Results of working together" comes ROMI by promo code for the period (T68009ef5);
   - renaming to a taken handle offers "Merge", like the dashboard; besides the ads,
     the parcels move too, the source card is archived (`mergedInto`), and two different
     promo codes are refused with `promo_conflict` instead of silently losing one;
   - moving an ad to the month of publication / of the new plan — Tb0506767; the brand page "!" — with the agent.

9. **Packages, extras, moving, flags (Tb0506767, 2026-11-25).** The "+ Add to
   plan" form is the dashboard's `pform` (number of ads "at least 1 / or exactly", price for all, views,
   "from / to", the page — required), tags under the blogger (`minTag`), ✓ / ✕ on a pending one,
   "!" with the `.cpop` popover, the grey row "↪ moved to …" at the bottom of the country — as in the dashboard.
   Deviations:
   - **an extra ad is added by the manager** with the "+ Extra ad" button at the bottom of
     the ad card: in the dashboard the Claude tracker found them, and we don't have it (T99c116e0).
     The "min. 1" hint says "watched… add with the button", not "Claude is watching";
   - the blogger for the form is picked from a list next to the button (item 7), so the drawer holds
     only the form itself, without the dashboard's table of bloggers;
   - a package without a price is not divided: in the dashboard `pkgTotal` was then taken from the price of one ad
     on the blogger card, and at the first decision on an extra it was divided as if it were the price of the whole
     package — 3 × 3000 + 1 confirmed → 4 × 750 (3000 instead of 12,000). That is a bug in the
     dashboard (the product owner's decision of 2026-11-25); here an empty package price leaves each ad
     the reel price from the blogger card;
   - the hint at the price ("one payment of X for N ads (plan P, actual N)") is computed on
     read, not stored like the dashboard's `costNote`: N is the number the price was last divided by
     (`keep.length`), read from the ad's fee. So a cancellation, as in
     the dashboard, changes neither the prices nor the hints.
   - the transfer does not read the export's package columns (package, package price, extra to…):
     there are no packages in the dashboard's data (comment of 2026-11-19). It does read the columns for the plan start, moved
     from / moved, brand page and tagged.

   The calculations are 1:1 with the dashboard (compared on 2026-11-25, `pkgDecide`): a decision on an extra divides
   the package price equally, `r2` each, without spreading the remainder, over all the package's live ads
   (stage ≠ cancelled) — planned, confirmed and others still pending; on ✕ —
   without the rejected one, which becomes cancelled. A pending one gets no price before any
   decision; after a decision on a neighbour it gets its share. Cancelling an ad of a package does not touch the price of
   the others: the cancelled one drops out of the sums, like any cancelled one (3 × 2000,
   one cancelled → 4000). The earlier re-division on cancellation (plan of 2026-11-18) was removed.

10. **Non-ad integrations (Tc4c81880, 2026-12-12).** Content for the brand page, a press pack, a live stream,
   stories are visible where the dashboard shows them: in "Results of working together" of the blogger card (the kind is
   in small print under the date) and in "Parcels"; they are not in the table or the figures. Deviations:
   - the integration card has a **"Kind"** field (labels — the dashboard's `KINDS`), in the empty spot
     after "Page to tag": in the dashboard the kind can't be set, it comes only from the import;
   - in the recommendations the content quality and the "Kind of work" are taken only from ads: the dashboard's `contentRate` and
     `lastDealOf` look at all of the blogger's integrations;
   - the package and "+ Extra ad" are only for an ad; the dashboard doesn't check the kind, because
     it never has packages of non-ads.

11. **Budget for a period and "Team comment" (Taf8c7afd, 2026-12-12).** `openQuarter`,
    `saveQuarter`, `.qhint`, `noteCell` are as in the dashboard: an equal division with the month rounded
    to a whole number (the remainder is not spread), a month corrected by hand lives until the same
    period is saved again, a period can't be deleted — nor can it in the dashboard. Deviations:
    - the period's share is converted into the monthly plan's currency on writing;
    - the transfer stores the period's budget as a record and does not recalculate the plan: the months' figures, with
      manual corrections, come in the plans file;
    - a month in the plans file is the month's whole table: a country that isn't in it (removed with × in the dashboard)
      is deleted by the transfer from `rows` and `order` together with the manual fact, like the dashboard (T966a0143);
    - country names come from the browser (`Intl`, uk), as in the whole section, not from the dashboard's list.

12. **Rules (T6d8e49f9).** 13 accordions in the order of `renderRules`, a light-blue band,
    tables and a search over `CELL_INFO`, "Brand style" inside the content rating. The rate
    and settings forms use native fields that save on `change`, as in the dashboard.
    The search and the example input are `ds-input`, the delete confirmation is the shared OpsCore dialog.
    The countries for the text come from the directory. Until the tracker is connected,
    the dashboard's label for a missing check is shown; the list of direct competitors is the dashboard's fallback
    list until their directory appears. The API fetches the rates at 09:00 Kyiv time.
    Plan/fact, dynamics, recommendations, the latest ad's price and packages use one
    revision of the settings per request. Each month's budget is converted to the base before
    adding up. An unknown rate is shown as a dash. The evaluation day, the snapshot days,
    the search window, the verdict boundary and the referral terms come from the same revision.
    Snapshots recorded earlier are kept. The term for the lateness icon is counted
    from the end of the plan, the grace period belongs to the search status.
13. **The "Plan / fact" plan table (T966a0143, 2026-12-15).** The group backgrounds come from the spec DC57553e3a §2:
   "Planned so far" `#FFF7D6`, "Fact" `#E9F5EC`; the live dashboard's CSS for them, for ▲ ▼ × and
   for the colour of "% done" was not read — the % colour is taken from the deviations (`#1B6E34` / `#A71F1F`).
   Compare on the same data with a screenshot of the dashboard (step 7 of the task).
   The "Ads by country · month" block (`plan-ads.component.ts`) follows the `planAdsBand` /
   `padAdd` code of dashboard version 1797368028-4e1d, where it is written but not wired into `renderPlanning`; by
   the product owner's decision (2026-12-15) it stands below the plan, as in the spec §4, and the ads table is again
   "Who runs the ads / report". The dashboard's CSS for `.pads` / `.padh` / `.padadd` was not read: the country
   cards are white with their own shadow, the format badge is `inf-pill` (barter warn, referral acc,
   paid dark, like the dashboard's `.pill`).
14. **"Referral payments" (Tc6fa2afa, 2026-12-24).** Follows the dashboard's `refBand` code; there it
   is called only from `renderIntegrations`, which is not wired in, so the band is not visible on the live
   dashboard. Ours stands below "Who runs the ads / report". Compared on the
   same data: rows, order, sums, due dates and statuses matched. Differences: the payment
   of a referral deal is marked by 1C too (F1), the promo code is the blogger's single code (C9), the ROMI
   hint shows the formula without the profit and cost sums (F3).

## 8. What's next

1. **A visual comparison** with the reference in two windows was done on 2026-11-15 for four
   screens, the result is in § 6.5. Not compared: the screens we don't have yet, and all
   states with data (§ 9.1).
2. **KPIs and sticky headers** — together with "Content" (`--toph` from the dashboard's header).
3. **New screens of the section** start from the classes of § 5a, not from a table of their own.
4. **CI guards** — done (`.github/workflows/ci.yml`, the "Design-system lint
   guards" block): in `web/src/app/features/influence` these became errors: `--status-` and
   `--priority-`, `--font-compact*` / `--font-mono` / `.ds-mono` / `.ds-tabular` and
   `data-theme`. The only exception is overriding the font tokens on the host
   in the form `--font-…: var(--font-sans);`: there is no other way to declare "one font in
   the section". The distance to the reference no longer grows silently.

## 9. Open questions

1. **What the look-through did not cover.** The stand has almost no data: the "Who runs
   the ads" table, the blogger list, the parcel list and the request card are visible only empty.
   Rows with data — hover, totals, warnings, "!" — are checked on a real
   set; until then they have been checked only in code.
2. **Weights.** Montserrat is agreed and stays; the dashboard's 300/800 are not available.
   If the capitalised labels look heavy at the comparison, one option is to add Montserrat's 300
   weight (the variable file doesn't contain it, a separate subset is needed).
3. **Green.** Confirm the reading in § 3: green is only "a fact has happened", evaluations are
   black and red.
4. **Mobile.** Decided (the product owner, 2026-11-17): desktop only, the reference's breakpoints
   are not reproduced.
