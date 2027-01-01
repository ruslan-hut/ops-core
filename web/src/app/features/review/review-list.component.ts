import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, signal, untracked } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Subscription } from 'rxjs';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { DsFilter } from '../../../ui/toolbar-filters';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { ProjectsStore } from '../../state/projects.store';
import { ReviewSummary, ReviewsStore } from '../../state/reviews.store';
import { ReviewCountsComponent } from './review-counts.component';

/**
 * The review screen (/review): review reports from the 1C configuration repo, newest first, with
 * their findings counted. Only the review section's people get here — the
 * route guard and the server's own gate say so.
 */
@Component({
  selector: 'op-review-list',
  imports: [
    LiveDatePipe, RouterLink, TranslateModule,
    CardComponent, IconComponent, ButtonComponent, PageComponent, SearchBoxComponent, ToolbarComponent,
    ReviewCountsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'review.title' | translate">
      <ds-toolbar [filters]="filters()" (filterChange)="project.set($event['project'])" (reset)="project.set('')">
        <ds-search-box size="toolbar" [value]="search()" (valueChange)="setSearch($event)"
                       [placeholder]="'review.search' | translate" />
      </ds-toolbar>

      @if (projectsFailed() || optionsFailed()) {
        <div class="rv__state" role="alert">
          {{ (projectsFailed() ? 'projects.errors.loadFailed' : 'review.optionsFailed') | translate }}
          <ds-button variant="secondary" size="sm" [ariaLabel]="'review.retryProjects' | translate" (click)="retryOptions()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (loading()) {
        <p class="rv__state" role="status">{{ 'common.loading' | translate }}</p>
      } @else if (failed()) {
        <ds-card padding="lg">
          <div class="rv__state" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'review.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else if (rows().length === 0) {
        <ds-card padding="lg">
          <div class="rv__state">
            <ds-icon name="rate_review" [size]="32" />
            <span>{{ (filtered() ? 'review.emptyFiltered' : 'review.empty') | translate }}</span>
          </div>
        </ds-card>
      } @else {
        <div class="ds-table-wrap ds-table-wrap--fit rv__desktop">
          <table class="ds-table rv__table">
            <thead>
              <tr>
                <th>{{ 'review.col.report' | translate }}</th>
                <th class="ds-table__p2">{{ 'review.col.projects' | translate }}</th>
                <th>{{ 'review.col.findings' | translate }}</th>
                <th class="ds-table__num">{{ 'review.col.updated' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (r of rows(); track r.id) {
                <tr>
                  <td>
                    <a class="rv__link" [routerLink]="['/review', r.id]" queryParamsHandling="preserve">{{ r.title }}</a>
                    @if (r.summary) { <div class="rv__sub">{{ r.summary }}</div> }
                  </td>
                  <td class="rv__sub ds-table__p2">{{ projectNames(r) || '—' }}</td>
                  <td><op-review-counts [counts]="r.counts" /></td>
                  <td class="rv__sub ds-table__num">{{ r.updatedAt | date: 'd MMM y' }}</td>
                </tr>
              }
            </tbody>
          </table>
        </div>

        <ul class="rv__mobile">
          @for (r of rows(); track r.id) {
            <li>
              <a class="rv__card" [routerLink]="['/review', r.id]" queryParamsHandling="preserve">
                <span class="rv__card-title">{{ r.title }}</span>
                <op-review-counts [counts]="r.counts" />
                <span class="rv__sub">
                  <span class="ds-tabular">{{ r.updatedAt | date: 'd MMM y' }}</span>@if (projectNames(r); as names) { · {{ names }} }
                </span>
              </a>
            </li>
          }
        </ul>
      }
    </ds-page>
  `,
  styles: [`
    .rv__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .rv__table tbody td { vertical-align: top; }
    .rv__link { color: var(--accent-soft-fg); font-weight: 600; text-decoration: none; }
    .rv__link:hover { text-decoration: underline; }
    .rv__link:focus-visible, .rv__card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .rv__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    div.rv__sub { max-width: 48rem; }
    .rv__desktop { display: none; }
    .rv__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .rv__card {
      display: flex; flex-direction: column; gap: 0.375rem; padding: 0.875rem 1rem; font-size: 0.875rem;
      color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card);
      transition: box-shadow var(--motion-fast) var(--motion-ease);
    }
    .rv__card:hover { box-shadow: var(--shadow-card-hover); }
    .rv__card-title { font-weight: 500; color: var(--accent-soft-fg); }
    @media (min-width: 768px) {
      .rv__desktop { display: block; }
      .rv__mobile { display: none; }
    }
  `],
})
export class ReviewListComponent {
  private readonly store = inject(ReviewsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly i18n = inject(TranslationService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly search = signal('');
  protected readonly project = signal('');
  protected readonly filtered = computed(() => !!this.search().trim() || !!this.project());

  protected readonly rows = signal<ReviewSummary[]>([]);
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);

  /** The projects a review is filed under, of every report loaded unfiltered —
   *  offering the whole company's projects would mostly offer nothing. */
  private readonly seenProjects = signal<ReadonlySet<string>>(new Set());
  protected readonly projectOptions = computed<DsSelectOption[]>(() => {
    const seen = this.seenProjects();
    const picked = this.project();
    return this.projects.projects()
      .filter((p) => seen.has(p.id) || p.id === picked)
      .map((p) => ({ value: p.id, label: p.name }))
      .sort((a, b) => a.label.localeCompare(b.label));
  });

  protected readonly filters = computed<DsFilter[]>(() => {
    this.i18n.lang();
    const options = this.projectOptions();
    if (options.length === 0 && !this.project()) return [];
    return [{ key: 'project', kind: 'one', group: 'what', label: this.i18n.t('review.col.projects'), options, value: this.project() }];
  });

  private searchTimer?: ReturnType<typeof setTimeout>;
  private request?: Subscription;
  private optionsRequest?: Subscription;
  private optionsLoaded = false;
  protected readonly optionsFailed = signal(false);

  protected readonly projectsFailed = signal(false);

  protected loadProjects(): void {
    this.projectsFailed.set(false);
    this.projects.load().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      error: () => this.projectsFailed.set(true),
    });
  }

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.search(), set: (v) => this.search.set(v) },
      { key: 'project', get: () => this.project(), set: (v) => this.project.set(v) },
    ]);
    if (this.projects.projects().length === 0) this.loadProjects();
    this.destroyRef.onDestroy(() => clearTimeout(this.searchTimer));
    effect(() => {
      this.project();
      this.search();
      if (!this.searchTimer) untracked(() => this.load());
    });
  }

  /** Typing waits for a pause, so each keystroke is not a request. */
  protected setSearch(text: string): void {
    clearTimeout(this.searchTimer);
    this.request?.unsubscribe();
    this.loading.set(true);
    this.search.set(text);
    this.searchTimer = setTimeout(() => {
      this.searchTimer = undefined;
      this.load();
    }, 300);
  }

  protected load(): void {
    this.request?.unsubscribe();
    const unfiltered = !this.filtered();
    this.loading.set(true);
    this.failed.set(false);
    if (!unfiltered && !this.optionsLoaded && !this.optionsFailed() && (!this.optionsRequest || this.optionsRequest.closed)) this.loadOptions();
    this.request = this.store.list({ projectId: this.project(), search: this.search() })
      .pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (rows) => {
        this.rows.set(rows);
        if (unfiltered) {
          this.optionsRequest?.unsubscribe();
          this.rememberProjects(rows);
        }
        this.loading.set(false);
      },
      error: () => {
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  private rememberProjects(rows: ReviewSummary[]): void {
    this.optionsLoaded = true;
    this.optionsFailed.set(false);
    this.seenProjects.set(new Set(rows.flatMap((r) => r.projectIds ?? [])));
  }

  private loadOptions(): void {
    this.optionsFailed.set(false);
    this.optionsRequest = this.store.list().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (rows) => this.rememberProjects(rows),
      error: () => this.optionsFailed.set(true),
    });
  }

  protected retryOptions(): void {
    if (this.projectsFailed()) this.loadProjects();
    if (this.optionsFailed()) this.loadOptions();
  }

  protected projectNames(r: ReviewSummary): string {
    return (r.projectIds ?? [])
      .map((id) => this.projects.byId(id)?.name)
      .filter((n): n is string => !!n)
      .join(', ');
  }
}
