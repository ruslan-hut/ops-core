import { Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { DatePipe, DecimalPipe, PercentPipe } from '@angular/common';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { AnalyticsStore, CockpitTaskBrief, PersonAcceptance, PersonProfile } from '../../state/analytics.store';
import { VacationsStore } from '../../state/vacations.store';
import { VacationRequest, isClosedStatus } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ToggleChipComponent } from '../../../ui/primitives/toggle-chip.component';
import { forkJoin } from 'rxjs';
import { overdueForDoer } from '../../shared/task-overdue';
import { PagedTasks } from '../../shared/paged-tasks';

/**
 * Drill-down profile for one person — clicked from /analytics workload
 * or performance rows. Renders header (identity), workload tile,
 * performance tile (with window switcher), open tasks list, recent
 * closures, active escalations.
 *
 * Server-side visibility uses auth.CanViewPerson — a 404 means either
 * "doesn't exist" or "you can't see them"; the UI renders the same
 * empty state in both cases (no information leak).
 */
@Component({
  selector: 'op-person-detail',
  standalone: true,
  imports: [
    DatePipe, DecimalPipe, PercentPipe, RouterLink, TranslateModule,
    CardComponent, SectionComponent, ChipComponent, IconComponent, ButtonComponent, ToggleChipComponent,
  ],
  template: `
<div class="ppl">
  <header class="ppl__head">
    <a [routerLink]="back.link" class="ppl__back">
      <ds-icon name="arrow_back" [size]="18" />
      <span>{{ back.labelKey | translate }}</span>
    </a>

    @if (profile(); as p) {
      <div class="ppl__id">
        <h1 class="ds-h1 ppl__name">{{ p.name || p.email }}</h1>
        @if (p.position) {
          <div class="ds-caption ppl__pos">{{ p.position }}</div>
        }
        <div class="ppl__id-meta">
          @if (p.managerName || p.managerEmail) {
            <span class="ds-caption ppl__manager">
              <ds-icon name="supervisor_account" [size]="14" />
              <span>{{ 'people.manager' | translate }}: {{ p.managerName || p.managerEmail }}</span>
            </span>
          }
          @if (p.hireDate) {
            <span class="ds-caption ppl__hire">
              <ds-icon name="badge" [size]="14" />
              <span>{{ 'people.hired' | translate }}: {{ p.hireDate | date:'mediumDate' }}</span>
            </span>
          }
        </div>
      </div>
    }
  </header>

  @if (loading()) {
    <p class="ppl__muted">{{ 'common.loading' | translate }}</p>
  } @else if (notFound()) {
    <ds-card padding="md">
      <p class="ppl__empty">
        <ds-icon name="person_off" [size]="32" />
        <span>{{ 'people.notFound' | translate }}</span>
      </p>
    </ds-card>
  } @else if (loadError()) {
    <ds-card padding="md">
      <div class="ppl__empty" role="alert">
        <ds-icon name="error" [size]="32" />
        <span>{{ 'common.error' | translate }}</span>
        <ds-button variant="secondary" size="sm" (click)="reload()">
          <ds-icon ds-button-leading name="refresh" [size]="16" />
          {{ 'common.retry' | translate }}
        </ds-button>
      </div>
    </ds-card>
  } @else {
    @if (profile(); as p) {
    <div class="ppl__layout">
      <!-- Workload tile -->
      <ds-section [heading]="'people.workload' | translate">
        <ds-card padding="md">
          <div class="ppl__counts">
            <div class="ppl__count">
              <div class="ds-metric ds-tabular">{{ p.workload.openCount }}</div>
              <div class="ds-caption">{{ 'analytics.workload.open' | translate }}</div>
            </div>
            <div class="ppl__count" [class.ppl__count--bad]="p.workload.overdueCount > 0">
              <div class="ds-metric ds-tabular">{{ p.workload.overdueCount }}</div>
              <div class="ds-caption">{{ 'analytics.workload.overdue' | translate }}</div>
            </div>
            <div class="ppl__count" [class.ppl__count--warn]="p.workload.dueThisWeek > 0">
              <div class="ds-metric ds-tabular">{{ p.workload.dueThisWeek }}</div>
              <div class="ds-caption">{{ 'analytics.workload.dueSoon' | translate }}</div>
            </div>
            <div class="ppl__count" [class.ppl__count--bad]="p.workload.criticalOpen > 0">
              <div class="ds-metric ds-tabular">{{ p.workload.criticalOpen }}</div>
              <div class="ds-caption">{{ 'analytics.workload.critical' | translate }}</div>
            </div>
            <div class="ppl__count" [class.ppl__count--warn]="p.workload.blockedOpen > 0">
              <div class="ds-metric ds-tabular">{{ p.workload.blockedOpen }}</div>
              <div class="ds-caption">{{ 'analytics.workload.blocked' | translate }}</div>
            </div>
          </div>
        </ds-card>
      </ds-section>

      <!-- Performance tile w/ window switcher -->
      <ds-section [heading]="'people.performance' | translate">
        <ds-card padding="md">
          <div class="ppl__perf-head">
            <div class="ppl__windows" role="radiogroup">
              @for (w of windows; track w) {
                <button type="button" role="radio"
                        [attr.aria-checked]="window() === w"
                        class="ppl__window"
                        [class.ppl__window--active]="window() === w"
                        (click)="setWindow(w)">
                  {{ 'people.windows.' + w | translate }}
                </button>
              }
            </div>
            <span class="ds-caption">{{ 'analytics.performance.window' | translate: { days: p.windowDays } }}</span>
          </div>
          <div class="ppl__perf-grid">
            <div class="ppl__perf-cell">
              <div class="ds-caption">{{ 'analytics.performance.col.completed' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ p.performance.completed }}</div>
            </div>
            <div class="ppl__perf-cell"
                 [class.ppl__perf-cell--good]="p.performance.sampleSize > 0 && p.performance.onTimeRate >= 0.9"
                 [class.ppl__perf-cell--warn]="p.performance.sampleSize > 0 && p.performance.onTimeRate < 0.9 && p.performance.onTimeRate >= 0.7"
                 [class.ppl__perf-cell--bad]="p.performance.sampleSize > 0 && p.performance.onTimeRate < 0.7">
              <div class="ds-caption">{{ 'analytics.performance.col.onTime' | translate }}</div>
              <div class="ds-metric ds-tabular">
                @if (p.performance.sampleSize === 0) { — }
                @else { {{ p.performance.onTimeRate | percent:'1.0-0' }} }
              </div>
            </div>
            <div class="ppl__perf-cell">
              <div class="ds-caption">{{ 'analytics.performance.col.avgClose' | translate }}</div>
              <div class="ds-metric ds-tabular">
                @if (p.performance.sampleSize === 0) { — }
                @else {
                  {{ p.performance.avgTimeToCloseDays | number:'1.1-1' }}
                  <span class="ppl__unit">{{ 'analytics.units.daysShort' | translate }}</span>
                }
              </div>
            </div>
            <div class="ppl__perf-cell">
              <div class="ds-caption">{{ 'analytics.performance.col.escalations' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ p.performance.escalationsRaised }}</div>
            </div>
            <div class="ppl__perf-cell"
                 [class.ppl__perf-cell--bad]="p.performance.reopenedCount > 0">
              <div class="ds-caption">{{ 'analytics.performance.col.reopened' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ p.performance.reopenedCount }}</div>
            </div>
          </div>
        </ds-card>
      </ds-section>

      <!-- Handing work over and taking it: how often this person's tasks
           are accepted first time, why they come back, and how they decide
           on what is sent to them. -->
      @if (p.acceptance; as a) {
        <ds-section [heading]="'people.acceptance.title' | translate">
          <ds-card padding="md">
            <div class="ds-caption ppl__acc-sub">{{ 'people.acceptance.asAuthor' | translate }}</div>
            <div class="ppl__perf-grid">
              <div class="ppl__perf-cell">
                <div class="ds-caption">{{ 'people.acceptance.accepted' | translate }}</div>
                <div class="ds-metric ds-tabular">{{ a.asAuthor.accepted }}</div>
              </div>
              <div class="ppl__perf-cell"
                   [class.ppl__perf-cell--good]="a.asAuthor.accepted > 0 && firstPassRate(a) >= 0.9"
                   [class.ppl__perf-cell--warn]="a.asAuthor.accepted > 0 && firstPassRate(a) < 0.9 && firstPassRate(a) >= 0.7"
                   [class.ppl__perf-cell--bad]="a.asAuthor.accepted > 0 && firstPassRate(a) < 0.7">
                <div class="ds-caption">{{ 'people.acceptance.firstPass' | translate }}</div>
                <div class="ds-metric ds-tabular">
                  @if (a.asAuthor.accepted === 0) { — }
                  @else { {{ firstPassRate(a) | percent:'1.0-0' }} }
                </div>
              </div>
              <div class="ppl__perf-cell" [class.ppl__perf-cell--bad]="a.asAuthor.returns > 0">
                <div class="ds-caption">{{ 'people.acceptance.returns' | translate }}</div>
                <div class="ds-metric ds-tabular">{{ a.asAuthor.returns }}</div>
              </div>
            </div>
            @if (reasonRows(a).length > 0) {
              <ul class="ppl__acc-reasons">
                @for (r of reasonRows(a); track r.code) {
                  <li><span>{{ ('acceptance.reason.' + r.code) | translate }}</span><span class="ds-tabular">{{ r.count }}</span></li>
                }
              </ul>
            }
            <div class="ds-caption ppl__acc-sub">{{ 'people.acceptance.asDoer' | translate }}</div>
            <div class="ppl__perf-grid">
              <div class="ppl__perf-cell">
                <div class="ds-caption">{{ 'people.acceptance.took' | translate }}</div>
                <div class="ds-metric ds-tabular">{{ a.asDoer.accepted }}</div>
              </div>
              <div class="ppl__perf-cell">
                <div class="ds-caption">{{ 'people.acceptance.sentBack' | translate }}</div>
                <div class="ds-metric ds-tabular">{{ a.asDoer.returned }}</div>
              </div>
              <div class="ppl__perf-cell">
                <div class="ds-caption">{{ 'people.acceptance.decision' | translate }}</div>
                <div class="ds-metric ds-tabular">
                  @if (a.asDoer.medianDecisionHours == null) { — }
                  @else {
                    {{ a.asDoer.medianDecisionHours | number:'1.0-1' }}
                    <span class="ppl__unit">{{ 'people.acceptance.hoursShort' | translate }}</span>
                  }
                </div>
              </div>
              <div class="ppl__perf-cell" [class.ppl__perf-cell--warn]="a.asDoer.pending > 0">
                <div class="ds-caption">{{ 'people.acceptance.pending' | translate }}</div>
                <div class="ds-metric ds-tabular">{{ a.asDoer.pending }}</div>
              </div>
            </div>
          </ds-card>
        </ds-section>
      }

      <!-- Vacation × deadline conflicts — approved time off that
           collides with this person's open deadlines. Renders only
           when there's an actual collision; the data is whatever the
           viewer's role-filtered /vacation-requests returns. -->
      @if (conflicts().length > 0) {
        <ds-section [heading]="'people.vacationConflicts' | translate" class="ppl__span2">
          <ds-card padding="md">
            <p class="ds-hint ppl__conflict-hint">{{ 'people.vacationConflictsHint' | translate }}</p>
            @for (c of conflicts(); track c.vac.id) {
              <div class="ppl__conflict">
                <div class="ppl__conflict-head">
                  <ds-icon name="beach_access" [size]="16" />
                  <span class="ds-tabular">
                    {{ c.vac.startDate | date:'d MMM' }} – {{ c.vac.endDate | date:'d MMM' }}
                  </span>
                </div>
                <ul class="ppl__list">
                  @for (t of c.tasks; track t.id) {
                    <li>
                      <a class="ppl__row" [routerLink]="['/work', 'board']" [queryParams]="{ open: t.id }">
                        <ds-icon name="event_busy" [size]="16" class="ppl__row-icon ppl__row-icon--bad" />
                        <div class="ppl__row-main">
                          <div class="ppl__row-title">{{ t.title }}</div>
                        </div>
                        <span class="ppl__row-date ppl__row-date--bad ds-tabular">{{ t.deadline | date:'d MMM' }}</span>
                      </a>
                    </li>
                  }
                </ul>
              </div>
            }
          </ds-card>
        </ds-section>
      }

      <!-- Tasks: active by default; closed and archived behind a toggle. -->
      <ds-section [heading]="'people.openTasks' | translate" class="ppl__span2">
        <ds-toggle-chip ds-section-trailing
                        [pressed]="showClosed()" [count]="closed.loaded() ? closed.total() : null"
                        (pressedChange)="setShowClosed($event)">
          {{ 'people.showClosed' | translate }}
        </ds-toggle-chip>
        <ds-card>
          @if (!active.loaded()) {
            @if (active.failed()) {
              <p class="ds-hint">
                {{ 'common.error' | translate }}
                <ds-button variant="link" size="sm" (click)="active.retry()">{{ 'common.retry' | translate }}</ds-button>
              </p>
            } @else {
              <p class="ds-hint">{{ 'common.loading' | translate }}</p>
            }
          } @else if (visibleTasks().length === 0 && !closed.loading()) {
            <p class="ppl__empty">
              <ds-icon name="check_circle" [size]="28" />
              <span>{{ 'people.openTasksEmpty' | translate }}</span>
            </p>
          } @else {
            <ul class="ppl__list">
              @for (t of visibleTasks(); track t.id) {
                @if (t.id === firstClosedId()) {
                  <li class="ppl__list-sep ds-caption" role="presentation">{{ 'common.closedGroup' | translate }}</li>
                }
                <li>
                  <a class="ppl__row" [class.ppl__row--closed]="isClosed(t.status)" [routerLink]="['/work', 'board']" [queryParams]="{ open: t.id }">
                    <ds-icon [name]="taskIcon(t)" [size]="18" class="ppl__row-icon" />
                    <div class="ppl__row-main">
                      <div class="ppl__row-title">{{ t.title }}</div>
                      <div class="ppl__row-meta">
                        <ds-chip variant="status" [token]="t.status" size="sm">
                          {{ ('task.status.' + t.status) | translate }}
                        </ds-chip>
                        @if (t.priority) {
                          <ds-chip variant="priority" [token]="t.priority" size="sm">
                            {{ ('task.priority.' + t.priority) | translate }}
                          </ds-chip>
                        }
                      </div>
                    </div>
                    @if (t.doneAt) {
                      <span class="ppl__row-date ds-tabular">{{ t.doneAt | date:'mediumDate' }}</span>
                    } @else if (t.deadline) {
                      <span class="ppl__row-date ds-tabular"
                            [class.ppl__row-date--bad]="isOverdue(t)">
                        {{ t.deadline | date:'mediumDate' }}
                      </span>
                    }
                  </a>
                </li>
                @if (t.id === activeMoreAfter()) {
                  <li class="ppl__more">
                    <ds-button variant="ghost" size="sm" [disabled]="active.loading()" (click)="active.failed() ? active.retry() : active.more()">
                      {{ (active.failed() ? 'common.retry' : 'common.showMore') | translate }}
                    </ds-button>
                  </li>
                }
              }
              @if (showClosed() && (closed.hasMore() || closed.failed() || closed.loading())) {
                <li class="ppl__more">
                  @if (closed.loading()) {
                    <span class="ds-hint">{{ 'common.loading' | translate }}</span>
                  } @else {
                    <ds-button variant="ghost" size="sm" (click)="closed.failed() ? closed.retry() : closed.more()">
                      {{ (closed.failed() ? 'common.retry' : 'common.showMore') | translate }}
                    </ds-button>
                  }
                </li>
              }
            </ul>
          }
        </ds-card>
      </ds-section>

      <!-- Recent closures -->
      <ds-section [heading]="'people.recentClosures' | translate">
        <ds-card>
          @if (p.recentClosures.length === 0) {
            <p class="ppl__empty">
              <ds-icon name="history" [size]="28" />
              <span>{{ 'people.recentClosuresEmpty' | translate }}</span>
            </p>
          } @else {
            <ul class="ppl__list">
              @for (t of p.recentClosures; track t.id) {
                <li>
                  <a class="ppl__row" [routerLink]="['/work', 'board']" [queryParams]="{ open: t.id }">
                    <ds-icon name="check_circle" [size]="18" class="ppl__row-icon ppl__row-icon--good" />
                    <div class="ppl__row-main">
                      <div class="ppl__row-title">{{ t.title }}</div>
                      @if (t.doneAt) {
                        <div class="ds-caption">{{ t.doneAt | date:'mediumDate' }}</div>
                      }
                    </div>
                  </a>
                </li>
              }
            </ul>
          }
        </ds-card>
      </ds-section>

      <!-- Active escalations -->
      <ds-section [heading]="'people.activeEscalations' | translate">
        <ds-card>
          @if (p.activeEscalations.length === 0) {
            <p class="ppl__empty">
              <ds-icon name="thumb_up" [size]="28" />
              <span>{{ 'people.activeEscalationsEmpty' | translate }}</span>
            </p>
          } @else {
            <ul class="ppl__list">
              @for (e of p.activeEscalations; track e.taskId) {
                <li>
                  <a class="ppl__row" [routerLink]="['/work', 'board']" [queryParams]="{ open: e.taskId }">
                    <ds-icon name="priority_high" [size]="18"
                             class="ppl__row-icon ppl__row-icon--bad" />
                    <div class="ppl__row-main">
                      <div class="ppl__row-title">{{ e.taskTitle }}</div>
                      <div class="ppl__row-meta">
                        <ds-chip variant="status" token="blocked" size="sm">L{{ e.level }}</ds-chip>
                        @if (e.reason) {
                          <span class="ds-caption ppl__row-reason">{{ e.reason }}</span>
                        }
                      </div>
                    </div>
                    <span class="ds-caption ds-tabular">{{ e.createdAt | date:'shortDate' }}</span>
                  </a>
                </li>
              }
            </ul>
          }
        </ds-card>
      </ds-section>
    </div>
    }
  }
</div>
  `,
  styles: [`
    .ppl { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1200px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .ppl { padding: 2rem; } }

    .ppl__back {
      display: inline-flex; align-items: center; gap: 0.375rem;
      color: var(--text-secondary); text-decoration: none;
      font-size: 0.8125rem;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .ppl__back:hover { color: var(--accent); }
    .ppl__head { display: flex; flex-direction: column; gap: 0.625rem; }
    .ppl__id { display: flex; flex-direction: column; gap: 0.25rem; }
    .ppl__name { margin: 0; }
    .ppl__pos { color: var(--text-muted); }
    .ppl__id-meta {
      display: flex; flex-wrap: wrap; align-items: center;
      gap: 0.5rem 1rem; margin-top: 0.375rem;
    }
    .ppl__manager, .ppl__hire {
      display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--text-muted);
    }

    .ppl__muted { color: var(--text-muted); padding: 1rem 0; }

    /* minmax(0, 1fr): nowrap row titles must ellipsize, not widen the track. */
    .ppl__layout {
      display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem;
    }
    @media (min-width: 1024px) {
      .ppl__layout { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
    }
    .ppl__span2 { grid-column: 1 / -1; }

    /* Counts strip */
    .ppl__counts {
      display: grid; grid-template-columns: repeat(auto-fit, minmax(6.5rem, 1fr));
      gap: 0.75rem;
    }
    .ppl__count {
      padding: 0.625rem; border-radius: var(--radius-sm);
      background: var(--surface-canvas);
      border: 1px solid var(--border-subtle);
      display: flex; flex-direction: column; align-items: center; gap: 0.125rem;
    }
    .ppl__count--warn { border-color: var(--status-review-border); background: var(--status-review-bg); }
    .ppl__count--warn .ds-metric { color: var(--status-review-fg); }
    .ppl__count--bad  { border-color: var(--status-blocked-border); background: var(--status-blocked-bg); }
    .ppl__count--bad .ds-metric { color: var(--status-blocked-fg); }

    /* Performance grid + window switcher */
    .ppl__perf-head {
      display: flex; flex-wrap: wrap; align-items: center;
      justify-content: space-between; gap: 0.5rem; margin-bottom: 0.625rem;
    }
    .ppl__windows {
      display: inline-flex; padding: 0.1875rem;
      background: var(--surface-sunken); border-radius: var(--radius-md);
    }
    .ppl__window {
      padding: 0.3125rem 0.625rem; background: transparent;
      border: none; cursor: pointer; font: inherit;
      font-size: 0.8125rem; color: var(--text-secondary);
      border-radius: var(--radius-sm);
    }
    .ppl__window--active {
      background: var(--surface-raised); color: var(--text-primary);
      box-shadow: var(--shadow-1);
    }
    .ppl__perf-grid {
      display: grid; grid-template-columns: repeat(auto-fit, minmax(6.5rem, 1fr)); gap: 0.625rem;
    }
    .ppl__perf-cell {
      padding: 0.625rem; border-radius: var(--radius-sm);
      background: var(--surface-canvas);
      border: 1px solid var(--border-subtle);
      display: flex; flex-direction: column; gap: 0.125rem;
    }
    .ppl__acc-sub { color: var(--text-secondary); margin: 0.75rem 0 0.5rem; }
    .ppl__acc-sub:first-child { margin-top: 0; }
    .ppl__acc-reasons { list-style: none; margin: 0.625rem 0 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; font-size: 0.8125rem; }
    .ppl__acc-reasons li { display: flex; justify-content: space-between; gap: 0.75rem; color: var(--text-secondary); }
    .ppl__perf-cell--good { border-color: var(--status-done-border); }
    .ppl__perf-cell--good .ds-metric { color: var(--status-done-fg); }
    .ppl__perf-cell--warn { border-color: var(--status-review-border); }
    .ppl__perf-cell--warn .ds-metric { color: var(--status-review-fg); }
    .ppl__perf-cell--bad  { border-color: var(--status-blocked-border); }
    .ppl__perf-cell--bad .ds-metric { color: var(--status-blocked-fg); }
    .ppl__unit { font-size: 0.75rem; color: var(--text-muted); margin-left: 0.125rem; }

    /* Lists */
    .ppl__list-sep {
      margin-top: 0.5rem; padding: 0.375rem 0.625rem 0.25rem;
      border-top: 1px solid var(--border-subtle);
      color: var(--text-muted);
    }
    .ppl__row--closed .ppl__row-title { color: var(--text-secondary); }
    .ppl__more { display: flex; justify-content: center; padding-top: 0.375rem; }
    .ppl__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .ppl__row {
      display: flex; align-items: center; gap: 0.5rem; min-width: 0;
      padding: 0.5rem 0.625rem;
      background: transparent; border-radius: var(--radius-sm);
      cursor: pointer; text-decoration: none; color: inherit;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .ppl__row:hover { background: var(--surface-sunken); }
    .ppl__row-icon { color: var(--text-secondary); flex-shrink: 0; }
    .ppl__row-icon--good { color: var(--status-done-fg); }
    .ppl__row-icon--bad  { color: var(--status-blocked-fg); }
    .ppl__row-main { flex: 1; min-width: 0; }
    .ppl__row-title {
      font-size: 0.875rem; font-weight: 500; color: var(--text-primary);
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .ppl__row-meta {
      display: inline-flex; gap: 0.375rem; flex-wrap: wrap;
      align-items: center; margin-top: 0.125rem;
    }
    .ppl__row-reason {
      color: var(--text-muted);
      max-width: 36ch;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .ppl__row-date { font-size: 0.8125rem; color: var(--text-secondary); }
    .ppl__row-date--bad { color: var(--status-blocked-fg); font-weight: 600; }

    /* Vacation × deadline conflicts */
    .ppl__conflict-hint { margin: 0 0 0.5rem; }
    .ppl__conflict { margin-bottom: 0.625rem; }
    .ppl__conflict:last-child { margin-bottom: 0; }
    .ppl__conflict-head {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.25rem 0.5rem;
      margin-bottom: 0.25rem;
      font-size: 0.8125rem; font-weight: 500;
      color: var(--status-review-fg);
      background: var(--status-review-bg);
      border-radius: var(--radius-sm);
    }

    .ppl__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem;
      color: var(--text-muted); font-size: 0.875rem;
    }
  `]
})
export class PersonDetailComponent implements OnInit {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);

  /** Where "back" goes: the screen that linked here (`?from=team` from the
   *  Team page), Analytics otherwise — the original entry point. */
  protected readonly back = this.route.snapshot.queryParamMap.get('from') === 'team'
    ? { link: '/team', labelKey: 'people.backToTeam' }
    : { link: '/analytics', labelKey: 'people.backToAnalytics' };
  private readonly store = inject(AnalyticsStore);
  private readonly vacations = inject(VacationsStore);
  private readonly destroyRef = inject(DestroyRef);

  /** Approved, not-yet-finished vacations of this person crossed with
   *  their open-task deadlines, each asked of the server for its own dates.
   *  Empty when nothing collides — the section simply doesn't render. */
  protected readonly conflicts = signal<{ vac: VacationRequest; tasks: CockpitTaskBrief[] }[]>([]);

  protected readonly profile = signal<PersonProfile | null>(null);
  protected readonly showClosed = signal(false);
  /** The person's tasks come a page at a time: active ones on opening,
   *  closed and archived ones only once the toggle asks for them. */
  protected readonly active = new PagedTasks<CockpitTaskBrief>((offset, limit) =>
    this.store.personTasks(this.email(), 'active', offset, limit));
  protected readonly closed = new PagedTasks<CockpitTaskBrief>((offset, limit) =>
    this.store.personTasks(this.email(), 'closed', offset, limit));
  protected readonly visibleTasks = computed(() =>
    this.showClosed() ? [...this.active.items(), ...this.closed.items()] : this.active.items());
  protected readonly firstClosedId = computed(() =>
    this.showClosed() ? this.closed.items()[0]?.id ?? null : null);
  /** The last active row, when more active ones are left to show. */
  protected readonly activeMoreAfter = computed(() => {
    const items = this.active.items();
    return this.active.hasMore() || this.active.failed() ? items[items.length - 1]?.id ?? null : null;
  });
  protected readonly isClosed = isClosedStatus;
  protected readonly loading = signal(true);
  protected readonly notFound = signal(false);
  /** A failure other than 404 — shown as an error with retry, not as
   *  "not found", which would tell the reader the person doesn't exist. */
  protected readonly loadError = signal(false);

  protected readonly windows = [7, 30, 90] as const;
  protected readonly window = signal<number>(30);

  protected readonly email = computed(() => this.route.snapshot.paramMap.get('email') ?? '');

  ngOnInit(): void {
    this.destroyRef.onDestroy(() => { this.active.dispose(); this.closed.dispose(); });
    this.load();
    // Role-filtered server-side; errors just mean no conflict section.
    this.vacations.load('approved').pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({ next: () => this.loadConflicts(), error: () => {} });
  }

  /** Reads the profile and the task rows on screen again. */
  protected reload(): void {
    this.load();
    if (this.active.loaded()) this.active.refresh();
    if (this.showClosed()) this.closed.refresh();
  }

  protected setShowClosed(on: boolean): void {
    this.showClosed.set(on);
    if (on && !this.closed.loaded() && !this.closed.loading()) this.closed.load();
  }

  private loadConflicts(): void {
    const email = this.email();
    const now = Date.now();
    /** The local midnight after a YYYY-MM-DD day — a calendar step, so a
     *  daylight-saving change doesn't move it by an hour. */
    const dayAfter = (date: string): Date => {
      const d = new Date(date + 'T00:00:00');
      d.setDate(d.getDate() + 1);
      return d;
    };
    const vacs = this.vacations.list().filter((v) => v.status === 'approved'
      && v.userEmail.toLowerCase() === email.toLowerCase()
      && dayAfter(v.endDate).getTime() > now);
    if (vacs.length === 0) return;
    forkJoin(vacs.map((v) => {
      const from = new Date(v.startDate + 'T00:00:00');
      const before = dayAfter(v.endDate);
      return this.store.personTasks(email, 'active', 0, 100, { from: from.toISOString(), before: before.toISOString() });
    })).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (pages) => this.conflicts.set(vacs
        .map((vac, i) => ({ vac, tasks: pages[i].items.filter((t) => !!t.deadline) }))
        .filter((c) => c.tasks.length > 0)),
      error: () => this.conflicts.set([]),
    });
  }

  /** Share of their accepted tasks taken in the first round. */
  protected firstPassRate(a: PersonAcceptance): number {
    return a.asAuthor.accepted > 0 ? a.asAuthor.firstPass / a.asAuthor.accepted : 0;
  }

  /** Why their tasks came back, most frequent first. */
  protected reasonRows(a: PersonAcceptance): { code: string; count: number }[] {
    return Object.entries(a.asAuthor.byReason ?? {})
      .filter(([, n]) => n > 0)
      .map(([code, count]) => ({ code, count }))
      .sort((x, y) => y.count - x.count);
  }

  protected setWindow(w: number): void {
    if (this.window() === w) return;
    this.window.set(w);
    this.load();
  }

  protected isOverdue(t: { status: string; deadline?: string }): boolean {
    return overdueForDoer(t);
  }

  protected taskIcon(t: { status: string; priority?: string }): string {
    if (isClosedStatus(t.status)) return 'check_circle';
    if (t.status === 'blocked') return 'block';
    if (t.priority === 'critical') return 'priority_high';
    return 'task_alt';
  }

  private load(): void {
    this.loading.set(true);
    this.notFound.set(false);
    this.loadError.set(false);
    const email = this.email();
    if (!email) {
      this.notFound.set(true);
      this.loading.set(false);
      return;
    }
    if (!this.active.loaded() && !this.active.loading()) this.active.load();
    this.store.loadPersonProfile(email, this.window()).subscribe({
      next: (p) => {
        this.profile.set(p);
        this.loading.set(false);
      },
      error: (err) => {
        this.profile.set(null);
        this.loading.set(false);
        // 404 is the "doesn't exist OR you can't see them" path —
        // server intentionally collapses these so we can't probe.
        if (err?.status === 404) {
          this.notFound.set(true);
        } else {
          this.loadError.set(true);
        }
      }
    });
  }
}
