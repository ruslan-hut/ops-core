import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { bindQueryParams } from '../../core/list-query';
import { DOC_CATEGORIES, DocCategory, DocumentMeta, DocumentsStore, docIcon, isEmojiIcon } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import { filterMaterials } from '../../shared/materials';
import { markClass } from '../../../ui/colors';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { PROJECTS_VIEW_PATH, ProjectsView, projectsViewOptions } from './projects-view';

/**
 * /projects/materials — every project material the caller reads: briefs,
 * specs, plans, mock-ups. One list across projects, narrowed by project,
 * category and a search; a row opens the document. The second view of the
 * Projects section, switched from its header.
 */
@Component({
  selector: 'op-materials',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, IconComponent, BadgeComponent, EyebrowComponent, SearchBoxComponent, SelectComponent,
    SegComponent, FilterSheetComponent, FilterToggleComponent,
  ],
  template: `
    <div class="mt">
      <header class="mt__head">
        <div class="mt__heading">
          <ds-eyebrow class="ds-hide-phone" domain="work" scope="org" />
          <h1 class="ds-h1 mt__title">{{ 'projects.title' | translate }}</h1>
        </div>
        <ds-seg [manual]="true" class="mt__views" [inline]="true" iconOnly="mobile"
                [options]="viewOptions()" [value]="'materials'"
                [ariaLabel]="'projects.views.label' | translate"
                [style.--seg-accent]="'var(--accent-soft-fg)'"
                [style.--seg-accent-soft]="'var(--domain-work-soft)'"
                (change)="switchView($any($event))" />
        @if (canCreate()) {
          <ds-button class="mt__create" variant="primary" size="sm" routerLink="/projects/materials/new">
            <ds-icon ds-button-leading name="add" [size]="18" />
            <span class="ds-label-wide">{{ 'materials.create' | translate }}</span>
          </ds-button>
        }
      </header>

      <div class="mt__toolbar">
        <ds-search-box class="mt__search" [(value)]="query"
                       [placeholder]="'materials.searchPlaceholder' | translate" />
        <ds-filter-toggle class="mt__filter-toggle" [sheet]="filters" />
      </div>

      <ds-filter-sheet #filters="dsFilterSheet"
                       [heading]="'ds.filterSheet.heading' | translate"
                       [count]="filterCount()"
                       (reset)="resetFilters()">
        <div class="mt__sheet">
          <ds-select [label]="'materials.filterProject' | translate"
                     [options]="projectOptions()"
                     [ngModel]="project()" (ngModelChange)="project.set($event)" />
          <ds-select [label]="'materials.filterCategory' | translate"
                     [options]="categoryOptions()"
                     [ngModel]="category()" (ngModelChange)="category.set($event)" />
        </div>
      </ds-filter-sheet>

      @if (docs.loading() && !docs.list().length) {
        <p class="mt__muted">{{ 'common.loading' | translate }}</p>
      } @else if (!rows().length) {
        <ds-card padding="lg">
          <div class="mt__empty">
            <ds-icon [name]="filtered() ? 'search_off' : 'description'" [size]="32" />
            <span>{{ (filtered() ? 'materials.noMatch' : 'materials.empty') | translate }}</span>
          </div>
        </ds-card>
      } @else {
        <ds-card padding="none" class="mt__desktop">
          <table class="mt__table">
            <thead>
              <tr>
                <th>{{ 'materials.colTitle' | translate }}</th>
                <th>{{ 'materials.colProjects' | translate }}</th>
                <th>{{ 'materials.colCategory' | translate }}</th>
                <th class="mt__th-date">{{ 'materials.colUpdated' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (d of rows(); track d.id) {
                <tr>
                  <td>
                    <a class="mt__doc" [routerLink]="['/wiki/doc', d.id]">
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
                        <a class="mt__project" [class]="projectMark(p)" [routerLink]="['/projects', p]">{{ projectName(p) }}</a>
                      }
                    </div>
                  </td>
                  <td>
                    @if (d.category) {
                      <ds-badge variant="neutral">{{ ('wiki.docs.categories.' + d.category) | translate }}</ds-badge>
                    }
                  </td>
                  <td class="mt__date ds-tabular">{{ d.updatedAt | date: 'd MMM y' }}</td>
                </tr>
              }
            </tbody>
          </table>
        </ds-card>

        <div class="mt__mobile">
          @for (d of rows(); track d.id) {
            <ds-card padding="md" stack="sm">
              <a class="mt__doc" [routerLink]="['/wiki/doc', d.id]">
                <ds-icon [name]="icon(d)" [size]="18" />
                <span>{{ d.title }}</span>
              </a>
              <div class="mt__projects">
                @for (p of d.projectIds ?? []; track p) {
                  <a class="mt__project" [class]="projectMark(p)" [routerLink]="['/projects', p]">{{ projectName(p) }}</a>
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
    </div>
  `,
  styles: [`
    .mt { padding: 1.25rem; display: flex; flex-direction: column; gap: 0.875rem; max-width: 1200px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .mt { padding: 2rem; gap: 1rem; } }

    .mt__head { display: flex; align-items: center; gap: 0.75rem; }
    .mt__heading { min-width: 0; }
    .mt__title { margin: 0.125rem 0 0; }
    .mt__views { min-width: 0; }
    .mt__create { margin-left: auto; }
    @media (min-width: 768px) {
      .mt__head { align-items: flex-end; column-gap: 1.5rem; }
    }

    .mt__toolbar { display: flex; align-items: center; gap: 0.5rem; }
    .mt__search { flex: 1 1 auto; min-width: 0; }
    @media (min-width: 768px) { .mt__search { flex: 0 1 22rem; } }
    .mt__filter-toggle { margin-left: auto; }
    .mt__sheet { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 768px) { .mt__sheet { grid-template-columns: repeat(2, minmax(0, 18rem)); } }

    .mt__muted { margin: 0; color: var(--text-muted); }
    .mt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      color: var(--text-muted); text-align: center;
    }

    .mt__desktop { display: none; }
    .mt__mobile { display: flex; flex-direction: column; gap: 0.625rem; }
    @media (min-width: 768px) {
      .mt__desktop { display: block; overflow-x: auto; }
      .mt__mobile { display: none; }
    }

    .mt__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .mt__table th {
      text-align: left;
      padding: 0.625rem 0.875rem;
      font-family: var(--font-compact-narrow);
      font-size: 0.75rem;
      font-weight: 600;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      color: var(--text-muted);
      border-bottom: 1px solid var(--border-subtle);
      white-space: nowrap;
    }
    .mt__table td {
      padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: top;
    }
    .mt__table tr:last-child td { border-bottom: none; }
    .mt__th-date { width: 8rem; }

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
      white-space: nowrap;
    }
    .mt__project:hover { color: var(--accent); }
    .mt__date { color: var(--text-muted); font-size: 0.8125rem; white-space: nowrap; }
    .mt__mobile-meta { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; }
  `]
})
export class MaterialsComponent {
  protected readonly docs = inject(DocumentsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly perms = inject(PermissionService);
  private readonly i18n = inject(TranslationService);
  private readonly router = inject(Router);

  protected readonly query = signal('');
  protected readonly project = signal('');
  protected readonly category = signal<DocCategory>('');

  constructor() {
    this.docs.load(true).subscribe({ error: () => undefined });
    this.projects.load().subscribe({ error: () => undefined });
    bindQueryParams([
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
      { key: 'project', get: () => this.project(), set: (v) => this.project.set(v) },
      { key: 'category', get: () => this.category(), set: (v) => this.category.set(v as DocCategory) },
    ]);
  }

  protected readonly rows = computed(() => filterMaterials(this.docs.list(), {
    project: this.project(), category: this.category(), q: this.query(),
  }));
  protected readonly filterCount = computed(() => (this.project() ? 1 : 0) + (this.category() ? 1 : 0));
  protected readonly filtered = computed(() => this.filterCount() > 0 || !!this.query().trim());

  /** Writing a material takes a project to write it into. */
  protected readonly canCreate = computed(() =>
    this.perms.isSystemAdmin() || this.projects.projects().some((p) => this.perms.canEditProject(p)));

  protected readonly viewOptions = computed<DsSegOption<ProjectsView>[]>(() => {
    this.i18n.lang();
    return projectsViewOptions((k) => this.i18n.t(k));
  });

  /** Projects that have materials, plus the one picked. */
  protected readonly projectOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const used = new Set<string>();
    for (const d of this.docs.list()) for (const p of d.projectIds ?? []) used.add(p);
    if (this.project()) used.add(this.project());
    const opts = [...used]
      .map((id) => ({ value: id, label: this.projectName(id) }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
    return [{ value: '', label: this.i18n.t('materials.allProjects') }, ...opts];
  });

  protected readonly categoryOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '', label: this.i18n.t('materials.allCategories') },
      ...DOC_CATEGORIES.map((c) => ({ value: c, label: this.i18n.t(`wiki.docs.categories.${c}`) })),
    ];
  });

  protected switchView(v: ProjectsView): void {
    void this.router.navigate([PROJECTS_VIEW_PATH[v]]);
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
