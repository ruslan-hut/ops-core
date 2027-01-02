import { CdkTrapFocus } from '@angular/cdk/a11y';
import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, input, output, signal, untracked, viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { Subscription } from 'rxjs';
import { ButtonComponent, CardComponent, ChipComponent, IconComponent } from '../../../ui';
import { dialogOpen } from '../../../ui/overlay';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { PermissionService } from '../../core/permissions.service';
import { ProjectDetail, ProjectStatus, Task } from '../../shared/models';
import { PagedTasks } from '../../shared/paged-tasks';
import { overdueForDoer } from '../../shared/task-overdue';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { ProjectLink } from './project-link';
import { ProjectPlan } from './project-plan';

/** A project read beside or over the screen it was opened from: what it is
 *  for, its plan and its open tasks. The rest is on its page. */
@Component({
  selector: 'op-project-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CdkTrapFocus, RouterLink, TranslateModule, LiveDatePipe, ButtonComponent, CardComponent, ChipComponent,
    IconComponent, ProjectLink, ProjectPlan],
  host: {
    '(document:keydown.escape)': 'onEscape($event)',
    '[class.docked]': 'docked()',
    '[hidden]': 'covered()',
  },
  styleUrl: './project-panel.css',
  template: `
    @if (!docked()) { <div class="scrim" role="presentation" (click)="closed.emit()"></div> }
    <aside #dialog tabindex="-1" [cdkTrapFocus]="!docked() && !covered()" aria-labelledby="project-panel-title"
           [attr.role]="docked() ? null : 'dialog'" [attr.aria-modal]="docked() ? null : 'true'">
      <header>
        <div class="chips">
          @if (shown(); as p) {
            <ds-chip variant="status" [token]="statusToken(p.status)" size="sm">{{ ('projects.status.' + p.status) | translate }}</ds-chip>
            <ds-chip variant="neutral" size="sm">{{ ('projects.kind.' + p.kind) | translate }}</ds-chip>
            @if (p.mode) {
              <ds-chip variant="neutral" size="sm">{{ ('projects.plan.modes.' + p.mode) | translate }}</ds-chip>
            }
          }
        </div>
        <a class="page" [routerLink]="['/projects', projectId()]">
          <ds-icon name="open_in_full" [size]="18" />{{ 'projects.map.open' | translate }}
        </a>
        <ds-button size="icon" variant="ghost" [ariaLabel]="'common.close' | translate" (click)="closed.emit()">
          <ds-icon name="close" [size]="20" />
        </ds-button>
        <h2 id="project-panel-title" class="ds-h2">{{ shown()?.name || ('common.loading' | translate) }}</h2>
      </header>
      <div class="body">
        @if (failed()) {
          <p role="alert">{{ 'projects.errors.detailFailed' | translate }}
            <ds-button size="sm" variant="secondary" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </p>
        }
        @if (detail(); as d) {
          @if (d.description || d.why || d.successCriteria) {
            <ds-card padding="md">
              @if (d.description) { <p>{{ d.description }}</p> }
              @if (d.why) {
                <h3>{{ 'projects.create.why' | translate }}</h3>
                <p>{{ d.why }}</p>
              }
              @if (d.kind === 'initiative' && d.successCriteria) {
                <h3>{{ 'projects.create.successCriteria' | translate }}</h3>
                <p>{{ d.successCriteria }}</p>
              }
            </ds-card>
          }
          <ds-card padding="md">
            <dl class="ds-props">
              @if (d.parentId && store.byId(d.parentId); as parent) {
                <dt>{{ 'projects.create.parent' | translate }}</dt>
                <dd><op-project-link [project]="parent.id">{{ parent.name }}</op-project-link></dd>
              }
              @if (direction(); as name) {
                <dt>{{ 'projects.plan.direction' | translate }}</dt>
                <dd>{{ name }}</dd>
              }
              @if (d.responsible?.length) {
                <dt>{{ 'projects.create.responsible' | translate }}</dt>
                <dd>@for (p of d.responsible; track p.email) { <div>{{ p.name || p.email }}</div> }</dd>
              }
              @if (d.startDate || d.endDate) {
                <dt>{{ 'projects.detail.dates' | translate }}</dt>
                <dd class="ds-tabular">
                  {{ d.startDate?.slice(0, 10) | date:'d MMM y' }} – {{ d.endDate?.slice(0, 10) | date:'d MMM y' }}
                </dd>
              }
              @if (d.mode === 'retiring' && d.retireOn) {
                <dt>{{ 'projects.plan.retireOn' | translate }}</dt>
                <dd class="ds-tabular">{{ d.retireOn.slice(0, 10) | date:'d MMM y' }}</dd>
              }
              <dt>{{ 'projects.detail.tasks' | translate }}</dt>
              <dd class="ds-tabular">
                {{ 'projects.panel.progress' | translate: { done: d.summary.done, total: d.summary.total } }}
                @if (d.summary.overdue) {
                  <div class="bad">{{ 'projects.detail.overdue' | translate }}: {{ d.summary.overdue }}</div>
                }
                @if (d.summary.blocked) {
                  <div class="bad">{{ 'projects.detail.blocked' | translate }}: {{ d.summary.blocked }}</div>
                }
              </dd>
            </dl>
          </ds-card>
          <op-project-plan [project]="d" [editable]="editable()" />
          @if (d.initiatives?.length) {
            <ds-card padding="md">
              <h3 class="ds-h3">{{ 'projects.detail.initiatives' | translate }}</h3>
              <ul>
                @for (i of d.initiatives; track i.id) {
                  <li><op-project-link [project]="i.id">{{ i.name }}</op-project-link></li>
                }
              </ul>
            </ds-card>
          }
          <ds-card padding="md">
            <h3 class="ds-h3">{{ 'projects.panel.openTasks' | translate }} <span class="ds-tabular">{{ tasks.loaded() ? tasks.total() : '' }}</span></h3>
            <ul>
              @for (t of tasks.items(); track t.id) {
                <li class="task">
                  <op-project-link [task]="t.id">{{ t.title }}</op-project-link>
                  <ds-chip variant="status" [token]="t.status" size="sm">{{ ('task.status.' + t.status) | translate }}</ds-chip>
                  @if (t.deadline) {
                    <time class="ds-tabular" [class.bad]="overdue(t)">{{ t.deadline | date:'d MMM' }}</time>
                  }
                </li>
              }
            </ul>
            @if (tasks.failed()) {
              <p role="alert">{{ 'common.error' | translate }}
                <ds-button size="sm" variant="secondary" (click)="tasks.retry()">{{ 'common.retry' | translate }}</ds-button>
              </p>
            } @else if (tasks.loading() && !tasks.loaded()) {
              <p class="ds-hint">{{ 'common.loading' | translate }}</p>
            } @else if (!tasks.total()) {
              <p class="ds-hint">{{ 'projects.detail.activeTasksEmpty' | translate }}</p>
            } @else if (tasks.hasMore()) {
              <ds-button size="sm" variant="ghost" [disabled]="tasks.loading()" (click)="tasks.more()">{{ 'common.showMore' | translate }}</ds-button>
            }
          </ds-card>
        } @else if (!failed()) {
          <p class="ds-hint" role="status">{{ 'common.loading' | translate }}</p>
        }
      </div>
    </aside>
  `,
})
export class ProjectPanel {
  readonly projectId = input.required<string>();
  /** Beside the screen instead of over it. */
  readonly docked = input(false);
  /** A task opened from here stands in its place. */
  readonly covered = input(false);
  readonly closed = output<void>();

  protected readonly store = inject(ProjectsStore);
  private readonly permissions = inject(PermissionService);
  private readonly session = inject(SessionStore);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly dialog = viewChild.required<ElementRef<HTMLElement>>('dialog');
  private readonly plan = viewChild(ProjectPlan);
  private request?: Subscription;

  protected readonly detail = signal<ProjectDetail | null>(null);
  protected readonly failed = signal(false);
  private readonly listed = computed(() => this.store.map()?.projects.find(p => p.id === this.projectId())
    ?? this.store.byId(this.projectId()));
  protected readonly shown = computed(() => this.listed() ?? this.detail());
  protected readonly direction = computed(() => {
    const p = this.shown();
    const parent = this.store.map()?.projects.find(x => x.id === p?.parentId) ?? this.store.byId(p?.parentId ?? '');
    return p?.direction || parent?.direction || '';
  });
  protected readonly editable = computed(() => {
    const p = this.shown();
    return !!p && this.permissions.canEditProject(p);
  });
  protected readonly tasks = new PagedTasks<Task>((offset, limit) =>
    this.store.tasksPage(this.projectId(), 'active', offset, limit));

  constructor() {
    const opener = document.activeElement as HTMLElement | null;
    inject(DestroyRef).onDestroy(() => {
      this.request?.unsubscribe();
      this.tasks.dispose();
      // Docked, the page around it looks after the focus (ds-page).
      if (!this.docked() && opener?.isConnected && opener !== document.body) opener.focus({ preventScroll: true });
    });
    effect(() => {
      // Back from a task, which may have changed: read again.
      if (this.covered()) return;
      this.projectId();
      untracked(() => this.load());
    });
    effect(() => {
      if (this.covered() || this.docked()) return;
      const dialog = this.dialog().nativeElement;
      setTimeout(() => { if (!dialog.contains(document.activeElement)) dialog.focus({ preventScroll: true }); });
    });
  }

  busy(): boolean { return !!this.plan()?.busy(); }
  dirty(): boolean { return !!this.plan()?.dirty(); }

  protected load(): void {
    this.failed.set(false);
    this.request?.unsubscribe();
    this.request = this.store.get(this.projectId()).subscribe({
      next: d => this.detail.set(d),
      error: () => this.failed.set(true),
    });
    this.tasks.refresh();
  }

  protected overdue(t: Task): boolean {
    return overdueForDoer(t);
  }

  protected statusToken(status: ProjectStatus): string {
    return status === 'active' ? 'in_progress' : status === 'completed' ? 'done' : 'archived';
  }

  protected onEscape(e: Event): void {
    if (this.covered() || dialogOpen()) return;
    const at = e.target instanceof HTMLElement ? e.target : null;
    // Beside the screen, Esc in one of the screen's fields belongs to the field.
    if (this.docked() && at?.matches('input, textarea, select') && !this.host.contains(at)) return;
    this.closed.emit();
  }
}
