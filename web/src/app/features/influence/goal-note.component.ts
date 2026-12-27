import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { InfluenceGoalsStore } from '../../state/influence-goals.store';
import { budgetOf, fmtMoney, noteLine, notesOf } from './goal-extras';
import { isSumPeriod, monthLabel } from './month-options';

/**
 * Marketing · the «÷3» beside a month's budget in the goals (the pult's
 * .qhint): the month is a share of a period budget; what it is of, and the
 * note, on hover. It stays after a hand correction, as in the pult — the
 * period is still there, the month just no longer equals its share.
 */
@Component({
  selector: 'op-goal-budget-hint',
  imports: [TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (budget(); as q) {
      <span class="gbh" [title]="('influence.period.hint' | translate: { sum: money(q.total, q.currency), n: q.months.length }) + (q.note ? ' · ' + q.note : '')">÷{{ q.months.length }}</span>
    }
  `,
  styles: [`
    .gbh {
      display: inline-block; margin-left: 5px; padding: 1px 6px; border-radius: 99px; vertical-align: middle;
      background: #F6F6F6; color: var(--text-secondary); font-size: 10.5px; cursor: help;
    }
  `],
})
export class GoalBudgetHintComponent {
  private readonly store = inject(InfluenceGoalsStore);

  readonly month = input.required<string>();
  readonly country = input.required<string>();

  protected readonly budget = computed(() => budgetOf(this.store.budgets(), this.month(), this.country()));
  protected readonly money = fmtMoney;
}

/** A comment cell pressed: the country, and the button its window opens under. */
export interface GoalNoteOpen {
  country: string;
  button: HTMLElement;
}

/**
 * Marketing · a team-comment cell in the goals (the pult's noteCell): the
 * start of the comment in a small window; a click opens it whole. The window
 * itself is op-goal-tools', outside the table's own scroll.
 */
@Component({
  selector: 'op-goal-note',
  imports: [TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button type="button" class="gnote" [class.gnote--has]="text()"
            [title]="text() || ('influence.notes.hint' | translate)"
            (click)="pressed.emit({ country: country(), button: $any($event.currentTarget) })">{{ text() || (year() ? '—' : ('influence.notes.empty' | translate)) }}</button>
  `,
  styles: [`
    .gnote {
      display: inline-block; min-width: 110px; max-width: 170px; padding: 5px 9px; cursor: pointer;
      border: 1px dashed rgba(0, 0, 0, 0.25); border-radius: 8px; background: #FFFFFF;
      font: 300 12px/1.3 var(--font-sans); color: var(--text-secondary); text-align: left;
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .gnote--has { color: #000000; border-style: solid; border-color: rgba(0, 0, 0, 0.15); }
  `],
})
export class GoalNoteComponent {
  private readonly store = inject(InfluenceGoalsStore);
  private readonly translate = inject(TranslateService);

  readonly month = input.required<string>();
  readonly country = input.required<string>();
  readonly pressed = output<GoalNoteOpen>();

  protected readonly year = computed(() => isSumPeriod(this.month()));
  protected readonly text = computed(() => noteLine(
    notesOf(this.store.notes(), this.country()), this.month(),
    (m) => monthLabel(m, this.translate.currentLang || 'uk')));
}
