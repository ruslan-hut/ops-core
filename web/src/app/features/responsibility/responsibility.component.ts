import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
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
  CatalogKind, CatalogNode, PositionRef, ProcessCatalogStore, nodeParents, ownerUnlinked
} from '../../state/process-catalog.store';
import { LinkRef, MatrixRelinkReq, MatrixRow, RespMatrixStore, normTask, parseLinkEntry, rowPositions, rowUnlinked } from '../../state/resp-matrix.store';
import { DocumentMeta, DocumentsStore } from '../../state/documents.store';
import { RespViewState, respViewFromParams, respViewQueryParams } from './responsibility.view';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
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
  imports: [SearchBoxComponent, 
    RouterLink, FormsModule, TranslateModule, NgTemplateOutlet,
    CardComponent, SectionComponent, ChipComponent, IconComponent, InputComponent,
    EyebrowComponent, ButtonComponent, TooltipDirective, ModalComponent, SelectComponent, SegComponent,
    FieldHelpDirective, HelpTipComponent
  ],
  template: `
    <div class="rsp" [class.rsp--readonly]="!canEdit()">
      <header class="rsp__head">
        <div>
          <ds-eyebrow class="ds-hide-phone" domain="process" labelKey="responsibility.eyebrow" />
          <h1 class="ds-h1 rsp__title">{{ 'responsibility.title' | translate }}</h1>
        </div>
        <div class="rsp__controls">
          <ds-seg [inline]="true" iconOnly="mobile"
                  [options]="viewOptions()"
                  [value]="view()"
                  [ariaLabel]="'responsibility.title' | translate"
                  (change)="setView($event)" />
          @if (canEdit()) {
            <ds-button variant="secondary" size="sm" routerLink="/responsibility/import">
              <ds-icon ds-button-leading name="upload_file" [size]="16" />
              <span class="ds-label-wide">{{ 'responsibility.actions.import' | translate }}</span>
            </ds-button>
          }
        </div>
      </header>

      <ds-search-box class="rsp__filter" [value]="query()" (valueChange)="query.set($event)"
                     [placeholder]="'responsibility.searchPlaceholder' | translate" />

      <!-- A matrix row's roles, the main one first; an unmatched one is red
           for editors. -->
      <ng-template #rolesTpl let-row>
        @for (p of rolesOf(row); track $index) {
          <div [class.rsp__text--unlinked]="!!p.raw && !p.unitId">{{ positionLabel(p) }}</div>
        } @empty { <span class="rsp__muted">—</span> }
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
        @if (view() === 'processes') {
          <div class="rsp__tabs">
            <ds-seg [inline]="true"
                    [options]="procTabOptions()"
                    [value]="procTab()"
                    [ariaLabel]="'responsibility.view.processes' | translate"
                    (change)="setProcTab($event)" />
          </div>
        }
        @if (view() === 'processes' && procTab() === 'table') {
          <!-- ══════════ Processes: flat table (node CRUD) ══════════ -->
          <ds-section [heading]="'responsibility.table.heading' | translate"
                      [eyebrow]="tableNodes().length + ' / ' + catalog.nodes().length">
            @if (canEdit()) {
              <div class="rsp__toolbar">
                <ds-button variant="secondary" size="sm" (click)="openTableCreate()">
                  <ds-icon ds-button-leading name="add" [size]="16" />
                  {{ 'responsibility.table.addNode' | translate }}
                </ds-button>
              </div>
            } @else if (catFiltersActive()) {
              <!-- Editors clear from the actions column; readers have none. -->
              <div class="rsp__toolbar rsp__desktop-only">
                <ds-button variant="ghost" size="sm" (click)="clearCatFilters()">
                  <ds-icon ds-button-leading name="filter_alt_off" [size]="16" />
                  {{ 'responsibility.filters.clear' | translate }}
                </ds-button>
              </div>
            }
            <ds-card padding="none" class="rsp__desktop">
              <table class="rsp__table">
                <thead>
                  <tr>
                    <th>{{ 'responsibility.table.colName' | translate }}</th>
                    <th class="rsp__th-kind">{{ 'responsibility.table.colKind' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.kind' | translate" /></th>
                    @if (canEdit()) { <th class="rsp__th-actions"></th> }
                  </tr>
                  <!-- keep in sync with the .rsp__filters mobile block below -->
                  <tr class="rsp__filter-row">
                    <th>
                      <ds-input type="search" size="sm"
                                [placeholder]="'responsibility.filters.name' | translate"
                                [ngModel]="catFilterName()" (ngModelChange)="catFilterName.set($event)" />
                    </th>
                    <th>
                      <ds-select [options]="kindOptions()" [clearable]="true"
                                 [placeholder]="'responsibility.filters.kind' | translate"
                                 [help]="'fieldHelp.responsibility.kind' | translate"
                                 [ngModel]="catFilterKind()" (ngModelChange)="catFilterKind.set($event)" />
                    </th>
                    @if (canEdit()) {
                      <th class="rsp__th-actions">
                        @if (catFiltersActive()) {
                          <button type="button" class="rsp__icon-btn" (click)="clearCatFilters()"
                                  [attr.aria-label]="'responsibility.filters.clear' | translate"
                                  [attr.title]="'responsibility.filters.clear' | translate">
                            <ds-icon name="filter_alt_off" [size]="16" />
                          </button>
                        }
                      </th>
                    }
                  </tr>
                </thead>
                <tbody>
                  @for (n of tableNodes(); track n.id) {
                    <tr>
                      <td>{{ n.name }}</td>
                      <td><ds-chip variant="neutral" size="sm">{{ ('respImport.kind.' + n.kind) | translate }}</ds-chip></td>
                      @if (canEdit()) {
                        <td class="rsp__td-actions">
                          <button type="button" class="rsp__icon-btn" (click)="openTableRename(n)"
                                  [attr.aria-label]="'responsibility.actions.edit' | translate"
                                  [attr.title]="'responsibility.actions.edit' | translate">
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
                    <tr><td [attr.colspan]="canEdit() ? 3 : 2">
                      <p class="rsp__empty">
                        <ds-icon name="search_off" [size]="24" />
                        <span>{{ 'responsibility.empty.noMatches' | translate }}</span>
                      </p>
                    </td></tr>
                  }
                </tbody>
              </table>
            </ds-card>
            <div class="rsp__mobile">
              <!-- keep in sync with the .rsp__filter-row above -->
              <div class="rsp__filters">
                <ds-input type="search" size="sm"
                          [placeholder]="'responsibility.filters.name' | translate"
                          [ngModel]="catFilterName()" (ngModelChange)="catFilterName.set($event)" />
                <ds-select [options]="kindOptions()" [clearable]="true"
                           [placeholder]="'responsibility.filters.kind' | translate"
                           [help]="'fieldHelp.responsibility.kind' | translate"
                           [ngModel]="catFilterKind()" (ngModelChange)="catFilterKind.set($event)" />
                @if (catFiltersActive()) {
                  <ds-button variant="ghost" size="sm" (click)="clearCatFilters()">
                    <ds-icon ds-button-leading name="filter_alt_off" [size]="16" />
                    {{ 'responsibility.filters.clear' | translate }}
                  </ds-button>
                }
              </div>
              @for (n of tableNodes(); track n.id) {
                <ds-card padding="md">
                  <div class="rsp__card-head">
                    <span class="rsp__cell-task">{{ n.name }}</span>
                    @if (canEdit()) {
                      <span class="rsp__row-actions">
                        <button type="button" class="rsp__icon-btn" (click)="openTableRename(n)"
                                [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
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
        } @else if (view() === 'processes') {
          <!-- ══════════ Processes: tree (attach/detach + owners) ══════════ -->
          <ds-section [heading]="'responsibility.sections.macros' | translate"
                      [eyebrow]="visibleCatalogMacros().length + ' / ' + catalog.macros().length">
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
                      @if (isOwnerUnlinked(m)) { <ds-icon name="link_off" [size]="14" /> }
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
                                [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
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
                                    <ds-chip variant="neutral" size="sm">{{ s.name }}</ds-chip>
                                    @if (canEdit()) {
                                      <button type="button" class="rsp__icon-btn rsp__icon-btn--xs" (click)="openEdit(s)"
                                              [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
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
                              @if (isOwnerUnlinked(p)) { <ds-icon name="link_off" [size]="14" /> }
                            </span>
                            @if (canEdit()) {
                              <span class="rsp__row-actions">
                                <button type="button" class="rsp__icon-btn" (click)="openAttach('subprocess', p.id)"
                                        [attr.aria-label]="'responsibility.editor.attachSubprocess' | translate"
                                [attr.title]="'responsibility.editor.attachSubprocess' | translate">
                                  <ds-icon name="add_link" [size]="16" />
                                </button>
                                <button type="button" class="rsp__icon-btn" (click)="openEdit(p)"
                                        [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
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
                <ds-card padding="md">
                  <p class="rsp__empty">
                    <ds-icon name="search_off" [size]="24" />
                    <span>{{ 'responsibility.empty.noMatches' | translate }}</span>
                  </p>
                </ds-card>
              }
            </div>

            @if (unattachedNodes().length > 0) {
              <ds-card padding="md" class="rsp__unattached">
                <h3 class="ds-h3">{{ 'responsibility.editor.unattached' | translate }}</h3>
                <div class="rsp__subs">
                  @for (n of unattachedNodes(); track n.id) {
                    <span class="rsp__sub">
                      <ds-chip variant="neutral" size="sm">{{ n.name }}</ds-chip>
                      <ds-chip variant="neutral" size="sm">{{ ('respImport.kind.' + n.kind) | translate }}</ds-chip>
                      @if (canEdit()) {
                        <button type="button" class="rsp__icon-btn rsp__icon-btn--xs" (click)="openEdit(n)"
                                [attr.aria-label]="'responsibility.actions.edit' | translate"
                                [attr.title]="'responsibility.actions.edit' | translate">
                          <ds-icon name="edit" [size]="12" />
                        </button>
                      }
                    </span>
                  }
                </div>
              </ds-card>
            }
          </ds-section>
        } @else {
          <!-- ══════════ Matrix (task rows) ══════════ -->
          <ds-section [heading]="'responsibility.sections.taskMatrix' | translate"
                      [eyebrow]="visibleRows().length + ' / ' + matrix.rows().length">
            <div class="rsp__toolbar rsp__toolbar--wrap">
              <!-- Data-quality tooling is for the people who can fix the data. -->
              @if (canEdit()) {
                <label class="rsp__check" [dsFieldHelp]="'fieldHelp.responsibility.unlinkedOnly' | translate">
                  <input type="checkbox" [checked]="matrix.filterUnlinkedOnly()"
                         (change)="matrix.filterUnlinkedOnly.set(!matrix.filterUnlinkedOnly())" />
                  <span>{{ 'responsibility.matrixView.unlinkedOnly' | translate }}<ds-help-tip /></span>
                  @if (matrix.unlinkedCount() > 0) {
                    <span class="rsp__badge ds-tabular">{{ matrix.unlinkedCount() }}</span>
                  }
                </label>
                <label class="rsp__check" [dsFieldHelp]="'fieldHelp.responsibility.vacantOnly' | translate">
                  <input type="checkbox" [checked]="matrix.filterVacantOnly()"
                         (change)="matrix.filterVacantOnly.set(!matrix.filterVacantOnly())" />
                  <span>{{ 'responsibility.matrixView.vacantOnly' | translate }}<ds-help-tip /></span>
                  @if (matrix.vacantCount() > 0) {
                    <span class="rsp__badge ds-tabular">{{ matrix.vacantCount() }}</span>
                  }
                </label>
                @if (matrix.duplicateCount() > 0) {
                  <label class="rsp__check" [dsFieldHelp]="'fieldHelp.responsibility.duplicatesOnly' | translate">
                    <input type="checkbox" [checked]="matrix.filterDuplicatesOnly()"
                           (change)="matrix.filterDuplicatesOnly.set(!matrix.filterDuplicatesOnly())" />
                    <span>{{ 'responsibility.matrixView.duplicatesOnly' | translate }}<ds-help-tip /></span>
                    <span class="rsp__badge ds-tabular">{{ matrix.duplicateCount() }}</span>
                  </label>
                }
                <ds-button variant="secondary" size="sm" (click)="openRowModal(null)">
                  <ds-icon ds-button-leading name="add" [size]="16" />
                  {{ 'responsibility.actions.addRow' | translate }}
                </ds-button>
              } @else if (matrixFiltersActive()) {
                <!-- Editors clear from the actions column; readers have none. -->
                <ds-button class="rsp__desktop-only" variant="ghost" size="sm" (click)="clearMatrixFilters()">
                  <ds-icon ds-button-leading name="filter_alt_off" [size]="16" />
                  {{ 'responsibility.filters.clear' | translate }}
                </ds-button>
              }
            </div>

            <ds-card padding="none" class="rsp__desktop">
              <table class="rsp__table rsp__table--matrix">
                <thead>
                  <tr>
                    <th class="rsp__th-proc">{{ 'responsibility.matrixView.col.process' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.process' | translate" /></th>
                    <th class="rsp__th-sub">{{ 'responsibility.matrixView.col.subprocess' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.subprocess' | translate" /></th>
                    <th>{{ 'responsibility.matrixView.col.task' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.task' | translate" /></th>
                    <th class="rsp__th-pos">{{ 'responsibility.matrixView.col.position' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.position' | translate" /></th>
                    <th class="rsp__th-emp">{{ 'responsibility.matrixView.col.employee' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.employee' | translate" /></th>
                    <th class="rsp__th-links">{{ 'responsibility.matrixView.col.links' | translate }}<ds-help-tip [text]="'fieldHelp.responsibility.col.links' | translate" /></th>
                    @if (canEdit()) { <th class="rsp__th-actions"></th> }
                  </tr>
                  <!-- keep in sync with the .rsp__filters mobile block below -->
                  <tr class="rsp__filter-row">
                    <th>
                      <div class="rsp__filter-stack">
                        <ds-select [options]="processFilterOptions()" [clearable]="true"
                                   [placeholder]="'responsibility.filters.process' | translate"
                                   [help]="'fieldHelp.responsibility.filter.process' | translate"
                                   [ngModel]="matrix.filterProcessId()"
                                   (ngModelChange)="onFilterProcessChange($event)" />
                        <ds-select [options]="positionOptions()" [clearable]="true"
                                   [placeholder]="'responsibility.filters.procOwner' | translate"
                                   [help]="'fieldHelp.responsibility.filter.procOwner' | translate"
                                   [ngModel]="mxFilterProcOwner()"
                                   (ngModelChange)="mxFilterProcOwner.set($event)" />
                      </div>
                    </th>
                    <th>
                      <div class="rsp__filter-stack">
                        <ds-select [options]="subprocessFilterOptions()" [clearable]="true"
                                   [placeholder]="'responsibility.filters.subprocess' | translate"
                                   [help]="'fieldHelp.responsibility.filter.subprocess' | translate"
                                   [ngModel]="matrix.filterSubprocessId()"
                                   (ngModelChange)="matrix.filterSubprocessId.set($event)" />
                        <ds-select [options]="positionOptions()" [clearable]="true"
                                   [placeholder]="'responsibility.filters.subOwner' | translate"
                                   [help]="'fieldHelp.responsibility.filter.subOwner' | translate"
                                   [ngModel]="mxFilterSubOwner()"
                                   (ngModelChange)="mxFilterSubOwner.set($event)" />
                      </div>
                    </th>
                    <th>
                      <ds-input type="search" size="sm"
                                [placeholder]="'responsibility.filters.task' | translate"
                                [ngModel]="matrix.filterTask()" (ngModelChange)="matrix.filterTask.set($event)" />
                    </th>
                    <th>
                      <ds-select [options]="positionOptions()" [clearable]="true"
                                 [placeholder]="'responsibility.filters.position' | translate"
                                 [help]="'fieldHelp.responsibility.filter.position' | translate"
                                 [ngModel]="matrix.filterPositionUnit()"
                                 (ngModelChange)="matrix.filterPositionUnit.set($event)" />
                    </th>
                    <th>
                      <div class="rsp__filter-stack">
                        <ds-input type="search" size="sm"
                                  [placeholder]="'responsibility.filters.employee' | translate"
                                  [help]="'fieldHelp.responsibility.filter.employee' | translate"
                                  [ngModel]="mxFilterEmployee()" (ngModelChange)="mxFilterEmployee.set($event)" />
                        <label class="rsp__check" [dsFieldHelp]="'fieldHelp.responsibility.filter.mine' | translate">
                          <input type="checkbox" [checked]="mxFilterMine()"
                                 (change)="setMine(!mxFilterMine())" />
                          <span>{{ 'responsibility.filters.mine' | translate }}<ds-help-tip /></span>
                        </label>
                      </div>
                    </th>
                    <th>
                      <ds-input type="search" size="sm"
                                [placeholder]="'responsibility.filters.links' | translate"
                                [help]="'fieldHelp.responsibility.filter.links' | translate"
                                [ngModel]="mxFilterLinks()" (ngModelChange)="mxFilterLinks.set($event)" />
                    </th>
                    @if (canEdit()) {
                      <th class="rsp__th-actions">
                        @if (matrixFiltersActive()) {
                          <button type="button" class="rsp__icon-btn" (click)="clearMatrixFilters()"
                                  [attr.aria-label]="'responsibility.filters.clear' | translate"
                                  [attr.title]="'responsibility.filters.clear' | translate">
                            <ds-icon name="filter_alt_off" [size]="16" />
                          </button>
                        }
                      </th>
                    }
                  </tr>
                </thead>
                <tbody>
                  @for (row of visibleRows(); track row.id) {
                    <tr [class.rsp__tr--unlinked]="isRowUnlinked(row)">
                      <td>
                        <div class="rsp__cell-macro" [class.rsp__text--unlinked]="!!row.processName && !row.processId">
                          {{ row.processName || '—' }}
                        </div>
                        @if (nodeOwnerLabel(row.processId); as o) {
                          <div class="rsp__cell-owner">{{ o }}</div>
                        }
                      </td>
                      <td>
                        <div class="rsp__cell-macro" [class.rsp__text--unlinked]="!!row.subprocessName && !row.subprocessId">
                          {{ row.subprocessName || '—' }}
                        </div>
                        @if (nodeOwnerLabel(row.subprocessId); as o) {
                          <div class="rsp__cell-owner">{{ o }}</div>
                        }
                      </td>
                      <td class="rsp__cell-task">
                        {{ row.task }}
                        @if (canEdit() && matrix.isDuplicate(row)) {
                          <button type="button" class="rsp__dup-btn" (click)="showDuplicatesOf(row)"
                                  [attr.aria-label]="'responsibility.matrixView.showDuplicates' | translate"
                                  [attr.title]="'responsibility.matrixView.showDuplicates' | translate">
                            <ds-icon name="content_copy" [size]="12" class="rsp__dup-icon" />
                          </button>
                        }
                      </td>
                      <td>
                        <ng-container *ngTemplateOutlet="rolesTpl; context: { $implicit: row }" />
                      </td>
                      <td>
                        <ng-container *ngTemplateOutlet="holdersTpl; context: { $implicit: row }" />
                      </td>
                      <td class="rsp__td-links">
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
                        } @empty { <span class="rsp__muted">—</span> }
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
            </ds-card>

            <div class="rsp__mobile">
              <!-- keep in sync with the .rsp__filter-row above -->
              <div class="rsp__filters">
                <ds-select [options]="processFilterOptions()" [clearable]="true"
                           [placeholder]="'responsibility.filters.process' | translate"
                           [help]="'fieldHelp.responsibility.filter.process' | translate"
                           [ngModel]="matrix.filterProcessId()"
                           (ngModelChange)="onFilterProcessChange($event)" />
                <ds-select [options]="positionOptions()" [clearable]="true"
                           [placeholder]="'responsibility.filters.procOwner' | translate"
                           [help]="'fieldHelp.responsibility.filter.procOwner' | translate"
                           [ngModel]="mxFilterProcOwner()"
                           (ngModelChange)="mxFilterProcOwner.set($event)" />
                <ds-select [options]="subprocessFilterOptions()" [clearable]="true"
                           [placeholder]="'responsibility.filters.subprocess' | translate"
                           [help]="'fieldHelp.responsibility.filter.subprocess' | translate"
                           [ngModel]="matrix.filterSubprocessId()"
                           (ngModelChange)="matrix.filterSubprocessId.set($event)" />
                <ds-select [options]="positionOptions()" [clearable]="true"
                           [placeholder]="'responsibility.filters.subOwner' | translate"
                           [help]="'fieldHelp.responsibility.filter.subOwner' | translate"
                           [ngModel]="mxFilterSubOwner()"
                           (ngModelChange)="mxFilterSubOwner.set($event)" />
                <ds-input type="search" size="sm"
                          [placeholder]="'responsibility.filters.task' | translate"
                          [ngModel]="matrix.filterTask()" (ngModelChange)="matrix.filterTask.set($event)" />
                <ds-select [options]="positionOptions()" [clearable]="true"
                           [placeholder]="'responsibility.filters.position' | translate"
                           [help]="'fieldHelp.responsibility.filter.position' | translate"
                           [ngModel]="matrix.filterPositionUnit()"
                           (ngModelChange)="matrix.filterPositionUnit.set($event)" />
                <ds-input type="search" size="sm"
                          [placeholder]="'responsibility.filters.employee' | translate"
                          [help]="'fieldHelp.responsibility.filter.employee' | translate"
                          [ngModel]="mxFilterEmployee()" (ngModelChange)="mxFilterEmployee.set($event)" />
                <label class="rsp__check" [dsFieldHelp]="'fieldHelp.responsibility.filter.mine' | translate">
                  <input type="checkbox" [checked]="mxFilterMine()"
                         (change)="setMine(!mxFilterMine())" />
                  <span>{{ 'responsibility.filters.mine' | translate }}<ds-help-tip /></span>
                </label>
                <ds-input type="search" size="sm"
                          [placeholder]="'responsibility.filters.links' | translate"
                          [help]="'fieldHelp.responsibility.filter.links' | translate"
                          [ngModel]="mxFilterLinks()" (ngModelChange)="mxFilterLinks.set($event)" />
                @if (matrixFiltersActive()) {
                  <ds-button variant="ghost" size="sm" (click)="clearMatrixFilters()">
                    <ds-icon ds-button-leading name="filter_alt_off" [size]="16" />
                    {{ 'responsibility.filters.clear' | translate }}
                  </ds-button>
                }
              </div>
              @for (row of visibleRows(); track row.id) {
                <ds-card padding="md" [class.rsp__tr--unlinked]="isRowUnlinked(row)">
                  <div class="rsp__card-head">
                    <span class="rsp__cell-task">
                      {{ row.task }}
                      @if (canEdit() && matrix.isDuplicate(row)) {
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
                      <span [class.rsp__text--unlinked]="!!row.processName && !row.processId">{{ row.processName || '—' }}</span>
                      @if (nodeOwnerLabel(row.processId); as o) {
                        <div class="rsp__cell-owner">{{ o }}</div>
                      }
                    </dd>
                    <dt>{{ 'responsibility.matrixView.col.subprocess' | translate }}</dt>
                    <dd>
                      <span [class.rsp__text--unlinked]="!!row.subprocessName && !row.subprocessId">{{ row.subprocessName || '—' }}</span>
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
                        @for (l of rowLinks(row); track $index) {
                          @if (l.docId) {
                            <a class="rsp__link rsp__link--doc" [routerLink]="['/wiki/doc', l.docId]">
                              <ds-icon name="menu_book" [size]="12" /><span class="rsp__link-label">{{ l.label }}</span>
                            </a>
                          } @else if (l.url) {
                            <a class="rsp__link" [href]="l.url" target="_blank" rel="noopener">{{ l.label }}</a>
                          } @else {
                            <div class="rsp__link-plain">{{ l.label }}</div>
                          }
                        }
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
          </ds-section>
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
      <ds-modal [open]="nodeModal() !== null" [confirmClose]="nodeModalDirty()" (closed)="nodeModal.set(null)"
                [ariaLabel]="'responsibility.editor.editTitle' | translate">
        @if (nodeModal(); as node) {
          <div class="ds-modal__header">
            <h2 class="ds-h3">
              {{ 'responsibility.editor.editTitle' | translate }}
              — {{ ('respImport.kind.' + node.kind) | translate }}
              <span class="rsp__modal-ctx">{{ node.name }}</span>
            </h2>
          </div>
          <div class="ds-modal__body rsp__modal-body">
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
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="nodeModal.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving()" (click)="saveNode()">{{ 'responsibility.editor.save' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Table node modal: create (kind + name) / rename ══════════ -->
      <ds-modal [open]="tableModal() !== null" [confirmClose]="tableModalDirty()" (closed)="tableModal.set(null)"
                [ariaLabel]="('responsibility.table.' + (tableModal()?.mode === 'rename' ? 'renameTitle' : 'createTitle')) | translate">
        @if (tableModal(); as tm) {
          <div class="ds-modal__header">
            <h2 class="ds-h3">{{ ('responsibility.table.' + (tm.mode === 'rename' ? 'renameTitle' : 'createTitle')) | translate }}</h2>
          </div>
          <div class="ds-modal__body rsp__modal-body">
            @if (tm.mode === 'create') {
              <div class="rsp__modal-field" [dsFieldHelp]="'fieldHelp.responsibility.kind' | translate">
                <span class="ds-caption">{{ 'responsibility.table.colKind' | translate }}<ds-help-tip /></span>
                <ds-select [options]="kindOptions()"
                           [ngModel]="tableKind()" (ngModelChange)="tableKind.set($event)" />
              </div>
            }
            <ds-input [label]="'responsibility.editor.name' | translate"
                      [help]="'fieldHelp.responsibility.nodeName' | translate"
                      [autofocus]="true"
                      [invalid]="nodeSaveTried() && !nodeName().trim()"
                      [ngModel]="nodeName()" (ngModelChange)="nodeName.set($event)" />
          </div>
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="tableModal.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving()" (click)="saveTableNode()">{{ 'responsibility.editor.save' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Attach modal: place an existing node under a parent ══════════ -->
      <ds-modal [open]="attachState() !== null" size="sm" [confirmClose]="attachDirty()" (closed)="attachState.set(null)"
                [ariaLabel]="('responsibility.editor.' + (attachState()?.kind === 'process' ? 'attachProcess' : 'attachSubprocess')) | translate">
        @if (attachState(); as at) {
          <div class="ds-modal__header">
            <h2 class="ds-h3">
              {{ ('responsibility.editor.' + (at.kind === 'process' ? 'attachProcess' : 'attachSubprocess')) | translate }}
              <span class="rsp__modal-ctx">{{ catalog.byId().get(at.parentId)?.name }}</span>
            </h2>
          </div>
          <div class="ds-modal__body rsp__modal-body">
            @if (attachOptions().length > 0) {
              <ds-select [options]="attachOptions()"
                         [placeholder]="'responsibility.editor.pickNode' | translate"
                         [help]="'fieldHelp.responsibility.attachNode' | translate"
                         [ngModel]="attachNodeId()" (ngModelChange)="attachNodeId.set($event)" />
            } @else {
              <p class="rsp__muted">{{ 'responsibility.editor.noneToAttach' | translate }}</p>
            }
          </div>
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="attachState.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving() || !attachNodeId()"
                       [disabledReason]="!attachNodeId() ? ('disabledReason.pickNodeFirst' | translate) : null" (click)="confirmAttach()">
              {{ 'responsibility.editor.save' | translate }}
            </ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Detach confirm ══════════ -->
      <ds-modal [open]="detachState() !== null" size="sm" (closed)="detachState.set(null)"
                [ariaLabel]="'responsibility.editor.detachTitle' | translate">
        @if (detachState(); as dt) {
          <div class="ds-modal__header"><h2 class="ds-h3">{{ 'responsibility.editor.detachTitle' | translate }}</h2></div>
          <div class="ds-modal__body">
            <p>{{ 'responsibility.editor.detachBody' | translate: { name: dt.node.name, parent: catalog.byId().get(dt.parentId)?.name ?? '' } }}</p>
          </div>
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="detachState.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="danger" [disabled]="saving()" (click)="confirmDetach()">{{ 'responsibility.editor.detach' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Node delete confirm ══════════ -->
      <ds-modal [open]="deleteTarget() !== null" size="sm" (closed)="deleteTarget.set(null)"
                [ariaLabel]="'responsibility.editor.deleteTitle' | translate">
        @if (deleteTarget(); as node) {
          <div class="ds-modal__header"><h2 class="ds-h3">{{ 'responsibility.editor.deleteTitle' | translate }}</h2></div>
          <div class="ds-modal__body">
            <p>{{ 'responsibility.editor.deleteBody' | translate: { name: node.name } }}</p>
            @if (referencingRows(node.id) > 0) {
              <p class="rsp__warn-text">{{ 'responsibility.editor.deleteBodyRows' | translate: { count: referencingRows(node.id) } }}</p>
            }
          </div>
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="deleteTarget.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="danger" [disabled]="saving()" (click)="confirmDelete()">{{ 'responsibility.actions.delete' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Matrix row modal ══════════ -->
      <ds-modal [open]="rowModalOpen()" size="lg" [confirmClose]="rowModalDirty()" (closed)="rowModalOpen.set(false)"
                [ariaLabel]="(editingRow() ? 'responsibility.matrixView.editTitle' : 'responsibility.matrixView.addTitle') | translate">
        @if (rowModalOpen()) {
          <div class="ds-modal__header">
            <h2 class="ds-h3">{{ (editingRow() ? 'responsibility.matrixView.editTitle' : 'responsibility.matrixView.addTitle') | translate }}</h2>
          </div>
          <div class="ds-modal__body rsp__modal-body">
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
                <ds-select [options]="createSubprocessOptions()"
                           [disabled]="createProcessIds().length === 0"
                           [dsTooltip]="createProcessIds().length === 0 ? ('disabledReason.pickProcessFirst' | translate) : null"
                           [placeholder]="'responsibility.matrixView.pickSubprocess' | translate"
                           [ngModel]="createSubprocessId()" (ngModelChange)="createSubprocessId.set($event)" />
                @if (createProcessIds().length === 0) {
                  <span class="rsp__muted rsp__raw-note">{{ 'responsibility.matrixView.addProcessFirst' | translate }}</span>
                } @else if (createIntersectionEmpty()) {
                  <span class="rsp__warn-text">{{ 'responsibility.matrixView.noCommonSubprocess' | translate }}</span>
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
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="rowModalOpen.set(false)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving() || (!editingRow() && createIntersectionEmpty())"
                       [disabledReason]="(!editingRow() && createIntersectionEmpty()) ? ('disabledReason.noCommonSubprocess' | translate) : null"
                       (click)="saveRow()">{{ 'responsibility.editor.save' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Row delete confirm ══════════ -->
      <ds-modal [open]="deleteRowTarget() !== null" size="sm" (closed)="deleteRowTarget.set(null)"
                [ariaLabel]="'responsibility.editor.deleteTitle' | translate">
        @if (deleteRowTarget(); as row) {
          <div class="ds-modal__header"><h2 class="ds-h3">{{ 'responsibility.editor.deleteTitle' | translate }}</h2></div>
          <div class="ds-modal__body">
            <p>{{ 'responsibility.editor.deleteRowBody' | translate: { task: row.task } }}</p>
          </div>
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="deleteRowTarget.set(null)">{{ 'responsibility.editor.cancel' | translate }}</ds-button>
            <ds-button variant="danger" [disabled]="saving()" (click)="confirmDeleteRow()">{{ 'responsibility.actions.delete' | translate }}</ds-button>
          </div>
        }
      </ds-modal>

      <!-- ══════════ Relink fan-out prompt ══════════ -->
      <ds-modal [open]="relinkPrompt() !== null" size="sm" (closed)="relinkPrompt.set(null)"
                [ariaLabel]="'responsibility.editor.relink.title' | translate">
        @if (relinkPrompt(); as offers) {
          <div class="ds-modal__header"><h2 class="ds-h3">{{ 'responsibility.editor.relink.title' | translate }}</h2></div>
          <div class="ds-modal__body">
            @for (o of offers; track o.field) {
              <p>{{ 'responsibility.editor.relink.' + o.field | translate: { count: o.count, value: o.value } }}</p>
            }
          </div>
          <div class="ds-modal__footer">
            <ds-button variant="ghost" (click)="backToEdit()">{{ 'responsibility.editor.relink.backToEdit' | translate }}</ds-button>
            <ds-button variant="ghost" (click)="relinkPrompt.set(null)">{{ 'responsibility.editor.relink.onlyThis' | translate }}</ds-button>
            <ds-button variant="primary" [disabled]="saving()" (click)="applyRelink()">{{ 'responsibility.editor.relink.alsoOthers' | translate }}</ds-button>
          </div>
        }
      </ds-modal>
    </div>
  `,
  styles: [`
    .rsp {
      padding: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 1.5rem;
      max-width: 1200px;
      margin: 0 auto;
      width: 100%;
    }
    @media (min-width: 768px) { .rsp { padding: 2rem; } }

    .rsp__head { display: flex; align-items: center; justify-content: space-between; gap: 0.75rem; }
    .rsp__title { margin: 0.125rem 0 0; }
    .rsp__controls {
      display: flex;
      flex-shrink: 0;
      gap: 0.5rem;
      align-items: center;
    }
    .rsp__filter { max-width: 28rem; }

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
    .rsp__toolbar { display: flex; justify-content: flex-end; margin-bottom: 0.75rem; }
    .rsp__tabs { display: flex; }
    .rsp__option-row { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
    .rsp__unattached { margin-top: 0.75rem; }
    .rsp__unattached .rsp__subs { margin-top: 0.5rem; gap: 0.5rem; }
    /* Each unattached entry (name + kind + edit) reads as one unit — bare
       chips in a row blur into a single undifferentiated strip. */
    .rsp__unattached .rsp__sub {
      gap: 0.375rem;
      padding: 0.25rem 0.5rem;
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
    }
    .rsp__toolbar--wrap {
      justify-content: flex-start; align-items: center; gap: 0.75rem; flex-wrap: wrap;
    }
    .rsp__check { display: flex; align-items: center; gap: 0.375rem; cursor: pointer; }
    .rsp__badge {
      display: inline-flex; align-items: center; justify-content: center;
      min-width: 1.375rem; padding: 0.0625rem 0.375rem;
      border-radius: 999px; font-size: 0.6875rem;
      background: var(--priority-high-bg); color: var(--priority-high-fg);
    }
    .rsp__muted { color: var(--text-muted); }

    .rsp__list { display: flex; flex-direction: column; gap: 0.5rem; }

    .rsp__macro { overflow: hidden; }
    .rsp__macro-head {
      display: flex;
      align-items: center;
      flex-wrap: wrap;
      gap: 0.25rem 0.625rem;
      padding: 0.375rem 0.875rem 0.375rem 0;
    }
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
    .rsp__icon-btn--xs { padding: 0.125rem; }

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
    .rsp__sub { display: inline-flex; align-items: center; gap: 0.125rem; }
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
    .rsp__mobile { display: flex; flex-direction: column; gap: 0.75rem; }
    .rsp__desktop-only { display: none; }
    /* Fixed layout: the filter-row controls would otherwise inflate the
       auto-layout min width and push the actions column past the card edge.
       Column widths come from the header row; task absorbs the remainder. */
    .rsp__table { width: 100%; border-collapse: collapse; font-size: 0.8125rem; table-layout: fixed; }
    .rsp__table--matrix { min-width: 56rem; }
    .rsp__table th, .rsp__table td {
      text-align: left; padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: top;
      overflow-wrap: break-word;
    }
    .rsp__table tbody tr:last-child > * { border-bottom: none; }
    .rsp__table th { color: var(--text-secondary); font-weight: 600; }
    .rsp__filter-row th { padding: 0.25rem 0.5rem 0.625rem; background: var(--surface-sunken); }
    .rsp__filter-row .rsp__check { font-weight: 400; font-size: 0.75rem; }
    .rsp__filter-row ds-input, .rsp__filter-row ds-select { display: block; width: 100%; }
    .rsp__filter-stack { display: flex; flex-direction: column; gap: 0.25rem; }
    .rsp__filters { display: flex; flex-direction: column; gap: 0.5rem; }
    .rsp__th-kind { width: 11rem; }
    .rsp__th-proc { width: 13%; }
    .rsp__th-sub { width: 13%; }
    .rsp__th-pos { width: 12%; }
    .rsp__th-emp { width: 13%; }
    .rsp__th-links { width: 11%; }
    .rsp__th-actions { width: 5rem; }
    /* Slimmer padding: two icon buttons must fit the fixed-width column. */
    .rsp__th-actions, .rsp__td-actions { padding-left: 0.375rem; padding-right: 0.375rem; }
    .rsp__td-actions { white-space: nowrap; }
    .rsp__tr--unlinked { box-shadow: inset 3px 0 0 var(--priority-high-fg); }    .rsp__cell-macro { color: var(--text-primary); }
    .rsp__cell-sub { color: var(--text-secondary); font-size: 0.75rem; }
    .rsp__cell-owner { color: var(--text-muted); font-size: 0.75rem; margin-top: 0.125rem; }
    .rsp__cell-task { font-weight: 500; }
    .rsp__dup-icon { color: var(--priority-medium-fg); vertical-align: middle; }
    .rsp__dup-btn {
      display: inline-flex; align-items: center; justify-content: center;
      padding: 0.125rem; margin-left: 0.125rem; border: none; background: transparent;
      border-radius: var(--radius-sm); cursor: pointer; vertical-align: middle;
    }
    .rsp__dup-btn:hover { background: var(--surface-sunken); }
    .rsp__td-links { max-width: 16rem; }
    .rsp__link, .rsp__link-plain {
      display: block; max-width: 100%; overflow: hidden;
      text-overflow: ellipsis; white-space: nowrap; font-size: 0.8125rem;
    }
    .rsp__link { color: var(--accent); text-decoration: none; }
    .rsp__link:hover { text-decoration: underline; }
    .rsp__link--doc {
      display: flex;
      align-items: center;
      gap: 0.25rem;
    }
    .rsp__link--doc ds-icon { flex: none; }
    /* text-overflow does not apply to flex items — the label needs its own
       ellipsizing box inside the icon+label row. */
    .rsp__link-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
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
      display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem; margin: 0;
    }
    .rsp__dl dt { color: var(--text-secondary); font-size: 0.75rem; }
    .rsp__dl dd { margin: 0; font-size: 0.8125rem; }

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
      /* overflow-x: the filter-row controls give the matrix table a wide
         min-content — scroll inside the card, never the page. */
      .rsp__desktop { display: block; overflow-x: auto; }
      .rsp__mobile { display: none; }
      .rsp__desktop-only { display: flex; }
      .rsp__modal-grid { grid-template-columns: 1fr 1fr; }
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
  private readonly opened = signal<Set<string>>(new Set());

  readonly viewOptions = computed<DsSegOption[]>(() => [
    { value: 'processes', label: this.translate.instant('responsibility.view.processes'), icon: 'account_tree' },
    { value: 'matrix', label: this.translate.instant('responsibility.view.matrix'), icon: 'grid_on' },
  ]);

  readonly procTabOptions = computed<DsSegOption[]>(() => [
    { value: 'tree', label: this.translate.instant('responsibility.tabs.tree'), icon: 'account_tree' },
    { value: 'table', label: this.translate.instant('responsibility.tabs.table'), icon: 'table_rows' },
  ]);

  setView(v: string): void { this.navigateView({ view: v as RespViewState['view'] }); }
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

  readonly kindOptions = computed<DsSelectOption[]>(() => [
    { value: 'macro', label: this.translate.instant('respImport.kind.macro') },
    { value: 'process', label: this.translate.instant('respImport.kind.process') },
    { value: 'subprocess', label: this.translate.instant('respImport.kind.subprocess') },
  ]);

  // ── per-column filters ─────────────────────────────────
  // Catalog table (component-local, like tableNodes itself).
  readonly catFilterName = signal('');
  readonly catFilterKind = signal('');
  // Matrix columns whose match runs on resolved display labels or the
  // session — they need user/document lookups, so they stay out of
  // RespMatrixStore (which owns the id/text filters: process, subprocess,
  // position unit, task).
  readonly mxFilterEmployee = signal('');
  readonly mxFilterMine = computed(() => this.viewState().mine);
  readonly mxFilterLinks = signal('');
  // Owner filters match the catalog node's owner position (by unit id).
  readonly mxFilterProcOwner = signal('');
  readonly mxFilterSubOwner = signal('');

  readonly catFiltersActive = computed(() => !!(this.catFilterName().trim() || this.catFilterKind()));

  readonly matrixFiltersActive = computed(() => !!(
    this.matrix.filterProcessId() || this.matrix.filterSubprocessId()
    || this.matrix.filterPositionUnit() || this.matrix.filterTask().trim()
    || this.mxFilterEmployee().trim() || this.mxFilterMine() || this.mxFilterLinks().trim()
    || this.mxFilterProcOwner() || this.mxFilterSubOwner()
  ));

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

  clearCatFilters(): void {
    this.catFilterName.set('');
    this.catFilterKind.set('');
  }

  clearMatrixFilters(): void {
    this.matrix.filterProcessId.set('');
    this.matrix.filterSubprocessId.set('');
    this.matrix.filterPositionUnit.set('');
    this.matrix.filterTask.set('');
    this.mxFilterEmployee.set('');
    this.setMine(false);
    this.mxFilterLinks.set('');
    this.mxFilterProcOwner.set('');
    this.mxFilterSubOwner.set('');
  }

  /** Empty-slot escape hatch: everything that can hide a matrix row, including
   *  the header search and the data-quality toggles. */
  clearAllMatrixFilters(): void {
    this.clearMatrixFilters();
    this.query.set('');
    this.matrix.filterUnlinkedOnly.set(false);
    this.matrix.filterDuplicatesOnly.set(false);
  }

  /** The dup badge narrows the table to this task's copies: duplicates-only
   *  plus a task filter shows exactly the repeated rows side by side. */
  showDuplicatesOf(row: MatrixRow): void {
    this.matrix.filterDuplicatesOnly.set(true);
    this.matrix.filterTask.set(row.task);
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
    const q = this.query().trim().toLowerCase();
    const nameQ = this.catFilterName().trim().toLowerCase();
    const kind = this.catFilterKind();
    const rank: Record<string, number> = { macro: 0, process: 1, subprocess: 2 };
    return this.catalog.nodes()
      .filter((n) => !q || n.name.toLowerCase().includes(q))
      .filter((n) => !nameQ || n.name.toLowerCase().includes(nameQ))
      .filter((n) => !kind || n.kind === kind)
      .sort((a, b) => (rank[a.kind] - rank[b.kind]) || a.name.localeCompare(b.name));
  });

  /** Tree tab: parentless processes/subprocesses — invisible in the tree
   *  cards, so they get their own section with an edit shortcut. */
  readonly unattachedNodes = computed<CatalogNode[]>(() =>
    this.catalog.nodes().filter((n) => n.kind !== 'macro' && nodeParents(n).length === 0)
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
    return tm.mode === 'create' ? !!name : name !== tm.node?.name;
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
  readonly visibleCatalogMacros = computed(() => {
    const q = this.query().trim().toLowerCase();
    const macros = this.catalog.macros();
    if (!q) return macros;
    return macros.filter((m) => {
      if (m.name.toLowerCase().includes(q)) return true;
      if (this.ownerLabel(m.owner).toLowerCase().includes(q)) return true;
      return this.catalog.childrenOf(m.id).some((p) =>
        p.name.toLowerCase().includes(q) || this.ownerLabel(p.owner).toLowerCase().includes(q)
      );
    });
  });

  filterCatalogProcesses(macroId: string): CatalogNode[] {
    const q = this.query().trim().toLowerCase();
    const list = this.catalog.childrenOf(macroId);
    if (!q) return list;
    return list.filter((p) =>
      p.name.toLowerCase().includes(q) || this.ownerLabel(p.owner).toLowerCase().includes(q)
    );
  }

  readonly visibleRows = computed<MatrixRow[]>(() => {
    const q = this.query().trim().toLowerCase();
    let rows = this.matrix.filtered();
    if (q) {
      rows = rows.filter((r) =>
        r.task.toLowerCase().includes(q)
        || r.processName.toLowerCase().includes(q)
        || (r.subprocessName ?? '').toLowerCase().includes(q)
        || rowPositions(r).some((p) => this.positionLabel(p).toLowerCase().includes(q))
        || (r.autoEmployees ?? []).some((a) => (a.name || a.email).toLowerCase().includes(q))
      );
    }
    if (this.mxFilterMine()) {
      const me = (this.session.user()?.email ?? '').toLowerCase();
      rows = rows.filter((r) => !!me && (r.autoEmployees ?? []).some((a) => a.email.toLowerCase() === me));
    }
    const empQ = this.mxFilterEmployee().trim().toLowerCase();
    if (empQ) {
      rows = rows.filter((r) =>
        (r.autoEmployees ?? []).some((a) => (a.name || a.email).toLowerCase().includes(empQ)));
    }
    const linkQ = this.mxFilterLinks().trim().toLowerCase();
    if (linkQ) {
      // rowLinks parses every entry per row — the priciest match here, fine
      // at current matrix sizes.
      rows = rows.filter((r) => this.rowLinks(r).some((l) =>
        l.label.toLowerCase().includes(linkQ) || (l.url ?? '').toLowerCase().includes(linkQ)));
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
      const unit = this.org.units().find((u) => u.id === ref.unitId);
      if (unit) return unit.name;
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

  /** While a search query is active every visible macro is expanded — the
   *  match is usually a process inside, and a collapsed row would hide it. */
  isOpen(id: string): boolean {
    return this.query().trim().length > 0 || this.opened().has(id);
  }

  toggle(id: string): void {
    const next = new Set(this.opened());
    if (next.has(id)) next.delete(id); else next.add(id);
    this.opened.set(next);
  }

  // ── table tab: node CRUD ───────────────────────────────

  openTableCreate(): void {
    this.tableModal.set({ mode: 'create' });
    this.tableKind.set('macro');
    this.nodeName.set('');
    this.nodeSaveTried.set(false);
  }

  openTableRename(node: CatalogNode): void {
    this.tableModal.set({ mode: 'rename', node });
    this.nodeName.set(node.name);
    this.nodeSaveTried.set(false);
  }

  saveTableNode(): void {
    const tm = this.tableModal();
    if (!tm) return;
    this.nodeSaveTried.set(true);
    const name = this.nodeName().trim();
    if (!name) return;
    this.saving.set(true);
    const done = () => {
      this.saving.set(false);
      this.tableModal.set(null);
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
      this.catalog.patch(tm.node.id, { name, owner: tm.node.owner }).subscribe({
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
    const node = this.nodeModal();
    if (!node) return;
    const owner: PositionRef = {
      raw: node.owner?.raw || undefined,
      unitId: this.nodeOwnerUnit() || undefined,
    };
    const patch = node.kind === 'macro'
      ? { owner }
      : { owner, parentIds: this.nodeParentIds() };
    this.saving.set(true);
    this.catalog.patch(node.id, patch).subscribe({
      next: () => {
        this.saving.set(false);
        this.nodeModal.set(null);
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
    this.attachState.set({ kind, parentId });
    this.attachNodeId.set('');
  }

  confirmAttach(): void {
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
    const dt = this.detachState();
    if (!dt) return;
    this.saving.set(true);
    const parents = nodeParents(dt.node).filter((p) => p !== dt.parentId);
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
    this.rowSaveTried.set(true);
    const task = this.rowTask().trim();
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
    return !id && !!raw && !!prevRaw && normTask(raw) === normTask(prevRaw);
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
    const offers = this.relinkPrompt();
    this.relinkPrompt.set(null);
    const id = offers?.[0]?.excludeId;
    const row = id ? this.matrix.rows().find((r) => r.id === id) : undefined;
    if (row) this.openRowModal(row);
  }

  applyRelink(): void {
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

function splitLines(s: string): string[] {
  return s.split('\n').map((x) => x.trim()).filter(Boolean);
}
