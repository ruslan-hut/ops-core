import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslateModule } from '@ngx-translate/core';

import { Task } from '../../shared/models';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

/**
 * <op-deadline-log [task]> — the first commitment, the row under the deadline
 * in force in the task card: the original deadline, frozen at creation, with
 * "unchanged" beside it, or how many times it moved — opening into every move:
 * from, to, who, how (edit, an approved request, an escalation) and why. The
 * same moves are rows in the Activity feed; this is the at-a-glance pair a
 * reader (or a chief) looks for first. Lays out as one row of the card's
 * label | value grid (task-panel.props.css), so its host is that row.
 */
@Component({
  selector: 'op-deadline-log',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LiveDatePipe, TranslateModule, IconComponent, FieldHelpDirective, HelpTipComponent],
  host: { '[class.dl--none]': '!first()' },
  template: `
    @if (first(); as first) {
      <div class="dl__caption ds-caption" [dsFieldHelp]="'fieldHelp.taskPanel.originalDeadline' | translate">
        <ds-icon name="flag" [size]="14" />{{ 'task.fields.originalDeadline' | translate }}<ds-help-tip />
      </div>
      <div class="dl__value">
        <span class="ds-tabular">{{ first | date:'d MMM yyyy, HH:mm' }}</span>
        @if (moves().length === 0) {
          <span class="dl__same">· {{ 'deadlineLog.unchanged' | translate }}</span>
        } @else {
          <button type="button" class="dl__toggle" [class.dl__toggle--warn]="moves().length >= 2"
                  (click)="open.set(!open())" [attr.aria-expanded]="open()">
            <ds-icon name="event_repeat" [size]="14" />
            <span>{{ 'deadlineLog.count' | translate:{ count: moves().length } }}</span>
            <ds-icon [name]="open() ? 'expand_less' : 'expand_more'" [size]="14" />
          </button>
        }
      </div>
      @if (open() && moves().length > 0) {
        <ol class="dl__list">
          @for (m of newestFirst(); track $index) {
            <li class="dl__row">
              <span class="dl__dates ds-tabular">
                {{ m.from ? (m.from | date:'dd.MM.yyyy, HH:mm') : '—' }}
                <ds-icon name="arrow_forward" [size]="12" />
                <b>{{ m.to | date:'dd.MM.yyyy, HH:mm' }}</b>
              </span>
              <span class="dl__meta">
                {{ m.byName || m.by }} · {{ m.at | date:'dd.MM.yyyy' }}
                @if (m.via !== 'edit') { · {{ ('deadlineLog.via.' + m.via) | translate }} }
                @if (m.status) { · {{ ('task.status.' + m.status) | translate }} }
              </span>
              @if (m.reason) { <span class="dl__reason">{{ m.reason }}</span> }
            </li>
          }
        </ol>
      }
    }
  `,
  styles: [`
    /* One row of the task card's label | value grid, the same columns and
       rhythm as the rows beside it (task-panel.props.css .tp__editable). */
    :host {
      display: grid; grid-template-columns: 7.5rem minmax(0, 1fr); grid-template-rows: minmax(34px, auto);
      align-items: center; column-gap: 0.75rem; row-gap: 0.375rem;
    }
    :host(.dl--none) { display: none; }
    @media (min-width: 480px) { :host { grid-template-columns: 11rem minmax(0, 1fr); } }
    .dl__caption { display: flex; align-items: center; gap: 0.25rem; color: var(--text-muted); }
    .dl__caption ds-icon { flex-shrink: 0; }
    .dl__value { display: flex; align-items: center; flex-wrap: wrap; gap: 0.25rem; min-width: 0; font-size: 0.875rem; }
    .dl__same { color: var(--text-muted); }
    .dl__toggle {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.125rem 0.375rem; min-height: 28px;
      border: none; border-radius: var(--radius-sm); background: none; cursor: pointer;
      font: inherit; font-size: 0.75rem; color: var(--text-muted); white-space: nowrap; flex-wrap: wrap;
    }
    .dl__toggle:hover { background: var(--surface-raised); color: var(--text-primary); }
    .dl__toggle:focus-visible {
      background: var(--surface-raised); color: var(--text-primary);
      outline: 2px solid var(--accent); outline-offset: 2px;
    }
    .dl__toggle--warn { color: var(--status-review-fg); font-weight: 600; }
    .dl__list { grid-column: 1 / -1; list-style: none; margin: 0 0 0.375rem; padding: 0; display: grid; gap: 0.5rem; }
    .dl__row {
      display: grid; gap: 0.125rem; padding-left: 0.625rem;
      border-left: 2px solid var(--border-default); font-size: 0.8125rem;
    }
    .dl__dates { display: inline-flex; align-items: center; gap: 0.25rem; flex-wrap: wrap; }
    .dl__meta { font-size: 0.75rem; color: var(--text-muted); }
    .dl__reason { font-size: 0.75rem; color: var(--text-secondary); font-style: italic; }
  `],
})
export class DeadlineLogComponent {
  readonly task = input.required<Task>();
  protected readonly open = signal(false);
  protected readonly moves = computed(() => this.task().deadlineChanges ?? []);
  /** The first commitment; a task from before it was frozen falls back to
   *  where its first logged move started, and only unmoved to the one in force. */
  protected readonly first = computed(() =>
    this.task().originalDeadline || this.moves()[0]?.from || this.task().deadline || '');
  protected readonly newestFirst = computed(() => [...this.moves()].reverse());
}
