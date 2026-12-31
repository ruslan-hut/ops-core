import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { DatePipe, DecimalPipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { effectiveMoves } from '../../shared/deadline-moves';
import { OrgStore } from '../../state/org.store';
import { DrillKind, closedAt, since } from './dashboard-drill';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PreviewPipe } from '../../../ui/pipes/preview.pipe';
import { ShowMoreComponent } from '../../../ui/primitives/show-more.component';
import { overdueForDoer } from '../../shared/task-overdue';

/**
 * <op-dashboard-drill [kind] [tasks]> — what is behind an Overview tile: the
 * tasks themselves, each with the one thing that kind is about — why it is
 * blocked, how late it is, who is to review it and how long it has waited,
 * when it closed, how often and how far its deadline moved. A row opens the
 * task; the footer link opens the same set in Work for bulk handling.
 */
@Component({
  selector: 'op-dashboard-drill',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, DecimalPipe, RouterLink, TranslateModule,
    CardComponent, ChipComponent, IconComponent, PreviewPipe, ShowMoreComponent],
  template: `
    <ds-card padding="none">
      <header class="dd__head">
        <h2 class="ds-h3 dd__title" tabindex="-1">
          {{ ('dashboard.drill.title.' + kind()) | translate }}
          <span class="dd__count ds-tabular">{{ tasks().length }}</span>
        </h2>
        <button type="button" class="dd__close" (click)="closed.emit()" [attr.aria-label]="'common.close' | translate">
          <ds-icon name="close" [size]="18" />
        </button>
      </header>
      @if (tasks().length === 0) {
        <p class="dd__empty">{{ ('dashboard.drill.empty.' + kind()) | translate }}</p>
      } @else {
        <ul class="dd__list">
          @for (t of tasks() | preview: more(); track t.id) {
            <li>
              <button type="button" class="dd__row" (click)="openTask.emit(t.id)">
                <span class="dd__main">
                  <span class="dd__line">
                    @if (kind() === 'total' || kind() === 'moved' || kind() === 'overdue') {
                      <ds-chip variant="status" [token]="t.status" size="sm">{{ ('task.status.' + t.status) | translate }}</ds-chip>
                    }
                    <span class="dd__task">{{ t.title }}</span>
                  </span>
                  <span class="dd__meta">
                    {{ who(t) }}@if (t.unitId) { · {{ org.pathOf(t.unitId) }} }
                  </span>
                  @switch (kind()) {
                    @case ('blocked') {
                      <span class="dd__why dd__why--bad">
                        <ds-icon name="block" [size]="14" />
                        {{ t.blockedReason || ('dashboard.drill.noReason' | translate) }}
                      </span>
                    }
                    @case ('review') {
                      <span class="dd__why">
                        <ds-icon name="rate_review" [size]="14" />
                        {{ 'dashboard.drill.reviewer' | translate:{ name: t.reviewer?.name || t.reviewer?.email || '—' } }}
                      </span>
                    }
                    @case ('moved') {
                      @if (lastReason(t); as r) {
                        <span class="dd__why"><ds-icon name="event_repeat" [size]="14" />{{ r }}</span>
                      }
                    }
                  }
                </span>
                <span class="dd__side ds-tabular">
                  @switch (kind()) {
                    @case ('overdue') {
                      <b class="dd__bad">{{ 'dashboard.drill.late' | translate:{ days: daysLate(t) } }}</b>
                      <span>{{ t.deadline | date:'dd.MM.yyyy' }}</span>
                    }
                    @case ('blocked') {
                      <b class="dd__bad">{{ 'dashboard.drill.waiting' | translate:{ days: daysSince(since(t, 'blocked')) } }}</b>
                    }
                    @case ('review') {
                      <b class="dd__warn">{{ 'dashboard.drill.waiting' | translate:{ days: daysSince(since(t, 'review')) } }}</b>
                    }
                    @case ('done') {
                      @if (closedAt(t); as c) { <span>{{ c | date:'dd.MM.yyyy' }}</span> }
                      @if (t.deadline && closedAt(t) > deadlineMs(t)) {
                        <b class="dd__bad">{{ 'dashboard.drill.closedLate' | translate }}</b>
                      }
                    }
                    @case ('moved') {
                      <b class="dd__bad">{{ moves(t) }}&times;</b>
                      @if (slipDays(t) > 0) { <span>+{{ slipDays(t) | number:'1.0-0' }} {{ 'analytics.units.days' | translate }}</span> }
                    }
                    @default {
                      <span [class.dd__bad]="isLate(t)">{{ t.deadline ? (t.deadline | date:'dd.MM.yyyy') : '—' }}</span>
                    }
                  }
                </span>
              </button>
            </li>
          }
        </ul>
        <footer class="dd__foot">
          <ds-show-more [total]="tasks().length" [(expanded)]="more" />
          <a class="dd__work" [routerLink]="['/work/board']" [queryParams]="workQuery()">
            {{ 'dashboard.drill.openInWork' | translate }} <ds-icon name="arrow_forward" [size]="14" />
          </a>
        </footer>
      }
    </ds-card>
  `,
  styles: [`
    :host { display: block; }
    .dd__head { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem;
      padding: 0.75rem 0.875rem; border-bottom: 1px solid var(--border-subtle); }
    .dd__title { margin: 0; display: inline-flex; align-items: baseline; gap: 0.5rem; }
    .dd__count { color: var(--text-muted); font-size: 0.9375rem; }
    .dd__close { display: inline-grid; place-items: center; width: 40px; height: 40px; border: none; border-radius: var(--radius-md);
      background: none; color: var(--text-muted); cursor: pointer; }
    .dd__close:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .dd__empty { margin: 0; padding: 1.25rem; color: var(--text-muted); text-align: center; }
    .dd__list { list-style: none; margin: 0; padding: 0; }
    .dd__list li + li { border-top: 1px solid var(--border-subtle); }
    .dd__row { width: 100%; display: flex; align-items: flex-start; gap: 0.75rem; padding: 0.75rem 0.875rem;
      border: none; background: none; font: inherit; color: inherit; text-align: left; cursor: pointer; }
    .dd__row:hover { background: var(--surface-sunken); }
    .dd__main { flex: 1; min-width: 0; display: grid; gap: 0.1875rem; }
    .dd__line { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
    .dd__task { font-weight: 500; overflow-wrap: anywhere; }
    .dd__meta { font-size: 0.75rem; color: var(--text-muted); }
    .dd__why { display: inline-flex; align-items: flex-start; gap: 0.25rem; font-size: 0.8125rem; color: var(--text-secondary); }
    .dd__why ds-icon { margin-top: 0.125rem; flex: none; }
    .dd__why--bad { color: var(--status-blocked-fg); }
    .dd__side { display: grid; justify-items: end; gap: 0.125rem; font-size: 0.8125rem; color: var(--text-muted); white-space: nowrap; }
    .dd__bad { color: var(--status-blocked-fg); }
    .dd__warn { color: var(--status-review-fg); }
    .dd__foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.5rem;
      padding: 0.25rem 0.875rem 0.625rem; }
    .dd__work { display: inline-flex; align-items: center; gap: 0.25rem; min-height: 32px; margin-left: auto;
      font-size: 0.8125rem; font-weight: 600; color: var(--accent); text-decoration: none; }
  `],
})
export class DashboardDrillComponent {
  readonly kind = input.required<DrillKind>();
  readonly tasks = input.required<TaskSummary[]>();
  /** The lens, carried into the Work link. */
  readonly scope = input<string>('mine');
  readonly openTask = output<string>();
  readonly closed = output<void>();

  protected readonly org = inject(OrgStore);
  protected readonly more = signal(false);
  protected readonly since = since;
  protected readonly closedAt = closedAt;

  /** Work's board in the same lens — its lanes are the statuses. */
  protected readonly workQuery = computed(() => ({ scope: this.scope() }));

  protected who(t: TaskSummary): string {
    return (t.responsible ?? []).map((p) => p.name || p.email).join(', ') || '—';
  }
  protected deadlineMs(t: TaskSummary): number { return t.deadline ? Date.parse(t.deadline) : Infinity; }
  protected isLate(t: TaskSummary): boolean {
    return overdueForDoer(t);
  }
  protected daysLate(t: TaskSummary): number {
    return Math.max(1, Math.floor((Date.now() - this.deadlineMs(t)) / 86_400_000));
  }
  protected daysSince(ms: number): number {
    return ms ? Math.max(0, Math.floor((Date.now() - ms) / 86_400_000)) : 0;
  }
  protected moves(t: TaskSummary): number { return effectiveMoves(t.deadlineChanges).length; }
  protected slipDays(t: TaskSummary): number {
    return t.originalDeadline && t.deadline ? (Date.parse(t.deadline) - Date.parse(t.originalDeadline)) / 86_400_000 : 0;
  }
  protected lastReason(t: TaskSummary): string {
    const log = t.deadlineChanges ?? [];
    for (let i = log.length - 1; i >= 0; i--) if (log[i].reason) return log[i].reason!;
    return '';
  }
}
