import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, ViewEncapsulation,
  afterNextRender, effect, inject, input, model, output, signal, untracked, viewChild,
} from '@angular/core';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { TranslateModule } from '@ngx-translate/core';

import { ButtonComponent } from './button.component';
import { IconComponent } from './icon.component';
import { dialogOpen } from '../overlay';

/** Same split the shell renders from: max 767.98px meets min 768px exactly. */
const MOBILE_QUERY = '(max-width: 767.98px)';
let nextId = 0;

/**
 * The secondary controls of a screen — filter chip rows, sort, grouping,
 * "save view" — held back so the content gets the screen.
 *
 * One projection, two layouts, both closed by default and opened by
 * `<ds-filter-toggle>`:
 * - from 768px, an inline panel under the toolbar — a disclosure, not a
 *   dialog: no scrim, no focus trap, the board stays usable while it's open;
 * - below 768px, a modal bottom sheet with its own close / reset / done.
 * `pinned` drops the first one: from 768px the controls always stand in the
 * host's own toolbar (payment requests, two fixed rows).
 * Nothing is rendered twice, so there is no second copy of a control to
 * drift out of sync.
 *
 * `count` is the number of active narrowings the consumer wants advertised
 * on the toggle (keep search and the primary lens out of it — they're on
 * screen anyway); `reset` fires from the "Reset" links, which render only
 * while `count > 0`.
 */
@Component({
  selector: 'ds-filter-sheet',
  exportAs: 'dsFilterSheet',
  imports: [CdkTrapFocus, TranslateModule, ButtonComponent, IconComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    class: 'ds-fs',
    '[class.ds-fs--open]': 'open()',
    '[class.ds-fs--pinned]': 'pinned()',
    '(document:keydown.escape)': 'onEsc()',
  },
  template: `
    @if (open() && mobile()) {
      <div class="ds-fs__scrim" (click)="hide()"></div>
    }
    <div class="ds-fs__panel"
         [id]="panelId"
         [attr.role]="open() && mobile() ? 'dialog' : null"
         [attr.aria-modal]="open() && mobile() ? 'true' : null"
         [attr.aria-label]="heading()"
         [cdkTrapFocus]="open() && mobile()">
      <div class="ds-fs__head">
        <h2 class="ds-h3 ds-fs__title">{{ heading() }}</h2>
        @if (count() > 0) {
          <ds-button variant="link" size="sm" (click)="reset.emit()">
            {{ 'ds.filterSheet.reset' | translate }}
          </ds-button>
        }
        <button #closeBtn type="button" class="ds-fs__close"
                [attr.aria-label]="'common.close' | translate"
                (click)="hide()">
          <ds-icon name="close" [size]="20" />
        </button>
      </div>
      <div class="ds-fs__body">
        <ng-content />
      </div>
      <div class="ds-fs__foot">
        <ds-button variant="primary" [block]="true" (click)="hide()">
          {{ 'ds.filterSheet.done' | translate }}
        </ds-button>
      </div>
    </div>
  `,
  styles: [`
    .ds-fs { display: contents; }
    .ds-fs:not(.ds-fs--open) .ds-fs__panel { display: none; }
    .ds-fs__head, .ds-fs__foot, .ds-fs__scrim { display: none; }

    /* Desktop: an inline panel under the toolbar. */
    @media (min-width: 768px) {
      .ds-fs--open .ds-fs__panel {
        display: block;
        padding: 0.875rem 1rem;
        background: var(--surface-raised);
        border-radius: var(--radius-md);
        box-shadow: var(--shadow-card);
        animation: ds-fs-drop var(--motion-fast) var(--motion-ease);
      }
      .ds-fs__body { display: flex; flex-direction: column; gap: 0.75rem; }
      .ds-fs.ds-fs--pinned .ds-fs__panel, .ds-fs--pinned .ds-fs__body { display: contents; }
    }

    @media (max-width: 767.98px) {
      .ds-fs--open .ds-fs__scrim {
        display: block;
        position: fixed; inset: 0;
        background: var(--overlay-scrim);
        z-index: var(--z-drawer);
      }
      .ds-fs--open .ds-fs__panel {
        position: fixed; left: 0; right: 0; bottom: 0;
        z-index: calc(var(--z-drawer) + 1);
        display: flex; flex-direction: column;
        max-height: 85dvh;
        background: var(--surface-raised);
        border-radius: var(--radius-lg) var(--radius-lg) 0 0;
        box-shadow: var(--shadow-3);
        animation: ds-fs-in var(--motion-base) var(--motion-ease);
      }
      .ds-fs--open .ds-fs__head {
        display: flex; align-items: center; gap: 0.5rem;
        padding: 0.75rem 0.75rem 0.5rem 1rem;
        border-bottom: 1px solid var(--border-subtle);
      }
      .ds-fs__title { flex: 1; margin: 0; }
      .ds-fs__close {
        display: inline-flex; align-items: center; justify-content: center;
        width: 40px; height: 40px;
        border: none; background: transparent; cursor: pointer;
        color: var(--text-secondary);
        border-radius: var(--radius-md);
      }
      .ds-fs__close:hover { color: var(--text-primary); background: var(--surface-sunken); }
      .ds-fs__close:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
      .ds-fs--open .ds-fs__body {
        display: flex; flex-direction: column; gap: 1rem;
        padding: 1rem;
        overflow-y: auto;
        overscroll-behavior: contain;
      }
      .ds-fs--open .ds-fs__foot {
        display: block;
        padding: 0.75rem 1rem calc(0.75rem + env(safe-area-inset-bottom, 0px));
        border-top: 1px solid var(--border-subtle);
      }
    }
    @keyframes ds-fs-in {
      from { opacity: 0; transform: translateY(16px); }
      to   { opacity: 1; transform: translateY(0); }
    }
    @keyframes ds-fs-drop {
      from { opacity: 0; transform: translateY(-4px); }
      to   { opacity: 1; transform: translateY(0); }
    }
    @media (prefers-reduced-motion: reduce) {
      .ds-fs--open .ds-fs__panel { animation: none; }
    }
  `],
})
export class FilterSheetComponent {
  readonly heading = input.required<string>();
  readonly count = input(0);
  readonly open = model(false);
  /** From 768px the controls stand in the host's own toolbar, always shown,
   *  and the host hides the toggle; the phone keeps the sheet. */
  readonly pinned = input(false);
  readonly reset = output<void>();

  /** The panel's id, for the toggle's aria-controls. */
  readonly panelId = `ds-fs-${nextId++}`;
  /** Whether the sheet is the modal phone layout. Drives the dialog
   *  semantics and focus handling; the visual split is pure CSS. */
  readonly mobile = signal(false);

  private readonly injector = inject(Injector);
  private readonly closeBtn = viewChild<ElementRef<HTMLButtonElement>>('closeBtn');
  private returnFocus: HTMLElement | null = null;

  constructor() {
    if (typeof matchMedia !== 'undefined') {
      const mq = matchMedia(MOBILE_QUERY);
      this.mobile.set(mq.matches);
      const onChange = (e: MediaQueryListEvent) => this.mobile.set(e.matches);
      mq.addEventListener('change', onChange);
      inject(DestroyRef).onDestroy(() => mq.removeEventListener('change', onChange));
    }

    // Modal on a phone: focus moves into the sheet when it opens and back to
    // whatever opened it when it closes. The desktop panel is a disclosure —
    // focus stays on the toggle.
    effect(() => {
      if (this.open()) {
        if (!untracked(this.mobile)) return;
        untracked(() => {
          this.returnFocus ??= document.activeElement as HTMLElement | null;
        });
        afterNextRender(() => this.closeBtn()?.nativeElement.focus(), { injector: this.injector });
      } else if (this.returnFocus) {
        this.returnFocus.focus();
        this.returnFocus = null;
      }
    });
  }

  /** `opener` is where focus goes back to on close. Passed explicitly
   *  because a tap does not focus a button in iOS Safari, so
   *  `document.activeElement` can't be trusted to name it. */
  show(opener?: HTMLElement): void {
    if (opener && this.mobile()) this.returnFocus = opener;
    this.open.set(true);
  }
  hide(): void { this.open.set(false); }
  toggle(opener?: HTMLElement): void {
    if (this.open()) this.hide(); else this.show(opener);
  }

  protected onEsc(): void {
    // A dialog raised from inside the sheet (a prompt, a confirm) owns Esc.
    if (this.open() && this.mobile() && !dialogOpen()) this.hide();
  }
}

/** The button that opens a `<ds-filter-sheet>`. Icon-only on a phone; on
 *  desktop it carries the word. While anything is narrowed a Reset button
 *  sits beside it on every width — so an active filter is visible, and one
 *  press away from cleared, with the panel closed. */
@Component({
  selector: 'ds-filter-toggle',
  imports: [TranslateModule, IconComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'ds-ft' },
  template: `
    <button type="button" class="ds-ft__btn"
            [class.ds-ft__btn--on]="sheet().count() > 0"
            [class.ds-ft__btn--open]="sheet().open()"
            [attr.aria-haspopup]="sheet().mobile() ? 'dialog' : null"
            [attr.aria-controls]="sheet().mobile() ? null : sheet().panelId"
            [attr.aria-expanded]="sheet().open()"
            [attr.aria-label]="sheet().count() > 0
              ? ('ds.filterSheet.toggleActive' | translate: { count: sheet().count() })
              : sheet().heading()"
            (click)="sheet().toggle($any($event.currentTarget))">
      <ds-icon name="tune" [size]="18" />
      <span class="ds-ft__label">{{ sheet().heading() }}</span>
      @if (sheet().count() > 0) {
        <span class="ds-ft__count ds-tabular">{{ sheet().count() }}</span>
      }
      <ds-icon class="ds-ft__chevron" [name]="sheet().open() ? 'expand_less' : 'expand_more'" [size]="16" />
    </button>
    @if (sheet().count() > 0) {
      <!-- Filters are remembered between visits (Work), so clearing them has
           to be one obvious press on every width, not a faint word. -->
      <button type="button" class="ds-ft__reset"
              [attr.aria-label]="'ds.filterSheet.resetAll' | translate"
              [title]="'ds.filterSheet.resetAll' | translate"
              (click)="sheet().reset.emit()">
        <ds-icon name="filter_alt_off" [size]="18" />
        <span class="ds-ft__reset-label">{{ 'ds.filterSheet.reset' | translate }}</span>
      </button>
    }
  `,
  styles: [`
    .ds-ft { display: inline-flex; align-items: center; gap: 0.25rem; flex: 0 0 auto; }
    .ds-ft__btn {
      display: inline-flex; align-items: center; justify-content: center; gap: 0.25rem;
      min-width: 40px; height: 40px;
      padding: 0 0.625rem;
      background: var(--surface-raised);
      color: var(--text-secondary);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      font: inherit; font-size: 0.8125rem; font-weight: 600;
      cursor: pointer;
      transition: border-color var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .ds-ft__btn:hover { color: var(--text-primary); }
    .ds-ft__btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .ds-ft__btn--on {
      background: var(--accent-soft);
      color: var(--accent-soft-fg);
      border-color: var(--accent);
    }
    /* Reset: an icon button the size of the toggle on a phone, icon + word from
       768px. Accent-coloured so it reads as an action, not a caption. */
    .ds-ft__reset {
      display: inline-flex; align-items: center; justify-content: center; gap: 0.25rem;
      min-width: 40px; height: 40px; padding: 0 0.5rem;
      background: var(--surface-raised);
      color: var(--accent-soft-fg);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      font: inherit; font-size: 0.8125rem; font-weight: 500;
      cursor: pointer;
      transition: border-color var(--motion-fast) var(--motion-ease),
                  background-color var(--motion-fast) var(--motion-ease);
    }
    .ds-ft__reset:hover { border-color: var(--accent); background: var(--accent-soft); }
    .ds-ft__reset:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .ds-ft__label, .ds-ft__chevron, .ds-ft__reset-label { display: none; }
    @media (min-width: 768px) {
      .ds-ft__btn { height: 32px; padding: 0 0.5rem 0 0.625rem; font-weight: 500; }
      .ds-ft__btn--open:not(.ds-ft__btn--on) { border-color: var(--text-muted); color: var(--text-primary); }
      .ds-ft__label, .ds-ft__chevron { display: inline-flex; }
      .ds-ft__count {
        min-width: 18px; padding: 0 0.3125rem;
        border-radius: var(--radius-pill);
        background: var(--accent); color: var(--accent-fg);
        font-size: 0.6875rem; font-weight: 600; line-height: 18px; text-align: center;
      }
      .ds-ft__reset { height: 32px; padding: 0 0.625rem 0 0.5rem; }
      .ds-ft__reset-label { display: inline; }
    }
  `],
})
export class FilterToggleComponent {
  readonly sheet = input.required<FilterSheetComponent>();
}
