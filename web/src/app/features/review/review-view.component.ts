import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, afterNextRender, computed, effect, inject, signal, untracked, viewChild } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule } from '@ngx-translate/core';
import { Subscription, map } from 'rxjs';

import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { QuickCreateService } from '../../core/quick-create.service';
import { STATUSES, TaskSummary, TaskStatus } from '../../shared/models';
import { REVIEW_MARK_ICON, docRef, parseDocRef, tasksByAnchor } from '../../shared/review';
import { DocSection } from '../../state/documents.store';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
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
    LiveDatePipe, RouterLink, TranslateModule,
    BadgeComponent, ButtonComponent, CardComponent, ChipComponent, IconComponent, PageComponent,
    WikiSectionsComponent, ReviewCountsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="view()?.document?.title ?? ''" [back]="{ label: 'review.title' | translate, link: '/review', query: query() }">
      @if (view(); as v) {
        <div class="ds-record ds-record--reading">
        <div class="ds-record__main">
          <div class="rr__text">
          @if (taskState() === 'loading') {
            <p class="rr__state" role="status">{{ 'review.tasksLoading' | translate }}</p>
          } @else if (taskState() === 'error') {
            <div class="rr__state" role="alert">
              {{ 'review.tasksFailed' | translate }}
              <ds-button size="sm" variant="secondary" (click)="loadTasks()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
          @if (v.document.summary; as summary) {
            <p #summaryText id="rr-summary" class="rr__summary" [class.rr__summary--clamped]="!summaryOpen()">{{ summary }}</p>
            @if (summaryOpen() || clipped()) {
              <ds-button class="rr__more" variant="link" size="sm" (click)="toggleSummary()"
                         [ariaExpanded]="summaryOpen()" aria-controls="rr-summary">
                {{ (summaryOpen() ? 'common.showLess' : 'review.showSummary') | translate }}
              </ds-button>
            }
          }
          <op-wiki-sections [sections]="sections()" [anchors]="anchors()" [after]="findingActions" />
          </div>
        </div>

        <aside class="ds-record__side ds-record__side--flow rr__side">
          <ds-card padding="md">
            <dl class="ds-props">
              <dt>{{ 'review.col.findings' | translate }}</dt>
              <dd><op-review-counts [counts]="v.outline.counts" /></dd>
              <dt>{{ 'review.col.updated' | translate }}</dt>
              <dd class="ds-tabular">{{ v.document.updatedAt | date: 'd MMM y, HH:mm' }}</dd>
              @if (projectsFailed()) {
                <dt>{{ 'review.col.projects' | translate }}</dt>
                <dd role="alert">{{ 'projects.errors.loadFailed' | translate }}
                  <ds-button size="sm" variant="link" (click)="loadProjects()">{{ 'common.retry' | translate }}</ds-button>
                </dd>
              }
              @if (projectNames(); as names) {
                <dt>{{ 'review.col.projects' | translate }}</dt>
                <dd>{{ names }}</dd>
              }
              @if (v.document.section) {
                <dt>{{ 'review.access' | translate }}</dt>
                <dd>
                  <ds-badge variant="accent" [attr.title]="'wiki.docs.sectionClosed' | translate">
                    <ds-icon name="lock" [size]="12" /> {{ ('accessSections.names.' + v.document.section) | translate }}
                  </ds-badge>
                </dd>
              }
            </dl>
            <a class="rr__doclink" [routerLink]="['/wiki/doc', v.document.id]">
              <ds-icon name="description" [size]="16" />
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
          </ds-card>

          <nav class="rr__toc" [attr.aria-label]="'review.contents' | translate">
            <!-- Over the report the contents fold behind a toggle; beside it
                 they always stand open and the toggle is not drawn. -->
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
                  <a [routerLink]="[]" queryParamsHandling="preserve" [fragment]="item.anchor" (click)="goTo(item.anchor)"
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
        </aside>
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
              <ds-button variant="ghost" size="sm"
                         [disabledReason]="taskState() === 'ready' ? null : ((taskState() === 'error' ? 'review.tasksFailed' : 'review.tasksLoading') | translate)"
                         [disabled]="taskState() !== 'ready'" (click)="createTask(f)">
                <ds-icon ds-button-leading name="add_task" [size]="16" />
                {{ 'review.createTask' | translate }}
              </ds-button>
            </div>
          }
        </ng-template>
      } @else if (state() === 'notFound') {
        <ds-card padding="md">
          <p class="rr__state"><ds-icon name="search_off" [size]="20" /> {{ 'review.notFound' | translate }}</p>
        </ds-card>
      } @else if (state() === 'error') {
        <ds-card padding="md">
          <p class="rr__state" role="alert">
            <ds-icon name="error" [size]="20" /> {{ 'review.loadFailed' | translate }}
            <ds-button variant="secondary" size="sm" (click)="fetch(id())">{{ 'common.retry' | translate }}</ds-button>
          </p>
        </ds-card>
      } @else {
        <p class="rr__state" role="status">{{ 'common.loading' | translate }}</p>
      }
    </ds-page>
  `,
  styles: [`
    .rr__task:focus-visible, .rr__doctasks:focus-visible, .rr__doclink:focus-visible {
      outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm);
    }
    /* A readable line; the page itself keeps the full width. */
    .rr__text { display: flex; flex-direction: column; gap: 0.5rem; min-width: 0; max-width: 48rem; }
    /* The contents come before the report they are of. */
    .rr__side { order: -1; }
    .rr__summary { overflow-wrap: anywhere; margin: 0; color: var(--text-secondary); }
    .rr__summary--clamped {
      display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden;
    }
    .rr__more { align-self: flex-start; }
    .rr__doctasks {
      display: inline-flex; align-items: center; gap: 0.25rem; min-height: 32px; padding: 0;
      background: none; border: 0; cursor: pointer; font: inherit; color: var(--accent);
    }
    .rr__doclink {
      display: flex; align-items: center; gap: 0.25rem; width: fit-content; min-height: 32px; margin-top: 0.5rem;
      font-size: 0.875rem; color: var(--accent); text-decoration: none;
    }
    .rr__doclink:hover { text-decoration: underline; }
    .rr__tasks { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }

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

    /* Beside the report the contents stay in view. */
    .ds-page--wide .rr__side { order: 0; align-self: stretch; }
    .ds-page--wide .rr__toc {
      position: sticky; top: calc(var(--page-head, 0px) + 1rem);
      max-height: calc(100vh - var(--page-head, 0px) - 2rem); overflow-y: auto;
    }
    .ds-page--wide .rr__toc-toggle { display: none; }
    .ds-page--wide .rr__toc-heading { display: flex; }
    .ds-page--wide .rr__toc-list { display: block; }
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
  private readonly destroyRef = inject(DestroyRef);
  private reportRequest?: Subscription;
  private taskRequest?: Subscription;
  protected readonly query = toSignal(this.route.queryParams, { initialValue: {} });
  protected readonly taskState = signal<'loading' | 'ready' | 'error'>('loading');

  protected readonly id = toSignal(this.route.paramMap.pipe(map((p) => p.get('id') ?? '')), { initialValue: '' });
  protected readonly fragment = toSignal(this.route.fragment, { initialValue: null });

  protected readonly view = signal<ReviewView | null>(null);
  protected readonly state = signal<'loading' | 'notFound' | 'error'>('loading');
  private readonly tasks = signal<readonly TaskSummary[]>([]);
  /** Folded on a phone so the report comes first; always shown beside it. */
  protected readonly tocOpen = signal(false);
  protected readonly summaryOpen = signal(false);
  protected readonly docTasksOpen = signal(false);
  private readonly summaryText = viewChild<ElementRef<HTMLElement>>('summaryText');
  protected readonly clipped = signal(false);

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

  protected readonly projectsFailed = signal(false);

  protected loadProjects(): void {
    this.projectsFailed.set(false);
    this.projects.load().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      error: () => this.projectsFailed.set(true),
    });
  }

  constructor() {
    if (this.projects.projects().length === 0) this.loadProjects();
    effect(() => {
      const id = this.id();
      untracked(() => this.fetch(id));
    });
    effect((cleanup) => {
      const el = this.summaryText()?.nativeElement;
      if (!el || this.summaryOpen()) return;
      const observer = new ResizeObserver(() => this.clipped.set(el.scrollHeight > el.clientHeight));
      observer.observe(el);
      cleanup(() => observer.disconnect());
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
    this.reportRequest?.unsubscribe();
    this.taskRequest?.unsubscribe();
    this.clipped.set(false);
    this.view.set(null);
    this.tasks.set([]);
    this.tocOpen.set(false);
    this.summaryOpen.set(false);
    this.docTasksOpen.set(false);
    this.state.set('loading');
    this.reportRequest = this.store.get(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (v) => {
        this.view.set(v);
        this.loadTasks();
      },
      error: (e) => this.state.set(e?.status === 404 ? 'notFound' : 'error'),
    });
  }

  protected loadTasks(): void {
    this.taskRequest?.unsubscribe();
    this.taskState.set('loading');
    this.taskRequest = this.store.tasksOf(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (tasks) => {
        this.tasks.update((list) => mergeTasks(tasks, list));
        this.taskState.set('ready');
      },
      error: () => this.taskState.set('error'),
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
    const box = document.getElementById(anchor);
    const el = (box?.firstElementChild ?? box) as HTMLElement | null;
    if (!el) return;
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    // Clear of the pinned header.
    el.style.scrollMarginTop = 'calc(var(--page-head, 0px) + 1rem)';
    el.tabIndex = -1;
    el.focus({ preventScroll: true });
    el.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' });
  }

  protected createTask(f: ReviewOutlineItem): void {
    const d = this.view()?.document;
    if (!d || this.taskState() !== 'ready') return;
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
