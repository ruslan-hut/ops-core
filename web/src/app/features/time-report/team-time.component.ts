import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, signal } from '@angular/core';
import { HttpErrorResponse } from '@angular/common/http';
import { takeUntilDestroyed, toObservable } from '@angular/core/rxjs-interop';
import { catchError, of, switchMap, tap } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TeamTimeReport, TimeExportList, TimeReportStore } from '../../state/time-report.store';
import { TimePeriod, hm } from '../../shared/time-period';
import { TranslationService } from '../../core/i18n/translation.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';
import { PersonTimeComponent } from './person-time.component';
import { TimeExportComponent } from './time-export.component';

type LoadState = 'loading' | 'ready' | 'forbidden' | 'badPeriod' | 'error';

/**
 * A lead's team over a period: the total, a line per person they answer for
 * (nobody dropped for logging nothing), each opening to that person's report —
 * tasks, then entries. One list on every width, so an open person is one
 * report instance, not a table's and a card list's copy.
 */
@Component({
  selector: 'op-team-time',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    TranslateModule,
    CardComponent, IconComponent, ButtonComponent, SkeletonComponent, PersonTimeComponent, TimeExportComponent,
  ],
  template: `
    @switch (state()) {
      @case ('loading') {
        <div class="tt__tiles" aria-busy="true">
          @for (i of [1, 2, 3, 4]; track i) {
            <ds-card padding="sm"><ds-skeleton width="60%" height="1.75rem" /></ds-card>
          }
        </div>
      }
      @case ('forbidden') {
        <ds-card padding="md"><p class="tt__empty"><ds-icon name="lock" [size]="32" /><span>{{ 'timeReport.forbidden' | translate }}</span></p></ds-card>
      }
      @case ('badPeriod') {
        <ds-card padding="md"><p class="tt__empty"><ds-icon name="event_busy" [size]="32" /><span>{{ 'timeReport.badPeriod' | translate }}</span></p></ds-card>
      }
      @case ('error') {
        <ds-card padding="md">
          <div class="tt__empty" role="alert">
            <ds-icon name="error" [size]="32" />
            <span>{{ 'common.error' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'common.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      }
      @case ('ready') {
        @if (report(); as r) {
          <div class="tt__tiles">
            <ds-card padding="sm">
              <div class="ds-caption">{{ 'timeReport.total' | translate }} · {{ 'timeReport.hoursUnit' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ hm(r.totalMinutes) }}</div>
            </ds-card>
            <ds-card padding="sm" [title]="'timeReport.autoHint' | translate">
              <div class="ds-caption">{{ 'timeReport.auto' | translate }} · {{ 'timeReport.hoursUnit' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ hm(r.autoMinutes) }}</div>
            </ds-card>
            <ds-card padding="sm">
              <div class="ds-caption">{{ 'timeReport.entries' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ r.entries }}</div>
            </ds-card>
            <ds-card padding="sm">
              <div class="ds-caption">{{ 'timeReport.people' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ r.people.length }}</div>
            </ds-card>
          </div>

          @if (r.people.length === 0) {
            <ds-card padding="md">
              <p class="tt__empty"><ds-icon name="group_off" [size]="32" /><span>{{ 'timeReport.emptyTeam' | translate }}</span></p>
            </ds-card>
          } @else {
            <div class="tt__cap">
              <h3 class="ds-caption tt__cap-title">{{ 'timeReport.people' | translate }}</h3>
              <op-time-export (pick)="download($event)" [busy]="exporting()" />
            </div>

            <div class="tt__surface">
              <div class="tt__row tt__row--head ds-hide-phone" aria-hidden="true">
                <span class="tt__name">{{ 'timeReport.cols.person' | translate }}</span>
                <span class="tt__time tt__num">{{ 'timeReport.cols.time' | translate }}</span>
                <span class="tt__auto tt__num" [title]="'timeReport.autoHint' | translate">{{ 'timeReport.autoCol' | translate }}</span>
                <span class="tt__entries tt__num">{{ 'timeReport.cols.entries' | translate }}</span>
                <span class="tt__tasks tt__num">{{ 'timeReport.cols.tasks' | translate }}</span>
              </div>
              <ul class="tt__list">
                @for (p of r.people; track p.email) {
                  <li class="tt__item">
                    <div class="tt__row" [class.tt__row--idle]="p.minutes === 0">
                      <ds-button class="tt__x" variant="ghost" size="sm" [disabled]="p.entries === 0 && p.autoMinutes === 0" (click)="toggle(p.email)"
                                 [ariaExpanded]="open().has(p.email)"
                                 [ariaLabel]="'timeReport.expandPerson' | translate: { name: p.name || p.email }">
                        <ds-icon [name]="open().has(p.email) ? 'expand_less' : 'expand_more'" [size]="18" />
                      </ds-button>
                      <span class="tt__name">
                        {{ p.name || p.email }}
                        @if (p.flagged) {
                          <span class="tt__flag" role="img" tabindex="0" [title]="'timeReport.flagged' | translate: { count: p.flagged }"
                                [attr.aria-label]="'timeReport.flagged' | translate: { count: p.flagged }">
                            <ds-icon name="warning" [size]="14" /><span aria-hidden="true">{{ p.flagged }}</span>
                          </span>
                        }
                      </span>
                      <span class="tt__time tt__num ds-tabular">{{ hm(p.minutes) }}</span>
                      <span class="tt__auto tt__num ds-tabular"><span class="tt__label">{{ 'timeReport.autoCol' | translate }}: </span>{{ hm(p.autoMinutes) }}</span>
                      <span class="tt__entries tt__num ds-tabular"><span class="tt__label">{{ 'timeReport.cols.entries' | translate }}: </span>{{ p.entries }}</span>
                      <span class="tt__tasks tt__num ds-tabular"><span class="tt__label">{{ 'timeReport.cols.tasks' | translate }}: </span>{{ p.tasks }}</span>
                    </div>
                    @if (open().has(p.email)) {
                      <op-person-time class="tt__drill" [person]="p.email" [period]="period()" [compact]="true" />
                    }
                  </li>
                }
              </ul>
            </div>
          }
        }
      }
    }
  `,
  styles: [`
    :host { display: flex; flex-direction: column; gap: 1rem; }
    .tt__tiles { display: grid; grid-template-columns: repeat(2, 1fr); gap: 0.5rem; }
    /* The person has entries worth a second look (timereport.entryFlag). */
    .tt__flag {
      display: inline-flex; align-items: center; gap: 0.125rem; margin-left: 0.375rem; vertical-align: middle;
      padding: 0 0.375rem; border-radius: var(--radius-pill);
      background: var(--timer-warn-bg); color: var(--timer-warn-fg); font-weight: 600; font-size: 0.75rem;
    }
    @media (min-width: 768px) { .tt__tiles { grid-template-columns: repeat(4, 1fr); } }
    .tt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1rem 0; margin: 0; text-align: center; color: var(--text-muted);
    }
    .tt__cap { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; flex-wrap: wrap; }
    .tt__cap-title { margin: 0; color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.06em; }
    .tt__surface { background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card); }
    .tt__list { list-style: none; margin: 0; padding: 0; }
    .tt__item + .tt__item { border-top: 1px solid var(--border-subtle); }
    .tt__row {
      display: grid; align-items: center; gap: 0.125rem 0.5rem; padding: 0.375rem 0.625rem 0.375rem 0.25rem;
      grid-template-columns: 2.5rem minmax(0, 1fr) auto auto;
      grid-template-areas: "x name name time" "x entries tasks atime";
      font-family: var(--font-compact-narrow);
    }
    .tt__x { grid-area: x; }
    .tt__name { grid-area: name; min-width: 0; overflow-wrap: anywhere; }
    .tt__time { grid-area: time; font-weight: 600; }
    .tt__entries { grid-area: entries; color: var(--text-muted); text-align: left; }
    .tt__tasks { grid-area: tasks; color: var(--text-muted); text-align: left; }
    .tt__auto { grid-area: atime; color: var(--text-muted); text-align: right; }
    .tt__num { white-space: nowrap; }
    .tt__time.tt__num { text-align: right; }
    .tt__row--idle { color: var(--text-muted); }
    @media (min-width: 768px) {
      .tt__row {
        grid-template-columns: 2.5rem minmax(0, 1fr) 5rem 5rem 5rem 5rem;
        grid-template-areas: "x name time atime entries tasks";
      }
      .tt__entries, .tt__tasks, .tt__auto { text-align: right; color: inherit; }
      .tt__label { display: none; }
      .tt__row--head {
        min-height: 2rem; background: var(--surface-sunken); border-radius: var(--radius-lg) var(--radius-lg) 0 0;
        font-size: 0.6875rem; font-weight: 600; letter-spacing: 0.06em; text-transform: uppercase; color: var(--text-muted);
      }
    }
    /* The drill-down lies on a recessed well under its row (E1), not on
       raised cards of its own. */
    .tt__drill { display: flex; padding: 0.75rem; background: var(--surface-sunken); }
    .tt__item:last-child .tt__drill { border-radius: 0 0 var(--radius-lg) var(--radius-lg); }
  `],
})
export class TeamTimeComponent {
  private readonly store = inject(TimeReportStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toast = inject(ToastService);

  readonly period = input.required<TimePeriod>();

  protected readonly state = signal<LoadState>('loading');
  protected readonly report = signal<TeamTimeReport | null>(null);
  protected readonly exporting = signal(false);
  protected readonly open = signal<ReadonlySet<string>>(new Set());
  private readonly destroyRef = inject(DestroyRef);
  private readonly reloads = signal(0);

  protected readonly hm = hm;

  private readonly query = computed(() => ({ period: this.period(), n: this.reloads() }));

  constructor() {
    toObservable(this.query).pipe(
      // The last answer stays on screen while the next loads, so the open
      // drill-downs live on and reload with the new period themselves.
      tap(() => { if (!this.report()) this.state.set('loading'); }),
      switchMap((q) => this.store.team(q.period).pipe(
        tap((r) => {
          this.report.set(r);
          this.state.set('ready');
        }),
        catchError((e: HttpErrorResponse) => {
          this.report.set(null);
          this.state.set(e.status === 403 ? 'forbidden' : e.status === 400 ? 'badPeriod' : 'error');
          return of(null);
        }),
      )),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe();
  }

  protected reload(): void {
    this.reloads.update((n) => n + 1);
  }

  protected toggle(email: string): void {
    this.open.update((s) => {
      const next = new Set(s);
      if (!next.delete(email)) next.add(email);
      return next;
    });
  }

  protected download(list: TimeExportList): void {
    this.exporting.set(true);
    this.store.export({ scope: 'team', list, period: this.period(), lang: this.i18n.lang() })
      .pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.exporting.set(false),
      error: () => {
        this.exporting.set(false);
        this.toast.danger(this.translate.instant('timeReport.export.failed'));
      },
    });
  }
}
