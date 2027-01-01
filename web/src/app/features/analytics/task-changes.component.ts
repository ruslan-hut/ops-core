import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { Subscription } from 'rxjs';
import { DatePipe, DecimalPipe, PercentPipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { AnalyticsStore, TaskChanges, TaskChangesFilter } from '../../state/analytics.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { OrgStore } from '../../state/org.store';
import { PeopleStore } from '../../state/people.store';
import { ProjectsStore } from '../../state/projects.store';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ShowMoreComponent } from '../../../ui/primitives/show-more.component';
import { PreviewPipe } from '../../../ui/pipes/preview.pipe';
import { changeBars, changeListFilter, ChangePick, defaultPeriod, periodPatch } from './task-changes';

/**
 * <op-task-changes> — how much tasks change after they are set, over the sum of
 * the tasks the viewer can read in a period, narrowed to a unit, a project or
 * a person: the share that changed, changes by field, by the task's status at
 * the time, who changes them and in which role, the deadline's moves against
 * the first commitment, the weeks — and the changed tasks to drill into (a
 * bar picks which). One task's own story is its Activity. Every number comes
 * from GET /analytics/task-changes; nothing is counted here.
 */
@Component({
  selector: 'op-task-changes',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [DatePipe, DecimalPipe, PercentPipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, IconComponent, SelectComponent, ShowMoreComponent, PreviewPipe],
  template: `
    <div class="tc__filters">
      <label class="tc__field">
        <span class="ds-caption">{{ 'analytics.changes.from' | translate }}</span>
        <input type="date" class="tc__date" [ngModel]="filter().from" (ngModelChange)="set({ from: $event })" />
      </label>
      <label class="tc__field">
        <span class="ds-caption">{{ 'analytics.changes.to' | translate }}</span>
        <input type="date" class="tc__date" [ngModel]="filter().to" (ngModelChange)="set({ to: $event })" />
      </label>
      <ds-select class="tc__pick" [options]="unitOptions()" [clearable]="true"
                 [ngModel]="filter().unit ?? ''" (ngModelChange)="set({ unit: $event || undefined })"
                 [ariaLabel]="'analytics.changes.unit' | translate" [placeholder]="'analytics.changes.unit' | translate" />
      <ds-select class="tc__pick" [options]="projectOptions()" [clearable]="true"
                 [ngModel]="filter().project ?? ''" (ngModelChange)="set({ project: $event || undefined })"
                 [ariaLabel]="'analytics.changes.project' | translate" [placeholder]="'analytics.changes.project' | translate" />
      <ds-select class="tc__pick" [options]="personOptions()" [clearable]="true"
                 [ngModel]="filter().person ?? ''" (ngModelChange)="set({ person: $event || undefined })"
                 [ariaLabel]="'analytics.changes.person' | translate" [placeholder]="'analytics.changes.person' | translate" />
    </div>

    @if (error()) {
      <ds-card padding="md">
        <div class="tc__error">
          <span role="alert">{{ 'analytics.changes.error' | translate }}</span>
          <ds-button size="sm" variant="secondary" (click)="fetch()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      </ds-card>
    } @else {
    @if (data(); as d) {
      <div class="tc__body">
      <div class="tc__tiles">
        <ds-card padding="md">
          <div class="ds-caption">{{ 'analytics.changes.changedShare' | translate }}</div>
          <div class="ds-metric tc__metric">{{ d.changedShare | percent:'1.0-0' }}</div>
          <div class="tc__sub">{{ 'analytics.changes.changedOf' | translate:{ changed: d.changedTasks, total: d.tasks, changes: d.changes } }}</div>
        </ds-card>
        <ds-card padding="md">
          <div class="ds-caption">{{ 'analytics.changes.moved' | translate }}</div>
          <div class="ds-metric tc__metric" [class.tc__metric--warn]="d.deadline.movedShare > 0.2">{{ d.deadline.movedShare | percent:'1.0-0' }}</div>
          <div class="tc__sub">{{ 'analytics.changes.movedOf' | translate:{ tasks: d.deadline.tasksMoved, moves: d.deadline.moves, twice: d.deadline.movedTwice } }}</div>
        </ds-card>
        <ds-card padding="md">
          <div class="ds-caption">{{ 'analytics.changes.shift' | translate }}</div>
          <div class="ds-metric tc__metric">
            @if (d.deadline.shiftMeasured > 0) {
              {{ d.deadline.avgShiftDays > 0 ? '+' : '' }}{{ d.deadline.avgShiftDays | number:'1.0-1' }}
              <span class="tc__unit">{{ 'analytics.units.days' | translate }}</span>
            } @else { — }
          </div>
          <div class="tc__sub">{{ 'analytics.changes.shiftHint' | translate }}</div>
        </ds-card>
      </div>

      @if (d.changes === 0) {
        <ds-card padding="none">
          <p class="tc__empty"><ds-icon name="edit_off" [size]="32" /><span>{{ 'analytics.changes.empty' | translate }}</span></p>
        </ds-card>
      } @else {
        <div class="tc__grid">
          @for (block of blocks(); track block.kind) {
            <div>
              <h3 class="ds-h3 tc__h">{{ ('analytics.changes.by.' + block.kind) | translate }}</h3>
              <ds-card padding="sm">
                <ul class="tc__bars">
                  @for (b of block.bars; track b.key) {
                    <li>
                      <button type="button" class="tc__bar" [class.tc__bar--on]="isPicked(block.kind, b.key)"
                              [attr.aria-pressed]="isPicked(block.kind, b.key)"
                              (click)="pickBar(block.kind, b.key)">
                        <span class="tc__bar-label">{{ b.label }}</span>
                        <span class="tc__bar-track"><span class="tc__bar-fill" [style.width.%]="b.share * 100"></span></span>
                        <span class="tc__bar-n ds-tabular">{{ b.changes }}</span>
                      </button>
                    </li>
                  }
                </ul>
              </ds-card>
            </div>
          }
          <div>
            <h3 class="ds-h3 tc__h">{{ 'analytics.changes.by.person' | translate }}</h3>
            <ds-card padding="sm">
              <ul class="tc__bars">
                @for (p of d.byPerson | preview: morePeople(); track p.email) {
                  <li>
                    <button type="button" class="tc__person" [class.tc__bar--on]="isPicked('editor', p.email)"
                            [attr.aria-pressed]="isPicked('editor', p.email)"
                            (click)="pickBar('editor', p.email)">
                      <span class="tc__person-main">
                        <span class="tc__bar-label">{{ p.name || p.email }}</span>
                        <span class="tc__roles">{{ rolesOf(p.roles) }}</span>
                      </span>
                      <span class="tc__person-n ds-tabular" [attr.title]="'analytics.changes.col.changes' | translate">{{ p.changes }}</span>
                      <span class="tc__person-n tc__person-n--muted ds-tabular" [attr.title]="'analytics.changes.col.tasks' | translate">
                        {{ 'analytics.changes.personTasks' | translate:{ count: p.tasks } }}
                      </span>
                    </button>
                  </li>
                }
              </ul>
            </ds-card>
            <ds-show-more [total]="d.byPerson.length" [(expanded)]="morePeople" />
          </div>
        </div>

        <h3 class="ds-h3 tc__h">{{ 'analytics.changes.weeks' | translate }}</h3>
        <ds-card padding="md">
          <div class="tc__weeks">
            @for (w of d.weeks; track w.week) {
              <div class="tc__week" [attr.title]="('analytics.changes.weekTip' | translate:{ changes: w.changes, tasks: w.tasks, moves: w.deadlineMoves })">
                <div class="tc__week-col">
                  <span class="tc__week-fill" [style.height.%]="weekShare(w.changes)"></span>
                  <span class="tc__week-fill tc__week-fill--dl" [style.height.%]="weekShare(w.deadlineMoves)"></span>
                </div>
                <span class="tc__week-n ds-tabular">{{ w.changes }}</span>
                <span class="tc__week-label ds-tabular">{{ w.week | date:'dd.MM' }}</span>
              </div>
            }
          </div>
          <p class="tc__legend">
            <span class="tc__key"></span>{{ 'analytics.changes.legendAll' | translate }}
            <span class="tc__key tc__key--dl"></span>{{ 'analytics.changes.legendDeadline' | translate }}
          </p>
        </ds-card>

        <div class="tc__list-head">
          <h3 class="ds-h3 tc__h">{{ 'analytics.changes.list' | translate:{ count: list().length } }}</h3>
          @if (pick()) {
            <button type="button" class="tc__clear" (click)="pick.set(null)">
              <ds-icon name="close" [size]="14" />{{ 'analytics.changes.clearPick' | translate }}
            </button>
          }
        </div>
        <ds-card padding="none">
          <ul class="tc__list">
            @for (t of list() | preview: moreTasks(); track t.taskId) {
              <li>
                <a class="tc__row" [routerLink]="['/work/list']" [queryParams]="{ open: t.taskId }">
                  <span class="tc__count ds-tabular">{{ t.changes }}</span>
                  <span class="tc__main">
                    <span class="tc__title">{{ t.title }}</span>
                    <span class="tc__meta">
                      {{ ('task.status.' + t.status) | translate }}
                      @if (t.unitId) { · {{ org.pathOf(t.unitId) }} }
                      · {{ fieldsOf(t.fields) }}
                    </span>
                  </span>
                  @if (t.deadlineMoves > 0) {
                    <span class="tc__dl ds-tabular">
                      <ds-icon name="event_repeat" [size]="14" />{{ t.deadlineMoves }}
                    </span>
                  }
                </a>
              </li>
            } @empty {
              <li class="tc__none">{{ 'analytics.changes.listEmpty' | translate }}</li>
            }
          </ul>
        </ds-card>
        <ds-show-more [total]="list().length" [(expanded)]="moreTasks" />
      }
      </div>
    } @else {
      <p class="tc__muted" role="status">{{ 'common.loading' | translate }}</p>
    }
    }
  `,
  styles: [`
    :host { display: grid; gap: 1rem; container-type: inline-size; }
    .tc__filters { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0.5rem; align-items: end; }
    .tc__pick { grid-column: 1 / -1; }
    @container (min-width: 28rem) {
      .tc__filters { grid-template-columns: repeat(6, minmax(0, 1fr)); }
      .tc__field { grid-column: span 3; }
      .tc__pick { grid-column: span 2; }
    }
    @container (min-width: 52rem) {
      .tc__filters { grid-template-columns: 9.5rem 9.5rem repeat(3, minmax(0, 1fr)); }
      .tc__field, .tc__pick { grid-column: auto; }
    }
    .tc__field { display: grid; gap: 0.25rem; }
    .tc__date {
      min-height: 40px; padding: 0 0.5rem; font: inherit; font-size: 0.875rem;
      color: var(--text-primary); background: var(--surface-raised);
      border: 1px solid var(--border-default); border-radius: var(--radius-sm);
    }
    .tc__tiles { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 640px) { .tc__tiles { grid-template-columns: repeat(3, 1fr); } }
    .tc__metric { margin-top: 0.5rem; color: var(--text-primary); }
    .tc__metric--warn { color: var(--status-review-fg); }
    .tc__unit { font-size: 0.75rem; color: var(--text-muted); margin-left: 0.25rem; font-weight: 400; }
    .tc__sub { margin-top: 0.25rem; font-size: 0.75rem; color: var(--text-muted); }
    .tc__grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem; }
    @media (min-width: 1024px) { .tc__grid { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
    .tc__h { margin: 0 0 0.5rem; font-size: 1rem; }
    .tc__bars { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.125rem; }
    .tc__bar {
      width: 100%; display: grid; grid-template-columns: minmax(6rem, 10rem) minmax(0, 1fr) 2.5rem;
      align-items: center; gap: 0.5rem; min-height: 32px; padding: 0 0.5rem;
      border: none; border-radius: var(--radius-sm); background: none; cursor: pointer;
      font: inherit; font-size: 0.8125rem; color: var(--text-primary); text-align: left;
    }
    .tc__bar:hover { background: var(--surface-sunken); }
    .tc__bar:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .tc__bar--on { background: var(--accent-soft); }
    .tc__bar-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .tc__bar-track { height: 0.5rem; border-radius: var(--radius-sm); background: var(--surface-sunken); overflow: hidden; }
    .tc__bar-fill { display: block; height: 100%; background: var(--accent); }
    .tc__bar-n { text-align: right; }
    .tc__person {
      width: 100%; display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 0.75rem;
      min-height: 40px; padding: 0.25rem 0.5rem; border: none; border-radius: var(--radius-sm); background: none;
      cursor: pointer; font: inherit; font-size: 0.8125rem; color: var(--text-primary); text-align: left;
    }
    .tc__person:hover { background: var(--surface-sunken); }
    .tc__person:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .tc__person-main { min-width: 0; display: grid; }
    .tc__roles { font-size: 0.75rem; color: var(--text-secondary); overflow-wrap: anywhere; }
    .tc__person-n { font-weight: 600; text-align: right; }
    .tc__person-n--muted { font-weight: 400; font-size: 0.75rem; color: var(--text-muted); white-space: nowrap; }
    .tc__body { display: grid; gap: 1rem; }
    .tc__weeks { display: flex; align-items: flex-end; gap: 0.25rem; overflow-x: auto; padding-bottom: 0.25rem; }
    .tc__week { flex: 1 0 2rem; display: grid; justify-items: center; gap: 0.125rem; }
    .tc__week-col { position: relative; width: 100%; max-width: 2.25rem; height: 5rem; display: flex; align-items: flex-end; justify-content: center; gap: 2px; }
    .tc__week-fill { width: 45%; background: var(--accent); border-radius: 2px 2px 0 0; min-height: 0; }
    .tc__week-fill--dl { background: var(--status-review-fg); }
    .tc__week-n { font-size: 0.75rem; color: var(--text-primary); }
    .tc__week-label { font-size: 0.6875rem; color: var(--text-muted); font-family: var(--font-compact-narrow); }
    .tc__legend { margin: 0.5rem 0 0; display: flex; align-items: center; gap: 0.375rem; flex-wrap: wrap; font-size: 0.75rem; color: var(--text-muted); }
    .tc__key { display: inline-block; width: 0.625rem; height: 0.625rem; border-radius: 2px; background: var(--accent); }
    .tc__key--dl { background: var(--status-review-fg); margin-left: 0.5rem; }
    .tc__list-head { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
    .tc__list-head .tc__h { margin: 0; }
    .tc__clear {
      display: inline-flex; align-items: center; gap: 0.25rem; min-height: 32px; padding: 0 0.5rem;
      border: 1px solid var(--border-default); border-radius: var(--radius-sm); background: var(--surface-raised);
      font: inherit; font-size: 0.75rem; color: var(--text-primary); cursor: pointer;
    }
    .tc__list { list-style: none; margin: 0; padding: 0; }
    .tc__list li + li { border-top: 1px solid var(--border-subtle); }
    .tc__row { display: flex; align-items: center; gap: 0.75rem; padding: 0.625rem 0.875rem; color: inherit; text-decoration: none; }
    .tc__row:hover { background: var(--surface-sunken); }
    .tc__count { min-width: 2rem; font-weight: 700; font-size: 1.125rem; color: var(--text-primary); }
    .tc__main { flex: 1; min-width: 0; display: grid; gap: 0.125rem; }
    .tc__title { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .tc__meta { font-size: 0.75rem; color: var(--text-muted); }
    .tc__dl { display: inline-flex; align-items: center; gap: 0.125rem; font-size: 0.8125rem; font-weight: 600; color: var(--status-review-fg); }
    .tc__none, .tc__muted { padding: 1rem; color: var(--text-muted); font-size: 0.8125rem; }
    .tc__empty { display: flex; flex-direction: column; align-items: center; gap: 0.5rem; padding: 1.5rem; margin: 0; color: var(--text-muted); }
    .tc__error { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0; color: var(--status-blocked-fg); }
  `],
})
export class TaskChangesComponent implements OnInit {
  private readonly destroyRef = inject(DestroyRef);
  private readonly store = inject(AnalyticsStore);
  protected readonly org = inject(OrgStore);
  private readonly people = inject(PeopleStore);
  private readonly projects = inject(ProjectsStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly filter = signal<TaskChangesFilter>(defaultPeriod(new Date()));
  protected readonly data = signal<TaskChanges | null>(null);
  protected readonly error = signal(false);
  private request?: Subscription;
  /** The bar or person picked to narrow the drill-down list. */
  protected readonly pick = signal<ChangePick | null>(null);
  protected readonly morePeople = signal(false);
  protected readonly moreTasks = signal(false);

  protected readonly unitOptions = computed<DsSelectOption[]>(() =>
    this.org.departments().filter((u) => u.active).map((u) => ({ value: u.id, label: u.name, hint: u.path })));
  protected readonly projectOptions = computed<DsSelectOption[]>(() =>
    this.projects.projects().map((p) => ({ value: p.id, label: p.name })));
  protected readonly personOptions = computed<DsSelectOption[]>(() =>
    this.people.people().map((p) => ({ value: p.email.toLowerCase(), label: p.name || p.email, hint: p.departmentName })));

  protected readonly blocks = computed(() => {
    this.i18n.lang();
    const d = this.data();
    if (!d) return [];
    const label = (kind: string, key: string) => this.barLabel(kind, key);
    return [
      { kind: 'field' as const, bars: changeBars(d.byField, (k) => label('field', k)) },
      { kind: 'status' as const, bars: changeBars(d.byStatus, (k) => label('status', k)) },
      { kind: 'role' as const, bars: changeBars(d.byRole, (k) => label('role', k)) },
    ];
  });

  protected readonly list = computed(() => {
    const d = this.data();
    return d ? changeListFilter(d.list, this.pick()) : [];
  });

  private readonly weekMax = computed(() => Math.max(1, ...(this.data()?.weeks ?? []).map((w) => w.changes)));

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe({ error: () => {/* names fall back to ids */} });
    this.people.ensureLoaded().subscribe({ error: () => {/* no person filter */} });
    if (this.projects.projects().length === 0) this.projects.load().subscribe({ error: () => {/* no project filter */} });
    this.destroyRef.onDestroy(() => this.request?.unsubscribe());
    this.fetch();
  }

  protected set(patch: Partial<TaskChangesFilter>): void {
    const next = periodPatch(this.filter(), patch);
    if (!next) return;
    this.filter.set(next);
    this.pick.set(null);
    this.fetch();
  }

  /** Only the latest filter's answer lands: a slower earlier one is dropped. */
  protected fetch(): void {
    this.request?.unsubscribe();
    this.data.set(null);
    this.error.set(false);
    this.request = this.store.loadTaskChanges(this.filter()).subscribe({
      next: (d) => this.data.set(d),
      error: () => this.error.set(true),
    });
  }

  protected pickBar(kind: ChangePick['kind'], key: string): void {
    const cur = this.pick();
    this.pick.set(cur && cur.kind === kind && cur.key === key ? null : { kind, key });
    this.moreTasks.set(false);
  }

  protected isPicked(kind: string, key: string): boolean {
    const p = this.pick();
    return !!p && p.kind === kind && p.key === key;
  }

  protected weekShare(n: number): number { return (n / this.weekMax()) * 100; }

  private barLabel(kind: string, key: string): string {
    if (!key) return this.translate.instant('analytics.changes.notRecorded');
    switch (kind) {
      case 'field': return this.translate.instant('analytics.changes.field.' + key);
      case 'status': return this.translate.instant('task.status.' + key);
      case 'role': return this.translate.instant('analytics.changes.role.' + key);
    }
    return key;
  }

  protected rolesOf(roles: Record<string, number>): string {
    return Object.entries(roles)
      .sort((a, b) => b[1] - a[1])
      .map(([r, n]) => `${this.barLabel('role', r)} ${n}`)
      .join(', ');
  }

  protected fieldsOf(fields: string[]): string {
    return fields.map((f) => this.barLabel('field', f)).join(', ');
  }
}
