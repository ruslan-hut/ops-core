import { Component, DestroyRef, OnInit, computed, effect, inject, signal, untracked } from '@angular/core';
import { DatePipe } from '@angular/common';
import { Router } from '@angular/router';
import { Subscription } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ApiService } from '../../core/api.service';
import { SessionStore } from '../../state/session.store';
import { CalendarEvent, CalendarResponse, CalendarScope } from '../../shared/models';
import { WorkScope, WorkTeamStore, bindWorkScope, effectiveWorkScope, workScopeOptions } from '../work/work-scope';

import { TranslationService } from '../../core/i18n/translation.service';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SegComponent } from '../../../ui/primitives/seg.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';

interface DayCell {
  date: string;          // YYYY-MM-DD
  day: number;
  isCurrentMonth: boolean;
  isToday: boolean;
  isWeekend: boolean;
  events: CalendarEvent[];
}

/**
 * Unified visual calendar — month grid of deadlines, vacations, sick
 * days, birthdays, and playbook-run starts. All from /calendar/events
 * which aggregates existing collections; no new data layer.
 *
 * Selection model: clicking any day opens the side panel with that
 * day's full event list. Clicking an event in the panel deep-links to
 * the underlying task / run / user.
 */
@Component({
  selector: 'op-calendar',
  standalone: true,
  imports: [
    DatePipe, TranslateModule,
    CardComponent, ChipComponent, IconComponent, SegComponent, ButtonComponent,
    HelpTipComponent,
  ],
  template: `
<div class="cal">
  <!-- Toolbar only: the page header belongs to the Work screen. -->
  <div class="cal__head">
    <div class="cal__nav">
      <button type="button" class="cal__nav-btn" (click)="prevMonth()" [attr.aria-label]="'calendar.prev' | translate">
        <ds-icon name="chevron_left" [size]="20" />
      </button>
      <button type="button" class="cal__month" (click)="goToday()">
        {{ monthCursor() | date:'MMMM yyyy' }}
      </button>
      <button type="button" class="cal__nav-btn" (click)="nextMonth()" [attr.aria-label]="'calendar.next' | translate">
        <ds-icon name="chevron_right" [size]="20" />
      </button>
    </div>
    <div class="cal__scope-row">
      <ds-seg class="cal__scope"
              [inline]="true"
              iconOnly="mobile"
              [options]="scopeOptions()"
              [value]="scope()"
              [ariaLabel]="'kanban.scope.label' | translate"
              [style.--seg-accent]="'var(--accent-soft-fg)'"
              [style.--seg-accent-soft]="'var(--domain-work-soft)'"
              (change)="setScope($event)" />
      <ds-help-tip class="cal__scope-help" [text]="'fieldHelp.calendar.scope' | translate" />
    </div>
  </div>

  <div class="cal__toolbar">
    <p class="cal__hint ds-hint">
      <span class="cal__hint-text">{{ 'calendar.hint' | translate }}</span>
      @if (loading()) {
        <span class="cal__loading" aria-live="polite">{{ 'common.loading' | translate }}</span>
      }
    </p>
    <label class="cal__filter">
      <input type="checkbox" [checked]="showAllTypes()" (change)="toggleAllTypes()" />
      <span>{{ 'calendar.showAllTypes' | translate }}</span>
    </label>
  </div>

  @if (loadFailed()) {
    <!-- A month with no dots and a month we never got are not the same
         thing — say so rather than letting the grid read as "all clear". -->
    <div class="cal__failed" role="alert">
      <ds-icon name="cloud_off" [size]="20" />
      <span class="ds-body-sm">{{ 'errors.unreachable' | translate }}</span>
      <ds-button variant="secondary" size="sm" (click)="reload()">
        <ds-icon ds-button-leading name="refresh" [size]="16" />
        {{ 'errors.retry' | translate }}
      </ds-button>
    </div>
  }

  <div class="cal__layout" [attr.aria-busy]="loading()">
    <ds-card class="cal__grid-card" padding="sm">
      <div class="cal__weekdays">
        @for (w of weekdayLabels; track w) {
          <div class="cal__weekday ds-caption">{{ w | translate }}</div>
        }
      </div>
      <div class="cal__grid">
        @for (cell of cells(); track cell.date) {
          <button type="button" class="cal__cell"
                  [class.cal__cell--other]="!cell.isCurrentMonth"
                  [class.cal__cell--today]="cell.isToday"
                  [class.cal__cell--weekend]="cell.isWeekend"
                  [class.cal__cell--selected]="cell.date === selectedDay()"
                  [class.cal__cell--has-events]="cell.events.length > 0"
                  (click)="selectedDay.set(cell.date)">
            <div class="cal__cell-day ds-tabular">{{ cell.day }}</div>
            @if (cell.events.length > 0) {
              <div class="cal__cell-dots">
                @for (ev of cell.events.slice(0, 4); track ev.refId || ev.title) {
                  <span class="cal__cell-dot" [class]="dotClass(ev, cell.date)"></span>
                }
                @if (cell.events.length > 4) {
                  <span class="cal__cell-more ds-caption">+{{ cell.events.length - 4 }}</span>
                }
              </div>
            }
          </button>
        }
      </div>
    </ds-card>

    <aside class="cal__panel">
      <ds-card>
        <div class="cal__panel-head">
          <div class="cal__panel-day ds-h2">{{ selectedDay() | date:'d MMMM' }}</div>
          <div class="ds-caption">{{ selectedDay() | date:'EEEE' }}</div>
        </div>
        @if (selectedEvents().length === 0) {
          <p class="cal__empty">
            <ds-icon name="event_available" [size]="32" />
            <span>{{ 'calendar.empty' | translate }}</span>
          </p>
        } @else {
          <ul class="cal__event-list">
            @for (ev of selectedEvents(); track ev.refId || ev.title) {
              <li>
                <button type="button" class="cal__event" (click)="openEvent(ev)">
                  <span class="cal__event-icon" [class]="iconClass(ev.type)">
                    <ds-icon [name]="iconName(ev.type)" [size]="16" />
                  </span>
                  <span class="cal__event-main">
                    <span class="cal__event-title">{{ ev.title }}</span>
                    @if (eventSubtitle(ev); as sub) {
                      <span class="ds-caption cal__event-sub">{{ sub }}</span>
                    }
                  </span>
                  @if (statusLabel(ev); as label) {
                    <ds-chip variant="status" [token]="chipToken(ev)" size="sm">
                      {{ label }}
                    </ds-chip>
                  }
                </button>
              </li>
            }
          </ul>
        }
      </ds-card>

      <ds-card class="cal__legend" padding="sm">
        <div class="cal__legend-in">
        <div class="ds-caption cal__legend-title">{{ 'calendar.legend' | translate }}</div>
        <div class="cal__legend-row">
          <span class="cal__cell-dot cal__dot--deadline"></span>
          <span class="ds-caption">{{ 'calendar.types.deadline' | translate }}</span>
        </div>
        <div class="cal__legend-row">
          <span class="cal__cell-dot cal__dot--vacation"></span>
          <span class="ds-caption">{{ 'calendar.types.vacation' | translate }}</span>
        </div>
        <div class="cal__legend-row">
          <span class="cal__cell-dot cal__dot--sick"></span>
          <span class="ds-caption">{{ 'calendar.types.sick' | translate }}</span>
        </div>
        <div class="cal__legend-row">
          <span class="cal__cell-dot cal__dot--birthday"></span>
          <span class="ds-caption">{{ 'calendar.types.birthday' | translate }}</span>
        </div>
        <div class="cal__legend-row">
          <span class="cal__cell-dot cal__dot--run"></span>
          <span class="ds-caption">{{ 'calendar.types.runStart' | translate }}</span>
        </div>
        </div>
      </ds-card>
    </aside>
  </div>
</div>
  `,
  styles: [`
    .cal { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; }
    @media (min-width: 768px) { .cal { padding: 1rem 2rem 2rem; } }

    .cal__head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 1rem; }
    .cal__nav {
      display: inline-flex; align-items: center; gap: 0.5rem;
      padding: 0.25rem; border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md); background: var(--surface-raised);
    }
    .cal__nav-btn {
      width: 32px; height: 32px;
      display: inline-flex; align-items: center; justify-content: center;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-secondary); border-radius: var(--radius-sm);
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .cal__nav-btn:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .cal__month {
      background: transparent; border: none; cursor: pointer;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 1rem;
      color: var(--text-primary); padding: 0 0.5rem;
      text-transform: capitalize;
    }
    .cal__scope { display: inline-flex; }
    .cal__scope-row { display: inline-flex; align-items: center; gap: 0.25rem; }

    .cal__hint { color: var(--text-muted); margin: 0; max-width: 60ch; }
    .cal__toolbar {
      display: flex; flex-wrap: wrap; align-items: center;
      justify-content: space-between; gap: 0.75rem;
    }
    .cal__filter {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-size: 0.8125rem; color: var(--text-secondary);
      cursor: pointer; user-select: none;
    }
    .cal__filter input { cursor: pointer; }
    .cal__loading { margin-left: 0.5rem; color: var(--text-muted); }
    /* Phone: month and lens on one row. The hint restates what the checkbox
       label already says, so it gives its three lines back to the grid. */
    @media (max-width: 767.98px) {
      .cal { padding-top: 0.75rem; gap: 0.75rem; }
      .cal__head { flex-wrap: nowrap; gap: 0.5rem; }
      .cal__scope-help, .cal__hint-text,
      .cal__hint:not(:has(.cal__loading)) { display: none; }
      .cal__hint .cal__loading { margin-left: 0; }
    }
    .cal__failed {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem;
      padding: 0.625rem 0.875rem;
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
      border: 1px solid var(--status-blocked-border);
      border-radius: var(--radius-md);
    }
    .cal__failed span { flex: 1 1 12rem; }

    /* Layout: grid + side panel side-by-side on desktop, stacked on mobile */
    .cal__layout {
      display: grid; grid-template-columns: 1fr;
      gap: 1rem; align-items: start;
    }
    @media (min-width: 1024px) { .cal__layout { grid-template-columns: 1fr 320px; } }

    .cal__weekdays {
      display: grid; grid-template-columns: repeat(7, minmax(0, 1fr));
      gap: 0.25rem; margin-bottom: 0.25rem;
    }
    .cal__weekday {
      text-align: center; padding: 0.375rem 0;
      color: var(--text-muted);
      letter-spacing: 0.06em; text-transform: uppercase;
    }
    .cal__grid {
      display: grid; grid-template-columns: repeat(7, minmax(0, 1fr));
      gap: 0.25rem;
    }
    .cal__cell {
      aspect-ratio: 1 / 1;
      display: flex; flex-direction: column; align-items: stretch;
      justify-content: space-between;
      padding: 0.375rem 0.4375rem;
      background: var(--surface-canvas);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      cursor: pointer; text-align: left;
      transition: background var(--motion-fast) var(--motion-ease),
                  border-color var(--motion-fast) var(--motion-ease);
    }
    .cal__cell:hover { background: var(--surface-sunken); border-color: var(--border-default); }
    .cal__cell--other { opacity: 0.4; }
    .cal__cell--weekend { background: var(--surface-sunken); }
    .cal__cell--today { border-color: var(--accent); border-width: 2px; }
    .cal__cell--selected {
      background: var(--accent-soft);
      border-color: var(--accent);
    }
    .cal__cell--has-events { font-weight: 600; }
    .cal__cell-day { font-size: 0.8125rem; color: var(--text-secondary); }
    .cal__cell--today .cal__cell-day { color: var(--accent); font-weight: 700; }
    .cal__cell-dots { display: inline-flex; align-items: center; gap: 0.1875rem; flex-wrap: wrap; }
    .cal__cell-dot {
      width: 6px; height: 6px;
      border-radius: 50%;
      background: var(--text-muted);
      flex-shrink: 0;
    }
    /* Range-continuation marker: a small horizontal bar instead of a
       circle, used on every cell of a multi-day event past its start.
       Same color as the matching circle (the type-specific colour rule
       above wins via .cal__dot--<type>), just a different shape. */
    .cal__cell-dot--flow {
      width: 14px; height: 3px;
      border-radius: 2px;
    }
    .cal__cell-more { color: var(--text-muted); font-size: 0.625rem; }
    .cal__dot--deadline { background: var(--status-blocked-fg); }
    .cal__dot--vacation { background: var(--accent); }
    .cal__dot--sick     { background: var(--status-review-fg); }
    .cal__dot--birthday { background: var(--status-done-fg); }
    .cal__dot--run      { background: var(--text-secondary); }

    /* Panel */
    .cal__panel { display: flex; flex-direction: column; gap: 1rem; }
    .cal__panel-head {
      display: flex; flex-direction: column; gap: 0.125rem;
      padding: 0 0 0.5rem;
      margin-bottom: 0.375rem;
      border-bottom: 1px solid var(--border-subtle);
      text-transform: capitalize;
    }
    .cal__panel-day { margin: 0; }
    .cal__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }
    .cal__event-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .cal__event {
      width: 100%;
      display: inline-flex; align-items: center; gap: 0.5rem;
      padding: 0.5rem 0.625rem;
      background: transparent; border: none;
      border-radius: var(--radius-sm); text-align: left;
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .cal__event:hover { background: var(--surface-sunken); }
    .cal__event-icon {
      width: 28px; height: 28px;
      display: inline-flex; align-items: center; justify-content: center;
      border-radius: 50%; flex-shrink: 0;
      background: var(--surface-sunken); color: var(--text-secondary);
    }
    .cal__icon--deadline { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .cal__icon--vacation { background: var(--accent-soft); color: var(--accent); }
    .cal__icon--sick     { background: var(--status-review-bg); color: var(--status-review-fg); }
    .cal__icon--birthday { background: var(--status-done-bg); color: var(--status-done-fg); }
    .cal__icon--run      { background: var(--surface-sunken); color: var(--text-secondary); }
    .cal__event-main { display: flex; flex-direction: column; flex: 1; min-width: 0; }
    .cal__event-title { font-size: 0.875rem; font-weight: 500; color: var(--text-primary); }
    .cal__event-sub { color: var(--text-muted); }

    .cal__legend-in { display: flex; flex-direction: column; gap: 0.375rem; }
    .cal__legend-title { color: var(--text-muted); margin-bottom: 0.25rem; }
    .cal__legend-row { display: inline-flex; align-items: center; gap: 0.5rem; }
  `]
})
export class CalendarComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly destroyRef = inject(DestroyRef);

  /** In-flight /calendar/events request. Paging months quickly used to
   *  race: responses landed in any order and the last one to arrive won,
   *  so the grid could show March's events under "April". Each load now
   *  cancels the previous one. */
  private loadSub?: Subscription;
  protected readonly loading = signal(false);
  protected readonly loadFailed = signal(false);

  protected readonly weekdayLabels = [
    'calendar.weekdays.mon', 'calendar.weekdays.tue', 'calendar.weekdays.wed',
    'calendar.weekdays.thu', 'calendar.weekdays.fri', 'calendar.weekdays.sat',
    'calendar.weekdays.sun',
  ];

  // Cursor for the visible month (always day 1 of that month, UTC).
  protected readonly monthCursor = signal<Date>(this.firstOfMonth(new Date()));
  protected readonly rawEvents = signal<readonly CalendarEvent[]>([]);
  protected readonly selectedDay = signal<string>(this.todayISO());

  /** Show only task-deadline events by default (per Stage-1 spec —
   *  the task calendar is for deadlines, leave / birthdays / run-starts
   *  show up only when the user opts in). Toggle is preserved per
   *  session in localStorage so a user who flips it once doesn't get
   *  reset on every reload. */
  protected readonly showAllTypes = signal<boolean>(
    typeof localStorage !== 'undefined' && localStorage.getItem('calendar.allTypes') === '1'
  );

  /** Filtered events stream — tasks always; everything else only when
   *  the user has opted in via showAllTypes. */
  protected readonly events = computed<readonly CalendarEvent[]>(() => {
    const all = this.rawEvents();
    if (this.showAllTypes()) return all;
    return all.filter((ev) => ev.type === 'deadline');
  });

  protected toggleAllTypes(): void {
    const next = !this.showAllTypes();
    this.showAllTypes.set(next);
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('calendar.allTypes', next ? '1' : '0');
    }
  }

  /** The lens is offered to anyone who has a unit — "My team" is the
   *  subdivision, which an employee has too. Vacation and sick-leave entries
   *  inside it stay the management tier's, decided by the server. */
  private readonly workTeam = inject(WorkTeamStore);
  protected readonly canTeamView = computed(() => this.workTeam.has());

  /** The lens shared by every Work view (work-scope.ts). */
  private readonly workScope = bindWorkScope();
  protected readonly setScope = this.workScope.set;
  protected readonly scope = computed<WorkScope>(() => effectiveWorkScope(this.workScope.scope(), this.canTeamView()));
  protected readonly scopeOptions = computed(() => {
    this.i18n.lang();
    return workScopeOptions(this.translate, this.canTeamView());
  });

  /** (Re)load whenever the lens changes — from the control, a saved view, or
   *  arriving from another Work view. Also the initial load. */
  private readonly loadOnScope = effect(() => {
    this.scope();
    untracked(() => this.load());
  });

  protected readonly cells = computed<DayCell[]>(() => {
    const cursor = this.monthCursor();
    const evByDate = this.eventsByDate(this.events());
    const today = this.todayISO();
    return this.buildMonthGrid(cursor, today, evByDate);
  });

  protected readonly selectedEvents = computed<CalendarEvent[]>(() => {
    const day = this.selectedDay();
    return this.events().filter((ev) => {
      const start = ev.date;
      const end = ev.endDate ?? ev.date;
      return day >= start && day <= end;
    });
  });

  ngOnInit(): void {
    this.destroyRef.onDestroy(() => this.loadSub?.unsubscribe());
  }

  protected reload(): void { this.load(); }

  protected prevMonth(): void {
    const c = this.monthCursor();
    this.monthCursor.set(new Date(c.getFullYear(), c.getMonth() - 1, 1));
    this.load();
  }
  protected nextMonth(): void {
    const c = this.monthCursor();
    this.monthCursor.set(new Date(c.getFullYear(), c.getMonth() + 1, 1));
    this.load();
  }
  protected goToday(): void {
    const today = new Date();
    this.monthCursor.set(this.firstOfMonth(today));
    this.selectedDay.set(this.todayISO());
    this.load();
  }

  protected dotClass(ev: CalendarEvent, cellDate: string): string {
    const base = 'cal__dot--' + (ev.type === 'run_start' ? 'run' : ev.type);
    // Range event AND we're on a day past its start → render as a bar
    // (continuation), not a fresh circle. Conveys "this is still going"
    // without re-implying it begins again every day.
    if (ev.endDate && ev.endDate !== ev.date && cellDate !== ev.date) {
      return base + ' cal__cell-dot--flow';
    }
    return base;
  }
  protected iconClass(t: string): string {
    return 'cal__icon--' + (t === 'run_start' ? 'run' : t);
  }
  protected iconName(t: string): string {
    switch (t) {
      case 'deadline':  return 'event';
      case 'vacation':  return 'beach_access';
      case 'sick':      return 'sick';
      case 'birthday':  return 'cake';
      case 'run_start': return 'rocket_launch';
      default:          return 'event';
    }
  }
  protected chipToken(ev: CalendarEvent): string {
    if (ev.status === 'pending')   return 'review';
    if (ev.status === 'approved')  return 'done';
    if (ev.status === 'rejected')  return 'blocked';
    if (ev.status === 'cancelled') return 'archived';
    return 'review';
  }

  /**
   * Translate the raw status code into a localised chip label, or return
   * '' when there's nothing to show. Vacations and sick records use the
   * me.vacation.status namespace; tasks fall back to task.status.
   */
  protected statusLabel(ev: CalendarEvent): string {
    if (!ev.status) return '';
    if (ev.type === 'vacation' || ev.type === 'sick') {
      return this.translate.instant('me.vacation.status.' + ev.status);
    }
    if (ev.type === 'deadline') {
      return this.translate.instant('task.status.' + ev.status);
    }
    // run_start / birthday — no chip, status not meaningful here
    return '';
  }

  /**
   * Side-panel subtitle. For vacations the backend now sends a flag
   * instead of a composed string, so we translate it here. For runs and
   * sick records the subtitle is user-supplied data (playbook name,
   * notes) and renders as-is. Falls back to userName when the title
   * already differs.
   */
  protected eventSubtitle(ev: CalendarEvent): string {
    if (ev.type === 'vacation' && ev.atOwnExpense) {
      return this.translate.instant('me.vacation.atOwnExpenseShort');
    }
    // For range tasks (startDate → deadline both set) show the span so a
    // user clicking a mid-flow cell can see "why is this task showing
    // today?" at a glance. Date format follows the active language.
    if (ev.type === 'deadline' && ev.endDate && ev.endDate !== ev.date) {
      return this.formatDateRange(ev.date, ev.endDate);
    }
    if (ev.subtitle) return ev.subtitle;
    if (ev.userName && ev.userName !== ev.title) return ev.userName;
    return '';
  }

  /** Formats a [start, end] ISO-day pair as a short "day month" range
   *  in the active language (delegates to Intl.DateTimeFormat). Anchored
   *  at local-noon so DST never shifts the day on the edges. */
  private formatDateRange(startISO: string, endISO: string): string {
    const lang = this.translate.currentLang || 'uk';
    const opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short' };
    const start = new Date(startISO + 'T12:00:00').toLocaleDateString(lang, opts);
    const end = new Date(endISO + 'T12:00:00').toLocaleDateString(lang, opts);
    return start + ' – ' + end;
  }

  /** Click handler — deep-link the event to its underlying entity. */
  protected openEvent(ev: CalendarEvent): void {
    if (!ev.refId) return;
    switch (ev.refType) {
      case 'task': this.router.navigate(['/work', 'board'], { queryParams: { open: ev.refId } }); return;
      case 'run':  this.router.navigate(['/runs', ev.refId]); return;
      // vacation / sick / user — no dedicated detail page yet, leave as-is
    }
  }

  // ── helpers ─────────────────────────────────────────────────────────

  private load(): void {
    const c = this.monthCursor();
    // Fetch a bit beyond the current month so the visible grid (which
    // includes leading/trailing days from neighbour months) has events.
    const from = new Date(c.getFullYear(), c.getMonth(), 1 - 6);
    const to = new Date(c.getFullYear(), c.getMonth() + 1, 6);
    const params = new URLSearchParams();
    params.set('from', this.toISO(from));
    params.set('to', this.toISO(to));
    const sc = this.scope();
    const apiScope: CalendarScope = sc === 'mine' ? 'me' : sc;
    params.set('scope', apiScope);
    this.loadSub?.unsubscribe();
    this.loading.set(true);
    this.loadFailed.set(false);
    this.loadSub = this.api.get<{ events: CalendarEvent[] }>(`/calendar/events?${params}`).subscribe({
      next: (r) => {
        this.rawEvents.set(r.events ?? []);
        this.loading.set(false);
      },
      error: () => {
        this.rawEvents.set([]);
        this.loading.set(false);
        this.loadFailed.set(true);
      },
    });
  }

  private firstOfMonth(d: Date): Date {
    return new Date(d.getFullYear(), d.getMonth(), 1);
  }
  private toISO(d: Date): string {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }
  private todayISO(): string { return this.toISO(new Date()); }

  /** Bucket events into every day they cover so the grid renders a
   *  marker on each cell in the range (start, middle, end). Single-day
   *  events bucket to one cell — same as before. Hard-capped at 92 days
   *  per event to match the backend window cap, so a stale range from
   *  bad data can't blow up the loop. */
  private eventsByDate(evs: readonly CalendarEvent[]): Map<string, CalendarEvent[]> {
    const out = new Map<string, CalendarEvent[]>();
    for (const ev of evs) {
      const start = ev.date;
      const end = ev.endDate && ev.endDate >= ev.date ? ev.endDate : ev.date;
      let cur = start;
      for (let i = 0; cur <= end && i < 92; i++) {
        const list = out.get(cur) ?? [];
        list.push(ev);
        out.set(cur, list);
        cur = this.nextDayISO(cur);
      }
    }
    return out;
  }

  /** Add one calendar day to a YYYY-MM-DD string. Uses local-noon as
   *  the anchor so DST transitions don't accidentally roll back a day.
   *  Matches the local-time convention of toISO / monthCursor. */
  private nextDayISO(iso: string): string {
    const d = new Date(iso + 'T12:00:00');
    d.setDate(d.getDate() + 1);
    return this.toISO(d);
  }

  /** Build a 6-week × 7-day grid covering the visible month. Padded
   *  with prev/next month days so the grid is always 42 cells —
   *  matches the Material / Apple calendar convention. Week starts on
   *  Monday (UA + EU norm). */
  private buildMonthGrid(monthStart: Date, todayISO: string, byDate: Map<string, CalendarEvent[]>): DayCell[] {
    const cur = monthStart;
    // Day-of-week of month-start, with Monday = 0.
    const startDow = (cur.getDay() + 6) % 7;
    const gridStart = new Date(cur.getFullYear(), cur.getMonth(), 1 - startDow);
    const cells: DayCell[] = [];
    for (let i = 0; i < 42; i++) {
      const d = new Date(gridStart.getFullYear(), gridStart.getMonth(), gridStart.getDate() + i);
      const iso = this.toISO(d);
      const dow = d.getDay();
      cells.push({
        date: iso,
        day: d.getDate(),
        isCurrentMonth: d.getMonth() === cur.getMonth(),
        isToday: iso === todayISO,
        isWeekend: dow === 0 || dow === 6,
        events: byDate.get(iso) ?? [],
      });
    }
    return cells;
  }
}
