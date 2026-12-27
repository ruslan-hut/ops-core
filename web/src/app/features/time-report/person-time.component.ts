import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { HttpErrorResponse } from '@angular/common/http';
import { takeUntilDestroyed, toObservable } from '@angular/core/rxjs-interop';
import { catchError, of, switchMap, tap } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import {
  PersonTimeReport, TimeExportList, TimeRecord, TimeReportStore, TimeTaskLine,
} from '../../state/time-report.store';
import { TimePeriod, dayDate, hm } from '../../shared/time-period';
import { shortTaskRef } from '../../shared/task-ref';
import { flagIcon } from '../../shared/time-entry';
import { TranslationService } from '../../core/i18n/translation.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';
import { TimeExportComponent } from './time-export.component';

type LoadState = 'loading' | 'ready' | 'forbidden' | 'badPeriod' | 'error';

const HIDDEN_KEY = '~hidden';

/** The project key a line filters by: its id, `-` for work outside any. */
function projectKey(projectId: string | undefined): string {
  return projectId || '-';
}

function taskKey(t: { hidden?: boolean; taskId?: string }): string {
  return t.hidden ? HIDDEN_KEY : (t.taskId ?? '');
}

/**
 * One person's time over a period: the totals, a line per project (a press
 * narrows the tasks to it), a line per task opening to its entries. The
 * person is the caller unless `person` names someone; the server answers 403
 * for anyone the caller doesn't answer for.
 *
 * `compact` is the drill-down inside the team report: no tiles and no raised
 * surfaces of its own — the row it opens under already says whose and how
 * much. The task list is one list on every width: a row's columns reflow
 * rather than a table and a card list both being rendered.
 */
@Component({
  selector: 'op-person-time',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe, RouterLink, TranslateModule,
    CardComponent, IconComponent, ButtonComponent, SkeletonComponent, TimeExportComponent,
  ],
  host: { '[class.pt--compact]': 'compact()' },
  template: `
    @switch (state()) {
      @case ('loading') {
        <div class="pt__tiles" aria-busy="true">
          @for (i of [1, 2, 3, 4]; track i) {
            <ds-card padding="sm"><ds-skeleton width="60%" height="1.75rem" /></ds-card>
          }
        </div>
      }
      @case ('forbidden') {
        <div class="pt__empty"><ds-icon name="lock" [size]="32" /><span>{{ 'timeReport.forbidden' | translate }}</span></div>
      }
      @case ('badPeriod') {
        <div class="pt__empty"><ds-icon name="event_busy" [size]="32" /><span>{{ 'timeReport.badPeriod' | translate }}</span></div>
      }
      @case ('error') {
        <div class="pt__empty" role="alert">
          <ds-icon name="error" [size]="32" />
          <span>{{ 'common.error' | translate }}</span>
          <ds-button variant="secondary" size="sm" (click)="reload()">
            <ds-icon ds-button-leading name="refresh" [size]="16" />
            {{ 'common.retry' | translate }}
          </ds-button>
        </div>
      }
      @case ('ready') {
        @if (report(); as r) {
          @if (!compact()) {
            <div class="pt__tiles">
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
                <div class="ds-caption">{{ 'timeReport.tasksCount' | translate }}</div>
                <div class="ds-metric ds-tabular">{{ r.tasks.length }}</div>
              </ds-card>
            </div>
          }

          @if (r.entries === 0 && r.autoMinutes === 0) {
            <div class="pt__empty">
              <ds-icon name="timer_off" [size]="32" />
              <span>{{ 'timeReport.empty' | translate }}</span>
              <span class="ds-hint ds-hide-phone">{{ 'timeReport.emptyHint' | translate }}</span>
            </div>
          } @else {
            <div class="pt__cols">
              <section class="pt__block" [attr.aria-label]="'timeReport.byProject' | translate">
                <div class="pt__cap">
                  <h3 class="ds-caption pt__cap-title">{{ 'timeReport.byProject' | translate }}</h3>
                  @if (project()) {
                    <ds-button variant="link" size="sm" (click)="project.set(null)">{{ 'timeReport.allProjects' | translate }}</ds-button>
                  }
                </div>
                <ul class="pt__projects pt__surface">
                  @for (p of r.projects; track (p.hidden ? '~' : projectKey(p.projectId))) {
                    <li>
                      @if (p.hidden) {
                        <div class="pt__proj pt__proj--hidden" [title]="'timeReport.hiddenHint' | translate">
                          <span class="pt__proj-name"><ds-icon name="lock" [size]="14" />{{ 'timeReport.hiddenTasks' | translate }}</span>
                          <span class="pt__proj-time ds-tabular">{{ hm(p.minutes) }}<span class="pt__proj-auto" [title]="'timeReport.autoHint' | translate"> · {{ 'timeReport.autoCol' | translate }} {{ hm(p.autoMinutes) }}</span></span>
                          <span class="pt__bar" aria-hidden="true"><span [style.width.%]="share(p.minutes)"></span></span>
                        </div>
                      } @else {
                        <button type="button" class="pt__proj"
                                [class.pt__proj--on]="project() === projectKey(p.projectId)"
                                [attr.aria-pressed]="project() === projectKey(p.projectId)"
                                (click)="toggleProject(projectKey(p.projectId))">
                          <span class="pt__proj-name">
                            @if (p.projectId) { {{ p.name || p.projectId }} } @else { {{ 'timeReport.noProject' | translate }} }
                          </span>
                          <span class="pt__proj-time ds-tabular">{{ hm(p.minutes) }}<span class="pt__proj-auto" [title]="'timeReport.autoHint' | translate"> · {{ 'timeReport.autoCol' | translate }} {{ hm(p.autoMinutes) }}</span></span>
                          <span class="pt__bar" aria-hidden="true"><span [style.width.%]="share(p.minutes)"></span></span>
                        </button>
                      }
                    </li>
                  }
                </ul>
              </section>

              <section class="pt__block" [attr.aria-label]="'timeReport.byTask' | translate">
                <div class="pt__cap">
                  <h3 class="ds-caption pt__cap-title">{{ 'timeReport.byTask' | translate }}</h3>
                  <op-time-export (pick)="download($event)" [busy]="exporting()" />
                </div>
                <div class="pt__surface">
                  <div class="pt__row pt__row--head ds-hide-phone" aria-hidden="true">
                    <span class="pt__h-title">{{ 'timeReport.cols.task' | translate }}</span>
                    <span class="pt__h-proj">{{ 'timeReport.cols.project' | translate }}</span>
                    <span class="pt__h-time pt__num">{{ 'timeReport.cols.time' | translate }}</span>
                    <span class="pt__h-auto pt__num" [title]="'timeReport.autoHint' | translate">{{ 'timeReport.autoCol' | translate }}</span>
                    <span class="pt__h-count pt__num">{{ 'timeReport.cols.entries' | translate }}</span>
                  </div>
                  <ul class="pt__tasks">
                    @for (t of tasks(); track key(t)) {
                      <li class="pt__item">
                        <div class="pt__row">
                          <ds-button class="pt__x" variant="ghost" size="sm" [disabled]="t.entries === 0" (click)="toggle(key(t))"
                                     [ariaExpanded]="open().has(key(t))"
                                     [ariaLabel]="(open().has(key(t)) ? 'timeReport.collapse' : 'timeReport.expand') | translate">
                            <ds-icon [name]="open().has(key(t)) ? 'expand_less' : 'expand_more'" [size]="18" />
                          </ds-button>
                          <span class="pt__title">
                            @if (t.hidden) {
                              <span class="pt__hidden" [title]="'timeReport.hiddenHint' | translate"><ds-icon name="lock" [size]="14" />{{ 'timeReport.hiddenTasks' | translate }}</span>
                            } @else {
                              <a class="pt__task" [routerLink]="[]" [queryParams]="{ open: t.taskId }" queryParamsHandling="merge"
                                 [title]="'timeReport.openTask' | translate">
                                <span class="ds-mono pt__ref">{{ ref(t.taskId) }}</span>{{ t.title }}
                              </a>
                            }
                          </span>
                          <span class="pt__proj-cell">
                            @if (!t.hidden) {
                              @if (t.projectId) { {{ t.projectName || t.projectId }} } @else { {{ 'timeReport.noProject' | translate }} }
                            }
                          </span>
                          <span class="pt__num pt__time ds-tabular">
                            @if (t.flagged) {
                              <span class="pt__flag" role="img" tabindex="0" [title]="'timeReport.flagged' | translate: { count: t.flagged }"
                                    [attr.aria-label]="'timeReport.flagged' | translate: { count: t.flagged }">
                                <ds-icon name="warning" [size]="14" />
                              </span>
                            }
                            {{ hm(t.minutes) }}
                          </span>
                          <span class="pt__num pt__auto ds-tabular"><span class="pt__count-label">{{ 'timeReport.autoCol' | translate }}: </span>{{ hm(t.autoMinutes) }}</span>
                          <span class="pt__num pt__count ds-tabular"><span class="pt__count-label">{{ 'timeReport.cols.entries' | translate }}: </span>{{ t.entries }}</span>
                        </div>
                        @if (open().has(key(t))) {
                          <ul class="pt__records">
                            @for (e of recordsByTask().get(key(t)) ?? []; track e.id) {
                              <li class="pt__rec ds-body-sm" [class.pt__rec--flag]="!!e.flag">
                                <span class="pt__rec-date ds-tabular">{{ day(e.date) | date: 'dd.MM.yyyy' }}</span>
                                <span class="pt__rec-time ds-tabular">{{ hm(e.minutes) }}</span>
                                <span class="pt__rec-src">
                                  <ds-icon [name]="e.source === 'timer' ? 'timer' : 'edit'" [size]="14" />
                                  {{ ('timeReport.source.' + e.source) | translate }}
                                </span>
                                @if (e.flag) {
                                  <span class="pt__rec-flag">
                                    <ds-icon [name]="flagIcon(e.flag)" [size]="14" />
                                    {{ ('timeReport.flag.' + e.flag) | translate: { measured: hm(e.measuredMinutes ?? 0) } }}
                                  </span>
                                }
                                <span class="pt__rec-comment">{{ e.comment }}</span>
                              </li>
                            }
                          </ul>
                        }
                      </li>
                    }
                  </ul>
                </div>
              </section>
            </div>
          }
        }
      }
    }
  `,
  styles: [`
    :host { display: flex; flex-direction: column; gap: 1rem; }
    .pt__tiles { display: grid; grid-template-columns: repeat(2, 1fr); gap: 0.5rem; }
    @media (min-width: 768px) { .pt__tiles { grid-template-columns: repeat(4, 1fr); } }
    .pt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 1rem; text-align: center; color: var(--text-muted);
      background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card);
    }
    .pt__cols { display: grid; grid-template-columns: 1fr; gap: 1rem; }
    @media (min-width: 1024px) { .pt__cols { grid-template-columns: minmax(14rem, 1fr) 2.5fr; align-items: start; } }
    .pt__block { display: flex; flex-direction: column; gap: 0.5rem; min-width: 0; }
    .pt__cap { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; flex-wrap: wrap; min-height: 2rem; }
    .pt__cap-title { margin: 0; color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.06em; }

    /* The raised region a list sits on (E1). Compact: the team row it opens
       under is the region already, so the lists lie flat on it. */
    .pt__surface { background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card); }
    :host(.pt--compact) .pt__surface,
    :host(.pt--compact) .pt__empty { background: transparent; box-shadow: none; }
    :host(.pt--compact) .pt__empty { padding: 0.75rem; }
    :host(.pt--compact) .pt__records { background: var(--surface-raised); border-radius: var(--radius-md); }

    .pt__projects { list-style: none; margin: 0; padding: 0.25rem; display: flex; flex-direction: column; gap: 0.125rem; }
    .pt__proj {
      display: grid; grid-template-columns: 1fr auto; grid-template-areas: "name time" "bar bar";
      gap: 0.25rem 0.75rem; width: 100%; padding: 0.5rem 0.625rem; min-height: 2.5rem;
      border: 0; border-radius: var(--radius-md); background: transparent; color: var(--text-primary);
      font: inherit; text-align: left; cursor: pointer;
    }
    .pt__proj:hover { background: var(--surface-sunken); }
    .pt__proj:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .pt__proj--on { background: var(--surface-sunken); box-shadow: inset 2px 0 0 var(--accent); }
    .pt__proj--hidden { cursor: default; color: var(--text-muted); }
    .pt__proj--hidden:hover { background: transparent; }
    .pt__proj-name { grid-area: name; display: inline-flex; align-items: center; gap: 0.375rem; min-width: 0; overflow-wrap: anywhere; }
    .pt__proj-time { grid-area: time; font-weight: 600; }
    .pt__bar { grid-area: bar; height: 4px; border-radius: 2px; background: var(--surface-sunken); overflow: hidden; }
    .pt__bar > span { display: block; height: 100%; background: var(--accent); }

    /* Task rows: on a phone the title over its project, time and count on
       the right; from 768px the columns of a table. */
    .pt__tasks { list-style: none; margin: 0; padding: 0; }
    .pt__item + .pt__item { border-top: 1px solid var(--border-subtle); }
    .pt__row {
      display: grid; align-items: center; gap: 0.125rem 0.5rem; padding: 0.375rem 0.625rem 0.375rem 0.25rem;
      grid-template-columns: 2.5rem minmax(0, 1fr) auto auto;
      grid-template-areas: "x title title time" "x proj atime count";
      font-family: var(--font-compact-narrow);
    }
    .pt__x { grid-area: x; }
    .pt__title { grid-area: title; min-width: 0; }
    .pt__proj-cell { grid-area: proj; color: var(--text-muted); min-width: 0; overflow-wrap: anywhere; }
    .pt__time { grid-area: time; font-weight: 600; }
    .pt__count { grid-area: count; color: var(--text-muted); }
    .pt__auto { grid-area: atime; color: var(--text-muted); }
    .pt__proj-auto { font-weight: 400; color: var(--text-muted); }
    .pt__num { text-align: right; white-space: nowrap; }
    .pt__h-title { grid-area: title; }
    .pt__h-proj { grid-area: proj; }
    .pt__h-time { grid-area: time; }
    .pt__h-count { grid-area: count; }
    .pt__h-auto { grid-area: atime; }
    @media (min-width: 768px) {
      .pt__row {
        grid-template-columns: 2.5rem minmax(0, 3fr) minmax(0, 1.25fr) 4rem 4rem 4.5rem;
        grid-template-areas: "x title proj time atime count";
      }
      .pt__count-label { display: none; }
      .pt__row--head {
        min-height: 2rem; background: var(--surface-sunken); border-radius: var(--radius-lg) var(--radius-lg) 0 0;
        font-size: 0.6875rem; font-weight: 600; letter-spacing: 0.06em; text-transform: uppercase; color: var(--text-muted);
      }
    }
    .pt__task { color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere; }
    .pt__task:hover { color: var(--accent); text-decoration: underline; }
    .pt__task:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .pt__ref { color: var(--text-muted); margin-right: 0.5rem; }
    .pt__hidden { display: inline-flex; align-items: center; gap: 0.375rem; color: var(--text-muted); font-style: italic; }

    .pt__records { list-style: none; margin: 0; padding: 0.25rem 0.75rem 0.5rem 2.75rem; background: var(--surface-sunken); }
    .pt__item:last-child .pt__records { border-radius: 0 0 var(--radius-lg) var(--radius-lg); }
    .pt__rec {
      display: grid; grid-template-columns: auto auto 1fr; grid-template-areas: "date time src" "comment comment comment";
      gap: 0.125rem 0.75rem; padding: 0.375rem 0;
    }
    .pt__rec + .pt__rec { border-top: 1px solid var(--border-subtle); }
    .pt__rec-date { grid-area: date; color: var(--text-muted); }
    .pt__rec-time { grid-area: time; font-weight: 600; }
    .pt__rec-src { grid-area: src; display: inline-flex; align-items: center; gap: 0.25rem; color: var(--text-muted); }
    .pt__rec-comment { grid-area: comment; overflow-wrap: anywhere; }
    /* An entry worth a second look: cut to the cap, stopped at the end of
       the day, or a timer entry over 10 hours (timereport.entryFlag). */
    .pt__rec--flag { background: var(--timer-warn-bg); margin: 0 -0.5rem; padding-inline: 0.5rem; border-radius: var(--radius-sm); }
    .pt__rec-flag {
      grid-column: 1 / -1; display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--timer-warn-fg); font-weight: 600;
    }
    .pt__flag { display: inline-flex; vertical-align: middle; margin-right: 0.25rem; color: var(--timer-warn-fg); }
    .pt__rec-comment:empty { display: none; }
    @media (min-width: 768px) {
      .pt__rec { grid-template-columns: 6.5rem 3.5rem 6.5rem 1fr; grid-template-areas: "date time src comment"; }
    }
  `],
})
export class PersonTimeComponent {
  private readonly store = inject(TimeReportStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  /** Whose report; null or empty is the caller's own. */
  readonly person = input<string | null>(null);
  readonly period = input.required<TimePeriod>();
  /** The drill-down inside the team report. */
  readonly compact = input(false);

  protected readonly state = signal<LoadState>('loading');
  protected readonly report = signal<PersonTimeReport | null>(null);
  protected readonly project = signal<string | null>(null);
  protected readonly exporting = signal(false);
  protected readonly open = signal<ReadonlySet<string>>(new Set());
  private readonly reloads = signal(0);

  protected readonly hm = hm;
  protected readonly flagIcon = flagIcon;
  protected readonly key = taskKey;
  protected readonly projectKey = projectKey;
  protected readonly day = dayDate;
  protected readonly ref = (id: string | undefined) => (id ? shortTaskRef(id) : '');

  protected readonly tasks = computed<TimeTaskLine[]>(() => {
    const r = this.report();
    const p = this.project();
    if (!r) return [];
    return p ? r.tasks.filter((t) => !t.hidden && projectKey(t.projectId) === p) : r.tasks;
  });

  /** Each task's entries, grouped once per report. */
  protected readonly recordsByTask = computed(() => {
    const m = new Map<string, TimeRecord[]>();
    for (const e of this.report()?.records ?? []) {
      const k = taskKey(e);
      const list = m.get(k);
      if (list) list.push(e);
      else m.set(k, [e]);
    }
    return m;
  });

  private readonly query = computed(() => ({ person: this.person(), period: this.period(), n: this.reloads() }));

  constructor() {
    toObservable(this.query).pipe(
      // The last answer stays on screen while the next one loads; only a
      // first load shows the skeleton.
      tap(() => { if (!this.report()) this.state.set('loading'); }),
      switchMap((q) => this.store.person(q.period, q.person).pipe(
        tap((r) => {
          this.report.set(r);
          const p = this.project();
          if (p && !r.projects.some((l) => !l.hidden && projectKey(l.projectId) === p)) this.project.set(null);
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

  protected share(minutes: number): number {
    const total = this.report()?.totalMinutes ?? 0;
    return total > 0 ? Math.max(2, Math.round((minutes / total) * 100)) : 0;
  }

  protected toggleProject(key: string): void {
    this.project.update((p) => (p === key ? null : key));
  }

  protected toggle(key: string): void {
    this.open.update((s) => {
      const next = new Set(s);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  }

  protected download(list: TimeExportList): void {
    this.exporting.set(true);
    this.store.export({
      scope: 'person', list, period: this.period(), person: this.person(), project: this.project(), lang: this.i18n.lang(),
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.exporting.set(false),
      error: () => {
        this.exporting.set(false);
        this.toast.danger(this.translate.instant('timeReport.export.failed'));
      },
    });
  }
}
