import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { DatePipe, DecimalPipe, PercentPipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { DeadlineSlips } from '../../state/analytics.store';
import { OrgStore } from '../../state/org.store';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PreviewPipe } from '../../../ui/pipes/preview.pipe';
import { ShowMoreComponent } from '../../../ui/primitives/show-more.component';

/**
 * <op-deadline-slips [data] [windowDays]> — the exec dashboard's view of how
 * much deadlines move: moves in the window and how they came about, on time by
 * the first deadline next to on time by the deadline in force at closing (the
 * gap is what postponing hides), then by department, by person (moves on the
 * tasks they are responsible for) and the open tasks that moved most.
 */
@Component({
  selector: 'op-deadline-slips',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, DecimalPipe, PercentPipe, RouterLink, TranslateModule,
    CardComponent, IconComponent, PreviewPipe, ShowMoreComponent],
  template: `
    @let s = data();
    <div class="sl__tiles">
      <ds-card padding="md">
        <div class="ds-caption">{{ 'analytics.slips.moves' | translate:{ days: windowDays() } }}</div>
        <div class="ds-metric sl__metric" [class.sl__metric--warn]="s.moves > 0">{{ s.moves }}</div>
        <div class="sl__sub">{{ 'analytics.slips.tasksMoved' | translate:{ count: s.tasksMoved } }}</div>
      </ds-card>
      <ds-card padding="md">
        <div class="ds-caption">{{ 'analytics.slips.onTimeOriginal' | translate }}</div>
        @if (s.closedWithOriginal > 0) {
          <div class="ds-metric sl__metric"
               [class.sl__metric--bad]="s.onTimeOriginal < 0.7"
               [class.sl__metric--good]="s.onTimeOriginal >= 0.9">{{ s.onTimeOriginal | percent:'1.0-0' }}</div>
          <div class="sl__sub">{{ 'analytics.slips.onTimeCurrent' | translate:{ rate: (s.onTimeCurrent | percent:'1.0-0'), count: s.closedWithOriginal } }}</div>
        } @else {
          <div class="ds-metric sl__metric">—</div>
        }
      </ds-card>
      <ds-card padding="md">
        <div class="ds-caption">{{ 'analytics.slips.avgShift' | translate }}</div>
        <div class="ds-metric sl__metric">
          {{ s.avgShiftDays > 0 ? '+' : '' }}{{ s.avgShiftDays | number:'1.0-1' }}
          <span class="sl__unit font-sans">{{ 'analytics.units.days' | translate }}</span>
        </div>
        <div class="sl__sub">
          {{ 'deadlineLog.via.edit' | translate }} {{ s.byVia.edit }} ·
          {{ 'deadlineLog.via.request' | translate }} {{ s.byVia.request }} ·
          {{ 'deadlineLog.via.escalation' | translate }} {{ s.byVia.escalation }}
        </div>
      </ds-card>
    </div>

    @if (s.moves === 0 && s.topTasks.length === 0) {
      <ds-card padding="none">
        <p class="sl__empty">
          <ds-icon name="event_available" [size]="32" />
          <span>{{ 'analytics.slips.empty' | translate }}</span>
        </p>
      </ds-card>
    } @else {
      <div class="sl__grid">
        <div>
          <h3 class="ds-h3 sl__h">{{ 'analytics.slips.byUnit' | translate }}</h3>
          <ds-card padding="none">
            <table class="sl__table">
              <thead><tr>
                <th>{{ 'dashboard.fields.unit' | translate }}</th>
                <th class="sl__num">{{ 'analytics.slips.colMoves' | translate }}</th>
                <th class="sl__num">{{ 'analytics.slips.colTasks' | translate }}</th>
              </tr></thead>
              <tbody>
                @for (r of s.byUnit | preview: more.unit(); track r.unitId) {
                  <tr>
                    <td>{{ unitLabel(r.unitId) }}</td>
                    <td class="sl__num ds-tabular sl__bad">{{ r.moves }}</td>
                    <td class="sl__num ds-tabular">{{ r.tasks }}</td>
                  </tr>
                } @empty {
                  <tr><td colspan="3" class="sl__none">{{ 'analytics.slips.noneInWindow' | translate }}</td></tr>
                }
              </tbody>
            </table>
          </ds-card>
          <ds-show-more [total]="s.byUnit.length" [(expanded)]="more.unit" />
        </div>
        <div>
          <h3 class="ds-h3 sl__h">{{ 'analytics.slips.byPerson' | translate }}</h3>
          <ds-card padding="none">
            <table class="sl__table">
              <thead><tr>
                <th>{{ 'analytics.slips.colPerson' | translate }}</th>
                <th class="sl__num">{{ 'analytics.slips.colMoves' | translate }}</th>
                <th class="sl__num">{{ 'analytics.slips.colTasks' | translate }}</th>
              </tr></thead>
              <tbody>
                @for (r of s.byPerson | preview: more.person(); track r.email) {
                  <tr>
                    <td>{{ r.name || r.email }}</td>
                    <td class="sl__num ds-tabular sl__bad">{{ r.moves }}</td>
                    <td class="sl__num ds-tabular">{{ r.tasks }}</td>
                  </tr>
                } @empty {
                  <tr><td colspan="3" class="sl__none">{{ 'analytics.slips.noneInWindow' | translate }}</td></tr>
                }
              </tbody>
            </table>
          </ds-card>
          <ds-show-more [total]="s.byPerson.length" [(expanded)]="more.person" />
        </div>
      </div>

      @if (s.topTasks.length > 0) {
        <h3 class="ds-h3 sl__h">{{ 'analytics.slips.topTasks' | translate }}</h3>
        <ds-card padding="none">
          <ul class="sl__list">
            @for (t of s.topTasks | preview: more.tasks(); track t.taskId) {
              <li>
                <a class="sl__row" [routerLink]="['/work/list']" [queryParams]="{ open: t.taskId }">
                  <span class="sl__count font-display ds-tabular" [class.sl__count--bad]="t.moves >= 3">{{ t.moves }}&times;</span>
                  <span class="sl__main">
                    <span class="sl__title">{{ t.title }}</span>
                    <span class="sl__meta">
                      @if (t.unitId) { {{ unitLabel(t.unitId) }} · }
                      @if (t.originalDeadline) { {{ t.originalDeadline | date:'dd.MM.yyyy' }} }
                      <ds-icon name="arrow_forward" [size]="12" />
                      {{ t.deadline ? (t.deadline | date:'dd.MM.yyyy') : '—' }}
                    </span>
                  </span>
                  @if (t.slipDays > 0) {
                    <span class="sl__slip ds-tabular">+{{ t.slipDays | number:'1.0-0' }} {{ 'analytics.units.days' | translate }}</span>
                  }
                </a>
              </li>
            }
          </ul>
        </ds-card>
        <ds-show-more [total]="s.topTasks.length" [(expanded)]="more.tasks" />
      }
    }
  `,
  styles: [`
    :host { display: grid; gap: 1rem; }
    .sl__tiles { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 640px) { .sl__tiles { grid-template-columns: repeat(3, 1fr); } }
    .sl__metric { margin-top: 0.5rem; color: var(--text-primary); }
    .sl__metric--warn { color: var(--status-review-fg); }
    .sl__metric--bad { color: var(--status-blocked-fg); }
    .sl__metric--good { color: var(--status-done-fg); }
    .sl__unit { font-size: 0.75rem; color: var(--text-muted); margin-left: 0.25rem; font-weight: 400; }
    .sl__sub { margin-top: 0.25rem; font-size: 0.75rem; color: var(--text-muted); }
    .sl__grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem; }
    @media (min-width: 1024px) { .sl__grid { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
    .sl__h { margin: 0 0 0.5rem; font-size: 1rem; }
    .sl__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .sl__table th { text-align: left; font-weight: 600; font-size: 0.75rem; color: var(--text-muted);
      padding: 0.625rem 0.875rem; border-bottom: 1px solid var(--border-subtle); }
    .sl__table td { padding: 0.5rem 0.875rem; border-bottom: 1px solid var(--border-subtle); }
    /* A department path is one long string at 360px: break it rather than
       widening the table past the viewport. */
    .sl__table td:first-child, .sl__table th:first-child { overflow-wrap: anywhere; }
    .sl__table tr:last-child td { border-bottom: none; }
    .sl__num, .sl__table th.sl__num { text-align: right; width: 5.5rem; }
    .sl__bad { color: var(--status-blocked-fg); font-weight: 600; }
    .sl__none { color: var(--text-muted); text-align: center; }
    .sl__empty { display: flex; flex-direction: column; align-items: center; gap: 0.5rem; padding: 1.5rem; margin: 0; color: var(--text-muted); }
    .sl__list { list-style: none; margin: 0; padding: 0; }
    .sl__list li + li { border-top: 1px solid var(--border-subtle); }
    .sl__row { display: flex; align-items: center; gap: 0.75rem; padding: 0.625rem 0.875rem; color: inherit; text-decoration: none; }
    .sl__row:hover { background: var(--surface-sunken); }
    .sl__count { min-width: 2.25rem; font-weight: 700; font-size: 1.125rem; color: var(--status-review-fg); }
    .sl__count--bad { color: var(--status-blocked-fg); }
    .sl__main { flex: 1; min-width: 0; display: grid; gap: 0.125rem; }
    .sl__title { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .sl__meta { display: inline-flex; align-items: center; gap: 0.25rem; flex-wrap: wrap; font-size: 0.75rem; color: var(--text-muted); }
    .sl__slip { font-size: 0.8125rem; font-weight: 600; color: var(--status-blocked-fg); white-space: nowrap; }
  `],
})
export class DeadlineSlipsComponent {
  readonly data = input.required<DeadlineSlips>();
  readonly windowDays = input(30);

  private readonly org = inject(OrgStore);
  private readonly translate = inject(TranslateService);

  protected readonly more = { unit: signal(false), person: signal(false), tasks: signal(false) };

  protected unitLabel(unitId: string): string {
    return unitId ? this.org.pathOf(unitId) : this.translate.instant('analytics.unassignedUnit');
  }
}
