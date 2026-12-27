import { bindQueryParams } from '../../core/list-query';
import { DeadlinePickComponent } from '../work/deadline-pick.component';
import { PartOfComponent } from '../work/part-of.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { SelectComponent } from '../../../ui/primitives/select.component';
import { matchesQuery } from '../../../ui/search';
import { Component, OnInit, Signal, computed, inject, signal } from '@angular/core';
import { rememberedSignal } from '../../core/remembered';
import { DatePipe, NgTemplateOutlet } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore, queryTasks } from '../../state/tasks.store';
import { SessionStore } from '../../state/session.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { TaskSummary, TaskStatus } from '../../shared/models';
import { taskIsMine } from '../../shared/task-mine';
import { TaskInlinePickComponent } from '../work/task-inline-pick.component';
import { TaskCommentBoxComponent } from '../work/task-comment-box.component';
import { TaskMovesService } from '../work/task-moves.service';
import { MY_TASK_GROUPS, MyTaskGroup, closedAt, groupMyTasks, recentlyDone } from './my-tasks.groups';

/** A group of rows on the page: the three open ones, then what was closed
 *  this week. */
type RowGroup = MyTaskGroup | 'done';
import { TaskPanelComponent } from '../kanban/task-panel.component';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';

type SortMode = 'status' | 'title' | 'deadline' | 'priority';

/** `meLower` must already be lower-cased. */
function sameEmail(a: string | undefined | null, meLower: string): boolean {
  return !!a && a.toLowerCase() === meLower;
}

const COLLAPSED_KEY = 'myTasks.collapsed';

/** Groups the reader folded on this device. */
function readCollapsed(): ReadonlySet<MyTaskGroup> {
  try {
    const raw = JSON.parse(localStorage.getItem(COLLAPSED_KEY) ?? '[]');
    return new Set((Array.isArray(raw) ? raw : []).filter((g): g is MyTaskGroup => MY_TASK_GROUPS.includes(g)));
  } catch {
    return new Set();
  }
}

@Component({
  selector: 'op-my-tasks',
  standalone: true,
  imports: [PartOfComponent, DeadlinePickComponent, SearchBoxComponent, SelectComponent, 
    DatePipe, NgTemplateOutlet, FormsModule, TranslateModule,
    TaskPanelComponent, TaskInlinePickComponent, TaskCommentBoxComponent,
    CardComponent, ChipComponent, IconComponent, ButtonComponent, EyebrowComponent, HelpTipComponent
  ],
  template: `
    <ng-template #commentBtn let-t>
      <button type="button" class="mt__icon-btn" [class.mt__icon-btn--on]="commentFor() === t.id"
              (click)="toggleComment(t.id)"
              [attr.aria-expanded]="commentFor() === t.id"
              [attr.aria-label]="'myTasks.actions.comment' | translate"
              [title]="'myTasks.actions.comment' | translate">
        <ds-icon name="add_comment" [size]="18" />
        @if (t.commentCount) { <span class="mt__icon-count ds-tabular">{{ t.commentCount }}</span> }
      </button>
    </ng-template>

    <!-- The reviewer's decision, in the row: the same move as the status
         menu, with the send-back comment asked first. -->
    <ng-template #reviewBtns let-t>
      <ds-button variant="primary" size="sm" [disabled]="reviewBusy() === t.id" (click)="decide(t, 'closed')">
        {{ 'myTasks.review.accept' | translate }}
      </ds-button>
      <ds-button variant="secondary" size="sm" [disabled]="reviewBusy() === t.id" (click)="decide(t, 'awaiting_start')">
        {{ 'myTasks.review.return' | translate }}
      </ds-button>
    </ng-template>

    <div class="mt">
      <header class="mt__head">
        <div>
          <ds-eyebrow class="ds-hide-phone" domain="work" scope="personal" />
          <h1 class="ds-h1 mt__title">{{ 'myTasks.title' | translate }}</h1>
        </div>
        <div class="mt__total">
          {{ 'myTasks.totalLabel' | translate }}:
          <span class="ds-tabular mt__total-num">{{ myTasks().length }}</span>
        </div>
      </header>

      <!-- One secondary control, so it stays in the toolbar (R8). -->
      <div class="mt__toolbar">
        <ds-search-box class="mt__search" [(value)]="query"
                       [placeholder]="'myTasks.search.placeholder' | translate" />
        <ds-select class="mt__sort" [options]="sortOptions()"
                   [ariaLabel]="'myTasks.sort.label' | translate"
                   [ngModel]="sortMode()" (ngModelChange)="sortMode.set($event)" />
      </div>
      @if (query().trim() && groups().length === 0) {
        <p class="ds-body-sm mt__loading">{{ 'myTasks.search.noMatch' | translate }}</p>
      }

      @if (tasks.loading() && tasks.tasks().length === 0) {
        <p class="ds-body-sm mt__loading">{{ 'common.loading' | translate }}</p>
      } @else if (tasks.loadFailed() && tasks.tasks().length === 0) {
        <!-- "You have no tasks" is the wrong thing to say when we never
             got an answer. -->
        <ds-card padding="lg">
          <div class="mt__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'errors.unreachable' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      } @else if (myTasks().length === 0 && done().length === 0) {
        <ds-card padding="lg">
          <p class="mt__empty">
            <ds-icon name="task_alt" [size]="32" />
            <span>{{ 'myTasks.empty' | translate }}</span>
          </p>
        </ds-card>
      } @else {
        <!-- Desktop: table -->
        <ds-card padding="none" class="mt__desktop">
          <div class="mt__scroll">
          <table class="mt__table">
            <thead>
              <tr>
                <th>{{ 'myTasks.col.status' | translate }}</th>
                <th>{{ 'myTasks.col.priority' | translate }}</th>
                <th>{{ 'myTasks.col.task' | translate }}</th>
                <th>{{ 'myTasks.col.deadline' | translate }}</th>
                <th>{{ 'myTasks.col.role' | translate }}<ds-help-tip [text]="'fieldHelp.myTasks.role' | translate" /></th>
                <th><span class="mt__sr">{{ 'myTasks.actions.label' | translate }}</span></th>
              </tr>
            </thead>
            <tbody>
              @for (g of groups(); track g.key) {
                <tr class="mt__grp" [class.mt__grp--review]="g.key === 'review'">
                  <td colspan="6">
                    <button type="button" class="mt__grp-btn" (click)="toggleGroup(g.key)"
                            [attr.aria-expanded]="!isCollapsed(g.key)">
                      <ds-icon [name]="isCollapsed(g.key) ? 'chevron_right' : 'expand_more'" [size]="16" />
                      <span>{{ 'myTasks.groups.' + g.key | translate }}</span>
                      <span class="mt__grp-n ds-tabular">{{ g.tasks.length }}</span>
                    </button>
                  </td>
                </tr>
                @if (!isCollapsed(g.key)) {
                @for (t of g.tasks; track t.id) {
                <tr class="mt__trow" tabindex="0"
                    (click)="open(t.id)"
                    (keydown.enter)="open(t.id)"
                    (keydown.space)="$event.preventDefault(); open(t.id)">
                  <td (click)="$event.stopPropagation()" (keydown.enter)="$event.stopPropagation()" (keydown.space)="$event.stopPropagation()">
                    <op-task-inline-pick [task]="t" field="status" />
                  </td>
                  <td>
                    <op-task-inline-pick [task]="t" field="priority" />
                  </td>
                  <td>
                    <div class="mt__td-title">
                      <span class="mt__row-title">{{ t.title }}</span>
                      <op-part-of [task]="t" />
                      @if (g.key === 'done') {
                        <span class="mt__row-meta ds-tabular">{{ 'myTasks.closedOn' | translate: { date: (closedOn(t) | date:'EEE dd.MM') } }}</span>
                      } @else if (g.key !== 'doing' && doers(t)) {
                        <span class="mt__row-meta">{{ 'myTasks.doneBy' | translate: { names: doers(t) } }}</span>
                      } @else if (t.processName) {
                        <span class="mt__row-meta">{{ t.processName }}</span>
                      }
                    </div>
                  </td>
                  <td class="mt__td-deadline" (click)="$event.stopPropagation()">
                    <op-deadline-pick [task]="t" [showPending]="false" />
                  </td>
                  <td class="mt__td-role"><span class="mt__role-txt">{{ myRole(t) }}</span></td>
                  <td class="mt__td-act" (click)="$event.stopPropagation()" (keydown.enter)="$event.stopPropagation()" (keydown.space)="$event.stopPropagation()">
                    <div class="mt__acts">
                      @if (g.key === 'review') {
                        <span class="mt__rev"><ng-container *ngTemplateOutlet="reviewBtns; context: { $implicit: t }" /></span>
                      }
                      <ng-container *ngTemplateOutlet="commentBtn; context: { $implicit: t }" />
                    </div>
                  </td>
                </tr>
                @if (commentFor() === t.id) {
                  <tr class="mt__crow">
                    <td colspan="6"><op-task-comment-box [task]="t" (done)="commentFor.set(null)" /></td>
                  </tr>
                }
                }
                }
              }
            </tbody>
          </table>
          </div>
        </ds-card>

        <!-- Mobile: card list -->
        <div class="mt__mobile">
          @for (g of groups(); track g.key) {
            <button type="button" class="mt__grp-btn mt__grp-m" [class.mt__grp--review]="g.key === 'review'"
                    (click)="toggleGroup(g.key)" [attr.aria-expanded]="!isCollapsed(g.key)">
              <ds-icon [name]="isCollapsed(g.key) ? 'chevron_right' : 'expand_more'" [size]="16" />
              <span>{{ 'myTasks.groups.' + g.key | translate }}</span>
              <span class="mt__grp-n ds-tabular">{{ g.tasks.length }}</span>
            </button>
            @if (!isCollapsed(g.key)) {
            @for (t of g.tasks; track t.id) {
            <ds-card padding="none">
              <button (click)="open(t.id)" class="mt__row">
                <div class="mt__row-main">
                  <div class="mt__row-title">{{ t.title }}</div>
                  <op-part-of [task]="t" />
                  @if (g.key === 'done') {
                    <div class="mt__row-meta"><span class="mt__row-proc ds-tabular">{{ 'myTasks.closedOn' | translate: { date: (closedOn(t) | date:'EEE dd.MM') } }}</span></div>
                  } @else if (g.key !== 'doing' && doers(t)) {
                    <div class="mt__row-meta"><span class="mt__row-proc">{{ 'myTasks.doneBy' | translate: { names: doers(t) } }}</span></div>
                  } @else if (t.processName) {
                    <div class="mt__row-meta"><span class="mt__row-proc">{{ t.processName }}</span></div>
                  }
                </div>
                <div class="mt__row-end">
                  <div class="mt__deadline"><op-deadline-pick [task]="t" [showPending]="false" /></div>
                  <div class="mt__role">{{ myRole(t) }}</div>
                </div>
              </button>
              <!-- Status and comment stay outside the row's button: a
                   control inside a button is invalid and swallows the tap. -->
              <div class="mt__row-acts">
                <op-task-inline-pick [task]="t" field="status" />
                @if (g.key === 'review') {
                  <div class="mt__acts"><ng-container *ngTemplateOutlet="reviewBtns; context: { $implicit: t }" /></div>
                } @else {
                  <op-task-inline-pick [task]="t" field="priority" />
                }
                <ng-container *ngTemplateOutlet="commentBtn; context: { $implicit: t }" />
              </div>
              @if (commentFor() === t.id) {
                <div class="mt__mcomposer"><op-task-comment-box [task]="t" (done)="commentFor.set(null)" /></div>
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
    .mt {
      padding: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 1.25rem;
      max-width: 1100px; width: 100%; margin-inline: auto;
    }
    @media (min-width: 768px) { .mt { padding: 2rem; } }

    .mt__head { display: flex; align-items: flex-end; justify-content: space-between; gap: 1rem; flex-wrap: wrap; }
    @media (max-width: 767.98px) { .mt__head { flex-wrap: nowrap; align-items: center; } }
    .mt__title { margin: 0.125rem 0 0; }
    .mt__toolbar { display: flex; align-items: center; gap: 0.5rem; }
    .mt__search { flex: 1 1 auto; min-width: 0; max-width: 28rem; }
    .mt__sort { flex: 0 0 11rem; }
    .mt__total {
      font-size: 0.75rem; color: var(--text-muted);
      display: inline-flex; align-items: baseline; gap: 0.25rem;
    }
    .mt__total-num { color: var(--text-primary); font-weight: 600; }

    .mt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 1rem;
      color: var(--text-muted);
      font-size: 0.875rem;
    }

    /* Desktop table / mobile cards toggle */
    .mt__desktop { display: none; }
    .mt__mobile { display: flex; flex-direction: column; gap: 0.5rem; }
    @media (min-width: 768px) {
      .mt__desktop { display: block; }
      .mt__mobile { display: none; }
    }

    .mt__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .mt__table thead th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.6875rem;
      letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.625rem 0.5rem;
      background: var(--surface-sunken);
    }
    .mt__trow { cursor: pointer; transition: background var(--motion-fast) var(--motion-ease); }
    .mt__trow:hover { background: var(--surface-sunken); }
    .mt__trow:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .mt__loading { color: var(--text-muted); }
    .mt__trow td {
      padding: var(--density-row-y) 0.5rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: middle;
    }
    .mt__trow:last-child td { border-bottom: none; }
    /* A group header or a comment row below is a surface change already. */
    .mt__trow:has(+ .mt__grp) td, .mt__trow:has(+ .mt__crow) td { border-bottom: none; }
    .mt__table thead th:first-child, .mt__trow td:first-child { padding-left: 0.875rem; }
    .mt__table thead th:last-child, .mt__trow td:last-child { padding-right: 0.875rem; }
    /* The title is the column that gives way, down to a readable width;
       below that (a card narrower than ~700px) the table scrolls sideways instead of
       squeezing it to a word per line. */
    .mt__td-title { display: flex; flex-direction: column; gap: 0.0625rem; min-width: 9rem; }
    .mt__scroll { overflow-x: auto; }
    /* Short of room, the review buttons stack first, then the priority
       column goes — it is in the task itself — so the row's actions stay in
       view. Measured on the card, not the window: the sidebar and side
       panels eat into it. */
    .mt__desktop { container-type: inline-size; }
    @container (max-width: 1000px) {
      .mt__rev { flex-direction: column; align-items: stretch; }
    }
    @container (max-width: 920px) {
      .mt__table th:nth-child(2), .mt__trow td:nth-child(2) { display: none; }
      .mt__td-act .mt__acts { flex-direction: column; align-items: flex-end; }
      .mt__td-act .mt__rev { align-self: stretch; }
    }
    .mt__td-deadline { color: var(--text-secondary); white-space: nowrap; }
    .mt__td-role { font-size: 0.75rem; color: var(--text-muted); }
    /* Capped on the content: max-width on a table cell is ignored. */
    .mt__role-txt { display: block; max-width: 8rem; }

    .mt__row {
      display: flex;
      align-items: center;
      gap: 0.75rem;
      width: 100%;
      padding: var(--density-card-y) 0.875rem;
      background: transparent;
      border: none;
      cursor: pointer;
      text-align: left;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .mt__row:hover { background: var(--surface-sunken); }
    .mt__row-main { flex: 1; min-width: 0; }
    /* Long titles wrap instead of being cut off — on a phone the cut-off
       part was often the part that said what the task was. */
    .mt__row-title {
      font-size: 0.875rem; font-weight: 500; color: var(--text-primary);
      overflow-wrap: anywhere;
    }
    .mt__row-meta {
      font-size: 0.6875rem; color: var(--text-muted);
      display: flex; align-items: center; gap: 0.25rem; margin-top: 0.125rem;
      min-width: 0;
    }
    .mt__row-proc {
      min-width: 0;
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .mt__row-end { text-align: right; flex-shrink: 0; }
    .mt__deadline { font-size: 0.6875rem; color: var(--text-muted); }
    .mt__role { font-size: 0.625rem; color: var(--text-muted); margin-top: 0.0625rem; }


    .mt__icon-btn {
      position: relative; display: inline-flex; align-items: center; justify-content: center; gap: 0.125rem;
      min-width: 40px; height: 40px; padding: 0 0.375rem;
      background: transparent; border: none; border-radius: var(--radius-md);
      color: var(--text-muted); cursor: pointer;
    }
    .mt__icon-btn:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .mt__icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .mt__icon-btn--on { color: var(--accent); background: var(--accent-soft); box-shadow: var(--edge-contrast); }
    .mt__icon-count { font-size: 0.6875rem; }
    @media (min-width: 768px) { .mt__icon-btn { min-width: 32px; height: 32px; } }
    .mt__td-act { width: 1%; text-align: right; }

    .mt__grp td { padding: 0; background: var(--surface-sunken); }
    /* Two sunken bands in a row (collapsed groups, a comment row then the
       next group) would merge into one without it. */
    .mt__grp + .mt__grp td, .mt__crow + .mt__grp td { border-top: 1px solid var(--border-subtle); }
    .mt__grp-btn {
      display: flex; align-items: center; gap: 0.375rem; width: 100%;
      padding: 0.5rem 0.875rem; min-height: 36px;
      background: none; border: none; cursor: pointer; text-align: left;
      font-family: var(--font-compact-narrow); font-weight: 600; font-size: 0.75rem;
      letter-spacing: 0.06em; text-transform: uppercase; color: var(--text-secondary);
    }
    .mt__grp-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .mt__grp--review td, .mt__grp-m.mt__grp--review { background: var(--status-awaiting-review-bg); }
    .mt__grp--review .mt__grp-btn, .mt__grp-m.mt__grp--review { color: var(--status-awaiting-review-fg); }
    .mt__grp-n {
      padding: 0 0.4375rem; border-radius: var(--radius-pill); letter-spacing: 0;
      background: var(--surface-raised); box-shadow: var(--edge-contrast); font-size: 0.6875rem;
    }
    .mt__grp-m { border-radius: var(--radius-md); background: var(--surface-sunken); margin-top: 0.5rem; }
    .mt__grp-m:first-child { margin-top: 0; }
    .mt__acts { display: inline-flex; align-items: center; gap: 0.375rem; justify-content: flex-end; }
    .mt__rev { display: inline-flex; gap: 0.375rem; }
    /* Accept / send back stay on one line; the title column gives way. */
    .mt__td-act { white-space: nowrap; }
    .mt__row-acts .mt__acts { justify-content: flex-start; }
    .mt__crow td { padding: 0 0.875rem 0.75rem; background: var(--surface-sunken); }

    .mt__row-acts {
      display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; flex-wrap: wrap;
      padding: 0 0.625rem 0.5rem 0.875rem;
    }
    .mt__mcomposer { padding: 0 0.875rem 0.75rem; background: var(--surface-sunken); }
    .mt__sr {
      position: absolute; width: 1px; height: 1px; overflow: hidden;
      clip: rect(0 0 0 0); white-space: nowrap;
    }
  `]
})
export class MyTasksComponent implements OnInit {
  protected readonly tasks = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly translate = inject(TranslateService);
  private readonly moves = inject(TaskMovesService);

  readonly panel = taskPanelUrlState();
  readonly openTaskId = this.panel.openTaskId;
  readonly query = signal('');

  constructor() {
    bindQueryParams([{ key: 'q', get: () => this.query(), set: (v) => this.query.set(v) }]);
  }

  readonly sortOptions = computed(() => (['status', 'title', 'deadline', 'priority'] as const)
    .map((value) => ({ value: value as string, label: this.translate.instant(`myTasks.sort.${value}`) })));

  readonly sortMode = rememberedSignal<SortMode>('myTasks.sort', 'status', ['status', 'title', 'deadline', 'priority']);

  /** What this page reads: the caller's open work and what they wrote, plus
   *  their closed tasks for "done" — from the server once the shared window is
   *  capped (queryTasks), so older work isn't cut off. */
  private readonly list = this.myList();

  private myList(): Signal<TaskSummary[]> {
    const me = (this.session.user()?.email ?? '').toLowerCase();
    const is = (e?: string | null) => (e ?? '').toLowerCase() === me;
    return queryTasks(
      [{ lens: 'mine', open: '1' }, { created_by: me, open: '1' }, { lens: 'mine', status: 'closed' }],
      (t) => taskIsMine(t, me) || is(t.createdBy),
    );
  }

  /** Every task on this page: what the board's "Mine" shows, plus the
   *  tasks the caller authored (groupMyTasks). */
  private readonly grouped = computed(() =>
    groupMyTasks(this.list(), this.session.user()?.email));

  readonly myTasks = computed<TaskSummary[]>(() => {
    const g = this.grouped();
    return [...g.review, ...g.doing, ...g.watching];
  });

  /** The non-empty groups, in order, each sorted by the active mode. */
  readonly groups = computed<{ key: RowGroup; tasks: TaskSummary[] }[]>(() => {
    const g = this.grouped();
    const cmp = this.comparator();
    const q = this.query();
    const pick = (list: TaskSummary[]) => (q.trim() ? list.filter((t) => matchesQuery(q, t.title)) : [...list]);
    const open: { key: RowGroup; tasks: TaskSummary[] }[] = MY_TASK_GROUPS.map((key) => ({ key, tasks: pick(g[key]).sort(cmp) }));
    // Closed this week keeps its own order, newest first: it is read as a
    // report of the week, not as a queue.
    return [...open, { key: 'done' as const, tasks: pick(this.done()) }].filter((x) => x.tasks.length > 0);
  });

  /** What the caller did and closed in the last week (recentlyDone). */
  protected readonly done = computed(() => recentlyDone(this.list(), this.session.user()?.email, Date.now()));

  protected closedOn(t: TaskSummary): number { return closedAt(t); }

  /** Row order inside a group. Closed and archived tasks never reach the
   *  page (groupMyTasks), so there is nothing to sink. */
  private readonly comparator = computed(() => {
    const mode = this.sortMode();
    // Active-first: needs-attention states float, then the pipeline in
    // reverse flow order.
    const statusRank: Record<string, number> = {
      blocked: 0, in_progress: 1, awaiting_review: 2, awaiting_acceptance: 3, awaiting_start: 4, draft: 5
    };
    const prioRank: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 };
    return (a: TaskSummary, b: TaskSummary): number => {
      switch (mode) {
        case 'title':
          return (a.title || '').localeCompare(b.title || '');
        case 'deadline': {
          const da = a.deadline ? Date.parse(a.deadline) : Number.POSITIVE_INFINITY;
          const db = b.deadline ? Date.parse(b.deadline) : Number.POSITIVE_INFINITY;
          return da - db;
        }
        case 'priority':
          return (prioRank[a.priority] ?? 9) - (prioRank[b.priority] ?? 9);
        default: // status
          return (statusRank[a.status] ?? 9) - (statusRank[b.status] ?? 9);
      }
    };
  });

  // ── Collapsed groups (per device) ───────────────────────────────────

  private readonly collapsed = signal<ReadonlySet<MyTaskGroup>>(readCollapsed());

  /** "Closed this week" opens folded on every visit: it is looked up, not
   *  worked from. */
  private readonly doneOpen = signal(false);

  protected isCollapsed(g: RowGroup): boolean {
    return g === 'done' ? !this.doneOpen() : this.collapsed().has(g);
  }

  protected toggleGroup(g: RowGroup): void {
    if (g === 'done') { this.doneOpen.update((v) => !v); return; }
    const next = new Set(this.collapsed());
    if (next.has(g)) next.delete(g); else next.add(g);
    this.collapsed.set(next);
    try {
      localStorage.setItem(COLLAPSED_KEY, JSON.stringify([...next]));
    } catch { /* private mode — the groups just reopen next visit */ }
  }

  // ── Review decision in the row ──────────────────────────────────────

  protected readonly reviewBusy = signal<string | null>(null);

  protected async decide(t: TaskSummary, to: TaskStatus): Promise<void> {
    this.reviewBusy.set(t.id);
    await this.moves.move(t, to);
    this.reviewBusy.set(null);
  }

  /** "Who does it", for rows the caller isn't doing. */
  protected doers(t: TaskSummary): string {
    return (t.responsible ?? []).map((p) => p.name || p.email).join(', ');
  }

  ngOnInit(): void { this.reload(); }

  reload(): void {
    this.tasks.load().subscribe({ error: () => {/* failed state renders */} });
  }

  open(id: string): void { this.panel.open(id); }

  // ── In-place status and comment ─────────────────────────────────────

  /** Which row's comment box is open — one at a time. */
  protected readonly commentFor = signal<string | null>(null);

  protected toggleComment(id: string): void {
    this.commentFor.set(this.commentFor() === id ? null : id);
  }


  myRole(t: TaskSummary): string {
    const me = this.session.user()?.email?.toLowerCase();
    if (!me) return '';
    const roles: string[] = [];
    if (sameEmail(t.createdBy, me)) roles.push(this.translate.instant('myTasks.role.creator'));
    if (sameEmail(t.ownerEmail, me)) roles.push(this.translate.instant('myTasks.role.owner'));
    if ((t.responsible ?? []).some((p) => sameEmail(p.email, me))) roles.push(this.translate.instant('myTasks.role.responsible'));
    if (sameEmail(t.reviewer?.email, me)) roles.push(this.translate.instant('myTasks.role.reviewer'));
    if ([...(t.participants ?? []), ...(t.watchers ?? [])].some((p) => sameEmail(p.email, me))) {
      roles.push(this.translate.instant('myTasks.role.watcher'));
    }
    return roles.join(' · ');
  }
}
