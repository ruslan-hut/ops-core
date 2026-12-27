import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { CardComponent } from '../../../ui/primitives/card.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { bindQueryParams } from '../../core/list-query';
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
    DatePipe, FormsModule, RouterLink, TranslateModule,
    CardComponent, EyebrowComponent, IconComponent, ButtonComponent, SearchBoxComponent, SelectComponent,
    ReviewCountsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="rv">
      <header class="rv__head">
        <ds-eyebrow class="ds-hide-phone" domain="work" />
        <h1 class="ds-h1 rv__title">{{ 'review.title' | translate }}</h1>
      </header>

      <div class="rv__toolbar">
        <ds-search-box class="rv__search" [value]="search()" (valueChange)="setSearch($event)"
                       [placeholder]="'review.search' | translate" />
        @if (projectOptions().length > 0) {
          <ds-select class="rv__project" [options]="projectOptions()" [clearable]="true"
                     [placeholder]="'review.allProjects' | translate"
                     [ngModel]="project()" (ngModelChange)="project.set($event || '')" />
        }
      </div>

      @if (loading() && rows().length === 0) {
        <p class="rv__state">{{ 'common.loading' | translate }}</p>
      } @else if (failed()) {
        <ds-card padding="lg">
          <div class="rv__state">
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
        <ds-card class="rv__desktop" padding="none">
          <table class="rv__table">
            <thead>
              <tr>
                <th>{{ 'review.col.report' | translate }}</th>
                <th>{{ 'review.col.projects' | translate }}</th>
                <th>{{ 'review.col.findings' | translate }}</th>
                <th class="rv__date">{{ 'review.col.updated' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (r of rows(); track r.id) {
                <tr>
                  <td>
                    <a class="rv__link" [routerLink]="['/review', r.id]">{{ r.title }}</a>
                    @if (r.summary) { <div class="rv__sub">{{ r.summary }}</div> }
                  </td>
                  <td class="rv__sub">{{ projectNames(r) || '—' }}</td>
                  <td><op-review-counts [counts]="r.counts" /></td>
                  <td class="rv__date rv__sub ds-tabular">{{ r.updatedAt | date: 'd MMM y' }}</td>
                </tr>
              }
            </tbody>
          </table>
        </ds-card>

        <ul class="rv__mobile">
          @for (r of rows(); track r.id) {
            <li>
              <a class="rv__card" [routerLink]="['/review', r.id]">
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
    </div>
  `,
  styles: [`
    .rv { padding: 1rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1100px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .rv { padding: 1.5rem 2rem; } }
    .rv__head { display: flex; flex-direction: column; gap: 0.125rem; }
    .rv__title { margin: 0; }
    /* One row on every width: search takes what the project pick leaves. */
    .rv__toolbar { display: flex; align-items: center; gap: 0.5rem; }
    .rv__search { flex: 1 1 0; min-width: 0; }
    .rv__project { flex: 0 1 45%; min-width: 0; max-width: 320px; }
    .rv__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .rv__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .rv__table thead th {
      padding: 0.625rem 1rem; text-align: left; font-family: var(--font-compact-narrow);
      font-weight: 500; font-size: 0.75rem; color: var(--text-secondary);
      background: var(--surface-sunken);
    }
    .rv__table tbody td { padding: 0.875rem 1rem; vertical-align: top; }
    .rv__table .rv__date { text-align: right; white-space: nowrap; }
    .rv__link { color: var(--accent); font-weight: 500; text-decoration: none; }
    .rv__link:hover { text-decoration: underline; }
    .rv__link:focus-visible, .rv__card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .rv__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .rv__desktop { display: none; }
    .rv__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .rv__card {
      display: flex; flex-direction: column; gap: 0.375rem; padding: 0.875rem 1rem; font-size: 0.875rem;
      color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card);
      transition: box-shadow var(--motion-fast) var(--motion-ease);
    }
    .rv__card:hover { box-shadow: var(--shadow-card-hover); }
    .rv__card-title { font-weight: 500; color: var(--accent); }
    @media (min-width: 768px) {
      .rv__desktop { display: block; }
      .rv__mobile { display: none; }
    }
  `],
})
export class ReviewListComponent {
  private readonly store = inject(ReviewsStore);
  private readonly projects = inject(ProjectsStore);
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

  private searchTimer?: ReturnType<typeof setTimeout>;
  private generation = 0;

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.search(), set: (v) => this.search.set(v) },
      { key: 'project', get: () => this.project(), set: (v) => this.project.set(v) },
    ]);
    if (this.projects.projects().length === 0) this.projects.load().subscribe({ error: () => {} });
    this.destroyRef.onDestroy(() => clearTimeout(this.searchTimer));
    effect(() => {
      this.project();
      this.search();
      untracked(() => this.load());
    });
  }

  /** Typing waits for a pause, so each keystroke is not a request. */
  protected setSearch(text: string): void {
    clearTimeout(this.searchTimer);
    this.searchTimer = setTimeout(() => this.search.set(text), 300);
  }

  protected load(): void {
    const generation = ++this.generation;
    const unfiltered = !this.filtered();
    this.loading.set(true);
    this.failed.set(false);
    this.store.list({ projectId: this.project(), search: this.search() }).subscribe({
      next: (rows) => {
        if (generation !== this.generation) return;
        this.rows.set(rows);
        if (unfiltered) this.seenProjects.set(new Set(rows.flatMap((r) => r.projectIds ?? [])));
        this.loading.set(false);
      },
      error: () => {
        if (generation !== this.generation) return;
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  protected projectNames(r: ReviewSummary): string {
    return (r.projectIds ?? [])
      .map((id) => this.projects.byId(id)?.name)
      .filter((n): n is string => !!n)
      .join(', ');
  }
}
