import { DatePipe, NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Injector, afterNextRender, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule } from '@ngx-translate/core';
import { map } from 'rxjs';

import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { QuickCreateService } from '../../core/quick-create.service';
import { STATUSES, TaskSummary, TaskStatus } from '../../shared/models';
import { REVIEW_MARK_ICON, docRef, parseDocRef, tasksByAnchor } from '../../shared/review';
import { DocSection } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import { ReviewOutlineItem, ReviewView, ReviewsStore } from '../../state/reviews.store';
import { WikiSectionsComponent } from '../wiki/wiki-sections.component';
import { ReviewCountsComponent } from './review-counts.component';

/**
 * One review report (/review/:id): a table of contents over its headings and
 * findings, the report itself with every heading and finding addressable by
 * its anchor (/review/:id#f-2-1), and under each finding the tasks that link
 * to it plus a button that files a new one. The task carries only the
 * finding's title and the link — the report is closed to IT, the task may be
 * read wider.
 */
@Component({
  selector: 'op-review-view',
  imports: [
    DatePipe, NgTemplateOutlet, RouterLink, TranslateModule,
    BadgeComponent, ButtonComponent, CardComponent, ChipComponent, IconComponent,
    WikiSectionsComponent, ReviewCountsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="rr">
      <ng-template #back>
        <a class="rr__back" routerLink="/review">
          <ds-icon name="arrow_back" [size]="16" />
          <span>{{ 'review.back' | translate }}</span>
        </a>
      </ng-template>

      @if (view(); as v) {
        <header class="rr__head">
          <div class="rr__eyebrow">
            <ng-container [ngTemplateOutlet]="back" />
            @if (v.document.section) {
              <ds-badge variant="accent" [attr.title]="'wiki.docs.sectionClosed' | translate">
                <ds-icon name="lock" [size]="12" /> {{ ('accessSections.names.' + v.document.section) | translate }}
              </ds-badge>
            }
            <op-review-counts [counts]="v.outline.counts" />
          </div>
          <h1 class="ds-h1 rr__title">{{ v.document.title }}</h1>
          @if (v.document.summary; as summary) {
            <p id="rr-summary" class="rr__summary" [class.rr__summary--clamped]="!summaryOpen()">{{ summary }}</p>
            @if (summary.length > summaryClampAt) {
              <ds-button class="rr__more" variant="link" size="sm" (click)="toggleSummary()"
                         [attr.aria-expanded]="summaryOpen()" aria-controls="rr-summary">
                {{ (summaryOpen() ? 'common.showLess' : 'review.showSummary') | translate }}
              </ds-button>
            }
          }
          <p class="rr__meta">
            <span class="ds-tabular">{{ v.document.updatedAt | date: 'd MMM y, HH:mm' }}</span>
            @if (projectNames(); as names) { <span>· {{ names }}</span> }
            <a class="rr__doclink" [routerLink]="['/wiki/doc', v.document.id]">
              <ds-icon name="description" [size]="14" />
              <span>{{ 'review.openDocument' | translate }}</span>
            </a>
            @if (docTasks().length > 0) {
              <button type="button" class="rr__doctasks" (click)="toggleDocTasks()"
                      [attr.aria-expanded]="docTasksOpen()" aria-controls="rr-doctasks">
                <ds-icon name="task_alt" [size]="14" />
                <span class="ds-tabular">{{ 'review.docTasks' | translate: { count: docTasks().length } }}</span>
                <ds-icon [name]="docTasksOpen() ? 'expand_less' : 'expand_more'" [size]="14" />
              </button>
            }
          </p>
          @if (docTasksOpen() && docTasks().length > 0) {
            <ul id="rr-doctasks" class="rr__tasks">
              @for (t of docTasks(); track t.id) {
                <li>
                  <a class="rr__task" [routerLink]="['/task', t.id]">
                    <ds-chip variant="status" [token]="t.status">{{ statusKey(t.status) | translate }}</ds-chip>
                    <span class="rr__task-title">{{ t.title }}</span>
                  </a>
                </li>
              }
            </ul>
          }
        </header>

        <div class="rr__layout">
          <nav class="rr__toc" [attr.aria-label]="'review.contents' | translate">
            <!-- A phone folds the contents behind a toggle; from 1024px they
                 always stand beside the report and the toggle is not drawn. -->
            <button type="button" class="rr__toc-toggle" (click)="tocOpen.set(!tocOpen())"
                    [attr.aria-expanded]="tocOpen()" aria-controls="rr-toc-list">
              <ds-icon [name]="tocOpen() ? 'expand_more' : 'chevron_right'" [size]="18" />
              <span>{{ 'review.contents' | translate }}</span>
              <span class="rr__toc-count ds-tabular">{{ 'review.findingsCount' | translate: { count: findings().length } }}</span>
            </button>
            <h2 class="rr__toc-heading">
              <span>{{ 'review.contents' | translate }}</span>
              <span class="rr__toc-count ds-tabular">{{ 'review.findingsCount' | translate: { count: findings().length } }}</span>
            </h2>
            <ol id="rr-toc-list" class="rr__toc-list" [class.rr__toc-list--open]="tocOpen()">
              @for (item of v.outline.items; track item.anchor) {
                <li [class]="'rr__toc-item rr__toc-item--' + (item.kind === 'finding' ? 'finding' : 'h' + item.level)">
                  <a [routerLink]="[]" [fragment]="item.anchor" (click)="goTo(item.anchor)"
                     [class.rr__toc-link--active]="item.anchor === fragment()"
                     [attr.aria-current]="item.anchor === fragment() ? 'location' : null" class="rr__toc-link">
                    @if (markIcon(item); as icon) {
                      <ds-icon [name]="icon" [size]="14" [class]="'rr__mark rr__mark--' + item.mark" />
                      @if (item.kind === 'finding' && item.mark) {
                        <span class="rr__sr">{{ ('review.severity.' + item.mark) | translate }}:</span>
                      }
                    }
                    <span class="rr__toc-text">{{ item.text }}</span>
                    @if (item.kind === 'finding' && taskCount(item.anchor) > 0) {
                      <span class="rr__toc-tasks ds-tabular" [attr.title]="'review.linkedTasks' | translate">
                        <ds-icon name="task_alt" [size]="12" />{{ taskCount(item.anchor) }}
                      </span>
                    }
                  </a>
                </li>
              }
            </ol>
          </nav>

          <div class="rr__body">
            <op-wiki-sections [sections]="sections()" [anchors]="anchors()" [after]="findingActions" />
          </div>
        </div>

        <ng-template #findingActions let-i>
          @if (findingAt(i); as f) {
            <div class="rr__finding">
              @for (t of tasksFor(f.anchor); track t.id) {
                <a class="rr__task" [routerLink]="['/task', t.id]">
                  <ds-chip variant="status" [token]="t.status">{{ statusKey(t.status) | translate }}</ds-chip>
                  <span class="rr__task-title">{{ t.title }}</span>
                </a>
              }
              <ds-button variant="ghost" size="sm" (click)="createTask(f)">
                <ds-icon ds-button-leading name="add_task" [size]="16" />
                {{ 'review.createTask' | translate }}
              </ds-button>
            </div>
          }
        </ng-template>
      } @else if (state() === 'notFound') {
        <ng-container [ngTemplateOutlet]="back" />
        <ds-card padding="md">
          <p class="rr__state"><ds-icon name="search_off" [size]="20" /> {{ 'review.notFound' | translate }}</p>
        </ds-card>
      } @else if (state() === 'error') {
        <ng-container [ngTemplateOutlet]="back" />
        <ds-card padding="md">
          <p class="rr__state" role="alert">
            <ds-icon name="error" [size]="20" /> {{ 'review.loadFailed' | translate }}
            <ds-button variant="secondary" size="sm" (click)="fetch(id())">{{ 'common.retry' | translate }}</ds-button>
          </p>
        </ds-card>
      } @else {
        <ng-container [ngTemplateOutlet]="back" />
        <p class="rr__state">{{ 'common.loading' | translate }}</p>
      }
    </div>
  `,
  styles: [`
    .rr { padding: 1rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1200px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .rr { padding: 1.5rem 2rem; } }
    .rr__back {
      display: inline-flex; align-items: center; gap: 0.375rem; align-self: flex-start; min-height: 32px;
      font-size: 0.875rem; color: var(--text-secondary); text-decoration: none;
    }
    .rr__back:hover { color: var(--accent); }
    .rr__back:focus-visible, .rr__task:focus-visible, .rr__doctasks:focus-visible {
      outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm);
    }
    .rr__head { display: flex; flex-direction: column; gap: 0.5rem; min-width: 0; }
    .rr__eyebrow { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .rr__title { margin: 0; overflow-wrap: anywhere; }
    .rr__summary { margin: 0; color: var(--text-secondary); }
    .rr__summary--clamped {
      display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden;
    }
    .rr__more { align-self: flex-start; }
    .rr__doctasks {
      display: inline-flex; align-items: center; gap: 0.25rem; min-height: 32px; padding: 0;
      background: none; border: 0; cursor: pointer; font: inherit; color: var(--accent);
    }
    .rr__meta {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem 0.5rem;
      margin: 0; font-size: 0.8125rem; color: var(--text-secondary);
    }
    .rr__doclink { display: inline-flex; align-items: center; gap: 0.25rem; color: var(--accent); text-decoration: none; }
    .rr__doclink:hover { text-decoration: underline; }
    .rr__tasks { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }

    .rr__layout { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
    .rr__body { min-width: 0; }
    .rr__toc { background: var(--surface-sunken); border-radius: var(--radius-md); padding: 0.25rem; min-width: 0; }
    .rr__toc-toggle {
      display: flex; align-items: center; gap: 0.375rem; width: 100%; min-height: 40px;
      padding: 0.375rem 0.5rem; background: none; border: 0; cursor: pointer;
      font-family: var(--font-compact); font-size: 0.875rem; font-weight: 500; color: var(--text-primary);
    }
    .rr__toc-count { margin-left: auto; font-size: 0.75rem; color: var(--text-muted); font-weight: 400; }
    .rr__toc-heading {
      display: none; align-items: center; gap: 0.375rem; margin: 0; padding: 0.5rem 0.5rem 0.25rem;
      font-family: var(--font-compact); font-size: 0.875rem; font-weight: 500; color: var(--text-primary);
    }
    .rr__sr {
      position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px;
      overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; border: 0;
    }
    .rr__toc-tasks { flex: none; }
    .rr__toc-list { display: none; list-style: none; margin: 0; padding: 0 0 0.25rem; }
    .rr__toc-list--open { display: block; }
    .rr__toc-link {
      display: flex; align-items: flex-start; gap: 0.375rem; padding: 0.3125rem 0.5rem;
      border-radius: var(--radius-sm); font-size: 0.8125rem; line-height: 1.35;
      color: var(--text-secondary); text-decoration: none;
    }
    .rr__toc-link:hover { background: var(--surface-raised); color: var(--text-primary); }
    .rr__toc-link--active { background: var(--accent-soft); color: var(--text-primary); }
    @media (max-width: 1023.98px) { .rr__toc-link { min-height: 32px; padding-block: 0.4375rem; } }
    .rr__toc-text { flex: 1; min-width: 0; overflow-wrap: anywhere; }
    .rr__toc-item--h1 .rr__toc-link, .rr__toc-item--h2 .rr__toc-link { font-weight: 600; color: var(--text-primary); }
    .rr__toc-item--h3 .rr__toc-link { padding-left: 1rem; }
    .rr__toc-item--finding .rr__toc-link { padding-left: 1.5rem; }
    .rr__toc-tasks { display: inline-flex; align-items: center; gap: 0.125rem; font-size: 0.6875rem; color: var(--text-muted); }
    .rr__mark { flex: none; margin-top: 0.0625rem; color: var(--text-muted); }
    .rr__mark--bug { color: var(--review-bug-fg); }
    .rr__mark--risk { color: var(--review-risk-fg); }
    .rr__mark--quality { color: var(--review-quality-fg); }

    .rr__finding { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem 0.75rem; margin-top: 0.375rem; }
    .rr__task {
      display: inline-flex; align-items: center; gap: 0.375rem; min-width: 0; max-width: 100%;
      font-size: 0.8125rem; color: var(--text-primary); text-decoration: none;
    }
    .rr__task:hover .rr__task-title { text-decoration: underline; }
    .rr__task-title { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .rr__state { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0; color: var(--text-secondary); }

    /* From 1024px the contents stand beside the report and stay in view. */
    @media (min-width: 1024px) {
      .rr__layout { display: grid; grid-template-columns: 17rem minmax(0, 1fr); align-items: start; gap: 2rem; }
      .rr__toc { position: sticky; top: 1rem; max-height: calc(100vh - 2rem); overflow-y: auto; }
      .rr__toc-toggle { display: none; }
      .rr__toc-heading { display: flex; }
      .rr__toc-list { display: block; }
    }
  `],
})
export class ReviewViewComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly store = inject(ReviewsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly quickCreate = inject(QuickCreateService);
  private readonly injector = inject(Injector);
  /** What the overlay created before this screen opened is not ours to show. */
  private readonly createdBefore = this.quickCreate.created()?.seq ?? 0;
  /** Answers to an earlier report are dropped once another one is asked for. */
  private generation = 0;

  protected readonly id = toSignal(this.route.paramMap.pipe(map((p) => p.get('id') ?? '')), { initialValue: '' });
  protected readonly fragment = toSignal(this.route.fragment, { initialValue: null });

  protected readonly view = signal<ReviewView | null>(null);
  protected readonly state = signal<'loading' | 'notFound' | 'error'>('loading');
  private readonly tasks = signal<readonly TaskSummary[]>([]);
  /** Folded on a phone so the report comes first; always shown from 1024px. */
  protected readonly tocOpen = signal(false);
  protected readonly summaryOpen = signal(false);
  protected readonly docTasksOpen = signal(false);
  /** Shorter than this, three lines hold the summary and no toggle is drawn. */
  protected readonly summaryClampAt = 220;

  protected readonly findings = computed(() => (this.view()?.outline.items ?? []).filter((i) => i.kind === 'finding'));
  private readonly findingByIndex = computed(() => new Map(this.findings().map((f) => [f.index, f])));
  protected readonly anchors = computed(() => new Map((this.view()?.outline.items ?? []).map((i) => [i.index, i.anchor])));

  /** The report as the screen shows it: headings without the glyph they open
   *  with (the outline's text), everything else as stored. */
  protected readonly sections = computed<DocSection[]>(() => {
    const v = this.view();
    if (!v) return [];
    const text = new Map(v.outline.items.filter((i) => i.kind === 'heading').map((i) => [i.index, i.text]));
    return (v.document.sections ?? []).map((s, i) => (text.has(i) ? { ...s, text: text.get(i) } : s));
  });

  private readonly byAnchor = computed(() => tasksByAnchor(this.tasks(), this.view()?.document.id ?? ''));
  protected readonly docTasks = computed(() => this.byAnchor().get('') ?? []);

  protected readonly projectNames = computed(() => (this.view()?.document.projectIds ?? [])
    .map((id) => this.projects.byId(id)?.name)
    .filter((n): n is string => !!n)
    .join(', '));

  constructor() {
    if (this.projects.projects().length === 0) this.projects.load().subscribe({ error: () => {} });
    effect(() => {
      const id = this.id();
      untracked(() => this.fetch(id));
    });
    // A task filed from here appears under its finding without a reload.
    effect(() => {
      const c = this.quickCreate.created();
      const docId = this.view()?.document.id;
      if (!c || c.seq <= this.createdBefore || !docId) return;
      if (!(c.task.wikiLinks ?? []).some((ref) => parseDocRef(ref)?.id === docId)) return;
      untracked(() => this.tasks.update((list) => mergeTasks(list, [c.task])));
    });
    // Land on the finding the address names — on opening the report, and when
    // a link to another finding of the same report changes only the fragment.
    effect(() => {
      const f = this.fragment();
      if (!f || !this.view()) return;
      afterNextRender(() => this.scrollTo(f), { injector: this.injector });
    });
  }

  protected fetch(id: string): void {
    if (!id) return;
    const generation = ++this.generation;
    this.view.set(null);
    this.tasks.set([]);
    this.tocOpen.set(false);
    this.summaryOpen.set(false);
    this.docTasksOpen.set(false);
    this.state.set('loading');
    this.store.get(id).subscribe({
      next: (v) => {
        if (generation === this.generation) this.view.set(v);
      },
      error: (e) => {
        if (generation === this.generation) this.state.set(e?.status === 404 ? 'notFound' : 'error');
      },
    });
    // A task created while this is on its way stays: the answer is merged in.
    this.store.tasksOf(id).subscribe({
      next: (tasks) => {
        if (generation === this.generation) this.tasks.update((list) => mergeTasks(tasks, list));
      },
      error: () => {},
    });
  }

  protected toggleSummary(): void {
    this.summaryOpen.update((v) => !v);
  }

  protected toggleDocTasks(): void {
    this.docTasksOpen.update((v) => !v);
  }

  protected findingAt(index: number): ReviewOutlineItem | undefined {
    return this.findingByIndex().get(index);
  }

  protected tasksFor(anchor: string): TaskSummary[] {
    return this.byAnchor().get(anchor) ?? [];
  }

  protected taskCount(anchor: string): number {
    return this.tasksFor(anchor).length;
  }

  protected markIcon(item: ReviewOutlineItem): string | null {
    return item.mark ? REVIEW_MARK_ICON[item.mark] : null;
  }

  protected statusKey(status: TaskStatus): string {
    return STATUSES.find((s) => s.key === status)?.labelKey ?? status;
  }

  /** The router changes the fragment; scrolling is ours, since the app does
   *  not turn on the router's anchor scrolling. On a phone the contents fold
   *  away so the finding is what's in view. */
  protected goTo(anchor: string): void {
    this.tocOpen.set(false);
    // The same fragment again changes nothing in the router, so the click
    // scrolls itself; a new one is scrolled to by the fragment effect too.
    afterNextRender(() => this.scrollTo(anchor), { injector: this.injector });
  }

  /** A section wrapper is `display: contents` and has no box to scroll to,
   *  so the scroll goes to what it holds. */
  private scrollTo(anchor: string): void {
    const el = document.getElementById(anchor);
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    (el?.firstElementChild ?? el)?.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' });
  }

  protected createTask(f: ReviewOutlineItem): void {
    const d = this.view()?.document;
    if (!d) return;
    this.quickCreate.open({
      title: f.text,
      linkedProjectId: d.projectIds?.[0],
      wikiLinks: [docRef(d.id, f.anchor)],
    });
  }
}

/** The tasks of `first` and those of `second` it doesn't have, in that order. */
function mergeTasks(first: readonly TaskSummary[], second: readonly TaskSummary[]): TaskSummary[] {
  const ids = new Set(first.map((t) => t.id));
  return [...first, ...second.filter((t) => !ids.has(t.id))];
}
