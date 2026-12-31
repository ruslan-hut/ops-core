import { matchesQuery } from '../../../ui/search';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { Component, OnInit, computed, inject, signal, viewChild } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NgTemplateOutlet } from '@angular/common';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { FormsModule } from '@angular/forms';
import { forkJoin } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ResponsibilityStore, RespProcess } from '../../state/responsibility.store';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';
import {
  CatalogKind, CatalogNode, CatalogNodePatch, PositionRef, ProcessCatalogStore, nodeParents, ownerUnlinked
} from '../../state/process-catalog.store';
import { LinkRef, MatrixRelinkReq, MatrixRow, RespMatrixStore, dupKey, normTask, parseLinkEntry, rowPositions, rowUnlinked } from '../../state/resp-matrix.store';
import { DocumentMeta, DocumentsStore } from '../../state/documents.store';
import { RespViewState, respViewFromParams, respViewQueryParams } from './responsibility.view';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { ToggleChipComponent } from '../../../ui/primitives/toggle-chip.component';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { TranslationService } from '../../core/i18n/translation.service';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { FieldHelpDirective } from '../../../ui/primitives/field-help.directive';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { ToastService } from '../../../ui/primitives/toast.service';

interface LegacyMatrixRow {
  macro: string;
  process: string;
  cells: Record<string, '' | 'A' | 'C'>;
}

/** Table-tab modal: node CRUD lives here — create picks a kind, rename
 *  keeps it. Hierarchy is the tree tab's job. */
interface TableModalState {
  mode: 'create' | 'rename';
  node?: CatalogNode;
}

/** Tree-tab attach dialog: pick an existing node of the right kind to place
 *  under the parent. No free-text creation in the tree. */
interface AttachState {
  kind: Extract<CatalogKind, 'process' | 'subprocess'>;
  parentId: string;
}

/** Tree-tab detach confirm: remove one parent link from a shared node. */
interface DetachState {
  node: CatalogNode;
  parentId: string;
}

/** One pending fan-out fix offered after a row save: the dropdown pick can
 *  be applied to every other row still carrying the row's previous value in
 *  that field. count/value are display-only (the server recomputes matches
 *  with its stricter normalization). */
interface RelinkOffer extends MatrixRelinkReq {
  count: number;
  value: string;
}

/**
 * The responsibility hub. Once the process catalog holds data (imported via
 * /responsibility/import or created by hand) this screen renders the live
 * catalog + matrix with inline editing for admins and chiefs: every field
 * except task text and links is a dropdown over real data (catalog nodes,
 * 1C positions, users). Unlinked references — imported text that matched
 * nothing — render red and are fixed by picking from the same dropdowns.
 *
 * Everyone else reads the same screen with every edit affordance and the
 * data-quality tooling (unlinked marks, unlinked/duplicate filters) removed —
 * they can't fix anything here. They land on the matrix narrowed to their own
 * rows; see responsibility.view.ts for the query-string state.
 *
 * Until the first import, the legacy seeded map renders read-only, exactly
 * as before the rework.
 */
@Component({
  selector: 'op-responsibility',
  standalone: true,
  imports: [
    RouterLink, FormsModule, TranslateModule, NgTemplateOutlet,
    PageComponent, ToolbarComponent, SearchBoxComponent, ToggleChipComponent,
    CardComponent, SectionComponent, ChipComponent, IconComponent, InputComponent, ButtonComponent, TooltipDirective, ModalComponent, SelectComponent, SegComponent,
    FieldHelpDirective, HelpTipComponent
  ],
  template: `
    <ds-page [class.rsp--readonly]="!canEdit()" [fill]="true" [heading]="'responsibility.title' | translate">
      <ds-seg ngProjectAs="[ds-page-views]" [inline]="true" iconOnly="mobile-rest"
              [options]="viewOptions()"
              [value]="view()"
              [ariaLabel]="'responsibility.title' | translate"
              (change)="setView($event)" />
      @if (canEdit()) {
        <div ngProjectAs="[ds-page-actions]" class="rsp__controls">
          <ds-button variant="secondary" size="toolbar" routerLink="/responsibility/import"
                     [ariaLabel]="'responsibility.actions.import' | translate">
            <ds-icon ds-button-leading name="upload_file" [size]="18" />
            <span class="ds-label-desk">{{ 'responsibility.actions.import' | translate }}</span>
          </ds-button>
          @if (addAction(); as a) {
            <ds-button variant="primary" size="toolbar" (click)="a.run()" [ariaLabel]="a.labelKey | translate">
              <ds-icon ds-button-leading name="add" [size]="18" />
              <span class="ds-label-desk">{{ a.labelKey | translate }}</span>
            </ds-button>
          }
        </div>
      }

      @if (duplicateGroup() && view() === 'matrix') {
        <div class="rsp__notice">
          <span>{{ 'responsibility.ui.group' | translate: { count: visibleRows().length } }}</span>
          <ds-button size="sm" variant="secondary" (click)="duplicateGroup.set(null)">{{ 'responsibility.ui.back' | translate }}</ds-button>
        </div>
      } @else {
        <ds-toolbar class="ds-tb--stack" [filters]="filterList()" (filterChange)="applyFilter($event)" (reset)="clearFilters()">
          @if (catalogMode() && view() === 'processes') {
            <ds-seg ngProjectAs="[ds-toolbar-scope]" ds-toolbar-scope [inline]="true"
                    [options]="procTabOptions()"
                    [value]="procTab()"
                    [ariaLabel]="'responsibility.view.processes' | translate"
                    (change)="setProcTab($event)" />
          }
          @if (catalogMode() && view() === 'matrix') {
            <ds-toggle-chip ngProjectAs="[ds-toolbar-scope]" ds-toolbar-scope
                            [title]="'fieldHelp.responsibility.filter.mine' | translate"
                            [pressed]="mxFilterMine()" (pressedChange)="setMine($event)">{{ 'responsibility.filters.mine' | translate }}</ds-toggle-chip>
          }
          <ds-search-box [value]="query()" (valueChange)="setQuery($event)"
                         [placeholder]="(view() === 'processes' ? 'responsibility.ui.search' : 'responsibility.ui.matrix') | translate" />
          @if (counts(); as c) {
            <span ngProjectAs="[ds-toolbar-nav]" class="rsp__count ds-hide-phone ds-tabular">{{ c }}</span>
          }
        </ds-toolbar>
      }

      <!-- A matrix row's roles, the main one first; an unmatched one is red
           for editors. -->
      <ng-template #unlinked>
        <span class="rsp__flag" role="img" [attr.aria-label]="'responsibility.ui.unlinked' | translate"
              [attr.title]="'responsibility.ui.unlinked' | translate"><ds-icon name="link_off" [size]="15" /></span>
      </ng-template>

      <ng-template #ownerTpl let-node>
        <span class="rsp__owner-line">
          {{ 'respImport.fields.owner' | translate }} · {{ ownerLabel(node.owner) || '—' }}
          @if (isOwnerUnlinked(node)) { <ng-container *ngTemplateOutlet="unlinked" /> }
        </span>
      </ng-template>

      <ng-template #rolesTpl let-row>
        @for (p of rolesOf(row); track $index) {
          <div [class.rsp__text--unlinked]="!!p.raw && !p.unitId">{{ positionLabel(p) }} @if (canEdit() && p.raw && !p.unitId) { <ng-container *ngTemplateOutlet="unlinked" /> }</div>
        } @empty { <span class="rsp__muted">—</span> }
      </ng-template>

      <ng-template #linksTpl let-row>
        @for (l of rowLinks(row); track $index) {
          @if (l.docId) {
            <a class="rsp__link rsp__link--doc" [routerLink]="['/wiki/doc', l.docId]">
              <ds-icon name="menu_book" [size]="12" /><span class="rsp__link-label">{{ l.label }}</span>
            </a>
          } @else if (l.url) {
            <a class="rsp__link" [href]="l.url" target="_blank" rel="noopener">{{ l.label }}</a>
          } @else {
            <span class="rsp__link-plain">{{ l.label }}</span>
          }
        }
      </ng-template>

      <!-- Who does it: whoever holds one of its roles in 1C now. A matched
           role nobody holds is a vacancy; a task without a role has nobody. -->
      <ng-template #holdersTpl let-row>
        @for (a of row.autoEmployees ?? []; track a.email) {
          <div class="rsp__auto" [attr.title]="'responsibility.matrixView.autoAssigned' | translate">
            <ds-icon name="autorenew" [size]="12" />
            <span>{{ a.name || a.email }}</span>
          </div>
        } @empty {
          @if (rowHasLinkedRole(row)) {
            <span class="rsp__vacant">{{ 'responsibility.matrixView.vacant' | translate }}</span>
          } @else {
            <span class="rsp__muted">—</span>
          }
        }
      </ng-template>

      <!-- Matrix empty slot: "loading" / "failed" / "nothing matches" are three
           different answers, and only the last one is really empty. -->
      <ng-template #matrixEmpty>
        @if (matrix.loading()) {
          <p class="rsp__empty">{{ 'common.loading' | translate }}</p>
        } @else if (matrix.error()) {
          <p class="rsp__empty rsp__error" role="alert">
            <ds-icon name="error" [size]="24" />
            <span>{{ errorKey(matrix.error()!) | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="matrix.reload()">
              {{ 'common.retry' | translate }}
            </ds-button>
          </p>
        } @else if (duplicateGroup()) {
          <p class="rsp__empty">{{ 'responsibility.matrixView.noMatches' | translate }}</p>
        } @else if (matrix.rows().length > 0) {
          <!-- Rows exist, the filters hid them — a reader's "Mine" landing
               ends up here when nothing is assigned to them. -->
          <p class="rsp__empty">
            <ds-icon name="filter_alt_off" [size]="24" />
            <span>{{ 'responsibility.matrixView.noMatches' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="clearAllMatrixFilters()">
              {{ 'responsibility.filters.clear' | translate }}
            </ds-button>
          </p>
        } @else {
          <p class="rsp__empty">
            <ds-icon name="search_off" [size]="24" />
            <span>{{ 'responsibility.matrixView.empty' | translate }}</span>
          </p>
        }
      </ng-template>

      @if (catalogMode() && (catalog.error() || (view() === 'matrix' && matrix.error() && matrix.rows().length))) {
        <div class="rsp__notice" role="alert">
          {{ 'responsibility.ui.stale' | translate }}
          <ds-button size="sm" variant="secondary" [disabled]="catalog.loading() || matrix.loading()"
                     (click)="retryFailed()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (catalogPending()) {
        <!-- Until the catalog answers we can't tell live mode from the legacy
             fallback — rendering the frozen map here would flash wrong data. -->
        <p class="rsp__loading">{{ 'common.loading' | translate }}</p>
      } @else if (catalogFailed()) {
        <ds-card padding="md">
          <p class="rsp__error" role="alert">
            <ds-icon name="error" [size]="20" />
            <span>{{ errorKey(catalog.error()!) | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="catalog.reload()">
              {{ 'common.retry' | translate }}
            </ds-button>
          </p>
        </ds-card>
      } @else if (catalogMode()) {
        <!-- ══════════ Live catalog + matrix (editable) ══════════ -->
        @if (view() === 'processes' && procTab() === 'table') {
          <!-- ══════════ Processes: flat table (node CRUD) ══════════ -->
            <div class="ds-table-wrap rsp__desktop">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th>{{ 'responsibility.table.colName' | translate }}</th>
                    <th class="rsp__th-kind">{{ 'responsibility.table.colKind' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.kind' | translate" /></th>
                    <th>{{ 'respImport.fields.owner' | translate }}</th>
                    @if (canEdit()) { <th scope="col" class="rsp__th-actions">{{ 'responsibility.ui.actions' | translate }}</th> }
                  </tr>
                </thead>
                <tbody>
                  @for (n of tableNodes(); track n.id) {
                    <tr>
                      <td>{{ n.name }}</td>
                      <td><ds-chip variant="neutral" size="sm">{{ ('respImport.kind.' + n.kind) | translate }}</ds-chip></td>
                      <td [class.rsp__text--unlinked]="isOwnerUnlinked(n)">{{ ownerLabel(n.owner) || '—' }} @if (isOwnerUnlinked(n)) { <ng-container *ngTemplateOutlet="unlinked" /> }</td>
                      @if (canEdit()) {
                        <td class="rsp__td-actions">
                          <button type="button" class="rsp__icon-btn" (click)="openTableRename(n)"
                                [attr.aria-label]="('responsibility.ui.rename' | translate) + ' ' + n.name"
                                [attr.title]="'responsibility.ui.rename' | translate">
                            <ds-icon name="edit" [size]="16" />
                          </button>
                          <button type="button" class="rsp__icon-btn" (click)="askDelete(n)"
                                  [attr.aria-label]="'responsibility.actions.delete' | translate"
                                  [attr.title]="'responsibility.actions.delete' | translate">
                            <ds-icon name="delete" [size]="16" />
                          </button>
                        </td>
                      }
                    </tr>
                  } @empty {
                    <tr><td [attr.colspan]="canEdit() ? 4 : 3">
                      <p class="rsp__empty">
                        <ds-icon name="search_off" [size]="24" />
                        <span>{{ 'responsibility.empty.noMatches' | translate }}</span>
                      </p>
                    </td></tr>
                  }
                </tbody>
              </table>
            </div>
            <div class="rsp__mobile">
              @for (n of tableNodes(); track n.id) {
                <ds-card padding="md">
                  <div class="rsp__card-head">
                    <span class="rsp__cell-task">{{ n.name }}</span>
                    @if (canEdit()) {
                      <span class="rsp__row-actions">
                        <button type="button" class="rsp__icon-btn" (click)="openTableRename(n)"
                                [attr.aria-label]="('responsibility.ui.rename' | translate) + ' ' + n.name"
                                [attr.title]="'responsibility.ui.rename' | translate">
                          <ds-icon name="edit" [size]="16" />
                        </button>
                        <button type="button" class="rsp__icon-btn" (click)="askDelete(n)"
                                [attr.aria-label]="'responsibility.actions.delete' | translate"
                                [attr.title]="'responsibility.actions.delete' | translate">
                          <ds-icon name="delete" [size]="16" />
                        </button>
                      </span>
                    }
                  </div>
                  <ds-chip variant="neutral" size="sm">{{ ('respImport.kind.' + n.kind) | translate }}</ds-chip>
                  <ng-container *ngTemplateOutlet="ownerTpl; context: { $implicit: n }" />
                </ds-card>
              } @empty {
                <ds-card padding="md">
                  <p class="rsp__empty">
                    <ds-icon name="search_off" [size]="24" />
                    <span>{{ 'responsibility.empty.noMatches' | translate }}</span>
                  </p>
                </ds-card>
              }
            </div>
        } @else if (view() === 'processes') {
          <!-- ══════════ Processes: tree (attach/detach + owners) ══════════ -->
            <div class="rsp__list">
              @for (m of visibleCatalogMacros(); track m.id) {
                <ds-card padding="none" class="rsp__macro">
                  <div class="rsp__macro-head">
                    <button type="button" class="rsp__macro-toggle"
                            (click)="toggle(m.id)" [attr.aria-expanded]="isOpen(m.id)">
                      <ds-icon [name]="isOpen(m.id) ? 'expand_more' : 'chevron_right'" [size]="20" />
                      <span class="rsp__macro-title">{{ m.name }}</span>
                    </button>
                    <span class="rsp__owner" [class.rsp__owner--unlinked]="isOwnerUnlinked(m)">
                      <ds-chip variant="neutral" size="sm">{{ ownerLabel(m.owner) || '—' }}</ds-chip>
                      @if (isOwnerUnlinked(m)) { <ng-container *ngTemplateOutlet="unlinked" /> }
                    </span>
                    <span class="rsp__macro-count ds-tabular">{{ catalog.childrenOf(m.id).length }}</span>
                    @if (canEdit()) {
                      <span class="rsp__row-actions">
                        <button type="button" class="rsp__icon-btn" (click)="openAttach('process', m.id)"
                                [attr.aria-label]="'responsibility.editor.attachProcess' | translate"
                                [attr.title]="'responsibility.editor.attachProcess' | translate">
                          <ds-icon name="add_link" [size]="16" />
                        </button>
                        <button type="button" class="rsp__icon-btn" (click)="openEdit(m)"
                                [attr.aria-label]="('responsibility.ui.links' | translate) + ' ' + m.name"
                                [attr.title]="'responsibility.ui.links' | translate">
                          <ds-icon name="edit" [size]="16" />
                        </button>
                      </span>
                    }
                  </div>

                  @if (isOpen(m.id)) {
                    <ul class="rsp__procs">
                      @for (p of filterCatalogProcesses(m.id); track p.id) {
                        <li class="rsp__proc">
                          <div class="rsp__proc-main">
                            <div class="rsp__proc-name">{{ p.name }}</div>
                            @if (catalog.subprocessOptions(p.id).length) {
                              <div class="rsp__subs">
                                @for (s of catalog.subprocessOptions(p.id); track s.id) {
                                  <span class="rsp__sub">
                                    <span class="rsp__sub-name">{{ s.name }}
                                      <ng-container *ngTemplateOutlet="ownerTpl; context: { $implicit: s }" />
                                    </span>
                                    @if (canEdit()) {
                                      <button type="button" class="rsp__icon-btn rsp__icon-btn--xs" (click)="openEdit(s)"
                                [attr.aria-label]="('responsibility.ui.links' | translate) + ' ' + s.name"
                                [attr.title]="'responsibility.ui.links' | translate">
                                        <ds-icon name="edit" [size]="12" />
                                      </button>
                                      <button type="button" class="rsp__icon-btn rsp__icon-btn--xs" (click)="askDetach(s, p.id)"
                                              [attr.aria-label]="'responsibility.editor.detach' | translate"
                                [attr.title]="'responsibility.editor.detach' | translate">
                                        <ds-icon name="link_off" [size]="12" />
                                      </button>
                                    }
                                  </span>
                                }
                              </div>
                            }
                          </div>
                          <div class="rsp__proc-owners">
                            <span class="rsp__owner" [class.rsp__owner--unlinked]="isOwnerUnlinked(p)">
                              <span class="rsp__owner-label">{{ 'respImport.fields.owner' | translate }}</span>
                              <ds-chip variant="neutral" size="sm">{{ ownerLabel(p.owner) || '—' }}</ds-chip>
                              @if (isOwnerUnlinked(p)) { <ng-container *ngTemplateOutlet="unlinked" /> }
                            </span>
                            @if (canEdit()) {
                              <span class="rsp__row-actions">
                                <button type="button" class="rsp__icon-btn" (click)="openAttach('subprocess', p.id)"
                                        [attr.aria-label]="'responsibility.editor.attachSubprocess' | translate"
                                [attr.title]="'responsibility.editor.attachSubprocess' | translate">
                                  <ds-icon name="add_link" [size]="16" />
                                </button>
                                <button type="button" class="rsp__icon-btn" (click)="openEdit(p)"
                                [attr.aria-label]="('responsibility.ui.links' | translate) + ' ' + p.name"
                                [attr.title]="'responsibility.ui.links' | translate">
                                  <ds-icon name="edit" [size]="16" />
                                </button>
                                <button type="button" class="rsp__icon-btn" (click)="askDetach(p, m.id)"
                                        [attr.aria-label]="'responsibility.editor.detach' | translate"
                                [attr.title]="'responsibility.editor.detach' | translate">
                                  <ds-icon name="link_off" [size]="16" />
                                </button>
                              </span>
                            }
                          </div>
                        </li>
                      } @empty {
                        <li class="rsp__empty">
                          <ds-icon name="filter_alt_off" [size]="20" />
                          <span>{{ 'responsibility.empty.noProcessMatches' | translate }}</span>
                        </li>
                      }
                    </ul>
                  }
                </ds-card>
              } @empty {
                @if (!unattachedNodes().length) {
                  <p class="rsp__empty">{{ 'responsibility.empty.noMatches' | translate }}</p>
                }
              }
            </div>

            @if (unattachedNodes().length > 0) {
              <ds-card padding="md" class="rsp__unattached">
                <h2 class="ds-h3">{{ 'responsibility.editor.unattached' | translate }}</h2>
                <div class="rsp__subs">
                  @for (n of unattachedNodes(); track n.id) {
                    <span class="rsp__sub">
                      <span class="rsp__sub-name">{{ n.name }}
                        <ng-container *ngTemplateOutlet="ownerTpl; context: { $implicit: n }" />
                      </span>
                      <ds-chip variant="neutral" size="sm">{{ ('respImport.kind.' + n.kind) | translate }}</ds-chip>
                      @if (canEdit()) {
                        <button type="button" class="rsp__icon-btn rsp__icon-btn--xs" (click)="openEdit(n)"
                                [attr.aria-label]="('responsibility.ui.links' | translate) + ' ' + n.name"
                                [attr.title]="'responsibility.ui.links' | translate">
                          <ds-icon name="edit" [size]="12" />
                        </button>
                      }
                    </span>
                  }
                </div>
              </ds-card>
            }
        } @else {
          <!-- ══════════ Matrix (task rows) ══════════ -->
            <div class="ds-table-wrap ds-table-wrap--fit rsp__desktop">
              <table class="ds-table rsp__matrix-table">
                <thead>
                  <tr>
                    <th class="rsp__th-proc">{{ 'responsibility.matrixView.col.process' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.process' | translate" /></th>
                    <th class="rsp__th-sub ds-table__p2">{{ 'responsibility.matrixView.col.subprocess' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.subprocess' | translate" /></th>
                    <th>{{ 'responsibility.matrixView.col.task' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.task' | translate" /></th>
                    <th class="rsp__th-pos">{{ 'responsibility.matrixView.col.position' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.position' | translate" /></th>
                    <th class="rsp__th-emp ds-table__p2">{{ 'responsibility.matrixView.col.employee' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.employee' | translate" /></th>
                    <th class="rsp__th-links ds-table__p2">{{ 'responsibility.matrixView.col.links' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.links' | translate" /></th>
                    @if (canEdit()) { <th scope="col" class="rsp__th-actions">{{ 'responsibility.ui.actions' | translate }}</th> }
                  </tr>
                </thead>
                <tbody>
                  @for (row of visibleRows(); track row.id) {
                    <tr [class.rsp__tr--unlinked]="isRowUnlinked(row)">
                      <td>
                        <div class="rsp__cell-macro" [class.rsp__text--unlinked]="!!row.processName && !row.processId">
                          {{ row.processName || '—' }} @if (canEdit() && row.processName && !row.processId) { <ng-container *ngTemplateOutlet="unlinked" /> }
                        </div>
                        @if (nodeOwnerLabel(row.processId); as o) {
                          <div class="rsp__cell-owner">{{ o }}</div>
                        }
                      </td>
                      <td class="ds-table__p2">
                        <div class="rsp__cell-macro" [class.rsp__text--unlinked]="!!row.subprocessName && !row.subprocessId">
                          {{ row.subprocessName || '—' }} @if (canEdit() && row.subprocessName && !row.subprocessId) { <ng-container *ngTemplateOutlet="unlinked" /> }
                        </div>
                        @if (nodeOwnerLabel(row.subprocessId); as o) {
                          <div class="rsp__cell-owner">{{ o }}</div>
                        }
                      </td>
                      <td class="rsp__cell-task">
                        {{ row.task }}
                        @if (canEdit() && !duplicateGroup() && matrix.isDuplicate(row)) {
                          <button type="button" class="rsp__dup-btn" (click)="showDuplicatesOf(row)"
                                  [attr.aria-label]="'responsibility.matrixView.showDuplicates' | translate"
                                  [attr.title]="'responsibility.matrixView.showDuplicates' | translate">
                            <ds-icon name="content_copy" [size]="12" class="rsp__dup-icon" />
                          </button>
                        }
                        <div class="ds-table__folded">
                          @if (row.subprocessName) {
                            <div>{{ row.subprocessName }} @if (canEdit() && row.subprocessName && !row.subprocessId) { <ng-container *ngTemplateOutlet="unlinked" /> } @if (nodeOwnerLabel(row.subprocessId); as o) { · {{ o }} }</div>
                          }
                          <ng-container *ngTemplateOutlet="linksTpl; context: { $implicit: row }" />
                        </div>
                      </td>
                      <td>
                        <ng-container *ngTemplateOutlet="rolesTpl; context: { $implicit: row }" />
                        <div class="ds-table__folded"><ng-container *ngTemplateOutlet="holdersTpl; context: { $implicit: row }" /></div>
                      </td>
                      <td class="ds-table__p2">
                        <ng-container *ngTemplateOutlet="holdersTpl; context: { $implicit: row }" />
                      </td>
                      <td class="rsp__td-links ds-table__p2">
                        <ng-container *ngTemplateOutlet="linksTpl; context: { $implicit: row }" />
                        @if (!rowLinks(row).length) { <span class="rsp__muted">—</span> }
                      </td>
                      @if (canEdit()) {
                        <td class="rsp__td-actions">
                          <button type="button" class="rsp__icon-btn" (click)="openRowModal(row)"
                                  [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
                            <ds-icon name="edit" [size]="16" />
                          </button>
                          <button type="button" class="rsp__icon-btn" (click)="askDeleteRow(row)"
                                  [attr.aria-label]="'responsibility.actions.delete' | translate"
                                [attr.title]="'responsibility.actions.delete' | translate">
                            <ds-icon name="delete" [size]="16" />
                          </button>
                        </td>
                      }
                    </tr>
                  } @empty {
                    <tr><td [attr.colspan]="canEdit() ? 7 : 6">
                      <ng-container *ngTemplateOutlet="matrixEmpty" />
                    </td></tr>
                  }
                </tbody>
              </table>
            </div>

            <div class="rsp__mobile">
              @for (row of visibleRows(); track row.id) {
                <ds-card padding="md" [class.rsp__tr--unlinked]="isRowUnlinked(row)">
                  <div class="rsp__card-head">
                    <span class="rsp__cell-task">
                      {{ row.task }}
                      @if (canEdit() && !duplicateGroup() && matrix.isDuplicate(row)) {
                        <button type="button" class="rsp__dup-btn" (click)="showDuplicatesOf(row)"
                                [attr.aria-label]="'responsibility.matrixView.showDuplicates' | translate"
                                [attr.title]="'responsibility.matrixView.showDuplicates' | translate">
                          <ds-icon name="content_copy" [size]="12" class="rsp__dup-icon" />
                        </button>
                      }
                    </span>
                    @if (canEdit()) {
                      <span class="rsp__row-actions">
                        <button type="button" class="rsp__icon-btn" (click)="openRowModal(row)"
                                [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
                          <ds-icon name="edit" [size]="16" />
                        </button>
                        <button type="button" class="rsp__icon-btn" (click)="askDeleteRow(row)"
                                [attr.aria-label]="'responsibility.actions.delete' | translate"
                                [attr.title]="'responsibility.actions.delete' | translate">
                          <ds-icon name="delete" [size]="16" />
                        </button>
                      </span>
                    }
                  </div>
                  <dl class="rsp__dl">
                    <dt>{{ 'responsibility.matrixView.col.process' | translate }}</dt>
                    <dd>
                      <span [class.rsp__text--unlinked]="!!row.processName && !row.processId">{{ row.processName || '—' }} @if (canEdit() && row.processName && !row.processId) { <ng-container *ngTemplateOutlet="unlinked" /> }</span>
                      @if (nodeOwnerLabel(row.processId); as o) {
                        <div class="rsp__cell-owner">{{ o }}</div>
                      }
                    </dd>
                    <dt>{{ 'responsibility.matrixView.col.subprocess' | translate }}</dt>
                    <dd>
                      <span [class.rsp__text--unlinked]="!!row.subprocessName && !row.subprocessId">{{ row.subprocessName || '—' }} @if (canEdit() && row.subprocessName && !row.subprocessId) { <ng-container *ngTemplateOutlet="unlinked" /> }</span>
                      @if (nodeOwnerLabel(row.subprocessId); as o) {
                        <div class="rsp__cell-owner">{{ o }}</div>
                      }
                    </dd>
                    <dt>{{ 'responsibility.matrixView.col.position' | translate }}</dt>
                    <dd><ng-container *ngTemplateOutlet="rolesTpl; context: { $implicit: row }" /></dd>
                    <dt>{{ 'responsibility.matrixView.col.employee' | translate }}</dt>
                    <dd><ng-container *ngTemplateOutlet="holdersTpl; context: { $implicit: row }" /></dd>
                    @if (rowLinks(row).length > 0) {
                      <dt>{{ 'responsibility.matrixView.col.links' | translate }}</dt>
                      <dd>
                        <ng-container *ngTemplateOutlet="linksTpl; context: { $implicit: row }" />
                      </dd>
                    }
                  </dl>
                </ds-card>
              } @empty {
                <ds-card padding="md">
                  <ng-container *ngTemplateOutlet="matrixEmpty" />
                </ds-card>
              }
            </div>
        }
      } @else {
        <!-- ══════════ Legacy seeded map (read-only fallback) ══════════ -->
        @if (canEdit()) {
          <ds-card padding="md">
            <p class="rsp__hint">
              <ds-icon name="info" [size]="18" />
              <span>{{ 'responsibility.importHint' | translate }}</span>
              <a routerLink="/responsibility/import" class="rsp__hint-link">{{ 'responsibility.actions.import' | translate }}</a>
            </p>
          </ds-card>
        }
        @if (store.loading() && !store.data()) {
          <p class="rsp__loading">{{ 'common.loading' | translate }}</p>
        }
        @if (store.error()) {
          <ds-card padding="md">
            <p class="rsp__error">
              <ds-icon name="error" [size]="20" />
              {{ errorKey(store.error()!) | translate }}
            </p>
          </ds-card>
        }

        @if (store.data(); as map) {
          @if (view() === 'processes') {
            <ds-section [heading]="'responsibility.sections.macros' | translate"
                        [eyebrow]="visibleMacros().length + ' / ' + store.macros().length">
              <div class="rsp__list">
                @for (m of visibleMacros(); track m.name) {
                  <ds-card padding="none" class="rsp__macro">
                    <button type="button"
                            class="rsp__macro-toggle rsp__macro-toggle--full"
                            (click)="toggle(m.name)"
                            [attr.aria-expanded]="isOpen(m.name)">
                      <ds-icon [name]="isOpen(m.name) ? 'expand_more' : 'chevron_right'" [size]="20" />
                      <div class="rsp__macro-title">{{ m.name }}</div>
                      <ds-chip variant="neutral" size="sm">{{ m.owner }}</ds-chip>
                      <span class="rsp__macro-count ds-tabular">{{ m.processes.length }}</span>
                    </button>

                    @if (isOpen(m.name)) {
                      <ul class="rsp__procs">
                        @for (p of filterProcesses(m.processes); track p.name) {
                          <li class="rsp__proc">
                            <div class="rsp__proc-main">
                              <div class="rsp__proc-name">{{ p.name }}</div>
                              @if (p.flags?.length) {
                                <div class="rsp__proc-flags">
                                  @for (f of p.flags; track f) {
                                    <ds-chip variant="neutral" size="sm">{{ ('responsibility.flag.' + f) | translate }}</ds-chip>
                                  }
                                </div>
                              }
                            </div>
                            <div class="rsp__proc-owners">
                              <ds-chip variant="neutral" size="sm">{{ p.owner }}</ds-chip>
                              @if (p.secondary) {
                                <span class="rsp__proc-sep">+</span>
                                <ds-chip variant="neutral" size="sm">{{ p.secondary }}</ds-chip>
                              }
                            </div>
                          </li>
                        } @empty {
                          <li class="rsp__empty">
                            <ds-icon name="filter_alt_off" [size]="20" />
                            <span>{{ 'responsibility.empty.noProcessMatches' | translate }}</span>
                          </li>
                        }
                      </ul>
                    }
                  </ds-card>
                } @empty {
                  <ds-card padding="md">
                    <p class="rsp__empty">
                      <ds-icon name="search_off" [size]="24" />
                      <span>{{ 'responsibility.empty.noMatches' | translate }}</span>
                    </p>
                  </ds-card>
                }
              </div>
            </ds-section>
          } @else {
            <ds-section [heading]="'responsibility.sections.matrix' | translate"
                        [eyebrow]="legacyMatrixRows().length + ' × ' + (store.data()?.roles?.length ?? 0)">
              <ds-card padding="none">
                @if (legacyMatrixRows().length === 0) {
                  <p class="rsp__empty">
                    <ds-icon name="search_off" [size]="24" />
                    <span>{{ 'responsibility.empty.noMatches' | translate }}</span>
                  </p>
                } @else {
                  <p class="rsp__legend">
                    <span class="rsp__legend-cell rsp__cell--a">A</span>
                    <span>{{ 'responsibility.legend.accountable' | translate }}</span>
                    <span class="rsp__legend-cell rsp__cell--c">C</span>
                    <span>{{ 'responsibility.legend.consulted' | translate }}</span>
                  </p>
                  <div class="rsp__matrix-wrap">
                    <table class="rsp__matrix">
                      <thead>
                        <tr>
                          <th class="rsp__matrix-th rsp__matrix-th--row">{{ 'responsibility.matrix.process' | translate }}</th>
                          @for (r of map.roles; track r) {
                            <th class="rsp__matrix-th rsp__matrix-th--col">{{ r }}</th>
                          }
                        </tr>
                      </thead>
                      <tbody>
                        @for (row of legacyMatrixRows(); track row.macro + '|' + row.process) {
                          <tr>
                            <td class="rsp__matrix-row">
                              <div class="rsp__matrix-row-macro">{{ row.macro }}</div>
                              <div class="rsp__matrix-row-process">{{ row.process }}</div>
                            </td>
                            @for (r of map.roles; track r) {
                              <td class="rsp__matrix-cell"
                                  [class.rsp__cell--a]="row.cells[r] === 'A'"
                                  [class.rsp__cell--c]="row.cells[r] === 'C'">
                                {{ row.cells[r] }}
                              </td>
                            }
                          </tr>
                        }
                      </tbody>
                    </table>
                  </div>
                }
              </ds-card>
            </ds-section>
          }

          @if (map.greyZones?.length) {
            <ds-section [heading]="'responsibility.sections.greyZones' | translate">
              <ds-card>
                <ul class="rsp__grey">
                  @for (z of map.greyZones; track z.title) {
                    <li>
                      <div class="rsp__grey-title">{{ z.title }}</div>
                      <div class="rsp__grey-desc">{{ z.description }}</div>
                    </li>
                  }
                </ul>
              </ds-card>
            </ds-section>
          }
        }
      }

      <!-- ══════════ Tree node modal: owner + parents (no name — renames
           live in the table tab) ══════════ -->
      <ds-modal #nodeModalDialog [open]="nodeModal() !== null" [confirmClose]="!saving() && nodeModalDirty()" (closed)="!saving() && nodeModal.set(null)"
                [ariaLabel]="'responsibility.ui.links' | translate">
        @if (nodeModal(); as node) {
          <div class="ds-modal__header">
            <h2 class="ds-h3" tabindex="-1" cdkFocusInitial>
              {{ 'responsibility.ui.links' | translate }}
              — {{ ('respImport.kind.' + node.kind) | translate }}
              <span class="rsp__modal-ctx">{{ node.name }}</span>
            </h2>
          </div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body rsp__modal-body">
            <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.owner' | translate">
              <span class="ds-caption">{{ 'responsibility.editor.owner' | translate }}<ds-help-tip /></span>
              @if (isOwnerUnlinked(node)) {
                <span class="rsp__text--unlinked rsp__raw-note">
                  {{ 'responsibility.editor.rawWas' | translate: { value: node.owner.raw } }}
                </span>
              }
              <ds-select [options]="positionOptions()"
                         [clearable]="true"
                         [placeholder]="'responsibility.editor.pickOwner' | translate"
                         [ngModel]="nodeOwnerUnit()" (ngModelChange)="nodeOwnerUnit.set($event)" />
            </div>
            @if (node.kind !== 'macro') {
              <div class="rsp__modal-field"
                   [dsFieldHelp]="(node.kind === 'process' ? 'fieldHelp.responsibility.parentMacros' : 'fieldHelp.responsibility.parentProcesses') | translate">
                <span class="ds-caption">{{ (node.kind === 'process' ? 'responsibility.editor.macros' : 'responsibility.editor.processes') | translate }}<ds-help-tip /></span>
                <div class="rsp__macro-checks">
                  @for (p of nodeParentOptions(node); track p.id) {
                    <label class="rsp__check">
                      <input type="checkbox" [checked]="nodeParentIds().includes(p.id)"
                             (change)="toggleNodeParent(p.id)" />
                      <span>{{ p.name }}</span>
                    </label>
                  }
                </div>
              </div>
            }
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            @if (!nodeModalDirty()) {
              <ds-button variant="secondary" [disabled]="saving()" (click)="nodeModal.set(null); openTableRename(node)">
                {{ 'responsibility.ui.rename' | translate }}
              </ds-button>
            }
            <ds-button variant="ghost" [disabled]="saving()" (click)="nodeModalDialog.requestClose()">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving()" (click)="saveNode()">{{ 'responsibility.editor.save' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Table node modal: create (kind + name) / rename ══════════ -->
      <ds-modal #tableModalDialog [open]="tableModal() !== null" [confirmClose]="!saving() && tableModalDirty()" (closed)="!saving() && tableModal.set(null)"
                [ariaLabel]="('responsibility.table.' + (tableModal()?.mode === 'rename' ? 'renameTitle' : 'createTitle')) | translate">
        @if (tableModal(); as tm) {
          <div class="ds-modal__header">
            <h2 class="ds-h3" tabindex="-1" cdkFocusInitial>{{ ('responsibility.table.' + (tm.mode === 'rename' ? 'renameTitle' : 'createTitle')) | translate }}</h2>
          </div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body rsp__modal-body">
            @if (tm.mode === 'create') {
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.kind' | translate">
                <span class="ds-caption">{{ 'responsibility.table.colKind' | translate }}<ds-help-tip /></span>
                <ds-select [options]="kindOptions()" [ariaLabel]="'responsibility.table.colKind' | translate"
                           [ngModel]="tableKind()" (ngModelChange)="tableKind.set($event)" />
              </div>
            }
            <ds-input [label]="'responsibility.editor.name' | translate"
                      [help]="'fieldHelp.responsibility.nodeName' | translate"
                      [autofocus]="true"
                      [invalid]="nodeSaveTried() && !nodeName().trim()"
                      [ngModel]="nodeName()" (ngModelChange)="nodeName.set($event)" />
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            @if (tm.node && !tableModalDirty()) {
              <ds-button variant="secondary" [disabled]="saving()" (click)="tableModal.set(null); openEdit(tm.node)">
                {{ 'responsibility.ui.links' | translate }}
              </ds-button>
            }
            <ds-button variant="ghost" [disabled]="saving()" (click)="tableModalDialog.requestClose()">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving()" (click)="saveTableNode()">{{ 'responsibility.editor.save' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Attach modal: place an existing node under a parent ══════════ -->
      <ds-modal #attachStateDialog [open]="attachState() !== null" size="sm" [confirmClose]="!saving() && attachDirty()" (closed)="!saving() && attachState.set(null)"
                [ariaLabel]="('responsibility.editor.' + (attachState()?.kind === 'process' ? 'attachProcess' : 'attachSubprocess')) | translate">
        @if (attachState(); as at) {
          <div class="ds-modal__header">
            <h2 class="ds-h3" tabindex="-1" cdkFocusInitial>
              {{ ('responsibility.editor.' + (at.kind === 'process' ? 'attachProcess' : 'attachSubprocess')) | translate }}
              <span class="rsp__modal-ctx">{{ catalog.byId().get(at.parentId)?.name }}</span>
            </h2>
          </div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body rsp__modal-body">
            @if (attachOptions().length > 0) {
              <ds-select [options]="attachOptions()"
                         [placeholder]="'responsibility.editor.pickNode' | translate"
                         [help]="'fieldHelp.responsibility.attachNode' | translate"
                         [ngModel]="attachNodeId()" (ngModelChange)="attachNodeId.set($event)" />
            } @else {
              <p class="rsp__muted">{{ 'responsibility.editor.noneToAttach' | translate }}</p>
            }
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            <ds-button variant="ghost" [disabled]="saving()" (click)="attachStateDialog.requestClose()">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving() || !attachNodeId()"
                       [disabledReason]="!attachNodeId() ? ('disabledReason.pickNodeFirst' | translate) : null" (click)="confirmAttach()">
              {{ 'responsibility.editor.save' | translate }}
            </ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Detach confirm ══════════ -->
      <ds-modal [open]="detachState() !== null" size="sm" (closed)="!saving() && detachState.set(null)"
                [ariaLabel]="'responsibility.editor.detachTitle' | translate">
        @if (detachState(); as dt) {
          <div class="ds-modal__header"><h2 class="ds-h3" tabindex="-1" cdkFocusInitial>{{ 'responsibility.editor.detachTitle' | translate }}</h2></div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body">
            <p>{{ 'responsibility.editor.detachBody' | translate: { name: dt.node.name, parent: catalog.byId().get(dt.parentId)?.name ?? '' } }}</p>
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            <ds-button variant="ghost" [disabled]="saving()" (click)="detachState.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="danger" [disabled]="saving()" (click)="confirmDetach()">{{ 'responsibility.editor.detach' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Node delete confirm ══════════ -->
      <ds-modal [open]="deleteTarget() !== null" size="sm" (closed)="!saving() && deleteTarget.set(null)"
                [ariaLabel]="'responsibility.editor.deleteTitle' | translate">
        @if (deleteTarget(); as node) {
          <div class="ds-modal__header"><h2 class="ds-h3" tabindex="-1" cdkFocusInitial>{{ 'responsibility.editor.deleteTitle' | translate }}</h2></div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body">
            <p>{{ 'responsibility.editor.deleteBody' | translate: { name: node.name } }}</p>
            @if (referencingRows(node.id) > 0) {
              <p class="rsp__warn-text">{{ 'responsibility.editor.deleteBodyRows' | translate: { count: referencingRows(node.id) } }}</p>
            }
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            <ds-button variant="ghost" [disabled]="saving()" (click)="deleteTarget.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="danger" [disabled]="saving()" (click)="confirmDelete()">{{ 'responsibility.actions.delete' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Matrix row modal ══════════ -->
      <ds-modal #rowModalOpenDialog [open]="rowModalOpen()" size="lg" [confirmClose]="!saving() && rowModalDirty()" (closed)="!saving() && rowModalOpen.set(false)"
                [ariaLabel]="(editingRow() ? 'responsibility.matrixView.editTitle' : 'responsibility.matrixView.addTitle') | translate">
        @if (rowModalOpen()) {
          <div class="ds-modal__header">
            <h2 class="ds-h3" tabindex="-1" cdkFocusInitial>{{ (editingRow() ? 'responsibility.matrixView.editTitle' : 'responsibility.matrixView.addTitle') | translate }}</h2>
          </div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body rsp__modal-body">
            @if (editingRow(); as row) {
              <div class="rsp__modal-grid">
                <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.process' | translate">
                  <span class="ds-caption">{{ 'responsibility.matrixView.col.process' | translate }}<ds-help-tip /></span>
                  @if (row.processName && !row.processId) {
                    <span class="rsp__text--unlinked rsp__raw-note">
                      {{ 'responsibility.editor.rawWas' | translate: { value: row.processName } }}
                    </span>
                  }
                  <ds-select [options]="processFilterOptions()"
                             [clearable]="true"
                             [placeholder]="'responsibility.matrixView.pickProcess' | translate"
                             [ngModel]="rowProcessId()" (ngModelChange)="onRowProcessChange($event)" />
                </div>
                <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.subprocess' | translate">
                  <span class="ds-caption">{{ 'respImport.fields.subprocess' | translate }}<ds-help-tip /></span>
                  @if (row.subprocessName && !row.subprocessId) {
                    <span class="rsp__text--unlinked rsp__raw-note">
                      {{ 'responsibility.editor.rawWas' | translate: { value: row.subprocessName } }}
                    </span>
                  }
                  <ds-select [options]="rowSubprocessOptions()"
                             [clearable]="true"
                             [disabled]="!rowProcessId()"
                             [dsTooltip]="!rowProcessId() ? ('disabledReason.pickProcessFirst' | translate) : null"
                             [placeholder]="'responsibility.matrixView.pickSubprocess' | translate"
                             [ngModel]="rowSubprocessId()" (ngModelChange)="rowSubprocessId.set($event)" />
                </div>
              </div>
            } @else {
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.processes' | translate">
                <span class="ds-caption">{{ 'responsibility.matrixView.processes' | translate }}<ds-help-tip /></span>
                @if (createProcessNodes().length > 0) {
                  <div class="rsp__proc-rows">
                    @for (p of createProcessNodes(); track p.id) {
                      <div class="rsp__proc-row">
                        <span>{{ p.name }}</span>
                        <button type="button" class="rsp__icon-btn" (click)="removeCreateProcess(p.id)"
                                [attr.aria-label]="'responsibility.actions.delete' | translate"
                                [attr.title]="'responsibility.actions.delete' | translate">
                          <ds-icon name="close" [size]="16" />
                        </button>
                      </div>
                    }
                  </div>
                }
                <ds-select [options]="createProcessPickOptions()"
                           [autoReset]="true"
                           [placeholder]="'responsibility.matrixView.addProcess' | translate"
                           (valueChange)="addCreateProcess($event)" />
                @if (rowSaveTried() && createProcessIds().length === 0) {
                  <span class="rsp__warn-text">{{ 'responsibility.matrixView.needProcess' | translate }}</span>
                }
              </div>
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.subprocessCreate' | translate">
                <span class="ds-caption">{{ 'respImport.fields.subprocess' | translate }}<ds-help-tip /></span>
                <ds-select #subprocessPicker [options]="createSubprocessOptions()"
                           [ariaLabel]="'respImport.fields.subprocess' | translate"
                           [invalid]="rowSaveTried() && !createSubprocessId() && !!createProcessIds().length"
                           [disabled]="createProcessIds().length === 0"
                           [dsTooltip]="createProcessIds().length === 0 ? ('disabledReason.pickProcessFirst' | translate) : null"
                           [placeholder]="'responsibility.matrixView.pickSubprocess' | translate"
                           [ngModel]="createSubprocessId()" (ngModelChange)="createSubprocessId.set($event)" />
                @if (createProcessIds().length === 0) {
                  <span class="rsp__muted rsp__raw-note">{{ 'responsibility.matrixView.addProcessFirst' | translate }}</span>
                } @else if (createIntersectionEmpty()) {
                  <span class="rsp__warn-text">{{ 'responsibility.matrixView.noCommonSubprocess' | translate }}</span>
                } @else if (rowSaveTried() && !createSubprocessId()) {
                  <span role="alert" class="rsp__warn-text">{{ 'responsibility.ui.needSub' | translate }}</span>
                }
              </div>
            }
            <ds-input [label]="'responsibility.matrixView.col.task' | translate"
                      [help]="'fieldHelp.responsibility.row.task' | translate"
                      [invalid]="rowSaveTried() && !rowTask().trim()"
                      [ngModel]="rowTask()" (ngModelChange)="rowTask.set($event)" />
            @if (!editingRow() && createProcessIds().length > 1) {
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.positionMode' | translate">
                <span class="ds-caption">{{ 'responsibility.matrixView.positionMode' | translate }}<ds-help-tip /></span>
                <div class="rsp__option-row">
                  <label class="rsp__check">
                    <input type="radio" name="posmode" value="shared"
                           [checked]="createPositionMode() === 'shared'" (change)="createPositionMode.set('shared')" />
                    <span>{{ 'responsibility.matrixView.positionShared' | translate }}</span>
                  </label>
                  <label class="rsp__check">
                    <input type="radio" name="posmode" value="perProcess"
                           [checked]="createPositionMode() === 'perProcess'" (change)="createPositionMode.set('perProcess')" />
                    <span>{{ 'responsibility.matrixView.positionPerProcess' | translate }}</span>
                  </label>
                </div>
              </div>
            }
            @if (!editingRow() && createPositionMode() === 'perProcess' && createProcessIds().length > 1) {
              @for (p of createProcessNodes(); track p.id) {
                <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.position' | translate">
                  <span class="ds-caption">{{ 'responsibility.matrixView.col.position' | translate }} — {{ p.name }}<ds-help-tip /></span>
                  <ds-select [options]="positionOptions()"
                             [clearable]="true"
                             [placeholder]="'responsibility.editor.pickOwner' | translate"
                             [ngModel]="createPositions()[p.id] || ''" (ngModelChange)="setCreatePosition(p.id, $event)" />
                </div>
              }
            } @else {
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.position' | translate">
                  <span class="ds-caption">{{ 'responsibility.matrixView.col.position' | translate }}<ds-help-tip /></span>
                  @if (editingRow()?.position?.raw && !editingRow()?.position?.unitId) {
                    <span class="rsp__text--unlinked rsp__raw-note">
                      {{ 'responsibility.editor.rawWas' | translate: { value: editingRow()?.position?.raw } }}
                    </span>
                  }
                  <ds-select [options]="positionOptions()"
                             [clearable]="true"
                             [placeholder]="'responsibility.editor.pickOwner' | translate"
                             [ngModel]="rowPositionUnit()" (ngModelChange)="rowPositionUnit.set($event)" />
              </div>
            }
            @for (p of rowExtraPositions(); track $index; let i = $index) {
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.extraPosition' | translate">
                <span class="ds-caption">{{ 'responsibility.matrixView.extraPosition' | translate: { n: i + 2 } }}<ds-help-tip /></span>
                @if (p.raw && !p.unitId) {
                  <span class="rsp__text--unlinked rsp__raw-note">
                    {{ 'responsibility.editor.rawWas' | translate: { value: p.raw } }}
                  </span>
                }
                <div class="rsp__extra-controls">
                  <ds-select [options]="positionOptions()"
                             [clearable]="true"
                             [placeholder]="'responsibility.editor.pickOwner' | translate"
                             [ngModel]="p.unitId || ''" (ngModelChange)="setExtraPosition(i, $event)" />
                  <button type="button" class="rsp__icon-btn" (click)="removeExtraPosition(i)"
                          [attr.aria-label]="'responsibility.actions.delete' | translate"
                          [attr.title]="'responsibility.actions.delete' | translate">
                    <ds-icon name="close" [size]="16" />
                  </button>
                </div>
              </div>
            }
            <div class="rsp__extra-add">
              <ds-button variant="ghost" (click)="addExtraPosition()">
                <ds-icon ds-button-leading name="add" [size]="16" />
                {{ 'responsibility.matrixView.addPosition' | translate }}
              </ds-button>
            </div>
            @if (autoNames()) {
              <span class="rsp__auto rsp__raw-note">
                <ds-icon name="autorenew" [size]="12" />
                <span>{{ 'responsibility.matrixView.autoHint' | translate: { name: autoNames() } }}</span>
              </span>
            }
            <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.tools' | translate">
              <span class="ds-caption">{{ 'responsibility.matrixView.tools' | translate }}<ds-help-tip /></span>
              <textarea class="rsp__textarea" rows="3"
                        [placeholder]="'responsibility.matrixView.linksHint' | translate"
                        [ngModel]="rowTools()" (ngModelChange)="rowTools.set($event)"></textarea>
              @if (docAttachOptions().length > 0) {
                <ds-select [options]="docAttachOptions()" [autoReset]="true"
                           [placeholder]="'responsibility.matrixView.attachDoc' | translate"
                           (valueChange)="attachDoc('tools', $event)" />
              }
            </div>
            <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.row.regulations' | translate">
              <span class="ds-caption">{{ 'responsibility.matrixView.regulations' | translate }}<ds-help-tip /></span>
              <textarea class="rsp__textarea" rows="3"
                        [placeholder]="'responsibility.matrixView.linksHint' | translate"
                        [ngModel]="rowRegulations()" (ngModelChange)="rowRegulations.set($event)"></textarea>
              @if (docAttachOptions().length > 0) {
                <ds-select [options]="docAttachOptions()" [autoReset]="true"
                           [placeholder]="'responsibility.matrixView.attachDoc' | translate"
                           (valueChange)="attachDoc('regulations', $event)" />
              }
            </div>
            <div class="rsp__modal-field">
              <ds-input [label]="'responsibility.matrixView.flowchart' | translate"
                        [help]="'fieldHelp.responsibility.row.flowchart' | translate"
                        type="url"
                        [ngModel]="rowFlowchart()" (ngModelChange)="rowFlowchart.set($event)" />
              @if (diagramAttachOptions().length > 0) {
                <ds-select [options]="diagramAttachOptions()" [autoReset]="true"
                           [placeholder]="'responsibility.matrixView.attachDiagram' | translate"
                           (valueChange)="attachFlowchart($event)" />
              }
            </div>
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            <ds-button variant="ghost" [disabled]="saving()" (click)="rowModalOpenDialog.requestClose()">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving() || (!editingRow() && createIntersectionEmpty())"
                       [disabledReason]="(!editingRow() && createIntersectionEmpty()) ? ('disabledReason.noCommonSubprocess' | translate) : null"
                       (click)="saveRow()">{{ 'responsibility.editor.save' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Row delete confirm ══════════ -->
      <ds-modal [open]="deleteRowTarget() !== null" size="sm" (closed)="!saving() && deleteRowTarget.set(null)"
                [ariaLabel]="'responsibility.editor.deleteTitle' | translate">
        @if (deleteRowTarget(); as row) {
          <div class="ds-modal__header"><h2 class="ds-h3" tabindex="-1" cdkFocusInitial>{{ 'responsibility.editor.deleteTitle' | translate }}</h2></div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body">
            <p>{{ 'responsibility.editor.deleteRowBody' | translate: { task: row.task } }}</p>
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            <ds-button variant="ghost" [disabled]="saving()" (click)="deleteRowTarget.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="danger" [disabled]="saving()" (click)="confirmDeleteRow()">{{ 'responsibility.actions.delete' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Relink fan-out prompt ══════════ -->
      <ds-modal [open]="relinkPrompt() !== null" size="sm" (closed)="!saving() && relinkPrompt.set(null)"
                [ariaLabel]="'responsibility.editor.relink.title' | translate">
        @if (relinkPrompt(); as offers) {
          <div class="ds-modal__header"><h2 class="ds-h3" tabindex="-1" cdkFocusInitial>{{ 'responsibility.editor.relink.title' | translate }}</h2></div>
          <div [attr.inert]="saving() ? '' : null" class="ds-modal__body">
            @for (o of offers; track o.field) {
              <p>{{ 'responsibility.editor.relink.' + o.field | translate: { count: o.count, value: o.value, next: positionLabel({unitId: o.newId}) || o.newId } }}</p>
            }
          </div>
          <div class="ds-modal__footer" [attr.aria-busy]="saving()">
            <ds-button variant="ghost" [disabled]="saving()" (click)="backToEdit()">{{ 'responsibility.editor.relink.backToEdit' | translate }}</ds-button>
            <ds-button variant="ghost" [disabled]="saving()" (click)="relinkPrompt.set(null)">{{ 'responsibility.editor.relink.onlyThis' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving()" (click)="applyRelink()">{{ 'responsibility.editor.relink.alsoOthers' | translate: { count: offers[0].count } }}</ds-button>
          </div>
        }
      </ds-modal>
    </ds-page>
  `,
  styles: [`
    :host { display: block; min-height: 100%; }
    @media (min-width: 768px) { :host { display: flex; flex-direction: column; } ds-page { flex: 1 1 auto; } }
    .rsp__notice {
      display: flex; align-items: center; flex-wrap: wrap; gap: 0.5rem;
      font-size: 0.875rem; color: var(--text-secondary);
    }
    .rsp__notice[role="alert"] { color: var(--text-primary); background: var(--status-review-bg); padding: 0.625rem; }
    .rsp__flag { display: inline-flex; vertical-align: middle; color: var(--status-blocked-fg); }
    .rsp__owner-line { display: block; color: var(--text-secondary); font-size: 0.8125rem; overflow-wrap: anywhere; }
    .rsp__sub-name { min-width: 0; overflow-wrap: anywhere; font-size: 0.875rem; }
    ds-toolbar { container-type: inline-size; }
    @container (max-width: 31rem) {
      ds-search-box { min-width: 100%; order: 2; }
    }
    .ds-modal__footer { flex-wrap: wrap; }
    @media (max-width: 767.98px) {
      .rsp__mobile, .rsp__list:not(:has(+ .rsp__unattached)) { padding-bottom: 4.5rem; }
      .rsp__unattached { margin-bottom: 4.5rem; }
      .rsp__icon-btn, .rsp__dup-btn { min-width: 40px; min-height: 40px; }
      .rsp__row-actions { flex-shrink: 0; }
      .rsp__sub { flex-wrap: wrap; }
      .rsp__sub-name { flex: 1 1 8rem; }
    }
    .rsp__controls { display: flex; gap: 0.25rem; }
    .rsp__count { color: var(--text-muted); font-size: 0.8125rem; white-space: nowrap; }

    .rsp__loading { color: var(--text-muted); }
    .rsp__error {
      display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap;
      color: var(--status-blocked-fg);
    }
    .rsp__hint {
      display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap;
      color: var(--text-secondary); margin: 0;
    }
    .rsp__hint-link { color: var(--accent); }
    .rsp__option-row { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
    .rsp__unattached .rsp__subs { margin-top: 0.5rem; gap: 0.5rem; }
    /* Each unattached entry (name + kind + edit) reads as one unit — bare
       chips in a row blur into a single undifferentiated strip. */
    .rsp__unattached .rsp__sub {
      gap: 0.375rem;
      padding: 0.25rem 0.5rem;
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
    }
    .rsp__check { display: flex; align-items: center; gap: 0.375rem; cursor: pointer; }
    .rsp__muted { color: var(--text-muted); }

    .rsp__list { display: flex; flex-direction: column; gap: 0.5rem; }

    .rsp__macro { overflow: hidden; }
    .rsp__macro-head {
      display: flex;
      align-items: center;
      flex-wrap: wrap;
      gap: 0.25rem 0.625rem;
      padding: 0.375rem 0.875rem;
    }
    .rsp__macro-head > .rsp__macro-toggle { margin-left: -0.875rem; }
    .rsp__macro-toggle {
      /* Basis keeps the title readable; owner chip + actions wrap below on
         narrow viewports instead of crushing or overflowing the row. */
      flex: 1 1 14rem;
      display: flex;
      align-items: center;
      gap: 0.625rem;
      padding: 0.75rem 0.875rem;
      background: transparent;
      border: none;
      cursor: pointer;
      text-align: left;
      min-width: 0;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .rsp__macro-toggle:hover { background: var(--surface-sunken); }
    .rsp__macro-toggle--full { width: 100%; }
    .rsp__macro-title {
      flex: 1;
      font-family: var(--font-display);
      font-weight: 600;
      font-size: 1rem;
      color: var(--text-primary);
      min-width: 0;
    }
    .rsp__macro-count {
      font-size: 0.75rem;
      color: var(--text-muted);
      min-width: 1.5rem;
      text-align: right;
    }
    .rsp__owner { display: inline-flex; align-items: center; gap: 0.25rem; }
    /* Mobile only: the process-owner chip wraps under the subprocess chips
       and reads as one of them — the label names what the chip is. Wide
       viewports keep it in its own right-hand column, no label needed. */
    .rsp__owner-label {
      color: var(--text-muted);
      font-size: 0.6875rem;
      text-transform: uppercase;
      letter-spacing: 0.04em;
    }
    @media (min-width: 768px) { .rsp__owner-label { display: none; } }
    .rsp__owner--unlinked { color: var(--status-blocked-fg); }
    .rsp__owner--unlinked ds-chip { text-decoration: underline dotted; }
    .rsp__text--unlinked { color: var(--status-blocked-fg); }
    .rsp__vacant { color: var(--status-review-fg); font-style: italic; }
    .rsp--readonly .rsp__text--unlinked { color: inherit; }
    .rsp__row-actions { display: inline-flex; gap: 0.125rem; }
    .rsp__icon-btn {
      display: inline-flex; align-items: center; justify-content: center;
      padding: 0.25rem; border: none; background: transparent;
      color: var(--text-muted); border-radius: var(--radius-sm); cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .rsp__icon-btn:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .rsp__icon-btn--xs { padding: 0.375rem; }

    .rsp__procs {
      list-style: none;
      margin: 0;
      padding: 0;
      background: var(--surface-sunken);
    }
    .rsp__proc {
      display: flex;
      align-items: flex-start;
      flex-wrap: wrap;
      gap: 0.375rem 0.75rem;
      padding: 0.5rem 0.875rem 0.5rem 2.625rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .rsp__proc:last-child { border-bottom: none; }
    .rsp__proc-main { flex: 1 1 12rem; min-width: 0; }
    .rsp__proc-name {
      font-size: 0.8125rem;
      color: var(--text-primary);
    }
    .rsp__proc-flags {
      display: flex;
      gap: 0.25rem;
      margin-top: 0.25rem;
      flex-wrap: wrap;
    }
    .rsp__subs {
      display: flex; flex-wrap: wrap; gap: 0.25rem; margin-top: 0.375rem;
    }
    .rsp__sub { display: inline-flex; max-width: 100%; align-items: center; gap: 0.375rem; }
    .rsp__proc-owners {
      display: flex;
      align-items: center;
      gap: 0.375rem;
      flex-wrap: wrap;
      min-width: 0;
    }
    .rsp__proc-sep {
      font-size: 0.75rem;
      color: var(--text-muted);
    }

    .rsp__empty {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 0.5rem;
      padding: 1.5rem 1rem;
      color: var(--text-muted);
      font-size: 0.8125rem;
    }
    li.rsp__empty { padding-left: 2.625rem; flex-direction: row; justify-content: flex-start; }

    /* ---- Task matrix (live) ---- */
    .rsp__desktop { display: none; }
    .rsp__mobile { min-width: 0; display: flex; flex-direction: column; gap: 0.75rem; }
    /* Fixed layout: widths come from the header row, the task takes the rest,
       and a long name or link wraps instead of pushing the table wider. */
    .rsp__matrix-table { table-layout: fixed; }
    .rsp__matrix-table tbody td { vertical-align: top; overflow-wrap: anywhere; }
    .rsp__matrix-table thead th { overflow: hidden; text-overflow: ellipsis; }
    .rsp__th-kind { width: 11rem; }
    .rsp__th-proc { width: 17%; }
    .rsp__th-sub { width: 15%; }
    .rsp__th-pos { width: 15%; }
    .rsp__th-emp { width: 14%; }
    .rsp__th-links { width: 13%; }
    .rsp__th-actions { width: 5rem; }
    @container (max-width: 759.98px) {
      .rsp__th-proc, .rsp__th-pos { width: 27%; }
    }
    /* Slimmer padding: two icon buttons must fit the fixed-width column. */
    .rsp__th-actions, .rsp__td-actions { padding-left: 0.375rem; padding-right: 0.375rem; }
    .rsp__td-actions { white-space: nowrap; }
    .rsp__tr--unlinked { background: var(--surface-sunken); }
    .rsp__cell-macro:not(.rsp__text--unlinked) { color: var(--text-primary); }
    .rsp__cell-owner { color: var(--text-muted); font-size: 0.75rem; margin-top: 0.125rem; }
    .rsp__cell-task { font-weight: 500; min-width: 0; overflow-wrap: anywhere; }
    .rsp__dup-icon { color: var(--priority-medium-fg); vertical-align: middle; }
    .rsp__dup-btn {
      display: inline-flex; align-items: center; justify-content: center;
      padding: 0.375rem; margin-left: 0.125rem; border: none; background: transparent;
      border-radius: var(--radius-sm); cursor: pointer; vertical-align: middle;
    }
    .rsp__dup-btn:hover { background: var(--surface-sunken); }
    .rsp__td-links { max-width: 16rem; }
    .rsp__link, .rsp__link-plain {
      display: block; max-width: 100%; min-width: 0;
      overflow-wrap: anywhere; white-space: normal; font-size: 0.8125rem;
    }
    .rsp__link { color: var(--accent); text-decoration: none; }
    .rsp__link:hover { text-decoration: underline; }
    .rsp__link--doc {
      display: flex;
      align-items: center;
      gap: 0.25rem;
    }
    .rsp__link--doc ds-icon { flex: none; }
    .rsp__link-label { min-width: 0; overflow-wrap: anywhere; }
    .rsp__link-plain { color: var(--text-secondary); }
    .rsp__auto {
      display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--text-secondary); font-style: italic;
    }
    .rsp__card-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem; margin-bottom: 0.5rem;
    }
    .rsp__dl {
      display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 0.25rem 0.75rem; margin: 0;
    }
    .rsp__dl dt { color: var(--text-secondary); font-size: 0.75rem; }
    .rsp__dl dd { min-width: 0; overflow-wrap: anywhere; margin: 0; font-size: 0.8125rem; }

    /* ---- Modals ---- */
    .rsp__modal-ctx {
      display: block;
      font-size: 0.75rem;
      font-weight: 400;
      color: var(--text-muted);
      margin-top: 0.125rem;
    }
    .rsp__modal-body { display: flex; flex-direction: column; gap: 1rem; }
    .rsp__modal-grid { display: grid; grid-template-columns: 1fr; gap: 1rem; }
    .rsp__modal-field { display: flex; flex-direction: column; gap: 0.375rem; }
    .rsp__macro-checks { display: flex; flex-direction: column; gap: 0.375rem; }
    .rsp__proc-rows { display: flex; flex-direction: column; gap: 0.25rem; }
    .rsp__proc-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 0.5rem;
      padding: 0.25rem 0.25rem 0.25rem 0.625rem;
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
      font-size: 0.8125rem;
    }
    .rsp__raw-note { font-size: 0.75rem; }
    .rsp__extra-controls { display: flex; align-items: center; gap: 0.5rem; }
    .rsp__extra-controls ds-select { flex: 1; min-width: 0; }
    .rsp__extra-add { display: flex; }
    .rsp__warn-text { color: var(--priority-high-fg); font-size: 0.8125rem; }
    .rsp__textarea {
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-primary);
      font: inherit;
      font-size: 0.875rem;
      resize: vertical;
    }
    .rsp__textarea:focus {
      outline: none;
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }

    /* ---- Legacy matrix ---- */
    .rsp__legend {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      padding: 0.625rem 0.875rem;
      margin: 0;
      font-size: 0.75rem;
      color: var(--text-muted);
    }
    .rsp__legend-cell {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 1.25rem;
      padding: 0 0.375rem;
      border-radius: var(--radius-sm);
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.6875rem;
    }
    .rsp__legend-cell + span { margin-right: 0.5rem; }

    .rsp__matrix-wrap { overflow-x: auto; max-width: 100%; }
    .rsp__matrix { width: 100%; border-collapse: collapse; font-size: 0.75rem; }
    .rsp__matrix-th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.6875rem;
      letter-spacing: 0.04em;
      text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.5rem 0.5rem;
      background: var(--surface-sunken);
      border-bottom: 1px solid var(--border-subtle);
      position: sticky;
      top: 0;
      white-space: nowrap;
    }
    /* Sticky label column: 10rem on a phone so it doesn't eat the whole
       360px scroll area; the full 22rem once there's room. */
    .rsp__matrix-th--row { left: 0; z-index: 2; min-width: 10rem; max-width: 10rem; }
    .rsp__matrix-th--col { text-align: center; min-width: 3rem; }
    .rsp__matrix-row {
      padding: 0.5rem 0.625rem;
      border-bottom: 1px solid var(--border-subtle);
      background: var(--surface-raised);
      position: sticky;
      left: 0;
      min-width: 10rem;
      max-width: 10rem;
      overflow-wrap: anywhere;
    }
    @media (min-width: 768px) {
      .rsp__matrix-th--row, .rsp__matrix-row { min-width: 22rem; max-width: 22rem; }
    }
    .rsp__matrix tbody tr:last-child > * { border-bottom: none; }
    .rsp__matrix-row-macro { font-size: 0.625rem; color: var(--text-muted); letter-spacing: 0.02em; }
    .rsp__matrix-row-process { font-size: 0.8125rem; color: var(--text-primary); margin-top: 0.0625rem; }
    .rsp__matrix-cell {
      text-align: center;
      padding: 0.375rem 0.5rem;
      border-bottom: 1px solid var(--border-subtle);
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.75rem;
      color: var(--text-muted);
    }
    .rsp__cell--a { background: var(--accent-soft); color: var(--accent); }
    .rsp__cell--c { background: var(--surface-sunken); color: var(--text-secondary); }

    .rsp__grey { list-style: none; margin: 0; padding: 0; }
    .rsp__grey li { padding: 0.625rem 0; border-bottom: 1px solid var(--border-subtle); }
    .rsp__grey li:last-child { border-bottom: none; }
    .rsp__grey-title {
      font-family: var(--font-display);
      font-weight: 600;
      font-size: 0.875rem;
      color: var(--text-primary);
    }
    .rsp__grey-desc { font-size: 0.8125rem; color: var(--text-secondary); margin-top: 0.125rem; }

    @media (min-width: 768px) {
      /* A canvas: the table takes the window's height and scrolls inside, so
         its head stays in view. */
      .rsp__desktop { display: block; flex: 1 1 0; min-height: 24rem; margin-bottom: 1rem; }
      .rsp__mobile { display: none; }
      /* A row's name and its owner stay together on a wide page. */
      .rsp__macro-toggle { flex: 0 1 44rem; }
      .rsp__proc-main { flex: 0 1 42.25rem; }
      .rsp__modal-grid { grid-template-columns: 1fr 1fr; }
    }
    @media (min-width: 1280px) {
      .rsp__macro-head > .rsp__owner, .rsp__proc-owners > .rsp__owner { width: 18rem; }
    }
  `]
})
export class ResponsibilityComponent implements OnInit {
  readonly store = inject(ResponsibilityStore);
  readonly catalog = inject(ProcessCatalogStore);
  readonly matrix = inject(RespMatrixStore);
  private readonly documents = inject(DocumentsStore);
  private readonly org = inject(OrgStore);
  private readonly session = inject(SessionStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  /** Server error codes with a dictionary entry; anything else falls back to
   *  the generic message instead of rendering a raw i18n key. */
  private static readonly KNOWN_ERRORS = new Set(['load_failed', 'not_found']);
  protected errorKey(code: string): string {
    return 'responsibility.errors.' + (ResponsibilityComponent.KNOWN_ERRORS.has(code) ? code : 'load_failed');
  }

  readonly query = signal('');
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly queryParams = toSignal(this.route.queryParamMap, { requireSync: true });
  /** View, processes tab and the "mine" filter — all in the query string so
   *  a reload or a shared link keeps the place. */
  readonly viewState = computed<RespViewState>(() => {
    const q = this.queryParams();
    return respViewFromParams({ view: q.get('view'), tab: q.get('tab'), mine: q.get('mine') }, this.canEdit());
  });
  readonly view = computed(() => this.viewState().view);
  readonly procTab = computed(() => this.viewState().tab);
  private readonly searchClosed = signal(new Set<string>());
  setQuery(value: string): void {
    this.searchClosed.set(new Set());
    this.query.set(value);
  }

  private readonly opened = signal<Set<string>>(new Set());

  readonly viewOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'processes', label: this.translate.instant('responsibility.view.processes'), icon: 'account_tree' },
      { value: 'matrix', label: this.translate.instant('responsibility.view.matrix'), icon: 'grid_on' },
    ];
  });

  readonly procTabOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'tree', label: this.translate.instant('responsibility.tabs.tree'), icon: 'account_tree' },
      { value: 'table', label: this.translate.instant('responsibility.tabs.table'), icon: 'table_rows' },
    ];
  });

  setView(v: string): void {
    this.duplicateGroup.set(null);
    this.navigateView({ view: v as RespViewState['view'] });
  }
  setProcTab(v: string): void { this.navigateView({ tab: v as RespViewState['tab'] }); }
  setMine(on: boolean): void { this.navigateView({ mine: on }); }

  private navigateView(patch: Partial<RespViewState>): void {
    this.router.navigate([], {
      relativeTo: this.route,
      queryParams: respViewQueryParams({ ...this.viewState(), ...patch }, this.canEdit()),
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }

  /** Admins and the matrix_editor grant — the server's RequireMatrixEditor. */
  readonly canEdit = computed(() => this.session.isMatrixEditor());
  readonly catalogMode = computed(() => this.catalog.nodes().length > 0);
  /** Catalog still loading with nothing cached — neither mode is known yet. */
  readonly catalogPending = computed(() => this.catalog.nodes().length === 0 && this.catalog.loading());
  /** Catalog load failed with nothing cached. Falling through to the legacy
   *  map here would present a stale fallback as if the catalog were empty. */
  readonly catalogFailed = computed(() => this.catalog.nodes().length === 0 && !!this.catalog.error());

  // ── modal state ────────────────────────────────────────
  /** Tree tab: node being edited (owner + parents). */
  readonly nodeModal = signal<CatalogNode | null>(null);
  /** Table tab: create (kind + name) / rename. */
  readonly tableModal = signal<TableModalState | null>(null);
  readonly tableKind = signal<CatalogKind>('macro');
  readonly nodeName = signal('');
  readonly nodeOwnerUnit = signal('');
  readonly nodeParentIds = signal<string[]>([]);
  readonly nodeSaveTried = signal(false);

  readonly attachState = signal<AttachState | null>(null);
  readonly attachNodeId = signal('');
  readonly detachState = signal<DetachState | null>(null);

  readonly deleteTarget = signal<CatalogNode | null>(null);
  readonly deleteRowTarget = signal<MatrixRow | null>(null);

  readonly rowModalOpen = signal(false);
  readonly editingRow = signal<MatrixRow | null>(null);
  readonly rowProcessId = signal('');
  readonly rowSubprocessId = signal('');
  readonly rowTask = signal('');
  readonly rowPositionUnit = signal('');
  readonly rowExtraPositions = signal<PositionRef[]>([]);
  readonly rowTools = signal('');
  readonly rowRegulations = signal('');
  readonly rowFlowchart = signal('');
  readonly rowSaveTried = signal(false);

  /** Fan-out prompt shown after a row save when the changed dropdown value
   *  also appears on other rows: "only this row" vs "also update others". */
  readonly relinkPrompt = signal<RelinkOffer[] | null>(null);

  /** Create flow: processes are added first; the subprocess picker then
   *  offers only subprocesses shared by every added process → one row per
   *  process (position shared or per process). */
  private readonly subprocessPicker = viewChild<SelectComponent>('subprocessPicker');
  readonly createSubprocessId = signal('');
  readonly createProcessIds = signal<string[]>([]);
  readonly createPositionMode = signal<'shared' | 'perProcess'>('shared');
  readonly createPositions = signal<Record<string, string>>({});

  readonly saving = signal(false);

  // ── option lists ───────────────────────────────────────
  readonly positionOptions = computed<DsSelectOption[]>(() =>
    this.org.units()
      .filter((u) => u.kind === 'position')
      .map((u) => ({ value: u.id, label: u.name, hint: u.path, inactive: !u.active }))
  );

  readonly processFilterOptions = computed<DsSelectOption[]>(() =>
    this.catalog.processes().map((n) => ({ value: n.id, label: n.name }))
  );

  readonly rowSubprocessOptions = computed<DsSelectOption[]>(() =>
    this.catalog.subprocessOptions(this.rowProcessId()).map((n) => ({ value: n.id, label: n.name }))
  );

  readonly kindOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'macro', label: this.translate.instant('respImport.kind.macro') },
      { value: 'process', label: this.translate.instant('respImport.kind.process') },
      { value: 'subprocess', label: this.translate.instant('respImport.kind.subprocess') },
    ];
  });

  // ── per-column filters ─────────────────────────────────
  // Catalog table (component-local, like tableNodes itself).
  readonly catFilterKind = signal('');
  // Matrix filters that need more than the row's own ids (the session, the
  // catalog) — the rest live in RespMatrixStore.
  readonly mxFilterEmployee = signal('');
  readonly mxFilterMine = computed(() => this.viewState().mine);
  // Owner filters match the catalog node's owner position (by unit id).
  readonly mxFilterProcOwner = signal('');
  readonly mxFilterSubOwner = signal('');

  /** Everyone who holds a role of some row now. */
  private readonly holderOptions = computed<DsSelectOption[]>(() => {
    const byEmail = new Map<string, string>();
    for (const r of this.matrix.rows()) {
      for (const a of r.autoEmployees ?? []) byEmail.set(a.email, a.name || a.email);
    }
    return [...byEmail]
      .map(([value, label]) => ({ value, label }))
      .sort((a, b) => a.label.localeCompare(b.label));
  });

  /** What the toolbar's panel offers on the open view. */
  readonly filterList = computed<DsFilter[]>(() => {
    this.i18n.lang();
    if (!this.catalogMode()) return [];
    const t = (key: string): string => this.translate.instant('responsibility.' + key);
    const help = (key: string): string => this.translate.instant('fieldHelp.responsibility.' + key);
    if (this.view() === 'processes') {
      return this.procTab() === 'table'
        ? [{ key: 'kind', kind: 'one', group: 'what', label: t('filters.kind'), help: help('kind'), options: this.kindOptions(), value: this.catFilterKind() }]
        : [];
    }
    const positions = this.positionOptions();
    const list: DsFilter[] = [
      { key: 'position', kind: 'one', group: 'who', label: t('filters.position'), help: help('filter.position'), options: positions, value: this.matrix.filterPositionUnit() },
      { key: 'employee', kind: 'one', group: 'who', label: t('matrixView.col.employee'), help: help('filter.employee'), options: this.holderOptions(), value: this.mxFilterEmployee() },
      { key: 'procOwner', kind: 'one', group: 'who', label: t('filters.procOwner'), help: help('filter.procOwner'), options: positions, value: this.mxFilterProcOwner() },
      { key: 'subOwner', kind: 'one', group: 'who', label: t('filters.subOwner'), help: help('filter.subOwner'), options: positions, value: this.mxFilterSubOwner() },
      { key: 'process', kind: 'one', group: 'what', label: t('filters.process'), help: help('filter.process'), options: this.processFilterOptions(), value: this.matrix.filterProcessId() },
      { key: 'subprocess', kind: 'one', group: 'what', label: t('filters.subprocess'), help: help('filter.subprocess'), options: this.subprocessFilterOptions(), value: this.matrix.filterSubprocessId() },
    ];
    // Data-quality tooling is for the people who can fix the data.
    if (!this.canEdit()) return list;
    const flag = (key: string, label: string, n: number, value: boolean): DsFilter =>
      ({ key, kind: 'flag', group: 'state', label: n ? `${t(label)} (${n})` : t(label), help: help(key), value });
    list.push(flag('unlinkedOnly', 'matrixView.unlinkedOnly', this.matrix.unlinkedCount(), this.matrix.filterUnlinkedOnly()));
    list.push(flag('vacantOnly', 'matrixView.vacantOnly', this.matrix.vacantCount(), this.matrix.filterVacantOnly()));
    if (this.matrix.duplicateCount() > 0 || this.matrix.filterDuplicatesOnly()) {
      list.push(flag('duplicatesOnly', 'matrixView.duplicatesOnly', this.matrix.duplicateCount(), this.matrix.filterDuplicatesOnly()));
    }
    return list;
  });

  applyFilter(change: DsFilterChange): void {
    for (const [key, value] of Object.entries(change)) {
      switch (key) {
        case 'kind': this.catFilterKind.set(value); break;
        case 'position': this.matrix.filterPositionUnit.set(value); break;
        case 'employee': this.mxFilterEmployee.set(value); break;
        case 'procOwner': this.mxFilterProcOwner.set(value); break;
        case 'subOwner': this.mxFilterSubOwner.set(value); break;
        case 'process': this.onFilterProcessChange(value); break;
        case 'subprocess': this.matrix.filterSubprocessId.set(value); break;
        case 'unlinkedOnly': this.matrix.filterUnlinkedOnly.set(!!value); break;
        case 'vacantOnly': this.matrix.filterVacantOnly.set(!!value); break;
        case 'duplicatesOnly':
          if (value) this.matrix.filterDuplicatesOnly.set(true); else this.endDuplicates();
          break;
      }
    }
  }

  /** What is on show of what there is, on the open view. */
  readonly counts = computed(() => {
    if (!this.catalogMode()) return '';
    if (this.view() === 'matrix') return `${this.visibleRows().length} / ${this.matrix.rows().length}`;
    return this.procTab() === 'table'
      ? `${this.tableNodes().length} / ${this.catalog.nodes().length}`
      : `${this.visibleCatalogMacros().length} / ${this.catalog.macros().length}`;
  });

  /** The open view's create action; the tree only arranges what exists. */
  readonly addAction = computed(() => {
    if (!this.catalogMode()) return null;
    if (this.view() === 'matrix') return { labelKey: 'responsibility.actions.addRow', run: () => this.openRowModal(null) };
    return this.procTab() === 'table'
      ? { labelKey: 'responsibility.table.addNode', run: () => this.openTableCreate() }
      : null;
  });

  readonly subprocessFilterOptions = computed<DsSelectOption[]>(() => {
    const pid = this.matrix.filterProcessId();
    const nodes = pid
      ? this.catalog.subprocessOptions(pid)
      : this.catalog.nodes().filter((n) => n.kind === 'subprocess');
    return nodes.map((n) => ({ value: n.id, label: n.name }));
  });

  onFilterProcessChange(id: string): void {
    this.matrix.filterProcessId.set(id);
    const sid = this.matrix.filterSubprocessId();
    if (id && sid && !this.catalog.subprocessOptions(id).some((n) => n.id === sid)) {
      this.matrix.filterSubprocessId.set('');
    }
  }

  /** The toolbar's Reset: the open view's filters, not the search or "mine". */
  clearFilters(): void {
    if (this.view() === 'processes') {
      this.catFilterKind.set('');
      return;
    }
    this.matrix.filterProcessId.set('');
    this.matrix.filterSubprocessId.set('');
    this.matrix.filterPositionUnit.set('');
    this.mxFilterEmployee.set('');
    this.mxFilterProcOwner.set('');
    this.mxFilterSubOwner.set('');
    this.matrix.filterUnlinkedOnly.set(false);
    this.matrix.filterVacantOnly.set(false);
    this.endDuplicates();
  }

  /** Empty-slot escape hatch: everything that can hide a matrix row. */
  clearAllMatrixFilters(): void {
    this.clearFilters();
    this.setQuery('');
    this.setMine(false);
  }

  readonly duplicateGroup = signal<string | null>(null);

  showDuplicatesOf(row: MatrixRow): void {
    this.duplicateGroup.set(dupKey(row));
  }

  private endDuplicates(): void {
    this.duplicateGroup.set(null);
    this.matrix.filterDuplicatesOnly.set(false);
  }

  /** Owner (position) of a row's linked catalog node — '' while unlinked. */
  private ownerUnitOf(nodeId: string | undefined): string {
    if (!nodeId) return '';
    return this.catalog.byId().get(nodeId)?.owner?.unitId ?? '';
  }

  nodeOwnerLabel(nodeId: string | undefined): string {
    if (!nodeId) return '';
    return this.ownerLabel(this.catalog.byId().get(nodeId)?.owner);
  }

  /** Table tab: every catalog node, search-filtered, sorted kind → name. */
  readonly tableNodes = computed<CatalogNode[]>(() => {
    const kind = this.catFilterKind();
    const rank: Record<string, number> = { macro: 0, process: 1, subprocess: 2 };
    return this.catalog.nodes()
      .filter(n => this.matchesNode(n))
      .filter((n) => !kind || n.kind === kind)
      .sort((a, b) => (rank[a.kind] - rank[b.kind]) || a.name.localeCompare(b.name));
  });

  /** Tree tab: parentless processes/subprocesses — invisible in the tree
   *  cards, so they get their own section with an edit shortcut. */
  readonly unattachedNodes = computed<CatalogNode[]>(() =>
    this.catalog.nodes().filter((n) => n.kind !== 'macro' && nodeParents(n).length === 0 && this.matchesNode(n))
  );

  /** Attach dialog: nodes of the wanted kind not already under the parent. */
  readonly attachOptions = computed<DsSelectOption[]>(() => {
    const at = this.attachState();
    if (!at) return [];
    return this.catalog.nodes()
      .filter((n) => n.kind === at.kind && !nodeParents(n).includes(at.parentId))
      .map((n) => ({ value: n.id, label: n.name }));
  });

  /** Create flow: the added processes, in the order they were picked. */
  readonly createProcessNodes = computed<CatalogNode[]>(() => {
    const byId = this.catalog.byId();
    return this.createProcessIds().map((id) => byId.get(id)).filter((n): n is CatalogNode => !!n);
  });

  readonly createProcessPickOptions = computed<DsSelectOption[]>(() => {
    const added = new Set(this.createProcessIds());
    return this.catalog.processes()
      .filter((n) => !added.has(n.id))
      .map((n) => ({ value: n.id, label: n.name }));
  });

  /** Subprocesses present under every added process — the batch endpoint
   *  requires each processId to be a parent of the one subprocessId, so the
   *  offered list is the intersection and shrinks as processes are added. */
  readonly createSubprocessOptions = computed<DsSelectOption[]>(() => {
    const ids = this.createProcessIds();
    if (ids.length === 0) return [];
    let subs = this.catalog.subprocessOptions(ids[0]);
    for (const pid of ids.slice(1)) {
      const keep = new Set(this.catalog.subprocessOptions(pid).map((n) => n.id));
      subs = subs.filter((n) => keep.has(n.id));
    }
    const byId = this.catalog.byId();
    return subs.map((n) => ({ value: n.id, label: n.name, hint: byId.get(n.parentId ?? '')?.name }));
  });

  readonly createIntersectionEmpty = computed(() =>
    this.createProcessIds().length > 0 && this.createSubprocessOptions().length === 0
  );

  // ── dirty checks: a dialog with unsaved input asks before closing ──

  readonly tableModalDirty = computed(() => {
    const tm = this.tableModal();
    if (!tm) return false;
    const name = this.nodeName().trim();
    return tm.mode === 'create' ? !!name || this.tableKind() !== 'macro' : name !== tm.node?.name;
  });

  readonly nodeModalDirty = computed(() => {
    const node = this.nodeModal();
    if (!node) return false;
    if (this.nodeOwnerUnit() !== (node.owner?.unitId ?? '')) return true;
    if (node.kind === 'macro') return false;
    const was = [...nodeParents(node)].sort().join(',');
    const now = [...this.nodeParentIds()].sort().join(',');
    return was !== now;
  });

  readonly attachDirty = computed(() => !!this.attachNodeId());

  readonly rowModalDirty = computed(() => {
    if (!this.rowModalOpen()) return false;
    const row = this.editingRow();
    if (!row) {
      return !!(this.rowTask().trim() || this.createSubprocessId()
        || this.createProcessIds().length || this.rowPositionUnit()
        || this.rowExtraPositions().some((p) => p.unitId || p.raw)
        || this.rowTools().trim() || this.rowRegulations().trim() || this.rowFlowchart().trim());
    }
    return this.rowTask() !== row.task
      || this.rowProcessId() !== (row.processId ?? '')
      || this.rowSubprocessId() !== (row.subprocessId ?? '')
      || this.rowPositionUnit() !== (row.position?.unitId ?? '')
      || this.rowTools() !== (row.tools ?? []).join('\n')
      || this.rowRegulations() !== (row.regulations ?? []).join('\n')
      || this.rowFlowchart() !== (row.flowchartUrl ?? '')
      || this.rowExtraPositions().map((p) => p.unitId || p.raw || '').join(',')
        !== (row.extraPositions ?? []).map((p) => p.unitId || p.raw || '').join(',');
  });

  // ── catalog tree derivations ───────────────────────────
  private matchesNode(node: CatalogNode): boolean {
    return matchesQuery(this.query(), node.name, this.ownerLabel(node.owner));
  }

  private readonly unitNames = computed(() => new Map(this.org.units().map(u => [u.id, u.name])));

  private readonly matchingProcesses = computed(() => {
    const ids = new Set<string>();
    for (const n of this.catalog.nodes()) {
      if (n.kind === 'subprocess' && this.matchesNode(n)) {
        for (const id of nodeParents(n)) ids.add(id);
      } else if (n.kind === 'process' && this.matchesNode(n)) {
        ids.add(n.id);
      }
    }
    return ids;
  });

  readonly visibleCatalogMacros = computed(() => this.catalog.macros().filter(m =>
    this.matchesNode(m) || this.catalog.childrenOf(m.id).some(p => this.matchingProcesses().has(p.id))
  ));

  filterCatalogProcesses(macroId: string): CatalogNode[] {
    const macro = this.catalog.byId().get(macroId);
    const list = this.catalog.childrenOf(macroId);
    return macro && this.matchesNode(macro) ? list : list.filter(p => this.matchingProcesses().has(p.id));
  }

  readonly visibleRows = computed<MatrixRow[]>(() => {
    const q = this.query().trim().toLowerCase();
    this.i18n.lang();
    const group = this.duplicateGroup();
    if (group) return this.matrix.rows().filter(row => dupKey(row) === group);
    let rows = this.matrix.filtered();
    if (q) {
      rows = rows.filter((r) =>
        r.task.toLowerCase().includes(q)
        || r.processName.toLowerCase().includes(q)
        || (r.subprocessName ?? '').toLowerCase().includes(q)
        || this.nodeOwnerLabel(r.processId).toLowerCase().includes(q)
        || this.nodeOwnerLabel(r.subprocessId).toLowerCase().includes(q)
        || rowPositions(r).some((p) => this.positionLabel(p).toLowerCase().includes(q))
        || (r.autoEmployees ?? []).some((a) => matchesQuery(q, a.name, a.email))
        // Last: it parses every link of the row.
        || this.rowLinks(r).some((l) => l.label.toLowerCase().includes(q) || (l.url ?? '').toLowerCase().includes(q))
      );
    }
    if (this.mxFilterMine()) {
      const me = (this.session.user()?.email ?? '').toLowerCase();
      rows = rows.filter((r) => !!me && (r.autoEmployees ?? []).some((a) => a.email.toLowerCase() === me));
    }
    const who = this.mxFilterEmployee();
    if (who) {
      rows = rows.filter((r) => (r.autoEmployees ?? []).some((a) => a.email === who));
    }
    const po = this.mxFilterProcOwner();
    if (po) {
      rows = rows.filter((r) => this.ownerUnitOf(r.processId) === po);
    }
    const so = this.mxFilterSubOwner();
    if (so) {
      rows = rows.filter((r) => this.ownerUnitOf(r.subprocessId) === so);
    }
    return rows;
  });

  retryFailed(): void {
    if (this.catalog.error()) this.catalog.reload();
    if (this.matrix.error()) this.matrix.reload();
  }

  ngOnInit(): void {
    this.store.load().subscribe({ error: () => {} });
    this.catalog.ensureLoaded();
    this.matrix.ensureLoaded();
    // Cheap meta list — lets rowLinks swap imported URLs to internal routes.
    this.documents.load().subscribe({ error: () => {} });
    this.org.ensureLoaded().subscribe({ error: () => {} });
    if (!this.canEdit()) {
      // The store outlives this screen; a toggle left on in an editor's
      // session would hide rows behind a control a reader never sees.
      this.matrix.filterUnlinkedOnly.set(false);
      this.matrix.filterVacantOnly.set(false);
      this.matrix.filterDuplicatesOnly.set(false);
    }
  }

  // ── display helpers ────────────────────────────────────

  ownerLabel(ref: PositionRef | undefined): string {
    if (!ref) return '';
    if (ref.unitId) {
      const name = this.unitNames().get(ref.unitId);
      if (name) return name;
    }
    return ref.raw ?? '';
  }

  positionLabel(ref: PositionRef | undefined): string {
    return this.ownerLabel(ref);
  }

  /** The row's roles for display, the main one first. */
  readonly rolesOf = rowPositions;

  /** A role matched to 1C that nobody holds — shown as a vacancy instead of
   *  a dash. */
  rowHasLinkedRole(row: MatrixRow): boolean {
    return rowPositions(row).some((p) => !!p.unitId);
  }

  /** Holders hint for the edit modal: who holds the row's roles now, hidden
   *  as soon as a role pick diverges from the stored ones (the server
   *  derived holders for the stored roles only). */
  protected autoNames(): string {
    const row = this.editingRow();
    if (!row?.autoEmployees?.length) return '';
    if (this.rowPositionUnit() !== (row.position?.unitId ?? '')) return '';
    const picked = this.rowExtraPositions().map((p) => p.unitId || p.raw || '').join(',');
    const stored = (row.extraPositions ?? []).map((p) => p.unitId || p.raw || '').join(',');
    if (picked !== stored) return '';
    return row.autoEmployees.map((a) => a.name || a.email).join(', ');
  }

  /** Unlinked marks are a to-do for editors; readers can't act on them. */
  isOwnerUnlinked(node: CatalogNode): boolean {
    return this.canEdit() && ownerUnlinked(node.owner);
  }

  isRowUnlinked(row: MatrixRow): boolean {
    return this.canEdit() && rowUnlinked(row);
  }

  /** Tools, regulations and the flowchart as display links. Imported entries
   *  carry `[title](url)` markdown pairs — parseLinkEntry splits them; a
   *  flowchart URL gets the generic translated label instead of raw href.
   *  URLs already imported into the document portal resolve to an internal
   *  /wiki/doc route (docId) instead of the external target. */
  rowLinks(row: MatrixRow): LinkRef[] {
    const out = [...(row.tools ?? []), ...(row.regulations ?? [])].map(parseLinkEntry);
    if (row.flowchartUrl?.trim()) {
      const ref = parseLinkEntry(row.flowchartUrl);
      if (ref.url) ref.label = this.translate.instant('responsibility.matrixView.flowchart');
      out.push(ref);
    }
    for (const ref of out) {
      if (!ref.url) continue;
      const doc = this.documents.resolveUrl(ref.url);
      if (doc && doc.status !== 'link_only') {
        ref.docId = doc.id;
        continue;
      }
      // Manual wiki documents have no external source URL — the attach
      // picker stores an absolute /wiki/doc/{id} route instead. Match the
      // path regardless of origin so dev-saved links survive in prod.
      const internal = /\/wiki\/doc\/([^/?#]+)/.exec(ref.url);
      if (internal && this.documents.list().some((d) => d.id === internal[1])) {
        ref.docId = internal[1];
      }
    }
    return out;
  }

  referencingRows(nodeId: string): number {
    return this.matrix.rows().filter((r) => r.processId === nodeId || r.subprocessId === nodeId).length;
  }

  isOpen(id: string): boolean {
    return this.query().trim() ? !this.searchClosed().has(id) : this.opened().has(id);
  }

  toggle(id: string): void {
    const state = this.query().trim() ? this.searchClosed : this.opened;
    const next = new Set(state());
    if (next.has(id)) next.delete(id); else next.add(id);
    state.set(next);
  }

  // ── table tab: node CRUD ───────────────────────────────

  openTableCreate(): void {
    if (this.saving()) return;
    this.tableModal.set({ mode: 'create' });
    this.tableKind.set('macro');
    this.nodeName.set('');
    this.nodeSaveTried.set(false);
  }

  openTableRename(node: CatalogNode): void {
    if (this.saving()) return;
    this.tableModal.set({ mode: 'rename', node });
    this.nodeName.set(node.name);
    this.nodeSaveTried.set(false);
  }

  saveTableNode(): void {
    if (this.saving()) return;
    const tm = this.tableModal();
    if (!tm) return;
    this.nodeSaveTried.set(true);
    const name = this.nodeName().trim();
    if (!name) return;
    this.saving.set(true);
    const done = () => {
      this.saving.set(false);
      if (this.tableModal() === tm) this.tableModal.set(null);
      this.toast.success(this.translate.instant('responsibility.editor.saved'));
    };
    const fail = (err: unknown) => {
      this.saving.set(false);
      this.showError(err);
    };
    if (tm.mode === 'create') {
      // Unattached by design — hierarchy is assigned on the tree tab.
      this.catalog.create({ kind: this.tableKind(), name, owner: {} })
        .subscribe({ next: done, error: fail });
    } else if (tm.node) {
      this.catalog.patch(tm.node.id, { name }).subscribe({
        next: () => {
          // A rename propagates into denormalized matrix-row names server-side.
          this.matrix.reload();
          done();
        },
        error: fail,
      });
    }
  }

  // ── tree tab: owner + parents editor ───────────────────

  openEdit(node: CatalogNode): void {
    if (this.saving()) return;
    this.nodeModal.set(node);
    this.nodeOwnerUnit.set(node.owner?.unitId ?? '');
    this.nodeParentIds.set(node.kind === 'macro' ? [] : nodeParents(node));
  }

  /** Parent candidates for the tree modal: macros for a process, processes
   *  for a subprocess. */
  nodeParentOptions(node: CatalogNode): CatalogNode[] {
    return node.kind === 'process' ? this.catalog.macros() : this.catalog.processes();
  }

  toggleNodeParent(id: string): void {
    const cur = this.nodeParentIds();
    this.nodeParentIds.set(cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]);
  }

  saveNode(): void {
    if (this.saving()) return;
    const node = this.nodeModal();
    if (!node) return;
    const patch: CatalogNodePatch = {};
    if (this.nodeOwnerUnit() !== (node.owner?.unitId ?? '')) {
      patch.owner = { raw: node.owner?.raw || undefined, unitId: this.nodeOwnerUnit() || undefined };
    }
    const parents = this.nodeParentIds();
    const previous = nodeParents(node);
    if (node.kind !== 'macro' && (parents.length !== previous.length || parents.some(id => !previous.includes(id)))) {
      patch.parentIds = parents;
    }
    if (!patch.owner && !patch.parentIds) {
      this.nodeModal.set(null);
      return;
    }
    this.saving.set(true);
    this.catalog.patch(node.id, patch).subscribe({
      next: () => {
        this.saving.set(false);
        if (this.nodeModal() === node) this.nodeModal.set(null);
        this.toast.success(this.translate.instant('responsibility.editor.saved'));
      },
      error: (err) => {
        this.saving.set(false);
        this.showError(err);
      },
    });
  }

  // ── tree tab: attach / detach ──────────────────────────

  openAttach(kind: 'process' | 'subprocess', parentId: string): void {
    if (this.saving()) return;
    this.attachState.set({ kind, parentId });
    this.attachNodeId.set('');
  }

  confirmAttach(): void {
    if (this.saving()) return;
    const at = this.attachState();
    const childId = this.attachNodeId();
    const child = this.catalog.byId().get(childId);
    if (!at || !child) return;
    this.saving.set(true);
    this.catalog.patch(childId, { parentIds: [...nodeParents(child), at.parentId] }).subscribe({
      next: () => {
        this.saving.set(false);
        this.attachState.set(null);
        this.toast.success(this.translate.instant('responsibility.editor.saved'));
      },
      error: (err) => {
        this.saving.set(false);
        this.showError(err);
      },
    });
  }

  askDetach(node: CatalogNode, parentId: string): void {
    this.detachState.set({ node, parentId });
  }

  confirmDetach(): void {
    if (this.saving()) return;
    const dt = this.detachState();
    if (!dt) return;
    this.saving.set(true);
    const parents = nodeParents(this.catalog.byId().get(dt.node.id) ?? dt.node).filter((p) => p !== dt.parentId);
    this.catalog.patch(dt.node.id, { parentIds: parents }).subscribe({
      next: () => {
        this.saving.set(false);
        this.detachState.set(null);
        this.toast.success(this.translate.instant('responsibility.editor.saved'));
      },
      error: (err) => {
        this.saving.set(false);
        this.showError(err);
      },
    });
  }

  askDelete(node: CatalogNode): void {
    if (this.catalog.childrenOf(node.id).length > 0) {
      this.toast.warning(this.translate.instant('responsibility.editor.hasChildren'));
      return;
    }
    this.deleteTarget.set(node);
  }

  confirmDelete(): void {
    if (this.saving()) return;
    const node = this.deleteTarget();
    if (!node) return;
    this.saving.set(true);
    this.catalog.remove(node.id).subscribe({
      next: () => {
        this.saving.set(false);
        this.deleteTarget.set(null);
        // Rows referencing the node were unlinked server-side.
        this.matrix.reload();
        this.toast.success(this.translate.instant('responsibility.editor.deleted'));
      },
      error: (err) => {
        this.saving.set(false);
        this.showError(err);
      },
    });
  }

  // ── row editor ─────────────────────────────────────────

  openRowModal(row: MatrixRow | null): void {
    if (this.saving()) return;
    this.editingRow.set(row);
    this.rowProcessId.set(row?.processId ?? '');
    this.rowSubprocessId.set(row?.subprocessId ?? '');
    this.rowTask.set(row?.task ?? '');
    this.rowPositionUnit.set(row?.position?.unitId ?? '');
    this.rowExtraPositions.set((row?.extraPositions ?? []).map((p) => ({ ...p })));
    this.rowTools.set((row?.tools ?? []).join('\n'));
    this.rowRegulations.set((row?.regulations ?? []).join('\n'));
    this.rowFlowchart.set(row?.flowchartUrl ?? '');
    this.createSubprocessId.set('');
    this.createProcessIds.set([]);
    this.createPositionMode.set('shared');
    this.createPositions.set({});
    this.rowSaveTried.set(false);
    this.rowModalOpen.set(true);
  }

  onRowProcessChange(id: string): void {
    this.rowProcessId.set(id);
    this.rowSubprocessId.set('');
  }

  // ── create flow (processes first → shared subprocess) ──

  addCreateProcess(id: string): void {
    if (!id || this.createProcessIds().includes(id)) return;
    this.createProcessIds.update((ids) => [...ids, id]);
    // A narrower intersection can invalidate an earlier subprocess pick.
    const sub = this.createSubprocessId();
    if (sub && !this.createSubprocessOptions().some((o) => o.value === sub)) {
      this.createSubprocessId.set('');
    }
  }

  removeCreateProcess(id: string): void {
    this.createProcessIds.update((ids) => ids.filter((x) => x !== id));
    this.createPositions.update((m) => {
      const rest = { ...m };
      delete rest[id];
      return rest;
    });
  }

  setCreatePosition(processId: string, unitId: string): void {
    this.createPositions.update((m) => ({ ...m, [processId]: unitId }));
  }

  // ── wiki-document attachments ──────────────────────────
  readonly docAttachOptions = computed<DsSelectOption[]>(() =>
    [...this.documents.list()]
      .sort((a, b) => a.title.localeCompare(b.title))
      .map((d) => ({ value: d.id, label: d.title, hint: d.summary || d.source?.provider }))
  );

  readonly diagramAttachOptions = computed<DsSelectOption[]>(() =>
    [...this.documents.list()]
      .filter((d) => d.kind === 'diagram')
      .sort((a, b) => a.title.localeCompare(b.title))
      .map((d) => ({ value: d.id, label: d.title, hint: d.summary || d.source?.provider }))
  );

  /** Link URL for an attached wiki document: the external source when it
   *  was imported (resolveUrl swaps it back to the internal reader), else
   *  an absolute in-app route that rowLinks maps onto /wiki/doc/{id}. */
  private docLinkUrl(doc: DocumentMeta): string {
    return doc.source?.url || `${location.origin}/wiki/doc/${doc.id}`;
  }

  attachDoc(target: 'tools' | 'regulations', docId: string): void {
    const doc = this.documents.list().find((d) => d.id === docId);
    if (!doc) return;
    // Square brackets would break the [title](url) entry shape on re-parse.
    const entry = `[${doc.title.replace(/[\[\]]/g, '')}](${this.docLinkUrl(doc)})`;
    const sig = target === 'tools' ? this.rowTools : this.rowRegulations;
    sig.update((v) => (v.trim() ? `${v.trimEnd()}\n${entry}` : entry));
  }

  attachFlowchart(docId: string): void {
    const doc = this.documents.list().find((d) => d.id === docId);
    if (doc) this.rowFlowchart.set(this.docLinkUrl(doc));
  }

  addExtraPosition(): void {
    this.rowExtraPositions.update((ps) => [...ps, { raw: '', unitId: '' }]);
  }

  removeExtraPosition(i: number): void {
    this.rowExtraPositions.update((ps) => ps.filter((_, x) => x !== i));
  }

  setExtraPosition(i: number, unitId: string): void {
    this.rowExtraPositions.update((ps) =>
      ps.map((p, x) => (x === i ? { ...p, unitId } : p)));
  }

  saveRow(): void {
    if (this.saving()) return;
    this.rowSaveTried.set(true);
    const task = this.rowTask().trim();
    if (!this.editingRow() && !this.createSubprocessId()) {
      if (this.createProcessIds().length) this.subprocessPicker()?.searchInput?.nativeElement.focus();
      return;
    }
    if (!task) return;
    const row = this.editingRow();
    this.saving.set(true);
    const done = () => {
      this.saving.set(false);
      this.rowModalOpen.set(false);
      this.toast.success(this.translate.instant('responsibility.editor.saved'));
    };
    const fail = (err: unknown) => {
      this.saving.set(false);
      this.showError(err);
    };
    const extraPositions = this.rowExtraPositions()
      .filter((p) => p.raw || p.unitId)
      .map((p) => ({ raw: p.raw || undefined, unitId: p.unitId || undefined }));
    const shared = {
      task,
      extraPositions,
      tools: splitLines(this.rowTools()),
      regulations: splitLines(this.rowRegulations()),
      flowchartUrl: this.rowFlowchart().trim(),
    };
    if (row) {
      const offers = this.relinkOffers(row);
      this.matrix.patch(row.id, {
        ...shared,
        processId: this.rowProcessId(),
        subprocessId: this.rowSubprocessId(),
        position: {
          raw: row.position?.raw || undefined,
          unitId: this.rowPositionUnit() || undefined,
        },
      }).subscribe({
        next: () => {
          done();
          if (offers.length) this.relinkPrompt.set(offers);
        },
        error: fail,
      });
      return;
    }
    const subprocessId = this.createSubprocessId();
    const processIds = this.createProcessIds();
    if (!subprocessId || processIds.length === 0) {
      this.saving.set(false);
      return;
    }
    const perProcess = this.createPositionMode() === 'perProcess' && processIds.length > 1;
    const positions = this.createPositions();
    this.matrix.createBatch({
      ...shared,
      subprocessId,
      processes: processIds.map((id) => (perProcess && positions[id]
        ? { processId: id, position: { unitId: positions[id] } }
        : { processId: id })),
      position: { unitId: (perProcess ? '' : this.rowPositionUnit()) || undefined },
    }).subscribe({
      next: (res) => {
        this.saving.set(false);
        this.rowModalOpen.set(false);
        this.toast.success(this.translate.instant('responsibility.matrixView.createdCount', { count: res.rows.length }));
      },
      error: fail,
    });
  }

  // ── relink fan-out (fix all rows with the same value at once) ──

  /** Mirrors the server's match rule with the client-side normalization:
   *  a linked previous value matches by id; an unlinked one matches other
   *  unlinked refs whose raw text normalizes to the same name. */
  private sameRef(prevId: string | undefined, prevRaw: string | undefined,
                  id: string | undefined, raw: string | undefined): boolean {
    if (prevId) return id === prevId;
    return !id && !!raw && !!prevRaw && positionKey(raw) === positionKey(prevRaw);
  }

  /** The fan-out offers for a row about to be saved: one per dropdown field
   *  whose value changed and whose previous value appears on other rows. */
  private relinkOffers(row: MatrixRow): RelinkOffer[] {
    const out: RelinkOffer[] = [];
    const rows = this.matrix.rows();

    const posPrev = row.position ?? {};
    const posNew = this.rowPositionUnit();
    if (posNew && posNew !== (posPrev.unitId ?? '') && (posPrev.unitId || posPrev.raw)) {
      const count = rows.filter((r) => r.id !== row.id
        && rowPositions(r).some((p) => p.unitId !== posNew
          && this.sameRef(posPrev.unitId, posPrev.raw, p.unitId, p.raw))).length;
      if (count > 0) {
        out.push({
          field: 'position', matchId: posPrev.unitId, matchRaw: posPrev.raw,
          newId: posNew, excludeId: row.id, count, value: this.positionLabel(posPrev),
        });
      }
    }

    return out;
  }

  /** Third choice of the prompt: the save already went through, so this
   *  just reopens the editor on the freshly saved row for further changes. */
  backToEdit(): void {
    if (this.saving()) return;
    const offers = this.relinkPrompt();
    this.relinkPrompt.set(null);
    const id = offers?.[0]?.excludeId;
    const row = id ? this.matrix.rows().find((r) => r.id === id) : undefined;
    if (row) this.openRowModal(row);
  }

  applyRelink(): void {
    if (this.saving()) return;
    const offers = this.relinkPrompt();
    if (!offers?.length) return;
    this.saving.set(true);
    forkJoin(offers.map((o) => this.matrix.relink({
      field: o.field, matchId: o.matchId || undefined, matchRaw: o.matchRaw || undefined,
      newId: o.newId, excludeId: o.excludeId,
    }))).subscribe({
      next: (results) => {
        this.saving.set(false);
        this.relinkPrompt.set(null);
        const total = results.reduce((sum, r) => sum + (r.updated ?? 0), 0);
        this.toast.success(this.translate.instant('responsibility.editor.relink.updated', { count: total }));
      },
      error: (err) => {
        this.saving.set(false);
        this.relinkPrompt.set(null);
        this.showError(err);
      },
    });
  }

  askDeleteRow(row: MatrixRow): void {
    this.deleteRowTarget.set(row);
  }

  confirmDeleteRow(): void {
    if (this.saving()) return;
    const row = this.deleteRowTarget();
    if (!row) return;
    this.saving.set(true);
    this.matrix.remove(row.id).subscribe({
      next: () => {
        this.saving.set(false);
        this.deleteRowTarget.set(null);
        this.toast.success(this.translate.instant('responsibility.editor.deleted'));
      },
      error: (err) => {
        this.saving.set(false);
        this.showError(err);
      },
    });
  }

  private showError(err: unknown): void {
    const e = err as { error?: { code?: string; error?: string } };
    const code = e?.error?.code;
    const key = code ? `responsibility.editor.error.${code}` : 'responsibility.editor.error.generic';
    const msg = this.translate.instant(key);
    this.toast.danger(msg === key ? (e?.error?.error ?? this.translate.instant('responsibility.editor.error.generic')) : msg);
  }

  // ── legacy fallback (seeded map, read-only) ────────────

  readonly visibleMacros = computed(() => {
    const q = this.query().trim().toLowerCase();
    const all = this.store.macros();
    if (!q) return all;
    return all.filter((m) => {
      if (m.name.toLowerCase().includes(q)) return true;
      if ((m.owner ?? '').toLowerCase().includes(q)) return true;
      return m.processes.some((p) =>
        p.name.toLowerCase().includes(q)
        || (p.owner ?? '').toLowerCase().includes(q)
        || (p.secondary ?? '').toLowerCase().includes(q)
      );
    });
  });

  readonly legacyMatrixRows = computed<LegacyMatrixRow[]>(() => {
    const data = this.store.data();
    if (!data) return [];
    const roles = data.roles;
    const out: LegacyMatrixRow[] = [];
    for (const m of this.visibleMacros()) {
      for (const p of this.filterProcesses(m.processes)) {
        const cells: Record<string, '' | 'A' | 'C'> = {};
        for (const r of roles) cells[r] = '';
        if (cells[p.owner] !== undefined) cells[p.owner] = 'A';
        if (p.secondary && cells[p.secondary] !== undefined) cells[p.secondary] = 'C';
        out.push({ macro: m.name, process: p.name, cells });
      }
    }
    return out;
  });

  filterProcesses(list: RespProcess[]): RespProcess[] {
    const q = this.query().trim().toLowerCase();
    if (!q) return list;
    return list.filter((p) =>
      p.name.toLowerCase().includes(q)
      || (p.owner ?? '').toLowerCase().includes(q)
      || (p.secondary ?? '').toLowerCase().includes(q)
    );
  }
}

// Keep the preview consistent with the server's normName for imported positions.
function positionKey(value: string): string {
  return normTask(value.normalize('NFC').replace(/\uFEFF/g, '').replace(/[’ʼ‘`]/g, "'")).replace(/\u0451/g, '\u0435');
}

function splitLines(s: string): string[] {
  return s.split('\n').map((x) => x.trim()).filter(Boolean);
}
