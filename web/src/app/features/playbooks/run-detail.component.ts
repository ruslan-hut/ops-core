import {
  Component, OnInit, OnDestroy, inject, signal, computed
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { DatePipe, DecimalPipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Subscription } from 'rxjs';

import { PlaybooksStore } from '../../state/playbooks.store';
import { OrgStore } from '../../state/org.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { TasksStore } from '../../state/tasks.store';
import { SessionStore } from '../../state/session.store';
import { RunDetail, RunStepInfo, TaskStatus } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { ProgressComponent } from '../../../ui/primitives/progress.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { overdueForDoer } from '../../shared/task-overdue';

@Component({
  selector: 'op-run-detail',
  standalone: true,
  imports: [
    DatePipe, DecimalPipe, FormsModule, RouterLink, TranslateModule,
    CardComponent, ButtonComponent, ChipComponent, IconComponent,
    ModalComponent, ProgressComponent, TaskPanelComponent,
    FieldHelpDirective, HelpTipComponent
  ],
  template: `
<div class="rd">
  <!-- Breadcrumb -->
  <div class="rd__crumb ds-caption">
    <a routerLink="/playbooks" class="rd__crumb-link">{{ 'playbooks.title' | translate }}</a>
    <ds-icon name="chevron_right" [size]="14" />
    <span>{{ detail()?.run?.name }}</span>
  </div>

  @if (loading()) {
    <div class="rd__loading">
      <ds-icon name="hourglass_empty" [size]="32" />
    </div>
  } @else if (detail()) {
    @let d = detail()!;

    <!-- ── Header ────────────────────────────────────────────── -->
    <header class="rd__head">
      <div class="rd__head-main">
        <div class="rd__head-meta ds-caption">
          <a [routerLink]="'/playbooks'" class="rd__crumb-link">{{ d.playbook.name }}</a>
          <span class="rd__head-sep">·</span>
          <span>{{ d.run.startDate | date:'d MMM yyyy' }}</span>
        </div>
        <h1 class="ds-h1 rd__title">{{ d.run.name }}</h1>
        <div class="rd__head-chips">
          <ds-chip variant="neutral" size="sm"
            [class.rd__status--active]="d.run.status === 'active'"
            [class.rd__status--done]="d.run.status === 'completed'"
            [class.rd__status--cancelled]="d.run.status === 'cancelled'">
            {{ ('playbooks.runs.status.' + d.run.status) | translate }}
          </ds-chip>
          <span class="rd__pct ds-caption ds-tabular">{{ d.summary.completionPct | number:'1.0-0' }}%</span>
        </div>
        <ds-progress [value]="d.summary.completionPct" [max]="100" />
      </div>

      @if ((canManage(d.run.createdBy) && d.run.status === 'active') || isAdmin()) {
        <div class="rd__head-actions">
          @if (canManage(d.run.createdBy) && d.run.status === 'active') {
            <ds-button variant="secondary" size="sm" (click)="openReschedule()">
              <ds-icon ds-button-leading name="edit_calendar" [size]="16" />
              {{ 'playbooks.runs.reschedule' | translate }}
            </ds-button>
            <ds-button variant="danger" size="sm" [loading]="cancelling()" (click)="cancelRun()">
              <ds-icon ds-button-leading name="cancel" [size]="16" />
              {{ 'playbooks.runs.cancel' | translate }}
            </ds-button>
          }
          @if (isAdmin()) {
            <ds-button variant="danger" size="sm" [loading]="deleting()" (click)="deleteRun()">
              <ds-icon ds-button-leading name="delete_forever" [size]="16" />
              {{ 'playbooks.runs.delete' | translate }}
            </ds-button>
          }
        </div>
      }
    </header>

    <!-- ── Summary tiles ─────────────────────────────────────── -->
    <div class="rd__tiles">
      <ds-card class="rd__tile" padding="sm">
        <div class="rd__tile-label ds-caption">{{ 'runs.summary.total' | translate }}</div>
        <div class="rd__tile-value ds-metric ds-tabular">{{ d.summary.total }}</div>
      </ds-card>
      <ds-card class="rd__tile" padding="sm" [class.rd__tile--warn]="d.summary.overdueCount > 0">
        <div class="rd__tile-label ds-caption">{{ 'runs.summary.overdue' | translate }}</div>
        <div class="rd__tile-value ds-metric ds-tabular">{{ d.summary.overdueCount }}</div>
      </ds-card>
      <ds-card class="rd__tile" padding="sm" [class.rd__tile--warn]="d.summary.blockedCount > 0">
        <div class="rd__tile-label ds-caption">{{ 'runs.summary.blocked' | translate }}</div>
        <div class="rd__tile-value ds-metric ds-tabular">{{ d.summary.blockedCount }}</div>
      </ds-card>
      @if (d.summary.nearestDeadline) {
        <ds-card class="rd__tile" padding="sm">
          <div class="rd__tile-label ds-caption">{{ 'runs.summary.nearestDeadline' | translate }}</div>
          <div class="rd__tile-value rd__tile-value--date ds-tabular">
            {{ d.summary.nearestDeadline | date:'d MMM' }}
          </div>
        </ds-card>
      }
    </div>

    <!-- ── Filters ────────────────────────────────────────────── -->
    <div class="rd__filters">
      <button class="rd__filter-btn"
        [class.rd__filter-btn--active]="filter() === 'all'"
        (click)="filter.set('all')">
        {{ 'runs.filter.all' | translate }}
      </button>
      <button class="rd__filter-btn"
        [class.rd__filter-btn--active]="filter() === 'mine'"
        (click)="filter.set('mine')">
        {{ 'runs.filter.mine' | translate }}
      </button>
      <button class="rd__filter-btn"
        [class.rd__filter-btn--active]="filter() === 'overdue'"
        (click)="filter.set('overdue')">
        {{ 'runs.filter.overdue' | translate }}
        @if (d.summary.overdueCount > 0) {
          <span class="rd__filter-count ds-tabular">{{ d.summary.overdueCount }}</span>
        }
      </button>
      <button class="rd__filter-btn"
        [class.rd__filter-btn--active]="filter() === 'blocked'"
        (click)="filter.set('blocked')">
        {{ 'runs.filter.blocked' | translate }}
        @if (d.summary.blockedCount > 0) {
          <span class="rd__filter-count ds-tabular">{{ d.summary.blockedCount }}</span>
        }
      </button>
    </div>

    <!-- ── Steps table ────────────────────────────────────────── -->
    @if (visibleSteps().length === 0) {
      <ds-card padding="none">
        <p class="rd__empty">
          <ds-icon name="check_circle" [size]="32" />
          <span>{{ 'runs.steps.empty' | translate }}</span>
        </p>
      </ds-card>
    } @else {
      <ds-card padding="none" class="rd__desktop">
        <div class="rd__scroll">
        <table class="rd__table">
          <thead>
            <tr>
              <th>#</th>
              <th>{{ 'playbooks.steps.fields.title' | translate }}</th>
              <th>{{ 'taskPanel.labels.responsible' | translate }}</th>
              <th>{{ 'task.fields.deadline' | translate }}</th>
              <th>{{ 'task.fields.status' | translate }}</th>
              <th>{{ 'runs.steps.dependsOn' | translate }}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            @for (s of visibleSteps(); track s.stepId) {
              <tr class="rd__row"
                [class.rd__row--done]="s.task?.status === 'closed' || s.task?.status === 'archived'"
                [attr.tabindex]="s.task ? 0 : null"
                (click)="openTask(s)"
                (keydown.enter)="openTask(s)"
                (keydown.space)="$event.preventDefault(); openTask(s)">
                <td class="rd__num ds-tabular ds-caption">{{ stepIndex(s) + 1 }}</td>
                <td>
                  <div class="rd__step-title">{{ s.stepTitle }}</div>
                  @if (stepRoleLabel(s)) {
                    <div class="rd__step-role ds-caption">{{ stepRoleLabel(s) }}</div>
                  }
                </td>
                <td class="rd__muted ds-caption">
                  {{ s.task?.responsibleEmail || '—' }}
                </td>
                <td class="rd__muted ds-tabular ds-caption">
                  @if (s.task?.deadline) {
                    <span [class.rd__overdue]="isOverdue(s.task)">
                      {{ s.task!.deadline | date:'d MMM yyyy' }}
                    </span>
                  } @else { — }
                </td>
                <td>
                  @if (s.task) {
                    <ds-chip variant="status" [token]="s.task.status" size="sm">
                      {{ ('task.status.' + s.task.status) | translate }}
                    </ds-chip>
                  } @else {
                    <span class="rd__muted ds-caption">—</span>
                  }
                </td>
                <td>
                  <div class="rd__deps">
                    @for (dep of s.dependsOn; track dep.stepId) {
                      <ds-chip variant="neutral" size="sm"
                        [class.rd__dep--done]="dep.taskStatus === 'closed' || dep.taskStatus === 'archived'"
                        [class.rd__dep--open]="dep.taskStatus && dep.taskStatus !== 'closed' && dep.taskStatus !== 'archived'">
                        {{ depTitle(dep.stepId) }}
                      </ds-chip>
                    }
                  </div>
                </td>
                <td>
                  @if (s.task) {
                    <ds-icon name="chevron_right" [size]="16" class="rd__muted" />
                  }
                </td>
              </tr>
            }
          </tbody>
        </table>
        </div>
      </ds-card>

      <!-- R2: seven columns don't survive a 360px viewport, so the same
           rows render as cards below 768px. Same click target, same
           ordering, nothing dropped. -->
      <div class="rd__mobile">
        @for (s of visibleSteps(); track s.stepId) {
          <ds-card padding="md" stack="sm" class="rd__mcard"
                   [class.rd__mcard--done]="s.task?.status === 'closed' || s.task?.status === 'archived'"
                   [attr.role]="s.task ? 'button' : null"
                   [attr.tabindex]="s.task ? 0 : null"
                   (click)="openTask(s)"
                   (keydown.enter)="openTask(s)"
                   (keydown.space)="$event.preventDefault(); openTask(s)">
            <div class="rd__mcard-head">
              <div class="rd__mcard-title">
                <span class="rd__num ds-tabular ds-caption">{{ stepIndex(s) + 1 }}</span>
                <div>
                  <div class="rd__step-title">{{ s.stepTitle }}</div>
                  @if (stepRoleLabel(s)) {
                    <div class="rd__step-role ds-caption">{{ stepRoleLabel(s) }}</div>
                  }
                </div>
              </div>
              @if (s.task) {
                <ds-chip variant="status" [token]="s.task.status" size="sm">
                  {{ ('task.status.' + s.task.status) | translate }}
                </ds-chip>
              }
            </div>

            <dl class="rd__mcard-grid">
              <dt>{{ 'taskPanel.labels.responsible' | translate }}</dt>
              <dd>{{ s.task?.responsibleEmail || '—' }}</dd>
              <dt>{{ 'task.fields.deadline' | translate }}</dt>
              <dd class="ds-tabular">
                @if (s.task?.deadline) {
                  <span [class.rd__overdue]="isOverdue(s.task)">
                    {{ s.task!.deadline | date:'d MMM yyyy' }}
                  </span>
                } @else { — }
              </dd>
            </dl>

            @if (s.dependsOn.length > 0) {
              <div class="rd__mcard-deps">
                <span class="ds-caption">{{ 'runs.steps.dependsOn' | translate }}</span>
                <div class="rd__deps">
                  @for (dep of s.dependsOn; track dep.stepId) {
                    <ds-chip variant="neutral" size="sm"
                      [class.rd__dep--done]="dep.taskStatus === 'closed' || dep.taskStatus === 'archived'"
                      [class.rd__dep--open]="dep.taskStatus && dep.taskStatus !== 'closed' && dep.taskStatus !== 'archived'">
                      {{ depTitle(dep.stepId) }}
                    </ds-chip>
                  }
                </div>
              </div>
            }
          </ds-card>
        }
      </div>
    }

  } @else if (notFound()) {
    <div class="rd__empty">
      <ds-icon name="error_outline" [size]="32" />
      <span>{{ 'runs.notFound' | translate }}</span>
    </div>
  } @else if (loadError()) {
    <!-- Only a 404 means the run is gone; anything else is a failed
         request, and saying "not found" would send people looking for a
         run that still exists. -->
    <div class="rd__empty" role="alert">
      <ds-icon name="cloud_off" [size]="32" />
      <span>{{ (loadError() === 'unreachable' ? 'errors.unreachable' : 'errors.server') | translate }}</span>
      <ds-button variant="secondary" size="sm" (click)="reload()">
        <ds-icon ds-button-leading name="refresh" [size]="16" />
        {{ 'errors.retry' | translate }}
      </ds-button>
    </div>
  }
</div>

<!-- ── Task panel ───────────────────────────────────────────── -->
@if (selectedTaskId()) {
  <op-task-panel
    [taskId]="selectedTaskId()!"
    [embedded]="true"
    (close)="panel.close()"
    (switchTo)="panel.open($event)"
  />
}

<!-- ── Reschedule modal ─────────────────────────────────────── -->
<ds-modal [open]="showReschedule()" size="sm" (closed)="showReschedule.set(false)"
  [ariaLabel]="'playbooks.runs.reschedule' | translate">
  <div class="rd__modal">
    <h2 class="ds-h2 rd__modal-title">{{ 'playbooks.runs.reschedule' | translate }}</h2>
    <p class="rd__muted rd__modal-sub">{{ detail()?.run?.name }}</p>
    <form (submit)="submitReschedule($event)" class="rd__modal-form">
      <label class="rd__field" [dsFieldHelp]="'fieldHelp.runs.startDate' | translate">
        <span class="ds-caption">{{ 'playbooks.instantiate.startDate' | translate }} *<ds-help-tip /></span>
        <input required type="date" [(ngModel)]="reschedDate" name="nd" class="rd__input" />
      </label>
      @if (reschedErr()) {
        <div class="rd__error"><ds-icon name="error" [size]="16" /><span>{{ reschedErr() }}</span></div>
      }
      <div class="rd__modal-actions">
        <ds-button type="submit" variant="primary" [loading]="busy()">{{ 'common.save' | translate }}</ds-button>
        <ds-button type="button" variant="ghost" (click)="showReschedule.set(false)">{{ 'common.cancel' | translate }}</ds-button>
      </div>
    </form>
  </div>
</ds-modal>
  `,
  styles: [`
    .rd { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1200px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .rd { padding: 2rem; } }

    .rd__crumb {
      display: flex; align-items: center; gap: 0.375rem;
      color: var(--text-muted); margin-bottom: 0.25rem;
    }
    .rd__crumb-link { color: var(--accent); text-decoration: none; }
    .rd__crumb-link:hover { text-decoration: underline; }

    .rd__loading {
      display: flex; justify-content: center; padding: 4rem;
      color: var(--text-muted);
    }

    /* Header */
    .rd__head {
      display: flex; align-items: flex-start;
      justify-content: space-between; gap: 1rem; flex-wrap: wrap;
    }
    .rd__head-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 0.375rem; }
    .rd__head-meta { color: var(--text-muted); display: flex; align-items: center; gap: 0.375rem; }
    .rd__head-sep { color: var(--border-subtle); }
    .rd__title { margin: 0; }
    .rd__head-chips { display: flex; align-items: center; gap: 0.5rem; }
    .rd__pct { color: var(--text-muted); }
    .rd__head-actions { display: flex; gap: 0.5rem; flex-shrink: 0; padding-top: 0.25rem; }

    /* Status chip colours */
    .rd__status--active   { --chip-fg: var(--status-in-progress-fg); --chip-bg: var(--status-in-progress-bg); }
    .rd__status--done     { --chip-fg: var(--status-done-fg);        --chip-bg: var(--status-done-bg); }
    .rd__status--cancelled{ --chip-fg: var(--text-muted);            --chip-bg: var(--surface-sunken); }

    /* Tiles */
    .rd__tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(130px, 1fr)); gap: 0.75rem; }
    .rd__tile--warn .rd__tile-value { color: var(--status-blocked-fg); }
    .rd__tile-label { color: var(--text-muted); margin-bottom: 0.25rem; }
    .rd__tile-value { font-size: 1.5rem; font-weight: 700; color: var(--text-primary); }
    .rd__tile-value--date { font-size: 1rem; font-weight: 600; }

    /* Filters */
    .rd__filters { display: flex; gap: 0.375rem; flex-wrap: wrap; }
    .rd__filter-btn {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.3125rem 0.75rem;
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-pill);
      font: inherit; font-size: 0.8125rem; font-weight: 500;
      color: var(--text-secondary);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease),
                  border-color var(--motion-fast) var(--motion-ease);
    }
    .rd__filter-btn:hover { color: var(--text-primary); border-color: var(--border-default); }
    .rd__filter-btn--active { background: var(--accent-soft); color: var(--accent); border-color: var(--accent); }
    .rd__filter-count {
      background: var(--accent); color: var(--accent-fg);
      border-radius: 999px; padding: 0 0.3125rem; font-size: 0.625rem;
    }

    /* Table */
    .rd__scroll { overflow-x: auto; }
    .rd__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .rd__table thead th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.625rem;
      letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.5rem 0.875rem;
      background: var(--surface-sunken);
      border-bottom: 1px solid var(--border-subtle);
    }
    .rd__table tbody td { padding: 0.625rem 0.875rem; border-bottom: 1px solid var(--border-subtle); vertical-align: middle; }
    .rd__table tbody tr:last-child td { border-bottom: none; }
    .rd__row { cursor: pointer; transition: background var(--motion-fast) var(--motion-ease); }
    .rd__row:hover { background: var(--surface-sunken); }
    .rd__row:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .rd__row--done { opacity: 0.6; }
    .rd__num { color: var(--text-muted); width: 2rem; }
    .rd__muted { color: var(--text-secondary); }
    .rd__step-title { font-weight: 500; color: var(--text-primary); }
    .rd__step-role { color: var(--text-muted); margin-top: 0.125rem; }
    .rd__overdue { color: var(--status-blocked-fg); }
    .rd__deps { display: flex; gap: 0.25rem; flex-wrap: wrap; }
    .rd__dep--done  { --chip-fg: var(--status-done-fg);    --chip-bg: var(--status-done-bg); }
    .rd__dep--open  { --chip-fg: var(--status-blocked-fg); --chip-bg: var(--status-blocked-bg); }
    .rd__empty { display: flex; flex-direction: column; align-items: center; gap: 0.5rem; padding: 2rem; color: var(--text-muted); font-size: 0.875rem; }

    /* R2: table on desktop, card list on mobile. */
    .rd__desktop { display: none; }
    .rd__mobile { display: flex; flex-direction: column; gap: 0.625rem; }
    @media (min-width: 768px) {
      .rd__desktop { display: block; }
      .rd__mobile { display: none; }
    }
    .rd__mcard { cursor: pointer; display: block; border-radius: var(--radius-md); }
    .rd__mcard:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .rd__mcard--done { opacity: 0.6; }
    .rd__mcard-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem;
    }
    .rd__mcard-title { display: flex; align-items: baseline; gap: 0.5rem; min-width: 0; }
    .rd__mcard-grid {
      display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem;
      margin: 0; font-size: 0.8125rem;
    }
    .rd__mcard-grid dt {
      color: var(--text-muted); font-size: 0.6875rem; text-transform: uppercase;
      letter-spacing: 0.06em; align-self: center;
      font-family: var(--font-compact-narrow);
    }
    .rd__mcard-grid dd { margin: 0; color: var(--text-primary); }
    .rd__mcard-deps { display: flex; flex-direction: column; gap: 0.25rem; }
    .rd__mcard-deps .ds-caption { color: var(--text-muted); }

    /* Modal */
    .rd__modal { padding: 1.5rem; display: flex; flex-direction: column; gap: 1rem; }
    .rd__modal-title { margin: 0; }
    .rd__modal-sub { margin: 0; }
    .rd__modal-form { display: flex; flex-direction: column; gap: 0.875rem; }
    .rd__modal-actions { display: flex; gap: 0.5rem; }
    .rd__field { display: flex; flex-direction: column; gap: 0.25rem; }
    .rd__input { height: 2.25rem; padding: 0 0.75rem; border: 1px solid var(--border-default); border-radius: var(--radius-sm); background: var(--surface-canvas); color: var(--text-primary); font-size: 0.875rem; font-family: inherit; width: 100%; box-sizing: border-box; }
    .rd__input:focus { outline: 2px solid var(--accent); outline-offset: 1px; }
    .rd__error { display: flex; align-items: center; gap: 0.375rem; color: var(--status-blocked-fg); font-size: 0.8125rem; }
  `]
})
export class RunDetailComponent implements OnInit, OnDestroy {
  private readonly route     = inject(ActivatedRoute);
  private readonly router    = inject(Router);
  private readonly pbStore   = inject(PlaybooksStore);
  private readonly tasksStore = inject(TasksStore);
  private readonly session   = inject(SessionStore);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toasts = inject(ToastService);
  private readonly org = inject(OrgStore);

  /** The step's 1C position name, or the legacy role code on older steps. */
  protected stepRoleLabel(s: RunStepInfo): string {
    return s.ownerUnitId ? this.org.nameOf(s.ownerUnitId) : (s.ownerRole ?? '');
  }

  private sub?: Subscription;
  /** The in-flight detail request — cancelled when the route moves on, so a
   *  slow answer for the previous run can't land on top of this one. */
  private loadSub?: Subscription;
  private runId = '';
  private readonly currentRunId = signal('');

  /** The store holds one shared runDetail; only show it when it is the run
   *  this route is on. Navigating /runs/a → /runs/b used to keep showing
   *  "a" until "b" arrived (and forever, if "b" failed). */
  readonly detail = computed(() => {
    const d = this.pbStore.runDetail();
    return d && d.run.id === this.currentRunId() ? d : null;
  });
  readonly loading   = signal(true);
  readonly notFound  = signal(false);
  /** A failure that is not a 404: the run may well exist, we just couldn't
   *  fetch it. 'unreachable' = no HTTP answer at all (status 0). */
  readonly loadError = signal<'unreachable' | 'server' | null>(null);
  readonly cancelling = signal(false);
  readonly deleting = signal(false);
  readonly filter    = signal<'all' | 'mine' | 'overdue' | 'blocked'>('all');
  readonly showReschedule = signal(false);
  readonly busy      = signal(false);
  readonly reschedErr = signal('');
  readonly panel = taskPanelUrlState();
  readonly selectedTaskId = this.panel.openTaskId;
  reschedDate = '';

  readonly visibleSteps = computed<RunStepInfo[]>(() => {
    const d = this.detail();
    if (!d) return [];
    const me = this.session.user()?.email ?? '';
    return d.steps.filter((s) => {
      switch (this.filter()) {
        case 'mine':
          return s.task?.responsibleEmail === me;
        case 'overdue':
          return this.isOverdue(s.task);
        case 'blocked':
          return s.task?.status === 'blocked';
        default:
          return true;
      }
    });
  });

  ngOnInit(): void {
    this.tasksStore.load().subscribe({ error: () => {/* the panel shows its own state */} });
    this.org.ensureLoaded().subscribe({ error: () => {/* names fall back to a placeholder */} });
    this.sub = this.route.paramMap.subscribe((pm) => {
      this.runId = pm.get('id') ?? '';
      this.currentRunId.set(this.runId);
      this.reload();
    });
  }

  ngOnDestroy(): void {
    this.sub?.unsubscribe();
    this.loadSub?.unsubscribe();
  }

  reload(): void {
    const id = this.runId;
    this.loadSub?.unsubscribe();
    this.loading.set(true);
    this.notFound.set(false);
    this.loadError.set(null);
    this.loadSub = this.pbStore.loadRunDetail(id).subscribe({
      next: () => this.loading.set(false),
      error: (e) => {
        this.loading.set(false);
        const status = e?.status;
        if (status === 404) this.notFound.set(true);
        else this.loadError.set(status === 0 ? 'unreachable' : 'server');
      },
    });
  }

  stepIndex(s: RunStepInfo): number {
    return this.detail()?.steps.indexOf(s) ?? 0;
  }

  depTitle(stepId: string): string {
    const steps = this.detail()?.steps ?? [];
    const found = steps.find((s) => s.stepId === stepId);
    return found ? found.stepTitle : stepId;
  }

  isOverdue(task?: { status?: string; deadline?: string }): boolean {
    return !!task?.status && overdueForDoer({ status: task.status, deadline: task.deadline });
  }

  canManage(createdBy: string): boolean {
    const me = this.session.user();
    return !!me && (this.session.isSystemAdmin() || me.email === createdBy);
  }

  /** Hard delete of a run is a system-admin cleanup tool, any status. */
  isAdmin(): boolean {
    return this.session.isSystemAdmin();
  }

  openTask(s: RunStepInfo): void {
    if (s.task?.id) this.panel.open(s.task.id);
  }

  openReschedule(): void {
    const d = this.detail();
    this.reschedDate = d ? d.run.startDate.slice(0, 10) : '';
    this.reschedErr.set('');
    this.showReschedule.set(true);
  }

  submitReschedule(e: Event): void {
    e.preventDefault();
    if (!this.reschedDate) return;
    this.busy.set(true);
    this.reschedErr.set('');
    const startDate = new Date(this.reschedDate).toISOString();
    this.pbStore.reschedule(this.runId, startDate).subscribe({
      next: () => {
        this.busy.set(false);
        this.showReschedule.set(false);
        this.pbStore.loadRunDetail(this.runId).subscribe();
      },
      error: () => { this.busy.set(false); this.reschedErr.set(this.translate.instant('common.error')); }
    });
  }

  async cancelRun(): Promise<void> {
    const d = this.detail();
    if (!d) return;
    const ok = await this.dialogs.ask({
      message: this.translate.instant('playbooks.runs.cancelConfirm', { name: d.run.name }),
      confirmLabel: this.translate.instant('playbooks.runs.cancelAction'),
      cancelLabel: this.translate.instant('common.back'),
      danger: true,
    });
    if (!ok || this.cancelling()) return;
    this.cancelling.set(true);
    this.pbStore.cancelRun(this.runId).subscribe({
      next: () => {
        this.cancelling.set(false);
        // Quiet refresh — the page is already showing this run.
        this.pbStore.loadRunDetail(this.runId).subscribe({ error: () => {/* stale view is fine */} });
      },
      error: (e) => {
        this.cancelling.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('playbooks.errors.cancelRunFailed'));
      },
    });
  }

  async deleteRun(): Promise<void> {
    const d = this.detail();
    if (!d) return;
    const ok = await this.dialogs.ask({
      message: this.translate.instant('playbooks.runs.deleteConfirm', { name: d.run.name, count: d.summary.total }),
      confirmLabel: this.translate.instant('playbooks.runs.deleteAction'),
      cancelLabel: this.translate.instant('common.back'),
      danger: true,
    });
    if (!ok || this.deleting()) return;
    this.deleting.set(true);
    this.pbStore.deleteRun(this.runId).subscribe({
      next: () => {
        this.deleting.set(false);
        this.toasts.success(this.translate.instant('playbooks.runs.deleted'));
        this.router.navigate(['/playbooks']);
      },
      error: (e) => {
        this.deleting.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('playbooks.errors.deleteRunFailed'));
      },
    });
  }
}
