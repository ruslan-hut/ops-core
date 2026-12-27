import { ChangeDetectionStrategy, Component, input, output, signal } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { Slipper } from '../../shared/deadline-moves';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PreviewPipe } from '../../../ui/pipes/preview.pipe';
import { ShowMoreComponent } from '../../../ui/primitives/show-more.component';

/**
 * <op-slippers [rows]> — who keeps moving deadlines, on the Overview under the
 * Mine / My team / All lens: per person, moves in the last 30 days, how many
 * tasks, how many are overdue now. A pattern (shared/deadline-moves.ts
 * SYSTEMIC_*) is marked. The name opens the person's most-moved open task.
 * The company-wide picture with departments is on Analytics.
 */
@Component({
  selector: 'op-slippers',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, CardComponent, IconComponent, PreviewPipe, ShowMoreComponent],
  template: `
    <ds-card padding="none">
      <table class="sp__table">
        <thead>
          <tr class="sp__head ds-caption">
            <th scope="col">{{ 'dashboard.slippers.person' | translate }}</th>
            <th scope="col" class="sp__num">{{ 'dashboard.slippers.moves' | translate }}</th>
            <th scope="col" class="sp__num">{{ 'dashboard.slippers.tasks' | translate }}</th>
            <th scope="col" class="sp__num">{{ 'dashboard.slippers.overdue' | translate }}</th>
          </tr>
        </thead>
        <tbody>
          @for (s of rows() | preview: more(); track s.email) {
            <tr>
              <!-- The person is the row's header and its action: the button
                   opens their most-moved open task, and its name is theirs. -->
              <th scope="row" class="sp__who-cell">
                <button type="button" class="sp__who" [disabled]="!s.worstTaskId"
                        (click)="s.worstTaskId && openTask.emit(s.worstTaskId)">
                  <span class="sp__name">{{ s.name || s.email }}</span>
                  @if (s.systemic) {
                    <span class="sp__flag"><ds-icon name="trending_down" [size]="12" />{{ 'dashboard.slippers.systemic' | translate }}</span>
                  }
                </button>
              </th>
              <td class="sp__num ds-tabular" [class.sp__bad]="s.systemic">{{ s.moves }}</td>
              <td class="sp__num ds-tabular">{{ s.tasksMoved }}</td>
              <td class="sp__num ds-tabular" [class.sp__bad]="s.overdue > 0">{{ s.overdue }}</td>
            </tr>
          }
        </tbody>
      </table>
    </ds-card>
    <ds-show-more [total]="rows().length" [(expanded)]="more" />
  `,
  styles: [`
    :host { display: block; }
    .sp__table { width: 100%; border-collapse: collapse; }
    .sp__table tr + tr, tbody tr:first-child { border-top: 1px solid var(--border-subtle); }
    .sp__table th, .sp__table td { padding: 0.625rem 0.5rem; }
    .sp__table th:first-child, .sp__table td:first-child { padding-left: 0.75rem; }
    .sp__table th:last-child, .sp__table td:last-child { padding-right: 0.75rem; }
    /* A phone has room for the numbers, not for four caption-sized words. */
    .sp__head th { font-size: 0.625rem; letter-spacing: 0; overflow-wrap: anywhere;
      font-weight: 600; text-align: left; color: var(--text-muted); vertical-align: bottom; }
    @media (min-width: 768px) {
      .sp__head th { font-size: inherit; letter-spacing: inherit; }
      .sp__table th, .sp__table td { padding: 0.625rem 0.625rem; }
      .sp__table th:first-child, .sp__table td:first-child { padding-left: 0.875rem; }
      .sp__table th:last-child, .sp__table td:last-child { padding-right: 0.875rem; }
    }
    .sp__who-cell { font-weight: inherit; text-align: left; }
    tbody tr:hover:has(.sp__who:not(:disabled)) { background: var(--surface-sunken); }
    .sp__who {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem;
      width: 100%; min-width: 0; min-height: 28px; padding: 0;
      border: none; background: none; font: inherit; color: inherit;
      text-align: left; cursor: pointer;
    }
    .sp__who:disabled { cursor: default; }
    .sp__who:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .sp__name { font-weight: 500; overflow-wrap: anywhere; }
    @media (min-width: 768px) { .sp__name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } }
    .sp__flag {
      display: inline-flex; align-items: center; gap: 0.1875rem; padding: 0.0625rem 0.375rem;
      border-radius: var(--radius-pill); font-size: 0.6875rem; font-weight: 600;
      background: var(--status-blocked-bg); color: var(--status-blocked-fg);
    }
    .sp__num, .sp__head th.sp__num { text-align: right; width: 4.5rem; }
    @media (min-width: 768px) { .sp__num, .sp__head th.sp__num { width: 6.5rem; } }
    .sp__bad { color: var(--status-blocked-fg); font-weight: 600; }
  `],
})
export class SlippersComponent {
  readonly rows = input.required<Slipper[]>();
  readonly openTask = output<string>();
  protected readonly more = signal(false);
}
