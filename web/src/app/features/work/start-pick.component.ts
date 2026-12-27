import { ChangeDetectionStrategy, Component, ElementRef, LOCALE_ID, computed, inject, input, viewChild, signal } from '@angular/core';
import { formatDate } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ToastService } from '../../../ui/primitives/toast.service';

/** When a start pick lands: 09:00 of the chosen day. */
const START_HOUR = 9;

export type StartPreset = 'today' | 'tomorrow' | 'plus2' | 'monday';
export const START_PRESETS: readonly StartPreset[] = ['today', 'tomorrow', 'plus2', 'monday'];

/** The day a preset means, at 09:00. Monday is next week's when today is Monday. */
export function startOn(preset: StartPreset, now: Date): Date {
  const d = new Date(now);
  d.setHours(START_HOUR, 0, 0, 0);
  const add = preset === 'today' ? 0 : preset === 'tomorrow' ? 1 : preset === 'plus2' ? 2
    : ((8 - d.getDay()) % 7) || 7;
  d.setDate(d.getDate() + add);
  return d;
}

/**
 * <op-start-pick [task]> — when to pick a task up, set the way a deadline is:
 * click, a list drops down (today / tomorrow / in 2 days / Monday, each with
 * its date, then "Date…" and "Clear"), and it applies at once. Reads
 * "Start: Mon 09.11" when set, "When to start?" when not — the question is the
 * point: a week-long deadline says nothing about when to begin. Read only for
 * whoever can't manage the task.
 */
@Component({
  selector: 'op-start-pick',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, IconComponent],
  host: { '(click)': '$event.stopPropagation()', '(keydown.enter)': '$event.stopPropagation()' },
  template: `
    @if (canSet()) {
      <span class="sp" [class.sp--empty]="!task().startDate">
        <ds-icon name="play_circle" [size]="14" class="sp__icon" />
        <select class="sp__select ds-tabular" [disabled]="busy()" (change)="onSelect($event)"
                [attr.aria-label]="'startPick.label' | translate">
          <option value="" [selected]="true" disabled hidden>{{ label() }}</option>
          @for (o of options(); track o.preset) {
            <option [value]="o.preset" [selected]="false">{{ ('startPick.preset.' + o.preset) | translate }} · {{ o.day }}</option>
          }
          <option value="date" [selected]="false">{{ 'deadlinePick.pickDate' | translate }}</option>
          @if (task().startDate) {
            <option value="clear" [selected]="false">{{ 'startPick.clear' | translate }}</option>
          }
        </select>
        <input #dateInput type="date" class="sp__native" tabindex="-1" aria-hidden="true" (change)="onNativeDate($event)" />
      </span>
    } @else if (task().startDate) {
      <span class="sp sp--ro ds-tabular">
        <ds-icon name="play_circle" [size]="14" class="sp__icon" />{{ label() }}
      </span>
    }
  `,
  styles: [`
    :host { display: inline-flex; min-width: 0; max-width: 100%; }
    .sp {
      position: relative; display: inline-flex; align-items: center; gap: 0.25rem; min-width: 0;
      padding: 0 0.25rem 0 0.375rem; border-radius: var(--radius-pill);
      border: 1px solid var(--border-subtle); background: var(--surface-raised);
      font-size: 0.75rem; color: var(--status-in-progress-fg);
    }
    .sp--empty { border-style: dashed; color: var(--text-muted); }
    .sp--ro { padding: 0.125rem 0.5rem; }
    .sp:hover:not(.sp--ro), .sp:focus-within { border-color: var(--accent); color: var(--accent); }
    .sp__icon { flex: none; }
    .sp__select {
      appearance: none; -webkit-appearance: none; border: none; background: transparent;
      color: inherit; font: inherit; height: 28px; padding: 0 0.25rem 0 0; cursor: pointer;
      min-width: 0; text-overflow: ellipsis;
    }
    .sp__select:focus { outline: none; }
    .sp__select option { color: var(--text-primary); background: var(--surface-overlay); }
    .sp__native { position: absolute; left: 0; bottom: 0; width: 100%; height: 1px; opacity: 0; pointer-events: none; border: 0; padding: 0; }
  `],
})
export class StartPickComponent {
  readonly task = input.required<TaskSummary>();

  private readonly perms = inject(PermissionService);
  private readonly tasks = inject(TasksStore);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly locale = inject(LOCALE_ID);
  private readonly dateInput = viewChild<ElementRef<HTMLInputElement>>('dateInput');

  protected readonly busy = signal(false);
  protected readonly canSet = computed(() => {
    const t = this.task();
    return t.status !== 'closed' && t.status !== 'archived' && this.perms.canEditTask(t);
  });

  protected readonly label = computed(() => {
    const s = this.task().startDate;
    return s
      ? this.translate.instant('startPick.set', { day: formatDate(s, 'EEE dd.MM', String(this.locale)) })
      : this.translate.instant('startPick.ask');
  });

  protected readonly options = computed(() => {
    this.task();
    const now = new Date();
    return START_PRESETS.map((preset) => ({
      preset, day: formatDate(startOn(preset, now), 'EEE dd.MM', String(this.locale)),
    }));
  });

  protected onSelect(ev: Event): void {
    const sel = ev.target as HTMLSelectElement;
    const v = sel.value;
    sel.value = '';
    if (!v) return;
    if (v === 'clear') { this.apply(null); return; }
    if (v === 'date') {
      const el = this.dateInput()?.nativeElement;
      if (el && typeof el.showPicker === 'function') {
        try { el.showPicker(); return; } catch { /* fall through */ }
      }
      return;
    }
    this.apply(startOn(v as StartPreset, new Date()));
  }

  protected onNativeDate(ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    if (!v) return;
    const [y, m, d] = v.split('-').map(Number);
    this.apply(new Date(y, m - 1, d, START_HOUR, 0, 0, 0));
  }

  private apply(d: Date | null): void {
    const t = this.task();
    if (d && t.deadline && d.getTime() >= Date.parse(t.deadline)) {
      this.toasts.warning(this.translate.instant('startPick.afterDeadline'));
      return;
    }
    this.busy.set(true);
    this.tasks.patch(t.id, { startDate: d ? d.toISOString() : null }).subscribe({
      next: () => {
        this.busy.set(false);
        this.toasts.success(d
          ? this.translate.instant('startPick.moved', { day: formatDate(d, 'EEEE, dd.MM', String(this.locale)) })
          : this.translate.instant('startPick.cleared'));
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }
}
