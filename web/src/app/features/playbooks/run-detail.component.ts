import {
  Component, OnInit, OnDestroy, inject, signal, computed
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { DecimalPipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Subscription, debounceTime, filter, merge } from 'rxjs';

import { PlaybooksStore } from '../../state/playbooks.store';
import { OrgStore } from '../../state/org.store';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { TasksStore } from '../../state/tasks.store';
import { SessionStore } from '../../state/session.store';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { RunStepInfo, RunTaskRef } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { DsMenuAction, MoreMenuComponent } from '../../../ui/primitives/more-menu.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ProgressComponent } from '../../../ui/primitives/progress.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { HelpTipComponent } from '../../../ui';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { overdueForDoer } from '../../shared/task-overdue';

@Component({
  selector: 'op-run-detail',
  standalone: true,
  imports: [
    LiveDatePipe, DecimalPipe, FormsModule, TranslateModule,
    CardComponent, ButtonComponent, ChipComponent, IconComponent,
    ModalComponent, MoreMenuComponent, PageComponent, ProgressComponent, RouterLink, TaskPanelComponent,
    HelpTipComponent
  ],
  template: `
<ds-page #page="dsPage" [heading]="detail()?.run?.name || ('runs.title' | translate)"
         [back]="{ label: 'playbooks.title' | translate, link: '/playbooks' }">
  @if (detail(); as d) {
    <ds-chip ngProjectAs="[ds-page-meta]" variant="neutral" size="sm"
      [class.rd__status--active]="d.run.status === 'active'"
      [class.rd__status--done]="d.run.status === 'completed'">
      {{ ('playbooks.runs.status.' + d.run.status) | translate }}
    </ds-chip>
  }
  @if (detail() && !loadError()) {
    <div ngProjectAs="[ds-page-actions]" class="rd__head-actions">
      @if (canStop()) {
        <ds-button variant="secondary" size="toolbar" [disabled]="pending()" (click)="openReschedule()">
          <ds-icon ds-button-leading name="edit_calendar" [size]="18" />
          {{ 'playbooks.runs.reschedule' | translate }}
        </ds-button>
      }
      <ds-more-menu [actions]="moreActions()" [busy]="pending()" (pick)="runMore($event)" />
    </div>
  }
  @if (loading()) {
    <p role="status">{{ 'common.loading' | translate }}</p>
  } @else if (notFound()) {
    <p role="alert">{{ 'runs.notFound' | translate }}</p>
  } @else if (loadError()) {
    <div class="rd__notice" role="alert">
      {{ (detail() ? 'runs.stale' : 'errors.unreachable') | translate }}
      <ds-button variant="secondary" size="toolbar" (click)="reload()">
        <ds-icon ds-button-leading name="refresh" [size]="16" />
        {{ 'errors.retry' | translate }}
      </ds-button>
    </div>
  }

  @if (detail(); as d) {
    <div class="ds-record">
      <div class="ds-record__main">
        @if (d.legacy) { <p class="ds-hint">{{ 'runs.legacy' | translate }}</p> }
        <div class="rd__filters" role="group" [attr.aria-label]="'runs.filter.label' | translate">
          @for (item of filters(); track item.key) {
            <button type="button" [attr.aria-pressed]="filter() === item.key" (click)="filter.set(item.key)">
              {{ ('runs.filter.' + item.key) | translate }} <span class="ds-tabular">{{ item.count }}</span>
            </button>
          }
        </div>
        @if (!visibleSteps().length) {
          <div class="rd__notice" role="status">
            {{ (filter() === 'all' ? 'runs.steps.empty' : 'runs.noMatches') | translate }}
            @if (filter() !== 'all') {
              <ds-button size="toolbar" variant="secondary" (click)="filter.set('all')">{{ 'runs.reset' | translate }}</ds-button>
            }
          </div>
        } @else {
          <div class="rd__list">
            <table class="ds-table" [attr.aria-label]="'playbooks.steps.title' | translate">
              <thead>
                <tr>
                  <th scope="col">{{ 'playbooks.steps.fields.title' | translate }}</th>
                  <th scope="col">{{ 'taskPanel.labels.responsible' | translate }}</th>
                  <th scope="col">{{ 'task.fields.deadline' | translate }}</th>
                  <th scope="col">{{ 'task.fields.status' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (s of visibleSteps(); track s.stepId) {
                  <tr class="rd__row" [class.rd__interactive]="!!s.task" (click)="openTask(s, $event)">
                    <td class="rd__step">
                      <div class="rd__title">
                        <span class="rd__num ds-tabular">{{ index().get(s.stepId)?.number }}</span>
                        @if (s.task) {
                          <a [routerLink]="[]" [queryParams]="{open: s.task.id}" queryParamsHandling="merge">
                            {{ s.stepTitle }}
                          </a>
                        } @else {
                          <span>{{ s.stepTitle }}</span>
                        }
                      </div>
                      @if (stepRoleLabel(s); as role) { <div class="rd__role">{{ role }}</div> }
                      @if (s.dependsOn.length) {
                        <div class="rd__deps">
                          <span>{{ 'runs.steps.dependsOn' | translate }}</span>
                          @for (dep of s.dependsOn; track dep.stepId) {
                            @let ref = index().get(dep.stepId);
                            <div>
                              @if (ref?.step?.task; as task) {
                                <a [routerLink]="[]" [queryParams]="{open: task.id}" queryParamsHandling="merge">
                                  {{ ref?.number }}. {{ ref?.step?.stepTitle }}
                                </a>
                              } @else {
                                {{ ref?.step?.stepTitle }}
                              }
                              <span [class.rd__warning]="dep.taskStatus === 'blocked'">
                                · {{ (dep.taskStatus ? 'task.status.' + dep.taskStatus : 'runs.unavailable') | translate }}
                              </span>
                            </div>
                          }
                        </div>
                      }
                    </td>
                    @if (s.task; as task) {
                      <td class="rd__person">
                        <span class="rd__caption ds-caption">{{ 'taskPanel.labels.responsible' | translate }}</span>
                        <span>{{ assignees(task) || ('runs.unassigned' | translate) }}</span>
                      </td>
                      <td class="rd__date ds-tabular">
                        <span class="rd__caption ds-caption">{{ 'task.fields.deadline' | translate }}</span>
                        @if (task.deadline) {
                          <span [class.rd__warning]="isOverdue(task)">
                            {{ task.deadline | date:'d MMM yyyy':deadlineZone(task.deadline) }}
                            @if (isOverdue(task)) { <span class="rd__late">{{ 'runs.late' | translate }}</span> }
                          </span>
                        } @else { — }
                      </td>
                      <td class="rd__status">
                        <ds-chip variant="status" [token]="task.status === 'archived' ? undefined : task.status" size="sm">
                          {{ ('task.status.' + task.status) | translate }}
                        </ds-chip>
                      </td>
                    } @else {
                      <td colspan="3" class="rd__missing">{{ 'runs.unavailable' | translate }}</td>
                    }
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      </div>
      <aside class="ds-record__side" [class.rd__compact]="!page.wide()" [attr.aria-label]="'runs.summary.title' | translate">
        <ds-card padding="md">
          @if (d.run.status !== 'cancelled' && d.summary.total) {
            <div class="rd__progress">
              <ds-progress [ariaLabel]="'runs.summary.closed' | translate" [value]="d.summary.completionPct" />
              <span class="ds-tabular">{{ d.summary.completionPct | number:'1.0-0' }}%</span>
            </div>
          }
          <dl class="ds-props">
            <dt>{{ 'playbooks.runs.fields.playbook' | translate }}</dt>
            <dd>{{ d.playbook.name }}</dd>
            <dt>{{ 'playbooks.runs.fields.startDate' | translate }}</dt>
            <dd class="ds-tabular">{{ d.run.startDate | date:'d MMM yyyy':'UTC' }}</dd>
            @if (d.summary.nearestDeadline; as nearest) {
              <dt>{{ 'runs.summary.nearestDeadline' | translate }}</dt>
              <dd class="ds-tabular">{{ nearest | date:'d MMM yyyy':deadlineZone(nearest) }}</dd>
            }
            <dt>{{ 'runs.summary.total' | translate }}</dt>
            <dd class="ds-tabular">{{ d.summary.total }}</dd>
            <dt>{{ 'runs.summary.closed' | translate }}</dt>
            <dd class="ds-tabular">{{ d.summary.byStatus['closed'] || 0 }}</dd>
            @if (d.summary.byStatus['archived']) {
              <dt>{{ 'runs.summary.archived' | translate }}</dt>
              <dd class="ds-tabular">{{ d.summary.byStatus['archived'] }}</dd>
            }
            @if (page.wide()) {
              <dt>{{ 'runs.summary.overdue' | translate }}</dt>
              <dd class="ds-tabular" [class.rd__warning]="d.summary.overdueCount > 0">{{ d.summary.overdueCount }}</dd>
              <dt>{{ 'runs.summary.blocked' | translate }}</dt>
              <dd class="ds-tabular" [class.rd__warning]="d.summary.blockedCount > 0">{{ d.summary.blockedCount }}</dd>
            }
          </dl>
        </ds-card>
      </aside>
    </div>
  }
</ds-page>

@if (selectedTaskId()) {
  <op-task-panel [taskId]="selectedTaskId()!" [embedded]="true"
    (close)="panel.close()" (switchTo)="panel.open($event)" />
}

<ds-modal [open]="showReschedule()" size="sm" (closed)="!busy() && showReschedule.set(false)"
  [ariaLabel]="'playbooks.runs.reschedule' | translate">
  <div class="rd__modal">
    <h2 class="ds-h2">{{ 'playbooks.runs.reschedule' | translate }}</h2>
    <p>{{ detail()?.run?.name }}</p>
    <form (submit)="submitReschedule($event)" class="rd__modal-form">
      <div class="ds-caption">
        <label for="rd-start">{{ 'playbooks.instantiate.startDate' | translate }} *</label>
        <ds-help-tip [text]="'fieldHelp.runs.startDate' | translate" />
      </div>
      <input cdkFocusInitial required type="date" [(ngModel)]="reschedDate" name="nd" id="rd-start" class="rd__input"
        [disabled]="busy()" [attr.aria-invalid]="reschedErr() && !reschedDate || null"
        [attr.aria-describedby]="reschedErr() ? 'rd-error' : 'rd-hint'" (ngModelChange)="reschedErr.set('')" />
      <p class="ds-hint" id="rd-hint">{{ 'runs.shiftHint' | translate }}</p>
      @if (reschedErr()) { <div class="rd__error" role="alert" id="rd-error">{{ reschedErr() }}</div> }
      <div class="rd__modal-actions">
        <ds-button type="submit" size="toolbar" variant="primary" [loading]="busy()">{{ 'common.save' | translate }}</ds-button>
        <ds-button type="button" size="toolbar" variant="ghost" [disabled]="busy()" (click)="showReschedule.set(false)">
          {{ 'common.cancel' | translate }}
        </ds-button>
      </div>
    </form>
  </div>
</ds-modal>
  `,
  styles: [`
    .rd__head-actions, .rd__notice, .rd__progress, .rd__modal-actions {
      display: flex; align-items: center; flex-wrap: wrap; gap: 0.625rem;
    }
    .rd__progress { margin-bottom: 0.875rem; font-size: 0.875rem; }
    .rd__progress ds-progress { flex: 1; }
    .rd__compact { order: -1; }
    .rd__status--active { --chip-fg: var(--status-in-progress-fg); --chip-bg: var(--status-in-progress-bg); }
    .rd__status--done { --chip-fg: var(--status-done-fg); --chip-bg: var(--status-done-bg); }
    .rd__filters { display: flex; flex-wrap: wrap; gap: 0.25rem; }
    .rd__filters button {
      background: transparent; color: var(--text-secondary); font: inherit; font-size: 0.875rem;
      border: 1px solid transparent; border-radius: var(--radius-sm); min-height: 2.25rem;
      padding: 0.25rem 0.625rem; cursor: pointer;
    }
    .rd__filters button:hover { background: var(--surface-sunken); }
    .rd__filters button[aria-pressed=true] {
      color: var(--text-primary); background: var(--surface-raised);
      border-color: var(--border-default); font-weight: 600;
    }
    .rd__filters span { margin-inline-start: 0.25rem; }
    .rd__list { container-type: inline-size; min-width: 0; }
    .rd__list table { table-layout: fixed; width: 100%; }
    .rd__list th:nth-child(2) { width: 23%; }
    .rd__list th:nth-child(3) { width: 8rem; }
    .rd__list th:last-child { width: 9.5rem; }
    .rd__list .rd__row td {
      white-space: normal; overflow-wrap: anywhere; vertical-align: top; padding-block: 0.875rem;
      font-family: var(--font-sans); font-size: 0.875rem; line-height: 1.45;
    }
    .rd__row { background: var(--surface-raised); }
    .rd__interactive { cursor: pointer; }
    .rd__interactive:hover { background: var(--surface-sunken); }
    .rd__title { display: flex; align-items: baseline; gap: 0.5rem; font-weight: 600; }
    .rd__num, .rd__role, .rd__deps, .rd__missing {
      color: var(--text-secondary); font-size: 0.8125rem; font-weight: 400;
    }
    .rd__role { margin-top: 0.125rem; }
    .rd__deps { margin-top: 0.5rem; }
    .rd__deps > div { margin-block: 0.125rem; }
    .rd__list a { color: inherit; text-decoration: none; }
    .rd__deps a, .rd__list a:hover { text-decoration: underline; text-underline-offset: 0.15em; }
    .rd__list a:focus-visible, .rd__filters button:focus-visible, .rd__input:focus {
      outline: 2px solid var(--accent); outline-offset: 2px;
    }
    .rd__late { display: block; font-size: 0.75rem; }
    .rd__warning, .rd__error { color: var(--status-blocked-fg); }
    .rd__caption { display: none; }
    @container (max-width: 45rem) {
      .rd__list table, .rd__list tbody { display: block; }
      .rd__list thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
      .rd__row { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.625rem;
        padding: 0.875rem; border-radius: var(--radius-md); box-shadow: var(--shadow-card); }
      .rd__row + .rd__row { margin-top: 0.625rem; }
      .rd__list .rd__row td { display: block; padding: 0; border: 0; min-width: 0; }
      .rd__list .rd__row .rd__person, .rd__list .rd__row .rd__date {
        display: grid; grid-template-columns: 6rem minmax(0, 1fr); gap: 0.5rem; align-items: baseline;
      }
      .rd__caption { display: block; color: var(--text-secondary); }
      .rd__late { display: inline; }
    }
    @media (max-width: 767.98px) {
      .rd__filters { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .rd__filters button { min-height: 2.5rem; padding-inline: 0.125rem; font-size: 0.8125rem; }
    }
    .rd__modal { padding: 1.25rem; overflow-wrap: anywhere; }
    .rd__modal p { margin: 0.5rem 0 1rem; }
    .rd__input { width: 100%; min-width: 0; box-sizing: border-box; height: 2.5rem; padding-inline: 0.75rem;
      margin-top: 0.25rem; border: 1px solid var(--border-default); border-radius: var(--radius-sm);
      background: var(--surface-canvas); color: var(--text-primary); font: inherit; }
    .rd__error { margin-bottom: 0.875rem; font-size: 0.875rem; }
  `]
})
export class RunDetailComponent implements OnInit, OnDestroy {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly pbStore = inject(PlaybooksStore);
  private readonly tasksStore = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toasts = inject(ToastService);
  private readonly org = inject(OrgStore);
  private readonly i18n = inject(TranslationService);
  private readonly sub = new Subscription();
  private loadSub?: Subscription;
  private runId = '';
  private generation = 0;

  readonly detail = this.pbStore.runDetail;
  readonly loading = signal(true);
  readonly notFound = signal(false);
  readonly loadError = signal(false);
  readonly filter = signal<'all' | 'mine' | 'overdue' | 'blocked'>('all');
  readonly showReschedule = signal(false);
  readonly operation = signal<'reschedule' | 'cancel' | 'delete' | null>(null);
  readonly pending = computed(() => !!this.operation());
  readonly busy = computed(() => this.operation() === 'reschedule');
  readonly reschedErr = signal('');
  readonly panel = taskPanelUrlState();
  readonly selectedTaskId = this.panel.openTaskId;
  reschedDate = '';

  readonly canStop = computed(() => {
    const run = this.detail()?.run;
    return run?.status === 'active' && (this.session.isSystemAdmin() || this.session.user()?.email === run.createdBy);
  });

  readonly moreActions = computed<DsMenuAction[]>(() => {
    this.i18n.lang();
    const out: DsMenuAction[] = [];
    if (this.canStop()) {
      out.push({ key: 'cancel', icon: 'cancel', label: this.translate.instant('playbooks.runs.cancelAction'),
        danger: true, disabled: this.pending() });
    }
    if (this.session.isSystemAdmin()) {
      out.push({ key: 'delete', icon: 'delete_forever', label: this.translate.instant('playbooks.runs.deleteAction'),
        danger: true, disabled: this.pending() });
    }
    return out;
  });

  readonly index = computed(() => new Map(this.detail()?.steps.map((step, i) =>
    [step.stepId, {step, number: i + 1}] as const)));

  private readonly groups = computed(() => {
    const all = this.detail()?.steps ?? [];
    const email = this.session.user()?.email;
    return {
      all,
      mine: all.filter(s => s.task && (s.task.mine ?? (!!email && s.task.responsibleEmail === email))),
      overdue: all.filter(s => s.task && this.isOverdue(s.task)),
      blocked: all.filter(s => s.task?.status === 'blocked')
    };
  });
  readonly filters = computed(() => (['all', 'mine', 'overdue', 'blocked'] as const)
    .map(key => ({key, count: this.groups()[key].length})));
  readonly visibleSteps = computed(() => this.groups()[this.filter()]);

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe({error: () => undefined});
    this.sub.add(this.route.paramMap.subscribe(params => {
      this.runId = params.get('id') ?? '';
      this.generation++;
      this.operation.set(null);
      this.resetModal();
      this.filter.set('all');
      this.pbStore.clearRunDetail();
      this.reload();
    }));
    // Coalesce the HTTP result and its socket echo. The panel loads its own
    // task on demand; opening a run never needs the global task list.
    this.sub.add(merge(this.pbStore.runChanged, this.tasksStore.linkedRunChanged).pipe(
      filter(id => !id || id === this.runId), debounceTime(180)
    ).subscribe(() => {
      if (!this.pending()) this.reload();
    }));
  }

  ngOnDestroy(): void {
    this.generation++;
    this.sub.unsubscribe();
    this.loadSub?.unsubscribe();
    this.pbStore.clearRunDetail();
  }

  reload(): void {
    this.loadSub?.unsubscribe();
    this.loading.set(!this.detail());
    this.notFound.set(false);
    if (!this.detail()) this.loadError.set(false);
    this.loadSub = this.pbStore.loadRunDetail(this.runId).subscribe({
      next: () => {
        this.loadError.set(false);
        this.loading.set(false);
        if (!this.canStop() && !this.busy()) this.resetModal();
      },
      error: e => {
        this.loading.set(false);
        if ([401, 403, 404].includes(e.status)) this.pbStore.clearRunDetail();
        if (e.status === 404) this.notFound.set(true);
        else this.loadError.set(true);
        if (!this.busy()) this.resetModal();
      }
    });
  }

  stepRoleLabel(s: RunStepInfo): string {
    return s.ownerUnitId ? this.org.nameOf(s.ownerUnitId) : (s.ownerRole ?? '');
  }

  assignees(task: RunTaskRef): string {
    return task.responsible?.map(p => p.name || p.email).join(', ') || task.responsibleEmail || '';
  }

  // Generated run deadlines are calendar days at midnight UTC. A manually
  // chosen time of day remains a local timestamp.
  deadlineZone(value: string): string | undefined {
    return /T00:00:00(?:\.0+)?Z$/.test(value) ? 'UTC' : undefined;
  }

  isOverdue(task: RunTaskRef): boolean { return overdueForDoer(task); }

  openTask(s: RunStepInfo, event: MouseEvent): void {
    if (s.task && !(event.target as Element).closest('a')) this.panel.open(s.task.id);
  }

  private resetModal(): void {
    this.showReschedule.set(false);
    this.reschedErr.set('');
    this.reschedDate = '';
  }

  openReschedule(): void {
    const d = this.detail();
    if (!d || !this.canStop() || this.pending() || this.loadError()) return;
    this.reschedDate = d.run.startDate.slice(0, 10);
    this.reschedErr.set('');
    this.showReschedule.set(true);
  }

  submitReschedule(e: Event): void {
    e.preventDefault();
    if (!this.showReschedule() || this.pending() || !this.canStop()) return;
    if (!this.reschedDate) {
      this.reschedErr.set(this.translate.instant('playbooks.dateRequired'));
      (e.currentTarget as HTMLFormElement).querySelector('input')?.focus();
      return;
    }
    const generation = this.generation;
    this.loadSub?.unsubscribe();
    this.operation.set('reschedule');
    this.reschedErr.set('');
    this.pbStore.reschedule(this.runId, new Date(this.reschedDate).toISOString()).subscribe({
      next: () => {
        if (generation !== this.generation) return;
        this.operation.set(null);
        this.resetModal();
        this.toasts.success(this.translate.instant('runs.shifted'));
        this.reload();
      },
      error: e => {
        if (generation !== this.generation) return;
        this.operation.set(null);
        this.reschedErr.set(this.failure(e));
      }
    });
  }

  private failure(e: {status: number; error?: {code?: string}}): string {
    const code = e.status === 403 ? 'forbidden' : e.status === 404 ? 'not_found'
      : e.error?.code === 'not_active' ? 'not_active' : 'other';
    return this.translate.instant('playbooks.failure.' + code);
  }

  async runMore(key: string): Promise<void> {
    const d = this.detail();
    if (!d || this.pending() || this.loadError() || this.showReschedule()) return;
    if (key !== 'cancel' && key !== 'delete') return;
    if (key === 'delete' ? !this.session.isSystemAdmin() : !this.canStop()) return;
    const generation = this.generation;
    const confirmed = await this.dialogs.ask({
      message: this.translate.instant('playbooks.runs.' + key + 'Confirm', {name: d.run.name, count: d.summary.total}),
      confirmLabel: this.translate.instant('playbooks.runs.' + key + 'Action'),
      cancelLabel: this.translate.instant('common.back'), danger: true
    });
    if (!confirmed || generation !== this.generation || this.pending() || this.loadError()
      || this.detail()?.run.id !== d.run.id || (key === 'cancel' && !this.canStop())) return;
    this.loadSub?.unsubscribe();
    this.operation.set(key);
    const action = key === 'delete' ? this.pbStore.deleteRun(d.run.id) : this.pbStore.cancelRun(d.run.id);
    action.subscribe({
      next: () => {
        if (generation !== this.generation) return;
        this.operation.set(null);
        if (key === 'delete') {
          this.toasts.success(this.translate.instant('playbooks.runs.deleted'));
          void this.router.navigate(['/playbooks']);
        } else {
          this.toasts.success(this.translate.instant('runs.cancelled'));
          this.reload();
        }
      },
      error: e => {
        if (generation !== this.generation) return;
        this.operation.set(null);
        this.toasts.danger(this.failure(e));
      }
    });
  }
}
