import { ChangeDetectionStrategy, Component, ElementRef, Injector, afterNextRender, computed, inject, signal, viewChild } from '@angular/core';
import { NgTemplateOutlet, formatDate } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { BreakpointObserver } from '@angular/cdk/layout';
import { takeUntilDestroyed, toObservable, toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { catchError, debounce, distinctUntilChanged, map, of, switchMap, timer } from 'rxjs';

import { WikiStore } from '../../state/wiki.store';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { WikiRubric, moveOrder, rubricErrorKey } from '../../shared/wiki-rubrics';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { DocAccessComponent } from './doc-access.component';
import { docAccessOptions } from '../../shared/access';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DocSearchHit, DocumentsStore } from '../../state/documents.store';
import { OrgStore } from '../../state/org.store';
import { PermissionService } from '../../core/permissions.service';
import { ownFailure } from '../../core/api-error.interceptor';
import { bindQueryParams } from '../../core/list-query';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { scrollIntoView } from '../../../ui/scroll';
import { DocAccessBadgeComponent } from './doc-access-badge.component';
import {
  CatalogEntry, CatalogFilter, CatalogRow, HANDBOOK, Lenses, SHELF_ALL, SHELF_DEPT, SHELF_PROJECTS, Shelf,
  buildEntries, contentQuery, filterEntries, foldRows, groupByShelf, hitsServe, mergeContentHits, rankRows, shelvesOf,
} from '../../shared/doc-catalog';

/** What the section settings dialog edits. */
interface RubricSettings {
  id: string;
  title: string;
  access: string;
  ownerUnitId: string;
  readers: string[];
}

/** The longest section name the server takes (documents.MaxRubricLen). */
const MAX_RUBRIC_LEN = 120;

/** Below this the rubric tree gives way to a rubric index you step into. */
const NARROW_QUERY = '(max-width: 1023.98px)';

/** How long typing pauses before the documents' content is searched. */
const CONTENT_DEBOUNCE_MS = 250;

/**
 * The wiki as a card index (/wiki): every company document and handbook
 * article on a rubric shelf, found by search more than by browsing. Wide: the
 * rubric tree beside the list. Narrow: the rubrics are the first screen and a
 * rubric opens its list. A search keeps to the open shelf, says so, and widens
 * to every shelf with one press.
 *
 * What a shelf is and how variants fold is decided in catalog.ts; this
 * component renders it. Filters live in the query string (`q`, `shelf`,
 * `type`, `src`, `content`).
 *
 * From three characters a search also asks the server what the documents
 * say (GET /documents/search): those documents follow the ones whose cards
 * match, each with the passage that matched.
 *
 * Wiki sections (WikiRubric) are the shelves' tree: a section with its
 * subsections under it. Whoever may write one — an admin, or the holder of
 * the wiki_editor grant on their own — gets its actions in the caption of
 * the open section; the server judges every one of them.
 */
@Component({
  selector: 'op-wiki',
  imports: [
    NgTemplateOutlet, FormsModule, RouterLink, TranslateModule,
    CardComponent, IconComponent, ButtonComponent, PageComponent, SearchBoxComponent, ToolbarComponent,
    DocAccessBadgeComponent,
    ModalComponent, InputComponent, DocAccessComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'wiki.title' | translate">
      <ng-container ngProjectAs="[ds-page-actions]">
        @if (canAddSection()) {
          <ds-button variant="secondary" size="toolbar" (click)="addSection()"
                     [ariaLabel]="'wiki.rubrics.addSection' | translate">
            <ds-icon ds-button-leading name="create_new_folder" [size]="18" />
            <span class="ds-label-wide">{{ 'wiki.rubrics.addSection' | translate }}</span>
          </ds-button>
        }
        @if (canImport()) {
          <ds-button variant="secondary" size="toolbar" routerLink="/wiki/import"
                     [ariaLabel]="'wiki.docs.importButton' | translate">
            <ds-icon ds-button-leading name="download" [size]="18" />
            <span class="ds-label-wide">{{ 'wiki.docs.importButton' | translate }}</span>
          </ds-button>
        }
      </ng-container>

      <ds-toolbar [filters]="filters()" (filterChange)="applyFilter($event)" (reset)="resetFilters()">
        <ds-search-box size="toolbar" [(value)]="query"
                       [placeholder]="'wiki.catalog.searchPlaceholder' | translate" />
      </ds-toolbar>

      @if (loadingCatalog()) {
        <p class="cat__muted" role="status">{{ 'common.loading' | translate }}</p>
      }
      @if (documents.error() || rubricsFailed() || searchFailed() || wiki.error()) {
        <ds-card padding="md">
          @if (wiki.error()) {
            <div class="cat__error" role="alert">
              {{ 'wiki.guide.partial' | translate }}
              <ds-button size="sm" variant="secondary" (click)="wiki.retry()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
          @if (documents.error()) {
            <div class="cat__error" role="alert">
              {{ 'wiki.catalog.documentsFailed' | translate }}
              <ds-button size="sm" variant="secondary" (click)="loadDocuments()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
          @if (rubricsFailed()) {
            <div class="cat__error" role="alert">
              {{ 'wiki.catalog.rubricsFailed' | translate }}
              <ds-button size="sm" variant="secondary" (click)="loadRubrics()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
          @if (searchFailed()) {
            <div class="cat__error" role="alert">
              {{ 'wiki.catalog.searchFailed' | translate }}
              <ds-button size="sm" variant="secondary" (click)="retrySearch()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
        </ds-card>
      }
      @if (query().trim() && !contentQ()) {
        <p class="cat__muted ds-hint">{{ 'wiki.catalog.searchHint' | translate }}</p>
      }
      <span class="cat__announcement" role="status" aria-atomic="true">
        @if (query().trim() && !incomplete()) {
          {{ 'wiki.catalog.found' | translate: { count: rowCount() } }}
        }
      </span>

      <div class="cat__body">
        @if (!narrow()) {
          <nav class="cat__nav" [attr.aria-label]="'wiki.catalog.shelvesNav' | translate">
            <ng-container [ngTemplateOutlet]="shelfList" />
          </nav>
        }

        <section class="cat__main">
          @if (showIndex()) {
            <nav #index class="cat__index" [attr.aria-label]="'wiki.catalog.shelvesNav' | translate">
              <ng-container [ngTemplateOutlet]="shelfList" />
            </nav>
          } @else {
            <div class="cat__caption">
              @if (narrow() && shelf()) {
                <ds-button variant="ghost" size="sm" (click)="backToIndex()">
                  <ds-icon ds-button-leading name="arrow_back" [size]="16" />
                  {{ 'wiki.catalog.back' | translate }}
                </ds-button>
              }
              <h2 #caption class="ds-h2 cat__caption-title" tabindex="-1">
                @if (query().trim() && incomplete()) {
                  {{ 'wiki.catalog.results' | translate }}
                  @if (shelf()) { · {{ currentShelfLabel() }} }
                } @else if (query().trim() && shelf()) {
                  {{ 'wiki.catalog.foundIn' | translate: { count: rowCount(), shelf: currentShelfLabel() } }}
                } @else if (query().trim()) {
                  {{ 'wiki.catalog.found' | translate: { count: rowCount() } }}
                } @else {
                  {{ currentShelfLabel() }}
                  @if (!incomplete()) {
                    <span class="cat__count ds-tabular">{{ rowCount() }}</span>
                  }
                }
              </h2>
              <!-- A search keeps to the open shelf; one press widens it. -->
              @if (query().trim() && shelf()) {
                <ds-button variant="link" size="sm" (click)="openShelf('')">
                  {{ 'wiki.catalog.searchEverywhere' | translate }}
                </ds-button>
              }
              @if (rubricActions(); as a) {
                <div class="cat__rubric-actions">
                  @if (a.addDoc && (rowCount() || filterCount() || incomplete())) {
                    <ds-button variant="primary" size="sm" routerLink="/wiki/new" [queryParams]="{ rubric: a.rubric.id }">
                      <ds-icon ds-button-leading name="note_add" [size]="16" />
                      {{ 'wiki.rubrics.addDocument' | translate }}
                    </ds-button>
                  }
                  @if (a.addSub) {
                    <ds-button variant="secondary" size="sm" (click)="addSection(a.rubric)">
                      <ds-icon ds-button-leading name="create_new_folder" [size]="16" />
                      {{ 'wiki.rubrics.addSubsection' | translate }}
                    </ds-button>
                  }
                  @if (a.edit) {
                    <ds-button variant="ghost" size="sm" [ariaLabel]="'wiki.rubrics.settings' | translate" (click)="openSettings(a.rubric)">
                      <ds-icon ds-button-leading name="settings" [size]="16" />
                      <span class="ds-label-wide">{{ 'wiki.rubrics.settings' | translate }}</span>
                    </ds-button>
                    <ds-button variant="ghost" size="sm" [disabled]="!a.up" [ariaLabel]="'wiki.rubrics.moveUp' | translate"
                               [title]="'wiki.rubrics.moveUp' | translate" (click)="move(a.rubric, -1)">
                      <ds-icon name="arrow_upward" [size]="16" />
                    </ds-button>
                    <ds-button variant="ghost" size="sm" [disabled]="!a.down" [ariaLabel]="'wiki.rubrics.moveDown' | translate"
                               [title]="'wiki.rubrics.moveDown' | translate" (click)="move(a.rubric, 1)">
                      <ds-icon name="arrow_downward" [size]="16" />
                    </ds-button>
                    <ds-button variant="ghost" size="sm" [ariaLabel]="'common.delete' | translate" (click)="remove(a.rubric)">
                      <ds-icon ds-button-leading name="delete" [size]="16" />
                      <span class="ds-label-wide">{{ 'common.delete' | translate }}</span>
                    </ds-button>
                  }
                </div>
              }
            </div>

            @if (rowCount() === 0) {
              @if (contentPending()) {
                <p class="cat__muted" role="status">{{ 'wiki.catalog.searchingContent' | translate }}</p>
              } @else if (!incomplete()) {
                <ds-card padding="lg">
                  <div class="cat__empty">
                    @if (filterCount() || query().trim()) {
                      <ds-icon name="search_off" [size]="32" />
                      <span>{{ 'wiki.catalog.empty' | translate }}</span>
                      <ds-button variant="secondary" size="sm" (click)="clearAll()">
                        {{ 'ds.filterSheet.resetAll' | translate }}
                      </ds-button>
                    } @else {
                      <span>{{ 'wiki.catalog.emptyShelf' | translate }}</span>
                      @if (rubricActions()?.addDoc) {
                        <ds-button variant="primary" routerLink="/wiki/new" [queryParams]="{ rubric: rubricActions()?.rubric?.id }">
                          {{ 'wiki.catalog.addDocument' | translate }}
                        </ds-button>
                      }
                    }
                  </div>
                </ds-card>
              }
            } @else if (groups()) {
              @for (g of groupList(); track g.shelf.key) {
                <div class="cat__group">
                  <!-- The open section's own documents need no heading: the caption is it. -->
                  @if (g.shelf.key !== shelf()) {
                    <h3 class="cat__group-title">
                      <button type="button" class="cat__group-link" (click)="openShelf(g.shelf.key)">
                        {{ shelfPath(g.shelf) }}
                      </button>
                      @if (!singleShelf()) {
                        <span class="cat__count ds-tabular">{{ g.rows.length }}</span>
                      }
                    </h3>
                  }
                  <ul class="cat__list" role="list">
                    @for (r of g.rows; track r.key) {
                      <ng-container [ngTemplateOutlet]="rowTpl" [ngTemplateOutletContext]="{ $implicit: r, shelf: false }" />
                    }
                  </ul>
                </div>
              }
            } @else {
              <ul class="cat__list" role="list">
                @for (r of rows(); track r.key) {
                  <ng-container [ngTemplateOutlet]="rowTpl" [ngTemplateOutletContext]="{ $implicit: r, shelf: showRowShelf() }" />
                }
              </ul>
              @if (contentPending()) {
                <p class="cat__muted" role="status">{{ 'wiki.catalog.searchingContent' | translate }}</p>
              }
            }
          }
        </section>
      </div>
    </ds-page>

    <ng-template #shelfList>
      <ul class="cat__shelves" role="list">
        <!-- On a narrow screen this list is the whole-index view itself; a
             search reaches across every shelf from there. -->
        @if (!narrow()) {
          <li>
            <button type="button" class="cat__shelf" [class.cat__shelf--on]="shelf() === ''"
                    [attr.aria-current]="shelf() === '' ? 'true' : null" (click)="openShelf('')">
              <ds-icon name="apps" [size]="18" />
              <span class="cat__shelf-name">{{ 'wiki.catalog.all' | translate }}</span>
              @if (!singleShelf() && !loadingCatalog()) { <span class="cat__count ds-tabular">{{ allCount() }}</span> }
            </button>
          </li>
        }
        @for (s of shelves(); track s.shelf.key) {
          <li>
            <button type="button" class="cat__shelf" [class.cat__shelf--on]="shelf() === s.shelf.key"
                    [class.cat__shelf--sub]="s.depth > 0"
                    [attr.aria-current]="shelf() === s.shelf.key ? 'true' : null" (click)="openShelf(s.shelf.key)">
              <ds-icon [name]="shelfIcon(s.shelf, s.depth)" [size]="18" />
              <span class="cat__shelf-name">{{ shelfLabel(s.shelf) }}</span>
              @if (!singleShelf() && !loadingCatalog()) { <span class="cat__count ds-tabular">{{ s.count }}</span> }
              @if (narrow()) { <ds-icon class="cat__shelf-go" name="chevron_right" [size]="18" /> }
            </button>
          </li>
        }
      </ul>
      @if (deptCount() || projectsCount()) {
        <p class="cat__shelves-head ds-caption">{{ 'wiki.catalog.mySpace' | translate }}</p>
        <ul class="cat__shelves" role="list">
          @if (deptCount()) {
            <li>
              <button type="button" class="cat__shelf" [class.cat__shelf--on]="shelf() === deptKey"
                      [attr.aria-current]="shelf() === deptKey ? 'true' : null" (click)="openShelf(deptKey)">
                <ds-icon name="groups" [size]="18" />
                <span class="cat__shelf-name">{{ 'wiki.catalog.dept' | translate }}</span>
                <span class="cat__count ds-tabular">{{ deptCount() }}</span>
                @if (narrow()) { <ds-icon class="cat__shelf-go" name="chevron_right" [size]="18" /> }
              </button>
            </li>
          }
          @if (projectsCount()) {
            <li>
              <button type="button" class="cat__shelf" [class.cat__shelf--on]="shelf() === projectsKey"
                      [attr.aria-current]="shelf() === projectsKey ? 'true' : null" (click)="openShelf(projectsKey)">
                <ds-icon name="workspaces" [size]="18" />
                <span class="cat__shelf-name">{{ 'wiki.catalog.projects' | translate }}</span>
                <span class="cat__count ds-tabular">{{ projectsCount() }}</span>
                @if (narrow()) { <ds-icon class="cat__shelf-go" name="chevron_right" [size]="18" /> }
              </button>
            </li>
          }
        </ul>
      }
    </ng-template>

    <ng-template #rowTpl let-r let-withShelf="shelf">
      <li class="cat__row">
        <ds-icon class="cat__row-icon" [name]="r.primary.icon" [size]="18" />
        <div class="cat__row-main">
          <div class="cat__row-line">
            @if (r.primary.external) {
              <a class="cat__row-title" [href]="r.primary.url" target="_blank" rel="noopener"
                 [attr.aria-label]="r.title + ' — ' + ('wiki.catalog.opensNewTab' | translate)">{{ r.title }}</a>
            } @else {
              <a class="cat__row-title" [routerLink]="r.primary.link" [state]="catalogState()">{{ r.title }}</a>
            }
            @for (v of r.variants; track v.id) {
              @if (v.external) {
                <a class="cat__variant" [href]="v.url" target="_blank" rel="noopener" [attr.title]="variantTitle(v)"
                   [attr.aria-label]="variantTitle(v) + ' — ' + ('wiki.catalog.opensNewTab' | translate)">{{ v.variant }}
                  @if (v.doc?.translationStaleSince) { <ds-icon class="cat__stale" name="update" [size]="14" /> }</a>
              } @else {
                <a class="cat__variant" [routerLink]="v.link" [state]="catalogState()" [attr.title]="variantTitle(v)" [attr.aria-label]="variantTitle(v)">{{ v.variant }}
                  @if (v.doc?.translationStaleSince) { <ds-icon class="cat__stale" name="update" [size]="14" /> }</a>
              }
            }
            @if (r.primary.doc) {
              <op-doc-access-badge class="cat__row-badge" [doc]="r.primary.doc" />
            }
          </div>
          <div class="cat__row-meta">
            @if (withShelf) {
              <span>{{ shelfPath(r.primary.shelf) }}</span>
            }
            <!-- A type shelf already names the type. -->
            @if (r.primary.type && !(withShelf && r.primary.shelf.labelKey)) {
              <span>{{ ('wiki.catalog.types.' + r.primary.type) | translate }}</span>
            }
            @if (sourceOptions().length > 1 || r.primary.source !== 'opscore') {
              <span>{{ sourceLabel(r.primary) }}</span>
            }
            @if (r.primary.summary) {
              <span class="cat__row-summary">{{ r.primary.summary }}</span>
            }
          </div>
          @if (r.snippet) {
            <p class="cat__row-snippet">@for (p of r.snippet; track $index) {@if (p.mark) {<mark class="cat__mark">{{ p.text }}</mark>} @else {<span>{{ p.text }}</span>}}</p>
          }
        </div>
        @if (r.primary.external) {
          <ds-icon class="cat__row-ext" name="open_in_new" [size]="16" aria-hidden="true" />
        }
      </li>
    </ng-template>

    <!-- A section's name and the access its new documents start with. -->
    <ds-modal #settingsModal [open]="settings() !== null" [confirmClose]="settingsDirty()" (closed)="settings.set(null)"
              [ariaLabel]="'wiki.rubrics.settingsTitle' | translate">
      @if (settings(); as st) {
        <div class="ds-modal__header">
          <h2 class="ds-h3">{{ 'wiki.rubrics.settingsTitle' | translate }}</h2>
        </div>
        <div class="ds-modal__body cat__settings">
          <ds-input [label]="'wiki.rubrics.name' | translate" [autofocus]="true"
                    [invalid]="!st.title.trim()" [maxlength]="maxRubricLength"
                    [hint]="'wiki.rubrics.nameHint' | translate: { count: maxRubricLength }"
                    [ngModel]="st.title" (ngModelChange)="patchSettings({ title: $event })" />
          @if (newerEdits() && settingsDirty()) {
            <p class="ds-hint" role="status">{{ 'wiki.rubrics.newerEdits' | translate }}</p>
          }
          <div class="cat__settings-access">
            <p class="cat__settings-caption ds-caption">{{ 'wiki.rubrics.defaultAccess' | translate }}</p>
            <op-doc-access [options]="settingsAccessOptions()" [ownerOptions]="ownerOptions()"
                           noteKey="wiki.rubrics.defaultAccessNote"
                           [access]="st.access" (accessChange)="patchSettings({ access: $event })"
                           [ownerUnitId]="st.ownerUnitId" (ownerUnitIdChange)="patchSettings({ ownerUnitId: $event })"
                           [readers]="st.readers" (readersChange)="patchSettings({ readers: $event })" />
          </div>
        </div>
        <div class="ds-modal__footer">
          <ds-button variant="ghost" (click)="settingsModal.requestClose()">{{ 'common.cancel' | translate }}</ds-button>
          <ds-button variant="primary" [loading]="settingsBusy()"
                     [disabled]="!st.title.trim() || (st.access === 'department' && !st.ownerUnitId)"
                     (click)="saveSettings()">{{ 'common.save' | translate }}</ds-button>
        </div>
      }
    </ds-modal>
  `,
  styles: [`
    .cat__announcement { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .cat__error { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; color: var(--status-blocked-fg); margin: 0; }
    .cat__muted { color: var(--text-muted); margin: 0; }

    .cat__body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.5rem; align-items: start; }
    @media (min-width: 1024px) { .cat__body { grid-template-columns: 16rem minmax(0, 1fr); } }

    .cat__nav { display: flex; flex-direction: column; gap: 0.25rem; }
    @media (min-width: 1024px) {
      .cat__nav {
        position: sticky; top: calc(var(--page-head, 0px) + 0.5rem);
        max-height: calc(100dvh - var(--page-head, 0px) - 1rem); overflow-y: auto;
      }
    }
    .cat__shelves { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; }
    .cat__shelves-head { margin: 0.75rem 0 0.25rem; padding-inline: 0.5rem; color: var(--text-muted); }
    .cat__shelf {
      width: 100%; display: flex; align-items: center; gap: 0.5rem;
      padding: 0.4375rem 0.5rem; border: 0; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary);
      font: inherit; font-family: var(--font-compact); font-size: 0.875rem; text-align: left; cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .cat__shelf:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .cat__shelf:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .cat__shelf--on, .cat__shelf--on:hover { background: var(--accent-soft); color: var(--accent-soft-fg); }
    .cat__shelf ds-icon { flex: none; color: var(--text-muted); }
    .cat__shelf--on ds-icon { color: var(--accent-soft-fg); }
    .cat__shelf-name { flex: 1 1 auto; min-width: 0; line-height: 1.3; }
    .cat__shelf--sub { padding-left: 1.75rem; }
    .cat__shelf-go { margin-left: -0.25rem; }

    .cat__index .cat__shelves { background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card); padding: 0.25rem; }
    .cat__index .cat__shelf { min-height: 44px; font-size: 0.9375rem; color: var(--text-primary); }

    .cat__count { color: var(--text-muted); font-size: 0.8125rem; font-family: var(--font-compact); font-weight: 500; }

    .cat__main { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
    .cat__caption { display: flex; flex-direction: column; align-items: flex-start; gap: 0.25rem; }
    .cat__caption-title { margin: 0; display: inline-flex; align-items: baseline; gap: 0.5rem; }
    .cat__caption-title:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
    .cat__settings { display: flex; flex-direction: column; gap: 1rem; }
    .cat__settings-access { display: flex; flex-direction: column; gap: 0.375rem; }
    .cat__settings-caption { margin: 0; color: var(--text-secondary); }
    .cat__rubric-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; margin-top: 0.25rem; }

    .cat__group { display: flex; flex-direction: column; gap: 0.5rem; }
    .cat__group-title { margin: 0; display: flex; align-items: baseline; gap: 0.5rem; font-size: 0.9375rem; }
    .cat__group-link {
      display: inline-flex; align-items: center; min-height: 32px;
      border: 0; padding: 0; background: none; cursor: pointer;
      font: inherit; font-weight: 600; color: var(--text-primary); text-align: left;
    }
    .cat__group-link:hover { color: var(--accent); }
    .cat__group-link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }

    .cat__list {
      list-style: none; margin: 0; padding: 0;
      background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card);
      overflow: hidden;
    }
    .cat__row {
      position: relative;
      display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: start; gap: 0.75rem;
      padding: 0.625rem 0.875rem;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    /* E4 exception: dense rows on one surface would run together, and spacing them out halves what a screen lists. */
    .cat__row + .cat__row { border-top: 1px solid var(--border-subtle); }
    .cat__row:hover { background: var(--surface-sunken); }
    .cat__row-icon { color: var(--text-muted); margin-top: 0.125rem; }
    .cat__row-main { min-width: 0; display: flex; flex-direction: column; gap: 0.125rem; }
    .cat__row-line { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; }
    .cat__row-title {
      color: var(--text-primary); text-decoration: none; font-weight: 500; font-size: 0.9375rem; line-height: 1.35;
    }
    .cat__row-title::after { content: ''; position: absolute; inset: 0; }
    .cat__row-title:focus-visible { outline: none; }
    .cat__row:has(.cat__row-title:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; }
    .cat__variant, .cat__row-badge { position: relative; z-index: 1; }
    .cat__variant {
      display: inline-flex; align-items: center; gap: 0.1875rem; height: 1.375rem; padding: 0 0.4375rem;
      border-radius: var(--radius-sm); background: var(--surface-sunken); color: var(--text-secondary);
      font-family: var(--font-compact-narrow); font-size: 0.75rem; font-weight: 600; text-decoration: none;
    }
    @media (pointer: coarse) { .cat__variant { height: 2rem; padding: 0 0.625rem; } }
    .cat__stale { color: var(--status-review-fg); }
    .cat__variant:hover { background: var(--accent-soft); color: var(--accent); }
    .cat__variant:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .cat__row-meta {
      display: flex; flex-wrap: wrap; gap: 0 0.75rem; min-width: 0;
      color: var(--text-muted); font-family: var(--font-compact-narrow); font-size: 0.8125rem;
    }
    .cat__row-summary { flex: 1 1 16rem; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    @media (max-width: 767.98px) { .cat__row-summary { display: none; } }
    .cat__row-ext { color: var(--text-muted); margin-top: 0.1875rem; }
    .cat__row-snippet {
      margin: 0.125rem 0 0; color: var(--text-secondary); font-size: 0.8125rem; line-height: 1.45;
      display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; overflow: hidden; overflow-wrap: anywhere;
    }
    @media (min-width: 768px) { .cat__row-snippet { -webkit-line-clamp: 2; } }
    .cat__mark { background: var(--bg-highlight); color: var(--text-highlight); border-radius: 2px; padding: 0 1px; }

    .cat__empty { display: flex; flex-direction: column; align-items: center; gap: 0.625rem; color: var(--text-muted); text-align: center; }
  `],
})
export class WikiComponent {
  protected readonly wiki = inject(WikiStore);
  protected readonly documents = inject(DocumentsStore);
  private readonly rubrics = inject(WikiRubricsStore);
  private readonly org = inject(OrgStore);
  private readonly perms = inject(PermissionService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toast = inject(ToastService);
  protected readonly catalogState = computed(() => ({
    wikiQuery: {
      q: this.query() || null, shelf: this.shelf() || null, type: this.type() || null,
      src: this.source() || null, content: this.contentOnly() ? '1' : null,
    },
  }));
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly translate = inject(TranslateService);
  /** Bumps once a language's dictionary is in, not when the switch starts —
   *  read wherever a label is resolved here so it re-renders then. */
  private readonly langTick = toSignal(this.translate.onLangChange.pipe(map((e) => e.lang)), {
    initialValue: this.translate.currentLang,
  });
  private readonly injector = inject(Injector);
  private readonly captionRef = viewChild<ElementRef<HTMLElement>>('caption');
  private readonly indexRef = viewChild<ElementRef<HTMLElement>>('index');

  protected readonly handbookKey = HANDBOOK;
  protected readonly deptKey = SHELF_DEPT;
  protected readonly projectsKey = SHELF_PROJECTS;

  protected readonly canImport = computed(() => this.perms.isSystemAdmin());
  protected readonly canAddSection = computed(() => this.perms.canCreateRubric());

  protected readonly narrow = toSignal(
    inject(BreakpointObserver).observe(NARROW_QUERY).pipe(map((s) => s.matches)),
    { initialValue: typeof matchMedia !== 'undefined' && matchMedia(NARROW_QUERY).matches },
  );

  protected readonly query = signal('');
  protected readonly shelf = signal<string>(SHELF_ALL);
  protected readonly type = signal('');
  protected readonly source = signal('');
  protected readonly contentOnly = signal(false);

  private readonly lenses: Lenses = {
    inMyDepartment: (unitId) => this.perms.inDepartment(unitId) || this.perms.managesUnit(unitId),
  };

  private readonly entries = computed(() => buildEntries(this.documents.list(), this.wiki.index(), this.rubrics.list()));
  /** An empty section shows to whoever may fill it. */
  protected readonly shelves = computed(() =>
    shelvesOf(this.entries(), this.rubrics.list(), (r) => this.perms.canEditRubric(r)));

  /** The wiki section the open shelf is, and what the caller may do to it. */
  protected readonly rubricActions = computed(() => {
    const key = this.shelf();
    const rubric = key.startsWith('w:') ? this.rubrics.byId(key.slice(2)) : undefined;
    if (!rubric || this.query().trim()) return null;
    const list = this.rubrics.list();
    const edit = this.perms.canEditRubric(rubric);
    const a = {
      rubric, edit, addDoc: edit,
      addSub: !rubric.parentId && this.perms.canCreateRubric(rubric),
      up: edit && moveOrder(list, rubric.id, -1) !== null,
      down: edit && moveOrder(list, rubric.id, 1) !== null,
    };
    return a.edit || a.addSub ? a : null;
  });
  protected readonly allCount = computed(() => foldRows(this.entries()).length);
  protected readonly deptCount = computed(() => this.lensCount(SHELF_DEPT));
  protected readonly projectsCount = computed(() => this.lensCount(SHELF_PROJECTS));

  protected readonly filterCount = computed(() => (this.type() ? 1 : 0) + (this.source() ? 1 : 0) + (this.contentOnly() ? 1 : 0));

  private readonly filter = computed<CatalogFilter>(() => ({
    shelf: this.shelf(), q: this.query(), type: this.type(), source: this.source(), contentOnly: this.contentOnly(),
  }));
  private readonly visible = computed(() => filterEntries(this.entries(), this.filter(), this.lenses));
  /** The index as filtered by everything but the query — where the
   *  documents found by their content are taken from. */
  private readonly pool = computed(() => filterEntries(this.entries(), { ...this.filter(), q: '' }, this.lenses));

  /** What the content search is asked ('' below three characters), and the
   *  latest answer with the query it answers. */
  protected readonly contentQ = computed(() => contentQuery(this.query()));
  private readonly searchAttempt = signal(0);
  private readonly content = signal<{ q: string; hits: DocSearchHit[]; failed?: boolean }>({ q: '', hits: [] });
  protected readonly contentPending = computed(() => !!this.contentQ() && this.content().q !== this.contentQ());

  protected readonly searchFailed = computed(() => !!this.content().failed && this.content().q === this.contentQ());
  protected readonly rubricsFailed = signal(false);
  protected readonly loadingRubrics = signal(false);
  protected readonly loadingCatalog = computed(() => this.loadingRubrics() || this.documents.loading() || this.wiki.loading());
  protected readonly incomplete = computed(() => this.loadingCatalog() || !!this.documents.error()
    || this.rubricsFailed() || this.contentPending() || this.searchFailed());

  // With only one destination the index would be an extra tap. Keep global search.
  protected readonly singleShelf = computed(() => this.shelves().length === 1
    && !this.deptCount() && !this.projectsCount() && this.shelves()[0].count > 0);

  protected readonly showIndex = computed(() =>
    this.narrow() && !this.singleShelf() && this.shelf() === SHELF_ALL && !this.query().trim() && this.filterCount() === 0);

  /** The whole index, unsearched, reads shelf by shelf; so does a section
   *  with subsections, its own documents first. */
  protected readonly groups = computed(() => {
    if (this.query().trim()) return null;
    const shelf = this.shelf();
    if (shelf === SHELF_ALL) return groupByShelf(this.visible());
    const sub = this.visible().some((e) => e.shelf.parent === shelf);
    return sub ? groupByShelf(this.visible()) : null;
  });

  protected readonly groupList = computed(() => this.groups() ?? []);

  protected readonly rows = computed<CatalogRow[]>(() => {
    const q = this.query().trim();
    if (!q) return foldRows(this.visible());
    const byCard = rankRows(this.visible(), q);
    const c = this.content();
    return hitsServe(c.q, this.contentQ()) ? mergeContentHits(byCard, this.pool(), c.hits) : byCard;
  });

  protected readonly rowCount = computed(() => {
    const gs = this.groups();
    return gs ? gs.reduce((n, g) => n + g.rows.length, 0) : this.rows().length;
  });

  /** A row names its shelf where the list mixes shelves. */
  protected readonly showRowShelf = computed(() => {
    const shelf = this.shelf();
    return shelf === SHELF_ALL ? !!this.query().trim() : shelf === SHELF_DEPT || shelf === SHELF_PROJECTS;
  });

  protected readonly currentShelfLabel = computed(() => {
    this.langTick();
    const key = this.shelf();
    if (key === SHELF_ALL) return this.translate.instant('wiki.catalog.all');
    if (key === SHELF_DEPT) return this.translate.instant('wiki.catalog.dept');
    if (key === SHELF_PROJECTS) return this.translate.instant('wiki.catalog.projects');
    const s = this.shelves().find((x) => x.shelf.key === key)?.shelf;
    return s ? this.shelfLabel(s) : this.translate.instant('wiki.catalog.shelvesNav');
  });

  protected readonly typeOptions = computed<DsSelectOption[]>(() => {
    this.langTick();
    const present = new Set(this.entries().map((e) => e.type).filter(Boolean));
    return [...present]
      .map((t) => ({ value: t, label: this.translate.instant(`wiki.catalog.types.${t}`) }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
  });

  protected readonly sourceOptions = computed<DsSelectOption[]>(() => {
    const present = new Set(this.entries().map((e) => e.source));
    return [...present]
      .map((s) => ({ value: s, label: this.sourceName(s) }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
  });

  protected readonly filters = computed<DsFilter[]>(() => {
    this.langTick();
    const t = (key: string) => this.translate.instant('wiki.catalog.filters.' + key) as string;
    return [
      { key: 'type', kind: 'one', group: 'what', label: t('type'), options: this.typeOptions(), value: this.type() },
      { key: 'src', kind: 'one', group: 'what', label: t('source'), options: this.sourceOptions(), value: this.source() },
      { key: 'content', kind: 'flag', group: 'state', label: t('contentOnly'), value: this.contentOnly() },
    ];
  });

  protected applyFilter(change: DsFilterChange): void {
    if ('type' in change) this.type.set(change['type']);
    if ('src' in change) this.source.set(change['src']);
    if ('content' in change) this.contentOnly.set(change['content'] === '1');
  }

  protected loadDocuments(force = true): void {
    this.documents.load(force, ownFailure()).subscribe({ error: () => undefined });
  }

  protected loadRubrics(force = true): void {
    this.loadingRubrics.set(true);
    this.rubricsFailed.set(false);
    this.rubrics.load(force, ownFailure()).subscribe({
      next: () => this.loadingRubrics.set(false),
      error: () => {
        this.loadingRubrics.set(false);
        this.rubricsFailed.set(true);
      },
    });
  }

  protected retrySearch(): void {
    this.content.set({ q: '', hits: [] });
    this.searchAttempt.update(n => n + 1);
  }

  constructor() {
    this.loadDocuments(false);
    this.loadRubrics(false);
    this.org.ensureLoaded().subscribe({ error: () => undefined });
    bindQueryParams([
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
      { key: 'shelf', get: () => this.shelf(), set: (v) => this.shelf.set(v) },
      { key: 'type', get: () => this.type(), set: (v) => this.type.set(v) },
      { key: 'src', get: () => this.source(), set: (v) => this.source.set(v) },
      { key: 'content', get: () => (this.contentOnly() ? '1' : ''), set: (v) => this.contentOnly.set(v === '1') },
    ]);
    toObservable(computed(() => ({ q: this.contentQ(), attempt: this.searchAttempt() }))).pipe(
      debounce(({ q }) => timer(q ? CONTENT_DEBOUNCE_MS : 0)),
      distinctUntilChanged((a, b) => a.q === b.q && a.attempt === b.attempt),
      switchMap(({ q }) => !q
        ? of({ q, hits: [] as DocSearchHit[] })
        : this.documents.search(q, ownFailure()).pipe(
          map((hits) => ({ q, hits: Array.isArray(hits) ? hits : [] })),
          catchError(() => of({ q, hits: [] as DocSearchHit[], failed: true })),
        )),
      takeUntilDestroyed(),
    ).subscribe((r) => this.content.set(r));
  }

  protected shelfLabel(s: Shelf): string {
    this.langTick();
    return s.labelKey ? this.translate.instant(`wiki.catalog.shelves.${s.labelKey}`) : s.label;
  }

  /** A version's title, with the language's name when it is a language one and
   *  the word that a translation may be out of date. */
  protected variantTitle(v: CatalogEntry): string {
    this.langTick();
    if (!v.versions || !v.doc) return v.title;
    const title = `${v.title} — ${this.translate.instant('docLangs.' + v.doc.lang)}`;
    const since = v.doc.translationStaleSince;
    return since
      ? `${title}. ${this.translate.instant('wiki.versions.stale', { date: formatDate(since, 'dd.MM.yyyy', 'en') })}`
      : title;
  }

  /** A shelf's name outside the tree: a subsection with its section. */
  protected shelfPath(s: Shelf): string {
    return s.path ?? this.shelfLabel(s);
  }

  protected shelfIcon(s: Shelf, depth: number): string {
    if (s.key === HANDBOOK) return 'school';
    return depth > 0 ? 'subdirectory_arrow_right' : 'folder_open';
  }

  /** A new section at the top, or a subsection of `parent`. */
  protected async addSection(parent?: WikiRubric): Promise<void> {
    const title = await this.dialogs.prompt({
      title: this.translate.instant(parent ? 'wiki.rubrics.newSubsection' : 'wiki.rubrics.newSection'),
      message: parent ? this.translate.instant('wiki.rubrics.inSection', { title: parent.title }) : undefined,
      label: this.translate.instant('wiki.rubrics.name'),
      maxlength: MAX_RUBRIC_LEN,
      confirmLabel: this.translate.instant('common.create'),
    });
    if (!title?.trim()) return;
    this.rubrics.create(title.trim(), parent?.id).subscribe({
      next: (r) => {
        this.toast.success(this.translate.instant('wiki.rubrics.created'));
        this.openShelf(`w:${r.id}`);
      },
      error: (e) => this.toast.danger(this.translate.instant(rubricErrorKey(e?.error?.code))),
    });
  }

  /** The section being set up: its name and its documents' default access. */
  protected readonly maxRubricLength = MAX_RUBRIC_LEN;
  protected readonly settings = signal<RubricSettings | null>(null);
  private readonly settingsLoaded = signal('');
  protected readonly newerEdits = signal(false);
  protected readonly settingsBusy = signal(false);
  protected readonly settingsDirty = computed(() => {
    const st = this.settings();
    return !!st && JSON.stringify(st) !== this.settingsLoaded();
  });

  /** A department default needs a unit the owner manages (any for an admin). */
  protected readonly ownerOptions = computed<DsSelectOption[]>(() => {
    const current = this.settings()?.ownerUnitId ?? '';
    return this.org.departments()
      .filter((u) => u.id === current || (u.active && (this.perms.isSystemAdmin() || this.perms.managesUnit(u.id))))
      .map((u) => ({ value: u.id, label: u.path }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
  });

  protected readonly settingsAccessOptions = computed(() =>
    docAccessOptions(false).filter((o) => o.value !== 'department' || this.ownerOptions().length > 0));

  protected openSettings(r: WikiRubric): void {
    const st: RubricSettings = {
      id: r.id, title: r.title, access: r.access ?? '', ownerUnitId: r.ownerUnitId ?? '', readers: r.readers ?? [],
    };
    this.newerEdits.set(false);
    this.settingsLoaded.set(JSON.stringify(st));
    this.settings.set(st);
  }

  protected patchSettings(p: Partial<RubricSettings>): void {
    this.settings.update((st) => (st ? { ...st, ...p } : st));
  }

  protected saveSettings(): void {
    const st = this.settings();
    if (!st || !st.title.trim() || this.settingsBusy()) return;
    this.newerEdits.set(false);
    this.settingsBusy.set(true);
    this.rubrics.patch(st.id, {
      title: st.title.trim(), access: st.access, ownerUnitId: st.ownerUnitId,
      readers: st.access === 'people' ? st.readers : [],
    }).subscribe({
      next: () => {
        this.settingsBusy.set(false);
        // The user can keep editing while PATCH is in flight.
        if (this.settings()?.id !== st.id) return;
        this.settingsLoaded.set(JSON.stringify(st));
        if (this.settingsDirty()) {
          this.newerEdits.set(true);
          return;
        }
        this.settings.set(null);
        this.toast.success(this.translate.instant('wiki.rubrics.saved'));
      },
      error: (e) => {
        this.settingsBusy.set(false);
        this.toast.danger(this.translate.instant(rubricErrorKey(e?.error?.code)));
      },
    });
  }

  protected move(r: WikiRubric, dir: -1 | 1): void {
    const order = moveOrder(this.rubrics.list(), r.id, dir);
    if (order === null) return;
    this.rubrics.patch(r.id, { order }).subscribe({
      error: (e) => this.toast.danger(this.translate.instant(rubricErrorKey(e?.error?.code))),
    });
  }

  /** Only an empty section goes; the server counts what the caller cannot
   *  see too, and says so. */
  protected async remove(r: WikiRubric): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('wiki.rubrics.deleteConfirm', { title: r.title }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.rubrics.remove(r.id).subscribe({
      next: () => {
        this.toast.success(this.translate.instant('wiki.rubrics.deleted'));
        this.openShelf(r.parentId ? `w:${r.parentId}` : SHELF_ALL);
      },
      error: (e) => this.toast.danger(this.translate.instant(rubricErrorKey(e?.error?.code))),
    });
  }

  protected sourceLabel(e: CatalogEntry): string {
    return this.sourceName(e.source);
  }

  private sourceName(s: string): string {
    this.langTick();
    return this.translate.instant(s === 'opscore' ? 'wiki.catalog.sourceOpscore' : `wiki.docs.providers.${s}`);
  }

  private lensCount(shelf: string): number {
    return foldRows(filterEntries(this.entries(), { shelf, q: '', type: '', source: '', contentOnly: false }, this.lenses)).length;
  }

  protected backToIndex(): void {
    this.clearAll();
    this.openShelf('');
  }

  /** Opens a shelf from its top: the list it replaces may have been scrolled
   *  far down (the narrow rubric index, a long shelf group). */
  protected openShelf(key: string): void {
    const stepping = this.narrow() || !!this.query().trim();
    this.shelf.set(key);
    scrollIntoView(this.host.nativeElement, 'start');
    // The index and search-scope buttons disappear when their view changes.
    if (!stepping) return;
    afterNextRender(() => {
      const target = !this.showIndex() ? this.captionRef()?.nativeElement : this.indexRef()?.nativeElement.querySelector('button');
      target?.focus({ preventScroll: true });
    }, { injector: this.injector });
  }

  protected resetFilters(): void {
    this.type.set('');
    this.source.set('');
    this.contentOnly.set(false);
  }

  protected clearAll(): void {
    this.resetFilters();
    this.query.set('');
  }
}
