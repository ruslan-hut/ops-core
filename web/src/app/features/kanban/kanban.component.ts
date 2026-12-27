import { Component, ElementRef, Injector, OnInit, afterNextRender, computed, effect, inject, signal, untracked, viewChild } from '@angular/core';
import { rememberedSignal } from '../../core/remembered';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { CdkDrag, CdkDragDrop, CdkDropList, DragDropModule } from '@angular/cdk/drag-drop';
import { CdkScrollable } from '@angular/cdk/scrolling';
import { ActivatedRoute, ParamMap } from '@angular/router';
import { distinctUntilChanged, firstValueFrom } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore } from '../../state/tasks.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { ViewsStore } from '../../state/views.store';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { PlaybooksStore } from '../../state/playbooks.store';
import { ProjectsStore } from '../../state/projects.store';
import { OrgStore } from '../../state/org.store';
import { PRIORITIES, Priority, STATUSES, TaskSummary, TaskStatus, isOpsTags, singleTaskMove } from '../../shared/models';
import { awaitsSignOffBy, taskDoneBy, taskIsMine } from '../../shared/task-mine';
import { TaskCardComponent } from './task-card.component';
import { TaskPanelComponent } from './task-panel.component';
import { liveNow } from '../today/today.clock';
import { TaskMovesService } from '../work/task-moves.service';
import { TaskMoveDialogComponent } from '../work/task-move-dialog.component';
import { dialogOpen } from '../../../ui/overlay';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SegComponent } from '../../../ui/primitives/seg.component';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import {
  NO_WORK_TEAM, WorkTeamStore, bindWorkScope, effectiveWorkScope, taskInTeam, taskInWorkScope, workScopeOptions,
} from '../work/work-scope';
import {
  WORK_FILTER_KEYS, WorkFilters, rememberWorkFilters, reachFilteredTasks, sameWorkFilters, shownOfTotal, taskMatchesSearch,
} from '../work/work-filters';
import { WorkFilterFieldsComponent } from '../work/work-filter-fields.component';

/** Lanes that hold no live work: folded to a strip until the reader opens
 *  them, so the lanes that do fit on one screen. */
const FOLDABLE: readonly TaskStatus[] = ['draft', 'closed', 'archived'];
const OPEN_LANES_KEY = 'kanban.openLanes';

function storedOpenLanes(): ReadonlySet<TaskStatus> {
  try {
    const raw = (localStorage.getItem(OPEN_LANES_KEY) ?? '').split(',');
    return new Set(FOLDABLE.filter((k) => raw.includes(k)));
  } catch {
    return new Set();
  }
}

type KanbanSort = 'default' | 'priority' | 'deadline';

/** Stable serialisation of the filter-relevant query params — the
 *  distinct guard for the board's filterSync subscription. ?open= and
 *  anything else are deliberately excluded, and so is ?scope=: the lens is
 *  shared across Work views (work-scope.ts), and changing it writes the URL —
 *  re-applying every filter on that would wipe a search typed since. */
function filterParamsKey(qp: ParamMap): string {
  return ['q', 'sort', ...WORK_FILTER_KEYS]
    .map((k) => `${k}=${qp.get(k) ?? ''}`)
    .join('&');
}

@Component({
  selector: 'op-kanban',
  standalone: true,
  imports: [
    FormsModule, DragDropModule, CdkScrollable, TranslateModule,
    TaskCardComponent, TaskPanelComponent, TaskMoveDialogComponent,
    ButtonComponent, TooltipDirective, IconComponent, SegComponent,
    FilterSheetComponent, FilterToggleComponent,
    HelpTipComponent, SelectComponent, WorkFilterFieldsComponent
  ],
  host: { '(document:keydown.escape)': 'onEscape($event)' },
  template: `
    <div class="kb">
      <!-- Toolbar only: the page header (eyebrow, title, help, "new task")
           belongs to the Work screen that hosts this view. One row on every
           width — scope lens, search, the filters toggle; everything else
           waits in the filter sheet (an inline panel from 768px). -->
      <div class="kb__head" [class.kb__head--search]="searchShown()">
        <!-- Scope lens: Mine (personal) → My team → All (company), shared
             with the other Work views. "My team" only renders when the user
             has at least one direct report. Active pill adopts the Work
             domain hue. -->
        <div class="kb__scope-row">
          <ds-seg class="kb__scope"
                  [inline]="true"
                  iconOnly="mobile-rest"
                  [options]="scopeOptions()"
                  [value]="scope()"
                  [ariaLabel]="'kanban.scope.label' | translate"
                  [style.--seg-accent]="'var(--accent-soft-fg)'"
                  [style.--seg-accent-soft]="'var(--domain-work-soft)'"
                  (change)="setScope($event)" />
          <ds-help-tip class="kb__scope-help" [text]="'fieldHelp.kanban.scope' | translate" />
        </div>
        <!-- Phone: an icon that opens the box over the whole row. -->
        <button #searchBtn type="button" class="kb__search-open"
                [attr.aria-label]="'common.search' | translate" (click)="openSearch()">
          <ds-icon name="search" [size]="20" />
        </button>
        <div class="kb__search">
          <ds-icon name="search" [size]="16" />
          <input #searchInput type="search" [ngModel]="wf.query()" (ngModelChange)="wf.query.set($event)"
                 [placeholder]="'kanban.search' | translate"
                 [attr.aria-label]="'kanban.search' | translate"
                 (focus)="searchOpen.set(true)"
                 class="kb__search-input" />
          <button type="button" class="kb__search-close"
                  [attr.aria-label]="'kanban.closeSearch' | translate" (click)="closeSearch()">
            <ds-icon name="close" [size]="20" />
          </button>
        </div>
        <ds-filter-toggle [sheet]="filters" />
      </div>

      <ds-filter-sheet #filters="dsFilterSheet"
                       [heading]="'ds.filterSheet.heading' | translate"
                       [count]="activeFilterCount()"
                       (reset)="resetFilters()">
        <div class="kb__tools">
          <ds-select class="kb__sort"
                     [options]="sortOptions()"
                     [label]="'kanban.sort.label' | translate"
                     [help]="'fieldHelp.kanban.sort' | translate"
                     [ngModel]="sortMode()"
                     (ngModelChange)="chooseSort($event || 'default')" />
          <ds-button variant="secondary" size="sm" (click)="filters.hide(); saveCurrentView()"
                     [title]="'kanban.views.saveHint' | translate">
            <ds-icon ds-button-leading name="bookmark_add" [size]="16" />
            {{ 'kanban.views.save' | translate }}
          </ds-button>
          <ds-button variant="secondary" size="sm" (click)="filters.hide(); toggleBulk()">
            <ds-icon ds-button-leading [name]="bulkMode() ? 'close' : 'check_box_outline_blank'" [size]="16" />
            {{ (bulkMode() ? 'kanban.exitSelect' : 'kanban.select') | translate }}
          </ds-button>
        </div>

        <op-work-filter-fields [filters]="wf" [tasks]="tasks.tasks()" [showZone]="canShowMyZone()" />
      </ds-filter-sheet>

      @if (shown(); as s) {
        <p class="ds-hint kb__shown">{{ 'work.shown' | translate: s }}</p>
      }

      @if (tasksLoading() && tasksEmpty()) {
        <p class="ds-body-sm kb__loading">{{ 'common.loading' | translate }}</p>
      } @else if (tasksFailed() && tasksEmpty()) {
        <!-- An empty board and an unreachable server look identical; say
             which one this is instead of drawing seven empty columns. -->
        <div class="kb__failed" role="alert">
          <ds-icon name="cloud_off" [size]="32" />
          <h2 class="ds-h3">{{ 'today.loadFailed' | translate }}</h2>
          <p class="ds-body-sm">{{ 'today.loadFailedHint' | translate }}</p>
          <ds-button variant="secondary" size="sm" (click)="reload()">
            <ds-icon ds-button-leading name="refresh" [size]="16" />
            {{ 'errors.retry' | translate }}
          </ds-button>
        </div>
      }

      <!-- Phone: one lane at a time. Seven stacked columns put "Done" a long
           scroll below "Draft"; the strip keeps every count in view and the
           board shows the lane picked. Hidden from 768px, where the columns
           sit side by side. -->
      @if (nothingFound(); as why) {
        <div class="kb__none" role="status">
          <ds-icon [name]="why === 'search' ? 'search_off' : 'inbox'" [size]="32" />
          <p class="kb__none-title">
            {{ 'kanban.none.' + why | translate:{ query: wf.query().trim(), scope: ('work.scope.' + scope() | translate) } }}
          </p>
          <div class="kb__none-actions">
            @if (wf.query().trim()) {
              <ds-button variant="secondary" size="sm" (click)="clearSearch()">{{ 'kanban.none.clearSearch' | translate }}</ds-button>
            }
            @if (wf.count() > 0) {
              <ds-button variant="secondary" size="sm" (click)="resetFilters()">{{ 'kanban.none.resetFilters' | translate }}</ds-button>
            }
            @if (scope() !== 'all') {
              <ds-button variant="secondary" size="sm" (click)="setScope('all')">{{ 'kanban.none.showAll' | translate }}</ds-button>
            }
          </div>
        </div>
      } @else if (!(tasksFailed() && tasksEmpty())) {
      <div #lanes class="kb__lanes" role="radiogroup" [attr.aria-label]="'kanban.lanes' | translate"
           (keydown)="onLaneKey($event)">
        @for (st of statuses; track st.key) {
          <button type="button" role="radio" class="kb__lane"
                  [class.kb__lane--on]="activeLane() === st.key"
                  [attr.aria-checked]="activeLane() === st.key"
                  [attr.tabindex]="activeLane() === st.key ? 0 : -1"
                  [attr.aria-label]="(st.labelKey | translate) + ': ' + filtered(st.key).length"
                  (click)="lane.set(st.key)">
            <ds-icon [name]="st.icon" [size]="16" />
            @if (activeLane() === st.key) {
              <span class="kb__lane-label">{{ st.labelKey | translate }}</span>
            }
            <span class="kb__lane-count ds-tabular">{{ filtered(st.key).length }}</span>
          </button>
        }
      </div>

      <div class="kb__stage">
      <div #board cdkScrollable class="kb__board" [class.kb__board--bulk]="bulkMode()" (scroll)="measureEdge()">
        @for (st of statuses; track st.key; let ci = $index) {
          <section class="kb__col"
                   [class.kb__col--off]="activeLane() !== st.key"
                   [class.kb__col--strip]="filtered(st.key).length === 0 || folded(st.key)"
                   [class.kb__col--refuses]="refuses(st.key)"
                   [style.animation-delay]="(ci * 30) + 'ms'"
                   [attr.aria-labelledby]="'kb-h-' + st.key"
                   cdkDropList
                   [cdkDropListData]="st.key"
                   [id]="st.key"
                   [cdkDropListConnectedTo]="otherLanes[st.key]"
                   [cdkDropListEnterPredicate]="canEnter"
                   (cdkDropListDropped)="drop($event)">
            <header class="kb__col-head" [class.kb__col-head--bulk]="bulkMode()">
              <h2 class="kb__col-title" [id]="'kb-h-' + st.key">
                <ds-icon [name]="st.icon" [size]="14" />
                @if (canFold(st.key)) {
                  <button type="button" class="kb__fold" [attr.data-lane]="st.key"
                          [attr.aria-expanded]="!folded(st.key)" (click)="toggleFold(st.key)">
                    <span>{{ st.labelKey | translate }}</span>
                    <ds-icon [name]="folded(st.key) ? 'chevron_right' : 'chevron_left'" [size]="14" />
                  </button>
                } @else {
                  {{ st.labelKey | translate }}
                }
              </h2>
              @if (bulkMode() && filtered(st.key).length > 0 && !folded(st.key)) {
                <button type="button" class="kb__col-selectall"
                        (click)="toggleSelectAllInColumn(st.key)"
                        [attr.aria-pressed]="isAllSelectedInColumn(st.key)"
                        [attr.aria-label]="'kanban.selectAllInColumn' | translate"
                        [title]="'kanban.selectAllInColumn' | translate">
                  <ds-icon [name]="isAllSelectedInColumn(st.key) ? 'check_box' : 'check_box_outline_blank'" [size]="16" />
                </button>
              } @else if (filtered(st.key).length > 0 && !folded(st.key)) {
                <button type="button" class="kb__col-selectall kb__col-pick" (click)="pickSeveral($event)"
                        [attr.aria-label]="'kanban.pickSeveral' | translate"
                        [title]="'kanban.pickSeveral' | translate">
                  <ds-icon name="checklist" [size]="16" />
                </button>
              }
              <!-- Keyed on the figure itself, so a changed count is a new
                   node and plays its tick; an unchanged one stays put. -->
              <div class="kb__col-count ds-tabular">
                @for (n of [filtered(st.key).length]; track n) {
                  <span class="kb__col-count-n">{{ n }}</span>
                }
              </div>
            </header>

            <div class="kb__col-body">
              @for (t of filtered(st.key); track t.id; let i = $index) {
                <div cdkDrag [cdkDragData]="t"
                     [cdkDragDisabled]="phone() || !canDrag(t)"
                     [cdkDragStartDelay]="{ touch: 250, mouse: 0 }"
                     class="kb__card"
                     [style.--kb-i]="i"
                     (cdkDragStarted)="dragged.set(t)"
                     (cdkDragEnded)="dragged.set(null)"
                     (click)="onCardClick(t.id)"
                     (focusin)="current.set(t.id)"
                     (keydown)="onCardKey($event, t)">
                  <op-task-card
                    [task]="t"
                    [now]="now()"
                    [showCheckbox]="bulkMode()"
                    [selected]="isSelected(t.id)"
                    [grabbable]="!phone() && canDrag(t)"
                    [decision]="decisionOn(t)"
                    [tabStop]="tabStopId() === t.id"
                    [busy]="busy()"
                    [settled]="settledTaskId() === t.id"
                    (accept)="acceptCard(t)"
                    (sendBack)="sendBackCard(t)" />
                </div>
              } @empty {
                <p class="ds-body-sm kb__lane-empty">{{ 'kanban.laneEmpty' | translate }}</p>
              }
            </div>
          </section>
        }
      </div>
      @if (lanesPastEdge() > 0) {
        <button type="button" class="kb__edge" (click)="scrollRight()"
                [dsTooltip]="'kanban.moreLanes' | translate:{ count: lanesPastEdge() }"
                [attr.aria-label]="'kanban.moreLanes' | translate:{ count: lanesPastEdge() }">
          <ds-icon name="chevron_right" [size]="20" />
        </button>
      }
      </div>
      }

      @if (bulkMode()) {
        <div class="kb__bulk">
          <div class="kb__bulk-count">
            {{ 'kanban.selectedLabel' | translate }}:
            <span class="ds-tabular">{{ selectedIds().length }}</span>
          </div>
          <div class="kb__bulk-sep"></div>
          <ds-select class="kb__bulk-pick" [options]="bulkStatusOptions()"
                     [placeholder]="'task.fields.status' | translate" [ariaLabel]="'task.fields.status' | translate"
                     [help]="'fieldHelp.kanban.bulkStatus' | translate"
                     [ngModel]="bulkStatus()" (ngModelChange)="bulkStatus.set($event ?? '')" [clearable]="true" />
          <ds-select class="kb__bulk-pick" [options]="bulkPriorityOptions()"
                     [placeholder]="'task.fields.priority' | translate" [ariaLabel]="'task.fields.priority' | translate"
                     [help]="'fieldHelp.kanban.bulkPriority' | translate"
                     [ngModel]="bulkPriority()" (ngModelChange)="bulkPriority.set($event ?? '')" [clearable]="true" />
          <ds-button class="kb__bulk-apply" variant="primary" size="toolbar" (click)="applyBulk()"
                     [disabled]="busy() || selectedIds().length === 0 || !(bulkStatus() || bulkPriority())">
            {{ 'kanban.bulkApply' | translate:{ count: selectedIds().length } }}
          </ds-button>
          <ds-button variant="ghost" size="toolbar" (click)="selectAllVisible()" [disabled]="visibleCount() === 0">
            {{ 'kanban.selectAllVisible' | translate: { count: visibleCount() } }}
          </ds-button>
          @if (canBulkDelete()) {
            <ds-button variant="danger" size="toolbar" (click)="applyBulkDelete()"
                       [disabled]="selectedIds().length === 0 || busy()">
              <ds-icon ds-button-leading name="delete" [size]="16" />
              {{ 'kanban.bulkDelete' | translate }}
            </ds-button>
          }
          <ds-button variant="ghost" size="toolbar" (click)="clearSelection()" [disabled]="selectedIds().length === 0">
            {{ 'kanban.bulkClear' | translate }}
          </ds-button>
          <ds-button class="kb__bulk-exit" variant="ghost" size="icon" (click)="toggleBulk()"
                     [ariaLabel]="'kanban.exitSelect' | translate" [title]="'kanban.exitSelect' | translate">
            <ds-icon name="close" [size]="18" />
          </ds-button>
        </div>
      }

      @if (moving(); as t) {
        <op-task-move-dialog [task]="t" (picked)="moveTo(t, $event)" (closed)="moving.set(null)" />
      }

      @if (openTaskId()) {
        <op-task-panel [taskId]="openTaskId()!"
                       [embedded]="true"
                       [startReturn]="returning() === openTaskId()"
                       (close)="panel.close()"
                       (switchTo)="panel.open($event)" />
      }
    </div>
  `,
  styles: [`
    :host { display: flex; flex-direction: column; }
    /* From 768px the board fills what the header leaves and its lanes scroll;
       on a window too low for that the page scrolls instead. */
    @media (min-width: 768px) { :host { flex: 1 1 0; min-height: 24rem; } }
    .kb {
      padding: 0.75rem 1.25rem 1.25rem;
      display: flex; flex-direction: column;
      gap: 0.75rem;
      flex: 1; min-height: 0;
    }
    @media (min-width: 768px) { .kb { padding: 1rem 2rem 0; gap: 0.75rem; } }
    .kb__head { display: flex; align-items: center; gap: 0.5rem; }
    @media (min-width: 768px) {
      .kb__head .kb__search { margin-left: auto; }
    }
    .kb__tools { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: flex-end; }

    /* Scope lens — first filter the user sees. */
    .kb__scope { max-width: 100%; overflow-x: auto; }
    .kb__scope-row { display: flex; align-items: center; gap: 0.25rem; flex: 0 1 auto; min-width: 0; }
    .kb__scope-row .kb__scope { min-width: 0; }
    /* Beside the open sidebar the row can't hold the lens in words. */
    @media (min-width: 768px) and (max-width: 1023.98px) {
      .kb__head { flex-wrap: wrap; }
      .kb__scope-row { flex-shrink: 0; max-width: 100%; }
    }
    /* The tip is a hover affordance; on a phone it is a 16px target that
       costs search box width. The lens labels sit in aria-label there. */
    .kb__scope-help { display: none; }
    @media (min-width: 768px) { .kb__scope-help { display: inline-flex; } }

    /* Sort sits in the sheet's tool row next to the view buttons; the
       filter fields below it are op-work-filter-fields. */
    .kb__sort { flex: 0 1 14rem; min-width: 10rem; }

    .kb__search {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0 0.625rem;
      height: 32px;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-muted);
      transition: border-color var(--motion-fast) var(--motion-ease);
    }
    .kb__search:focus-within { border-color: var(--accent); color: var(--text-primary); }
    .kb__search-input {
      background: transparent; border: none; outline: none;
      color: var(--text-primary); font: inherit; font-size: 0.8125rem;
      width: 100%;
      min-width: 0;
    }
    .kb__search-input::placeholder { color: var(--text-muted); opacity: 1; }
    .kb__search { flex: 1 1 auto; min-width: 0; height: 40px; }
    .kb__search-open, .kb__search-close {
      display: inline-flex; align-items: center; justify-content: center;
      flex: 0 0 auto; width: 40px; height: 40px; padding: 0;
      border: none; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary); cursor: pointer;
    }
    .kb__search-open { background: var(--surface-raised); border: 1px solid var(--border-strong); margin-left: auto; }
    .kb__search-close { margin-right: -0.625rem; }
    .kb__search-open:focus-visible, .kb__search-close:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    @media (min-width: 768px) { .kb__search-open, .kb__search-close { display: none; } }
    @media (max-width: 767.98px) {
      .kb__head:not(.kb__head--search) .kb__search,
      .kb__head--search > :not(.kb__search) { display: none; }
    }
    @media (min-width: 768px) {
      .kb__search { flex: 0 1 244px; min-width: 8rem; height: 32px; }
    }

    /* Lane strip (phone only). */
    .kb__lanes {
      display: flex; gap: 0.25rem;
      flex-shrink: 0;
      overflow-x: auto;
      scrollbar-width: none;
      margin: 0 -1.25rem; padding: 0 1.25rem;
    }
    .kb__lanes::-webkit-scrollbar { display: none; }
    .kb__lane {
      flex: 0 0 auto;
      display: inline-flex; align-items: center; gap: 0.3125rem;
      height: 36px; padding: 0 0.625rem;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-pill);
      background: var(--surface-raised);
      color: var(--text-secondary);
      font: inherit; font-size: 0.8125rem;
      cursor: pointer;
    }
    .kb__lane:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .kb__lane--on {
      background: var(--domain-work-soft);
      border-color: var(--domain-work);
      color: var(--text-primary);
      font-weight: 600;
    }
    .kb__lane--on ds-icon { color: var(--domain-work); }
    .kb__lane-count { color: var(--text-muted); font-size: 0.75rem; font-weight: 600; }
    .kb__lane-empty { display: none; }
    @media (max-width: 767.98px) {
      .kb__col.kb__col--off { display: none; }
      .kb__col-head.kb__col-head:not(.kb__col-head--bulk) { display: none; }
      .kb__lane-empty {
        display: block; margin: 0; padding: 1.5rem 0.5rem;
        text-align: center; color: var(--text-muted);
      }
    }
    @media (min-width: 768px) { .kb__lanes { display: none; } }

    .kb__stage { position: relative; flex: 1; min-height: 0; display: flex; flex-direction: column; }
    .kb__board {
      flex: 1; min-height: 0;
      display: flex; flex-direction: column; gap: 0.75rem;
      padding-bottom: 0.5rem;
    }
    /* The fixed bulk bar sits over the bottom of the page — leave room so
       the last cards can scroll out from under it (it wraps to several
       rows on a phone). */
    .kb__board--bulk { padding-bottom: 14rem; }
    @media (min-width: 768px) { .kb__board--bulk { padding-bottom: 2rem; } }
    .kb__card { border-radius: var(--radius-md); }
    /* A card that joins a lane — first paint, a filter letting it back in, a
       move into the lane — rises into place. Only a new node animates (the
       @for is keyed on the id), so cards that stay put don't flicker on every
       filter change. The stagger is capped: forty cards coming back after a
       cleared search must not trickle in for a second. translate/scale,
       not transform: the CDK drives transform inline while sorting, and
       an animation on it would win over the drag for its whole run. The
       drag's preview and placeholder are clones of the card and must not
       replay it. */
    .kb__card:not(.cdk-drag-preview):not(.cdk-drag-placeholder) {
      animation: kb-card-in var(--motion-base) var(--motion-ease) backwards;
      animation-delay: calc(min(var(--kb-i, 0), 6) * 20ms);
    }
    @keyframes kb-card-in {
      from { opacity: 0; translate: 0 6px; scale: 0.98; }
    }
    .kb__loading { color: var(--text-muted); }
    .kb__shown { margin: 0; color: var(--text-muted); }
    .kb__none {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      padding: 3rem 1rem; text-align: center; color: var(--text-secondary);
    }
    .kb__none-title { margin: 0; color: var(--text-primary); overflow-wrap: anywhere; }
    .kb__none-actions { display: flex; flex-wrap: wrap; justify-content: center; gap: 0.5rem; }
    .kb__edge {
      /* In the page's own right gutter (2rem), clear of the cards. */
      display: none; position: absolute; right: -1.875rem; top: 50%;
      width: 28px; height: 44px; padding: 0;
      align-items: center; justify-content: center;
      border: none; border-radius: var(--radius-pill);
      background: var(--surface-overlay); color: var(--text-primary);
      box-shadow: var(--shadow-3); cursor: pointer;
    }
    .kb__edge:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    @media (min-width: 768px) { .kb__edge { display: inline-flex; } }
    .kb__failed {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem; text-align: center;
      color: var(--text-secondary);
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
    }
    @media (min-width: 768px) {
      .kb__board { flex-direction: row; overflow-x: auto; }
    }
    /* The lane is a well, not a frame: a sunken surface the raised cards
       sit on. Giving it a border too put a line on each side of every card
       stack, next to the card's own — the board read as ruling, not as work. */
    .kb__col {
      width: 100%;
      display: flex; flex-direction: column;
      background: var(--surface-lane);
      border-radius: var(--radius-lg);
      padding: 0.25rem;
      /* Staggered first-paint reveal (30ms/column, delay set inline). */
      animation: kb-col-in var(--motion-slow) var(--motion-ease) backwards;
    }
    @keyframes kb-col-in {
      from { opacity: 0; transform: translateY(6px); }
      to   { opacity: 1; transform: translateY(0); }
    }
    @media (min-width: 768px) {
      .kb__col { flex: 1 1 264px; min-width: 216px; max-width: 320px; }
    }
    /* From 768px a lane that is empty, or holds no live work, folds to a strip
       with its title on end, so the lanes with work sit side by side.
       It stays a drop target; the card's placeholder isn't drawn in it — a
       264px card in a 44px strip — the strip lights up instead. */
    @media (min-width: 768px) {
      .kb__col {
        position: relative;
        transition: flex var(--motion-base) var(--motion-ease), min-width var(--motion-base) var(--motion-ease),
                    opacity var(--motion-fast) var(--motion-ease);
      }
      .kb__col.kb__col--strip { flex: 0 0 44px; min-width: 44px; }
      .kb__col--strip .kb__col-head {
        flex-direction: column; justify-content: flex-start; gap: 0.5rem;
        padding: 0.5rem 0;
      }
      /* The header reflows between a row and an upright strip; two keyframe
         names so the class flip restarts the fade either way, instead of the
         title jumping from one layout to the other mid-width-transition. */
      .kb__col-head { animation: kb-head-in var(--motion-base) var(--motion-ease) backwards; }
      .kb__col--strip .kb__col-head { animation-name: kb-strip-in; }
      @keyframes kb-head-in  { from { opacity: 0; translate: -4px 0; } }
      @keyframes kb-strip-in { from { opacity: 0; translate: 0 -4px; } }
      .kb__col--strip .kb__col-count { order: -1; }
      .kb__col--strip .kb__col-title {
        writing-mode: vertical-rl;
        white-space: nowrap;
      }
      .kb__col--strip .kb__col-title ds-icon { writing-mode: horizontal-tb; }
      .kb__col--strip .kb__col-body { display: none; }
      /* The whole strip is the press that opens it. */
      .kb__col--strip .kb__fold::after { content: ''; position: absolute; inset: 0; border-radius: var(--radius-lg); }
      .kb__col--strip .kb__fold ds-icon { display: none; }
      .kb__col--strip .cdk-drag-placeholder { display: none; }
      /* While a card is up: lanes that take it say so, the rest step back. */
      .kb__col.cdk-drop-list-receiving { outline: 2px dashed var(--border-strong); outline-offset: -2px; }
      .kb__col.cdk-drop-list-dragging.kb__col { outline: 2px dashed var(--accent); outline-offset: -2px; background: var(--accent-soft); }
      .kb__col--refuses { opacity: 0.5; }
    }
    .kb__col-head {
      display: flex; align-items: center; justify-content: space-between;
      padding: 0.375rem 0.5rem 0.4375rem;
    }
    .kb__fold {
      display: inline-flex; align-items: center; gap: 0.25rem; min-height: 24px;
      padding: 0; border: none; background: transparent; cursor: pointer;
      font: inherit; letter-spacing: inherit; text-transform: inherit; color: inherit;
    }
    .kb__fold:hover { color: var(--text-primary); }
    .kb__fold:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }
    .kb__col-title {
      margin: 0; min-width: 0;
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-family: var(--font-display);
      font-weight: 600;
      font-size: 0.75rem;
      letter-spacing: 0.04em;
      text-transform: uppercase;
      color: var(--text-secondary);
    }
    /* Plain figure, no pill: on a well the raised pill was a miniature
       card sitting in the lane header. */
    .kb__col-count {
      font-size: 0.6875rem; color: var(--text-muted); font-weight: 600;
    }
    .kb__col-count-n {
      display: inline-block;
      animation: kb-count-tick var(--motion-base) var(--motion-ease);
    }
    @keyframes kb-count-tick {
      from { opacity: 0; translate: 0 -4px; }
    }
    .kb__col-body {
      flex: 1;
      display: flex; flex-direction: column; gap: 0.5rem;
      overflow-y: auto;
      /* Room for a card's focus ring: 2px of it, 2px off the card. */
      padding: 0.25rem;
      /* The app scrollbar is 10px with a canvas-coloured border — inside a
         lane that reads as one more vertical rule beside the cards. Here it
         is a hairline that only colours up while the lane is under the
         pointer. */
      scrollbar-width: thin;
      scrollbar-color: transparent transparent;
    }
    .kb__col:hover .kb__col-body { scrollbar-color: var(--border-subtle) transparent; }
    .kb__col-body::-webkit-scrollbar { width: 6px; }
    .kb__col-body::-webkit-scrollbar-thumb { background: transparent; border: none; }
    .kb__col:hover .kb__col-body::-webkit-scrollbar-thumb { background: var(--border-subtle); }

    /* Bulk action bar. Mobile: pinned between the left gutter and the FAB,
       just above the bottom nav (56px + safe area). Desktop: centred, and
       narrow enough that it never runs under the FAB in the corner. */
    .kb__bulk {
      position: fixed;
      bottom: calc(56px + env(safe-area-inset-bottom, 0px) + 0.5rem);
      left: 0.75rem;
      right: calc(1rem + 48px + 0.5rem);
      z-index: var(--z-sheet);
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem;
      padding: 0.625rem 0.875rem;
      background: var(--surface-overlay);
      color: var(--text-primary);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-3);
      font-size: 0.8125rem;
      animation: kb-bulk-in var(--motion-base) var(--motion-ease);
    }
    @media (min-width: 768px) {
      .kb__bulk {
        bottom: calc(1rem + env(safe-area-inset-bottom, 0px));
        left: 0; right: 0; margin-inline: auto;
        width: fit-content;
        max-width: calc(100vw - 2 * (1.25rem + 52px + 0.75rem));
      }
    }
    @keyframes kb-bulk-in {
      from { opacity: 0; transform: translateY(8px); }
      to   { opacity: 1; transform: translateY(0); }
    }
    .kb__bulk-count { font-weight: 500; }
    .kb__bulk-sep   { width: 1px; height: 20px; background: var(--border-subtle); }
    .kb__bulk-pick { width: 10rem; }
    @media (max-width: 767.98px) {
      .kb__bulk-sep { display: none; }
      .kb__bulk-exit { order: -1; margin-left: auto; }
      .kb__bulk-count { order: -2; flex: 1 1 60%; }
      .kb__bulk-pick { flex: 1 1 40%; min-width: 0; }
      .kb__bulk-apply { flex: 1 1 100%; }
    }

    /* "Select all in column" checkbox icon — appears in column header
       only when bulkMode is on. Layout flips justify-content from
       space-between to flex-start with margin-left:auto on the count
       so the new icon sits next to the title, not centred. */
    .kb__col-selectall {
      background: transparent; border: none; cursor: pointer;
      width: 28px; height: 28px; padding: 0;
      display: inline-flex; align-items: center; justify-content: center;
      color: var(--text-muted);
      border-radius: var(--radius-sm);
      transition: color var(--motion-fast) var(--motion-ease),
                  background var(--motion-fast) var(--motion-ease);
    }
    .kb__col-selectall:focus-visible { outline: 2px solid var(--accent); }
    .kb__col-selectall:hover { color: var(--accent); background: var(--surface-sunken); }
    .kb__col-head:has(.kb__col-selectall) .kb__col-count { margin-left: auto; }
    /* The way into selection sits where "select all" will be; with a mouse it
       shows while the lane is in use. */
    .kb__col-pick { margin-block: -0.25rem; }
    @media (hover: hover) and (pointer: fine) {
      .kb__col-pick { opacity: 0; }
      .kb__col:hover .kb__col-pick, .kb__col:focus-within .kb__col-pick { opacity: 1; }
    }
  `]
})
export class KanbanComponent implements OnInit {
  protected readonly tasks = inject(TasksStore);
  private readonly users = inject(UsersStore);
  private readonly projects = inject(ProjectsStore);
  protected readonly org = inject(OrgStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toasts = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);
  private readonly session = inject(SessionStore);
  protected readonly perms = inject(PermissionService);
  private readonly moves = inject(TaskMovesService);
  private readonly playbooks = inject(PlaybooksStore);
  private readonly injector = inject(Injector);
  protected readonly now = liveNow();

  private readonly sheet = viewChild(FilterSheetComponent);
  /** Below 768px: one lane at a time, no drag. */
  readonly phone = computed(() => this.sheet()?.mobile() ?? false);
  private readonly views = inject(ViewsStore);
  private readonly route = inject(ActivatedRoute);

  readonly statuses = STATUSES;
  readonly priorities = PRIORITIES;
  /** The server's answer to the filters while there is one, else the loaded
   *  window (TasksStore.query). */
  readonly byStatus = computed(() => {
    const map: Record<TaskStatus, TaskSummary[]> = {
      draft: [], awaiting_acceptance: [], awaiting_start: [], in_progress: [], blocked: [],
      awaiting_review: [], closed: [], archived: []
    };
    for (const t of this.tasks.filtered() ?? this.tasks.tasks()) map[t.status]?.push(t);
    return map;
  });
  readonly shown = computed(() => shownOfTotal(this.tasks));
  /** Panel state lives in the `open` query param — shareable + survives reload. */
  readonly panel = taskPanelUrlState();
  readonly settledTaskId = this.tasks.settledTaskId;
  readonly openTaskId = this.panel.openTaskId;
  readonly busy = signal(false);
  readonly tasksLoading = this.tasks.loading;
  readonly tasksFailed = this.tasks.loadFailed;
  readonly tasksEmpty = computed(() => this.tasks.tasks().length === 0);

  readonly bulkMode = signal(false);
  private readonly _selected = signal<Set<string>>(new Set());
  /** What a bulk action would touch: picked, and on screen. A card hidden by
   *  a filter, a folded lane or a phone's other lanes stays picked but sits
   *  the action out. */
  readonly selectedIds = computed(() => {
    const picked = this._selected();
    return this.onScreen().map((t) => t.id).filter((id) => picked.has(id));
  });
  readonly bulkStatus = signal<TaskStatus | ''>('');
  readonly bulkPriority = signal<Priority | ''>('');
  /** Each status with how many of the picked cards can go there: a bulk move
   *  is one move per task, and the server skips the rest, the moves it makes
   *  only for a single task included. */
  readonly bulkStatusOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const ids = new Set(this.selectedIds());
    const picked = this.onScreen().filter((t) => ids.has(t.id));
    return this.statuses.map((s) => {
      const status = this.translate.instant(s.labelKey);
      if (!picked.length) return { value: s.key, label: status };
      const count = picked.filter((t) => t.status !== s.key
        && !singleTaskMove(t.status, s.key) && this.perms.canMoveTask(t, s.key)).length;
      return {
        value: s.key, disabled: count === 0,
        label: this.translate.instant('kanban.bulkCan', { status, count, total: picked.length }),
      };
    });
  });
  readonly bulkPriorityOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return this.priorities.map((p) => ({ value: p.key, label: this.translate.instant(p.labelKey) }));
  });

  // ── Lanes ───────────────────────────────────────────────────────────

  private readonly openLanes = signal<ReadonlySet<TaskStatus>>(storedOpenLanes());

  /** Whether the lane has a fold to offer: not while a search is on, which
   *  opens every lane with a match in it. */
  canFold(st: TaskStatus): boolean {
    return FOLDABLE.includes(st) && !this.phone() && !this.wf.query().trim() && this.filtered(st).length > 0;
  }

  folded(st: TaskStatus): boolean { return this.canFold(st) && !this.openLanes().has(st); }

  toggleFold(st: TaskStatus): void {
    this.openLanes.update((cur) => {
      const next = new Set(cur);
      if (!next.delete(st)) next.add(st);
      return next;
    });
    try {
      localStorage.setItem(OPEN_LANES_KEY, [...this.openLanes()].join(','));
    } catch { /* private mode — the choice just won't survive a reload */ }
  }

  private readonly board = viewChild<ElementRef<HTMLElement>>('board');
  private readonly laneStrip = viewChild<ElementRef<HTMLElement>>('lanes');
  /** Lanes wholly or mostly past the board's right edge. */
  readonly lanesPastEdge = signal(0);

  measureEdge(): void {
    const el = this.board()?.nativeElement;
    if (!el) { this.lanesPastEdge.set(0); return; }
    const right = el.getBoundingClientRect().right;
    this.lanesPastEdge.set(Array.from(el.children)
      .filter((c) => { const b = c.getBoundingClientRect(); return b.left + b.width / 2 > right; }).length);
  }

  scrollRight(): void {
    const el = this.board()?.nativeElement;
    el?.scrollBy({ left: el.clientWidth * 0.8, behavior: 'smooth' });
  }

  private readonly watchEdge = effect((onCleanup) => {
    const el = this.board()?.nativeElement;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => this.measureEdge());
    ro.observe(el);
    for (const c of Array.from(el.children)) ro.observe(c);
    onCleanup(() => ro.disconnect());
  });

  /** The strip scrolls sideways; the lane being shown stays in sight. */
  private readonly showActiveLane = effect(() => {
    this.activeLane();
    // Until the reader picks a lane, the counts arriving still widen the pills.
    if (this.lane() === null) this.laneTasks();
    const strip = this.laneStrip()?.nativeElement;
    if (!strip || !this.phone()) return;
    const show = () => {
      const on = strip.querySelector<HTMLElement>('.kb__lane--on');
      if (on) strip.scrollTo({ left: on.offsetLeft - (strip.clientWidth - on.offsetWidth) / 2 });
    };
    afterNextRender(() => {
      show();
      // An icon is as wide as its name until the icon font is in.
      if (document.fonts.status === 'loading') void document.fonts.ready.then(show);
    }, { injector: this.injector });
  });

  onLaneKey(e: KeyboardEvent): void {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const step = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const n = this.statuses.length;
    const to = (this.statuses.findIndex((s) => s.key === this.activeLane()) + step + n) % n;
    this.lane.set(this.statuses[to].key);
    (e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('.kb__lane')[to].focus();
  }

  // ── Search ──────────────────────────────────────────────────────────

  private readonly searchInput = viewChild<ElementRef<HTMLInputElement>>('searchInput');
  private readonly searchBtn = viewChild<ElementRef<HTMLButtonElement>>('searchBtn');
  protected readonly searchOpen = signal(false);
  /** Phone: the box is over the row while in use or holding a search. */
  readonly searchShown = computed(() => this.searchOpen() || !!this.wf.query());

  openSearch(): void {
    this.searchOpen.set(true);
    afterNextRender(() => this.searchInput()?.nativeElement.focus(), { injector: this.injector });
  }

  closeSearch(): void {
    this.clearSearch();
    afterNextRender(() => this.searchBtn()?.nativeElement.focus(), { injector: this.injector });
  }

  clearSearch(): void {
    this.wf.query.set('');
    this.searchOpen.set(false);
  }

  /** Why the board has nothing to show; null while it has, or can't tell. */
  readonly nothingFound = computed<'search' | 'filters' | 'scope' | null>(() => {
    if (this.tasksLoading() || (this.tasks.capped() && this.tasks.querying() && this.tasks.filtered() === null) || (this.tasksFailed() && this.tasksEmpty())) return null;
    if (this.statuses.some((s) => this.laneTasks()[s.key].length > 0)) return null;
    if (this.wf.query().trim()) return 'search';
    return this.wf.count() > 0 ? 'filters' : 'scope';
  });

  /** The Work scope lens, shared with the table, calendar and timeline and
   *  remembered per device (work-scope.ts). `scope` is the lens in effect:
   *  "My team" reads as "Mine" until the caller's team has loaded, or for
   *  someone who heads nobody. */
  private readonly workScope = bindWorkScope();
  readonly setScope = this.workScope.set;
  readonly scope = computed(() => effectiveWorkScope(this.workScope.scope(), this.hasReports()));

  /** Labels carry live counts; depends on i18n.lang() so they re-translate
   *  on switch. */
  readonly scopeOptions = computed(() => {
    this.i18n.lang();
    const c = this.scopeCounts();
    return workScopeOptions(this.translate, this.hasReports(),
      this.phone() ? undefined : { doing: c.doing, mine: c.mine, team: c.reports });
  });

  /** People, tags, units and projects — the axes shared with the task list. */
  readonly wf = rememberWorkFilters(new WorkFilters());

  /** Within-column ordering. 'priority' = critical-to-low, 'deadline'
   *  = soonest deadline first (no-deadline last). 'default' keeps the
   *  server order (newest first). Per the COO spec: choose whether to
   *  show priority-first or nearest-deadline-first. */
  readonly sortMode = computed<KanbanSort>(() => this.linkSort() ?? this.chosenSort());
  /** The reader's own pick, kept across visits. */
  private readonly chosenSort = rememberedSignal<KanbanSort>(
    'kanban.sort', 'default', ['default', 'priority', 'deadline']);
  /** The sort a link or saved view names. Applies while that URL is open and
   *  never replaces the reader's own pick. */
  private readonly linkSort = signal<KanbanSort | null>(null);

  chooseSort(sort: KanbanSort): void {
    this.linkSort.set(null);
    this.chosenSort.set(sort);
  }

  readonly sortOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return (['default', 'priority', 'deadline'] as const).map((v) => ({
      value: v, label: this.translate.instant(`kanban.sort.${v}`),
    }));
  });

  /** "My zone" — a convenience filter, not a boundary: the server scopes
   *  GET /tasks, so nothing outside the caller's visibility ever arrives.
   *  Only useful to someone who actually runs something: a chief with a
   *  non-empty scope, or (TRANSITIONAL) a manager holding process codes. */
  readonly canShowMyZone = computed(() => {
    const u = this.session.user();
    return !!u && this.session.scope().length > 0;
  });

  /** The caller's own unit and its people — the "My team" lens
   *  (work-scope.ts). A subdivision, not a department: the department is what
   *  "All" shows.
   *
   *  This used to be the emails from GET /team/my alone, and before that
   *  `users.managerEmail`, a hand-typed field — the wrong axis entirely.
   *  Authority and belonging both come from the 1C tree. */
  private readonly workTeam = inject(WorkTeamStore);

  /** Whether there is a team to show — drives the "My team" lens. */
  readonly hasReports = computed<boolean>(() => this.workTeam.has());

  /** Live counts for the Mine / Reports pills so the user knows the
   *  blast radius before clicking. */
  readonly scopeCounts = computed<{ doing: number; mine: number; reports: number }>(() => {
    const me = this.session.user();
    if (!me?.email) return { doing: 0, mine: 0, reports: 0 };
    const meLower = me.email.toLowerCase();
    const reports = this.workTeam.team();
    let doing = 0;
    let mine = 0;
    let rep = 0;
    for (const t of this.tasks.tasks()) {
      if (taskDoneBy(t, meLower)) doing++;
      if (taskIsMine(t, meLower)) mine++;
      if (taskInTeam(t, reports)) rep++;
    }
    return { doing, mine, reports: rep };
  });

  /** The lane a phone shows. Null until the reader picks one, and then
   *  `activeLane` falls back to work in flight, or the first lane with
   *  anything in it. Not persisted — a fresh visit starts on the live work. */
  readonly lane = signal<TaskStatus | null>(null);

  readonly activeLane = computed<TaskStatus>(() => {
    const picked = this.lane();
    if (picked) return picked;
    if (this.filtered('in_progress').length > 0) return 'in_progress';
    return this.statuses.find((s) => this.filtered(s.key).length > 0)?.key ?? 'in_progress';
  });

  /** What the filter toggle advertises: every narrowing that lives in the
   *  sheet. Scope and search stay on screen, so they are not counted. */
  readonly activeFilterCount = computed(() =>
    (this.sortMode() !== 'default' ? 1 : 0) + this.wf.count()
  );

  resetFilters(): void {
    this.chooseSort('default');
    this.wf.reset();
  }

  /** Live deep-link application — shareable presets and saved views:
   *    /kanban?role=<unit>,<unit>&zone=1   "show me marketing's board"
   *    /kanban?q=email-or-text       pre-populate the search box
   *    /kanban?scope=mine|team|all   pre-set the scope lens (work-scope.ts)
   *    /kanban?tag=…&project=…&responsible=…&sort=…   the remaining axes
   *                                  (comma lists, work-filters.ts)
   *  A live subscription (not a snapshot) so picking a saved view from
   *  the sidebar while the board is mounted re-filters in place. The
   *  distinct guard compares only the filter keys, so unrelated param
   *  traffic (?open= from the task panel) can't reset filters the user
   *  has since changed interactively. */
  /** Previous filter params seen — declared before `filterSync`, whose
   *  subscription fires synchronously on construction. */
  private lastFilterQp: ParamMap | null = null;
  private readonly filterSync = this.route.queryParamMap
    .pipe(
      distinctUntilChanged((a, b) => filterParamsKey(a) === filterParamsKey(b)),
      takeUntilDestroyed()
    )
    .subscribe((qp) => {
      // The board writes its own picks into the URL (rememberWorkFilters);
      // that echo changes nothing, and re-applying it would wipe a search
      // typed since. A new q/sort, or axes that differ, still apply.
      const echo = this.lastFilterQp !== null
        && qp.get('q') === this.lastFilterQp.get('q')
        && qp.get('sort') === this.lastFilterQp.get('sort')
        && sameWorkFilters(this.wf, qp);
      this.lastFilterQp = qp;
      if (!echo) this.applyFilterParams(qp);
    });

  private applyFilterParams(qp: ParamMap): void {
    this.wf.applyParams(qp);
    // A link that names a sort wins; otherwise the reader's own choice stays.
    const sort = qp.get('sort');
    this.linkSort.set(sort === 'priority' || sort === 'deadline' || sort === 'default' ? sort : null);
  }

  /** Current filter state as a /kanban query-param snapshot — only
   *  non-default values, so a saved view stays a minimal deep-link. The sort
   *  is always named: without it the view would open in the reader's own. */
  private currentViewParams(): Record<string, string> {
    const p: Record<string, string> = {};
    p['scope'] = this.workScope.scope();
    // Always named, empty too: opening a view sets the search rather than
    // leaving whatever is typed, which WorkFilters otherwise keeps.
    p['q'] = this.wf.query().trim();
    this.wf.writeParams(p);
    p['sort'] = this.sortMode();
    return p;
  }

  /** Name + persist the current filter combination. */
  async saveCurrentView(): Promise<void> {
    const name = (await this.dialogs.prompt({
      label: this.translate.instant('kanban.views.namePrompt'),
      maxlength: 60,
      confirmLabel: this.translate.instant('kanban.views.save'),
    }) ?? '').trim();
    if (!name) return;
    this.views.add(name, this.currentViewParams());
    this.toasts.success(this.translate.instant('kanban.views.saved', { name }));
  }

  /** Retry after a failed load; the store flips loading/loadFailed. */
  reload(): void {
    this.tasks.load().subscribe({ error: () => {/* failed state renders */} });
  }

  ngOnInit(): void {
    this.reload();
    // The people the caller heads, for the "My team" lens and the assignee
    // filter. Silent on error: an employee heads nobody, and the controls
    // simply don't render for them.
    if (this.users.myTeam().length === 0) {
      this.users.loadMyTeam().subscribe({ error: () => {/* controls stay hidden */} });
    }
    // Project names for the project filter. Public endpoint — load is safe
    // for every authenticated role. Without it the field offers nothing.
    if (this.projects.projects().length === 0) {
      this.projects.load().subscribe({ error: () => {/* field stays empty */} });
    }
    // Unit labels for the unit-filter chips. Without this the chips have
    // only the task's unit id to show, which is a 1C GUID.
    this.org.ensureLoaded().subscribe({ error: () => {/* chips fall back */} });
    // Deep-link filter params are applied by the live `filterSync`
    // subscription above; ?open= is handled by `panel` (taskPanelUrlState).
  }

  /** Scope, the shared axes and the search, as one test for a task. */
  private readonly match = computed<(t: TaskSummary) => boolean>(() => {
    const q = this.wf.query().trim().toLowerCase();
    const picked = this.wf.matcher(new Set(this.session.scope()));
    const sc = this.scope();
    const meLower = this.session.user()?.email?.toLowerCase() ?? '';
    const team = sc === 'team' ? this.workTeam.team() : NO_WORK_TEAM;
    const unitName = (id: string) => this.org.nameOf(id);
    return (t) => taskInWorkScope(t, sc, meLower, team) && picked(t)
      && (!q || taskMatchesSearch(t, q, unitName));
  });

  private readonly served = reachFilteredTasks(this.wf, { scope: this.scope, match: this.match });

  private readonly laneTasks = computed<Record<TaskStatus, TaskSummary[]>>(() => {
    const by = this.byStatus();
    // The server's answer is the filter's own result; the test runs only over
    // the window, which holds everything.
    const match = this.served() ? null : this.match();
    return Object.fromEntries(this.statuses.map(({ key }) =>
      [key, this.sortTasks(match ? by[key].filter(match) : by[key])])) as Record<TaskStatus, TaskSummary[]>;
  });

  filtered(status: TaskStatus): TaskSummary[] { return this.laneTasks()[status]; }

  /** Apply the active sortMode to a column's tasks. Returns a new
   *  array — never mutates the store list. 'default' keeps incoming
   *  (server) order. */
  private sortTasks(list: TaskSummary[]): TaskSummary[] {
    const mode = this.sortMode();
    if (mode === 'default') return list;
    const rank: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 };
    const copy = [...list];
    if (mode === 'priority') {
      copy.sort((a, b) => (rank[a.priority] ?? 9) - (rank[b.priority] ?? 9));
    } else {
      // deadline: soonest first, tasks without a deadline sink to the end.
      copy.sort((a, b) => {
        const da = a.deadline ? Date.parse(a.deadline) : Number.POSITIVE_INFINITY;
        const db = b.deadline ? Date.parse(b.deadline) : Number.POSITIVE_INFINITY;
        return da - db;
      });
    }
    return copy;
  }

  /** Every lane is wired to every other; which of them takes the card in hand
   *  is canEnter's call. */
  readonly otherLanes = Object.fromEntries(STATUSES.map((s) =>
    [s.key, STATUSES.filter((o) => o.key !== s.key).map((o) => o.key)])) as Record<TaskStatus, TaskStatus[]>;

  /** Whether the caller may pick this card up at all. A draft's only move
   *  is the release — to awaiting_acceptance when someone else is named,
   *  else to awaiting_start — which is the author's call (server:
   *  moveDenied) — so an assignee can't drag it out of Draft. Unpacking
   *  is optional. A task in review may also be picked up by its reviewer.
   *  Server stays authoritative. */
  canDrag(t: TaskSummary): boolean {
    if (t.status === 'draft') {
      return isOpsTags(t.tags)
        ? this.perms.canProgressTask(t)
        : this.perms.canManageTask(t);
    }
    if (t.status === 'awaiting_review' && this.perms.canFinalCloseTask(t)) return true;
    return this.perms.canProgressTask(t);
  }

  readonly dragged = signal<TaskSummary | null>(null);

  /** The lanes the card in hand may land in: any its status menu offers. */
  private readonly targets = computed<ReadonlySet<TaskStatus>>(() => {
    const t = this.dragged();
    return new Set(t ? this.moves.options(t).filter((o) => !o.block).map((o) => o.to) : []);
  });

  refuses(st: TaskStatus): boolean {
    const t = this.dragged();
    return !!t && t.status !== st && !this.targets().has(st);
  }

  readonly canEnter = (drag: CdkDrag<TaskSummary>, list: CdkDropList<TaskStatus>): boolean =>
    drag.data.status === list.data || 'path' in this.perms.statusRoute(drag.data, list.data);

  async drop(ev: CdkDragDrop<TaskStatus>): Promise<void> {
    const task = ev.item.data as TaskSummary;
    const target = ev.container.data;
    // The CDK leaves the card in the last lane that took it, so a drop past
    // that lane is not a drop into it.
    if (ev.isPointerOverContainer) {
      if (task.status !== target) await this.moves.move(task, target);
      return;
    }
    const over = document.elementsFromPoint(ev.dropPoint.x - window.scrollX, ev.dropPoint.y - window.scrollY)
      .map((el) => el.closest('.kb__col')?.id).find(Boolean) as TaskStatus | undefined;
    if (!over || over === task.status) return;
    const route = this.perms.statusRoute(task, over);
    if (!('block' in route)) return;
    this.toasts.warning(this.translate.instant('kanban.refused', {
      status: this.translate.instant('task.status.' + over),
      why: over === 'archived' && task.status !== 'closed'
        ? this.translate.instant('kanban.archiveClosedFirst')
        : this.moves.optionHint(task, { to: over, via: [], block: route.block }),
    }));
  }

  // ── A card's own verbs ──────────────────────────────────────────────

  /** The card the "Move to…" dialog is open for. */
  readonly moving = signal<TaskSummary | null>(null);
  /** The task whose panel should open on its send-back form. */
  readonly returning = signal<string | null>(null);

  async moveTo(t: TaskSummary, to: TaskStatus): Promise<void> {
    this.moving.set(null);
    await this.moves.move(t, to);
    this.focusCard(t.id);
  }

  /** A move rebuilds the card in its new lane; the keyboard follows it, or
   *  lands on the lane's strip when that is folded. */
  private focusCard(id: string): void {
    afterNextRender(() => {
      const at = document.activeElement;
      if (at && at !== document.body) return;
      const root = this.board()?.nativeElement;
      const card = root?.querySelector<HTMLElement>(`[data-task="${CSS.escape(id)}"]`);
      card?.focus();
      if (card && document.activeElement !== card) {
        card.closest('.kb__col')?.querySelector<HTMLElement>('.kb__fold')?.focus();
      }
    }, { injector: this.injector });
  }

  /** The panel hands focus back to the card that opened it; when the task
   *  moved meanwhile that card is gone, and its new one takes over. */
  private lastOpen: string | null = null;
  private readonly refocus = effect(() => {
    const id = this.openTaskId();
    if (!id) {
      this.returning.set(null);
      if (this.lastOpen) this.focusCard(this.lastOpen);
    }
    this.lastOpen = id;
  });

  /** What the card asks of the reader. */
  decisionOn(t: TaskSummary): 'accept' | 'review' | null {
    if (this.bulkMode()) return null;
    if (this.perms.canAcceptTask(t)) return 'accept';
    return awaitsSignOffBy(t, this.session.user()?.email) ? 'review' : null;
  }

  async acceptCard(t: TaskSummary): Promise<void> {
    this.busy.set(true);
    await (this.decisionOn(t) === 'review' ? this.moves.move(t, 'closed') : this.moves.accept(t));
    this.busy.set(false);
    this.focusCard(t.id);
  }

  /** Reviewed work goes back with a comment, asked here; a task handed over
   *  goes back through the panel's form, which wants a reason too. */
  async sendBackCard(t: TaskSummary): Promise<void> {
    if (this.decisionOn(t) === 'review') {
      this.busy.set(true);
      await this.moveTo(t, 'awaiting_start');
      this.busy.set(false);
      return;
    }
    this.returning.set(t.id);
    this.panel.open(t.id);
  }

  private toastError(e: unknown): void {
    const text = this.moves.errorText(e);
    if (text) this.toasts.danger(text);
  }

  /** Run names for the cards that came out of a playbook, once one shows. */
  private runsAsked = false;
  private readonly loadRuns = effect(() => {
    if (this.runsAsked || !this.tasks.tasks().some((t) => t.linkedRunId)) return;
    this.runsAsked = true;
    untracked(() => {
      if (this.playbooks.runs().length === 0) this.playbooks.loadRuns().subscribe({ error: () => {/* a generic label shows */} });
    });
  });

  toggleBulk(): void {
    const next = !this.bulkMode();
    this.bulkMode.set(next);
    if (!next) this.clearSelection();
    this.bulkStatus.set('');
    this.bulkPriority.set('');
  }

  /** Esc leaves selection, unless something above the board owns the key. */
  onEscape(e: Event): void {
    if (!this.bulkMode() || this.openTaskId() || dialogOpen() || e.defaultPrevented) return;
    if (this.phone() && this.sheet()?.open()) return;
    if (e.target instanceof HTMLInputElement) return;
    this.toggleBulk();
  }

  /** The way into selection from a lane; focus stays in its header. */
  pickSeveral(e: Event): void {
    const head = (e.currentTarget as HTMLElement).closest('.kb__col-head');
    this.toggleBulk();
    afterNextRender(() => head?.querySelector<HTMLElement>('.kb__col-selectall')?.focus(), { injector: this.injector });
  }

  /** The card last focused. The board is one tab stop and the arrows go
   *  between its cards, so Tab doesn't walk through every one of them. */
  protected readonly current = signal<string | null>(null);
  protected readonly tabStopId = computed(() => {
    const cards = this.onScreen();
    const id = this.current();
    return cards.some((t) => t.id === id) ? id : cards[0]?.id ?? null;
  });

  /** Keys on a focused card: arrows (or J / K) to another one, `M` to move
   *  it. By key position: the letters differ by layout. */
  onCardKey(e: KeyboardEvent, t: TaskSummary): void {
    if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
    if (e.code === 'KeyM') {
      if (this.bulkMode()) return;
      e.preventDefault();
      this.moving.set(t);
      return;
    }
    const title = e.target as HTMLElement;
    if (!title.matches('.tcard__title')) return;
    const to = this.neighbour(title, e.code);
    if (to === undefined) return;
    e.preventDefault();
    to?.focus();
  }

  /** The card an arrow leads to: up and down its lane, or the one level with
   *  it in the nearest lane that shows cards. Undefined for any other key. */
  private neighbour(from: HTMLElement, code: string): HTMLElement | null | undefined {
    const step = { ArrowDown: 1, KeyJ: 1, ArrowUp: -1, KeyK: -1 }[code];
    const side = { ArrowRight: 1, ArrowLeft: -1 }[code];
    if (!step && !side) return undefined;
    const cardsIn = (lane: Element | undefined) => Array.from(lane?.querySelectorAll<HTMLElement>('.tcard__title') ?? [])
      .filter((el) => el.offsetParent !== null);
    const lane = from.closest('.kb__col')!;
    if (step) {
      const cards = cardsIn(lane);
      return cards[cards.indexOf(from) + step] ?? null;
    }
    const lanes = Array.from(this.board()?.nativeElement.children ?? []);
    const top = from.getBoundingClientRect().top;
    const off = (el: HTMLElement) => Math.abs(el.getBoundingClientRect().top - top);
    for (let i = lanes.indexOf(lane) + side!; i >= 0 && i < lanes.length; i += side!) {
      const cards = cardsIn(lanes[i]);
      if (cards.length) return cards.reduce((best, el) => (off(el) < off(best) ? el : best));
    }
    return null;
  }

  onCardClick(id: string): void {
    if (this.bulkMode()) this.toggleSelection(id);
    else this.panel.open(id);
  }

  toggleSelection(id: string): void {
    this._selected.update((cur) => {
      const next = new Set(cur);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  }

  isSelected(id: string): boolean { return this._selected().has(id); }
  clearSelection(): void { this._selected.set(new Set()); }

  /** The cards on screen: every open lane, or the one lane a phone shows. */
  private readonly onScreen = computed<TaskSummary[]>(() => this.phone()
    ? this.filtered(this.activeLane())
    : this.statuses.filter((s) => !this.folded(s.key)).flatMap((s) => this.filtered(s.key)));

  visibleCount(): number { return this.onScreen().length; }

  selectAllVisible(): void {
    this._selected.update((cur) => new Set([...cur, ...this.onScreen().map((t) => t.id)]));
  }

  /** Toggle: if every visible task in the column is already selected,
   *  deselect them; otherwise add them all to the selection. Tasks in
   *  other columns are untouched. */
  toggleSelectAllInColumn(status: TaskStatus): void {
    const ids = this.filtered(status).map((t) => t.id);
    if (ids.length === 0) return;
    this._selected.update((cur) => {
      const next = new Set(cur);
      const allSelected = ids.every((id) => next.has(id));
      if (allSelected) {
        for (const id of ids) next.delete(id);
      } else {
        for (const id of ids) next.add(id);
      }
      return next;
    });
  }

  /** Used by the column-header checkbox icon to show check_box vs
   *  check_box_outline_blank. */
  isAllSelectedInColumn(status: TaskStatus): boolean {
    const ids = this.filtered(status).map((t) => t.id);
    if (ids.length === 0) return false;
    const cur = this._selected();
    return ids.every((id) => cur.has(id));
  }

  /** Bulk delete is admin-only — both server-gated (RequireSystemAdmin
   *  on /tasks/bulk-delete) and UI-gated so the button doesn't even
   *  render for non-admins. Mirrors auth.IsSystemAdmin. */
  canBulkDelete = computed(() => this.session.isSystemAdmin());

  /** Confirm-then-delete for the current selection. Kept as a native
   *  confirm() because this is a destructive admin tool used for
   *  cleanup. The message spells out the count so the blast radius is
   *  visible before the user commits. */
  async applyBulkDelete(): Promise<void> {
    const ids = this.selectedIds();
    if (ids.length === 0) return;
    const ok = await this.dialogs.ask({
      message: this.translate.instant('kanban.bulkDeleteConfirm', { count: ids.length }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.busy.set(true);
    this.tasks.bulkDelete(ids).subscribe({
      next: (r) => {
        this.busy.set(false);
        this.clearSelection();
        this.toasts.success(this.translate.instant('kanban.bulkDeleteDone', { count: r.deleted }));
      },
      error: (e) => {
        this.busy.set(false);
        if ((e?.status ?? 0) > 0 && e.status < 500) this.toasts.danger(this.translate.instant('kanban.bulkDeleteError'));
      }
    });
  }

  /** Applies the picked priority, then the picked status, to the selection.
   *  What the server skipped stays selected. */
  async applyBulk(): Promise<void> {
    const status = this.bulkStatus();
    const priority = this.bulkPriority();
    const picked = this.selectedIds();
    let reason = '';
    if (status === 'blocked') {
      reason = (await this.dialogs.prompt({
        label: this.translate.instant('kanban.blockedReasonBulkPrompt'),
        multiline: true,
        confirmLabel: this.translate.instant('task.status.blocked'),
      }) ?? '').trim();
      if (!reason) return;
    }
    const left = (test: (t: TaskSummary) => boolean) => picked.filter((id) => {
      const t = this.tasks.byId(id);
      return !!t && test(t);
    });
    this.busy.set(true);
    try {
      let skipped = new Set<string>();
      if (priority) {
        const ids = left((t) => t.priority !== priority);
        const res = ids.length ? await firstValueFrom(this.tasks.bulkPriority(ids, priority)) : null;
        this.reportBulk(res);
        skipped = new Set(left((t) => t.priority !== priority));
      }
      if (status) {
        const ids = left((t) => t.status !== status);
        const res = ids.length ? await firstValueFrom(this.tasks.bulkMove(ids, status, reason)) : null;
        this.reportBulk(res);
        skipped = new Set([...skipped, ...left((t) => t.status !== status)]);
      }
      this._selected.update((cur) => new Set([...cur].filter((id) => skipped.has(id) || !picked.includes(id))));
      this.bulkStatus.set('');
      this.bulkPriority.set('');
    } catch (e) {
      this.toastError(e);
    } finally {
      this.busy.set(false);
    }
  }

  private reportBulk(r: { updated: number; skipped: number } | null): void {
    if (!r) this.toasts.show(this.translate.instant('kanban.bulkNothing'));
    else if (r.skipped > 0) this.toasts.warning(this.translate.instant('kanban.bulkSkipped', r), { duration: 8000 });
    else this.toasts.success(this.translate.instant('kanban.bulkDone', { count: r.updated }));
  }
}
