import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { DeadlinePickComponent } from '../work/deadline-pick.component';
import { PartOfComponent } from '../work/part-of.component';
import { NgTemplateOutlet } from '@angular/common';
import { TaskInlinePickComponent } from '../work/task-inline-pick.component';
import { TaskCommentBoxComponent } from '../work/task-comment-box.component';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore } from '../../state/tasks.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { UsersStore } from '../../state/users.store';
import { SessionStore } from '../../state/session.store';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { Priority, TaskSummary, TaskStatus } from '../../shared/models';
import { taskColor } from '../../shared/task-color';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { WorkTeamStore, bindWorkScope, effectiveWorkScope, taskInWorkScope, workScopeOptions } from '../work/work-scope';
import { WorkFilters, rememberWorkFilters, reachFilteredTasks, shownOfTotal, taskMatchesSearch } from '../work/work-filters';
import { WorkFilterFieldsComponent } from '../work/work-filter-fields.component';

import { markClass } from '../../../ui/colors';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SegComponent } from '../../../ui/primitives/seg.component';
import { FieldHelpDirective } from '../../../ui/primitives/field-help.directive';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { overdueForDoer } from '../../shared/task-overdue';

/** One column the table can show. The set is fixed at build time —
 *  if you want a new column, add an entry here, a header label
 *  i18n key, and a cell renderer in the template. */
type ColumnKey =
  | 'title' | 'project' | 'status' | 'priority' | 'responsible'
  | 'deadline' | 'startDate' | 'processMacro' | 'subprocess'
  | 'tags' | 'updatedAt' | 'comments';

/** Group-by axis. 'none' means "flat list". The rest map to a
 *  derived key on the task; group order follows the natural ordering
 *  of that field (priority order for priority, etc.). */
type GroupKey = 'none' | 'status' | 'priority' | 'processMacro' | 'subprocess' | 'department' | 'responsible';
const GROUP_KEYS: GroupKey[] = ['none', 'status', 'priority', 'processMacro', 'subprocess', 'department', 'responsible'];

interface TablePrefs {
  visible: ColumnKey[];
  sortCol: ColumnKey | null;
  sortDir: 'asc' | 'desc';
  groupBy: GroupKey;
  /** Columns that existed when the prefs were saved. A default column
   *  missing from it is new, and gets switched on for people whose saved
   *  set predates it. */
  known?: ColumnKey[];
}

const DEFAULT_PREFS: TablePrefs = {
  visible: ['title', 'project', 'status', 'priority', 'responsible', 'deadline', 'comments'],
  sortCol: null,
  sortDir: 'asc',
  groupBy: 'none',
};

const ALL_COLUMNS: ColumnKey[] = [
  'title', 'project', 'status', 'priority', 'responsible',
  'deadline', 'startDate', 'processMacro', 'subprocess',
  'tags', 'updatedAt', 'comments',
];

/** The column set before `known` was recorded — prefs saved without it. */
const LEGACY_COLUMNS: ColumnKey[] = ALL_COLUMNS.filter((c) => c !== 'project');

const PREFS_KEY = 'tasksTable.prefs';

/** Status sort order (kanban left-to-right). Tasks with statuses
 *  not in this list sort to the end. */
const STATUS_ORDER: TaskStatus[] = [
  'draft', 'awaiting_acceptance', 'awaiting_start', 'in_progress', 'blocked', 'awaiting_review', 'closed', 'archived',
];

const PRIORITY_ORDER: Priority[] = ['critical', 'high', 'medium', 'low'];

/**
 * Tasks table view — the read-only alternative to the kanban board.
 *
 * Same data, different shape: every visible task is a row; columns
 * are toggleable; click a header to sort; pick a group-by axis to
 * fold rows under section headers. Row click opens the same task
 * panel the kanban uses.
 *
 * Filters mirror the kanban toolbar (scope + search + tag + role + dept);
 * the scope lens is the one shared by every Work view (work-scope.ts).
 *
 * Mobile (<768px): table collapses to a card list (CLAUDE.md R2 —
 * never horizontal-scroll a wide table on a phone).
 */
@Component({
  selector: 'op-tasks-table',
  standalone: true,
  imports: [PartOfComponent, 
    DeadlinePickComponent, FormsModule, LiveDatePipe, NgTemplateOutlet, TranslateModule,
    TaskPanelComponent, TaskInlinePickComponent, TaskCommentBoxComponent,
    CardComponent, ChipComponent, IconComponent, ButtonComponent, SegComponent,
    FieldHelpDirective, HelpTipComponent, FilterSheetComponent, FilterToggleComponent,
    SelectComponent, WorkFilterFieldsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ng-template #commentBtn let-t>
      <button type="button" class="tt__cbtn" [class.tt__cbtn--on]="commentFor() === t.id"
              (click)="$event.stopPropagation(); toggleComment(t.id)"
              (keydown.enter)="$event.stopPropagation()" (keydown.space)="$event.stopPropagation()"
              [attr.aria-expanded]="commentFor() === t.id"
              [attr.aria-label]="'taskInline.comment.open' | translate"
              [title]="'taskInline.comment.open' | translate">
        <ds-icon name="add_comment" [size]="18" />
        @if (t.commentCount) { <span class="ds-tabular">{{ t.commentCount }}</span> }
      </button>
    </ng-template>
    <div class="tt">
      <!-- Toolbar only: the page header belongs to the Work screen. -->
      <div class="tt__head">
        <div class="tt__head-actions">
          <ds-seg class="tt__scope"
                  [inline]="true"
                  iconOnly="mobile"
                  [options]="scopeOptions()"
                  [value]="scope()"
                  [ariaLabel]="'kanban.scope.label' | translate"
                  [style.--seg-accent]="'var(--accent-soft-fg)'"
                  [style.--seg-accent-soft]="'var(--domain-work-soft)'"
                  (change)="setScope($event)" />
          <div class="tt__search">
            <ds-icon name="search" [size]="16" />
            <input type="search" [ngModel]="wf.query()"
                   (ngModelChange)="wf.query.set($event)"
                   [placeholder]="'kanban.search' | translate"
                   [attr.aria-label]="'kanban.search' | translate"
                   class="tt__search-input" />
          </div>
          <ds-filter-toggle [sheet]="filters" />
        </div>
      </div>

      <ds-filter-sheet #filters="dsFilterSheet"
                       [heading]="'ds.filterSheet.heading' | translate"
                       [count]="activeFilterCount()"
                       (reset)="resetFilters()">
        <!-- Table-specific controls: Group by, Columns -->
        <div class="tt__controls">
          <div class="tt__control" [dsFieldHelp]="'fieldHelp.tasksTable.groupBy' | translate">
            <span class="ds-caption">{{ 'tasksTable.groupBy' | translate }}<ds-help-tip /></span>
            <ds-select class="tt__group"
                       [options]="groupOptions()"
                       [ariaLabel]="'tasksTable.groupBy' | translate"
                       [ngModel]="groupBy()"
                       (ngModelChange)="setGroupBy($event || 'none')" />
          </div>

          <div class="tt__columns">
            <button type="button" class="tt__cols-btn"
                    (click)="$event.stopPropagation(); toggleColsMenu()">
              <ds-icon name="view_column" [size]="16" />
              {{ 'tasksTable.columns' | translate }}
              <span class="ds-caption tt__cols-count">{{ visibleCount() }}/{{ ALL_COLS.length }}</span>
            </button>
            @if (colsMenuOpen()) {
              <div class="tt__cols-menu" (click)="$event.stopPropagation()">
                @for (c of ALL_COLS; track c) {
                  <label class="tt__cols-row">
                    <input type="checkbox"
                           [checked]="visible().has(c)"
                           (change)="toggleColumn(c)" />
                    <span>{{ ('tasksTable.col.' + c) | translate }}</span>
                  </label>
                }
              </div>
            }
          </div>

          <div class="tt__total ds-caption">
            {{ 'tasksTable.totalLabel' | translate }}:
            <span class="ds-tabular">{{ totalCount() }}</span>
          </div>
        </div>

        <op-work-filter-fields [filters]="wf" [tasks]="tasks.tasks()" [showZone]="session.scope().length > 0" />
      </ds-filter-sheet>

      @if (shown(); as s) {
        <p class="ds-hint tt__shown">{{ 'work.shown' | translate: s }}</p>
      }

      @if (loading() && tasksEmpty()) {
        <p class="ds-body-sm tt__loading">{{ 'common.loading' | translate }}</p>
      } @else if (loadFailed() && tasksEmpty()) {
        <!-- "No tasks match" would be a lie when we never got an answer. -->
        <ds-card padding="lg">
          <div class="tt__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'errors.unreachable' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      } @else {
      <!-- Desktop table -->
      <ds-card padding="none" class="tt__desktop">
        @if (groups().length === 0) {
          <div class="tt__empty">
            <ds-icon name="table_view" [size]="32" />
            <span>{{ 'tasksTable.empty' | translate }}</span>
          </div>
        } @else {
          <div class="tt__scroll">
          <table class="tt__table">
            <thead>
              <tr>
                @for (c of orderedVisible(); track c) {
                  <th [class.tt__th--sortable]="isSortable(c)"
                      [attr.aria-sort]="sortCol() === c ? (sortDir() === 'asc' ? 'ascending' : 'descending') : null">
                    @if (isSortable(c)) {
                      <!-- A real button so the sort is reachable from the
                           keyboard; the th keeps its columnheader role. -->
                      <button type="button" class="tt__sort-btn" (click)="sortBy(c)">
                        <span>{{ ('tasksTable.col.' + c) | translate }}</span>
                        @if (sortCol() === c) {
                          <ds-icon [name]="sortDir() === 'asc' ? 'arrow_upward' : 'arrow_downward'" [size]="12" />
                        }
                      </button>
                    } @else {
                      <span>{{ ('tasksTable.col.' + c) | translate }}</span>
                    }
                  </th>
                }
              </tr>
            </thead>
            <tbody>
              @for (g of groups(); track g.key) {
                @if (groupBy() !== 'none') {
                  <tr class="tt__group-row">
                    <td [attr.colspan]="orderedVisible().length">
                      <button type="button" class="tt__group-toggle" (click)="toggleGroup(g.key)">
                        <ds-icon [name]="collapsed().has(g.key) ? 'chevron_right' : 'expand_more'" [size]="14" />
                        <span class="tt__group-label">{{ g.label }}</span>
                        <span class="ds-caption ds-tabular">{{ g.tasks.length }}</span>
                      </button>
                    </td>
                  </tr>
                }
                @if (groupBy() === 'none' || !collapsed().has(g.key)) {
                  @for (t of g.tasks; track t.id) {
                    <tr class="tt__row" [class]="markClass(color(t))" tabindex="0"
                        (click)="open(t.id)"
                        (keydown.enter)="open(t.id)"
                        (keydown.space)="$event.preventDefault(); open(t.id)">
                      @for (c of orderedVisible(); track c) {
                        <td [class.tt__td--title]="c === 'title'">
                          @switch (c) {
                            @case ('title') {
                              <div class="tt__cell-title">{{ t.title }}</div>
                              <op-part-of [task]="t" />
                              @if (t.processName) {
                                <div class="tt__cell-meta ds-caption">{{ t.processName }}</div>
                              }
                            }
                            @case ('project') {
                              @if (projectName(t); as pn) {
                                <span class="tt__macro" [class]="markClass(color(t))">
                                  @if (color(t)) { <span class="tt__dot" aria-hidden="true"></span> }
                                  {{ pn }}
                                </span>
                              } @else { <span class="tt__muted">—</span> }
                            }
                            @case ('status') {
                              <op-task-inline-pick [task]="t" field="status" />
                            }
                            @case ('priority') {
                              <op-task-inline-pick [task]="t" field="priority" />
                            }
                            @case ('comments') {
                              <ng-container *ngTemplateOutlet="commentBtn; context: { $implicit: t }" />
                            }
                            @case ('responsible') {
                              @let resp = people(t);
                              @if (resp.length) {
                                <span class="tt__people">
                                  @for (p of resp.slice(0, 3); track p.email) {
                                    <span class="tt__person" [title]="p.email">{{ p.name || p.email }}</span>
                                  }
                                  @if (resp.length > 3) {
                                    <span class="ds-caption">+{{ resp.length - 3 }}</span>
                                  }
                                </span>
                              } @else {
                                <span class="tt__muted">—</span>
                              }
                            }
                            @case ('deadline') {
                              <op-deadline-pick [task]="t" format="d MMM" [showPending]="false" />
                            }
                            @case ('startDate') {
                              @if (t.startDate) {
                                <span class="ds-tabular">{{ t.startDate | date:'d MMM' }}</span>
                              } @else { <span class="tt__muted">—</span> }
                            }
                            @case ('processMacro') {
                              @if (t.processMacro) {
                                <span class="tt__macro">{{ t.processMacro }}</span>
                              } @else { <span class="tt__muted">—</span> }
                            }
                            @case ('subprocess') {
                              @if (t.subprocess) {
                                <span class="tt__macro">{{ t.subprocess }}</span>
                              } @else { <span class="tt__muted">—</span> }
                            }
                            @case ('tags') {
                              @if ((t.tags ?? []).length > 0) {
                                <span class="tt__tags">
                                  @for (tag of t.tags ?? []; track tag) {
                                    <span class="tt__tag">#{{ tag }}</span>
                                  }
                                </span>
                              } @else { <span class="tt__muted">—</span> }
                            }
                            @case ('updatedAt') {
                              <span class="ds-tabular ds-hint">{{ t.updatedAt | date:'d MMM, HH:mm' }}</span>
                            }
                          }
                        </td>
                      }
                    </tr>
                    @if (commentFor() === t.id) {
                      <tr class="tt__crow">
                        <td [attr.colspan]="orderedVisible().length">
                          <op-task-comment-box [task]="t" (done)="commentFor.set(null)" />
                        </td>
                      </tr>
                    }
                  }
                }
              }
            </tbody>
          </table>
          </div>
        }
      </ds-card>

      <!-- Mobile cards -->
      <div class="tt__mobile">
        @if (groups().length === 0) {
          <ds-card padding="lg">
            <div class="tt__empty">
              <ds-icon name="table_view" [size]="32" />
              <span>{{ 'tasksTable.empty' | translate }}</span>
            </div>
          </ds-card>
        } @else {
          @for (g of groups(); track g.key) {
            @if (groupBy() !== 'none') {
              <h2 class="ds-caption tt__m-group">
                <ds-icon name="folder" [size]="14" />
                {{ g.label }}
                <span class="ds-tabular">{{ g.tasks.length }}</span>
              </h2>
            }
            @for (t of g.tasks; track t.id) {
              <ds-card padding="md" class="tt__m-card"
                       [class]="markClass(color(t))"
                       role="button" tabindex="0"
                       (click)="open(t.id)"
                       (keydown.enter)="open(t.id)"
                       (keydown.space)="$event.preventDefault(); open(t.id)">
                <div class="tt__m-head">
                  <div class="tt__m-title">{{ t.title }}</div>
                  <op-part-of [task]="t" />
                </div>
                <div class="tt__m-meta">
                  @if (t.deadline) {
                    <span class="ds-hint ds-tabular"
                          [class.tt__overdue]="isOverdue(t)">
                      <ds-icon name="event" [size]="12" />
                      {{ t.deadline | date:'d MMM' }}
                    </span>
                  }
                  @if (projectName(t); as pn) {
                    <span class="ds-hint tt__m-resp" [class]="markClass(color(t))">
                      @if (color(t)) {
                        <span class="tt__dot" aria-hidden="true"></span>
                      } @else {
                        <ds-icon name="folder" [size]="12" />
                      }
                      {{ pn }}
                    </span>
                  }
                  @let resp = people(t);
                  @if (resp.length) {
                    <span class="ds-hint tt__m-resp">
                      <ds-icon name="person" [size]="12" />
                      {{ resp[0].name || resp[0].email }}
                      @if (resp.length > 1) {
                        <span class="ds-hint">+{{ resp.length - 1 }}</span>
                      }
                    </span>
                  }
                </div>
                <!-- Status, priority and a comment in place; taps here do not
                     open the task (the card behind them does). -->
                <div class="tt__m-acts" (click)="$event.stopPropagation()" (keydown.enter)="$event.stopPropagation()" (keydown.space)="$event.stopPropagation()">
                  <op-task-inline-pick [task]="t" field="status" />
                  <op-task-inline-pick [task]="t" field="priority" />
                  <ng-container *ngTemplateOutlet="commentBtn; context: { $implicit: t }" />
                </div>
                @if (commentFor() === t.id) {
                  <div (click)="$event.stopPropagation()" (keydown)="$event.stopPropagation()">
                    <op-task-comment-box [task]="t" (done)="commentFor.set(null)" />
                  </div>
                }
              </ds-card>
            }
          }
        }
      </div>
      }

      @if (openTaskId()) {
        <op-task-panel [taskId]="openTaskId()!"
                       [embedded]="true"
                       (close)="panel.close()"
                       (switchTo)="panel.open($event)" />
      }
    </div>
  `,
  styles: [`
    .tt { padding: 1.25rem; display: flex; flex-direction: column; gap: 0.875rem; }
    @media (min-width: 768px) { .tt { padding: 1rem 2rem 2rem; gap: 0.75rem; } }

    .tt__head { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 0.875rem; }
    .tt__head-actions { display: flex; flex: 1 1 auto; justify-content: flex-end; align-items: center; gap: 0.625rem; flex-wrap: wrap; }
    .tt__scope { flex: 0 0 auto; margin-right: auto; }
    /* Phone: search and the filters toggle share the row; the column picker
       and the row total belong to the desktop table and stay off the sheet. */
    @media (max-width: 767.98px) {
      .tt { padding-top: 0.75rem; gap: 0.75rem; }
      .tt__head, .tt__head-actions { display: flex; flex-wrap: nowrap; width: 100%; gap: 0.5rem; }
      .tt__search { flex: 1 1 auto; min-width: 0; height: 40px; }
      .tt__search-input { min-width: 0; width: 100%; }
      .tt__columns, .tt__total { display: none; }
    }

    .tt__search {
      display: inline-flex; flex: 1 1 12rem; align-items: center; gap: 0.375rem;
      padding: 0.375rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
    }
    .tt__search-input {
      background: transparent; border: none; outline: none;
      color: var(--text-primary); font: inherit; flex: 1; min-width: 0; width: 100%;
    }
    @media (min-width: 768px) {
      .tt__search { flex: 0 1 auto; height: 32px; padding-block: 0; }
      .tt__search-input { min-width: 180px; font-size: 0.8125rem; }
    }

    /* Group / Columns / Total bar */
    .tt__controls {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.875rem;
      padding-top: 0.25rem;
    }
    .tt__control { display: inline-flex; align-items: center; gap: 0.375rem; }
    .tt__group { width: 14rem; max-width: 100%; }
    .tt__columns { position: relative; }
    .tt__cols-btn {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.3125rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      color: var(--text-primary); font: inherit; font-size: 0.8125rem;
      cursor: pointer;
    }
    .tt__cols-btn:hover { background: var(--surface-sunken); }
    .tt__cols-count { color: var(--text-muted); }
    .tt__cols-menu {
      position: absolute; top: calc(100% + 0.25rem); right: 0; z-index: var(--z-dropdown);
      min-width: 200px;
      max-width: calc(100vw - 2rem);
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-2);
      padding: 0.375rem;
      display: flex; flex-direction: column; gap: 0.125rem;
    }
    /* Below 768 the Columns button sits near the left of a wrapped toolbar;
       right-anchoring the menu would push it off the left edge. */
    @media (max-width: 767.98px) {
      .tt__cols-menu { left: 0; right: auto; }
    }
    .tt__cols-row {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.375rem 0.5rem;
      cursor: pointer; border-radius: var(--radius-sm);
      font-size: 0.8125rem; color: var(--text-primary);
    }
    .tt__cols-row:hover { background: var(--surface-sunken); }
    .tt__total { margin-left: auto; }

    /* Table */
    .tt__desktop { display: none; }
    .tt__mobile  { display: flex; flex-direction: column; gap: 0.5rem; }
    @media (min-width: 768px) {
      .tt__desktop { display: block; }
      .tt__mobile  { display: none; }
    }

    .tt__scroll { overflow-x: auto; }
    .tt__loading { color: var(--text-muted); }
    .tt__shown { margin: 0; color: var(--text-muted); }
    .tt__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .tt__table thead th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.6875rem;
      letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
      white-space: nowrap;
    }
    .tt__th--sortable {
      cursor: pointer;
      user-select: none;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .tt__th--sortable:hover { color: var(--text-primary); }
    .tt__sort-btn {
      display: inline-flex; align-items: center; gap: 0.25rem;
      background: transparent; border: none; padding: 0; cursor: pointer;
      font: inherit; letter-spacing: inherit; text-transform: inherit; color: inherit;
    }
    .tt__sort-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }

    .tt__table tbody td {
      padding: var(--density-row-y) 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: middle;
      color: var(--text-primary);
    }
    /* The card's edge closes the last row; an open comment row below is a
       surface change already. */
    .tt__table tbody tr:last-child > *, .tt__row:has(+ .tt__crow) > td { border-bottom: none; }
    .tt__row {
      cursor: pointer;
      transition: background-color var(--motion-fast) var(--motion-ease);
    }
    .tt__row:hover td { background: var(--surface-sunken); }
    /* The row's colour on its leading edge — the same mark the board card
       wears, so a task that carries one outside any project is marked here
       too, where the project cell has nothing to show. */
    .tt__row > td:first-child { position: relative; }
    .tt__row > td:first-child::before {
      content: ''; position: absolute; inset: 0 auto 0 0;
      width: 3px; background: var(--mark, transparent);
      pointer-events: none;
    }
    .tt__row:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .tt__td--title { min-width: 16rem; }
    .tt__cell-title { font-weight: 500; max-width: 48ch; overflow-wrap: anywhere; }
    .tt__cell-meta { color: var(--text-muted); margin-top: 0.0625rem; }

    .tt__group-row td { padding: 0; background: var(--surface-canvas); }
    .tt__group-toggle {
      display: inline-flex; align-items: center; gap: 0.375rem;
      width: 100%; padding: 0.5rem 0.875rem;
      background: transparent; border: none; cursor: pointer;
      text-align: left; font: inherit;
      color: var(--text-secondary);
    }
    .tt__group-toggle:hover { background: var(--surface-sunken); }
    .tt__group-label {
      font-family: var(--font-compact-narrow);
      font-weight: 600; color: var(--text-primary);
    }

    .tt__people {
      display: inline-flex; flex-wrap: wrap; gap: 0.25rem; align-items: center;
    }
    .tt__person {
      padding: 0.0625rem 0.4375rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-pill);
      font-size: 0.75rem; color: var(--text-secondary);
      white-space: nowrap;
    }
    .tt__macro {
      color: var(--text-secondary); font-size: 0.8125rem;
      display: inline-flex; align-items: center; gap: 0.375rem;
    }
    /* The project's colour: a dot beside its name in the row, a stripe down
       the left edge of the mobile card — the same mark the board shows. */
    .tt__dot {
      width: 8px; height: 8px; flex-shrink: 0;
      border-radius: var(--radius-pill); background: var(--mark);
    }
    .tt__tags { display: inline-flex; flex-wrap: wrap; gap: 0.25rem; }
    .tt__tag {
      padding: 0.0625rem 0.4375rem;
      background: var(--accent-soft); color: var(--accent);
      border-radius: var(--radius-pill);
      font-size: 0.6875rem;
    }
    .tt__muted { color: var(--text-muted); }
    .tt__overdue { color: var(--status-blocked-fg); font-weight: 600; }
    .tt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2.5rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }

    /* Mobile cards */
    .tt__m-group {
      display: flex; align-items: center; gap: 0.375rem;
      color: var(--text-muted);
      margin: 0.5rem 0 0.25rem;
      text-transform: uppercase; letter-spacing: 0.06em;
    }
    .tt__m-card { cursor: pointer; display: block; border-radius: var(--radius-md); position: relative; }
    .tt__m-card::before {
      content: ''; position: absolute; inset: 0 auto 0 0;
      width: 3px; background: var(--mark, transparent);
      border-radius: var(--radius-md) 0 0 var(--radius-md);
      pointer-events: none;
    }
    .tt__m-card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .tt__m-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.625rem; margin-bottom: 0.5rem;
    }
    .tt__m-title {
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.9375rem; color: var(--text-primary);
      min-width: 0; overflow-wrap: anywhere;
    }
    .tt__cbtn {
      display: inline-flex; align-items: center; justify-content: center; gap: 0.25rem;
      min-width: 40px; height: 40px; padding: 0 0.375rem;
      background: transparent; border: none; border-radius: var(--radius-md);
      color: var(--text-muted); font: inherit; font-size: 0.75rem; cursor: pointer;
    }
    .tt__cbtn:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .tt__cbtn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .tt__cbtn--on { color: var(--accent); background: var(--accent-soft); box-shadow: var(--edge-contrast); }
    @media (min-width: 768px) { .tt__cbtn { min-width: 32px; height: 32px; } }
    .tt__crow td { padding: 0 0.875rem 0.75rem; background: var(--surface-sunken); border-bottom: none; }
    .tt__m-acts { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin-top: 0.5rem; }
    .tt__m-acts > :last-child { margin-left: auto; }
    .tt__m-meta {
      display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center;
    }
    .tt__m-resp ds-icon { vertical-align: middle; }
  `]
})
export class TasksTableComponent implements OnInit {
  protected readonly tasks = inject(TasksStore);
  private readonly users = inject(UsersStore);
  protected readonly session = inject(SessionStore);
  private readonly i18n = inject(TranslationService);
  protected readonly org = inject(OrgStore);
  private readonly projects = inject(ProjectsStore);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  // Loaded preferences (deeply restored on construct).
  private readonly initialPrefs = this.loadPrefs();

  protected readonly visible = signal<Set<ColumnKey>>(new Set(this.initialPrefs.visible));
  protected readonly sortCol = signal<ColumnKey | null>(this.initialPrefs.sortCol);
  protected readonly sortDir = signal<'asc' | 'desc'>(this.initialPrefs.sortDir);
  protected readonly groupBy = signal<GroupKey>(this.initialPrefs.groupBy);
  protected readonly collapsed = signal<Set<string>>(new Set());
  protected readonly colsMenuOpen = signal(false);

  protected readonly panel = taskPanelUrlState();
  protected readonly openTaskId = this.panel.openTaskId;

  /** Which row's comment box is open — one at a time. */
  protected readonly commentFor = signal<string | null>(null);
  protected toggleComment(id: string): void {
    this.commentFor.set(this.commentFor() === id ? null : id);
  }
  /** Filter state — the search and the axes shared with the board (work-filters.ts). */
  protected readonly wf = rememberWorkFilters(new WorkFilters());

  protected readonly groupOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return GROUP_KEYS.map((g) => ({ value: g, label: this.translate.instant(`tasksTable.groups.${g}`) }));
  });

  /** The caller's own unit and its people — the "My team" lens. */
  private readonly workTeam = inject(WorkTeamStore);
  private readonly workScope = bindWorkScope();
  protected readonly setScope = this.workScope.set;
  protected readonly scope = computed(() => effectiveWorkScope(this.workScope.scope(), this.workTeam.has()));
  protected readonly scopeOptions = computed(() => {
    this.i18n.lang();
    return workScopeOptions(this.translate, this.workTeam.has());
  });

  protected readonly ALL_COLS = ALL_COLUMNS;

  /** Load state from the store — so a slow or failed load isn't rendered
   *  as "no tasks match". */
  protected readonly loading = this.tasks.loading;
  protected readonly loadFailed = this.tasks.loadFailed;
  protected readonly tasksEmpty = computed(() => this.tasks.tasks().length === 0);

  /** Stable display order for the column toggles — independent of
   *  the toggle-time insertion order in the visible Set. */
  protected readonly orderedVisible = computed<ColumnKey[]>(() =>
    ALL_COLUMNS.filter((c) => this.visible().has(c))
  );

  private readonly deptByEmail = computed<Map<string, string>>(() => {
    const out = new Map<string, string>();
    for (const u of this.users.users()) {
      const d = (u.department ?? '').trim();
      if (!u.email || !d) continue;
      out.set(u.email.toLowerCase(), d);
    }
    return out;
  });

  /** Scope, the shared axes and the search, as one test for a task. */
  private readonly match = computed<(t: TaskSummary) => boolean>(() => {
    const sc = this.scope();
    const me = (this.session.user()?.email ?? '').toLowerCase();
    const team = this.workTeam.team();
    const q = this.wf.query().trim().toLowerCase();
    const picked = this.wf.matcher(new Set(this.session.scope()));
    const unitName = (id: string) => this.org.nameOf(id);
    return (t) => taskInWorkScope(t, sc, me, team) && picked(t)
      && (!q || taskMatchesSearch(t, q, unitName));
  });

  /** True while the rows are the server's answer to the filters
   *  (TasksStore.query) rather than the loaded window. */
  private readonly served = reachFilteredTasks(this.wf, { scope: this.scope, match: this.match });

  /** Tasks after applying every filter (scope, the shared axes, search).
   *  Group / sort run on this output. */
  private readonly filtered = computed<TaskSummary[]>(() => {
    const answer = this.tasks.filtered();
    return answer ?? this.tasks.tasks().filter(this.match());
  });

  protected readonly shown = computed(() => shownOfTotal(this.tasks));

  /** How many tasks the filters match — on the server, not only on screen. */
  protected readonly totalCount = computed<number>(() =>
    this.served() ? Math.max(this.tasks.filteredTotal(), this.filtered().length) : this.filtered().length);

  /** Sorted rows. When sortCol is null, falls back to status-then-priority
   *  ordering so the default view is still semantically grouped. */
  private readonly sorted = computed<TaskSummary[]>(() => {
    const col = this.sortCol();
    const dir = this.sortDir() === 'desc' ? -1 : 1;
    const list = this.filtered().slice();
    if (col === null) {
      // Default: status-rank then priority-rank, then deadline asc.
      list.sort((a, b) => {
        const sa = STATUS_ORDER.indexOf(a.status as TaskStatus);
        const sb = STATUS_ORDER.indexOf(b.status as TaskStatus);
        if (sa !== sb) return sa - sb;
        const pa = PRIORITY_ORDER.indexOf(a.priority as Priority);
        const pb = PRIORITY_ORDER.indexOf(b.priority as Priority);
        if (pa !== pb) return pa - pb;
        return (a.deadline ?? '').localeCompare(b.deadline ?? '');
      });
      return list;
    }
    list.sort((a, b) => this.compare(a, b, col) * dir);
    return list;
  });

  /** Output: [{key, label, tasks[]}, ...]. Empty groups are dropped. */
  protected readonly groups = computed<{ key: string; label: string; tasks: TaskSummary[] }[]>(() => {
    const g = this.groupBy();
    const rows = this.sorted();
    if (g === 'none') {
      return rows.length > 0 ? [{ key: '_', label: '', tasks: rows }] : [];
    }
    const map = new Map<string, { label: string; tasks: TaskSummary[] }>();
    for (const t of rows) {
      for (const { key, label } of this.groupKeysFor(t, g)) {
        const bucket = map.get(key) ?? { label, tasks: [] };
        bucket.tasks.push(t);
        map.set(key, bucket);
      }
    }
    // Sort group keys in a natural order for the chosen axis.
    const out = Array.from(map.entries()).map(([key, v]) => ({ key, label: v.label, tasks: v.tasks }));
    out.sort((a, b) => this.compareGroupKeys(g, a.key, b.key));
    return out;
  });

  protected visibleCount(): number { return this.visible().size; }

  protected isSortable(c: ColumnKey): boolean {
    // Every column except 'tags' and 'responsible' has a natural
    // sort. Multi-value columns aren't useful to sort.
    return c !== 'tags' && c !== 'responsible';
  }

  protected sortBy(c: ColumnKey): void {
    if (!this.isSortable(c)) return;
    // 3-way toggle: asc → desc → none.
    if (this.sortCol() !== c) {
      this.sortCol.set(c);
      this.sortDir.set('asc');
    } else if (this.sortDir() === 'asc') {
      this.sortDir.set('desc');
    } else {
      this.sortCol.set(null);
      this.sortDir.set('asc');
    }
    this.savePrefs();
  }

  protected toggleColumn(c: ColumnKey): void {
    const next = new Set(this.visible());
    if (next.has(c)) {
      // Refuse to hide the last column — empty table is useless.
      if (next.size <= 1) return;
      next.delete(c);
    } else {
      next.add(c);
    }
    this.visible.set(next);
    this.savePrefs();
  }

  protected setGroupBy(g: GroupKey): void {
    this.groupBy.set(g);
    this.collapsed.set(new Set()); // group set may have changed; reset
    this.savePrefs();
  }

  protected toggleGroup(key: string): void {
    const next = new Set(this.collapsed());
    if (next.has(key)) next.delete(key); else next.add(key);
    this.collapsed.set(next);
  }

  /** Narrowings held in the phone's filter sheet; search stays on screen.
   *  Grouping is a layout preference, not a filter, so Reset leaves it. */
  protected readonly activeFilterCount = this.wf.count;

  protected resetFilters(): void {
    this.wf.reset();
  }

  protected toggleColsMenu(): void {
    this.colsMenuOpen.set(!this.colsMenuOpen());
  }

  protected open(id: string): void { this.panel.open(id); }

  /** The server sends `responsible: null` for a task nobody is on yet (a Go
   *  nil slice), so the type's promise of an array doesn't hold at runtime. */
  protected people(t: TaskSummary): TaskSummary['responsible'] {
    return t.responsible ?? [];
  }

  protected isOverdue(t: TaskSummary): boolean {
    return overdueForDoer(t);
  }

  protected reload(): void {
    this.tasks.load().subscribe({ error: () => {/* failed state renders */} });
  }

  ngOnInit(): void {
    this.reload();
    if (this.users.users().length === 0) {
      this.users.load().subscribe({ error: () => {/* employees may 403; degrade */} });
    }
    if (this.users.myTeam().length === 0) {
      this.users.loadMyTeam().subscribe({ error: () => {/* no team lens */} });
    }
    // Unit labels for the unit-filter chips — without them the chips would
    // have only the task's unit id to show, which is a 1C GUID.
    this.org.ensureLoaded().subscribe({ error: () => {/* chips fall back */} });
    // Project names for the project column; without them the cell stays empty.
    if (this.projects.projects().length === 0) {
      this.projects.load().subscribe({ error: () => {/* column shows — */} });
    }
    // Same deep-link shape as kanban: ?q= plus the shared axes
    // (work-filters.ts). ?open= is handled live by `panel` (taskPanelUrlState).
    const qp = this.route.snapshot.queryParamMap;
    this.wf.applyParams(qp);

    // Close the columns popover on outside click. The toggle button +
    // the menu body both stopPropagation, so this only fires for clicks
    // outside both. Listener is removed on destroy via DestroyRef so
    // it doesn't leak after navigation.
    const onDocClick = () => {
      if (this.colsMenuOpen()) this.colsMenuOpen.set(false);
    };
    document.addEventListener('click', onDocClick);
    this.destroyRef.onDestroy(() => document.removeEventListener('click', onDocClick));
  }

  // ── helpers ────────────────────────────────────────────────────────

  /** Name of the project the task belongs to; empty when it has none or
   *  the project list hasn't loaded. */
  protected projectName(t: TaskSummary): string {
    return t.linkedProjectId ? this.projects.byId(t.linkedProjectId)?.name ?? '' : '';
  }

  /** The row's colour mark — the project's, or the task's own when it
   *  belongs to none (shared/task-color.ts). */
  protected color(t: TaskSummary): string {
    return taskColor(t, this.projects.byId(t.linkedProjectId ?? ''));
  }

  protected readonly markClass = markClass;

  private compare(a: TaskSummary, b: TaskSummary, c: ColumnKey): number {
    switch (c) {
      case 'title':        return (a.title || '').localeCompare(b.title || '');
      case 'project':      return this.projectName(a).localeCompare(this.projectName(b));
      case 'status':       return STATUS_ORDER.indexOf(a.status as TaskStatus) - STATUS_ORDER.indexOf(b.status as TaskStatus);
      case 'priority':     return PRIORITY_ORDER.indexOf(a.priority as Priority) - PRIORITY_ORDER.indexOf(b.priority as Priority);
      case 'deadline': {
        // Missing dates sort to the end of asc (and start of desc).
        if (!a.deadline && !b.deadline) return 0;
        if (!a.deadline) return 1;
        if (!b.deadline) return -1;
        return a.deadline.localeCompare(b.deadline);
      }
      case 'startDate': {
        if (!a.startDate && !b.startDate) return 0;
        if (!a.startDate) return 1;
        if (!b.startDate) return -1;
        return a.startDate.localeCompare(b.startDate);
      }
      case 'processMacro': return (a.processMacro || '').localeCompare(b.processMacro || '');
      case 'subprocess':   return (a.subprocess || '').localeCompare(b.subprocess || '');
      case 'updatedAt':    return (a.updatedAt || '').localeCompare(b.updatedAt || '');
      case 'comments':     return (a.commentCount ?? 0) - (b.commentCount ?? 0);
      default:             return 0;
    }
  }

  /** Build the (key, label) pairs a task should be filed under for
   *  the given group axis. Most axes emit a single pair, but
   *  'responsible' fans out one row per person (a task with three
   *  responsibles shows up in three groups). */
  private groupKeysFor(t: TaskSummary, g: GroupKey): Array<{ key: string; label: string }> {
    switch (g) {
      case 'status':       return [{ key: t.status, label: this.translate.instant('task.status.' + t.status) }];
      case 'priority':     return [{ key: t.priority, label: this.translate.instant('task.priority.' + t.priority) }];
      case 'processMacro': return [{ key: t.processMacro || '_none', label: t.processMacro || this.translate.instant('tasksTable.noGroup') }];
      case 'subprocess':   return [{ key: t.subprocess   || '_none', label: t.subprocess   || this.translate.instant('tasksTable.noGroup') }];
      case 'department': {
        const map = this.deptByEmail();
        const depts = new Set<string>();
        for (const p of t.responsible ?? []) {
          const d = map.get((p.email ?? '').toLowerCase());
          if (d) depts.add(d);
        }
        if (depts.size === 0) return [{ key: '_none', label: this.translate.instant('tasksTable.noGroup') }];
        return Array.from(depts).map((d) => ({ key: d, label: d }));
      }
      case 'responsible': {
        const out: Array<{ key: string; label: string }> = [];
        for (const p of t.responsible ?? []) {
          if (!p.email) continue;
          out.push({ key: p.email.toLowerCase(), label: p.name || p.email });
        }
        if (out.length === 0) return [{ key: '_none', label: this.translate.instant('tasksTable.noGroup') }];
        return out;
      }
      default: return [{ key: '_', label: '' }];
    }
  }

  private compareGroupKeys(g: GroupKey, a: string, b: string): number {
    // _none sorts last regardless of axis.
    if (a === '_none' && b !== '_none') return 1;
    if (b === '_none' && a !== '_none') return -1;
    if (g === 'status') {
      return STATUS_ORDER.indexOf(a as TaskStatus) - STATUS_ORDER.indexOf(b as TaskStatus);
    }
    if (g === 'priority') {
      return PRIORITY_ORDER.indexOf(a as Priority) - PRIORITY_ORDER.indexOf(b as Priority);
    }
    return a.localeCompare(b);
  }

  private loadPrefs(): TablePrefs {
    if (typeof localStorage === 'undefined') return { ...DEFAULT_PREFS };
    try {
      const raw = localStorage.getItem(PREFS_KEY);
      if (!raw) return { ...DEFAULT_PREFS };
      const p = JSON.parse(raw) as Partial<TablePrefs>;
      // Drop unknown columns so a renamed column doesn't poison the
      // visible set forever.
      const visible = (p.visible ?? DEFAULT_PREFS.visible).filter((c) =>
        (ALL_COLUMNS as string[]).includes(c)
      ) as ColumnKey[];
      if (visible.length === 0) visible.push(...DEFAULT_PREFS.visible);
      const known = p.known ?? LEGACY_COLUMNS;
      for (const c of DEFAULT_PREFS.visible) {
        if (!known.includes(c) && !visible.includes(c)) visible.push(c);
      }
      return {
        visible,
        sortCol: (ALL_COLUMNS as string[]).includes(p.sortCol ?? '') ? (p.sortCol as ColumnKey) : null,
        sortDir: p.sortDir === 'desc' ? 'desc' : 'asc',
        groupBy: (['none', 'status', 'priority', 'processMacro', 'subprocess', 'department', 'responsible'] as GroupKey[]).includes(p.groupBy as GroupKey)
          ? (p.groupBy as GroupKey) : 'none',
      };
    } catch {
      return { ...DEFAULT_PREFS };
    }
  }

  private savePrefs(): void {
    if (typeof localStorage === 'undefined') return;
    const prefs: TablePrefs = {
      visible: Array.from(this.visible()),
      sortCol: this.sortCol(),
      sortDir: this.sortDir(),
      groupBy: this.groupBy(),
      known: ALL_COLUMNS,
    };
    try { localStorage.setItem(PREFS_KEY, JSON.stringify(prefs)); } catch { /* quota / private mode */ }
  }
}
