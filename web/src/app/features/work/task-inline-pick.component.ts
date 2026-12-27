import { ChangeDetectionStrategy, Component, ElementRef, computed, inject, input, output, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { PRIORITIES, Priority, TaskSummary, TaskStatus } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { MoveOption, TaskMovesService, toastTitle } from './task-moves.service';
import { restoreRowFocus } from './row-focus';
import { openListOnKey } from './select-keys';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PrioDotComponent } from '../../../ui/primitives/prio-dot.component';
import { ToastService } from '../../../ui/primitives/toast.service';

/**
 * <op-task-inline-pick field="status|priority"> — the status or priority of a
 * task, changeable right in a list row (My Tasks, the Work table) without
 * opening it: a native select, so a phone gets its own picker. Status wears
 * its chip's colours. Priority is text beside the shape mark of a board card,
 * filled only when critical, so a list has one coloured column and red keeps
 * its meaning. Read only, the same mark at the same size without the caret.
 *
 * Status lists every status, like the task panel: one pick reaches any the
 * reader may (PermissionService.statusRoute — the steps between are taken in
 * order), the rest show disabled with the reason. Blocking asks for a reason
 * and sending reviewed work back asks what to fix, the comment landing before
 * the move.
 * Priority is for whoever may edit the task (canEditTask). Without the
 * right the plain mark renders. Clicks stop here, so the row does not open.
 */
@Component({
  selector: 'op-task-inline-pick',
  standalone: true,
  imports: [TranslateModule, PrioDotComponent, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(click)': '$event.stopPropagation()', '(keydown)': 'onHostKey($event)' },
  template: `
    @if (options().length > 0) {
      <label class="tip" [class.tip--prio]="field() === 'priority'" [class.tip--status]="field() === 'status'"
             [class.tip--loud]="loud()" [style]="vars()">
        @if (field() === 'priority') { <ds-prio-dot class="tip__dot" aria-hidden="true" [priority]="task().priority" /> }
        <span class="tip__sr">{{ (field() === 'status' ? 'taskInline.changeStatus' : 'taskInline.changePriority') | translate }}</span>
        <!-- The current value is the selected option: bound per option,
             because a [value] on the select lands before the options exist
             and the browser shows the first one instead. -->
        <select class="tip__select" [disabled]="busy()" (keydown)="openListOnKey($event)" (change)="onChange($event)">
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
      <span class="tip tip--ro" [class.tip--prio]="field() === 'priority'" [class.tip--loud]="loud()" [style]="vars()">
        @if (field() === 'priority') { <ds-prio-dot class="tip__dot" aria-hidden="true" [priority]="task().priority" /> }
        <span class="tip__text">{{ label(current()) | translate }}</span>
      </span>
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
    .tip--prio:not(.tip--loud) {
      background: transparent; border-color: transparent; color: var(--text-secondary);
    }
    .tip--prio:not(.tip--loud, .tip--ro):hover { background: var(--surface-raised); border-color: var(--border-strong); }
    .tip--prio { padding-left: 0.375rem; }
    .tip--prio .tip__select { padding-left: 0.375rem; font-weight: 500; }
    .tip--loud .tip__select { font-weight: 600; }
    .tip__text {
      display: inline-flex; align-items: center; height: 32px; padding: 0 0.625rem;
      font-size: 0.75rem; font-weight: 600; white-space: nowrap;
    }
    .tip--prio .tip__text { padding-left: 0.375rem; }
    .tip--prio:not(.tip--loud) .tip__text { font-weight: 500; }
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
    /* On a phone the page's 16px controls cut the longest names at that
       width, down to the word they share: there each is as wide as its own. */
    @media (max-width: 767.98px) {
      .tip--status .tip__select { font-weight: 500; }
      @supports (field-sizing: content) {
        .tip--status .tip__select { width: auto; field-sizing: content; }
      }
    }
    .tip__sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    @media (min-width: 768px) { .tip__select, .tip__text { height: 26px; } }
  `],
})
export class TaskInlinePickComponent {
  readonly task = input.required<TaskSummary>();
  readonly field = input.required<'status' | 'priority'>();
  /** A value was picked and is about to be sent. */
  readonly changing = output<void>();

  private readonly tasks = inject(TasksStore);
  private readonly perms = inject(PermissionService);
  private readonly moves = inject(TaskMovesService);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly openListOnKey = openListOnKey;
  protected readonly busy = signal(false);
  protected readonly loud = computed(() => this.field() === 'priority' && this.task().priority === 'critical');

  protected readonly current = computed<string>(() =>
    this.field() === 'status' ? this.task().status : this.task().priority);

  /** Every status but the current one, with its route or why not. */
  protected readonly statusOptions = computed(() => this.moves.options(this.task()));

  /** The values offered besides the current one; for status, the ones that
   *  can be picked (no select at all when there are none). */
  protected readonly options = computed<string[]>(() => {
    const t = this.task();
    if (this.field() === 'status') return this.statusOptions().filter((o) => !o.block).map((o) => o.to);
    return this.perms.canEditTask(t) ? PRIORITIES.map((p) => p.key).filter((k) => k !== t.priority) : [];
  });

  protected statusText(o: MoveOption): string {
    const name = this.translate.instant('task.status.' + o.to);
    const hint = this.moves.optionHint(this.task(), o);
    return hint ? name + ' — ' + hint : name;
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
    this.changing.emit();
    if (this.field() === 'priority') this.setPriority(value as Priority);
    else await this.move(value as TaskStatus);
  }

  private setPriority(p: Priority, t = this.task()): void {
    this.busy.set(true);
    this.tasks.patch(t.id, { priority: p }, { ownFailure: true }).subscribe({
      next: () => {
        this.settle();
        this.toasts.success(this.translate.instant('taskInline.priorityChanged', {
          title: toastTitle(t.title),
          priority: this.translate.instant('task.priority.' + p),
        }));
      },
      error: (e) => {
        this.settle();
        this.moves.failed(t, e, this.moves.editErrorText(e), (now) => {
          if (now.priority === t.priority || now.priority === p) this.setPriority(p, t);
          else this.moves.outdated(t);
        });
      },
    });
  }

  private async move(to: TaskStatus): Promise<void> {
    this.busy.set(true);
    await this.moves.move(this.task(), to);
    this.settle();
  }

  private settle(): void {
    this.busy.set(false);
    restoreRowFocus(this.host.nativeElement);
  }
}
