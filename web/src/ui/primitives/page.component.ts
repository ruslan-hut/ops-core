import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, ViewEncapsulation,
  afterNextRender, computed, effect, inject, input, signal, untracked, viewChild,
} from '@angular/core';

import { Params, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from './icon.component';
import { PageFrameService } from './page-frame.service';

/** The work area from which an open record gets a column of its own. */
const DOCK_MIN_WIDTH = 1400;
/** The work area from which a record's page has a reference column. */
const SIDE_MIN_WIDTH = 960;

/** Where a record's page leads back to. */
export interface DsPageBack {
  readonly label: string;
  readonly link: string | string[];
  readonly query?: Params | null;
}

/** The docked record's width for a work area: 36%, between 480 and 640px. */
export function paneWidth(area: number): number {
  return Math.round(Math.min(640, Math.max(480, area * 0.36)));
}

/**
 * The frame of a screen: gutters, one header row, the content at full width,
 * and — on a list — the open record beside it (docs/SCREEN_LAYOUT.md). A
 * screen sets no `max-width`, padding or centring of its own.
 *
 *   <ds-page #page="dsPage" [heading]="'x.title' | translate" [pane]="openId()">
 *     <ds-help topic="x" />
 *     <ds-seg ds-page-views … />
 *     <ds-button ds-page-actions … />
 *     …content…
 *     @if (openId(); as id) {
 *       <x-record ds-page-pane [docked]="page.docked()" … />
 *     }
 *   </ds-page>
 *
 * A record's page names its list in `[back]` and lays out as
 * `.ds-record` > `.ds-record__main` + `.ds-record__side`, with `.ds-props`
 * for the pairs in the side column. A summary is `.ds-stats` over `.ds-blocks`;
 * a form is `.ds-form` > `.ds-form__main` + `.ds-form__side`, its actions in
 * `.ds-form__bar`; `.ds-form--full` is one whose table needs the page.
 *
 * From 768px the header row is pinned; what a screen pins under it stands at
 * `top: var(--page-head, 0px)`.
 *
 * `pane` is the open record's key. Docked, the record sits in a sticky column
 * with its own scroll; narrower, the slot has no box and the record lays
 * itself out (the task drawer).
 */
@Component({
  selector: 'ds-page',
  imports: [IconComponent, RouterLink, TranslateModule],
  exportAs: 'dsPage',
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    class: 'ds-page',
    '[class.ds-page--docked]': 'docked()',
    '[class.ds-page--fill]': 'fill()',
    '[class.ds-page--record]': '!!back()',
    '[class.ds-page--wide]': 'wide()',
    '[class.ds-page--measuring]': '!measured()',
    '[style.--pane-width.px]': 'width()',
    '[style.--dock.px]': 'docked() ? width() : 0',
    '[style.--page-head.px]': 'frame.head()',
    '(pointerdown)': 'pressed(true); track($event)',
    '(focusin)': 'track($event)',
    '(keydown)': 'pressed(false)',
  },
  template: `
    <div class="ds-page__col">
      <div #top class="ds-page__top" aria-hidden="true"></div>
      <header #head class="ds-page__head" [class.ds-page__head--stuck]="stuck()">
        @if (back(); as b) {
          <a class="ds-page__back" [routerLink]="b.link" [queryParams]="b.query ?? null">
            <ds-icon name="arrow_back" [size]="18" /><span>{{ b.label }}</span>
          </a>
        }
        <h1 class="ds-h1 ds-page__title" tabindex="-1" [class.ds-page__title--none]="!heading()"
            [attr.title]="back() ? heading() || null : null">{{ heading() || back()?.label }}</h1>
        <ng-content select="ds-help" />
        <ng-content select="[ds-page-views]" />
        <ng-content select="[ds-page-meta]" />
        <span class="ds-page__space"></span>
        <div #slot class="ds-page__slot"></div>
        <ng-content select="[ds-page-actions]" />
      </header>
      <ng-content />
    </div>
    <div #paneBox class="ds-page__pane" tabindex="-1" [attr.role]="docked() ? 'region' : null"
         [attr.aria-label]="docked() ? ('ds.pane.label' | translate) : null">
      <ng-content select="[ds-page-pane]" />
    </div>
  `,
  styles: [`
    .ds-page { display: block; min-width: 0; }
    .ds-page__col { position: relative; display: flex; flex-direction: column; gap: 1rem; min-width: 0; padding: 0 1rem; }
    /* A closed dialog is an empty box, and each would take a gap. */
    .ds-page__col > ds-modal { display: contents; }
    .ds-page__top { position: absolute; top: 0; width: 1px; height: 1px; }
    .ds-page__head {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.75rem;
      min-height: 56px; margin-bottom: -1rem; padding: 0.5rem 0;
    }
    /* What takes the focus stops clear of the pinned header, and of a row the
       screen pins under it (--page-pin). On the elements, not as the scroller's
       padding: that sends the page to the top on a key typed in the header. */
    .ds-page__col > :not(.ds-page__head) :where(a, button, input, select, textarea, [tabindex], [data-record]) {
      scroll-margin-top: calc(var(--page-head, 0px) + var(--page-pin, 0.5rem));
    }
    .ds-page__title { text-wrap: var(--page-title-wrap, wrap); margin: 0; min-width: 0; overflow-wrap: anywhere; }
    .ds-page__title:focus { outline: none; }
    .ds-page__space { flex: 1 1 0; }
    .ds-page__slot { display: none; }
    @media (min-width: 768px) {
      .ds-page__col { padding: 0 2rem; }
      /* Pinned, with the timer in it. Its surface takes the gutters too, or
         the shadows of what scrolls under it would show at the sides. */
      .ds-page__head {
        position: sticky; top: 0; z-index: 10; min-height: 64px;
        margin-inline: -2rem; padding-inline: 2rem; background: var(--surface-canvas);
      }
      .ds-page__head--stuck { box-shadow: 0 1px 0 var(--border-subtle); }
      .ds-page__head:has(.ds-modal__scrim) { z-index: var(--z-modal); }
      .ds-page__slot:not(:empty) { display: flex; min-width: 0; }
    }

    /* A record: the way back to its list, then its name. Pinned, a long name
       takes two lines at most — the whole of it is in the tooltip. */
    .ds-page__back {
      display: inline-flex; align-items: center; gap: 0.25rem; flex: none; min-height: 32px;
      font-family: var(--font-compact); font-size: 0.875rem; color: var(--text-secondary); text-decoration: none;
      border-radius: var(--radius-sm);
    }
    .ds-page__back:hover { color: var(--accent); }
    .ds-page__back:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    @media (max-width: 767.98px) {
      .ds-page--record .ds-page__back { flex-basis: 100%; margin-bottom: -0.25rem; }
    }
    @media (min-width: 768px) {
      .ds-page--record > .ds-page__col > .ds-page__head { flex-wrap: nowrap; }
      .ds-page--record > .ds-page__col > .ds-page__head > :not(.ds-page__title, .ds-page__space) { flex-shrink: 0; }
      .ds-page--record > .ds-page__col > .ds-page__head > .ds-page__title {
        min-width: 8rem; font-size: 1.25rem; line-height: 1.25;
        display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden;
      }
      /* Short of room the name keeps it: the way back is its arrow, read out in full. */
      .ds-page--record:not(.ds-page--wide) > .ds-page__col > .ds-page__head > .ds-page__back { position: relative; min-width: 32px; }
      .ds-page--record:not(.ds-page--wide) > .ds-page__col > .ds-page__head > .ds-page__back > span {
        position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap;
      }
      /* The buttons keep their icons, and what still does not fit (the timer,
         a view switch) takes a second line rather than the page's edge. */
      .ds-page--record:not(.ds-page--wide) > .ds-page__col > .ds-page__head { flex-wrap: wrap; }
      .ds-page--record:not(.ds-page--wide) > .ds-page__col > .ds-page__head > .ds-page__title { flex: 100 1 14rem; }
      .ds-page--record:not(.ds-page--wide) > .ds-page__col > .ds-page__head .ds-label-wide {
        position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap;
      }
      .ds-page--record:not(.ds-page--wide) > .ds-page__col > .ds-page__head .ds-btn:has(.ds-label-wide) {
        width: 32px; height: 32px; padding: 0; gap: 0; justify-content: center;
      }
    }
    /* Nothing to name yet, or nothing found: the list's name, for a screen reader. */
    .ds-page__title--none { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }

    /* A record's content and, where the page has the room, its reference
       column; narrower, the column follows the content. */
    .ds-record { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem 1.5rem; align-items: start; }
    .ds-page--wide > .ds-page__col > .ds-record { grid-template-columns: minmax(0, 1fr) 340px; }
    .ds-page--wide > .ds-page__col > .ds-record--reading {
      grid-template-columns: minmax(0, var(--reading-width, 48rem)) 340px;
      justify-content: center;
    }
    .ds-record__main, .ds-record__side { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
    /* Keep the properties beside the record. Allow for the pinned title,
       the bottom quick-create button and a little space for card shadows. */
    .ds-page--wide > .ds-page__col > .ds-record > .ds-record__side:not(.ds-record__side--flow) {
      position: sticky;
      top: calc(var(--page-head, 0px) + 0.75rem);
      max-height: calc(100dvh - var(--page-head, 0px) - 6rem);
      overflow-y: auto;
      padding: 0.25rem;
      margin: -0.25rem;
    }
    /* Name and value pairs of the reference column. */
    .ds-props {
      display: grid; grid-template-columns: minmax(0, 7.5rem) minmax(0, 1fr); gap: 0.5rem 0.75rem;
      align-items: baseline; margin: 0; font-size: 0.875rem;
    }
    .ds-props dt { color: var(--text-secondary); font-size: 0.8125rem; }
    .ds-props dd { margin: 0; overflow-wrap: anywhere; }

    /* A summary: the stats strip, then blocks as many to a row as fit. */
    .ds-stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(9rem, 100%), 1fr)); gap: 0.75rem; }
    .ds-blocks {
      display: grid; grid-template-columns: repeat(auto-fill, minmax(min(420px, 100%), 1fr));
      gap: 1.5rem; align-items: start;
    }
    .ds-blocks > * { min-width: 0; }
    .ds-blocks > .ds-blocks__wide { grid-column: 1 / -1; }

    /* A form: fields to 44rem and its actions in a sticky bar at the foot. A
       page with the room puts the side column beside the fields, the bar on
       top of it. The column's box is dropped on a narrow page, so that the bar
       sticks for the length of the form and not of the column. */
    .ds-form { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
    .ds-form__main { display: flex; flex-direction: column; gap: 1rem; min-width: 0; width: 100%; }
    .ds-form:not(.ds-form--full) > * { max-width: 44rem; }
    .ds-form:not(.ds-form--full) > .ds-form__side > * { max-width: 44rem; }
    .ds-form__side { display: contents; }
    .ds-form__nav { display: none; }
    .ds-form__bar {
      position: sticky; z-index: 5;
      bottom: calc(0.75rem + env(safe-area-inset-bottom, 0px) - var(--main-pad-bottom, 0px));
      display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 0.5rem;
      padding: 0.625rem 0.875rem;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-2);
    }
    /* Above the bottom nav; the form's route hides the FAB (data hideFab). */
    @media (max-width: 767.98px) {
      .ds-form__bar { bottom: calc(56px + 0.5rem + env(safe-area-inset-bottom, 0px) - var(--main-pad-bottom, 0px)); padding: 0.5rem; }
    }
    /* Ends before the FAB: 20px from the right, 52px wide, in a 32px gutter. */
    @media (min-width: 768px) {
      .ds-form--full > .ds-form__bar, .ds-page:not(.ds-page--wide) .ds-form__bar { margin-right: 48px; }
    }
    /* The focus stops clear of a bar at the foot. The scroller's padding, not
       the elements' margin: a textarea brings its caret into view, not its box. */
    main:has(.ds-page:not(.ds-page--wide) .ds-form__bar, .ds-form--full > .ds-form__bar) {
      scroll-padding-bottom: calc(56px + 5rem + env(safe-area-inset-bottom, 0px));
    }
    .ds-page--wide .ds-form:not(.ds-form--full) {
      display: grid; grid-template-columns: minmax(0, 44rem) minmax(0, 340px); gap: 1rem 1.5rem;
    }
    .ds-page--wide .ds-form:not(.ds-form--full) > .ds-form__side {
      display: flex; flex-direction: column; gap: 1rem; min-width: 0;
    }
    .ds-page--wide .ds-form:not(.ds-form--full) .ds-form__bar {
      order: -1; top: var(--page-head, 0px); bottom: auto; box-shadow: var(--shadow-card);
    }
    .ds-page--wide .ds-form:not(.ds-form--full) .ds-form__nav {
      display: flex; flex-direction: column; flex-basis: 100%; margin-bottom: 0.25rem;
    }
    .ds-form__nav button {
      min-height: 32px; padding: 0 0.5rem; border: none; border-radius: var(--radius-sm); background: none;
      color: var(--text-secondary); font-family: var(--font-compact); font-size: 0.875rem; text-align: left; cursor: pointer;
    }
    .ds-form__nav button:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .ds-form__nav button:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }

    /* A canvas: the page is as tall as the window and what it holds scrolls
       inside itself. A window too low for that scrolls the page. */
    @media (min-width: 768px) {
      .ds-page--fill, .ds-page--fill > .ds-page__col { display: flex; flex-direction: column; }
      .ds-page--fill { min-height: 100%; }
      .ds-page--fill > .ds-page__col { flex: 1 1 auto; }
    }

    .ds-page__pane { display: contents; }
    /* Before the width is known a record would open as a drawer and jump. */
    .ds-page--measuring > .ds-page__pane { visibility: hidden; }

    /* The column runs to the bottom edge of the window: the page takes back
       the room the shell keeps for the floating button, and gives it to the
       list alone. */
    .ds-page--docked {
      display: grid; grid-template-columns: minmax(0, 1fr) var(--pane-width);
      margin-bottom: calc(-1 * var(--main-pad-bottom, 0px));
    }
    .ds-page--docked > .ds-page__col { padding-bottom: var(--main-pad-bottom, 0px); }
    /* Above what the list pins (group rows, table heads). */
    .ds-page--docked > .ds-page__pane {
      position: sticky; top: 0; z-index: 10; align-self: start;
      display: flex; flex-direction: column; min-width: 0; height: 100dvh;
      background: var(--surface-raised);
      box-shadow: var(--edge-contrast);
    }
    .ds-page__pane:focus { outline: none; }
    .ds-page__pane:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    /* Sticky makes the column a stacking context: what opens over the page
       from inside it lifts the whole column to its layer. */
    .ds-page__pane:has(.ds-page-raise) { z-index: var(--z-drawer); }
    .ds-page__pane:has(.ds-modal__scrim) { z-index: var(--z-modal); }
  `],
})
export class PageComponent {
  readonly heading = input.required<string>();
  /** Key of the record that is open beside the list; null when none is. */
  readonly pane = input<string | null>(null);
  /** A canvas (board, calendar, graph): from 768px the page takes the window's
   *  height, and the element that grows in it scrolls on its own. */
  readonly fill = input(false);
  /** A record's page: the list it belongs to, linked before its name. */
  readonly back = input<DsPageBack | null>(null);

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly frame = inject(PageFrameService);
  private readonly injector = inject(Injector);
  private readonly top = viewChild.required<ElementRef<HTMLElement>>('top');
  private readonly head = viewChild.required<ElementRef<HTMLElement>>('head');
  /** Content is under the pinned header. */
  protected readonly stuck = signal(false);
  private readonly slot = viewChild.required<ElementRef<HTMLElement>>('slot');
  private readonly paneBox = viewChild.required<ElementRef<HTMLElement>>('paneBox');

  private readonly area = signal<number | null>(null);
  readonly measured = computed(() => this.area() !== null);
  /** Whether the work area has room for a record beside the list. */
  readonly canDock = computed(() => (this.area() ?? 0) >= DOCK_MIN_WIDTH);
  readonly docked = computed(() => this.canDock() && !!this.pane());
  /** Room for a record's reference column beside its content. */
  readonly wide = computed(() => (this.area() ?? 0) >= SIDE_MIN_WIDTH);
  protected readonly width = computed(() => paneWidth(this.area() ?? 0));

  private opener: HTMLElement | null = null;
  /** The last thing pressed was a pointer. A screen may focus the row itself
   *  before it opens, so `:focus-visible` can't tell the two apart. */
  private byPointer = false;
  /** Returns nothing on purpose: a host listener whose expression is false
   *  cancels the event, and no key would reach a field on the page. */
  protected pressed(pointer: boolean): void { this.byPointer = pointer; }
  /** What was last used inside the record; null when the list was. */
  private inPane: Element | null = null;
  private waiting: MutationObserver | null = null;
  protected track(e: Event): void {
    const at = e.target as Element;
    this.inPane = this.paneBox().nativeElement.contains(at) ? at : null;
  }

  constructor() {
    const destroyed = inject(DestroyRef);
    afterNextRender(() => {
      const slot = this.slot().nativeElement;
      this.frame.setSlot(slot);
      this.area.set(this.host.offsetWidth);
      const head = this.head().nativeElement;
      const watch = new ResizeObserver(() => {
        this.area.set(this.host.offsetWidth);
        this.frame.setHead(head.offsetHeight);
      });
      watch.observe(this.host);
      watch.observe(head);
      const scrolled = new IntersectionObserver((seen) => this.stuck.set(!seen[seen.length - 1].isIntersecting));
      scrolled.observe(this.top().nativeElement);
      destroyed.onDestroy(() => {
        watch.disconnect();
        scrolled.disconnect();
        this.waiting?.disconnect();
        this.frame.release(slot);
      });
    });
    effect(() => {
      if (this.measured()) this.frame.setDock(this.docked() ? this.width() : 0);
    });
    effect(() => {
      const key = this.pane();
      untracked(() => {
        if (!key) return this.left();
        this.entered();
        this.reveal(key);
      });
    });
  }

  /** Opened from the keyboard, the docked record takes the focus; a click
   *  leaves it in the list. A drawer looks after its own. */
  private entered(): void {
    const box = this.paneBox().nativeElement;
    if (this.docked() && this.inPane) return this.stay(box, this.inPane);
    const from = document.activeElement as HTMLElement | null;
    if (!from || from === document.body || box.contains(from)) return;
    this.opener = from;
    if (this.docked() && !this.byPointer && !from.matches('input, textarea, select')) {
      afterNextRender(() => box.focus({ preventScroll: true }), { injector: this.injector });
    }
  }

  /** Another record from within the record: the screen may render it anew, and
   *  the focus would drop to the page. Previous / next can be pressed on. */
  private stay(box: HTMLElement, used: Element): void {
    const step = used.closest('[data-pane-step]')?.getAttribute('data-pane-step');
    afterNextRender(() => {
      const at = document.activeElement;
      if (at && at !== document.body && at !== box) return;
      const button = () => box.querySelector<HTMLButtonElement>(`[data-pane-step="${step}"]:not(:disabled)`);
      const again = step ? button() : null;
      (again ?? box).focus({ preventScroll: true });
      if (!step || again) return;
      // The record is still being read: its buttons come with it.
      this.waiting?.disconnect();
      const seen = this.waiting = new MutationObserver(() => {
        const ready = button();
        if (!ready && document.activeElement === box) return;
        seen.disconnect();
        if (document.activeElement === box) ready?.focus({ preventScroll: true });
      });
      seen.observe(box, { childList: true, subtree: true });
    }, { injector: this.injector });
  }

  /** Previous / next can walk past the edge of the window: the open row
   *  (`data-record="<key>"`) is kept in sight. */
  private reveal(key: string): void {
    if (!this.docked()) return;
    afterNextRender(() => this.host.querySelector(`[data-record="${CSS.escape(key)}"]`)
      ?.scrollIntoView({ block: 'nearest' }), { injector: this.injector });
  }

  /** Closed: the focus goes back to the row, unless it is elsewhere already. */
  private left(): void {
    const back = this.opener;
    this.opener = null;
    this.inPane = null;
    this.waiting?.disconnect();
    if (!back) return;
    afterNextRender(() => {
      const at = document.activeElement;
      const lost = !at || at === document.body || this.paneBox().nativeElement.contains(at);
      if (lost && back.isConnected) back.focus({ preventScroll: true });
    }, { injector: this.injector });
  }
}
