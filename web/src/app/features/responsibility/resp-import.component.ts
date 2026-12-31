import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, OnInit, afterNextRender, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Subscription, concatMap, from, last } from 'rxjs';

import { ApiService } from '../../core/api.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { OrgStore } from '../../state/org.store';
import { ProcessCatalogStore } from '../../state/process-catalog.store';
import { RespMatrixStore } from '../../state/resp-matrix.store';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

import {
  COMMIT_CHUNK_ROWS, CatalogPreview, CatalogPreviewNode, Corrections,
  CreateNodeDraft, ImportMode, MatchCell, MatrixPreview, MatrixPreviewRow,
  MissingNodeMode, NodeEdits, SKIP_MATCH, applyNodeEdits,
  buildCatalogCommit, buildMatrixCommit, catalogCellRefs, catalogNodeTarget,
  cellId, cellUnresolved, corrKey, deriveCreateNodes, matrixCellRefs,
  nodeNeedsAttention, propagateCorrection, rowNeedsAttention,
  splitCatalogCommit, splitMatrixCommit, toggleCatalogNode
} from './resp-import.logic';

const PAGE_SIZE = 50;

type Entity = 'catalog' | 'matrix';

interface CommitSummary {
  inserted: number;
  updated: number;
  deleted: number;
  relinked?: number;
  nodesCreated?: number;
  unlinked?: number;
  folded?: number;
  keptGraphBacked?: number;
}

/**
 * Import wizard for the process catalog and the responsibility matrix.
 * Upload a CSV/XLSX export → server parses and matches every role cell
 * against 1C positions → the preview
 * shows file value next to matched value, red where nothing resolved, with
 * a searchable dropdown to correct → commit imports exactly the selected
 * rows. Unresolved cells never block — they import as plain text, flagged
 * for later fixing on the responsibility screen.
 */
@Component({
  selector: 'op-resp-import',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet, FormsModule, TranslateModule,
    CardComponent, SectionComponent, ButtonComponent, IconComponent,
    PageComponent, BadgeComponent, InputComponent, SegComponent, SelectComponent,
    FieldHelpDirective, HelpTipComponent
  ],
  template: `
    <ds-page [heading]="'respImport.title' | translate"
             [back]="{ label: 'nav.responsibility' | translate, link: '/responsibility' }">
      <p class="ri__lede">{{ 'respImport.lede' | translate }}</p>

      <ds-section class="ri__source" [heading]="'respImport.source.heading' | translate"
                  [eyebrow]="'respImport.source.eyebrow' | translate">
        <ds-card padding="lg">
          <div class="ri__form" [attr.inert]="committing() ? '' : null">
            <div class="ri__entity">
              <ds-seg [manual]="true" [inline]="true" [options]="entityOptions()" [value]="entity()" (change)="setEntity($event)" />
              <ds-help-tip [text]="'fieldHelp.respImport.entity' | translate" />
            </div>
            @if (entity() === 'matrix' && !catalog.loading() && !catalog.error() && catalog.nodes().length === 0) {
              <div class="ri__hint">
                <ds-icon name="info" [size]="16" />
                <span>{{ 'respImport.catalogFirstHint' | translate }}</span>
              </div>
            }
            @if (catalog.loading() || positionsState() === 'loading') {
              <span role="status">{{ 'respImport.referencesLoading' | translate }}</span>
            }
            @if (catalog.error() && !catalog.loading()) {
              <div class="ri__hint" role="alert">{{ 'respImport.catalogError' | translate }}
                <ds-button variant="secondary" (click)="catalog.reload()">{{ 'common.retry' | translate }}</ds-button>
              </div>
            }
            @if (positionsState() === 'error') {
              <div class="ri__hint" role="alert">{{ 'respImport.positionsError' | translate }}
                <ds-button variant="secondary" (click)="loadPositions()">{{ 'common.retry' | translate }}</ds-button>
              </div>
            }
            <div class="ri__file">
              <input #fileInput type="file" class="ri__file-input" accept=".csv,.xlsx"
                     [attr.aria-label]="'respImport.chooseFile' | translate"
                     (change)="onFile($event)" />
              <ds-button variant="secondary" (click)="fileInput.click()">
                <ds-icon ds-button-leading name="attach_file" [size]="18" />
                {{ 'respImport.chooseFile' | translate }}
              </ds-button>
              <ds-help-tip [text]="'fieldHelp.respImport.file' | translate" />
              @if (file(); as f) { <span class="ri__file-name">{{ f.name }}</span> }
            </div>
            <div class="ri__actions">
              <ds-button variant="primary" [disabled]="!file() || loading() || committing()"
                     [disabledReason]="!file() ? ('disabledReason.fileRequired' | translate) : null" (click)="runPreview()">
                <ds-icon ds-button-leading name="search" [size]="18" />
                {{ 'respImport.actions.preview' | translate }}
              </ds-button>
            </div>
          </div>
        </ds-card>
      </ds-section>

      @if (loading()) {
        <ds-card padding="lg">
          <div class="ri__center" role="status">
            <ds-icon name="hourglass_top" [size]="32" />
            <span>{{ 'respImport.loading' | translate }}</span>
          </div>
        </ds-card>
      }

      @if (summary(); as sum) {
        <ds-section [heading]="'respImport.result.heading' | translate">
          <ds-card padding="lg">
            <p class="ri__file-name" role="status">{{ ('respImport.entity.' + entity()) | translate }} · {{ file()?.name }}</p>
            <div class="ds-stats ri__stats">
              @if (sum.folded) {
                <div class="ri__stat"><span class="ds-metric">{{ sum.folded }}</span><span class="ds-caption">{{ 'respImport.result.folded' | translate }}</span></div>
              }
              @if (sum.keptGraphBacked) {
                <div class="ri__stat"><span class="ds-metric">{{ sum.keptGraphBacked }}</span><span class="ds-caption">{{ 'respImport.result.kept' | translate }}</span></div>
              }
              <div class="ri__stat">
                <span class="ds-metric ds-tabular">{{ sum.inserted }}</span>
                <span class="ds-caption">{{ 'respImport.result.inserted' | translate }}</span>
              </div>
              <div class="ri__stat">
                <span class="ds-metric ds-tabular">{{ sum.updated }}</span>
                <span class="ds-caption">{{ 'respImport.result.updated' | translate }}</span>
              </div>
              <div class="ri__stat">
                <span class="ds-metric ds-tabular">{{ sum.deleted }}</span>
                <span class="ds-caption">{{ 'respImport.result.deleted' | translate }}</span>
              </div>
              @if (sum.nodesCreated !== undefined) {
                <div class="ri__stat">
                  <span class="ds-metric ds-tabular">{{ sum.nodesCreated }}</span>
                  <span class="ds-caption">{{ 'respImport.result.nodesCreated' | translate }}</span>
                </div>
              }
              @if (sum.relinked !== undefined) {
                <div class="ri__stat">
                  <span class="ds-metric ds-tabular">{{ sum.relinked }}</span>
                  <span class="ds-caption">{{ 'respImport.result.relinked' | translate }}</span>
                </div>
              }
              @if (sum.unlinked) {
                <div class="ri__stat ri__stat--warn">
                  <span class="ds-metric ds-tabular">{{ sum.unlinked }}</span>
                  <span class="ds-caption">{{ 'respImport.result.unlinked' | translate }}</span>
                </div>
              }
            </div>
          </ds-card>
        </ds-section>
      }

      <div [attr.inert]="loading() || committing() ? '' : null">
      @if (matrixPreview(); as pv) {
        <ds-section [heading]="'respImport.preview.heading' | translate">
          <div class="ds-stats ri__stats">
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.total }}</span><span class="ds-caption">{{ 'respImport.stats.total' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.matched }}</span><span class="ds-caption">{{ 'respImport.stats.matched' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.fuzzy }}</span><span class="ds-caption">{{ 'respImport.stats.fuzzy' | translate }}</span></div>
            <div class="ri__stat" [class.ri__stat--warn]="pv.stats.unmatched > 0"><span class="ds-metric ds-tabular">{{ pv.stats.unmatched }}</span><span class="ds-caption">{{ 'respImport.stats.unmatched' | translate }}</span></div>
          </div>

          <ds-card padding="md">
            <div class="ri__options">
              <div class="ri__option-group">
                <span class="ds-caption">{{ 'respImport.mode.label' | translate }}</span>
                <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.mode.matrix.merge' | translate">
                  <input type="radio" name="mode" value="merge" [checked]="mode() === 'merge'" (change)="mode.set('merge')" />
                  <span>{{ 'respImport.mode.merge' | translate }}<ds-help-tip /></span>
                </label>
                <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.mode.matrix.replace' | translate">
                  <input type="radio" name="mode" value="replace" [checked]="mode() === 'replace'" (change)="mode.set('replace')" />
                  <span>{{ 'respImport.mode.replace' | translate }}<ds-help-tip /></span>
                </label>
                <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.mode.matrix.wipe' | translate">
                  <input type="radio" name="mode" value="wipe" [checked]="mode() === 'wipe'" (change)="mode.set('wipe')" />
                  <span>{{ 'respImport.mode.wipe' | translate }}<ds-help-tip /></span>
                </label>
                @if (mode() === 'replace') {
                  <span class="ri__warn-text">{{ 'respImport.mode.replaceWarning' | translate }}</span>
                } @else if (mode() === 'wipe') {
                  <span class="ri__warn-text">{{ 'respImport.mode.wipeWarning' | translate }}</span>
                }
              </div>
              @if (createDrafts().length > 0 || missing() === 'autoCreate') {
                <div class="ri__option-group">
                  <span class="ds-caption">{{ 'respImport.missingNodes.label' | translate }}</span>
                  <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.missingNodes.unlinked' | translate">
                    <input type="radio" name="missing" value="unlinked" [checked]="missing() === 'unlinked'" (change)="missing.set('unlinked')" />
                    <span>{{ 'respImport.missingNodes.unlinked' | translate }}<ds-help-tip /></span>
                  </label>
                  <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.missingNodes.autoCreate' | translate">
                    <input type="radio" name="missing" value="autoCreate" [checked]="missing() === 'autoCreate'" (change)="missing.set('autoCreate')" />
                    <span>{{ 'respImport.missingNodes.autoCreate' | translate }}<ds-help-tip /></span>
                  </label>
                </div>
              }
            </div>
          </ds-card>

          @if (missing() === 'autoCreate' && createDrafts().length > 0) {
            <ds-card padding="md">
              <h3 class="ds-h3 ri__drafts-title">{{ 'respImport.missingNodes.heading' | translate }}</h3>
              <p class="ri__lede">{{ 'respImport.missingNodes.editHint' | translate }}</p>
              <div class="ri__drafts">
                @for (d of createDrafts(); track d.key) {
                  <div class="ri__draft">
                    <ds-badge variant="neutral">{{ ('respImport.kind.' + d.kind) | translate }}</ds-badge>
                    <ds-input class="ri__draft-name"
                              [placeholder]="'respImport.missingNodes.name' | translate"
                              [help]="'fieldHelp.respImport.missingNodes.name' | translate"
                              [ngModel]="d.name"
                              (ngModelChange)="editDraft(d.key, { name: $event })" />
                    @if (d.kind === 'process') {
                      <ds-select class="ri__draft-parent"
                                 [options]="macroSelectOptions()"
                                 [placeholder]="'respImport.missingNodes.pickMacro' | translate"
                                 [help]="'fieldHelp.respImport.missingNodes.macro' | translate"
                                 [invalid]="!d.parentId"
                                 [ngModel]="d.parentId"
                                 (ngModelChange)="editDraft(d.key, { parentId: $event })" />
                    }
                    <ds-select class="ri__draft-owner"
                               [options]="positionOptions()"
                               [placeholder]="'respImport.missingNodes.pickOwner' | translate"
                               [help]="'fieldHelp.respImport.missingNodes.owner' | translate"
                               [clearable]="true"
                               [ngModel]="d.ownerUnitId"
                               (ngModelChange)="editDraft(d.key, { ownerUnitId: $event })" />
                    @if (d.kind === 'process' && !d.parentId) {
                      <span class="ri__warn-text">{{ 'respImport.missingNodes.noMacroHint' | translate }}</span>
                    }
                  </div>
                }
              </div>
            </ds-card>
          }

          @if (unresolvedSelectedCount() > 0) {
            <div class="ri__banner">
              <ds-icon name="warning" [size]="18" />
              <span>{{ 'respImport.unresolvedBanner' | translate: { count: unresolvedSelectedCount() } }}</span>
            </div>
          }

          <ng-container *ngTemplateOutlet="toolbar" />
          <div class="ri__rows">
            @for (row of renderedMatrixRows(); track row.key) {
              <ds-card padding="md" [class.ri__row--off]="!selected().has(row.key)"
                       [class.ri__row--unresolved]="rowUnresolved(row)">
                <div class="ri__row-head">
                  <label class="ri__row-check">
                    <input type="checkbox" [checked]="selected().has(row.key)" (change)="toggleMatrixRow(row.key)" />
                    <span class="ri__row-task">{{ row.task }}</span>
                  </label>
                  <ds-badge [variant]="mode() !== 'wipe' && rowExisting(row) ? 'neutral' : 'success'">
                    {{ (mode() !== 'wipe' && rowExisting(row) ? 'respImport.state.update' : 'respImport.state.new') | translate }}
                  </ds-badge>
                </div>
                <div class="ri__cells">
                  @for (proc of row.processes; track $index; let pi = $index) {
                    <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.process' | translate">
                      <span class="ri__cell-label">{{ 'respImport.fields.process' | translate }}@if (row.processes.length > 1) {<span class="ds-tabular"> {{ pi + 1 }}</span>}<ds-help-tip [size]="12" /></span>
                      <ng-container *ngTemplateOutlet="matchCell; context: { cell: proc, key: row.key, field: 'process', index: pi, options: processSelectOptions() }" />
                    </div>
                  }
                  @if (row.subprocess.raw) {
                    <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.subprocess' | translate">
                      <span class="ri__cell-label">{{ 'respImport.fields.subprocess' | translate }}<ds-help-tip [size]="12" /></span>
                      <ng-container *ngTemplateOutlet="matchCell; context: { cell: row.subprocess, key: row.key, field: 'subprocess', index: 0, options: subprocessSelectOptions() }" />
                    </div>
                  }
                  @if (row.processOwner.raw) {
                    <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.processOwner' | translate">
                      <span class="ri__cell-label">{{ 'respImport.fields.processOwner' | translate }}<ds-help-tip [size]="12" /></span>
                      <ng-container *ngTemplateOutlet="matchCell; context: { cell: row.processOwner, key: row.key, field: 'processOwner', index: 0, options: positionOptions() }" />
                    </div>
                  }
                  @if (row.subprocessOwner.raw) {
                    <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.subprocessOwner' | translate">
                      <span class="ri__cell-label">{{ 'respImport.fields.subprocessOwner' | translate }}<ds-help-tip [size]="12" /></span>
                      <ng-container *ngTemplateOutlet="matchCell; context: { cell: row.subprocessOwner, key: row.key, field: 'subprocessOwner', index: 0, options: positionOptions() }" />
                    </div>
                  }
                  <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.position' | translate">
                    <span class="ri__cell-label">{{ 'respImport.fields.position' | translate }}<ds-help-tip [size]="12" /></span>
                    <ng-container *ngTemplateOutlet="matchCell; context: { cell: row.position, key: row.key, field: 'position', index: 0, options: positionOptions() }" />
                  </div>
                  @for (pos of row.extraPositions ?? []; track $index; let ei = $index) {
                    <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.extraPosition' | translate">
                      <span class="ri__cell-label">{{ 'respImport.fields.extraPosition' | translate }}<span class="ds-tabular"> {{ ei + 2 }}</span><ds-help-tip [size]="12" /></span>
                      <ng-container *ngTemplateOutlet="matchCell; context: { cell: pos, key: row.key, field: 'extraPosition', index: ei, options: positionOptions() }" />
                    </div>
                  }
                  @if ((row.tools?.length || 0) + (row.regulations?.length || 0) > 0 || row.flowchartUrl) {
                    <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.links' | translate">
                      <span class="ri__cell-label">{{ 'respImport.fields.links' | translate }}<ds-help-tip [size]="12" /></span>
                      <span class="ri__links ds-tabular">{{ (row.tools?.length || 0) + (row.regulations?.length || 0) + (row.flowchartUrl ? 1 : 0) }}</span>
                    </div>
                  }
                </div>
              </ds-card>
            } @empty {
              <p class="ri__muted ri__empty">{{ 'respImport.filter.allClear' | translate }}</p>
            }
          </div>
          <ng-container *ngTemplateOutlet="pager" />

        </ds-section>
      }

      @if (catalogPreview(); as pv) {
        <ds-section [heading]="'respImport.preview.heading' | translate">
          <div class="ds-stats ri__stats">
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.total }}</span><span class="ds-caption">{{ 'respImport.stats.total' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.matched }}</span><span class="ds-caption">{{ 'respImport.stats.matched' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.fuzzy }}</span><span class="ds-caption">{{ 'respImport.stats.fuzzy' | translate }}</span></div>
            <div class="ri__stat" [class.ri__stat--warn]="pv.stats.unmatched > 0"><span class="ds-metric ds-tabular">{{ pv.stats.unmatched }}</span><span class="ds-caption">{{ 'respImport.stats.unmatched' | translate }}</span></div>
          </div>

          <ds-card padding="md">
            <div class="ri__options">
              <div class="ri__option-group">
                <span class="ds-caption">{{ 'respImport.mode.label' | translate }}</span>
                <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.mode.catalog.merge' | translate">
                  <input type="radio" name="cmode" value="merge" [checked]="mode() === 'merge'" (change)="mode.set('merge')" />
                  <span>{{ 'respImport.mode.merge' | translate }}<ds-help-tip /></span>
                </label>
                <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.mode.catalog.replace' | translate">
                  <input type="radio" name="cmode" value="replace" [checked]="mode() === 'replace'" (change)="mode.set('replace')" />
                  <span>{{ 'respImport.mode.replace' | translate }}<ds-help-tip /></span>
                </label>
                <label class="ri__radio" [dsFieldHelp]="'fieldHelp.respImport.mode.catalog.wipe' | translate">
                  <input type="radio" name="cmode" value="wipe" [checked]="mode() === 'wipe'" (change)="mode.set('wipe')" />
                  <span>{{ 'respImport.mode.wipe' | translate }}<ds-help-tip /></span>
                </label>
                @if (mode() === 'replace') {
                  <span class="ri__warn-text">{{ 'respImport.mode.replaceWarningCatalog' | translate }}</span>
                } @else if (mode() === 'wipe') {
                  <span class="ri__warn-text">{{ 'respImport.mode.wipeWarningCatalog' | translate }}</span>
                }
              </div>
            </div>
          </ds-card>

          <ng-container *ngTemplateOutlet="toolbar" />
          <div class="ri__rows">
            @for (node of renderedCatalogNodes(); track node.key) {
              <ds-card padding="md" [class.ri__row--off]="!selected().has(node.key)"
                       [class.ri__row--unresolved]="cellIsUnresolved(node.owner, node.key, 'owner', 0) && !!node.owner.raw"
                       [class]="'ri__node--' + node.kind">
                <div class="ri__row-head">
                  <label class="ri__row-check">
                    <input type="checkbox" [checked]="selected().has(node.key)" (change)="toggleCatalog(node.key)" />
                    <ds-badge variant="neutral">{{ ('respImport.kind.' + node.kind) | translate }}</ds-badge>
                    <span class="ri__row-task">{{ node.name }}</span>
                  </label>
                  <ds-badge [variant]="mode() !== 'wipe' && nodeTarget(node) ? 'neutral' : 'success'">
                    {{ (mode() !== 'wipe' && nodeTarget(node) ? 'respImport.state.update' : 'respImport.state.new') | translate }}
                  </ds-badge>
                </div>
                @if (node.owner.raw || canMerge(node)) {
                  <div class="ri__cells">
                    @if (node.owner.raw) {
                      <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.owner' | translate">
                        <span class="ri__cell-label">{{ 'respImport.fields.owner' | translate }}<ds-help-tip [size]="12" /></span>
                        <ng-container *ngTemplateOutlet="matchCell; context: { cell: node.owner, key: node.key, field: 'owner', index: 0, options: positionOptions() }" />
                      </div>
                    }
                    @if (mode() !== 'wipe' && canMerge(node)) {
                      <div class="ri__cell" [dsFieldHelp]="'fieldHelp.respImport.fields.mergeInto' | translate">
                        <span class="ri__cell-label">{{ 'respImport.fields.mergeInto' | translate }}<ds-help-tip [size]="12" /></span>
                        <div class="ri__fix">
                          <ds-select
                            [options]="mergeOptions(node)"
                            [clearable]="true"
                            [placeholder]="'respImport.mergeKeepNew' | translate"
                            [ngModel]="nodeTarget(node)"
                            (ngModelChange)="correct(node.key, 'node', 0, $event)" />
                        </div>
                      </div>
                    }
                  </div>
                }
              </ds-card>
            } @empty {
              <p class="ri__muted ri__empty">{{ 'respImport.filter.allClear' | translate }}</p>
            }
          </div>
          <ng-container *ngTemplateOutlet="pager" />

        </ds-section>
      }

      </div>

      @if (entries().length) {
        <div class="ds-form__bar ri__commit">
          <span class="ri__progress" role="status">
            @if (sending()) {
              @if (commitProgress(); as progress) {
                {{ 'respImport.chunkProgress' | translate: progress }}
              } @else { {{ 'respImport.saving' | translate }} }
            }
          </span>
          <ds-button variant="ghost" [disabled]="loading() || committing()" (click)="reset()">
            {{ 'respImport.actions.cancel' | translate }}
          </ds-button>
          <ds-button variant="primary" [disabled]="loading() || committing() || selected().size === 0"
                     [disabledReason]="selected().size === 0 ? ('disabledReason.nothingSelected' | translate) : null" (click)="commit()">
            <ds-icon ds-button-leading name="cloud_upload" [size]="18" />
            {{ 'respImport.actions.import' | translate: { count: selected().size } }}
          </ds-button>
        </div>
      }

      <ng-template #toolbar>
        <div class="ri__toolbar" tabindex="-1">
          <div class="ri__entity">
            <ds-seg [inline]="true" [options]="filterOptions()" [value]="attentionOnly() ? 'attention' : 'all'"
                    [ariaLabel]="'respImport.filter.attentionOnly' | translate"
                    (change)="setFilter($event)" />
            <ds-help-tip [text]="'fieldHelp.respImport.attention' | translate" />
          </div>
          <label class="ri__selectall">
            <input type="checkbox" [checked]="selected().size === entries().length"
                   [indeterminate]="selected().size > 0 && selected().size < entries().length"
                   (change)="toggleFile()" />
            {{ 'respImport.selectAll' | translate }}
          </label>
          @if (attentionOnly() && filtered().length) {
            <label class="ri__selectall">
              <input type="checkbox" [checked]="picked() === filtered().length"
                     [indeterminate]="picked() > 0 && picked() < filtered().length"
                     (change)="toggleFiltered($event)" />
              {{ 'respImport.selectFiltered' | translate: { count: filtered().length } }}
            </label>
          }
          @if (undoKeys().length) {
            <ds-button variant="secondary" (click)="undoBulk()">{{ 'respImport.undo' | translate }}</ds-button>
          }
        </div>
        <p role="status" aria-atomic="true">
          {{ 'respImport.scope' | translate: { count: selected().size, total: entries().length, hidden: selected().size - picked(), remaining: attentionCount() } }}
          @if (mode() !== 'wipe') {
            {{ 'respImport.stats.willUpdate' | translate: { count: updateCount() } }}
          }
        </p>
        <ng-container *ngTemplateOutlet="pager" />
      </ng-template>

      <ng-template #pager>
        @if (pages() > 1) {
          <div class="ri__pager">
            <ds-button variant="secondary" [disabled]="page() === 0" (click)="go(page() - 1)">{{ 'respImport.prev' | translate }}</ds-button>
            <span role="status">{{ page() + 1 }} / {{ pages() }}</span>
            <ds-button variant="secondary" [disabled]="page() + 1 === pages()" (click)="go(page() + 1)">{{ 'respImport.next' | translate }}</ds-button>
          </div>
        }
      </ng-template>

      <ng-template #matchCell let-cell="cell" let-key="key" let-field="field" let-index="index" let-options="options">
        @if (!cell.raw) {
          <span class="ri__muted">—</span>
        } @else {
          <div class="ri__match">
            <span class="ri__raw" [title]="'respImport.fileValue' | translate">{{ cell.raw }}</span>
            <ds-icon name="arrow_forward" [size]="14" class="ri__arrow" />
            @if (matchState(cell, key, field, index) === 'exact' && !edited(key, field, index)) {
              <span class="ri__verdict ri__verdict--ok">
                <ds-icon name="check_circle" [size]="14" />
                {{ resolvedLabel(cell, key, field, index, options) }}
              </span>
            } @else {
              <div class="ri__fix" [class.ri__fix--fuzzy]="matchState(cell, key, field, index) === 'fuzzy'">
                @if (matchState(cell, key, field, index) === 'none') {
                  <span class="ri__verdict ri__verdict--bad">
                    <ds-icon name="error" [size]="14" />
                    {{ ('respImport.reason.' + (cell.reason || 'no_match')) | translate }}
                  </span>
                } @else if (matchState(cell, key, field, index) === 'fuzzy') {
                  <span class="ri__verdict ri__verdict--warn">
                    <ds-icon name="help" [size]="14" />
                    {{ (cell.reason === 'inactive_unit' ? 'respImport.reason.inactive_unit' : 'respImport.match.fuzzy') | translate }}
                  </span>
                } @else if (matchState(cell, key, field, index) === 'skipped') {
                  <span class="ri__verdict ri__verdict--muted">
                    <ds-icon name="block" [size]="14" />
                    {{ 'respImport.match.skipped' | translate }}
                  </span>
                }
                <ds-select
                  [ariaLabel]="('respImport.fields.' + field | translate) + ' · ' + cell.raw"
                  [options]="withSkip(options)"
                  [clearable]="true"
                  [invalid]="matchState(cell, key, field, index) === 'none'"
                  [placeholder]="'respImport.pickValue' | translate"
                  [ngModel]="selectValue(cell, key, field, index)"
                  (ngModelChange)="correct(key, field, index, $event)" />
              </div>
            }
          </div>
        }
      </ng-template>
    </ds-page>
  `,
  styles: [`
    .ri__pager { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; margin-block: .75rem; }
    .ri__source { max-width: 44rem; }
    .ri__lede { color: var(--text-secondary); margin: 0; max-width: 48rem; }
    .ri__form { display: flex; flex-direction: column; gap: 1rem; }
    .ri__hint {
      display: flex; align-items: center; gap: 0.5rem;
      color: var(--text-secondary); font-size: 0.875rem;
    }
    .ri__entity { display: flex; align-items: center; gap: 0.25rem; }
    .ri__entity ds-seg { min-width: 0; }
    .ri__file { display: flex; align-items: center; gap: 0.25rem; flex-wrap: wrap; }
    .ri__file-input { display: none; }
    .ri__file-name { color: var(--text-secondary); font-size: 0.875rem; word-break: break-all; }
    .ri__actions { display: flex; justify-content: flex-end; }
    .ri__center {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 0; color: var(--text-secondary); text-align: center;
    }
    .ri__stats { margin-bottom: 1rem; }
    .ri__stat {
      display: flex; flex-direction: column; gap: 0.125rem;
      padding: 0.75rem 1rem;
      background: var(--surface-raised);
      border-radius: var(--radius-md);
    }
    .ri__stat--warn .ds-metric { color: var(--priority-high-fg); }
    .ri__options { display: flex; flex-direction: column; gap: 1rem; }
    .ri__option-group { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
    .ri__radio { display: flex; align-items: center; gap: 0.375rem; cursor: pointer; }
    .ri__warn-text { color: var(--priority-high-fg); font-size: 0.8125rem; }
    .ri__banner {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.875rem; margin-bottom: 1rem;
      background: var(--priority-high-bg); color: var(--priority-high-fg);
      border-radius: var(--radius-md); font-size: 0.875rem;
    }
    .ri__toolbar {
      display: flex; align-items: center; gap: 1rem 1.5rem; flex-wrap: wrap;
      margin-bottom: 0.75rem;
    }
    .ri__selectall {
      display: flex; align-items: center; gap: 0.5rem;
      color: var(--text-secondary); cursor: pointer;
    }
    .ri__empty { margin: 0; padding: 0.5rem 0; }
    .ri__rows { display: flex; flex-direction: column; gap: 0.75rem; }
    .ri__row--off { background: var(--surface-raised); }
    .ri__row--unresolved { border-left: 3px solid var(--priority-high-fg); }
    .ri__node--process { margin-left: 1.25rem; }
    .ri__node--subprocess { margin-left: 2.5rem; }
    .ri__row-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem; margin-bottom: 0.5rem;
    }
    .ri__row-check { display: flex; align-items: center; gap: 0.5rem; cursor: pointer; flex-wrap: wrap; }
    .ri__row-task { font-weight: 600; }
    .ri__cells { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr)); gap: 0.5rem 1rem; }
    .ri__cell { display: flex; flex-direction: column; gap: 0.25rem; min-width: 0; }
    .ri__cell-label { color: var(--text-muted); font-size: 0.75rem; }
    .ri__match { display: flex; align-items: center; gap: 0.375rem; flex-wrap: wrap; min-width: 0; }
    .ri__raw { color: var(--text-secondary); font-size: 0.8125rem; }
    .ri__arrow { color: var(--text-muted); flex: none; }
    .ri__verdict {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.125rem 0.5rem; border-radius: 999px; font-size: 0.8125rem;
    }
    .ri__verdict--ok { background: var(--status-done-bg); color: var(--status-done-fg); }
    .ri__verdict--warn { background: var(--priority-medium-bg); color: var(--priority-medium-fg); }
    .ri__verdict--bad { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .ri__verdict--muted { background: var(--surface-raised); color: var(--text-secondary); border: 1px solid var(--border-subtle); }
    .ri__fix { display: flex; align-items: center; gap: 0.375rem; flex-wrap: wrap; flex: 1 1 100%; min-width: 0; }
    .ri__fix ds-select { min-width: 0; width: 100%; flex: 1 1 14rem; }
    .ri__muted { color: var(--text-muted); }
    .ri__links { color: var(--text-secondary); }
    .ri__drafts-title { margin: 0 0 0.25rem; }
    .ri__drafts { display: flex; flex-direction: column; gap: 0.75rem; margin-top: 0.75rem; }
    .ri__draft {
      display: flex; flex-direction: column; gap: 0.5rem;
      padding: 0.75rem; border: 1px solid var(--border-subtle); border-radius: var(--radius-md);
    }
    .ri__commit { margin-top: 1rem; }
    .ri__progress { color: var(--text-secondary); font-size: 0.8125rem; }
    @media (min-width: 768px) {
      /* Ends before the FAB, as a full-width form's bar does. */
      .ri__commit { margin-right: 48px; }
      .ri__draft { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 14rem), 1fr)); align-items: center; }
    }
    .ri__rows, .ri__draft { overflow-wrap: anywhere; }
    .ri__draft > *, .ri__row-check, .ri__verdict, .ri__entity { min-width: 0; max-width: 100%; }
    .ri__row-head { flex-wrap: wrap; }
    @media (max-width: 600px) {
      .ri__node--process, .ri__node--subprocess { margin-left: 0; }
    }
  `]
})
export class RespImportComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly dialogs = inject(ConfirmService);
  protected readonly org = inject(OrgStore);
  protected readonly catalog = inject(ProcessCatalogStore);
  private readonly matrix = inject(RespMatrixStore);

  protected readonly entity = signal<Entity>('catalog');
  protected readonly file = signal<File | null>(null);
  protected readonly loading = signal(false);
  private readonly confirming = signal(false);
  protected readonly sending = signal(false);
  protected readonly committing = computed(() => this.confirming() || this.sending());
  protected readonly commitProgress = signal<{ chunk: number; chunks: number } | null>(null);
  protected readonly matrixPreview = signal<MatrixPreview | null>(null);
  protected readonly catalogPreview = signal<CatalogPreview | null>(null);
  protected readonly summary = signal<CommitSummary | null>(null);

  protected readonly mode = signal<ImportMode>('merge');
  protected readonly missing = signal<MissingNodeMode>('unlinked');
  protected readonly attentionOnly = signal(false);
  protected readonly selected = signal<Set<number>>(new Set());
  protected readonly corrections = signal<Corrections>({});
  protected readonly nodeEdits = signal<NodeEdits>({});

  // Both seg-option lists read i18n.lang() so they re-translate on a
  // language switch — translate.instant() alone is not a signal dependency.
  protected readonly entityOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'catalog', label: this.translate.instant('respImport.entity.catalog') },
      { value: 'matrix', label: this.translate.instant('respImport.entity.matrix') },
    ];
  });

  protected readonly positionOptions = computed<DsSelectOption[]>(() =>
    this.org.units()
      .filter((u) => u.kind === 'position')
      .map((u) => ({ value: u.id, label: u.name, hint: u.path, inactive: !u.active }))
  );

  protected readonly processSelectOptions = computed<DsSelectOption[]>(() =>
    this.catalog.processes().map((n) => ({ value: n.id, label: n.name }))
  );

  protected readonly macroSelectOptions = computed<DsSelectOption[]>(() =>
    this.catalog.macros().map((n) => ({ value: n.id, label: n.name }))
  );

  /** Global subprocess options, deduped by normalized name — subprocess
   *  identity is the name, one node shared across processes. The hint names
   *  the primary parent process for orientation; a cross-process pick
   *  attaches the row's process as an extra parent on commit. */
  protected readonly subprocessSelectOptions = computed<DsSelectOption[]>(() => {
    const byId = this.catalog.byId();
    const seen = new Set<string>();
    const out: DsSelectOption[] = [];
    for (const n of this.catalog.nodes()) {
      if (n.kind !== 'subprocess') continue;
      const key = n.name.toLowerCase().trim().replace(/\s+/g, ' ');
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ value: n.id, label: n.name, hint: byId.get(n.parentId ?? '')?.name });
    }
    return out;
  });

  protected readonly createDrafts = computed<CreateNodeDraft[]>(() => {
    const pv = this.matrixPreview();
    if (!pv) return [];
    return applyNodeEdits(
      deriveCreateNodes(pv.rows, this.selected(), this.corrections()),
      this.nodeEdits()
    );
  });

  protected readonly unresolvedSelectedCount = computed(() => {
    const pv = this.matrixPreview();
    if (!pv) return 0;
    return pv.rows.filter((r) => this.selected().has(r.key) && this.rowUnresolved(r)).length;
  });

  protected readonly filterOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    const n = this.attentionCount();
    return [
      { value: 'all', label: this.translate.instant('respImport.filter.all') },
      {
        value: 'attention',
        label: this.translate.instant('respImport.filter.attentionOnly') + (n > 0 ? ` (${n})` : ''),
      },
    ];
  });

  protected readonly visibleMatrixRows = computed<MatrixPreviewRow[]>(() => {
    const rows = this.matrixPreview()?.rows ?? [];
    if (!this.attentionOnly()) return rows;
    const corrections = this.corrections();
    return rows.filter((r) => rowNeedsAttention(r, corrections));
  });

  protected readonly visibleCatalogNodes = computed(() => {
    const nodes = this.catalogPreview()?.nodes ?? [];
    if (!this.attentionOnly()) return nodes;
    const corrections = this.corrections();
    return nodes.filter((n) => nodeNeedsAttention(n, corrections));
  });

  private readonly injector = inject(Injector);
  private readonly host = inject(ElementRef<HTMLElement>);
  private readonly destroy = inject(DestroyRef);
  private destroyed = false;
  private request?: Subscription;
  private source?: File;
  protected readonly positionsState = signal<'loading' | 'ready' | 'error'>('loading');
  protected readonly undoKeys = signal<string[]>([]);
  protected readonly entries = computed(() => this.matrixPreview()?.rows ?? this.catalogPreview()?.nodes ?? []);
  protected readonly filtered = computed(() => this.matrixPreview() ? this.visibleMatrixRows() : this.visibleCatalogNodes());
  protected readonly picked = computed(() => this.filtered().filter(r => this.selected().has(r.key)).length);
  protected readonly updateCount = computed(() => this.entries().filter(r =>
    this.selected().has(r.key) && ('task' in r ? this.rowExisting(r) : this.nodeTarget(r))).length);
  private readonly requestedPage = signal(0);
  protected readonly pages = computed(() => Math.max(1, Math.ceil(this.filtered().length / PAGE_SIZE)));
  protected readonly page = computed(() => Math.min(this.requestedPage(), this.pages() - 1));
  protected readonly renderedMatrixRows = computed(() => this.visibleMatrixRows().slice(this.page() * PAGE_SIZE, (this.page() + 1) * PAGE_SIZE));
  protected readonly renderedCatalogNodes = computed(() => this.visibleCatalogNodes().slice(this.page() * PAGE_SIZE, (this.page() + 1) * PAGE_SIZE));

  protected setFilter(value: string): void {
    this.requestedPage.set(0);
    this.attentionOnly.set(value === 'attention');
  }

  protected go(page: number): void {
    this.requestedPage.set(page);
    this.focusRow(0);
  }

  private focusRow(index: number): void {
    afterNextRender(() => {
      const root: HTMLElement = this.host.nativeElement;
      const rows = root.querySelectorAll<HTMLInputElement>('.ri__row-check input');
      (rows[Math.min(index, rows.length - 1)] ?? root.querySelector<HTMLElement>('.ri__toolbar'))?.focus();
    }, { injector: this.injector });
  }

  protected readonly attentionCount = computed(() => {
    const corrections = this.corrections();
    const mpv = this.matrixPreview();
    if (mpv) return mpv.rows.filter((r) => rowNeedsAttention(r, corrections)).length;
    const cpv = this.catalogPreview();
    if (cpv) return cpv.nodes.filter((n) => nodeNeedsAttention(n, corrections)).length;
    return 0;
  });

  ngOnInit(): void {
    this.destroy.onDestroy(() => { this.destroyed = true; });
    this.loadPositions();
    this.catalog.ensureLoaded();
  }

  protected loadPositions(): void {
    this.positionsState.set('loading');
    this.org.ensureLoaded().pipe(takeUntilDestroyed(this.destroy)).subscribe({
      next: () => this.positionsState.set('ready'),
      error: () => this.positionsState.set('error'),
    });
  }

  protected async setEntity(value: string): Promise<void> {
    if (this.committing() || value === this.entity() || !await this.canDiscard()) return;
    this.reset();
    this.entity.set(value as Entity);
  }

  protected async onFile(ev: Event): Promise<void> {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file || this.committing() || !await this.canDiscard()) return;
    this.reset();
    this.file.set(file);
  }

  private async canDiscard(): Promise<boolean> {
    if (!Object.keys(this.corrections()).length && !Object.keys(this.nodeEdits()).length &&
        this.selected().size === this.entries().length && this.mode() === 'merge' && this.missing() === 'unlinked') return true;
    return this.dialogs.ask({
      message: this.translate.instant('respImport.discard'),
      confirmLabel: this.translate.instant('respImport.discardAction'),
      danger: true,
    });
  }

  // ── match-cell helpers ─────────────────────────────────

  protected effectiveId(cell: MatchCell, key: number, field: string, index: number): string {
    return cellId(cell, this.corrections()[corrKey(key, field, index)]);
  }

  /** exact = green chip; fuzzy = yellow + dropdown; none = red + dropdown;
   *  skipped = neutral chip + dropdown (deliberate no-match). A correction
   *  upgrades the cell to exact. An exact match against an inactive 1C
   *  position renders as fuzzy so the user sees the warning. */
  protected matchState(cell: MatchCell, key: number, field: string, index: number): 'exact' | 'fuzzy' | 'none' | 'skipped' {
    const corr = this.corrections()[corrKey(key, field, index)];
    if (corr === SKIP_MATCH) return 'skipped';
    if (corr !== undefined) return corr ? 'exact' : 'none';
    if (cell.confidence === 'exact') return cell.reason === 'inactive_unit' ? 'fuzzy' : 'exact';
    if (cell.confidence === 'fuzzy') return 'fuzzy';
    return 'none';
  }

  /** ngModel for the correction dropdown: the skip sentinel keeps its own
   *  option selected; everything else shows the effective id. */
  protected selectValue(cell: MatchCell, key: number, field: string, index: number): string {
    const corr = this.corrections()[corrKey(key, field, index)];
    return corr === SKIP_MATCH ? SKIP_MATCH : cellId(cell, corr);
  }

  protected withSkip(options: DsSelectOption[]): DsSelectOption[] {
    return [{ value: SKIP_MATCH, label: this.translate.instant('respImport.skipValue') }, ...options];
  }

  protected cellIsUnresolved(cell: MatchCell, key: number, field: string, index: number): boolean {
    return cellUnresolved(cell, this.corrections()[corrKey(key, field, index)]);
  }

  protected resolvedLabel(cell: MatchCell, key: number, field: string, index: number, options: DsSelectOption[]): string {
    const id = this.effectiveId(cell, key, field, index);
    return options.find((o) => o.value === id)?.label ?? cell.label ?? id;
  }

  protected edited(key: number, field: string, index: number): boolean {
    return this.corrections()[corrKey(key, field, index)] !== undefined;
  }

  protected async correct(key: number, field: string, index: number, value: string): Promise<void> {
    if (this.loading() || this.committing()) return;
    const cells = this.matrixPreview() ? matrixCellRefs(this.matrixPreview()!.rows)
      : catalogCellRefs(this.catalogPreview()?.nodes ?? []);
    const before = this.corrections();
    const id = corrKey(key, field, index);
    const { corrections, extra } = propagateCorrection(cells, before, key, field, index, value);
    const bulk = extra > 0 && await this.dialogs.ask({
      message: this.translate.instant('respImport.bulk', { count: extra }),
      confirmLabel: this.translate.instant('respImport.applyAll'),
      cancelLabel: this.translate.instant('respImport.onlyHere'),
    });
    if (this.corrections() !== before || this.loading() || this.committing()) return;
    const position = this.filtered().findIndex(r => r.key === key);
    if (bulk) {
      this.undoKeys.set(Object.keys(corrections).filter(k => k !== id && before[k] === undefined));
      this.toast.success(this.translate.instant('respImport.toast.propagated', { count: extra }));
    } else {
      this.undoKeys.update(keys => keys.filter(k => k !== id));
    }
    this.corrections.set(bulk ? corrections : { ...before, [id]: value });
    if (this.attentionOnly() && !this.filtered().some(r => r.key === key)) {
      this.requestedPage.set(this.page());
      this.focusRow(Math.max(0, position - this.page() * PAGE_SIZE));
    }
  }

  protected undoBulk(): void {
    const next = { ...this.corrections() };
    for (const key of this.undoKeys()) delete next[key];
    this.corrections.set(next);
    this.undoKeys.set([]);
    this.focusRow(0);
  }

  protected rowUnresolved(row: MatrixPreviewRow): boolean {
    const c = this.corrections();
    const un = (cell: MatchCell, field: string, i: number) =>
      cellUnresolved(cell, c[corrKey(row.key, field, i)]);
    return row.processes.some((p, i) => un(p, 'process', i))
      || un(row.subprocess, 'subprocess', 0)
      || un(row.processOwner, 'processOwner', 0)
      || un(row.subprocessOwner, 'subprocessOwner', 0)
      || un(row.position, 'position', 0)
      || (row.extraPositions ?? []).some((e, i) => un(e, 'extraPosition', i));
  }

  /** True when at least one of the row's records updates an existing one. */
  protected rowExisting(row: MatrixPreviewRow): boolean {
    return (row.existingRowIds ?? []).some((id) => !!id);
  }

  /** The existing node this catalog entry will update — the server's name
   *  match or the user's merge pick; '' = a new node will be created. */
  protected nodeTarget(node: CatalogPreviewNode): string {
    return catalogNodeTarget(node, this.corrections());
  }

  /** Unmatched processes/subprocesses offer a "merge with existing" pick so
   *  a renamed sheet entry folds into its catalog node instead of minting a
   *  duplicate. Macros never merge (mirrors the manual merge endpoint). */
  protected canMerge(node: CatalogPreviewNode): boolean {
    return !node.existingNodeId && node.kind !== 'macro' && this.mergeOptions(node).length > 0;
  }

  protected mergeOptions(node: CatalogPreviewNode): DsSelectOption[] {
    return node.kind === 'process' ? this.processSelectOptions() : this.subprocessSelectOptions();
  }

  // ── selection ──────────────────────────────────────────

  protected toggleMatrixRow(key: number): void {
    this.selected.update((s) => {
      const next = new Set(s);
      next.has(key) ? next.delete(key) : next.add(key);
      return next;
    });
  }

  protected toggleFile(): void {
    this.selected.set(this.selected().size === this.entries().length ? new Set() : new Set(this.entries().map(r => r.key)));
  }

  protected async toggleFiltered(event: Event): Promise<void> {
    const keys = new Set(this.filtered().map(r => r.key));
    const select = this.picked() < keys.size;
    const next = new Set(this.selected());
    for (const key of keys) select ? next.add(key) : next.delete(key);
    const nodes = this.catalogPreview()?.nodes ?? [];
    const parents = new Map(nodes.map(n => [n.key, n.parentKey]));
    for (const node of nodes) {
      if (select && !keys.has(node.key)) continue;
      let parent = node.parentKey;
      while (parent >= 0 && parents.has(parent)) {
        if (select) next.add(parent);
        else if (keys.has(parent)) next.delete(node.key);
        parent = parents.get(parent)!;
      }
    }
    const hidden = nodes.filter(n => !keys.has(n.key) && next.has(n.key) !== this.selected().has(n.key)).length;
    if (hidden) {
      const input = event.target as HTMLInputElement;
      input.checked = this.picked() === keys.size;
      input.indeterminate = this.picked() > 0 && this.picked() < keys.size;
      if (!await this.dialogs.ask({
        message: this.translate.instant(select ? 'respImport.parents' : 'respImport.children', { count: hidden }),
      })) return;
    }
    this.selected.set(next);
  }

  protected toggleCatalog(key: number): void {
    const nodes = this.catalogPreview()?.nodes ?? [];
    this.selected.set(toggleCatalogNode(nodes, this.selected(), key));
  }

  protected editDraft(key: string, patch: Partial<CreateNodeDraft>): void {
    this.nodeEdits.update((e) => ({ ...e, [key]: { ...e[key], ...patch } }));
  }

  // ── preview / commit ───────────────────────────────────

  protected async runPreview(): Promise<void> {
    const f = this.file();
    if (!f || this.loading() || this.committing() || !await this.canDiscard() || this.destroyed) return;
    this.loading.set(true);
    const form = new FormData();
    form.append('file', f);
    const entity = this.entity();
    this.request = this.api.postForm<MatrixPreview | CatalogPreview>(`/responsibility/${entity}/import/preview`, form).pipe(takeUntilDestroyed(this.destroy)).subscribe({
      next: (res) => {
        this.request = undefined;
        const entries = entity === 'matrix' ? (res as MatrixPreview)?.rows : (res as CatalogPreview)?.nodes;
        if (!entries?.length) {
          this.loading.set(false);
          this.toast.danger(this.translate.instant('respImport.error.empty_file'));
          return;
        }
        this.reset();
        this.source = f;
        if (entity === 'matrix') this.matrixPreview.set(res as MatrixPreview);
        else this.catalogPreview.set(res as CatalogPreview);
        this.selected.set(new Set(entries.map(r => r.key)));
      },
      error: (err) => {
        this.request = undefined;
        this.loading.set(false);
        this.showError(err);
      },
    });
  }

  protected async commit(): Promise<void> {
    const matrix = this.matrixPreview();
    const catalog = this.catalogPreview();
    if (!this.source || this.source !== this.file() || this.loading() || this.committing() ||
        !this.selected().size || (this.entity() === 'matrix' ? !matrix : !catalog)) return;
    this.confirming.set(true);
    const confirmed = await this.confirmDestructiveMode();
    this.confirming.set(false);
    if (!confirmed || this.destroyed) return;
    this.sending.set(true);
    const parts = matrix
      ? splitMatrixCommit(buildMatrixCommit(matrix.rows, this.selected(), this.corrections(), this.mode(),
          this.missing(), this.createDrafts()), COMMIT_CHUNK_ROWS, crypto.randomUUID())
      : splitCatalogCommit(buildCatalogCommit(catalog!.nodes, this.selected(), this.corrections(), this.mode()),
          COMMIT_CHUNK_ROWS, crypto.randomUUID());
    this.sendCommit(`/responsibility/${this.entity()}/import/commit`, parts);
  }

  private confirmDestructiveMode(): Promise<boolean> {
    const mode = this.mode();
    if (mode === 'merge') return Promise.resolve(true);
    return this.dialogs.ask({
      title: this.translate.instant('respImport.mode.' + mode),
      message: this.translate.instant('respImport.confirmScope', {
        file: this.file()?.name, entity: this.translate.instant('respImport.entity.' + this.entity()),
        count: this.selected().size, total: this.entries().length,
      }) + '\n' + this.translate.instant(
        `respImport.mode.${mode}Warning${this.entity() === 'catalog' ? 'Catalog' : ''}`),
      confirmLabel: this.translate.instant('respImport.actions.import', { count: this.selected().size }),
      cancelLabel: this.translate.instant('common.cancel'),
      danger: true,
    });
  }

  /** Send the commit as one request, or stream the chunked parts
   *  sequentially — the server replies `{pending}` per chunk and the real
   *  summary on the last one, so `last()` is exactly the final verdict. */
  private sendCommit(url: string, parts: object[]): void {
    from(parts).pipe(
      concatMap((p, i) => {
        if (parts.length > 1) this.commitProgress.set({ chunk: i + 1, chunks: parts.length });
        return this.api.post<CommitSummary | { pending: true }>(url, p);
      }),
      last()
    ).subscribe({
      next: (sum) => this.finishCommit(sum as CommitSummary),
      error: (err) => {
        this.sending.set(false);
        this.commitProgress.set(null);
        this.showError(err);
      },
    });
  }

  private finishCommit(sum: CommitSummary): void {
    this.sending.set(false);
    this.commitProgress.set(null);
    this.reset();
    this.summary.set(sum);
    this.toast.success(this.translate.instant('respImport.toast.done'));
    this.catalog.reload();
    this.matrix.reload();
  }

  protected reset(): void {
    if (this.committing()) return;
    this.request?.unsubscribe();
    this.request = undefined;
    this.source = undefined;
    this.loading.set(false);
    this.requestedPage.set(0);
    this.undoKeys.set([]);
    this.matrixPreview.set(null);
    this.catalogPreview.set(null);
    this.summary.set(null);
    this.selected.set(new Set());
    this.corrections.set({});
    this.nodeEdits.set({});
    this.mode.set('merge');
    this.missing.set('unlinked');
    this.attentionOnly.set(false);
  }

  private showError(err: unknown): void {
    const e = err as { error?: { code?: string; error?: string } };
    const code = e?.error?.code;
    const key = code ? `respImport.error.${code}` : 'respImport.error.generic';
    const msg = this.translate.instant(key);
    this.toast.danger(msg === key ? (e?.error?.error ?? this.translate.instant('respImport.error.generic')) : msg);
  }
}
