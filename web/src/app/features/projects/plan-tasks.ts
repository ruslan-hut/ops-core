import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, model, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { Subscription, map, switchMap, timer } from 'rxjs';
import { ButtonComponent, DsSelectOption, SelectComponent } from '../../../ui';
import { ApiService } from '../../core/api.service';
import { shortTaskRef, taskRefFromQuery } from '../../shared/task-ref';
import { TasksStore } from '../../state/tasks.store';

type TaskOption = { id: string; title: string };

@Component({
  selector: 'op-plan-tasks',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, TranslateModule, ButtonComponent, SelectComponent],
  styles: [`
    .row { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
    a { color: var(--accent); overflow-wrap: anywhere; }
  `],
  template: `
    @if (editing()) {
      <ds-select [remote]="true" [autoReset]="true" [options]="options()"
                 [label]="'projects.plan.tasks' | translate" [help]="'projects.plan.taskHelp' | translate"
                 [placeholder]="'projects.plan.search' | translate" [emptyText]="message() | translate"
                 (queryChange)="search($event)" (valueChange)="add($event)" />
      @if (failed()) {
        <div role="alert">{{ 'projects.plan.loadFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="search(query)">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
    }
    @for (id of ids(); track id) {
      <div class="row ds-body-sm">
        @let title = tasks.byId(id)?.title || picked.get(id) || shortRef(id);
        @if (editing()) {
          <span>{{ title }}</span>
          <ds-button size="sm" variant="ghost" (click)="remove(id)">{{ 'common.remove' | translate }}</ds-button>
        } @else {
          <a [routerLink]="['/work/list']" [queryParams]="{ open: id }">{{ title }}</a>
        }
      </div>
    }
    @if (hiddenCount()) {
      <span class="ds-hint">{{ 'projects.plan.hidden' | translate:{ count: hiddenCount() } }}</span>
    }
  `,
})
export class PlanTasks {
  readonly ids = model<string[]>([]);
  readonly hiddenCount = input<number>();
  readonly editing = input(false);
  protected readonly tasks = inject(TasksStore);
  private readonly api = inject(ApiService);
  private readonly destroyRef = inject(DestroyRef);
  private request?: Subscription;
  protected readonly options = signal<DsSelectOption[]>([]);
  protected readonly picked = new Map<string, string>();
  protected readonly failed = signal(false);
  protected readonly message = signal('projects.plan.search');
  protected query = '';
  protected readonly shortRef = shortTaskRef;

  protected search(query: string): void {
    this.request?.unsubscribe();
    this.query = query.trim();
    this.failed.set(false);
    this.options.set([]);
    this.message.set('common.loading');
    const ref = taskRefFromQuery(this.query);
    this.request = timer(180).pipe(
      switchMap(() => ref
        ? this.api.get<{ tasks: TaskOption[] }>(`/tasks/resolve/${encodeURIComponent(ref)}`).pipe(map(r => r.tasks))
        : this.api.get<TaskOption[]>('/tasks', { view: 'summary', search: this.query, limit: '20' })),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: rows => {
        this.options.set((rows ?? []).filter(t => !this.ids().includes(t.id))
          .map(t => ({ value: t.id, label: t.title, hint: t.id })));
        this.message.set('common.noData');
      },
      error: () => {
        this.failed.set(true);
        this.message.set('projects.plan.loadFailed');
      },
    });
  }

  protected add(id: string): void {
    const option = this.options().find(o => o.value === id);
    if (!option || this.ids().includes(id)) return;
    this.picked.set(id, option.label);
    this.ids.update(ids => [...ids, id]);
  }

  protected remove(id: string): void {
    this.ids.update(ids => ids.filter(i => i !== id));
  }
}
