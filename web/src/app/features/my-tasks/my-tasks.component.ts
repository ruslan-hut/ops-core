import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, OnInit, Signal, afterNextRender, computed, inject, signal, viewChild,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { firstValueFrom } from 'rxjs';

import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { bindQueryParams } from '../../core/list-query';
import { PermissionService } from '../../core/permissions.service';
import { QuickCreateService } from '../../core/quick-create.service';
import { rememberedSignal } from '../../core/remembered';
import { TaskStatus, TaskSummary, lastReturn } from '../../shared/models';
import { awaitsSignOffBy, taskIsMine } from '../../shared/task-mine';
import { overdueForDoer, reviewOverdue } from '../../shared/task-overdue';
import { SessionStore } from '../../state/session.store';
import { TasksStore, queryTasks } from '../../state/tasks.store';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { CommentDraftsService } from '../work/comment-drafts.service';
import { DeadlinePickComponent } from '../work/deadline-pick.component';
import { DEADLINE_PRESETS, DeadlinePreset, shiftDeadline } from '../work/deadline-shift';
import { PartOfComponent } from '../work/part-of.component';
import { TaskCommentBoxComponent } from '../work/task-comment-box.component';
import { TaskInlinePickComponent } from '../work/task-inline-pick.component';
import { taskColumns } from '../work/task-columns';
import { TaskMovesService } from '../work/task-moves.service';
import { TaskPaneHost } from '../work/task-pane';
import { taskPanelUrlState } from '../../core/task-panel-url';
import {
  HeldRow, MY_TASK_GROUPS, MyTaskGroup, MyTaskRow, MyTaskSort, closedAt, countMyTasks, groupMyTasks, myTaskGroup, myTaskOrder, recentlyDone,
} from './my-tasks.groups';

import { HelpComponent } from '../../../ui/help/help.component';
import { dialogOpen } from '../../../ui/overlay';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { PrioDotComponent } from '../../../ui/primitives/prio-dot.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { matchesQuery } from '../../../ui/search';

/** A group of rows on the page: the open ones, then what was closed this
 *  week. */
type RowGroup = MyTaskGroup | 'done';

/** `count` is what the group really has, `late` how much of it is overdue. */
interface RowGroupView { key: RowGroup; rows: MyTaskRow[]; count: number; late: number }

const COLLAPSED_KEY = 'myTasks.collapsed';
const DAY = 24 * 60 * 60 * 1000;

/** The width the page's content needs for the table; below it the rows are
 *  cards. Measured on the page, not the window: the sidebar takes its share,
 *  and a table that scrolls sideways hides the row's actions. */
const TABLE_MIN_WIDTH = 796;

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
  imports: [
    LiveDatePipe, NgTemplateOutlet, FormsModule, RouterLink, TranslateModule,
    TaskPanelComponent, TaskInlinePickComponent, TaskCommentBoxComponent, DeadlinePickComponent, PartOfComponent,
    ButtonComponent, CardComponent, FilterSheetComponent, FilterToggleComponent, HelpComponent,
    IconComponent, PageComponent, PrioDotComponent, SearchBoxComponent, SelectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'onEscape($event)' },
  template: `
    <ng-template #groupHead let-g>
      <div class="mt__grp-row">
        @if (bulk() && g.key !== 'done' && !isCollapsed(g.key)) {
          @let some = pickedIn(g);
          <label class="mt__check">
            <input type="checkbox" [checked]="some === g.rows.length" [indeterminate]="some > 0 && some < g.rows.length"
                   (change)="toggleGroupPick(g)"
                   [attr.aria-label]="'myTasks.bulk.pickGroup' | translate: { group: ('myTasks.groups.' + g.key | translate) }" />
          </label>
        }
        <h2 class="mt__grp-h">
          <button type="button" class="mt__grp-btn" (click)="toggleGroup(g.key)" [attr.aria-expanded]="!isCollapsed(g.key)">
            <ds-icon [name]="isCollapsed(g.key) ? 'chevron_right' : 'expand_more'" [size]="16" />
            <span>{{ 'myTasks.groups.' + g.key | translate }}</span>
            <span class="mt__grp-n ds-tabular">{{ g.count }}</span>
            @if (g.late) { <span class="mt__grp-late ds-tabular">{{ 'myTasks.overdue' | translate: { count: g.late } }}</span> }
          </button>
        </h2>
      </div>
    </ng-template>

    <ng-template #pick let-t>
      <label class="mt__check" (click)="$event.stopPropagation()">
        <input type="checkbox" [checked]="selected().has(t.id)" (change)="toggleSelected(t.id)"
               [attr.aria-label]="'myTasks.bulk.pick' | translate: { title: t.title }" />
      </label>
    </ng-template>

    <ng-template #titleBtn let-t>
      <button type="button" class="mt__title-btn" data-row-open
              [attr.aria-current]="frame.docked() && t.id === openTaskId() ? 'true' : null" (click)="$event.stopPropagation(); onRow(t)">{{ t.title }}</button>
    </ng-template>

    <ng-template #meta let-t let-g="g">
      <op-part-of [task]="t" />
      @if (g.key === 'review' && reviewWait(t); as days) {
        <span class="mt__meta mt__meta--late"><ds-icon name="schedule" [size]="14" />{{ 'myTasks.reviewWaits' | translate: { days } }}</span>
      }
      @if (t.status === 'blocked' && t.blockedReason) {
        <span class="mt__meta mt__meta--late mt__meta--why" [title]="t.blockedReason">
          <ds-icon name="block" [size]="14" /><span>{{ t.blockedReason }}</span>
        </span>
      }
      @if (metaText(t, g.key); as text) { <span class="mt__meta">{{ text }}</span> }
      @if (g.key === 'done') {
        <span class="mt__meta ds-tabular">{{ 'myTasks.closedOn' | translate: { date: (closedOn(t) | date:'EEE dd.MM') } }}</span>
      }
    </ng-template>

    <!-- The decision the row waits for: the same moves as the status menu and
         the task panel, with the send-back comment asked first. -->
    <ng-template #decision let-t>
      @if (awaitsReview(t)) {
        <ds-button variant="primary" size="toolbar" [disabled]="deciding() === t.id" (click)="decide(t, 'closed')">
          {{ 'myTasks.review.accept' | translate }}
        </ds-button>
        <ds-button variant="secondary" size="toolbar" [disabled]="deciding() === t.id" (click)="decide(t, 'awaiting_start')">
          {{ 'myTasks.review.return' | translate }}
        </ds-button>
      } @else if (perms.canAcceptTask(t)) {
        <ds-button variant="primary" size="toolbar" [disabled]="deciding() === t.id" (click)="takeOn(t)">
          {{ 'myTasks.accept.take' | translate }}
        </ds-button>
        <ds-button variant="secondary" size="toolbar" [disabled]="deciding() === t.id" (click)="handBack(t)">
          {{ 'myTasks.accept.return' | translate }}
        </ds-button>
      }
    </ng-template>

    <ng-template #commentBtn let-t>
      <button type="button" class="mt__icon-btn" data-row-comment [class.mt__icon-btn--on]="commentFor() === t.id"
              (click)="toggleComment(t.id)"
              [attr.aria-expanded]="commentFor() === t.id"
              [attr.aria-label]="(hasDraft(t) ? 'myTasks.actions.commentDraft' : 'myTasks.actions.comment') | translate"
              [title]="(hasDraft(t) ? 'myTasks.actions.commentDraft' : 'myTasks.actions.comment') | translate">
        <ds-icon [name]="hasDraft(t) ? 'edit_note' : 'add_comment'" [size]="18" />
        @if (t.commentCount) { <span class="mt__icon-count ds-tabular">{{ t.commentCount }}</span> }
      </button>
    </ng-template>

    <ds-page #frame="dsPage" [heading]="'myTasks.title' | translate" [pane]="openTaskId()">
    <ds-help topic="my-tasks" />
    @if (ready()) {
      <div ngProjectAs="[ds-page-meta]" class="mt__total">
        {{ 'myTasks.totalLabel' | translate }}:
        <span class="ds-tabular mt__total-num">{{ searching()
          ? ('myTasks.totalOf' | translate: { shown: shown(), total: total() }) : total() }}</span>
      </div>
    }

    <div #page class="mt" [class.mt--bulk]="bulk()" [class.mt--tight]="tight()" [class.mt--narrow]="narrow()">
      <div class="mt__toolbar">
        <ds-search-box class="mt__search" size="toolbar" [(value)]="query" [placeholder]="'myTasks.search.placeholder' | translate" />
        <ds-filter-toggle class="mt__toggle" [sheet]="sheet" />
        <ds-filter-sheet #sheet="dsFilterSheet" [pinned]="true" [heading]="'myTasks.view' | translate">
          <ds-select class="mt__sort" size="toolbar" [options]="sortOptions()" [ariaLabel]="'myTasks.sort.label' | translate"
                     [ngModel]="sortMode()" (ngModelChange)="setSort($event)" />
          <ds-button class="mt__select" variant="secondary" size="toolbar" [ariaLabel]="(bulk() ? 'myTasks.bulk.exit' : 'myTasks.bulk.enter') | translate"
                     [title]="(bulk() ? 'myTasks.bulk.exit' : 'myTasks.bulk.enter') | translate" (click)="toggleBulk(); sheet.hide()">
            <ds-icon ds-button-leading [name]="bulk() ? 'close' : 'checklist'" [size]="16" />
            <span class="mt__select-label">{{ (bulk() ? 'myTasks.bulk.exit' : 'myTasks.bulk.enter') | translate }}</span>
          </ds-button>
        </ds-filter-sheet>
      </div>
      <p class="mt__sr" role="status">{{ searchStatus() }}</p>

      @if (tasks.loading() && tasks.tasks().length === 0) {
        <p class="ds-body-sm mt__loading">{{ 'common.loading' | translate }}</p>
      } @else if (tasks.loadFailed() && tasks.tasks().length === 0) {
        <!-- "You have no tasks" is the wrong thing to say when we never got
             an answer. The toast says why. -->
        <ds-card padding="lg">
          <div class="mt__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'today.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      } @else if (searching() && groups().length === 0) {
        <ds-card padding="lg">
          <div class="mt__empty">
            <ds-icon name="search_off" [size]="32" />
            <span>{{ 'myTasks.search.noMatch' | translate: { query: query().trim() } }}</span>
            <div class="mt__empty-acts">
              <ds-button variant="secondary" size="sm" (click)="query.set('')">{{ 'myTasks.search.clear' | translate }}</ds-button>
              <a class="mt__link" routerLink="/work/list" [queryParams]="{ q: query().trim(), scope: 'all' }">{{ 'myTasks.search.everywhere' | translate }}</a>
            </div>
          </div>
        </ds-card>
      } @else if (groups().length === 0) {
        <ds-card padding="lg">
          <div class="mt__empty">
            <ds-icon name="task_alt" [size]="32" />
            <span>{{ 'myTasks.empty' | translate }}</span>
            <div class="mt__empty-acts">
              <ds-button variant="secondary" size="sm" (click)="quickCreate.open()">{{ 'myTasks.emptyCreate' | translate }}</ds-button>
              <a class="mt__link" routerLink="/work">{{ 'myTasks.emptyWork' | translate }}</a>
            </div>
          </div>
        </ds-card>
      } @else {
        <div (keydown)="onListKey($event)">
        @if (wide()) {
          <ds-card padding="none">
            <table class="ds-table mt__table" [attr.aria-label]="'myTasks.title' | translate">
              <thead>
                <tr>
                  @if (bulk()) { <th scope="col"><span class="mt__sr">{{ 'myTasks.bulk.enter' | translate }}</span></th> }
                  <th scope="col">{{ 'myTasks.col.task' | translate }}</th>
                  @if (roomy()) {
                    @if (anyProject()) { <th scope="col" class="mt__col-project">{{ 'myTasks.col.project' | translate }}</th> }
                    <th scope="col" class="mt__col-who">{{ 'myTasks.col.who' | translate }}</th>
                  }
                  <th scope="col">{{ 'myTasks.col.status' | translate }}</th>
                  <th scope="col" class="mt__col-prio">{{ 'myTasks.col.priority' | translate }}</th>
                  <th scope="col">{{ 'myTasks.col.deadline' | translate }}</th>
                  <th scope="col"><span class="mt__sr">{{ 'myTasks.actions.label' | translate }}</span></th>
                </tr>
              </thead>
              @for (g of groups(); track g.key) {
                <tbody>
                  <tr>
                    <th class="mt__grp" [class.mt__grp--mine]="isDecision(g.key)" scope="rowgroup" [attr.colspan]="columns()">
                      <ng-container *ngTemplateOutlet="groupHead; context: { $implicit: g }" />
                    </th>
                  </tr>
                  @if (!isCollapsed(g.key)) {
                    @for (r of g.rows; track r.task.id) {
                      @let t = r.task;
                      <tr class="mt__trow" [class.ds-table__row--current]="frame.docked() && t.id === openTaskId()"
                          [attr.data-task-row]="t.id" [attr.data-record]="t.id" (click)="onRow(t)">
                        @if (bulk()) { <td class="mt__td-check"><ng-container *ngTemplateOutlet="pick; context: { $implicit: t }" /></td> }
                        <td>
                          <div class="mt__td-title">
                            <ng-container *ngTemplateOutlet="titleBtn; context: { $implicit: t }" />
                            <ng-container *ngTemplateOutlet="meta; context: { $implicit: t, g }" />
                          </div>
                        </td>
                        @if (roomy()) {
                          @if (anyProject()) { <td class="mt__td-side">{{ cells.project(t) }}</td> }
                          <td class="mt__td-side">{{ cells.who(t) }}</td>
                        }
                        <td><op-task-inline-pick [task]="t" field="status" (changing)="hold(t)" /></td>
                        <td class="mt__col-prio"><op-task-inline-pick [task]="t" field="priority" (changing)="hold(t)" /></td>
                        <td class="mt__td-deadline"><op-deadline-pick [task]="t" (changing)="hold(t)" /></td>
                        <td class="mt__td-act" (click)="$event.stopPropagation()">
                          <ng-container *ngTemplateOutlet="commentBtn; context: { $implicit: t }" />
                        </td>
                      </tr>
                      @if (commentFor() === t.id) {
                        <tr class="mt__crow">
                          <td [attr.colspan]="columns()"><op-task-comment-box [task]="t" (done)="closeComment(t.id)" /></td>
                        </tr>
                      }
                    }
                  }
                </tbody>
              }
            </table>
          </ds-card>
        } @else {
          <div class="mt__cards">
            @for (g of groups(); track g.key) {
              <div class="mt__grp mt__grp--card" [class.mt__grp--mine]="isDecision(g.key)">
                <ng-container *ngTemplateOutlet="groupHead; context: { $implicit: g }" />
              </div>
              @if (!isCollapsed(g.key)) {
                @for (r of g.rows; track r.task.id) {
                  @let t = r.task;
                  <ds-card padding="none">
                    <div class="mt__card" [class.mt__card--current]="frame.docked() && t.id === openTaskId()"
                         [attr.data-task-row]="t.id" [attr.data-record]="t.id" (click)="onRow(t)">
                      <div class="mt__card-top">
                        @if (bulk()) { <ng-container *ngTemplateOutlet="pick; context: { $implicit: t }" /> }
                        <div class="mt__td-title">
                          <ng-container *ngTemplateOutlet="titleBtn; context: { $implicit: t }" />
                          <div class="mt__metas">
                            @if (t.priority === 'critical' || t.priority === 'high') {
                              <span class="mt__prio"><ds-prio-dot aria-hidden="true" [priority]="t.priority" />{{ 'task.priority.' + t.priority | translate }}</span>
                            }
                            <ng-container *ngTemplateOutlet="meta; context: { $implicit: t, g }" />
                          </div>
                        </div>
                        <span (click)="$event.stopPropagation()"><ng-container *ngTemplateOutlet="commentBtn; context: { $implicit: t }" /></span>
                      </div>
                      <div class="mt__card-row">
                        <!-- Where the group waits for a decision it says the status itself. -->
                        @if (!isDecision(g.key) || !r.live) {
                          <op-task-inline-pick [task]="t" field="status" (changing)="hold(t)" />
                        }
                        <span class="mt__td-deadline"><op-deadline-pick [task]="t" (changing)="hold(t)" /></span>
                        @if (!bulk() && (awaitsReview(t) || perms.canAcceptTask(t))) {
                          <div class="mt__card-decide" (click)="$event.stopPropagation()">
                            <ng-container *ngTemplateOutlet="decision; context: { $implicit: t }" />
                          </div>
                        }
                      </div>
                    </div>
                    @if (commentFor() === t.id) {
                      <div class="mt__mcomposer"><op-task-comment-box [task]="t" (done)="closeComment(t.id)" /></div>
                    }
                  </ds-card>
                }
              }
            }
          </div>
        }
        </div>
      }

      @if (bulk()) {
        <div class="mt__bulk" role="group" [attr.aria-label]="'myTasks.bulk.enter' | translate">
          <span class="mt__bulk-count" role="status">{{ 'myTasks.bulk.count' | translate: { count: picked().length } }}</span>
          <ds-button variant="primary" size="toolbar" [disabled]="bulkBusy() || acceptable().length === 0" (click)="acceptPicked()">
            {{ 'myTasks.bulk.accept' | translate: { count: acceptable().length } }}
          </ds-button>
          <ds-select class="mt__bulk-pick" [options]="shiftOptions()" [clearable]="true"
                     [placeholder]="'myTasks.bulk.deadline' | translate" [ariaLabel]="'myTasks.bulk.deadline' | translate"
                     [ngModel]="shift()" (ngModelChange)="shift.set($event ?? '')" />
          <ds-button variant="secondary" size="toolbar" [disabled]="bulkBusy() || !shift() || movable().length === 0" (click)="shiftPicked()">
            {{ 'myTasks.bulk.move' | translate: { count: movable().length } }}
          </ds-button>
          <ds-button class="mt__bulk-exit" variant="ghost" size="icon" [ariaLabel]="'myTasks.bulk.exit' | translate" (click)="toggleBulk()">
            <ds-icon name="close" [size]="18" />
          </ds-button>
        </div>
      }

    </div>
    <div ngProjectAs="[ds-page-pane]" class="mt__pane">
      @if (frame.measured()) {
        @for (id of openTaskId() ? [openTaskId()!] : []; track id) {
          <op-task-panel [taskId]="id" [embedded]="true" [docked]="frame.docked()" [siblings]="visibleIds()"
                         [startReturn]="returning() === id"
                         (close)="closePanel()" (switchTo)="switchTo($event)" />
        }
      }
    </div>
    </ds-page>
  `,
  styles: [`
    .mt { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
    .mt__pane { display: contents; }
    /* The bulk bar floats over the end of the page: leave room to scroll the
       last row clear of it. */
    .mt--bulk { padding-bottom: 12rem; }
    @media (min-width: 768px) { .mt--bulk { padding-bottom: 4rem; } }

    .mt__total {
      flex: none; font-size: 0.75rem; color: var(--text-muted);
      display: inline-flex; align-items: baseline; gap: 0.25rem;
    }
    .mt__total-num { color: var(--text-primary); font-weight: 600; }
    .mt__toolbar { display: flex; align-items: center; gap: 0.5rem; }
    .mt__search { flex: 1 1 auto; min-width: 0; }
    @media (min-width: 768px) {
      /* The view controls stand at the row's end, as on every toolbar. */
      .mt__search { flex: 0 1 20rem; margin-right: auto; }
      .mt__toggle { display: none; }
      .mt__sort { flex: 0 0 11rem; }
    }
    /* Beside an open sidebar on a tablet the search keeps the room. */
    @media (min-width: 768px) { .mt--narrow .mt__select-label { display: none; } }
    @media (max-width: 767.98px) { .mt__sort { display: block; margin-bottom: 0.75rem; } }
    .mt__loading { color: var(--text-muted); }

    .mt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      padding: 1.5rem 1rem; text-align: center; overflow-wrap: anywhere;
      color: var(--text-muted); font-size: 0.875rem;
    }
    .mt__empty-acts { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 0.5rem 1rem; }
    .mt__link { display: inline-flex; align-items: center; min-height: 32px; color: var(--accent-soft-fg); font-weight: 500; }
    .mt__link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }

    /* The group row is what stays at the top here, not the column names. */
    .mt__table thead th { position: static; }
    .mt__trow { cursor: pointer; }
    .mt__card:hover { background: var(--surface-raised-hover); }
    .mt__card--current, .mt__card--current:hover { background: var(--accent-soft); }
    .mt__trow td { padding: var(--density-row-y) 0.5rem; }
    /* Widths of their own: sized by content, long titles leave them a word. */
    .mt__col-project { width: 13rem; }
    .mt__col-who { width: 10.5rem; }
    .mt__td-side { color: var(--text-secondary); overflow-wrap: anywhere; }
    .mt__trow:last-child td, .mt__trow:has(+ .mt__crow) td { border-bottom: none; }
    .mt__table thead th:first-child, .mt__trow td:first-child { padding-left: 0.875rem; }
    .mt__table thead th:last-child, .mt__trow td:last-child { padding-right: 0.875rem; }
    .mt__td-check { width: 1%; }
    .mt__td-act { width: 1%; white-space: nowrap; }
    .mt__td-deadline { color: var(--text-secondary); white-space: nowrap; }

    .mt--tight .mt__col-prio { display: none; }

    .mt__td-title { display: flex; flex-direction: column; align-items: flex-start; gap: 0.125rem; min-width: 0; flex: 1; }
    /* One unwrapped line: it is cut to the column, never widens the table. */
    .mt__td-title > op-part-of { align-self: stretch; contain: inline-size; }
    .mt__title-btn {
      padding: 0; background: none; border: none; cursor: pointer; text-align: left;
      font: inherit; font-size: 0.875rem; font-weight: 500; color: var(--text-primary);
      overflow-wrap: anywhere; border-radius: var(--radius-sm);
    }
    .mt__title-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 3px; }
    .mt__meta { font-size: 0.75rem; color: var(--text-muted); overflow-wrap: anywhere; }
    .mt__meta--late { display: inline-flex; align-items: center; gap: 0.25rem; color: var(--status-blocked-fg); font-weight: 500; }
    /* The whole reason is in the panel. */
    .mt__meta--why { max-width: 100%; }
    .mt__meta--why > span { overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; }

    .mt__check {
      display: inline-flex; align-items: center; justify-content: center;
      width: 32px; height: 32px; margin: -0.25rem 0 -0.25rem -0.375rem; cursor: pointer;
    }
    .mt__check input { width: 18px; height: 18px; accent-color: var(--accent); cursor: pointer; }
    .mt__check input:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

    .mt__icon-btn {
      display: inline-flex; align-items: center; justify-content: center; gap: 0.125rem;
      min-width: 40px; height: 40px; padding: 0 0.375rem;
      background: transparent; border: none; border-radius: var(--radius-md);
      color: var(--text-muted); cursor: pointer;
    }
    .mt__icon-btn:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .mt__icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .mt__icon-btn--on { color: var(--accent-soft-fg); background: var(--accent-soft); box-shadow: var(--edge-contrast); }
    .mt__icon-count { font-size: 0.75rem; }
    @media (min-width: 768px) { .mt__icon-btn { min-width: 32px; height: 32px; } }

    /* The group a long list has scrolled into stays named at the top. */
    .mt { --page-pin: 2.75rem; }
    .mt__grp { position: sticky; top: var(--page-head, 0px); z-index: 2; padding: 0; background: var(--surface-sunken); }
    .mt__grp-row { display: flex; align-items: center; }
    .mt__grp-row .mt__check { margin: 0 0 0 0.5rem; }
    .mt__grp-row .mt__check + .mt__grp-h > .mt__grp-btn { padding-left: 0.25rem; }
    .mt__grp-h { flex: 1; min-width: 0; margin: 0; font-size: inherit; }
    .mt__grp-late { color: var(--status-blocked-fg); font-size: 0.75rem; }
    .mt__grp-btn {
      display: flex; align-items: center; gap: 0.375rem; width: 100%;
      padding: 0.5rem 0.875rem; min-height: 40px;
      background: none; border: none; cursor: pointer; text-align: left;
      font-family: var(--font-compact); font-weight: 600; font-size: 0.8125rem;
      color: var(--text-secondary);
    }
    .mt__grp-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .mt__grp--mine { background: var(--status-awaiting-review-bg); }
    .mt__grp--mine .mt__grp-btn { color: var(--status-awaiting-review-fg); }
    .mt__grp-n {
      padding: 0 0.4375rem; border-radius: var(--radius-pill);
      background: var(--surface-raised); box-shadow: var(--edge-contrast); font-size: 0.75rem;
    }
    .mt__crow td { padding: 0 0.875rem 0.75rem; background: var(--surface-sunken); }

    .mt__cards { display: flex; flex-direction: column; gap: 0.5rem; }
    .mt__grp--card { border-radius: var(--radius-md); margin-top: 0.5rem; }
    .mt__grp--card:first-child { margin-top: 0; }
    .mt__card {
      display: flex; flex-direction: column; gap: 0.375rem;
      padding: 0.625rem 0.5rem 0.625rem 0.875rem; cursor: pointer; border-radius: var(--radius-md);
    }
    .mt__card-top { display: flex; align-items: flex-start; gap: 0.5rem; }
    .mt__card-top .mt__icon-btn { margin: -0.375rem 0; }
    .mt__card .mt__title-btn { font-size: 1rem; font-weight: 600; line-height: 1.35; }
    .mt__card-row { display: flex; align-items: center; flex-wrap: wrap; gap: 0.375rem 0.75rem; }
    .mt__card-row { min-height: 32px; }
    /* No parent to name: its empty host must not take a gap. */
    op-part-of:empty { display: none; }
    .mt__metas { display: flex; flex-wrap: wrap; align-items: center; gap: 0.125rem 0.625rem; align-self: stretch; min-width: 0; }
    .mt__metas > op-part-of:not(:empty) { flex: 1 1 100%; contain: inline-size; }
    .mt__prio { display: inline-flex; align-items: center; gap: 0.375rem; font-size: 0.75rem; color: var(--text-secondary); }
    .mt__card-decide { display: flex; gap: 0.5rem; flex: 1 0 100%; padding-top: 0.25rem; }
    .mt:not(.mt--narrow) .mt__card-decide { flex: none; margin-left: auto; padding: 0; }
    .mt__mcomposer { padding: 0 0.875rem 0.75rem; background: var(--surface-sunken); }

    /* As on the board: between the left gutter and the FAB on a phone,
       centred and clear of the FAB from 768px. */
    .mt__bulk {
      position: fixed; z-index: var(--z-sheet);
      bottom: calc(56px + env(safe-area-inset-bottom, 0px) + 0.5rem);
      left: 0.75rem; right: calc(1rem + 48px + 0.5rem);
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem;
      padding: 0.625rem 0.875rem; font-size: 0.8125rem;
      background: var(--surface-overlay); color: var(--text-primary);
      border-radius: var(--radius-lg); box-shadow: var(--shadow-3);
    }
    .mt__bulk-count { font-weight: 500; }
    .mt__bulk-pick { width: 11rem; }
    @media (max-width: 767.98px) {
      .mt__bulk-count { order: -2; flex: 1 1 60%; }
      .mt__bulk-exit { order: -1; }
      .mt__bulk-pick { flex: 1 1 40%; min-width: 0; }
    }
    @media (min-width: 768px) {
      .mt__bulk {
        bottom: calc(1rem + env(safe-area-inset-bottom, 0px));
        left: 0; right: var(--dock, 0px); margin-inline: auto; width: fit-content;
        max-width: calc(100vw - var(--dock, 0px) - 2 * (1.25rem + 52px + 0.75rem));
      }
    }

    .mt__sr {
      position: absolute; width: 1px; height: 1px; margin: 0; overflow: hidden;
      clip: rect(0 0 0 0); white-space: nowrap;
    }
  `]
})
export class MyTasksComponent implements OnInit, TaskPaneHost {
  protected readonly tasks = inject(TasksStore);
  protected readonly perms = inject(PermissionService);
  protected readonly quickCreate = inject(QuickCreateService);
  private readonly session = inject(SessionStore);
  private readonly drafts = inject(CommentDraftsService);
  private readonly translate = inject(TranslateService);
  private readonly toasts = inject(ToastService);
  private readonly moves = inject(TaskMovesService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  private readonly taskPanel = viewChild(TaskPanelComponent);
  hasUnsaved(): boolean { return !!this.taskPanel()?.hasUnsaved(); }
  readonly panel = taskPanelUrlState();
  /** Names for the columns a wide list has room for. */
  protected readonly cells = taskColumns();
  readonly openTaskId = this.panel.openTaskId;
  readonly query = signal('');
  protected readonly searching = computed(() => !!this.query().trim());

  private readonly page = viewChild.required<ElementRef<HTMLElement>>('page');
  private readonly sheet = viewChild.required(FilterSheetComponent);
  /** Table or cards. One of them is rendered, never both: a row is half a
   *  dozen controls. */
  protected readonly wide = computed(() => this.width() >= TABLE_MIN_WIDTH);
  /** Short of room the table drops the priority: it is in the task itself, and
   *  the row's actions must stay in view. */
  protected readonly tight = computed(() => this.width() < 976);
  protected readonly narrow = computed(() => this.width() < 600);
  /** Room for the project and the other side of the task as columns; without
   *  it the other side is named under the title. */
  protected readonly roomy = computed(() => this.width() >= 1180);
  protected readonly anyProject = computed(() => this.list().some((t) => !!t.linkedProjectId));
  protected readonly columns = computed(() =>
    5 + (this.bulk() ? 1 : 0) + (this.roomy() ? (this.anyProject() ? 2 : 1) : 0));
  private readonly width = signal(typeof innerWidth === 'undefined' ? 1100 : innerWidth);

  constructor() {
    bindQueryParams([{ key: 'q', get: () => this.query(), set: (v) => this.query.set(v) }]);
    const destroyed = inject(DestroyRef);
    afterNextRender(() => {
      const watch = new ResizeObserver(([e]) => this.width.set(e.borderBoxSize[0].inlineSize));
      watch.observe(this.page().nativeElement);
      destroyed.onDestroy(() => watch.disconnect());
    });
  }

  /** Read by the option lists, so their labels follow the language. */
  private readonly lang = toSignal(this.translate.onLangChange);

  readonly sortOptions = computed(() => {
    this.lang();
    return (['status', 'title', 'deadline', 'priority'] as const)
      .map((value) => ({ value: value as string, label: this.translate.instant(`myTasks.sort.${value}`) }));
  });

  readonly sortMode = rememberedSignal<MyTaskSort>('myTasks.sort', 'status', ['status', 'title', 'deadline', 'priority']);

  protected setSort(mode: MyTaskSort): void {
    this.held.set(new Map());
    this.sortMode.set(mode);
  }

  // ── Rows that keep their place ──────────────────────────────────────

  /** Tasks the reader acted on this visit. They stay where they were until
   *  the next visit or another sort: a row that leaves under the pointer
   *  looks lost, and puts the next row's button there. */
  private readonly held = signal<ReadonlyMap<string, HeldRow>>(new Map());

  /** What this page reads: the caller's open work and their own drafts, plus
   *  their closed tasks for "done" — from the server once the shared window is
   *  capped (queryTasks), so older work isn't cut off. */
  private readonly list = this.myList();

  private myList(): Signal<TaskSummary[]> {
    const me = (this.session.user()?.email ?? '').toLowerCase();
    return queryTasks(
      [{ lens: 'mine', open: '1' }, { created_by: me, open: '1' }, { lens: 'mine', status: 'closed' }],
      (t) => taskIsMine(t, me) || myTaskGroup(t, me) !== null || this.held().has(t.id),
    );
  }

  protected hold(t: TaskSummary): void {
    const group = myTaskGroup(t, this.me());
    if (!group) return;
    const was = this.held().get(t.id);
    // One that came back for a decision stands in its new group now.
    if (was && !((group === 'accept' || group === 'review') && group !== was.group)) return;
    this.held.update((cur) => new Map(cur).set(t.id, { group, before: t }));
  }

  private readonly grouped = computed(() =>
    groupMyTasks(this.list(), this.me(), myTaskOrder(this.sortMode()), this.held()));

  /** The non-empty groups, in order. */
  protected readonly groups = computed<RowGroupView[]>(() => {
    const g = this.grouped();
    const q = this.query();
    const pick = (rows: MyTaskRow[]) => (this.searching() ? rows.filter((r) => this.matches(q, r.task)) : rows);
    const held = this.held();
    const counts = countMyTasks(this.found(), this.me());
    const late = this.found().filter((t) => myTaskGroup(t, this.me()) === 'doing' && overdueForDoer(t)).length;
    const views: RowGroupView[] = MY_TASK_GROUPS.map((key) =>
      ({ key, rows: pick(g[key]), count: counts[key], late: key === 'doing' ? late : 0 }));
    // Closed this week keeps its own order, newest first: it is read as a
    // report of the week, not as a queue.
    const done = pick(recentlyDone(this.list(), this.me(), Date.now())
      .filter((t) => !held.has(t.id)).map((task) => ({ task, live: true })));
    return [...views, { key: 'done' as const, rows: done, count: done.length, late: 0 }].filter((x) => x.rows.length > 0);
  });

  /** The caller's tasks that match the search, all of them without one. */
  private readonly found = computed(() =>
    (this.searching() ? this.list().filter((t) => this.matches(this.query(), t)) : this.list()));

  protected readonly total = computed(() => this.countAll(this.list()));
  protected readonly shown = computed(() => this.countAll(this.found()));
  private countAll(list: readonly TaskSummary[]): number {
    return Object.values(countMyTasks(list, this.me())).reduce((n, c) => n + c, 0);
  }
  /** Whether there is an answer to count. */
  protected readonly ready = computed(() =>
    this.tasks.tasks().length > 0 || (!this.tasks.loading() && !this.tasks.loadFailed()));
  protected readonly searchStatus = computed(() => {
    if (!this.searching() || !this.ready()) return '';
    const found = this.groups().reduce((n, g) => n + g.rows.length, 0);
    return found
      ? this.translate.instant('myTasks.search.found', { count: found })
      : this.translate.instant('myTasks.search.noMatch', { query: this.query().trim() });
  });

  private readonly me = computed(() => (this.session.user()?.email ?? '').toLowerCase());

  /** Everything the row shows, and the task's number. */
  private matches(q: string, t: TaskSummary): boolean {
    return matchesQuery(q, t.title, t.processName, t.status === 'blocked' ? t.blockedReason : '', this.doers(t), this.nameOf(t.createdBy), t.id);
  }

  private nameOf(email: string | undefined): string { return this.cells.nameOf(email); }

  /** "Who does it", for rows the caller isn't doing. */
  private doers(t: TaskSummary): string {
    return (t.responsible ?? []).map((p) => (p.name && p.name !== p.email ? p.name : this.nameOf(p.email))).join(', ');
  }

  /** The line under the title: the other side of the task — who gave it,
   *  who does it — and the process. The caller's own role is said by the
   *  group, except a reviewer's among what they follow. */
  protected metaText(t: TaskSummary, group: RowGroup): string {
    const say = (key: string, args?: object) => this.translate.instant(key, args) as string;
    const parts: string[] = [];
    if (group === 'accept' || group === 'doing') {
      if (!this.sideInColumn(t) && t.createdBy && t.createdBy.toLowerCase() !== this.me()) parts.push(say('myTasks.from', { name: this.nameOf(t.createdBy) }));
    } else if (group === 'drafts') {
      const back = lastReturn(t);
      if (back) parts.push(say('taskPanel.acceptance.returnedTitle', { who: back.byName || this.nameOf(back.by) }));
    } else if (group !== 'done') {
      if (!this.sideInColumn(t) && this.doers(t)) parts.push(say('myTasks.doneBy', { names: this.doers(t) }));
      if (group === 'watching' && t.reviewer?.email?.toLowerCase() === this.me()) parts.push(say('myTasks.youReview'));
    }
    if (t.processName) parts.push(t.processName);
    return parts.join(' · ');
  }

  private sideInColumn(t: TaskSummary): boolean { return this.wide() && this.roomy() && !!this.cells.who(t); }

  /** Days since the work was handed in, once the review is late; 0 while it
   *  isn't. */
  protected reviewWait(t: TaskSummary): number {
    if (!reviewOverdue(t)) return 0;
    const since = Date.parse(t.reviewRequestedAt ?? t.deadline ?? '');
    return Math.max(1, Math.floor((Date.now() - since) / DAY));
  }

  protected closedOn(t: TaskSummary): number { return closedAt(t); }
  protected isDecision(g: RowGroup): boolean { return g === 'accept' || g === 'review'; }

  // ── Collapsed groups (per device) ───────────────────────────────────

  private readonly collapsed = signal<ReadonlySet<MyTaskGroup>>(readCollapsed());

  /** "Closed this week" opens folded on every visit: it is looked up, not
   *  worked from. */
  private readonly doneOpen = signal(false);
  /** Groups folded by hand while a search holds them all open. */
  private readonly foldedInSearch = signal<{ query: string; groups: ReadonlySet<RowGroup> }>({ query: '', groups: new Set() });

  protected isCollapsed(g: RowGroup): boolean {
    if (this.searching()) {
      const f = this.foldedInSearch();
      return f.query === this.query() && f.groups.has(g);
    }
    return g === 'done' ? !this.doneOpen() : this.collapsed().has(g);
  }

  protected toggleGroup(g: RowGroup): void {
    if (this.searching()) {
      const cur = this.foldedInSearch();
      const groups = new Set(cur.query === this.query() ? cur.groups : []);
      if (!groups.delete(g)) groups.add(g);
      this.foldedInSearch.set({ query: this.query(), groups });
      return;
    }
    if (g === 'done') { this.doneOpen.update((v) => !v); return; }
    const next = new Set(this.collapsed());
    if (!next.delete(g)) next.add(g);
    this.collapsed.set(next);
    try {
      localStorage.setItem(COLLAPSED_KEY, JSON.stringify([...next]));
    } catch { /* private mode — the groups just reopen next visit */ }
  }

  // ── The decision in the row ─────────────────────────────────────────

  protected readonly deciding = signal<string | null>(null);

  protected awaitsReview(t: TaskSummary): boolean { return awaitsSignOffBy(t, this.me()); }

  protected async decide(t: TaskSummary, to: TaskStatus): Promise<void> {
    this.hold(t);
    this.deciding.set(t.id);
    await this.moves.move(t, to);
    this.deciding.set(null);
    this.focusRow(t.id);
  }

  protected async takeOn(t: TaskSummary): Promise<void> {
    this.hold(t);
    this.deciding.set(t.id);
    await this.moves.accept(t);
    this.deciding.set(null);
    this.focusRow(t.id);
  }

  /** Sending back needs a reason and a note: the panel's own form asks. */
  protected readonly returning = signal<string | null>(null);

  protected handBack(t: TaskSummary): void {
    this.open(t);
    this.returning.set(t.id);
  }

  protected closePanel(): void {
    this.returning.set(null);
    this.panel.close();
  }

  // ── Rows ────────────────────────────────────────────────────────────

  ngOnInit(): void {
    this.reload();
  }

  reload(): void {
    this.tasks.load().subscribe({ error: () => {/* failed state renders */} });
  }

  protected onRow(t: TaskSummary): void {
    if (this.bulk()) this.toggleSelected(t.id); else this.open(t);
  }

  private open(t: TaskSummary): void {
    this.returning.set(null);
    this.hold(t);
    // The panel gives focus back to whatever had it.
    this.row(t.id)?.querySelector<HTMLElement>('[data-row-open]')?.focus({ preventScroll: true });
    this.panel.open(t.id);
  }

  /** Previous / next in the panel, a part or the parent task: the focus stays
   *  in the panel. */
  protected switchTo(id: string): void {
    const t = this.list().find((x) => x.id === id);
    if (t) this.hold(t);
    this.returning.set(null);
    this.panel.open(id);
  }

  /** The rows on screen, in order: what previous / next walk. */
  protected readonly visibleIds = computed(() =>
    this.groups().filter((g) => !this.isCollapsed(g.key)).flatMap((g) => g.rows.map((r) => r.task.id)));

  private row(id: string): HTMLElement | null {
    return this.host.nativeElement.querySelector(`[data-task-row="${CSS.escape(id)}"]`);
  }

  /** After an action took its own button away. Leaves focus alone if it is
   *  somewhere real already. */
  private focusRow(id: string, target = '[data-row-open]'): void {
    setTimeout(() => {
      if (document.activeElement && document.activeElement !== document.body) return;
      this.row(id)?.querySelector<HTMLElement>(target)?.focus({ preventScroll: true });
    });
  }

  /** Keys on a focused title or comment button: arrows or J / K between rows, M status,
   *  D deadline, R comment. By key position — the letters differ by layout. */
  protected onListKey(e: KeyboardEvent): void {
    const from = e.target as HTMLElement;
    if (!from.matches('[data-row-open], [data-row-comment]') || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
    const row = from.closest<HTMLElement>('[data-task-row]')!;
    const titles = Array.from(this.host.nativeElement.querySelectorAll<HTMLElement>('[data-row-open]'));
    const at = titles.indexOf(row.querySelector<HTMLElement>('[data-row-open]')!);
    const focus = (el: HTMLElement | null | undefined) => { e.preventDefault(); el?.focus(); };
    switch (e.code) {
      case 'ArrowDown': case 'KeyJ': focus(titles[at + 1]); break;
      case 'ArrowUp': case 'KeyK': focus(titles[at - 1]); break;
      case 'KeyM': focus(row.querySelector<HTMLElement>('op-task-inline-pick[field="status"] select')); break;
      case 'KeyD': focus(row.querySelector<HTMLElement>('op-deadline-pick select')); break;
      case 'KeyR': e.preventDefault(); this.toggleComment(row.dataset['taskRow']!); break;
    }
  }

  /** Which row's comment box is open — one at a time. */
  protected readonly commentFor = signal<string | null>(null);

  protected toggleComment(id: string): void {
    this.commentFor.set(this.commentFor() === id ? null : id);
  }

  protected closeComment(id: string): void {
    this.commentFor.set(null);
    this.focusRow(id, '[data-row-comment]');
  }

  protected hasDraft(t: TaskSummary): boolean { return this.commentFor() !== t.id && !!this.drafts.get(t.id); }

  // ── Several at once: accepting and moving deadlines ─────────────────
  // Sign-off stays one by one: each review is a decision of its own.

  protected readonly bulk = signal(false);
  protected readonly selected = signal<ReadonlySet<string>>(new Set());
  protected readonly bulkBusy = signal(false);
  protected readonly shift = signal<DeadlinePreset | ''>('');
  protected readonly shiftOptions = computed(() => {
    this.lang();
    return DEADLINE_PRESETS.map((value) => ({
      value: value as string, label: this.translate.instant('deadlinePick.preset.' + value),
    }));
  });

  /** What a bulk action touches: picked, and on screen. */
  protected readonly picked = computed(() => {
    const ids = this.selected();
    return this.groups().filter((g) => !this.isCollapsed(g.key)).flatMap((g) => g.rows.map((r) => r.task)).filter((t) => ids.has(t.id));
  });
  protected readonly acceptable = computed(() => this.picked().filter((t) => this.perms.canAcceptTask(t)));
  protected readonly movable = computed(() =>
    this.picked().filter((t) => t.status !== 'closed' && this.perms.canEditTask(t)));

  protected toggleBulk(): void {
    this.bulk.update((v) => !v);
    this.selected.set(new Set());
    this.shift.set('');
  }

  protected toggleSelected(id: string): void {
    this.selected.update((cur) => {
      const next = new Set(cur);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }

  protected pickedIn(g: RowGroupView): number {
    return g.rows.filter((r) => this.selected().has(r.task.id)).length;
  }

  /** Picks the whole group, or lets it go when all of it is picked. */
  protected toggleGroupPick(g: RowGroupView): void {
    const all = this.pickedIn(g) === g.rows.length;
    this.selected.update((cur) => {
      const next = new Set(cur);
      for (const r of g.rows) { if (all) next.delete(r.task.id); else next.add(r.task.id); }
      return next;
    });
  }

  /** Esc leaves selection, unless something above the list owns the key. */
  protected onEscape(e: Event): void {
    if (!this.bulk() || this.openTaskId() || dialogOpen() || e.defaultPrevented) return;
    if (this.sheet().mobile() && this.sheet().open()) return;
    if (e.target instanceof HTMLTextAreaElement
      || (e.target instanceof HTMLInputElement && e.target.type !== 'checkbox' && !e.target.closest('.mt__bulk'))) return;
    this.toggleBulk();
  }

  protected async acceptPicked(): Promise<void> {
    const done = await this.each(this.acceptable(), (t) =>
      firstValueFrom(this.tasks.respondAcceptance(t.id, { decision: 'accept' }, { ownFailure: true })));
    if (done.length) this.toasts.success(this.translate.instant('myTasks.bulk.accepted', { count: done.length }));
  }

  protected async shiftPicked(): Promise<void> {
    const preset = this.shift();
    if (!preset) return;
    const now = new Date();
    const done = await this.each(this.movable(), (t) =>
      firstValueFrom(this.tasks.patch(t.id, { deadline: shiftDeadline(t.deadline, preset, now).toISOString() }, { ownFailure: true })));
    this.shift.set('');
    if (!done.length) return;
    // A deadline can be put back, never cleared.
    const back = done.filter((t) => t.deadline);
    this.toasts.success(this.translate.instant('myTasks.bulk.moved', { count: done.length }), back.length === done.length ? {
      duration: 8000,
      actionLabel: this.translate.instant('deadlinePick.undo'),
      onAction: () => void this.each(back, (t) => firstValueFrom(this.tasks.patch(t.id, { deadline: t.deadline }, { ownFailure: true }))),
    } : {});
  }

  /** Runs `act` over `list` one by one and returns the tasks it worked for.
   *  The rest stay picked, and a toast says how many. */
  private async each(list: readonly TaskSummary[], act: (t: TaskSummary) => Promise<unknown>): Promise<TaskSummary[]> {
    this.bulkBusy.set(true);
    const done: TaskSummary[] = [];
    let failed = 0;
    for (const t of list) {
      this.hold(t);
      try {
        await act(t);
        done.push(t);
      } catch { failed++; }
    }
    this.bulkBusy.set(false);
    this.selected.update((cur) => new Set([...cur].filter((id) => !done.some((t) => t.id === id))));
    if (failed) this.toasts.warning(this.translate.instant('myTasks.bulk.failed', { count: failed }), { duration: 8000 });
    return done;
  }
}
