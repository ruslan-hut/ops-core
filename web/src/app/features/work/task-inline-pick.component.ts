import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { PRIORITIES, Priority, TaskSummary, TaskStatus } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { TaskMovesService } from './task-moves.service';
import { MENU_STATUSES, RouteBlock } from '../../shared/status-route';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ToastService } from '../../../ui/primitives/toast.service';

/**
 * <op-task-inline-pick field="status|priority"> — the status or priority of a
 * task, changeable right in a list row (My Tasks, the Work table) without
 * opening it. It looks like the chip it replaces: a native select dressed in
 * the same --status-* / --priority-* tokens, so a phone gets its own picker.
 *
 * Status lists every status, like the task panel: one pick reaches any the
 * reader may (PermissionService.statusRoute — the steps between are taken in
 * order), the rest show disabled with the reason. Blocking asks for a reason
 * and sending reviewed work back asks what to fix, the comment landing before
 * the move.
 * Priority is for whoever may edit the task (canEditTask). Without the
 * right the plain chip renders. Clicks stop here, so the row does not open.
 */
@Component({
  selector: 'op-task-inline-pick',
  standalone: true,
  imports: [TranslateModule, ChipComponent, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(click)': '$event.stopPropagation()', '(keydown)': 'onHostKey($event)' },
  template: `
    @if (options().length > 0) {
      <label class="tip" [class.tip--prio]="field() === 'priority'" [class.tip--status]="field() === 'status'" [style]="vars()">
        <span class="tip__sr">{{ (field() === 'status' ? 'taskInline.changeStatus' : 'taskInline.changePriority') | translate }}</span>
        <!-- The current value is the selected option: bound per option,
             because a [value] on the select lands before the options exist
             and the browser shows the first one instead. -->
        <select class="tip__select" [disabled]="busy()" (change)="onChange($event)">
          <option [value]="current()" [selected]="true">{{ label(current()) | translate }}</option>
          @if (field() === 'status') {
            @for (o of statusOptions(); track o.to) {
              <option [value]="o.to" [selected]="false" [disabled]="!!o.block">{{ statusText(o) }}</option>
            }
          } @else {
            @for (o of options(); track o) {
              <option [value]="o" [selected]="false">{{ label(o) | translate }}</option>
            }
          }
        </select>
        <ds-icon name="expand_more" [size]="14" class="tip__caret" />
      </label>
    } @else {
      <ds-chip [variant]="field()" [token]="current()" size="sm">{{ label(current()) | translate }}</ds-chip>
    }
  `,
  styles: [`
    :host { display: inline-flex; }
    .tip {
      position: relative; display: inline-flex; align-items: center;
      background: var(--tip-bg); color: var(--tip-fg);
      border: 1px solid var(--tip-border); border-radius: var(--radius-pill);
    }
    .tip:focus-within { outline: 2px solid var(--accent); outline-offset: 1px; }
    .tip__select {
      appearance: none; -webkit-appearance: none;
      background: transparent; border: none; color: inherit;
      font: inherit; font-size: 0.75rem; font-weight: 600;
      height: 32px; padding: 0 1.5rem 0 0.625rem; cursor: pointer; max-width: 100%;
    }
    .tip__select:focus { outline: none; }
    .tip__select:disabled { cursor: progress; opacity: 0.6; }
    .tip__select option { color: var(--text-primary); background: var(--surface-overlay); }
    .tip__caret { position: absolute; right: 0.375rem; pointer-events: none; }
    /* A native select is as wide as its longest option, and a status option
       may carry its route or the reason it's off ("Closed: the reviewer
       signs off: ..."). One width for every row keeps the column even. */
    .tip--status .tip__select { width: 9.5rem; text-overflow: ellipsis; white-space: nowrap; overflow: hidden; }
    .tip__sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    @media (min-width: 768px) { .tip__select { height: 26px; } }
  `],
})
export class TaskInlinePickComponent {
  readonly task = input.required<TaskSummary>();
  readonly field = input.required<'status' | 'priority'>();

  private readonly tasks = inject(TasksStore);
  private readonly perms = inject(PermissionService);
  private readonly moves = inject(TaskMovesService);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly busy = signal(false);

  protected readonly current = computed<string>(() =>
    this.field() === 'status' ? this.task().status : this.task().priority);

  /** Every status but the current one, with its route or why not. */
  protected readonly statusOptions = computed(() => {
    const t = this.task();
    const out: { to: TaskStatus; via: TaskStatus[]; block?: RouteBlock }[] =
      MENU_STATUSES.filter((to) => to !== t.status).map((to) => {
        const r = this.perms.statusRoute(t, to);
        return 'path' in r ? { to, via: r.path.slice(0, -1) } : { to, via: [], block: r.block };
      });
    // Archiving is not a status to route to: one move, from a closed task.
    if (this.perms.canMoveTask(t, 'archived')) out.push({ to: 'archived', via: [] });
    return out;
  });

  /** The values offered besides the current one; for status, the ones that
   *  can be picked (no select at all when there are none). */
  protected readonly options = computed<string[]>(() => {
    const t = this.task();
    if (this.field() === 'status') return this.statusOptions().filter((o) => !o.block).map((o) => o.to);
    return this.perms.canEditTask(t) ? PRIORITIES.map((p) => p.key).filter((k) => k !== t.priority) : [];
  });

  protected statusText(o: { to: TaskStatus; via: TaskStatus[]; block?: RouteBlock }): string {
    const name = this.translate.instant('task.status.' + o.to);
    const t = this.task();
    if (o.block) {
      return name + ' — ' + this.translate.instant('statusRoute.block.' + o.block, {
        name: t.reviewer?.name || t.reviewer?.email || '',
      });
    }
    if (!o.via.length) return name;
    return name + ' — ' + this.translate.instant('statusRoute.via', {
      steps: o.via.map((s) => this.translate.instant('task.status.' + s)).join(' → '),
    });
  }

  protected label(v: string): string {
    return (this.field() === 'status' ? 'task.status.' : 'task.priority.') + v;
  }

  protected vars(): Record<string, string> {
    const k = this.current().replace(/_/g, '-');
    const fam = this.field() === 'status' ? 'status' : 'priority';
    return {
      '--tip-bg': `var(--${fam}-${k}-bg)`,
      '--tip-fg': `var(--${fam}-${k}-fg)`,
      '--tip-border': fam === 'status' ? `var(--status-${k}-border)` : 'transparent',
    };
  }

  /** Enter / Space on the select must not reach the row's "open" handler. */
  protected onHostKey(e: KeyboardEvent): void {
    if (e.key === 'Enter' || e.key === ' ') e.stopPropagation();
  }

  protected async onChange(ev: Event): Promise<void> {
    const select = ev.target as HTMLSelectElement;
    const value = select.value;
    select.value = this.current();
    if (value === this.current()) return;
    if (this.field() === 'priority') this.setPriority(value as Priority);
    else await this.move(value as TaskStatus);
  }

  private setPriority(p: Priority): void {
    const t = this.task();
    this.busy.set(true);
    this.tasks.patch(t.id, { priority: p }).subscribe({
      next: () => {
        this.busy.set(false);
        this.toasts.success(this.translate.instant('taskInline.priorityChanged', {
          priority: this.translate.instant('task.priority.' + p),
        }));
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }

  private async move(to: TaskStatus): Promise<void> {
    this.busy.set(true);
    await this.moves.move(this.task(), to);
    this.busy.set(false);
  }
}
