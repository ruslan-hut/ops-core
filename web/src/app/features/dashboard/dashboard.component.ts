import { Component, ElementRef, OnInit, computed, effect, inject, signal } from '@angular/core';
import { DatePipe, PercentPipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { DashboardStore } from '../../state/dashboard.store';
import { OrgStore } from '../../state/org.store';
import { TasksStore } from '../../state/tasks.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { awaitsSignOffBy } from '../../shared/task-mine';
import { WorkTeamStore, bindWorkScope, effectiveWorkScope, taskInTeam, taskInWorkScope, workScopeOptions } from '../work/work-scope';
import { deadlineSlippers, effectiveMoves } from '../../shared/deadline-moves';
import { SlippersComponent } from './slippers.component';
import { DashboardDrillComponent } from './dashboard-drill.component';
import { DrillKind, drillCounts, drillTasks } from './dashboard-drill';
import { BpCandidate, TaskSummary } from '../../shared/models';
import { TaskPanelComponent } from '../kanban/task-panel.component';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SegComponent } from '../../../ui/primitives/seg.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { scrollIntoView } from '../../../ui/scroll';
import { overdueForDoer } from '../../shared/task-overdue';

/** One row in the "Needs you now" queue — a category of personal,
 *  actionable tasks ranked by urgency. */
/** A task moved this many times shows in "Needs your attention". */
const SLIPPING_MOVES = 3;

interface NextAction {
  kind: 'overdue' | 'blocked' | 'review' | 'checkin' | 'slipping';
  icon: string;
  tasks: TaskSummary[];
}

const CHECKIN_STALE_MS = 3 * 86_400_000;

@Component({
  selector: 'op-dashboard',
  standalone: true,
  imports: [
    SegComponent,
    DatePipe, PercentPipe, RouterLink, TranslateModule,
    TaskPanelComponent, SlippersComponent, DashboardDrillComponent,
    CardComponent, SectionComponent, ChipComponent, IconComponent, EyebrowComponent, ButtonComponent
  ],
  template: `
    <div class="dash">
      <header class="dash__head">
        <div>
          <ds-eyebrow domain="overview" />
          <h1 class="ds-h1 dash__title">{{ 'dashboard.title' | translate }}</h1>
        </div>
      </header>

      <!-- ===== Needs you now — the workflow guide ("what's next") ===== -->
      @if (tasks.tasks().length > 0) {
        <ds-section [heading]="'dashboard.next.title' | translate">
          @if (nextActions().length === 0) {
            <p class="dash__next-clear">
              <ds-icon name="task_alt" [size]="20" />
              <span>{{ 'dashboard.next.allClear' | translate }}</span>
            </p>
          } @else {
            <ul class="dash__next-list">
              @for (a of nextActions(); track a.kind) {
                <li>
                  <button type="button" class="dash__next-row" [attr.data-tone]="a.kind"
                          [title]="'dashboard.next.' + a.kind + 'Hint' | translate"
                          (click)="open(a.tasks[0].id)">
                    <span class="dash__next-badge"><ds-icon [name]="a.icon" [size]="18" /></span>
                    <span class="dash__next-main">
                      <span class="dash__next-label">
                        {{ 'dashboard.next.' + a.kind | translate: { count: a.tasks.length } }}
                      </span>
                      <span class="dash__next-sub">{{ a.tasks[0].title }}</span>
                    </span>
                    <span class="dash__next-go">
                      @if (a.tasks.length > 1) {
                        <span class="dash__next-more ds-tabular">
                          {{ 'dashboard.next.more' | translate: { count: a.tasks.length - 1 } }}
                        </span>
                      }
                      <ds-icon name="arrow_forward" [size]="18" />
                    </span>
                  </button>
                </li>
              }
            </ul>
          }
        </ds-section>
      }

      <!-- Below the personal queue on purpose: the lens drives what follows. -->
      <ds-seg class="dash__scope"
              [inline]="true"
              iconOnly="mobile"
              [options]="scopeOptions()"
              [value]="scope()"
              [ariaLabel]="'kanban.scope.label' | translate"
              (change)="setScope($event)" />

      <!-- Who keeps moving deadlines, in the lens above. -->
      @if (slippers().length > 0) {
        <ds-section [heading]="'dashboard.slippers.title' | translate">
          <op-slippers [rows]="slippers()" (openTask)="open($event)" />
        </ds-section>
      }

      @if (store.loading() && !store.data()) {
        <p class="ds-body-sm dash__loading">{{ 'common.loading' | translate }}</p>
      } @else if (store.error() && !store.data()) {
        <ds-card padding="md">
          <div class="dash__error" role="alert">
            <ds-icon name="error" [size]="32" />
            <span>{{ 'common.error' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'common.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      }

      @if (store.data(); as d) {
        <!-- Metric tiles: each opens into the tasks behind it. Counted from
             the loaded tasks in the lens (dashboard-drill.ts), so the number
             and the list can't disagree. -->
        @let c = counts();
        <div class="dash__metrics">
          @for (tile of tiles; track tile.key) {
            <!-- The surface is <ds-card interactive>; the button is what gets
                 pressed. Two tiles open the same list (the rate and done), so
                 what is open is the tile's key, not its drill kind. -->
            <ds-card padding="none" [interactive]="true">
              <button type="button" class="dash__tile" [class.dash__tile--on]="openTile() === tile.key"
                      [attr.aria-expanded]="openTile() === tile.key" (click)="toggleTile(tile.key)">
                <span class="ds-caption dash__tile-label">{{ tile.label | translate }}</span>
                <span class="ds-metric dash__metric-value"
                      [class.dash__metric-value--good]="tile.tone === 'good'"
                      [class.dash__metric-value--bad]="tile.tone === 'bad' && c[tile.drill] > 0"
                      [class.dash__metric-value--warn]="tile.tone === 'warn' && c[tile.drill] > 0"
                      [class.dash__metric-value--muted]="tile.tone !== 'good' && tile.tone !== 'plain' && c[tile.drill] === 0">
                  @if (tile.key === 'completionRate') { {{ completion() | percent:'1.0-0' }} } @else { {{ c[tile.drill] }} }
                </span>
                <ds-icon class="dash__tile-caret" [name]="openTile() === tile.key ? 'expand_less' : 'expand_more'" [size]="16" />
              </button>
            </ds-card>
          }
        </div>
        @if (tasks.capped()) {
          <p class="dash__capped ds-hint">{{ 'dashboard.metrics.capped' | translate }}</p>
        }
        @if (drill(); as k) {
          <op-dashboard-drill [kind]="k" [tasks]="drillList()" [scope]="scope()"
                              (openTask)="open($event)" (closed)="openTile.set(null)" />
        }

        <div class="dash__body">
          <!-- Upcoming deadlines -->
          <ds-section [heading]="'dashboard.sections.upcomingDeadlines' | translate">
            <ds-card>
              @if (d.upcomingDeadlines.length === 0) {
                <p class="dash__empty">
                  <ds-icon name="event_available" [size]="32" />
                  <span>{{ 'dashboard.empty.deadlines' | translate }}</span>
                </p>
              } @else {
                <ul class="dash__list">
                  @for (t of d.upcomingDeadlines; track t.id) {
                    <li>
                      <button (click)="open(t.id)" class="dash__list-row">
                        <ds-chip variant="priority" [token]="t.priority" size="sm">
                          {{ ('task.priority.' + t.priority) | translate }}
                        </ds-chip>
                        <div class="dash__list-main">
                          <div class="dash__list-title">{{ t.title }}</div>
                          @if (t.unitId) {
                            <div class="dash__list-meta">{{ org.pathOf(t.unitId!) }}</div>
                          }
                        </div>
                        <div class="dash__list-deadline ds-tabular"
                             [class.dash__list-deadline--bad]="isOverdue(t)">
                          {{ t.deadline | date:'d MMM, HH:mm' }}
                        </div>
                      </button>
                    </li>
                  }
                </ul>
              }
            </ds-card>
          </ds-section>

          <!-- BPs needing review (Phase C) -->
          <ds-section [heading]="'dashboard.sections.needsReview' | translate">
            <ds-card>
              @if (d.bpsNeedingReview.length === 0) {
                <p class="dash__empty">
                  <ds-icon name="event_available" [size]="32" />
                  <span>{{ 'dashboard.empty.needsReview' | translate }}</span>
                </p>
              } @else {
                <ul class="dash__list">
                  @for (b of d.bpsNeedingReview; track b.id) {
                    <li>
                      <a [routerLink]="['/bp']" class="dash__list-row">
                        <ds-icon name="event_upcoming" [size]="20" class="dash__bp-icon" />
                        <div class="dash__list-main">
                          <div class="dash__list-title">{{ b.title }}</div>
                          @if (b.macroProcess) {
                            <div class="dash__list-meta">{{ b.macroProcess }}</div>
                          }
                        </div>
                        <div class="dash__list-deadline ds-tabular dash__list-deadline--bad">
                          @if (b.nextReviewAt) {
                            {{ 'dashboard.review.overdueBy' | translate: { days: daysSince(b.nextReviewAt) } }}
                          }
                        </div>
                      </a>
                    </li>
                  }
                </ul>
              }
            </ds-card>
          </ds-section>

          <!-- BP candidates (Phase L4) — admin/manager only -->
          @if (d.bpCandidates.length > 0) {
            <ds-section [heading]="'dashboard.sections.bpCandidates' | translate">
              <ds-card>
                <ul class="dash__list">
                  @for (c of d.bpCandidates; track c.id) {
                    <li>
                      <div class="dash__list-row">
                        <ds-icon name="lightbulb" [size]="20" class="dash__bp-icon dash__bp-icon--hint" />
                        <div class="dash__list-main">
                          <div class="dash__list-title">
                            {{ 'dashboard.candidate.title' | translate: { keywords: c.triggerKeywords.join(', ') } }}
                          </div>
                          <div class="dash__list-meta">
                            {{ 'dashboard.candidate.subtitle' | translate: { count: c.sampleTaskIds.length, owner: candidateOwner(c) } }}
                          </div>
                        </div>
                        <div class="dash__candidate-actions">
                          <a [routerLink]="['/bp']" [queryParams]="{ fromCandidate: c.id }"
                             class="dash__candidate-cta">
                            {{ 'dashboard.candidate.create' | translate }}
                          </a>
                          <button type="button" class="dash__candidate-dismiss"
                                  [attr.aria-label]="'dashboard.candidate.dismiss' | translate"
                                  [disabled]="dismissingId() === c.id"
                                  (click)="dismissCandidate(c.id)">
                            <ds-icon name="close" [size]="14" />
                          </button>
                        </div>
                      </div>
                    </li>
                  }
                </ul>
              </ds-card>
            </ds-section>
          }

          <!-- Recent learnings (Phase L3) -->
          @if (d.recentLearnings.length > 0) {
            <ds-section [heading]="'dashboard.sections.learnings' | translate">
              <ds-card>
                <ul class="dash__list">
                  @for (l of d.recentLearnings; track l.taskId) {
                    <li>
                      <div class="dash__list-row">
                        <ds-icon name="school" [size]="20" class="dash__bp-icon" />
                        <div class="dash__list-main">
                          <div class="dash__list-title">{{ l.taskTitle }}</div>
                          <div class="dash__list-meta">{{ l.note }}</div>
                        </div>
                        <div class="dash__list-deadline ds-tabular">{{ l.at | date:'d MMM' }}</div>
                      </div>
                    </li>
                  }
                </ul>
              </ds-card>
            </ds-section>
          }

          <!-- By department -->
          <ds-section [heading]="'dashboard.sections.byUnit' | translate">
            <ds-card padding="none">
              @if (d.byUnit.length === 0) {
                <p class="dash__empty">
                  <ds-icon name="group_off" [size]="32" />
                  <span>{{ 'common.noData' | translate }}</span>
                </p>
              } @else {
                <table class="dash__table dash__desktop-only">
                  <thead>
                    <tr>
                      <th>{{ 'dashboard.fields.unit' | translate }}</th>
                      <th class="dash__table-num">{{ 'dashboard.metrics.open' | translate }}</th>
                      <th class="dash__table-num">{{ 'dashboard.metrics.done' | translate }}</th>
                      <th class="dash__table-num">{{ 'dashboard.metrics.overdue' | translate }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (r of d.byUnit; track r.unitId) {
                      <tr>
                        <td class="dash__table-role">{{ unitLabel(r.unitId) }}</td>
                        <td class="dash__table-num ds-tabular">{{ r.open }}</td>
                        <td class="dash__table-num ds-tabular dash__table-good">{{ r.done }}</td>
                        <td class="dash__table-num ds-tabular"
                            [class.dash__table-bad]="r.overdue > 0"
                            [class.dash__table-muted]="r.overdue === 0">
                          {{ r.overdue }}
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
                <ul class="dash__role-list dash__mobile-only">
                  @for (r of d.byUnit; track r.unitId) {
                    <li class="dash__role-row">
                      <div class="dash__role-name">{{ unitLabel(r.unitId) }}</div>
                      <div class="dash__role-stats">
                        <div class="dash__role-stat">
                          <span class="ds-caption">{{ 'dashboard.metrics.open' | translate }}</span>
                          <span class="ds-tabular">{{ r.open }}</span>
                        </div>
                        <div class="dash__role-stat">
                          <span class="ds-caption">{{ 'dashboard.metrics.done' | translate }}</span>
                          <span class="ds-tabular dash__table-good">{{ r.done }}</span>
                        </div>
                        <div class="dash__role-stat">
                          <span class="ds-caption">{{ 'dashboard.metrics.overdue' | translate }}</span>
                          <span class="ds-tabular"
                                [class.dash__table-bad]="r.overdue > 0"
                                [class.dash__table-muted]="r.overdue === 0">{{ r.overdue }}</span>
                        </div>
                      </div>
                    </li>
                  }
                </ul>
              }
            </ds-card>
          </ds-section>
        </div>
      }

      @if (openTaskId()) {
        <op-task-panel [taskId]="openTaskId()!" (close)="panel.close()" />
      }
    </div>
  `,
  styles: [`
    .dash {
      padding: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 1.5rem;
      max-width: 1400px; width: 100%; margin-inline: auto;
    }
    @media (min-width: 768px) { .dash { padding: 2rem; } }
    .dash__head { display: flex; align-items: center; justify-content: space-between; }
    .dash__title { margin: 0.125rem 0 0; }
    .dash__loading { color: var(--text-muted); }
    .dash__error {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 1rem; color: var(--text-muted); text-align: center;
    }

    /* ----- Needs you now ----- */
    .dash__next-clear {
      display: flex; align-items: center; gap: 0.5rem;
      margin: 0;
      color: var(--status-done-fg);
      font-size: 0.8125rem;
    }
    .dash__next-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.375rem; }
    .dash__next-row {
      display: flex; align-items: center; gap: 0.75rem;
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: var(--surface-raised);
      border: none;
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-card);
      cursor: pointer;
      text-align: left;
      transition: background var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease),
                  transform var(--motion-fast) var(--motion-ease);
    }
    .dash__next-row:hover { background: var(--surface-raised-hover); box-shadow: var(--shadow-card-hover); transform: translateX(2px); }
    .dash__next-badge {
      display: inline-flex; align-items: center; justify-content: center;
      width: 30px; height: 30px; flex-shrink: 0;
      border-radius: var(--radius-md);
    }
    /* Per-category tone — drawn from the status palette so it tracks both themes. */
    .dash__next-row[data-tone="overdue"] { border-left: 3px solid var(--status-blocked-fg); }
    .dash__next-row[data-tone="overdue"] .dash__next-badge { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .dash__next-row[data-tone="blocked"] { border-left: 3px solid var(--priority-high-fg); }
    .dash__next-row[data-tone="blocked"] .dash__next-badge { background: var(--priority-high-bg); color: var(--priority-high-fg); }
    .dash__next-row[data-tone="review"] { border-left: 3px solid var(--status-review-fg); }
    .dash__next-row[data-tone="review"] .dash__next-badge { background: var(--status-review-bg); color: var(--status-review-fg); }
    .dash__next-row[data-tone="checkin"] { border-left: 3px solid var(--status-in-progress-fg); }
    .dash__next-row[data-tone="checkin"] .dash__next-badge { background: var(--status-in-progress-bg); color: var(--status-in-progress-fg); }
    .dash__next-row[data-tone="slipping"] { border-left: 3px solid var(--status-blocked-fg); }
    .dash__next-row[data-tone="slipping"] .dash__next-badge { background: var(--status-review-bg); color: var(--status-review-fg); }
    .dash__next-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 0.0625rem; }
    .dash__next-label {
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.9375rem; color: var(--text-primary);
    }
    .dash__next-sub {
      font-size: 0.75rem; color: var(--text-muted);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .dash__next-go { display: inline-flex; align-items: center; gap: 0.5rem; flex-shrink: 0; color: var(--text-muted); }
    .dash__next-more { font-size: 0.6875rem; color: var(--text-muted); }

    .dash__scope { align-self: flex-start; max-width: 100%; }

    /* ----- Metrics ----- */
    .dash__capped { margin: 0.25rem 0 0; }
    .dash__metrics {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 0.75rem;
    }
    @media (min-width: 768px)  { .dash__metrics { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
    @media (min-width: 1280px) { .dash__metrics { grid-template-columns: repeat(7, minmax(0, 1fr)); } }
    /* The card carries the surface and the hover; the button is the press
       target and fills it, so the whole tile is clickable. */
    .dash__tile {
      position: relative; width: 100%; height: 100%;
      display: flex; flex-direction: column; align-items: flex-start; gap: 0;
      padding: 0.75rem; text-align: left; font: inherit; color: inherit; cursor: pointer;
      background: none; border: none; border-radius: var(--radius-md);
    }
    .dash__tile:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    @media (min-width: 768px) { .dash__tile { padding: 1rem; } }
    .dash__tile--on { box-shadow: inset 0 0 0 2px var(--accent); }
    /* Room for the caret, so a two-word label can't run under it. */
    .dash__tile-label { padding-right: 1.25rem; }
    .dash__tile-caret { position: absolute; top: 0.75rem; right: 0.75rem; color: var(--text-muted); }
    .dash__tile--on .dash__tile-caret { color: var(--accent); }
    .dash__metric-value {
      margin-top: 0.5rem;
      color: var(--text-primary);
    }
    .dash__metric-value--good  { color: var(--status-done-fg); }
    .dash__metric-value--bad   { color: var(--status-blocked-fg); }
    .dash__metric-value--warn  { color: var(--status-review-fg); }
    .dash__metric-value--muted { color: var(--text-muted); }

    /* ----- Body grid ----- */
    /* minmax(0, 1fr): a bare 1fr keeps an auto minimum, so a nowrap list
       title would widen the track past the viewport instead of ellipsizing. */
    .dash__body {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 1.5rem;
    }
    @media (min-width: 1024px) { .dash__body { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }

    /* ----- List ----- */
    .dash__empty {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 0.5rem;
      padding: 2rem 1rem;
      color: var(--text-muted);
      font-size: 0.8125rem;
    }
    .dash__list {
      list-style: none;
      margin: 0;
      padding: 0;
      display: flex;
      flex-direction: column;
    }
    .dash__list li + li { border-top: 1px solid var(--border-subtle); }
    .dash__list-row {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      width: 100%;
      padding: 0.625rem 0;
      background: transparent;
      border: none;
      cursor: pointer;
      text-align: left;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .dash__list-row:hover { background: var(--surface-sunken); }
    a.dash__list-row { text-decoration: none; color: inherit; }
    .dash__bp-icon { color: var(--status-review-fg); flex-shrink: 0; }
    .dash__bp-icon--hint { color: var(--accent); }
    .dash__candidate-actions {
      display: flex; align-items: center; gap: 0.5rem; flex-shrink: 0;
    }
    .dash__candidate-cta {
      font-size: 0.75rem; font-weight: 500;
      color: var(--accent);
      text-decoration: none;
      padding: 0.25rem 0.625rem;
      border: 1px solid var(--accent);
      border-radius: var(--radius-pill);
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .dash__candidate-cta:hover { background: var(--accent-soft); }
    .dash__candidate-dismiss {
      background: none; border: none; cursor: pointer;
      color: var(--text-muted); padding: 0.25rem;
      border-radius: var(--radius-sm);
      display: inline-flex; align-items: center;
    }
    .dash__candidate-dismiss:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .dash__candidate-dismiss:disabled { opacity: 0.5; cursor: progress; }
    .dash__list-main { flex: 1; min-width: 0; }
    .dash__list-title {
      font-size: 0.8125rem;
      font-weight: 500;
      color: var(--text-primary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .dash__list-meta { font-size: 0.6875rem; color: var(--text-muted); }
    .dash__list-deadline {
      font-size: 0.6875rem;
      color: var(--text-muted);
      white-space: nowrap;
      flex-shrink: 0;
    }
    .dash__list-deadline--bad {
      color: var(--status-blocked-fg);
      font-weight: 500;
    }

    /* ----- Table ----- */
    .dash__table {
      width: 100%;
      border-collapse: collapse;
      font-size: 0.8125rem;
    }
    .dash__table thead th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.6875rem;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
    }
    .dash__table tbody td {
      padding: 0.5rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .dash__table tbody tr:last-child td { border-bottom: none; }
    .dash__table-role { color: var(--text-primary); font-weight: 500; }
    .dash__table-num  { text-align: right; }
    .dash__table-good { color: var(--status-done-fg); }
    .dash__table-bad  { color: var(--status-blocked-fg); font-weight: 500; }
    .dash__table-muted{ color: var(--text-muted); }

    .dash__desktop-only { display: none; }
    .dash__mobile-only { display: block; }
    @media (min-width: 768px) {
      .dash__desktop-only { display: table; }
      .dash__mobile-only { display: none; }
    }
    .dash__role-list { list-style: none; padding: 0; margin: 0; }
    .dash__role-row {
      display: flex; flex-direction: column; gap: 0.375rem;
      padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .dash__role-row:last-child { border-bottom: none; }
    .dash__role-name {
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.875rem; color: var(--text-primary);
    }
    .dash__role-stats { display: flex; gap: 1.25rem; }
    .dash__role-stat { display: flex; flex-direction: column; gap: 0.125rem; }
    .dash__role-stat span:last-child { font-size: 0.875rem; font-weight: 500; }

    /* List rows: condense deadline/title on tiny screens */
    @media (max-width: 480px) {
      .dash__list-title { white-space: normal; }
      .dash__list-row { gap: 0.5rem; padding: 0.625rem 0; }
    }
  `]
})
export class DashboardComponent implements OnInit {
  readonly store = inject(DashboardStore);
  /** Public: the template resolves unit ids to department names through it. */
  readonly org = inject(OrgStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  readonly tasks = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly users = inject(UsersStore);
  readonly panel = taskPanelUrlState();
  readonly openTaskId = this.panel.openTaskId;

  private readonly workScope = bindWorkScope();
  protected readonly setScope = this.workScope.set;
  private readonly workTeam = inject(WorkTeamStore);
  private readonly canTeam = computed(() => this.workTeam.has());
  protected readonly scope = computed(() => effectiveWorkScope(this.workScope.scope(), this.canTeam()));
  protected readonly scopeOptions = computed(() => workScopeOptions(this.translate, this.canTeam()));

  constructor() {
    effect((onCleanup) => {
      const sub = this.store.load(this.scope()).subscribe({ error: () => {} });
      onCleanup(() => sub.unsubscribe());
    });
  }

  /** Personal "what's next" queue, derived from the loaded task list +
   *  who I am. Ordered by urgency: overdue → blocked → awaiting my review
   *  → check-in due. Each row links to the single most urgent task so one
   *  click lands the user on the actual next thing to do. */
  readonly nextActions = computed<NextAction[]>(() => {
    const me = (this.session.user()?.email ?? '').toLowerCase();
    if (!me) return [];
    const now = Date.now();

    const responsibleForMe = (t: TaskSummary) =>
      t.responsible?.some((p) => p.email.toLowerCase() === me) ?? false;
    const mine = (t: TaskSummary) => responsibleForMe(t) || t.createdBy?.toLowerCase() === me;
    const open = (t: TaskSummary) => t.status !== 'closed' && t.status !== 'archived';
    const byDeadline = (a: TaskSummary, b: TaskSummary) =>
      (a.deadline ? new Date(a.deadline).getTime() : Infinity) -
      (b.deadline ? new Date(b.deadline).getTime() : Infinity);

    const all = this.tasks.tasks();

    const overdue = all
      .filter((t) => responsibleForMe(t) && overdueForDoer(t, now))
      .sort(byDeadline);

    const blocked = all
      .filter((t) => t.status === 'blocked' && mine(t))
      .sort(byDeadline);

    const review = all
      .filter((t) => awaitsSignOffBy(t, me))
      .sort(byDeadline);

    const checkin = all
      .filter((t) => t.status === 'in_progress' && responsibleForMe(t) && this.checkinStale(t, now))
      .sort(byDeadline);

    // Open tasks whose deadline has moved SLIPPING_MOVES+ times: mine, and
    // for a chief, the team's — the third postponement is a conversation.
    const team = this.teamSet();
    const moved = (t: TaskSummary) => effectiveMoves(t.deadlineChanges).length;
    const slipping = all
      .filter((t) => open(t) && (responsibleForMe(t) || taskInTeam(t, team)) && moved(t) >= SLIPPING_MOVES)
      .sort((a, b) => moved(b) - moved(a));

    return ([
      { kind: 'overdue', icon: 'event_busy',      tasks: overdue },
      { kind: 'blocked', icon: 'block',           tasks: blocked },
      { kind: 'review',  icon: 'rate_review',     tasks: review },
      { kind: 'checkin', icon: 'pending_actions', tasks: checkin },
      { kind: 'slipping', icon: 'event_repeat',   tasks: slipping },
    ] as NextAction[]).filter((a) => a.tasks.length > 0);
  });

  /** The tiles, in reading order. Completion rate opens the done list. */
  protected readonly tiles: { key: string; label: string; drill: DrillKind; tone: 'plain' | 'good' | 'bad' | 'warn' }[] = [
    { key: 'total', label: 'dashboard.metrics.total', drill: 'total', tone: 'plain' },
    { key: 'completionRate', label: 'dashboard.metrics.completionRate', drill: 'done', tone: 'good' },
    { key: 'done', label: 'dashboard.metrics.done', drill: 'done', tone: 'good' },
    { key: 'overdue', label: 'dashboard.metrics.overdue', drill: 'overdue', tone: 'bad' },
    { key: 'blocked', label: 'dashboard.metrics.blocked', drill: 'blocked', tone: 'bad' },
    { key: 'review', label: 'dashboard.metrics.inReview', drill: 'review', tone: 'warn' },
    { key: 'moved', label: 'dashboard.metrics.moved', drill: 'moved', tone: 'warn' },
  ];

  /** The tasks in the lens — what the tiles count and open into. */
  private readonly lensTasks = computed(() => {
    const me = (this.session.user()?.email ?? '').toLowerCase();
    const s = this.scope();
    const team = this.teamSet();
    return this.tasks.tasks().filter((t) => taskInWorkScope(t, s, me, team));
  });
  protected readonly counts = computed(() => drillCounts(this.lensTasks(), Date.now()));
  protected readonly completion = computed(() => {
    const c = this.counts();
    return c.total ? c.done / c.total : 0;
  });

  /** The open tile's key, or none — the key rather than the drill kind,
   *  because the rate and done tiles open the same list. */
  protected readonly openTile = signal<string | null>(null);
  protected readonly drill = computed<DrillKind | null>(() =>
    this.tiles.find((t) => t.key === this.openTile())?.drill ?? null);
  protected readonly drillList = computed(() => {
    const k = this.drill();
    return k ? drillTasks(this.lensTasks(), k, Date.now()) : [];
  });
  private readonly host = inject(ElementRef<HTMLElement>);
  protected toggleTile(key: string): void {
    const next = this.openTile() === key ? null : key;
    this.openTile.set(next);
    // On a phone the list opens below seven stacked tiles: bring it into view.
    if (next) {
      setTimeout(() => {
        scrollIntoView((this.host.nativeElement as HTMLElement).querySelector('op-dashboard-drill'));
      });
    }
  }

  /** The caller's own unit and its people — the "My team" lens. */
  private readonly teamSet = this.workTeam.team;

  /** Who keeps moving deadlines, over the tasks in the lens. On "Mine" only
   *  the caller's own record — a watched task's assignee isn't theirs to see
   *  here. */
  protected readonly slippers = computed(() => {
    const me = (this.session.user()?.email ?? '').toLowerCase();
    const s = this.scope();
    const inLens = this.tasks.tasks().filter((t) => taskInWorkScope(t, s, me, this.teamSet()));
    const rows = deadlineSlippers(inLens, Date.now());
    return s === 'mine' || s === 'doing' ? rows.filter((r) => r.email === me) : rows;
  });

  /** A department name for a bucket id, or the "unassigned" label for the
   *  empty bucket — work that has no owning department at all. */
  unitLabel(unitId: string): string {
    return unitId ? this.org.pathOf(unitId) : this.translate.instant('analytics.unassignedUnit');
  }

  /** The suggested owning department, by name. Em dash when the cluster spans
   *  no single unit — the hint is still worth showing without an owner. */
  candidateOwner(c: BpCandidate): string {
    return c.suggestedUnitId ? this.org.pathOf(c.suggestedUnitId) : '—';
  }

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe();
    if (this.tasks.tasks().length === 0) this.tasks.load().subscribe();
    if (this.users.myTeam().length === 0) {
      this.users.loadMyTeam().subscribe({ error: () => {/* no team lens */} });
    }
  }

  /** True when an in-progress task hasn't had a check-in within the
   *  staleness window (falls back to creation time when never checked in). */
  private checkinStale(t: TaskSummary, now: number): boolean {
    const last = new Date(t.lastCheckinAt ?? t.createdAt).getTime();
    return now - last > CHECKIN_STALE_MS;
  }

  open(id: string): void { this.panel.open(id); }

  /** Candidate whose dismiss is in flight — disables its button so a
   *  double click doesn't post twice. */
  readonly dismissingId = signal<string | null>(null);

  dismissCandidate(id: string): void {
    if (this.dismissingId()) return;
    this.dismissingId.set(id);
    this.store.dismissCandidate(id).subscribe({
      next: () => this.dismissingId.set(null),
      error: () => {
        this.dismissingId.set(null);
        this.toast.danger(this.translate.instant('common.error'));
      },
    });
  }

  reload(): void { this.store.load().subscribe({ error: () => {} }); }

  isOverdue(t: TaskSummary): boolean {
    return overdueForDoer(t);
  }

  /** Whole days elapsed since the given ISO timestamp; floors to 0. */
  daysSince(iso: string): number {
    const ms = Date.now() - new Date(iso).getTime();
    return Math.max(0, Math.floor(ms / 86_400_000));
  }
}
