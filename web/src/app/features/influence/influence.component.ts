import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy, Component, OnDestroy, ViewEncapsulation,
  computed, inject, signal,
} from '@angular/core';
import { NavigationEnd, Event as RouterEvent, Router, RouterLink, RouterOutlet } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { filter, map, startWith } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { IconComponent } from '../../../ui';

/** One tab in the bar. `kind` carries the pult's own colour for the four it
 *  paints apart. */
interface InfTab {
  view: string;
  label: string;
  kind?: 'kb' | 'mtasks' | 'tasks' | 'rules';
}

/**
 * Marketing — the section's host. It owns the top bar and the view switcher;
 * each view is a child route with its own toolbar, as on Work. The view is a
 * path segment rather than a query param for the same reason: the query
 * string is where a view's own filters live.
 *
 * The section is the documented exception to the design system (Z2 in the
 * module questionnaire, recorded in CLAUDE.md): a desktop screen that keeps
 * the MVP pult's shape rather than the mobile-first rules. Copy still goes
 * through i18n — the exception is about looks, not about hardcoded strings.
 *
 * It is routed OUTSIDE the shell (app.routes.ts), so this component is the
 * whole page: no rail, no top bar, as in the pult. The toast and confirm
 * hosts live above the outlet in AppComponent, so those still work here; the
 * global quick-create overlay (key C) does not, which is right — the pult has
 * its own add button.
 *
 * The bar is copied from the pult's own markup, structure and order included:
 * brand line, then the tabs in the order its owner set on 27.10.2026, then
 * the add button. Four of them are painted apart there and are here too.
 * Six of the views do not exist yet and answer with a stub: appearance first,
 * content after, which is the decision on record (Tb6501c61). The two views
 * the pult has no idea about — the 1C catalogue and the temporary MVP import
 * — and the way out of the section fold into one small mark at the end of the
 * row, so the pult's own row reads as the pult's own row.
 */
@Component({
  selector: 'op-influence',
  standalone: true,
  imports: [RouterOutlet, RouterLink, TranslateModule, IconComponent],
  // The bar is the pult's, not the design system's, so it is written out here
  // rather than assembled from ds-* controls. Every rule is prefixed with
  // .infh and the escape hatch stays inside the section.
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:click)': 'close()' },
  template: `
    <div class="infh">
      <header class="infh__top">
        <div class="infh__in">
          <div class="infh__brand">
            <b class="infh__logo">DARK</b>
            <span class="infh__name">{{ 'influence.brand' | translate }}</span>
          </div>

          <nav class="infh__tabs" [attr.aria-label]="'influence.views.label' | translate">
            @for (t of tabs(); track t.view) {
              <button type="button" class="infh__opt"
                      [class.infh__opt--on]="view() === t.view"
                      [class.infh__opt--kb]="t.kind === 'kb'"
                      [class.infh__opt--mtasks]="t.kind === 'mtasks'"
                      [class.infh__opt--tasks]="t.kind === 'tasks'"
                      [class.infh__opt--rules]="t.kind === 'rules'"
                      [attr.aria-current]="view() === t.view ? 'page' : null"
                      (click)="go(t.view)">{{ t.label }}</button>
            }

            <!-- Everything the pult's row has no place for, folded into one
                 mark at its end: our own two views and the way out. -->
            <div class="infh__menuwrap" (click)="$event.stopPropagation()">
              <button type="button" class="infh__more" [attr.aria-expanded]="menu() === 'more'"
                      aria-haspopup="menu" [attr.aria-label]="'influence.more' | translate"
                      (click)="toggle('more')">
                <ds-icon name="more_horiz" [size]="16" />
              </button>
              @if (menu() === 'more') {
                <div class="infh__menu" role="menu">
                  <button type="button" role="menuitem" (click)="go('products'); close()">
                    {{ 'influence.views.products' | translate }}
                  </button>
                  <button type="button" role="menuitem" (click)="go('transfer'); close()">
                    {{ 'influence.views.transfer' | translate }}
                  </button>
                  <a role="menuitem" routerLink="/today" (click)="close()">
                    {{ 'influence.backToOps' | translate }}
                  </a>
                </div>
              }
            </div>

            <!-- «Add» is a mark too, so the whole bar stays one row however
                 long the tab names run. -->
            <div class="infh__menuwrap" (click)="$event.stopPropagation()">
              <button type="button" class="infh__add" [attr.aria-expanded]="menu() === 'add'"
                      aria-haspopup="menu" [attr.aria-label]="'influence.add.button' | translate"
                      (click)="toggle('add')">
                <ds-icon name="add" [size]="16" />
              </button>
              @if (menu() === 'add') {
                <div class="infh__menu" role="menu">
                  @for (a of addItems(); track a.view) {
                    <button type="button" role="menuitem" (click)="go(a.view); close()">
                      {{ a.label }}<span>{{ a.hint }}</span>
                    </button>
                  }
                </div>
              }
            </div>
          </nav>
        </div>
      </header>

      <main class="infh__main">
        <router-outlet />
      </main>
    </div>
  `,
  styles: [`
    /* Z2: the section is the documented exception to the design system — it
       wears the MVP pult's own skin so the people who used the pult recognise
       it. The values are the pult's :root, not an approximation: #E0CEC5 is
       the brand beige (Pantone 4755C), #A71F1F the brand red, white panels at
       92% over the beige with a rim highlight and a soft lift.
       Redefining the tokens on the host rather than restyling each control is
       what makes the whole section follow: ds-card, ds-chip, ds-input and the
       tables all read these.
       Pinned to light on purpose (Z2b: one light theme for everyone, as in
       the pult) — the section does not follow the app's dark theme. */

    /* The beige is the page, edge to edge, and that includes whatever the
       browser paints past the end of the document when a short view bounces.
       The marker goes on the body while the section is open and comes off
       when it closes — put there and taken away by the component itself. */
    /* --font-figures is the figures' face: the app's Fira, narrower than Montserrat,
       so a row of prices fits the pult's width (owner's decision 2026-11-20).
       It is taken here, on the body, where the compact token is still Fira —
       the section host below points that token at Montserrat. */
    body.op-marketing { --mk-page: #E0CEC5; background: var(--mk-page);
      --font-figures: var(--font-compact); }
    /* The page scrolls with the browser's own bar, as the pult does, not the
       app's 10px one: on a Mac it overlays, and the drawer sits flush with
       the window's edge instead of beside a gutter. */
    html:has(> body.op-marketing) { scrollbar-width: thin; }

    .infh {
      --surface-canvas:       var(--mk-page, #E0CEC5);
      --surface-raised:       rgba(255, 255, 255, 0.92);
      --surface-raised-hover: #FFFFFF;
      --surface-sunken:       #F6F6F6;
      --surface-lane:         #E8E8E8;
      --surface-overlay:      #FFFFFF;
      --text-primary:         #000000;
      --text-secondary:       #6B635D;
      --text-muted:           rgba(107, 99, 93, 0.72);
      --border-subtle:        rgba(0, 0, 0, 0.10);
      --border-strong:        rgba(0, 0, 0, 0.14);
      --domain-marketing:      #A71F1F;
      --domain-marketing-soft: rgba(167, 31, 31, 0.09);
      /* The pult's main action is solid brand red, not the app's terracotta. */
      --accent:       #A71F1F;
      --accent-hover: #8E1A1A;
      --accent-soft:  rgba(167, 31, 31, 0.09);
      --accent-fg:    #FFFFFF;
      /* The pult knows one family in one size. Montserrat is the agreed
         stand-in for Gilroy (DESIGN_POLICY.md § 1.1), so the section points
         every role at it: no condensed face and no monospace, neither of
         which the pult has. */
      --font-compact:        var(--font-sans);
      --font-compact-narrow: var(--font-sans);
      --font-mono:           var(--font-sans);
      /* The pult's own radii: a field is 12, a field in a table cell 10, a
         panel 20, a band 28, and anything pill-shaped is round. --radius-md
         is what ds-input reads, so it carries the field value; the two
         controls that want another curve get it below. */
      --radius-md: 12px;
      --radius-sm: 10px;
      --radius-lg: 20px;
      --mk-rim: inset 0 1px 0 rgba(255, 255, 255, 0.95),
                inset 0 0 0 1px rgba(255, 255, 255, 0.55);
      --mk-lift: 0 1px 2px rgba(0, 0, 0, 0.05), 0 6px 18px rgba(0, 0, 0, 0.06);
      /* Glass: the white panel is a highlight gradient over a 92% white,
         blurred and over-saturated so the beige shows through it. A flat
         white was the single thing that made the section read as a tinted
         OpsCore rather than as the pult. */
      --mk-glass-hi: linear-gradient(180deg,
                     rgba(255, 255, 255, 0.85) 0%,
                     rgba(255, 255, 255, 0.35) 48%,
                     rgba(255, 255, 255, 0.12) 100%);
      --mk-glass: var(--mk-glass-hi), var(--surface-raised);
      --mk-blur: blur(18px) saturate(170%);
      /* A band is the grey section a block lives in; the white panels sit
         inside it. */
      --mk-band: rgba(246, 246, 246, 0.94);
      --mk-band-bd: rgba(255, 255, 255, 0.8);
      --shadow-card: var(--mk-rim), var(--mk-lift);
      --shadow-card-hover:
        var(--mk-rim),
        0 2px 4px rgba(40, 30, 30, 0.08),
        0 10px 24px rgba(40, 30, 30, 0.10);
      --shadow-1: var(--mk-lift);

      /* One light theme: native fields (date pickers, selects) stay light
         when the app is dark. */
      color-scheme: light;
      min-height: 100dvh;
      background: var(--mk-page, #E0CEC5);
      color: var(--text-primary);
      /* The pult is set at 13px and everything in it is sized against that.
         The section's own rules are written in px for the same reason: a rem
         here would measure the app's 16px root, not the pult. */
      font-size: 13px;
      line-height: 1.45;
    }

    /* Two controls want a curve of their own: a button is a pill, a panel is
       20px. Both primitives read --radius-md, which the fields have taken. */
    .infh .ds-btn { border-radius: var(--radius-pill); }
    .infh .ds-card { border-radius: var(--radius-lg); }

    /* The pult's top bar: a white band across the page, square at the top and
       rounded at the bottom, that stays while the view scrolls under it. */
    .infh__top {
      position: sticky; top: 0; z-index: 30;
      background: var(--mk-glass);
      border: 1px solid rgba(255, 255, 255, 0.9); border-top: 0;
      box-shadow: var(--shadow-card);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
      border-radius: 0 0 22px 22px;
      padding: 10px max(16px, env(safe-area-inset-left, 0px));
    }
    .infh__in {
      max-width: 1320px; margin: 0 auto;
      display: flex; align-items: center; flex-wrap: wrap; gap: 10px 16px;
    }
    .infh__brand { display: flex; align-items: baseline; gap: 10px; }
    .infh__logo {
      font-size: 18px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.16em;
    }
    .infh__name {
      font-size: 11px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.12em;
      color: var(--text-secondary);
    }

    .infh__tabs { display: flex; flex-wrap: wrap; gap: 6px; }
    .infh__opt {
      border-radius: var(--radius-pill);
      padding: 7px 14px;
      cursor: pointer;
      border: 1px solid rgba(255, 255, 255, 0.9);
      background: var(--mk-glass);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
      font: inherit;
      font-size: 11px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.06em;
      color: var(--text-primary);
      transition: box-shadow var(--motion-fast, 120ms) ease, transform var(--motion-fast, 120ms) ease;
    }
    .infh__opt:hover { box-shadow: var(--shadow-card-hover); }
    .infh__opt:active { transform: scale(0.98); }
    /* «You are here» in the pult is both: the tab fills grey and its name
       goes red. */
    .infh__opt--on { color: var(--domain-marketing); background: var(--surface-lane); }
    /* The four the pult paints apart: a reference tab, two task boards and
       the rules, each with its own wash and italic where it has one. Active,
       they fill black — the pult's way of saying «you are here» on a tab that
       already carries a colour. */
    .infh__opt--kb     { background: #DCDCDC; border-color: #CFCFCF; }
    .infh__opt--mtasks { background: #E6F4EA; border-color: #BFE0C9; font-style: italic; }
    .infh__opt--tasks  { background: #FFE9D6; border-color: #F5CBA7; font-style: italic; }
    .infh__opt--rules  { background: #E3F0FF; border-color: #BFD8F5; font-style: italic; }
    .infh__opt--kb.infh__opt--on,
    .infh__opt--mtasks.infh__opt--on,
    .infh__opt--tasks.infh__opt--on,
    .infh__opt--rules.infh__opt--on {
      background: var(--text-primary); color: #FFFFFF; border-color: transparent;
    }
    /* The mark at the end of the row: everything the pult's row has no place
       for. Round and quiet, so it reads as an end to the row rather than an
       eleventh tab. */
    .infh__more {
      display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; padding: 0;
      border: 1px solid rgba(0, 0, 0, 0.06); border-radius: var(--radius-pill);
      background: var(--surface-sunken); cursor: pointer;
      color: var(--text-secondary);
    }
    .infh__more:hover { color: var(--text-primary); background: #FFFFFF; }

    .infh__menuwrap { position: relative; }
    /* The pult writes its add button out in words; here it is the same mark
       as «more», in the brand red, so the bar holds one row whatever the tab
       names do. */
    .infh__add {
      display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; padding: 0;
      border: 1px solid transparent; border-radius: var(--radius-pill);
      cursor: pointer;
      background: var(--accent); color: var(--accent-fg);
      box-shadow: var(--mk-lift);
    }
    .infh__add:hover { background: var(--accent-hover); }
    .infh__menu {
      position: absolute; right: 0; top: calc(100% + 6px); z-index: 40;
      min-width: 17rem; padding: 6px;
      background: var(--surface-overlay);
      border-radius: 18px;
      box-shadow: var(--mk-rim), 0 10px 24px rgba(40, 30, 30, 0.18);
      display: flex; flex-direction: column; gap: 0.125rem;
    }
    .infh__menu button, .infh__menu a {
      display: block; width: 100%; text-align: left;
      padding: 9px 12px; border: none; border-radius: 12px;
      background: transparent; cursor: pointer; text-decoration: none;
      font: inherit; font-size: 12.5px; font-weight: 700; color: var(--text-primary);
    }
    .infh__menu button:hover, .infh__menu a:hover { background: var(--surface-sunken); }
    .infh__menu button span {
      display: block; margin-top: 2px;
      font-size: 11.5px; font-weight: 400; color: var(--text-secondary);
    }

    .infh__main {
      display: flex; flex-direction: column; gap: 20px;
      max-width: 1320px; margin: 0 auto;
      padding: 16px max(16px, env(safe-area-inset-left, 0px)) 48px;
    }

    /* ——— The pult's own blocks, shared by every view of the section ———
       They live here, on the host, because the host is the one component in
       the section with ViewEncapsulation.None: a view uses the class and
       keeps no copy of the rules. Six views had grown six near-identical
       tables before this. Every selector is prefixed .infh. */

    /* A band: the grey section a block lives in. The white panels — tables,
       KPI — sit inside it, which is the layering the pult reads by. */
    .infh .inf-band {
      display: block; padding: 18px; min-width: 0;
      border-radius: 28px;
      background: var(--mk-band);
      border: 1px solid var(--mk-band-bd);
    }

    /* A white glass panel around a table; it scrolls inside the band rather
       than dragging the page sideways. */
    .infh .inf-wrap {
      overflow-x: auto;
      border-radius: var(--radius-lg); padding: 6px 8px;
      background: var(--mk-glass);
      border: 1px solid rgba(255, 255, 255, 0.9);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
    }

    .infh .inf-tbl {
      width: 100%; border-collapse: collapse;
      font-variant-numeric: tabular-nums;
    }
    .infh .inf-tbl th {
      text-align: left; padding: 10px 10px 8px; white-space: nowrap;
      font-size: 9.5px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.1em;
      color: var(--text-secondary);
      border-bottom: 1px solid var(--border-subtle);
    }
    .infh .inf-tbl td {
      padding: 9px 10px; vertical-align: middle;
      border-bottom: 1px solid var(--border-subtle);
    }
    .infh .inf-tbl tbody tr:last-child td { border-bottom: 0; }
    .infh .inf-tbl .inf-num { text-align: right; white-space: nowrap; font-family: var(--font-figures, inherit); }
    .infh .inf-tbl tr.inf-click { cursor: pointer; }
    .infh .inf-tbl tr.inf-click:hover td { background: var(--surface-sunken); }
    /* The pult closes a table with a black rule and a grey strip. */
    .infh .inf-tbl tfoot td {
      font-weight: 700; background: var(--surface-sunken);
      border-top: 2px solid var(--text-primary); border-bottom: 0;
    }
    .infh .inf-tbl--top td { vertical-align: top; }

    /* KPI: the pult's row of four numbers. */
    .infh .inf-kpis {
      display: grid; gap: 12px;
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
    .infh .inf-kpi {
      display: flex; flex-direction: column; gap: 6px; min-width: 0;
      padding: 14px 16px; border-radius: 18px;
      background: var(--mk-glass);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
    }
    .infh .inf-kpi .k {
      font-size: 9.5px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.1em;
      color: var(--text-secondary);
    }
    .infh .inf-kpi .v {
      font-size: 26px; font-weight: 700; line-height: 1.1;
      font-variant-numeric: tabular-nums;
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .infh .inf-kpi .d { font-size: 12px; color: var(--text-secondary); }

    /* The filter row: each control is a glass pill with its name beside it,
       not a bare field. */
    .infh .inf-filters {
      display: flex; flex-wrap: wrap; align-items: center; gap: 10px;
    }
    .infh .inf-fblock {
      display: flex; align-items: center; flex-wrap: wrap; gap: 8px; min-width: 0;
      padding: 5px 8px 5px 14px; border-radius: var(--radius-pill);
      background: var(--mk-glass);
      border: 1px solid rgba(255, 255, 255, 0.9);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
    }
    .infh .inf-flbl {
      font-size: 9.5px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.12em;
      color: var(--text-secondary); white-space: nowrap;
    }
    /* A field inside a pill loses its own edge — the pill is the edge. */
    .infh .inf-fblock .ds-field__control,
    .infh .inf-fblock .ds-select__control,
    .infh .inf-fblock .ds-sb {
      border: 0; background: var(--surface-sunken);
      border-radius: var(--radius-pill);
    }
    .infh .inf-grow { flex: 1 1 auto; }

    /* The pult's mini pill (.opts.mini .opt): the same glass pill as a tab,
       but at reading size and in sentence case. A tab names a section and
       shouts; a sort is a choice among four and does not. Its «on» state is
       the grey fill, not red — red in this section means «bad». */
    .infh .inf-sort {
      display: flex; align-items: center; flex-wrap: wrap;
      gap: 8px; justify-content: flex-end;
    }
    .infh .inf-sort .inf-flbl { font-size: 10px; letter-spacing: 0.08em; }
    .infh .inf-opts { display: flex; flex-wrap: wrap; gap: 6px; }
    .infh .inf-opt {
      padding: 3px 10px; border-radius: var(--radius-pill); cursor: pointer;
      border: 1px solid rgba(255, 255, 255, 0.9);
      background: var(--mk-glass);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
      font: inherit; font-size: 12px; color: var(--text-primary);
      white-space: nowrap;
      transition: box-shadow var(--motion-fast, 120ms) ease, transform var(--motion-fast, 120ms) ease;
    }
    .infh .inf-opt:hover { box-shadow: var(--shadow-card-hover); }
    .infh .inf-opt:active { transform: scale(0.98); }
    .infh .inf-opt--on { background: var(--surface-lane); font-weight: 700; }

    /* Text roles the pult names. «Good» is black and «bad» is the brand red:
       the app's status colours say it in another palette. */
    .infh .inf-sub { font-size: 12px; color: var(--text-secondary); }
    /* The pult's own rule: text standing directly on the beige page is
       black. Grey is for text on a panel, where it has something to be
       quieter than. */
    .infh .inf-onpage { color: var(--text-primary); }
    .infh .inf-tiny { font-size: 11.5px; color: var(--text-secondary); }
    /* The pult's .btn: a glass pill in bold capitals. --solid is its black
       save, --ghost the bare outline beside it, --danger the red word at the
       far end, --acc a red word on glass. The line is pinned at 14px: the
       pult's button is 30px tall in its face, Montserrat's normal line is
       shorter. */
    .infh .inf-btn {
      display: inline-flex; align-items: center; gap: 6px; padding: 7px 15px; cursor: pointer;
      white-space: nowrap; text-decoration: none; border-radius: 999px;
      border: 1px solid rgba(255, 255, 255, 0.9);
      background: var(--mk-glass-hi), rgba(255, 255, 255, 0.92); color: #000000;
      box-shadow: var(--mk-rim), var(--mk-lift);
      font: 800 10.5px/14px var(--font-sans); letter-spacing: 0.06em; text-transform: uppercase;
      transition: box-shadow 0.15s, transform 0.15s;
    }
    .infh .inf-btn:hover {
      box-shadow: var(--mk-rim), 0 2px 4px rgba(40, 30, 30, 0.08), 0 10px 24px rgba(40, 30, 30, 0.1);
    }
    .infh .inf-btn:active { transform: scale(0.98); }
    .infh .inf-btn:disabled { opacity: 0.45; cursor: default; }
    .infh .inf-btn--solid { background: #000000; color: #FFFFFF; border-color: transparent; box-shadow: var(--mk-lift); }
    .infh .inf-btn--solid:hover { box-shadow: var(--mk-lift); }
    .infh .inf-btn--ghost, .infh .inf-btn--ghost:hover { background: transparent; box-shadow: none; border-color: rgba(0, 0, 0, 0.14); }
    .infh .inf-btn--danger, .infh .inf-btn--acc { color: #A71F1F; }
    .infh .inf-btn--end { margin-left: auto; }
    /* A card in the drawer (op-inf-drawer) is the pult's .form: a grid of
       two, each section in a light frame (.fbox) with the beige only on
       its title strip, a label above its field — or, in an «inline» form,
       beside it at 38% of the half (the ad's card: two pairs to a row). */
    .infh .inf-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
    .infh .inf-form--inline { gap: 8px 14px; }
    .infh .inf-form .inf-w2 { grid-column: 1 / -1; }
    .infh .inf-form label, .infh .inf-lblock {
      display: flex; flex-direction: column; gap: 5px; min-width: 0;
      font: 800 9.5px var(--font-sans); letter-spacing: 0.1em; text-transform: uppercase; color: var(--text-secondary);
    }
    .infh .inf-form input:not([type="checkbox"]), .infh .inf-form select, .infh .inf-form textarea {
      width: 100%; min-width: 0; padding: 8px 10px; border-radius: 12px;
      border: 1px solid rgba(0, 0, 0, 0.2); background: #F6F6F6; color: #000000;
      font: 300 13px var(--font-sans); letter-spacing: 0; text-transform: none;
      /* The pult's face sets a 13px field at an 18px line; Montserrat's
         normal line is two short, which made every field 2px lower. */
      line-height: 18px;
    }
    .infh .inf-form textarea { min-height: 74px; resize: vertical; }
    .infh .inf-form input[readonly] { color: var(--text-secondary); }
    .infh .inf-form input.inf-roin { background: #EDEDED; color: #000000; font-weight: 800; cursor: default; }
    .infh .inf-form input[type="checkbox"] { width: auto; flex: 0 0 auto; margin: 0; }
    .infh .inf-form .inf-hint { font: 300 11.5px var(--font-sans); letter-spacing: 0; text-transform: none; color: var(--text-secondary); }
    .infh .inf-form--inline > label:not(.inf-w2) { flex-direction: row; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
    .infh .inf-form--inline > label:not(.inf-w2) > span:first-child { flex: 0 0 38%; line-height: 1.25; }
    .infh .inf-form--inline > label:not(.inf-w2) > input,
    .infh .inf-form--inline > label:not(.inf-w2) > select,
    .infh .inf-form--inline > label:not(.inf-w2) > .inf-roval { flex: 1 1 0; min-width: 0; }
    .infh .inf-form--inline > label:not(.inf-w2) > .inf-hint { flex: 1 1 100%; }
    /* The pult's .roval keeps its label's capitals and spacing («05.10.2026 · CLAUDE»). */
    .infh .inf-form .inf-roval { font: 300 13px var(--font-sans); padding: 5px 0; color: #000000; }
    .infh .inf-fbox {
      grid-column: 1 / -1; padding: 0 14px 14px; border-radius: 14px;
      border: 1px solid rgba(0, 0, 0, 0.12); background: #FFFFFF;
    }
    .infh .inf-fbox--top { padding-top: 14px; }
    .infh .inf-sect {
      grid-column: 1 / -1; margin: 0 -14px 4px; padding: 8px 14px; border-radius: 13px 13px 0 0;
      background: var(--mk-page, #E0CEC5); color: #000000;
      font: 800 11px var(--font-sans); letter-spacing: 0.08em; text-transform: uppercase;
    }
    .infh .inf-form label.inf-miss > span:first-child { color: #A71F1F; }
    .infh .inf-form label.inf-miss input, .infh .inf-form label.inf-miss select {
      border-color: #A71F1F; box-shadow: 0 0 0 3px rgba(167, 31, 31, 0.1);
    }
    .infh .inf-pubwrap { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; flex: 1 1 0; min-width: 0; }
    .infh .inf-pubwrap > input { flex: 1 1 0; min-width: 0; }
    .infh .inf-pubwrap > .inf-roval { flex: 0 1 auto; white-space: nowrap; }
    .infh .inf-ro-val {
      padding: 8px 12px; border-radius: 12px; background: #F6F6F6; color: #000000;
      font: 300 13.5px var(--font-sans); letter-spacing: 0; text-transform: none;
    }
    .infh .inf-ro-val b { font-weight: 800; }
    .infh .inf-ro-val .inf-tiny { display: block; margin-top: 3px; }
    .infh .inf-banner { margin: 0 0 12px; padding: 10px 16px; border-radius: 16px; background: #F6F6F6; color: #000000; }
    .infh .inf-banner--bad { background: rgba(167, 31, 31, 0.1); color: #A71F1F; }
    .infh .inf-chips { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
    .infh .inf-pill {
      display: inline-flex; align-items: center; gap: 5px; padding: 2px 9px; border-radius: 999px; white-space: nowrap;
      font: 800 11px/1.6 var(--font-sans); background: #EDEDED; color: var(--text-secondary);
    }
    .infh .inf-pill--ok { background: rgba(0, 0, 0, 0.07); color: #000000; }
    .infh .inf-pill--warn { background: rgba(216, 194, 182, 0.55); color: #6B635D; }
    .infh .inf-pill--bad { background: rgba(167, 31, 31, 0.1); color: #A71F1F; }
    .infh .inf-pill--acc { background: rgba(167, 31, 31, 0.09); color: #A71F1F; }
    .infh .inf-pill--dark { background: #000000; color: #FFFFFF; }
    .infh .inf-mwarn {
      padding: 6px 9px; border-radius: 10px; border: 1px solid rgba(167, 31, 31, 0.35);
      background: #F6E1E1; color: #A71F1F; font: 300 12px/1.4 var(--font-sans); letter-spacing: 0; text-transform: none;
    }
    .infh .inf-romi { font-weight: 800; white-space: nowrap; }
    .infh .inf-romi--pos { color: #1B6E34; }
    .infh .inf-romi--neg { color: #A71F1F; }
    .infh .inf-romi--na { color: var(--text-secondary); font-weight: 300; }
    .infh .inf-stamp { margin-top: 14px; font-size: 12px; color: var(--text-secondary); }
    .infh .inf-msg { margin-top: 6px; font-size: 12px; }
    .infh .inf-msg--err { color: #A71F1F; }
    .infh .inf-opts--mini .inf-opt { padding: 3px 10px; font-size: 12px; }
    .infh .inf-muted { color: var(--text-secondary); }
    .infh .inf-na { color: var(--text-muted); }
    .infh .inf-ok { color: var(--text-primary); font-weight: 700; }
    .infh .inf-bad { color: var(--accent); font-weight: 700; }
    .infh .inf-warnbox {
      padding: 6px 9px; border-radius: 10px;
      color: var(--accent); background: #F6E1E1;
      border: 1px solid rgba(167, 31, 31, 0.35);
    }
    /* A card in the pult is a white window: each section inside it sits in a
       light frame with a beige strip for its title, and the fields are light
       grey with an edge. Without the window a form stands on the bare beige,
       which is the one place the pult never puts one. */
    .infh .inf-card {
      display: flex; flex-direction: column; gap: 14px;
      padding: 18px; border-radius: var(--radius-lg);
      background: var(--mk-glass);
      border: 1px solid rgba(255, 255, 255, 0.9);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
    }
    .infh .inf-card .ds-section {
      border: 1px solid rgba(0, 0, 0, 0.12); border-radius: 14px;
      background: var(--surface-overlay); overflow: hidden;
    }
    .infh .inf-card .ds-section__head {
      padding: 8px 14px; border: 0; background: var(--mk-page, #E0CEC5);
    }
    .infh .inf-card .ds-section__heading {
      font-size: 13px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.04em;
    }
    .infh .inf-card .ds-section__body { padding: 14px; }
    .infh .inf-card .ds-field__control,
    .infh .inf-card .ds-select__control { background: var(--surface-sunken); }

    /* «Nothing here yet» as the pult writes it: a white panel with the
       sentence on the left and the way out under it — not a column centred
       on a big icon. */
    .infh .inf-empty {
      padding: 22px 24px; border-radius: 22px;
      background: var(--mk-glass);
      border: 1px solid rgba(255, 255, 255, 0.9);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
    }
    /* .empty h2 in the reference: 800 15px upper .02em, and the sentence
       under it keeps room for the way out. */
    .infh .inf-empty h2 {
      margin: 0 0 6px;
      font-size: 15px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.02em;
      color: var(--text-primary);
    }
    .infh .inf-empty p { margin: 0; max-width: 64ch; color: var(--text-secondary); }
    .infh .inf-empty__row { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }

    .infh .inf-state {
      display: flex; flex-direction: column; align-items: center; gap: 12px;
      padding: 24px 0; color: var(--text-secondary);
    }
    /* What a block says when it has nothing to show: prose under the
       heading, left-aligned, as in the pult. */
    .infh .inf-block {
      display: flex; flex-direction: column; gap: 4px;
      padding: 2px 2px 6px; color: var(--text-secondary);
    }

    @media (max-width: 960px) {
      .infh .inf-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    }
    @media (max-width: 560px) {
      .infh .inf-kpis { grid-template-columns: minmax(0, 1fr); }
    }
  `]
})
export class InfluenceComponent implements OnDestroy {
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly doc = inject(DOCUMENT);

  constructor() {
    this.doc.body.classList.add('op-marketing');
  }

  ngOnDestroy(): void {
    this.doc.body.classList.remove('op-marketing');
  }

  /** Which view is open, read from the path — the one place that parse lives. */
  protected readonly view = toSignal(
    this.router.events.pipe(
      filter((e: RouterEvent): e is NavigationEnd => e instanceof NavigationEnd),
      map(() => this.segment()),
      startWith(this.segment()),
    ),
    { initialValue: this.segment() },
  );

  /** The pult's order, set by its owner on 27.10.2026 and copied as it is.
   *  Ours are not in it — they live under the mark at the end of the row. */
  protected readonly tabs = computed<InfTab[]>(() => [
    { view: 'ads', label: this.t('influence.views.planFact') },
    { view: 'content', label: this.t('influence.views.content') },
    { view: 'requests', label: this.t('influence.views.requests') },
    { view: 'bloggers', label: this.t('influence.views.bloggers') },
    { view: 'countries', label: this.t('influence.views.countries') },
    { view: 'competitors', label: this.t('influence.views.competitors') },
    { view: 'kb', label: this.t('influence.views.kb'), kind: 'kb' },
    { view: 'mtasks', label: this.t('influence.views.mtasks'), kind: 'mtasks' },
    { view: 'tasks', label: this.t('influence.views.tasks'), kind: 'tasks' },
    { view: 'rules', label: this.t('influence.views.rules'), kind: 'rules' },
  ]);

  /** Which menu in the bar is open, if any — they are mutually exclusive, and
   *  a click anywhere else closes whichever one is. */
  protected readonly menu = signal<'add' | 'more' | null>(null);

  /** The pult's add menu offers three things; each of ours opens the view
   *  that owns that record rather than a second way to create it. */
  protected readonly addItems = computed(() => [
    { view: 'bloggers', label: this.t('influence.add.blogger'), hint: this.t('influence.add.bloggerHint') },
    { view: 'ads', label: this.t('influence.add.plan'), hint: this.t('influence.add.planHint') },
    { view: 'countries', label: this.t('influence.add.country'), hint: this.t('influence.add.countryHint') },
  ]);

  protected toggle(which: 'add' | 'more'): void {
    this.menu.update((open) => (open === which ? null : which));
  }
  protected close(): void { if (this.menu()) this.menu.set(null); }

  protected go(view: string): void {
    this.router.navigate(['/influence', view]);
  }

  private t(key: string): string { return this.translate.instant(key); }

  private segment(): string {
    const seg = this.router.url.split('?')[0].split('/')[2] ?? 'ads';
    const known = [
      'products', 'bloggers', 'countries', 'ads', 'requests', 'transfer',
      'content', 'competitors', 'kb', 'mtasks', 'tasks', 'rules',
    ];
    return known.includes(seg) ? seg : 'ads';
  }
}
