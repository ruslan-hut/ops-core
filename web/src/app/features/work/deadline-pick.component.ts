import { ChangeDetectionStrategy, Component, ElementRef, LOCALE_ID, computed, inject, input, output, signal, viewChild } from '@angular/core';
import { formatDate } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { PermissionService } from '../../core/permissions.service';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DeadlinePreset, DEADLINE_PRESETS, shiftDeadline, onDate } from './deadline-shift';
import { TaskMovesService, toastTitle } from './task-moves.service';
import { restoreRowFocus } from './row-focus';
import { openListOnKey } from './select-keys';
import { overdueForDoer } from '../../shared/task-overdue';

/**
 * <op-deadline-pick [task]> — a task's deadline that moves the way its status
 * does: click the date, a list drops down — "+1 day", "+2 days", "+3 days",
 * "+week", "by Friday", each with the day it lands on — and the pick applies
 * at once, with Undo in the toast. "Date…" at the bottom opens the calendar.
 * The time of day stays what it was (18:00 for a task that had none).
 *
 * Who may set the deadline (whoever manages the task) gets that. An assignee
 * who can't gets the same list as a request: the pick opens a short form for
 * the reason, which whoever manages the task decides. Everyone else just reads
 * the date. One control for the task card, My Tasks and the table.
 */
@Component({
  selector: 'op-deadline-pick',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LiveDatePipe, FormsModule, TranslateModule, IconComponent, ButtonComponent, ModalComponent],
  host: { '(click)': '$event.stopPropagation()', '(keydown.enter)': '$event.stopPropagation()', '(keydown.space)': '$event.stopPropagation()' },
  template: `
    @if (mode() !== 'none') {
      <span class="dp" [class.dp--bad]="overdue()">
        <!-- The current date is a selected, hidden-from-list first option, so
             the closed select reads as the date and every pick is a change. -->
        <select #control class="dp__select ds-tabular" [disabled]="busy()" (keydown)="openListOnKey($event)" (change)="onSelect($event)"
                (mousedown)="tick()" (focus)="tick()"
                [attr.aria-label]="(mode() === 'set' ? 'deadlinePick.change' : 'deadlinePick.ask') | translate"
                [title]="(mode() === 'set' ? 'deadlinePick.change' : 'deadlinePick.ask') | translate">
          <option value="" [selected]="true" disabled hidden>{{ task().deadline ? (task().deadline | date:format()) : ('deadlinePick.none' | translate) }}</option>
          @for (o of options(); track o.preset) {
            <option [value]="o.preset" [selected]="false">{{ ('deadlinePick.preset.' + o.preset) | translate }} · {{ o.day }}</option>
          }
          <option value="date" [selected]="false">{{ 'deadlinePick.pickDate' | translate }}</option>
        </select>
        <ds-icon [name]="mode() === 'set' ? 'expand_more' : 'more_time'" [size]="14" class="dp__caret" />
        <!-- The calendar behind "Date…": never clicked directly, opened with
             showPicker() so it drops from the control itself. -->
        <input #dateInput type="date" class="dp__native" tabindex="-1" aria-hidden="true"
               [min]="todayIso" (change)="onNativeDate($event)" />
      </span>
    } @else {
      <span class="dp__plain ds-tabular" [class.dp--bad]="overdue()">
        {{ task().deadline ? (task().deadline | date:format()) : '—' }}
      </span>
    }
    @if (pending() && showPending()) {
      <span class="dp__pending"><ds-icon name="schedule" [size]="12" />{{ 'deadlinePick.pending' | translate }}</span>
    }

    <ds-modal [open]="open()" size="sm" (closed)="close()"
              [ariaLabel]="(mode() === 'set' ? 'deadlinePick.titleSet' : 'deadlinePick.titleAsk') | translate">
      <header class="ds-modal__header">
        <h2 class="ds-h3 dp__title">{{ (mode() === 'set' ? 'deadlinePick.titleSet' : 'deadlinePick.titleAsk') | translate }}</h2>
      </header>
      <div class="ds-modal__body dp__body">
        <p class="dp__task">{{ task().title }}</p>
        <p class="dp__now ds-hint">
          {{ 'deadlinePick.current' | translate }}:
          <b class="ds-tabular">{{ task().deadline ? (task().deadline | date:'EEE, dd.MM.yyyy · HH:mm') : '—' }}</b>
        </p>
        <div class="dp__chips" role="group" [attr.aria-label]="'deadlinePick.titleSet' | translate">
          @for (p of presets; track p) {
            <button type="button" class="dp__chip" [class.dp__chip--on]="choice() === p" (click)="pick(p)">
              {{ ('deadlinePick.preset.' + p) | translate }}
            </button>
          }
          <label class="dp__chip dp__chip--date" [class.dp__chip--on]="choice() === 'date'">
            <ds-icon name="calendar_month" [size]="14" />
            <span class="dp__sr">{{ 'deadlinePick.date' | translate }}</span>
            <input type="date" [min]="todayIso" [ngModel]="dateValue()" (ngModelChange)="pickDate($event)" />
          </label>
        </div>
        @if (target(); as d) {
          <p class="dp__preview">
            <ds-icon name="arrow_forward" [size]="16" />
            <span class="ds-tabular">{{ d | date:'EEEE, dd.MM.yyyy · HH:mm' }}</span>
          </p>
        }
        @if (mode() === 'ask') {
          <label class="dp__reason">
            <span class="ds-caption">{{ 'taskPanel.deadlineRequest.reason' | translate }}</span>
            <textarea rows="2" [(ngModel)]="reason"
                      [placeholder]="'taskPanel.deadlineRequest.reasonPlaceholder' | translate"></textarea>
          </label>
          <p class="ds-hint dp__note">{{ 'deadlinePick.askNote' | translate }}</p>
        }
      </div>
      <footer class="ds-modal__footer">
        <ds-button variant="ghost" (click)="close()">{{ 'common.cancel' | translate }}</ds-button>
        <ds-button variant="primary" [loading]="busy()"
                   [disabled]="!target() || (mode() === 'ask' && !reason.trim())"
                   (click)="submit()">
          {{ (mode() === 'set' ? 'common.save' : 'taskPanel.deadlineRequest.submit') | translate }}
        </ds-button>
      </footer>
    </ds-modal>
  `,
  styles: [`
    :host { display: inline-flex; align-items: center; gap: 0.375rem; flex-wrap: wrap; }
    /* The dialog is an overlay: its empty host must not take a gap, or wrap
       onto a line of its own and push the date off the row's centre. */
    ds-modal { display: contents; }
    .dp {
      position: relative; display: inline-flex; align-items: center;
      margin: -0.125rem -0.375rem; border: 1px solid transparent; border-radius: var(--radius-sm);
    }
    .dp:hover { border-color: var(--border-strong); background: var(--surface-raised); }
    /* Keyboard focus is a ring, as on the status pick next to it — the hover
       tint alone is too quiet to find with the Tab key. */
    .dp:focus-within {
      border-color: var(--border-strong); background: var(--surface-raised);
      outline: 2px solid var(--accent); outline-offset: 1px;
    }
    .dp__select {
      appearance: none; -webkit-appearance: none;
      background: transparent; border: none; color: inherit; font: inherit;
      height: 32px; padding: 0 1.25rem 0 0.375rem; cursor: pointer; white-space: nowrap;
      /* As wide as the date it shows, not as its longest hidden choice —
         otherwise a table's deadline column holds ~60px of nothing. */
      field-sizing: content;
    }
    /* The ring is drawn by .dp:focus-within, around the whole control. */
    .dp__select:focus { outline: none; }
    .dp__select:disabled { cursor: progress; opacity: 0.6; }
    .dp__select option { color: var(--text-primary); background: var(--surface-overlay); font-weight: 400; }
    .dp__caret { position: absolute; right: 0.25rem; pointer-events: none; color: var(--text-muted); }
    .dp:hover .dp__caret, .dp:focus-within .dp__caret { color: var(--accent); }
    .dp__native {
      position: absolute; left: 0; bottom: 0; width: 100%; height: 1px;
      opacity: 0; pointer-events: none; border: 0; padding: 0;
    }
    @media (min-width: 768px) { .dp__select { height: 26px; } }
    .dp--bad { color: var(--status-blocked-fg); font-weight: 500; }
    .dp__plain { white-space: nowrap; }
    .dp__pending {
      display: inline-flex; align-items: center; gap: 0.1875rem;
      font-size: 0.6875rem; color: var(--status-review-fg);
    }
    .dp__title { margin: 0; }
    /* Rendered inside table cells and right-aligned card corners: reset. */
    .dp__body { display: grid; gap: 0.875rem; text-align: left; }
    .dp__task { margin: 0; font-weight: 500; }
    .dp__now { margin: 0; }
    .dp__chips { display: flex; flex-wrap: wrap; gap: 0.5rem; }
    .dp__chip {
      display: inline-flex; align-items: center; gap: 0.375rem; min-height: 36px;
      padding: 0 0.875rem; border-radius: var(--radius-pill);
      border: 1px solid var(--border-default); background: var(--surface-sunken);
      color: var(--text-primary); font: inherit; font-size: 0.875rem; cursor: pointer;
    }
    .dp__chip:hover { border-color: var(--accent); }
    .dp__chip:focus-visible, .dp__chip:has(input:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
    .dp__chip--on { border-color: var(--accent); background: var(--accent-soft); color: var(--accent); font-weight: 600; }
    .dp__chip--date input {
      border: none; background: transparent; color: inherit; font: inherit; min-width: 0; width: 8.5rem;
    }
    /* The ring is on the chip around it (:has(input:focus-visible)). */
    .dp__chip--date input:focus { outline: none; }
    .dp__sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    .dp__preview {
      margin: 0; display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.75rem; border-radius: var(--radius-md);
      background: var(--accent-soft); color: var(--accent); font-weight: 600;
    }
    .dp__reason { display: grid; gap: 0.25rem; }
    .dp__reason textarea {
      font: inherit; padding: 0.5rem 0.625rem; border-radius: var(--radius-md);
      border: 1px solid var(--border-strong); background: var(--surface-raised); color: var(--text-primary);
      resize: vertical;
    }
    /* Focus reads like a ds-input: accent border plus the soft ring. */
    .dp__reason textarea:focus-visible {
      outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .dp__note { margin: 0; }
  `],
})
export class DeadlinePickComponent {
  readonly task = input.required<TaskSummary>();
  /** How the date reads where the control sits (DatePipe format). */
  readonly format = input('d MMM, HH:mm');
  /** Whether to show "request pending" next to the date. */
  readonly showPending = input(true);

  /** A date was picked and is about to be sent. */
  readonly changing = output<void>();

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly moves = inject(TaskMovesService);
  private readonly perms = inject(PermissionService);
  private readonly tasks = inject(TasksStore);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly locale = inject(LOCALE_ID);
  private readonly dateInput = viewChild<ElementRef<HTMLInputElement>>('dateInput');
  private readonly control = viewChild<ElementRef<HTMLSelectElement>>('control');

  protected readonly openListOnKey = openListOnKey;
  protected readonly presets = DEADLINE_PRESETS;
  protected readonly todayIso = isoDay(new Date());

  /** set — may change it; ask — may request a change; none — read only. */
  protected readonly mode = computed<'set' | 'ask' | 'none'>(() => {
    const t = this.task();
    if (t.status === 'closed' || t.status === 'archived') return 'none';
    if (this.perms.canEditTask(t)) return 'set';
    if (this.perms.canRequestDeadlineChange(t)) return 'ask';
    return 'none';
  });
  /** Each preset with the day it lands on, so the list reads "+1 day · Fri 06.11". */
  protected readonly options = computed(() => {
    const cur = this.task().deadline;
    const now = new Date(this.openedAt());
    return this.presets.map((preset) => ({
      preset,
      day: formatDate(shiftDeadline(cur, preset, now), 'EEE dd.MM', String(this.locale)),
    }));
  });
  protected readonly pending = computed(() => !!this.perms.pendingDeadlineRequest(this.task()));
  protected readonly overdue = computed(() => {
    return overdueForDoer(this.task());
  });

  /** When the list was last reached for. The labels ("+1 day · Fri 06.11")
   *  are read off it, so a tab left open past midnight re-dates them. */
  private readonly openedAt = signal(Date.now());
  protected tick(): void { this.openedAt.set(Date.now()); }

  protected readonly open = signal(false);
  protected readonly choice = signal<DeadlinePreset | 'date' | null>(null);
  protected readonly target = signal<Date | null>(null);
  protected readonly busy = signal(false);
  protected readonly dateValue = computed(() => {
    const d = this.target();
    return d && this.choice() === 'date' ? isoDay(d) : '';
  });
  protected reason = '';

  /** Focus the control — the task panel's `d` shortcut lands here. */
  focusControl(): void { this.control()?.nativeElement.focus(); }

  protected onSelect(ev: Event): void {
    const select = ev.target as HTMLSelectElement;
    const v = select.value;
    select.value = '';
    if (!v) return;
    if (v === 'date') { this.openCalendar(); return; }
    const p = v as DeadlinePreset;
    if (this.mode() === 'set') { this.pickNow(shiftDeadline(this.task().deadline, p, new Date())); return; }
    this.openForm();
    this.pick(p);
  }

  /** "Date…": the native calendar for whoever sets the deadline; the form
   *  (with its own date field) where a reason is needed or the browser has
   *  no showPicker. */
  private openCalendar(): void {
    const el = this.dateInput()?.nativeElement;
    if (this.mode() === 'set' && el && typeof el.showPicker === 'function') {
      el.value = this.task().deadline ? isoDay(new Date(this.task().deadline!)) : '';
      try { el.showPicker(); return; } catch { /* no user activation left: fall through */ }
    }
    this.openForm();
  }

  protected onNativeDate(ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    if (v) this.pickNow(onDate(this.task().deadline, v));
  }

  private openForm(): void {
    this.choice.set(null);
    this.target.set(null);
    this.reason = '';
    this.open.set(true);
  }

  private pickNow(d: Date): void {
    this.changing.emit();
    this.apply(d);
  }

  /** Set the deadline now; the toast offers the old one back. A retry comes
   *  here from the toast, when this row may be gone: nothing is emitted. */
  private apply(d: Date, t = this.task()): void {
    if (this.busy()) return;
    const before = t.deadline ?? null;
    this.busy.set(true);
    this.tasks.patch(t.id, { deadline: d.toISOString() }, { ownFailure: true }).subscribe({
      next: () => {
        this.settle();
        this.toasts.show(this.translate.instant('deadlinePick.moved', { title: toastTitle(t.title), date: dayMonthYear(d) }), {
          variant: 'success',
          duration: 6000,
          ...(before ? {
            actionLabel: this.translate.instant('deadlinePick.undo'),
            onAction: () => this.putBack(t, before, d.toISOString()),
          } : {}),
        });
      },
      error: (e) => {
        this.settle();
        this.moves.failed(t, e, this.moves.editErrorText(e), (now) => {
          if (sameTime(now.deadline, t.deadline) || sameTime(now.deadline, d.toISOString())) this.apply(d, t);
          else this.moves.outdated(t);
        });
      },
    });
  }

  private putBack(t: TaskSummary, deadline: string, undone: string): void {
    this.tasks.patch(t.id, { deadline }, { ownFailure: true }).subscribe({
      error: (e) => this.moves.failed(t, e, this.moves.editErrorText(e), (now) => {
        if (sameTime(now.deadline, undone) || sameTime(now.deadline, deadline)) this.putBack(t, deadline, undone);
        else this.moves.outdated(t);
      }),
    });
  }

  private settle(): void {
    this.busy.set(false);
    restoreRowFocus(this.host.nativeElement);
  }

  private refused(e: unknown): void {
    const text = this.moves.editErrorText(e);
    if (text) this.toasts.danger(text);
  }

  protected close(): void { this.open.set(false); }

  protected pick(p: DeadlinePreset): void {
    this.choice.set(p);
    this.target.set(shiftDeadline(this.task().deadline, p, new Date()));
  }

  protected pickDate(v: string): void {
    if (!v) return;
    this.choice.set('date');
    this.target.set(onDate(this.task().deadline, v));
  }

  protected submit(): void {
    const d = this.target();
    if (!d || this.busy()) return;
    const t = this.task();
    const iso = d.toISOString();
    const when = dayMonthYear(d);
    this.changing.emit();
    this.busy.set(true);
    const done = (key: string) => {
      this.busy.set(false);
      this.open.set(false);
      this.toasts.success(this.translate.instant(key, { title: toastTitle(t.title), date: when }));
    };
    const fail = (e: unknown) => {
      this.busy.set(false);
      this.refused(e);
    };
    if (this.mode() === 'set') {
      this.tasks.patch(t.id, { deadline: iso }).subscribe({ next: () => done('deadlinePick.moved'), error: fail });
    } else {
      this.tasks.requestDeadlineChange(t.id, iso, this.reason.trim())
        .subscribe({ next: () => done('deadlinePick.asked'), error: fail });
    }
  }
}

/** DD.MM.YYYY, HH:mm — the company's date format, for the toast. */
function dayMonthYear(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getDate())}.${p(d.getMonth() + 1)}.${d.getFullYear()}, ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function isoDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function sameTime(a: string | undefined, b: string | undefined): boolean {
  return a === b || (!!a && !!b && Date.parse(a) === Date.parse(b));
}
