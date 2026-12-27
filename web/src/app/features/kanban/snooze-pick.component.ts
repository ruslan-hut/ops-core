import {
  ChangeDetectionStrategy, Component, ElementRef, LOCALE_ID,
  computed, inject, input, signal, viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { formatDate } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { taskSnoozeDue, taskSnoozed } from '../../shared/task-snooze';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { ToastService } from '../../../ui/primitives/toast.service';

/** Where a snooze lands: 09:00 of the chosen day — the reminder is for when
 *  work resumes, not for when something is due. Mirrors mcpserver's
 *  startHour, which the agent's bare YYYY-MM-DD is read at. */
const SNOOZE_HOUR = 9;

export type SnoozePreset = 'tomorrow' | 'plus2' | 'monday' | 'week';
export const SNOOZE_PRESETS: readonly SnoozePreset[] = ['tomorrow', 'plus2', 'monday', 'week'];

/**
 * The moment a preset means, at 09:00. Monday is next week's when today is
 * already Monday — "until Monday" never means "in five minutes".
 */
export function snoozeOn(preset: SnoozePreset, now: Date): Date {
  const d = new Date(now);
  d.setHours(SNOOZE_HOUR, 0, 0, 0);
  const add = preset === 'tomorrow' ? 1
    : preset === 'plus2' ? 2
    : preset === 'week' ? 7
    : ((8 - d.getDay()) % 7) || 7;
  d.setDate(d.getDate() + add);
  return d;
}

/**
 * <op-snooze-pick [task]> — defer a task until a date, with a note of what to
 * come back and do.
 *
 * Three states, one control:
 *   nothing set  — "Defer", opens the picker
 *   asleep       — "Asleep until 15 Nov", the note on hover; opens the picker
 *                  to move the date or to pick the task back up
 *   came back    — "Came back 15 Nov" in a warning tone, and it stays that
 *                  way until somebody answers it
 *
 * The note matters more than the date, which is why the picker asks for it in
 * the same step: a reminder that says only "later" is the comment the snooze
 * was meant to replace.
 */
@Component({
  selector: 'op-snooze-pick',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, FormsModule, IconComponent, ButtonComponent, TooltipDirective],
  host: {
    '(click)': '$event.stopPropagation()',
    '(keydown.escape)': 'close(); $event.stopPropagation()',
    // Clicking away closes it, like the panel's own menus. The listener is
    // on the document because the click that should close it lands outside
    // this component by definition; it only runs while the popover is open.
    '(document:click)': 'onDocClick($event)',
  },
  template: `
    @if (canSet() || snoozed() || due()) {
      <span class="sz">
        <button type="button" class="sz__pill"
                [class.sz__pill--asleep]="snoozed()"
                [class.sz__pill--due]="due()"
                [class.sz__pill--empty]="!snoozed() && !due()"
                [disabled]="!canSet()"
                [dsTooltip]="task().snoozeReason || null"
                [attr.aria-expanded]="open()"
                (click)="toggle()">
          <ds-icon [name]="due() ? 'alarm_on' : snoozed() ? 'bedtime' : 'snooze'" [size]="14" />
          <span class="ds-tabular">{{ label() }}</span>
        </button>

        @if (open()) {
          <div class="sz__pop" role="dialog" [attr.aria-label]="'snooze.title' | translate">
            <p class="ds-caption sz__cap">{{ 'snooze.until' | translate }}</p>
            <div class="sz__presets">
              @for (o of options(); track o.preset) {
                <button type="button" class="sz__preset"
                        [class.sz__preset--on]="draftPreset() === o.preset"
                        (click)="pickPreset(o.preset)">
                  <span>{{ ('snooze.preset.' + o.preset) | translate }}</span>
                  <span class="sz__preset-day ds-tabular">{{ o.day }}</span>
                </button>
              }
            </div>
            <input type="date" class="sz__date" [min]="minDay()" [(ngModel)]="customDay"
                   (ngModelChange)="draftPreset.set(null)"
                   [attr.aria-label]="'snooze.pickDate' | translate" />
            <p class="ds-caption sz__cap">{{ 'snooze.reason' | translate }}</p>
            <textarea class="sz__reason" rows="2" [(ngModel)]="reasonDraft"
                      [placeholder]="'snooze.reasonPlaceholder' | translate"></textarea>
            <div class="sz__acts">
              <ds-button variant="primary" size="sm" [disabled]="busy() || !chosen()" (click)="apply()">
                {{ (snoozed() || due() ? 'snooze.again' : 'snooze.defer') | translate }}
              </ds-button>
              @if (snoozed() || due()) {
                <ds-button variant="secondary" size="sm" [disabled]="busy()" (click)="wake()">
                  {{ 'snooze.wake' | translate }}
                </ds-button>
              }
              <ds-button variant="ghost" size="sm" (click)="close()">
                {{ 'common.cancel' | translate }}
              </ds-button>
            </div>
          </div>
        }
      </span>
    }
  `,
  styles: [`
    :host { display: inline-flex; }
    .sz { position: relative; display: inline-flex; }
    .sz__pill {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.125rem 0.5rem; border-radius: var(--radius-pill);
      border: 1px solid var(--border-subtle); background: var(--surface-raised);
      font-family: var(--font-compact); font-size: 0.75rem;
      color: var(--text-secondary); cursor: pointer;
    }
    .sz__pill--empty { border-style: dashed; color: var(--text-muted); }
    .sz__pill--asleep { color: var(--text-secondary); background: var(--surface-sunken); }
    .sz__pill--due {
      color: var(--status-blocked-fg); background: var(--status-blocked-bg);
      border-color: var(--status-blocked-fg);
    }
    .sz__pill:hover:not(:disabled), .sz__pill:focus-visible { border-color: var(--accent); color: var(--accent); }
    .sz__pill:disabled { cursor: default; }
    .sz__pop {
      position: absolute; top: calc(100% + 0.375rem); left: 0; z-index: var(--z-dropdown);
      width: 17rem; max-width: calc(100vw - 2rem); padding: 0.625rem;
      display: flex; flex-direction: column; gap: 0.375rem;
      border-radius: var(--radius-md); background: var(--surface-overlay);
      box-shadow: var(--shadow-2);
    }
    .sz__cap { color: var(--text-muted); }
    .sz__presets { display: grid; grid-template-columns: 1fr 1fr; gap: 0.25rem; }
    .sz__preset {
      display: flex; flex-direction: column; align-items: flex-start; gap: 0.0625rem;
      min-height: 2rem; padding: 0.25rem 0.5rem; cursor: pointer;
      border-radius: var(--radius-sm); border: 1px solid var(--border-subtle);
      background: var(--surface-raised); color: var(--text-primary);
      font-family: var(--font-compact); font-size: 0.75rem; text-align: left;
    }
    .sz__preset:hover { border-color: var(--accent); }
    .sz__preset--on { border-color: var(--accent); color: var(--accent); }
    .sz__preset-day { color: var(--text-muted); font-size: 0.6875rem; }
    .sz__date, .sz__reason {
      width: 100%; padding: 0.375rem 0.5rem; font: inherit;
      border-radius: var(--radius-sm); border: 1px solid var(--border-subtle);
      background: var(--surface-raised); color: var(--text-primary);
    }
    .sz__date { min-height: 2.5rem; }
    .sz__reason { resize: vertical; }
    .sz__acts { display: flex; flex-wrap: wrap; gap: 0.375rem; }
    /* On a phone the pill sits in the value column, so a popover hung off it
       runs past the right edge whichever side it is anchored to. Below 560px
       it becomes a bottom sheet instead — the same move <ds-filter-sheet>
       makes, and the one place there is room for a date and a sentence. */
    @media (max-width: 559px) {
      .sz__pop {
        position: fixed; inset: auto 0 0 0; width: auto; max-width: none;
        z-index: var(--z-sheet); gap: 0.5rem;
        padding: 0.875rem 1rem calc(0.875rem + env(safe-area-inset-bottom, 0px));
        border-radius: var(--radius-md) var(--radius-md) 0 0;
        box-shadow: var(--shadow-4);
      }
      .sz__presets { grid-template-columns: 1fr 1fr; gap: 0.375rem; }
      .sz__preset { min-height: 2.5rem; }
    }
  `],
})
export class SnoozePickComponent {
  readonly task = input.required<TaskSummary>();

  private readonly perms = inject(PermissionService);
  private readonly tasks = inject(TasksStore);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly locale = inject(LOCALE_ID);
  private readonly host = inject(ElementRef<HTMLElement>);

  protected readonly open = signal(false);
  protected readonly busy = signal(false);
  protected readonly draftPreset = signal<SnoozePreset | null>(null);
  protected customDay = '';
  protected reasonDraft = '';

  /** Deferring is a progress decision, like a check-in: the people doing the
   *  work, plus whoever manages it. Finished work has no attention to defer. */
  protected readonly canSet = computed(() => {
    const t = this.task();
    return t.status !== 'closed' && t.status !== 'archived' && this.perms.canProgressTask(t);
  });

  protected readonly snoozed = computed(() => taskSnoozed(this.task()));
  protected readonly due = computed(() => taskSnoozeDue(this.task()));

  protected readonly label = computed(() => {
    const t = this.task();
    const day = (v: string) => formatDate(v, 'd MMM, HH:mm', String(this.locale));
    if (this.due()) return this.translate.instant('snooze.cameBack', { day: day(t.snoozedUntil!) });
    if (this.snoozed()) return this.translate.instant('snooze.asleep', { day: day(t.snoozedUntil!) });
    return this.translate.instant('snooze.defer');
  });

  protected readonly options = computed(() => {
    this.task();
    const now = new Date();
    return SNOOZE_PRESETS.map((preset) => ({
      preset, day: formatDate(snoozeOn(preset, now), 'EEE dd.MM', String(this.locale)),
    }));
  });

  /** A custom date can only be tomorrow or later: the server refuses a date
   *  already gone by, and today at 09:00 usually is. */
  protected readonly minDay = computed(() => {
    this.task();
    return formatDate(snoozeOn('tomorrow', new Date()), 'yyyy-MM-dd', String(this.locale));
  });

  protected readonly chosen = computed(() => !!this.draftPreset() || !!this.customDay);

  protected toggle(): void {
    if (this.open()) { this.close(); return; }
    // Opening on a deferred task starts from what it already says, so
    // "one more day" doesn't mean retyping the note.
    this.reasonDraft = this.task().snoozeReason ?? '';
    this.draftPreset.set(null);
    this.customDay = '';
    this.open.set(true);
  }

  protected close(): void {
    this.open.set(false);
  }

  protected pickPreset(p: SnoozePreset): void {
    this.draftPreset.set(p);
    this.customDay = '';
  }

  protected apply(): void {
    const at = this.draftPreset()
      ? snoozeOn(this.draftPreset()!, new Date())
      : this.dayFromInput(this.customDay);
    if (!at) return;
    this.busy.set(true);
    this.tasks.snooze(this.task().id, at.toISOString(), this.reasonDraft.trim()).subscribe({
      next: () => {
        this.busy.set(false);
        this.close();
        this.toasts.success(this.translate.instant('snooze.toast.deferred', {
          day: formatDate(at, 'EEEE, dd.MM', String(this.locale)),
        }));
      },
      error: (e) => this.fail(e),
    });
  }

  protected wake(): void {
    this.busy.set(true);
    this.tasks.unsnooze(this.task().id).subscribe({
      next: () => {
        this.busy.set(false);
        this.close();
        this.toasts.success(this.translate.instant('snooze.toast.woke'));
      },
      error: (e) => this.fail(e),
    });
  }

  private fail(e: { error?: { error?: string } }): void {
    this.busy.set(false);
    this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'));
  }

  private dayFromInput(v: string): Date | null {
    if (!v) return null;
    const [y, m, d] = v.split('-').map(Number);
    if (!y || !m || !d) return null;
    return new Date(y, m - 1, d, SNOOZE_HOUR, 0, 0, 0);
  }

  protected onDocClick(ev: MouseEvent): void {
    if (this.open() && !this.host.nativeElement.contains(ev.target as Node)) this.close();
  }
}
