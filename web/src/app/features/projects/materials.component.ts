import { CreationReads } from '../tasks/task-creation';
import { ProjectReadsComponent } from './project-reads';
import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { map } from 'rxjs';

import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { bindQueryParams } from '../../core/list-query';
import { DOC_CATEGORIES, DocCategory, DocumentMeta, DocumentsStore, docIcon, isEmojiIcon } from '../../state/documents.store';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { filterMaterials, isMaterial } from '../../shared/materials';
import { markClass } from '../../../ui/colors';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { MaterialPanel } from './material-panel';
import { ProjectFilters, projectFilterBindings } from './project-filters';
import { ProjectToolbar } from './project-toolbar';
import { PROJECTS_VIEW_PATH, ProjectsView, projectsViewOptions } from './projects-view';

/**
 * /projects/materials — every project material the caller reads: briefs,
 * specs, plans, mock-ups. One list across projects, narrowed by project,
 * category and a search; a row opens the document in a panel (`?doc=`). The second view of the
 * Projects section, switched from its header.
 */
@Component({
  selector: 'op-materials',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ProjectReadsComponent,
    LiveDatePipe, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, IconComponent, BadgeComponent, PageComponent, ProjectToolbar,
    SegComponent, MaterialPanel,
  ],
  template: `
    <ds-page #frame="dsPage" [heading]="'projects.title' | translate" [pane]="open() || null">
      <ds-seg ngProjectAs="[ds-page-views]" [manual]="true" [inline]="true" iconOnly="mobile"
              [options]="viewOptions()" [value]="'materials'"
              [ariaLabel]="'projects.views.label' | translate"
              (change)="switchView($any($event))" />
      @if (canCreate()) {
        <ds-button ngProjectAs="[ds-page-actions]" variant="primary" size="toolbar" routerLink="/projects/materials/new" [queryParams]="newQuery()"
                   [ariaLabel]="'materials.create' | translate">
          <ds-icon ds-button-leading name="add" [size]="18" />
          <span class="ds-label-wide">{{ 'materials.create' | translate }}</span>
        </ds-button>
      }

      <op-project-toolbar [extra]="extra()" (extraChange)="applyFilter($event)" (extraReset)="resetFilters()" />

      <op-project-reads [reads]="reads" />
      @if (docs.error()) {
        <div role="alert">
          {{ 'materials.loadFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="retryDocuments()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (docs.loading() && !docs.list().length) {
        <p class="mt__muted">{{ 'common.loading' | translate }}</p>
      } @else if (!rows().length && !docs.error()) {
        <ds-card padding="lg">
          <div class="mt__empty">
            <ds-icon [name]="filtered() ? 'search_off' : 'description'" [size]="32" />
            <span>{{ (filtered() ? 'materials.noMatch' : 'materials.empty') | translate }}</span>
          </div>
        </ds-card>
      } @else if (rows().length) {
        <div class="ds-table-wrap ds-table-wrap--fit mt__desktop">
          <table class="ds-table mt__table">
            <thead>
              <tr>
                <th>{{ 'materials.colTitle' | translate }}</th>
                <th>{{ 'materials.colProjects' | translate }}</th>
                <th class="ds-table__p2">{{ 'materials.colCategory' | translate }}</th>
                <th class="ds-table__num">{{ 'materials.colUpdated' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (d of rows(); track d.id) {
                <tr [class.ds-table__row--current]="open() === d.id">
                  <td>
                    <a class="mt__doc" [routerLink]="[]" [queryParams]="{ doc: d.id }" queryParamsHandling="merge"
                       [attr.aria-current]="open() === d.id ? 'true' : null">
                      <ds-icon [name]="icon(d)" [size]="18" />
                      <span>{{ d.title }}</span>
                    </a>
                    @if (d.summary) {
                      <p class="mt__summary">{{ d.summary }}</p>
                    }
                  </td>
                  <td>
                    <div class="mt__projects">
                      @for (p of d.projectIds ?? []; track p) {
                        <a class="mt__project" [class]="projectMark(p)" [routerLink]="['/projects', p]" [queryParams]="cardQuery()" [title]="projectName(p)"><span>{{ projectName(p) }}</span></a>
                      }
                    </div>
                  </td>
                  <td class="ds-table__p2">
                    @if (d.category) {
                      <ds-badge variant="neutral">{{ ('wiki.docs.categories.' + d.category) | translate }}</ds-badge>
                    }
                  </td>
                  <td class="ds-table__num mt__date">{{ d.updatedAt | date: 'd MMM y' }}</td>
                </tr>
              }
            </tbody>
          </table>
        </div>

        <div class="mt__mobile">
          @for (d of rows(); track d.id) {
            <ds-card padding="md" stack="sm">
              <a class="mt__doc" [routerLink]="[]" [queryParams]="{ doc: d.id }" queryParamsHandling="merge"
                       [attr.aria-current]="open() === d.id ? 'true' : null">
                <ds-icon [name]="icon(d)" [size]="18" />
                <span>{{ d.title }}</span>
              </a>
              <div class="mt__projects">
                @for (p of d.projectIds ?? []; track p) {
                  <a class="mt__project" [class]="projectMark(p)" [routerLink]="['/projects', p]" [queryParams]="cardQuery()" [title]="projectName(p)"><span>{{ projectName(p) }}</span></a>
                }
              </div>
              <div class="mt__mobile-meta">
                @if (d.category) {
                  <ds-badge variant="neutral">{{ ('wiki.docs.categories.' + d.category) | translate }}</ds-badge>
                }
                <span class="mt__date ds-tabular">{{ d.updatedAt | date: 'd MMM y' }}</span>
              </div>
            </ds-card>
          }
        </div>
      }
      @if (open(); as id) {
        <op-material-panel ngProjectAs="[ds-page-pane]" [docId]="id" [docked]="frame.docked()" (closed)="close()" />
      }
    </ds-page>
  `,
  styles: [`
    .mt__muted { margin: 0; color: var(--text-muted); }
    .mt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      color: var(--text-muted); text-align: center;
    }

    .mt__desktop { display: none; }
    .mt__mobile { display: flex; flex-direction: column; gap: 0.625rem; }
    @media (min-width: 768px) {
      .mt__desktop { display: block; }
      .mt__mobile { display: none; }
    }

    .mt__table tbody td { vertical-align: top; }

    .mt__doc {
      display: inline-flex;
      align-items: flex-start;
      gap: 0.5rem;
      color: var(--text-primary);
      font-weight: 600;
      text-decoration: none;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .mt__doc > ds-icon { flex-shrink: 0; margin-top: 0.0625rem; color: var(--text-secondary); }
    .mt__doc:hover { color: var(--accent); }
    .mt__summary {
      max-width: 48rem;
      margin: 0.25rem 0 0 1.625rem;
      color: var(--text-secondary);
      font-size: 0.8125rem;
      line-height: 1.45;
      display: -webkit-box;
      -webkit-line-clamp: 2;
      -webkit-box-orient: vertical;
      overflow: hidden;
    }

    .mt__projects { display: flex; flex-wrap: wrap; gap: 0.25rem; }
    .mt__project {
      display: inline-flex;
      align-items: center;
      min-height: 24px;
      padding: 0 0.5rem;
      border-radius: var(--radius-pill);
      background: var(--mark-soft, var(--surface-sunken));
      color: var(--text-primary);
      font-family: var(--font-compact);
      font-size: 0.75rem;
      text-decoration: none;
      max-width: 16rem;
    }
    .mt__project span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .mt__project:hover { color: var(--accent); }
    .mt__date { color: var(--text-muted); font-size: 0.8125rem; white-space: nowrap; }
    .mt__mobile-meta { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; }
  `]
})
export class MaterialsComponent {
  protected readonly reads = new CreationReads();
  protected readonly docs = inject(DocumentsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly org = inject(OrgStore);
  private readonly perms = inject(PermissionService);
  private readonly i18n = inject(TranslationService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  /** The material open in the panel. */
  protected readonly open = toSignal(this.route.queryParamMap.pipe(map((q) => q.get('doc') ?? '')), { initialValue: '' });

  private readonly filters = inject(ProjectFilters);
  protected readonly project = this.filters.materialProject;
  protected readonly category = this.filters.materialCategory;

  protected retryDocuments(): void {
    this.docs.load(true).subscribe({ error: () => undefined });
  }

  constructor() {
    this.retryDocuments();
    this.reads.load('projects', () => this.projects.load());
    this.reads.load('units', () => this.org.ensureLoaded());
    bindQueryParams([
      ...projectFilterBindings(this.filters),
      { key: 'project', initial: '', get: () => this.project(), set: (v) => this.project.set(v) },
      { key: 'category', initial: '', get: () => this.category(), set: (v) => this.category.set(v as DocCategory) },
    ]);
  }

  protected readonly cardQuery = computed(() => ({
    from: 'materials', project: this.project() || null, category: this.category() || null, q: this.filters.query() || null,
  }));
  protected readonly newQuery = computed(() => {
    const p = this.projects.byId(this.project());
    return p && this.perms.canEditProject(p) ? { project: p.id } : {};
  });

  /** The materials of the projects the filters leave, or of the one picked by
   *  name. The search finds a material by its own words or its project's. */
  protected readonly rows = computed(() => {
    const pick = { project: this.project(), category: this.category() };
    const worded = new Set(filterMaterials(this.docs.list(), { ...pick, q: this.filters.query() }).map((d) => d.id));
    const known = new Map(this.filters.all().map((p) => [p.id, p]));
    return filterMaterials(this.docs.list(), { ...pick, q: '' }).filter((d) => {
      const of = (d.projectIds ?? []).map((id) => known.get(id)).filter((p) => !!p);
      // Without the project list there is nothing to judge by.
      const fits = !!pick.project || !known.size || (of.length ? of.some((p) => this.filters.fits(p)) : !this.filters.narrowed());
      return fits && (worded.has(d.id) || (!!this.filters.query().trim() && of.some((p) => this.filters.found(p))));
    });
  });
  protected readonly filtered = computed(() => this.docs.list().some(isMaterial));

  /** Writing a material takes a project to write it into. */
  protected readonly canCreate = computed(() =>
    this.perms.isSystemAdmin() || this.projects.projects().some((p) => this.perms.canEditProject(p)));

  protected readonly viewOptions = computed<DsSegOption<ProjectsView>[]>(() => {
    this.i18n.lang();
    return projectsViewOptions((k) => this.i18n.t(k));
  });

  /** Projects that have materials, plus the one picked. */
  private readonly projectOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const used = new Set<string>();
    for (const d of this.docs.list()) for (const p of d.projectIds ?? []) used.add(p);
    if (this.project()) used.add(this.project());
    return [...used]
      .map((id) => ({ value: id, label: this.projectName(id) }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
  });

  private readonly categoryOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return DOC_CATEGORIES.map((c) => ({ value: c, label: this.i18n.t(`wiki.docs.categories.${c}`) }));
  });

  protected readonly extra = computed<DsFilter[]>(() => {
    this.i18n.lang();
    return [
      { key: 'project', kind: 'one', group: 'what', label: this.i18n.t('materials.filterProject'), options: this.projectOptions(), value: this.project() },
      { key: 'category', kind: 'one', group: 'what', label: this.i18n.t('materials.filterCategory'), options: this.categoryOptions(), value: this.category() },
    ];
  });

  protected applyFilter(change: DsFilterChange): void {
    if ('project' in change) this.project.set(change['project']);
    if ('category' in change) this.category.set(change['category'] as DocCategory);
  }

  protected switchView(v: ProjectsView): void {
    void this.router.navigate([PROJECTS_VIEW_PATH[v]]);
  }

  protected close(): void {
    void this.router.navigate([], { relativeTo: this.route, queryParams: { doc: null }, queryParamsHandling: 'merge', replaceUrl: true });
  }

  protected resetFilters(): void {
    this.project.set('');
    this.category.set('');
  }

  protected projectName(id: string): string {
    return this.projects.byId(id)?.name ?? this.i18n.t('materials.unknownProject');
  }

  protected projectMark(id: string): string {
    return markClass(this.projects.byId(id)?.color);
  }

  /** The UI renders no emoji: a Notion page's emoji icon gives way to the
   *  provider's. */
  protected icon(d: DocumentMeta): string {
    return isEmojiIcon(d.icon) ? docIcon({ ...d, icon: undefined }) : docIcon(d);
  }
}
