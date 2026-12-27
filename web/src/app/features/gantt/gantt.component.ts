import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore } from '../../state/tasks.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { TaskSummary } from '../../shared/models';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { WorkTeamStore, bindWorkScope, effectiveWorkScope, taskInWorkScope, workScopeOptions } from '../work/work-scope';
import { WorkFilters, rememberWorkFilters, reachFilteredTasks, shownOfTotal, timelineParams } from '../work/work-filters';
import { WorkFilterFieldsComponent } from '../work/work-filter-fields.component';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SegComponent } from '../../../ui/primitives/seg.component';
import { FieldHelpDirective } from '../../../ui/primitives/field-help.directive';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { overdueForDoer } from '../../shared/task-overdue';

/** A row built once per render for the visible task list. Carries the
 *  pre-computed pixel offsets so the template stays declarative — no
 *  per-cell math at render time. */
interface BarRow {
  task: TaskSummary;
  /** Left edge in pixels relative to the timeline area. */
  left: number;
  /** Bar width in pixels (min 4 so a point event is still visible). */
  width: number;
  /** Visual class hint — `range` (bar) vs `point` (deadline-only). */
  kind: 'range' | 'point';
}

/** Day-width in pixels. Fixed at V1 — zoom is a future iteration. */
const DAY_WIDTH = 32;

/** Days shown before the anchor (today by default). Kept short so today
 *  sits near the left edge and the visible width goes to what's ahead. */
const DAYS_BEFORE = 7;
/** Days shown after the anchor. */
const DAYS_AFTER = 49;

/** Row height (in pixels). Matches the title cell's natural line-box
 *  so the bar lines up dead-centre. */
const ROW_HEIGHT = 36;

const MS_PER_DAY = 24 * 60 * 60 * 1000;

/**
 * Gantt V1 — horizontal timeline of every visible task, anchored on
 * [today - 7d, today + 49d] with a day-level grid. Bars derive from
 * `(startDate ?? deadline, deadline)`. Single-day tasks (no startDate)
 * render as a 1-day point bar on their deadline cell.
 *
 * Read-only — clicking a bar opens the same op-task-panel the kanban
 * uses. Drag-to-reschedule is a future iteration.
 *
 * Dependency lines: an SVG overlay sits above the bars and draws a
 * faint right-angle path from each dep's bar end to the dependent's
 * bar start. Lines that span tasks not currently visible (filtered
 * out) are skipped — they'd be misleading without their endpoints.
 *
 * Mobile (< 768px): horizontal scroll only works to a point on a
 * phone; the page falls back to a vertical "what's running this
 * week" list so the data stays useful without a giant scroll.
 */
@Component({
  selector: 'op-gantt',
  standalone: true,
  imports: [
    FormsModule, TranslateModule,
    TaskPanelComponent,
    CardComponent, ChipComponent, IconComponent, ButtonComponent, SegComponent,
    FieldHelpDirective, HelpTipComponent, FilterSheetComponent, FilterToggleComponent, WorkFilterFieldsComponent,
  ],
  template: `
    <div class="gt">
      <!-- Toolbar only: the page header belongs to the Work screen. -->
      <div class="gt__head">
        <ds-seg class="gt__scope"
                [inline]="true"
                iconOnly="mobile"
                [options]="scopeOptions()"
                [value]="scope()"
                [ariaLabel]="'kanban.scope.label' | translate"
                [style.--seg-accent]="'var(--accent-soft-fg)'"
                [style.--seg-accent-soft]="'var(--domain-work-soft)'"
                (change)="setScope($event)" />
        <div class="gt__head-actions">
          <ds-button variant="secondary" size="icon" (click)="shiftWindow(-7)"
                     [ariaLabel]="'gantt.prevWeek' | translate">
            <ds-icon name="chevron_left" [size]="18" />
          </ds-button>
          <!-- One button, two faces: "Today" beside the toolbar, the window's
               dates on a phone, where the dates are the row's caption. -->
          <ds-button class="gt__today" variant="secondary" size="toolbar" [block]="true" (click)="goToday()"
                     [ariaLabel]="'gantt.rangeToday' | translate: { range: rangeLabel() }">
            <span class="gt__today-word">{{ 'gantt.today' | translate }}</span>
            <span class="gt__range ds-tabular">{{ rangeLabel() }}</span>
          </ds-button>
          <ds-button variant="secondary" size="icon" (click)="shiftWindow(7)"
                     [ariaLabel]="'gantt.nextWeek' | translate">
            <ds-icon name="chevron_right" [size]="18" />
          </ds-button>
        </div>
        <ds-filter-toggle [sheet]="filters" />
      </div>

      <ds-filter-sheet #filters="dsFilterSheet"
                       [heading]="'ds.filterSheet.heading' | translate"
                       [count]="activeFilterCount()"
                       (reset)="resetFilters()">
      <div class="gt__filters">
        <!-- The same people / tags / departments / projects as the board and
             the list, remembered across visits and views (work-filters.ts). -->
        <op-work-filter-fields class="gt__wf" [filters]="wf" [tasks]="tasks.tasks()" [showZone]="session.scope().length > 0" />
        <label class="gt__filter gt__filter--toggle" [dsFieldHelp]="'fieldHelp.gantt.hideDone' | translate">
          <input type="checkbox" [ngModel]="hideDone()" (ngModelChange)="hideDone.set($event)" />
          <span class="ds-caption">{{ 'gantt.hideDone' | translate }}<ds-help-tip /></span>
        </label>
        <label class="gt__filter gt__filter--toggle" [dsFieldHelp]="'fieldHelp.gantt.projectsOnly' | translate">
          <input type="checkbox" [ngModel]="projectsOnly()" (ngModelChange)="projectsOnly.set($event)" />
          <span class="ds-caption">{{ 'gantt.projectsOnly' | translate }}<ds-help-tip /></span>
        </label>
        <span class="ds-caption gt__filter-count">
          {{ 'gantt.tasksLabel' | translate }}: <span class="ds-tabular">{{ visibleRows().length }}</span>
        </span>
      </div>
      </ds-filter-sheet>

      @if (shown(); as s) {
        <p class="ds-hint gt__shown">{{ 'work.shown' | translate: s }}</p>
      }

      @if (tasks.loading() && tasks.tasks().length === 0) {
        <p class="ds-body-sm gt__loading">{{ 'common.loading' | translate }}</p>
      } @else if (tasks.loadFailed() && tasks.tasks().length === 0) {
        <!-- An empty timeline and an unanswered request look the same;
             say which one this is. -->
        <ds-card padding="lg">
          <div class="gt__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'errors.unreachable' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      } @else {
      <!-- Desktop timeline -->
      <ds-card padding="none" class="gt__desktop">
        @if (visibleRows().length === 0) {
          <div class="gt__empty">
            <ds-icon name="timeline" [size]="32" />
            <span>{{ 'gantt.empty' | translate }}</span>
          </div>
        } @else {
          <div class="gt__scroll">
            <div class="gt__grid"
                 [style.width.px]="totalWidth() + 240"
                 [style.minHeight.px]="axisHeight + visibleRows().length * rowHeight + 16">
              <!-- Header rows: months + days -->
              <header class="gt__axis">
                <div class="gt__axis-titleblank"></div>
                <div class="gt__axis-track">
                  <div class="gt__months" [style.width.px]="totalWidth()">
                    @for (m of months(); track m.label) {
                      <div class="gt__month"
                           [style.left.px]="m.offset"
                           [style.width.px]="m.width">
                        {{ m.label }}
                      </div>
                    }
                  </div>
                  <div class="gt__days" [style.width.px]="totalWidth()">
                    @for (d of days(); track d.iso) {
                      <div class="gt__day"
                           [class.gt__day--today]="d.isToday"
                           [class.gt__day--weekend]="d.isWeekend"
                           [style.left.px]="d.offset"
                           [style.width.px]="dayWidth">
                        <span class="ds-tabular">{{ d.day }}</span>
                      </div>
                    }
                  </div>
                </div>
              </header>

              <!-- Rows -->
              @for (row of visibleRows(); track row.task.id; let i = $index) {
                <div class="gt__row" [style.top.px]="axisHeight + i * rowHeight">
                  <button type="button" class="gt__row-title"
                          (click)="openTask(row.task)"
                          [title]="row.task.title + (rowResponsible(row.task) ? ' · ' + rowResponsible(row.task) : '')">
                    <ds-chip variant="status" [token]="row.task.status" size="sm">
                      {{ ('task.status.' + row.task.status) | translate }}
                    </ds-chip>
                    <span class="gt__row-text">
                      <span class="gt__row-name">{{ row.task.title }}</span>
                      <span class="gt__row-sub ds-caption">
                        @if (rowProject(row.task); as pn) {
                          <span class="gt__row-proj">{{ pn }}</span>
                        }
                        @if (rowResponsible(row.task); as r) {
                          <span class="gt__row-resp">{{ r }}</span>
                        }
                      </span>
                    </span>
                  </button>
                  <div class="gt__row-track">
                    <!-- Today line — drawn per row so it doesn't get
                         clipped by a row that overflows. -->
                    @if (todayOffset() != null) {
                      <div class="gt__today-line"
                           [style.left.px]="todayOffset()"></div>
                    }
                    <!-- Weekend bands -->
                    @for (d of days(); track d.iso) {
                      @if (d.isWeekend) {
                        <div class="gt__weekend"
                             [style.left.px]="d.offset"
                             [style.width.px]="dayWidth"></div>
                      }
                    }
                    <button type="button"
                            class="gt__bar"
                            [class]="'gt__bar--' + row.task.status"
                            [class.gt__bar--point]="row.kind === 'point'"
                            [class.gt__bar--overdue]="isOverdue(row.task)"
                            [style.left.px]="row.left"
                            [style.width.px]="row.width"
                            (click)="openTask(row.task)"
                            [title]="barTooltip(row.task)">
                      <span class="gt__bar-label">{{ row.task.title }}</span>
                    </button>
                  </div>
                </div>
              }

              <!-- Dependency overlay — SVG sits above the rows. Each
                   dep that has both endpoints in visibleRows draws a
                   right-angle line from depEnd → taskStart. -->
              <svg class="gt__deps"
                   [attr.width]="totalWidth()"
                   [attr.height]="visibleRows().length * rowHeight"
                   [style.left.px]="240"
                   [style.top.px]="axisHeight">
                @for (line of depLines(); track line.id) {
                  <path [attr.d]="line.path"
                        class="gt__dep-line"
                        [class.gt__dep-line--blocking]="line.blocking"
                        fill="none"
                        stroke-width="1.5" />
                }
              </svg>
            </div>
          </div>
        }
      </ds-card>

      <!-- Mobile fallback — a vertical "this fortnight" list -->
      <div class="gt__mobile">
        @if (visibleRows().length === 0) {
          <ds-card padding="lg">
            <div class="gt__empty">
              <ds-icon name="timeline" [size]="32" />
              <span>{{ 'gantt.empty' | translate }}</span>
            </div>
          </ds-card>
        } @else {
          @for (row of visibleRows(); track row.task.id) {
            <ds-card padding="md" class="gt__m-card"
                     role="button" tabindex="0"
                     (click)="openTask(row.task)"
                     (keydown.enter)="openTask(row.task)"
                     (keydown.space)="$event.preventDefault(); openTask(row.task)">
              <div class="gt__m-head">
                <span class="gt__m-title">{{ row.task.title }}</span>
                <ds-chip variant="status" [token]="row.task.status" size="sm">
                  {{ ('task.status.' + row.task.status) | translate }}
                </ds-chip>
              </div>
              <div class="gt__m-meta ds-caption ds-tabular">
                <ds-icon name="event" [size]="12" />
                {{ barTooltip(row.task) }}
              </div>
            </ds-card>
          }
        }
      </div>
      }

      @if (openTaskId(); as tid) {
        <op-task-panel [taskId]="tid"
                       [embedded]="true"
                       (close)="panel.close()"
                       (switchTo)="panel.open($event)" />
      }
    </div>
  `,
  styles: [`
    .gt { padding: 1.25rem; display: flex; flex-direction: column; gap: 0.875rem; min-height: 100%; }
    @media (min-width: 768px) { .gt { padding: 1rem 2rem 2rem; gap: 0.75rem; } }

    .gt__head { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 0.875rem; }
    .gt__head-actions { display: inline-flex; align-items: center; gap: 0.375rem; }
    .gt__range { display: none; }
    .gt__scope { flex: 0 0 auto; margin-right: auto; }
    .gt__filters {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.875rem;
    }
    /* The shared fields take the whole first row; the timeline's own toggles
       and the count follow on one line under them. */
    .gt__wf { flex: 1 1 100%; }
    .gt__filter { display: inline-flex; align-items: center; gap: 0.375rem; }
    .gt__filter--toggle { gap: 0.25rem; }
    .gt__select {
      padding: 0.25rem 0.5rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      color: var(--text-primary); font: inherit; font-size: 0.8125rem;
    }
    .gt__filter-count { margin-left: auto; color: var(--text-muted); }
    /* Phone: week navigation and the filters toggle are the one toolbar row;
       the filter bar lives in the sheet, stacked one control per line. */
    @media (max-width: 767.98px) {
      .gt { padding-top: 0.75rem; gap: 0.75rem; }
      /* Scope, window and filters don't fit 360px side by side. The window
         steps down to a row of its own above the list, its dates in the
         middle: they say which weeks the list covers, and a tap returns
         to today, like the calendar's month. */
      .gt__head { justify-content: space-between; gap: 0.75rem 0.5rem; }
      .gt__head-actions { order: 1; flex: 1 1 100%; }
      .gt__today { flex: 1 1 auto; display: block; }
      .gt__today-word { display: none; }
      .gt__range { display: inline; }
      .gt__filters { flex-direction: column; align-items: stretch; gap: 1rem; }
      .gt__filter { justify-content: space-between; }
      .gt__filter--toggle { justify-content: flex-start; gap: 0.5rem; min-height: 32px; }
      .gt__select { height: 40px; }
      .gt__filter-count { display: none; }
    }

    /* ── Desktop chart ─────────────────────────────────────────── */
    .gt__desktop { display: none; }
    .gt__mobile  { display: flex; flex-direction: column; gap: 0.5rem; }
    @media (min-width: 768px) {
      .gt__desktop { display: flex; flex-direction: column; flex: 1; min-height: 0; }
      .gt__mobile  { display: none; }
    }

    .gt__scroll {
      overflow: auto;
      position: relative;
      flex: 1;
      min-height: 0;
    }
    .gt__grid {
      position: relative;
      min-height: 100%;
    }

    .gt__axis {
      display: grid;
      grid-template-columns: 240px 1fr;
      position: sticky; top: 0; z-index: 5;
      background: var(--surface-sunken);
      border-bottom: 1px solid var(--border-default);
    }
    /* The title column stays pinned while the timeline scrolls sideways —
       otherwise a bar three weeks out has no name next to it. Opaque
       backgrounds so bars slide underneath; the local z-index clears the
       bars (1), today line (2) and dependency overlay (3). */
    .gt__axis-titleblank {
      position: sticky; left: 0; z-index: 1;
      background: var(--surface-sunken);
      border-right: 1px solid var(--border-subtle);
    }
    .gt__axis-track { position: relative; height: 44px; }
    .gt__months { position: relative; height: 22px; }
    .gt__month {
      position: absolute; top: 0; height: 22px;
      padding: 0.1875rem 0.5rem;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.75rem;
      color: var(--text-secondary);
      letter-spacing: 0.04em; text-transform: capitalize;
      white-space: nowrap; overflow: hidden;
    }
    .gt__days { position: relative; height: 22px; }
    .gt__day {
      position: absolute; top: 0; height: 22px;
      display: flex; align-items: center; justify-content: center;
      border-right: 1px solid var(--border-subtle);
      font-size: 0.6875rem; color: var(--text-muted);
    }
    .gt__day--today { background: var(--accent-soft); color: var(--accent); font-weight: 700; }
    .gt__day--weekend { background: var(--surface-canvas); }

    .gt__row {
      position: absolute; left: 0; right: 0; height: 36px;
      display: grid; grid-template-columns: 240px 1fr;
      border-bottom: 1px solid var(--border-subtle);
    }
    .gt__row-title {
      position: sticky; left: 0; z-index: 4;
      display: flex; align-items: center; gap: 0.375rem;
      padding: 0 0.625rem;
      background: var(--surface-raised); border: none;
      border-right: 1px solid var(--border-subtle);
      text-align: left; cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease);
      overflow: hidden;
    }
    .gt__row-title:hover { background: var(--surface-sunken); }
    .gt__row-title:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .gt__row-text {
      display: flex; flex-direction: column; gap: 0.0625rem;
      min-width: 0; flex: 1;
    }
    .gt__row-name {
      font-size: 0.8125rem; color: var(--text-primary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .gt__row-sub {
      display: flex; gap: 0.375rem; align-items: center;
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .gt__row-proj {
      font-size: 0.6875rem; color: var(--accent);
      overflow: hidden; text-overflow: ellipsis;
    }
    .gt__row-resp {
      font-size: 0.6875rem; color: var(--text-muted);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .gt__row-track {
      position: relative; height: 36px;
      background: var(--surface-canvas);
    }
    .gt__weekend {
      position: absolute; top: 0; bottom: 0;
      background: var(--surface-sunken);
      pointer-events: none;
    }
    .gt__today-line {
      position: absolute; top: 0; bottom: 0;
      width: 2px; background: var(--accent);
      pointer-events: none;
      z-index: 2;
    }

    .gt__bar {
      position: absolute; top: 6px; height: 24px;
      padding: 0 0.4375rem;
      background: var(--accent);
      border: 1px solid transparent;
      border-radius: var(--radius-sm);
      color: var(--surface-canvas);
      font: inherit; font-size: 0.75rem; font-weight: 500;
      cursor: pointer; text-align: left;
      overflow: hidden; white-space: nowrap; text-overflow: ellipsis;
      transition: filter var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
      z-index: 1;
    }
    .gt__bar:hover { filter: brightness(1.08); box-shadow: var(--shadow-1); }
    .gt__bar--draft          { background: var(--status-draft-bg); color: var(--status-draft-fg); border-color: var(--status-draft-fg); }
    .gt__bar--awaiting_acceptance { background: var(--status-awaiting-acceptance-bg); color: var(--status-awaiting-acceptance-fg); border-color: var(--status-awaiting-acceptance-fg); }
    .gt__bar--awaiting_start { background: var(--status-awaiting-start-bg); color: var(--status-awaiting-start-fg); border-color: var(--status-awaiting-start-fg); }
    .gt__bar--in_progress    { background: var(--accent); color: var(--surface-canvas); }
    .gt__bar--blocked        { background: var(--status-blocked-bg); color: var(--status-blocked-fg); border-color: var(--status-blocked-fg); }
    .gt__bar--awaiting_review { background: var(--status-awaiting-review-bg); color: var(--status-awaiting-review-fg); border-color: var(--status-awaiting-review-fg); }
    .gt__bar--closed         { background: var(--status-closed-bg); color: var(--status-closed-fg); border-color: var(--status-closed-fg); opacity: 0.85; }
    .gt__bar--archived       { background: var(--surface-sunken); color: var(--text-muted); border-color: var(--border-default); opacity: 0.7; }
    .gt__bar--overdue:not(.gt__bar--closed):not(.gt__bar--archived) {
      box-shadow: 0 0 0 1px var(--status-blocked-fg);
    }
    .gt__bar--point { min-width: 6px; padding: 0; }
    .gt__bar--point .gt__bar-label { display: none; }
    .gt__bar-label {
      display: inline-block; max-width: 100%;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }

    .gt__deps {
      position: absolute; pointer-events: none;
      z-index: 3;
    }
    .gt__dep-line { stroke: var(--text-muted); opacity: 0.55; }
    .gt__dep-line--blocking { stroke: var(--status-blocked-fg); opacity: 0.75; }

    .gt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2.5rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }

    /* ── Mobile cards ─────────────────────────────────────────── */
    .gt__m-card { cursor: pointer; display: block; border-radius: var(--radius-md); }
    .gt__m-card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .gt__loading { color: var(--text-muted); }
    .gt__shown { margin: 0; color: var(--text-muted); }
    .gt__m-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.5rem; margin-bottom: 0.375rem;
    }
    .gt__m-title {
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.9375rem; color: var(--text-primary);
      min-width: 0; overflow-wrap: anywhere;
    }
    .gt__m-meta {
      display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--text-muted);
    }
  `]
})
export class GanttComponent implements OnInit {
  protected readonly tasks = inject(TasksStore);
  protected readonly projects = inject(ProjectsStore);
  protected readonly session = inject(SessionStore);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  private readonly users = inject(UsersStore);
  private readonly i18n = inject(TranslationService);

  protected readonly dayWidth = DAY_WIDTH;
  protected readonly rowHeight = ROW_HEIGHT;
  /** Combined month-row (22px) + day-row (22px) = 44px header. */
  protected readonly axisHeight = 44;

  /** Window anchor — we render DAYS_BEFORE before and DAYS_AFTER after
   *  this date. Shifted by week via the < / > buttons. Stored as an ISO
   *  day to keep arithmetic time-zone-clean. */
  protected readonly anchor = signal<Date>(this.startOfDay(new Date()));

  /** The lens shared by every Work view (work-scope.ts); on the toolbar,
   *  not in the sheet, so it doesn't count as a narrowing there. */
  private readonly workTeam = inject(WorkTeamStore);
  private readonly workScope = bindWorkScope();
  protected readonly setScope = this.workScope.set;
  protected readonly scope = computed(() => effectiveWorkScope(this.workScope.scope(), this.workTeam.has()));
  protected readonly scopeOptions = computed(() => {
    this.i18n.lang();
    return workScopeOptions(this.translate, this.workTeam.has());
  });
  /** People / tags / departments / projects — the Work filters shared with
   *  the board and the list, so a pick survives a switch between views. */
  protected readonly wf = rememberWorkFilters(new WorkFilters());
  protected readonly hideDone = signal(true);
  /** When on, the chart shows only tasks linked to a project — the
   *  COO's "Gantt by projects and project tasks only" view. */
  protected readonly projectsOnly = signal(false);

  /** Every control in the filter sheet that is off its default. */
  protected readonly activeFilterCount = computed(() =>
    this.wf.count()
    + (this.hideDone() ? 0 : 1)
    + (this.projectsOnly() ? 1 : 0)
  );

  protected resetFilters(): void {
    this.wf.reset();
    this.hideDone.set(true);
    this.projectsOnly.set(false);
  }


  protected readonly panel = taskPanelUrlState();
  protected readonly openTaskId = this.panel.openTaskId;

  /** Window [start, end] derived from `anchor`. End is inclusive. */
  private readonly window = computed<{ start: Date; end: Date }>(() => {
    const a = this.anchor();
    const start = new Date(a);
    start.setDate(start.getDate() - DAYS_BEFORE);
    const end = new Date(a);
    end.setDate(end.getDate() + DAYS_AFTER);
    return { start, end };
  });

  /** Total number of day columns in the visible window (inclusive on
   *  both ends). With -7 / +49 days that's 57 columns. */
  protected readonly totalDays = computed<number>(() => {
    const { start, end } = this.window();
    return Math.round((end.getTime() - start.getTime()) / MS_PER_DAY) + 1;
  });

  protected readonly totalWidth = computed<number>(() => this.totalDays() * DAY_WIDTH);

  /** Pixel offset of today's column relative to the timeline area,
   *  or null when today is outside the window (shouldn't normally
   *  happen — the anchor defaults to today — but the user can shift). */
  protected readonly todayOffset = computed<number | null>(() => {
    const { start, end } = this.window();
    const today = this.startOfDay(new Date());
    if (today < start || today > end) return null;
    const days = Math.round((today.getTime() - start.getTime()) / MS_PER_DAY);
    return days * DAY_WIDTH;
  });

  /** Per-day strip used by the axis + the weekend bands. */
  protected readonly days = computed<{
    iso: string; day: number; isToday: boolean; isWeekend: boolean; offset: number;
  }[]>(() => {
    const { start } = this.window();
    const todayISO = this.toISO(this.startOfDay(new Date()));
    const out: { iso: string; day: number; isToday: boolean; isWeekend: boolean; offset: number }[] = [];
    const total = this.totalDays();
    for (let i = 0; i < total; i++) {
      const d = new Date(start);
      d.setDate(start.getDate() + i);
      const dow = d.getDay();
      out.push({
        iso: this.toISO(d),
        day: d.getDate(),
        isToday: this.toISO(d) === todayISO,
        isWeekend: dow === 0 || dow === 6,
        offset: i * DAY_WIDTH,
      });
    }
    return out;
  });

  /** Month bands across the axis — one entry per unique year-month
   *  combination, sized by how many days of that month are visible. */
  protected readonly months = computed<{ label: string; offset: number; width: number }[]>(() => {
    const lang = this.translate.currentLang || 'uk';
    const fmt = new Intl.DateTimeFormat(lang, { month: 'long', year: 'numeric' });
    const out: { label: string; offset: number; width: number }[] = [];
    let cur: { key: string; label: string; offset: number; width: number } | null = null;
    for (const d of this.days()) {
      const date = new Date(d.iso + 'T12:00:00');
      const key = date.getFullYear() + '-' + date.getMonth();
      if (!cur || cur.key !== key) {
        if (cur) out.push(cur);
        cur = { key, label: fmt.format(date), offset: d.offset, width: DAY_WIDTH };
      } else {
        cur.width += DAY_WIDTH;
      }
    }
    if (cur) out.push(cur);
    return out;
  });

  /** The visible days and the sheet's toggles as GET /tasks params. The
   *  search box isn't on this view, so the search isn't sent. */
  private readonly serverExtra = computed(() => {
    const { start, end } = this.window();
    return timelineParams(start, end, this.hideDone(), this.projectsOnly());
  });

  /** Scope and the shared axes, as one test for a task. */
  private readonly match = computed<(t: TaskSummary) => boolean>(() => {
    const sc = this.scope();
    const picked = this.wf.matcher(new Set(this.session.scope()));
    const me = this.session.user()?.email?.toLowerCase() ?? '';
    const team = this.workTeam.team();
    return (t) => taskInWorkScope(t, sc, me, team) && picked(t);
  });

  /** True while the bars come from the server's answer (TasksStore.query). */
  private readonly served = reachFilteredTasks(this.wf, {
    scope: this.scope, match: this.match, extra: this.serverExtra, search: false,
  });

  protected readonly shown = computed(() => shownOfTotal(this.tasks));

  /** Tasks visible at the bar level: filtered by scope + project +
   *  hideDone, then intersected with the date window. Each row
   *  carries pre-computed pixel positions. */
  protected readonly visibleRows = computed<BarRow[]>(() => {
    const { start, end } = this.window();
    const hd = this.hideDone();
    const po = this.projectsOnly();
    const served = this.served();
    const match = this.match();
    const out: BarRow[] = [];
    for (const t of this.tasks.filtered() ?? this.tasks.tasks()) {
      // A bar needs at least a deadline; tasks without one don't fit
      // on a time axis.
      if (!t.deadline) continue;
      if (hd && (t.status === 'closed' || t.status === 'archived')) continue;
      if (po && !t.linkedProjectId) continue;
      if (!served && !match(t)) continue;

      const dlEnd = this.startOfDay(new Date(t.deadline));
      const dlStart = t.startDate ? this.startOfDay(new Date(t.startDate)) : dlEnd;
      // Overlap check against the window.
      if (dlEnd < start || dlStart > end) continue;

      const clampedStart = dlStart < start ? start : dlStart;
      const clampedEnd = dlEnd > end ? end : dlEnd;
      const leftDays = Math.round((clampedStart.getTime() - start.getTime()) / MS_PER_DAY);
      const widthDays = Math.round((clampedEnd.getTime() - clampedStart.getTime()) / MS_PER_DAY) + 1;
      out.push({
        task: t,
        left: leftDays * DAY_WIDTH,
        width: Math.max(widthDays * DAY_WIDTH - 2, 4),
        kind: t.startDate ? 'range' : 'point',
      });
    }
    // Order: earlier deadlines first, then alphabetical. Predictable
    // top-to-bottom scan.
    out.sort((a, b) => {
      const da = (a.task.deadline ?? '');
      const db = (b.task.deadline ?? '');
      if (da !== db) return da.localeCompare(db);
      return (a.task.title || '').localeCompare(b.task.title || '');
    });
    return out;
  });

  /** SVG path commands for every visible dep relationship. Each line
   *  is a right-angle from the dep's bar-end to the dependent's bar-
   *  start. Lines whose endpoint isn't currently visible (filtered or
   *  outside window) are skipped — half-lines are misleading. */
  protected readonly depLines = computed<{ id: string; path: string; blocking: boolean }[]>(() => {
    const rows = this.visibleRows();
    const byId = new Map<string, { row: BarRow; index: number }>();
    rows.forEach((row, idx) => byId.set(row.task.id, { row, index: idx }));
    const out: { id: string; path: string; blocking: boolean }[] = [];
    for (let i = 0; i < rows.length; i++) {
      const child = rows[i];
      for (const depId of child.task.dependsOn ?? []) {
        const parent = byId.get(depId);
        if (!parent) continue; // dep not in visible set
        // Bar geometry: top:6px, height:24px → vertical centre is 18.
        const yChild = i * ROW_HEIGHT + 18;
        const yParent = parent.index * ROW_HEIGHT + 18;
        const xFrom = parent.row.left + parent.row.width;
        const xTo = child.left;
        // Right-angle path: out a few px, drop vertically to target
        // row, then in to the target bar's start. Small notch (+8 / -8)
        // keeps the line visually distinct from the bars.
        const midX = xTo - 6;
        const path = `M ${xFrom} ${yParent} L ${xFrom + 6} ${yParent} L ${midX} ${yParent} L ${midX} ${yChild} L ${xTo} ${yChild}`;
        const blocking = parent.row.task.status !== 'closed' && parent.row.task.status !== 'archived';
        out.push({ id: child.task.id + '/' + depId, path, blocking });
      }
    }
    return out;
  });

  protected reload(): void {
    this.tasks.load().subscribe({ error: () => {/* failed state renders */} });
  }

  ngOnInit(): void {
    if (this.tasks.tasks().length === 0) this.reload();
    if (this.projects.projects().length === 0) {
      this.projects.load().subscribe({ error: () => {/* picker hides */} });
    }
    if (this.users.myTeam().length === 0) {
      this.users.loadMyTeam().subscribe({ error: () => {/* no team lens */} });
    }
    // The shared filters: a link's ?project= / ?responsible= etc. win,
    // otherwise the remembered picks come back. ?scope= is bindWorkScope's.
    this.wf.applyParams(this.route.snapshot.queryParamMap);
  }

  protected readonly rangeLabel = computed<string>(() => {
    const { start, end } = this.window();
    const lang = this.translate.currentLang || 'uk';
    const fmt = (d: Date): string => d.toLocaleDateString(lang, { day: 'numeric', month: 'short' });
    return fmt(start) + ' – ' + fmt(end);
  });

  protected shiftWindow(days: number): void {
    const a = new Date(this.anchor());
    a.setDate(a.getDate() + days);
    this.anchor.set(a);
  }

  protected goToday(): void {
    this.anchor.set(this.startOfDay(new Date()));
  }

  protected openTask(t: TaskSummary): void {
    this.panel.open(t.id);
  }

  /** Project name for a task's Gantt row, or '' when unlinked /
   *  not loaded. */
  protected rowProject(t: TaskSummary): string {
    if (!t.linkedProjectId) return '';
    return this.projects.byId(t.linkedProjectId)?.name ?? '';
  }

  /** Compact display of a task's responsibles for the Gantt row. One
   *  name when there's one, "N1, N2" for two, "N1 +(k-1)" for many.
   *  Returns empty string when there are no responsibles so the
   *  template can skip rendering. */
  protected rowResponsible(t: TaskSummary): string {
    const rs = t.responsible ?? [];
    if (rs.length === 0) return '';
    const labels = rs.map((p) => p.name || p.email).filter(Boolean);
    if (labels.length === 0) return '';
    if (labels.length === 1) return labels[0];
    if (labels.length === 2) return `${labels[0]}, ${labels[1]}`;
    return `${labels[0]} +${labels.length - 1}`;
  }

  protected isOverdue(t: TaskSummary): boolean {
    return overdueForDoer(t);
  }

  protected barTooltip(t: TaskSummary): string {
    const lang = this.translate.currentLang || 'uk';
    const fmt = (s?: string): string => {
      if (!s) return '';
      return new Date(s).toLocaleDateString(lang, { day: 'numeric', month: 'short' });
    };
    if (t.startDate && t.deadline) return fmt(t.startDate) + ' – ' + fmt(t.deadline);
    return fmt(t.deadline);
  }

  private startOfDay(d: Date): Date {
    return new Date(d.getFullYear(), d.getMonth(), d.getDate());
  }

  private toISO(d: Date): string {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }
}
