import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { concatMap, from, last } from 'rxjs';

import { ApiService } from '../../core/api.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { OrgStore } from '../../state/org.store';
import { ProcessCatalogStore } from '../../state/process-catalog.store';
import { RespMatrixStore } from '../../state/resp-matrix.store';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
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

/** DOM guard: preview lists render at most this many cards at once — a
 *  20k-row import must not freeze the tab. Selection/commit still cover the
 *  full list; the attention filter is the way to reach the tail. */
const MAX_RENDERED_ROWS = 1500;

type Entity = 'catalog' | 'matrix';

interface CommitSummary {
  inserted: number;
  updated: number;
  deleted: number;
  relinked?: number;
  nodesCreated?: number;
  unlinked?: number;
}

/**
 * Import wizard for the process catalog and the responsibility matrix.
 * Upload a CSV/XLSX export → server parses and matches every role cell
 * against 1C positions and every worker cell against users → the preview
 * shows file value next to matched value, red where nothing resolved, with
 * a searchable dropdown to correct → commit imports exactly the selected
 * rows. Unresolved cells never block — they import as plain text, flagged
 * for later fixing on the responsibility screen.
 */
@Component({
  selector: 'op-resp-import',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet, FormsModule, TranslateModule,
    CardComponent, SectionComponent, ButtonComponent, IconComponent,
    EyebrowComponent, BadgeComponent, InputComponent, SegComponent, SelectComponent,
    FieldHelpDirective, HelpTipComponent
  ],
  template: `
    <div class="ri">
      <header class="ri__head">
        <div>
          <ds-eyebrow domain="process" scope="org" />
          <h1 class="ds-h1">{{ 'respImport.title' | translate }}</h1>
          <p class="ri__lede">{{ 'respImport.lede' | translate }}</p>
        </div>
      </header>

      <ds-section [heading]="'respImport.source.heading' | translate"
                  [eyebrow]="'respImport.source.eyebrow' | translate">
        <ds-card padding="lg">
          <div class="ri__form">
            <div class="ri__entity">
              <ds-seg [manual]="true" [options]="entityOptions()" [value]="entity()" (change)="setEntity($event)" />
              <ds-help-tip [text]="'fieldHelp.respImport.entity' | translate" />
            </div>
            @if (entity() === 'matrix' && catalog.nodes().length === 0) {
              <div class="ri__hint">
                <ds-icon name="info" [size]="16" />
                <span>{{ 'respImport.catalogFirstHint' | translate }}</span>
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
              <ds-button variant="primary" [disabled]="!file() || loading()"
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
          <div class="ri__center">
            <ds-icon name="hourglass_top" [size]="32" />
            <span>{{ 'respImport.loading' | translate }}</span>
          </div>
        </ds-card>
      }

      @if (summary(); as sum) {
        <ds-section [heading]="'respImport.result.heading' | translate">
          <ds-card padding="lg">
            <div class="ri__stats">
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

      @if (matrixPreview(); as pv) {
        <ds-section [heading]="'respImport.preview.heading' | translate">
          <div class="ri__stats">
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.total }}</span><span class="ds-caption">{{ 'respImport.stats.total' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.matched }}</span><span class="ds-caption">{{ 'respImport.stats.matched' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.fuzzy }}</span><span class="ds-caption">{{ 'respImport.stats.fuzzy' | translate }}</span></div>
            <div class="ri__stat" [class.ri__stat--warn]="pv.stats.unmatched > 0"><span class="ds-metric ds-tabular">{{ pv.stats.unmatched }}</span><span class="ds-caption">{{ 'respImport.stats.unmatched' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.existing }}</span><span class="ds-caption">{{ 'respImport.stats.willUpdate' | translate }}</span></div>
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

          <div class="ri__toolbar">
            <label class="ri__selectall">
              <input type="checkbox" [checked]="allMatrixSelected()"
                     [indeterminate]="matrixPartiallySelected()"
                     (change)="toggleAllMatrix()" />
              <span>{{ 'respImport.selectAll' | translate }}</span>
            </label>
            <div class="ri__entity">
              <ds-seg [inline]="true"
                      [options]="filterOptions()"
                      [value]="attentionOnly() ? 'attention' : 'all'"
                      [ariaLabel]="'respImport.filter.attentionOnly' | translate"
                      (change)="attentionOnly.set($event === 'attention')" />
              <ds-help-tip [text]="'fieldHelp.respImport.attention' | translate" />
            </div>
          </div>

          <div class="ri__rows">
            @for (row of renderedMatrixRows(); track row.key) {
              <ds-card padding="md" [class.ri__row--off]="!selected().has(row.key)"
                       [class.ri__row--unresolved]="rowUnresolved(row)">
                <div class="ri__row-head">
                  <label class="ri__row-check">
                    <input type="checkbox" [checked]="selected().has(row.key)" (change)="toggleMatrixRow(row.key)" />
                    <span class="ri__row-task">{{ row.task }}</span>
                  </label>
                  <ds-badge [variant]="rowExisting(row) ? 'neutral' : 'success'">
                    {{ (rowExisting(row) ? 'respImport.state.update' : 'respImport.state.new') | translate }}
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
            @if (matrixOverflow() > 0) {
              <p class="ri__muted ri__empty">{{ 'respImport.filter.truncated' | translate: { shown: renderedMatrixRows().length, total: visibleMatrixRows().length } }}</p>
            }
          </div>

          <div class="ri__commit">
            @if (commitProgress(); as p) {
              <span class="ri__progress ds-tabular">{{ 'respImport.chunkProgress' | translate: { chunk: p.chunk, chunks: p.chunks } }}</span>
            }
            <ds-button variant="ghost" [disabled]="committing()" (click)="reset()">
              {{ 'respImport.actions.cancel' | translate }}
            </ds-button>
            <ds-button variant="primary" [disabled]="committing() || selected().size === 0"
                       [disabledReason]="selected().size === 0 ? ('disabledReason.nothingSelected' | translate) : null" (click)="commitMatrix()">
              <ds-icon ds-button-leading name="cloud_upload" [size]="18" />
              {{ 'respImport.actions.import' | translate: { count: selected().size } }}
            </ds-button>
          </div>
        </ds-section>
      }

      @if (catalogPreview(); as pv) {
        <ds-section [heading]="'respImport.preview.heading' | translate">
          <div class="ri__stats">
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.total }}</span><span class="ds-caption">{{ 'respImport.stats.total' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.matched }}</span><span class="ds-caption">{{ 'respImport.stats.matched' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.fuzzy }}</span><span class="ds-caption">{{ 'respImport.stats.fuzzy' | translate }}</span></div>
            <div class="ri__stat" [class.ri__stat--warn]="pv.stats.unmatched > 0"><span class="ds-metric ds-tabular">{{ pv.stats.unmatched }}</span><span class="ds-caption">{{ 'respImport.stats.unmatched' | translate }}</span></div>
            <div class="ri__stat"><span class="ds-metric ds-tabular">{{ pv.stats.existing }}</span><span class="ds-caption">{{ 'respImport.stats.willUpdate' | translate }}</span></div>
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

          <div class="ri__toolbar">
            <label class="ri__selectall">
              <input type="checkbox" [checked]="allCatalogSelected()"
                     [indeterminate]="catalogPartiallySelected()"
                     (change)="toggleAllCatalog()" />
              <span>{{ 'respImport.selectAll' | translate }}</span>
            </label>
            <div class="ri__entity">
              <ds-seg [inline]="true"
                      [options]="filterOptions()"
                      [value]="attentionOnly() ? 'attention' : 'all'"
                      [ariaLabel]="'respImport.filter.attentionOnly' | translate"
                      (change)="attentionOnly.set($event === 'attention')" />
              <ds-help-tip [text]="'fieldHelp.respImport.attention' | translate" />
            </div>
          </div>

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
                  <ds-badge [variant]="nodeTarget(node) ? 'neutral' : 'success'">
                    {{ (nodeTarget(node) ? 'respImport.state.update' : 'respImport.state.new') | translate }}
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
                    @if (canMerge(node)) {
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
            @if (catalogOverflow() > 0) {
              <p class="ri__muted ri__empty">{{ 'respImport.filter.truncated' | translate: { shown: renderedCatalogNodes().length, total: visibleCatalogNodes().length } }}</p>
            }
          </div>

          <div class="ri__commit">
            @if (commitProgress(); as p) {
              <span class="ri__progress ds-tabular">{{ 'respImport.chunkProgress' | translate: { chunk: p.chunk, chunks: p.chunks } }}</span>
            }
            <ds-button variant="ghost" [disabled]="committing()" (click)="reset()">
              {{ 'respImport.actions.cancel' | translate }}
            </ds-button>
            <ds-button variant="primary" [disabled]="committing() || selected().size === 0"
                       [disabledReason]="selected().size === 0 ? ('disabledReason.nothingSelected' | translate) : null" (click)="commitCatalog()">
              <ds-icon ds-button-leading name="cloud_upload" [size]="18" />
              {{ 'respImport.actions.import' | translate: { count: selected().size } }}
            </ds-button>
          </div>
        </ds-section>
      }

      <ng-template #matchCell let-cell="cell" let-key="key" let-field="field" let-index="index" let-options="options">
        @if (!cell.raw) {
          <span class="ri__muted">—</span>
        } @else {
          <div class="ri__match">
            <span class="ri__raw" [title]="'respImport.fileValue' | translate">{{ cell.raw }}</span>
            <ds-icon name="arrow_forward" [size]="14" class="ri__arrow" />
            @if (matchState(cell, key, field, index) === 'exact') {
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
    </div>
  `,
  styles: [`
    /* Page gutter — same values as /users and /dashboard. */
    .ri { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.5rem; max-width: 1200px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .ri { padding: 2rem; } }
    .ri__lede { color: var(--text-secondary); margin: 0.25rem 0 0; }
    .ri__form { display: flex; flex-direction: column; gap: 1rem; }
    .ri__hint {
      display: flex; align-items: center; gap: 0.5rem;
      color: var(--text-secondary); font-size: 0.875rem;
    }
    .ri__entity { display: flex; align-items: center; gap: 0.25rem; }
    .ri__file { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
    .ri__file-input { display: none; }
    .ri__file-name { color: var(--text-secondary); font-size: 0.875rem; word-break: break-all; }
    .ri__actions { display: flex; justify-content: flex-end; }
    .ri__center {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 0; color: var(--text-secondary); text-align: center;
    }
    .ri__stats { display: grid; grid-template-columns: repeat(2, 1fr); gap: 0.75rem; margin-bottom: 1rem; }
    .ri__stat {
      display: flex; flex-direction: column; gap: 0.125rem;
      padding: 0.75rem 1rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
    }
    .ri__stat--warn { border-color: var(--priority-high-fg); }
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
    .ri__row--off { opacity: 0.5; }
    .ri__row--unresolved { border-left: 3px solid var(--priority-high-fg); }
    .ri__node--process { margin-left: 1.25rem; }
    .ri__node--subprocess { margin-left: 2.5rem; }
    .ri__row-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem; margin-bottom: 0.5rem;
    }
    .ri__row-check { display: flex; align-items: center; gap: 0.5rem; cursor: pointer; flex-wrap: wrap; }
    .ri__row-task { font-weight: 600; }
    .ri__cells { display: grid; grid-template-columns: 1fr; gap: 0.5rem 1rem; }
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
    .ri__fix { display: flex; align-items: center; gap: 0.375rem; flex-wrap: wrap; flex: 1; min-width: 0; }
    .ri__fix ds-select { min-width: 14rem; flex: 1; }
    .ri__muted { color: var(--text-muted); }
    .ri__links { color: var(--text-secondary); }
    .ri__drafts-title { margin: 0 0 0.25rem; }
    .ri__drafts { display: flex; flex-direction: column; gap: 0.75rem; margin-top: 0.75rem; }
    .ri__draft {
      display: flex; flex-direction: column; gap: 0.5rem;
      padding: 0.75rem; border: 1px solid var(--border-subtle); border-radius: var(--radius-md);
    }
    .ri__commit {
      display: flex; justify-content: flex-end; align-items: center; gap: 0.75rem;
      margin-top: 1rem; flex-wrap: wrap;
      /* Long previews: keep cancel/import reachable while scrolling the rows. */
      position: sticky; bottom: 0; z-index: 5;
      background: var(--surface-canvas);
      border-top: 1px solid var(--border-subtle);
      padding: 0.75rem 0;
    }
    /* The shell's scroller runs under the fixed mobile bottom nav, so a
       sticky bottom:0 would park the bar behind it — lift it clear. */
    @media (max-width: 767px) {
      .ri__commit { bottom: calc(56px + env(safe-area-inset-bottom, 0)); }
    }
    .ri__progress { color: var(--text-secondary); font-size: 0.8125rem; }
    @media (min-width: 768px) {
      .ri__stats { grid-template-columns: repeat(5, 1fr); }
      .ri__cells { grid-template-columns: repeat(2, 1fr); }
      .ri__draft { display: grid; grid-template-columns: auto 1fr 1fr 1fr; align-items: center; }
    }
    @media (min-width: 1024px) {
      .ri__cells { grid-template-columns: repeat(3, 1fr); }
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
  protected readonly committing = signal(false);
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

  protected readonly renderedMatrixRows = computed(() => this.visibleMatrixRows().slice(0, MAX_RENDERED_ROWS));
  protected readonly matrixOverflow = computed(() => this.visibleMatrixRows().length - this.renderedMatrixRows().length);
  protected readonly renderedCatalogNodes = computed(() => this.visibleCatalogNodes().slice(0, MAX_RENDERED_ROWS));
  protected readonly catalogOverflow = computed(() => this.visibleCatalogNodes().length - this.renderedCatalogNodes().length);

  protected readonly attentionCount = computed(() => {
    const corrections = this.corrections();
    const mpv = this.matrixPreview();
    if (mpv) return mpv.rows.filter((r) => rowNeedsAttention(r, corrections)).length;
    const cpv = this.catalogPreview();
    if (cpv) return cpv.nodes.filter((n) => nodeNeedsAttention(n, corrections)).length;
    return 0;
  });

  protected readonly allMatrixSelected = computed(() => {
    const rows = this.matrixPreview()?.rows ?? [];
    return rows.length > 0 && rows.every((r) => this.selected().has(r.key));
  });

  protected readonly allCatalogSelected = computed(() => {
    const nodes = this.catalogPreview()?.nodes ?? [];
    return nodes.length > 0 && nodes.every((n) => this.selected().has(n.key));
  });

  protected readonly matrixPartiallySelected = computed(() => {
    const rows = this.matrixPreview()?.rows ?? [];
    const picked = rows.filter((r) => this.selected().has(r.key)).length;
    return picked > 0 && picked < rows.length;
  });

  protected readonly catalogPartiallySelected = computed(() => {
    const nodes = this.catalogPreview()?.nodes ?? [];
    const picked = nodes.filter((n) => this.selected().has(n.key)).length;
    return picked > 0 && picked < nodes.length;
  });

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe({ error: () => {} });
    this.catalog.ensureLoaded();
  }

  protected setEntity(value: string): void {
    this.entity.set(value as Entity);
    this.reset();
  }

  protected onFile(ev: Event): void {
    const input = ev.target as HTMLInputElement;
    this.file.set(input.files?.[0] ?? null);
    this.summary.set(null);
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

  /** Prepends the "skip during import" option to a correction dropdown. */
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

  protected correct(key: number, field: string, index: number, value: string): void {
    const mpv = this.matrixPreview();
    const cpv = this.catalogPreview();
    const cells = mpv ? matrixCellRefs(mpv.rows)
      : cpv ? catalogCellRefs(cpv.nodes) : [];
    const { corrections, extra } = propagateCorrection(cells, this.corrections(), key, field, index, value);
    this.corrections.set(corrections);
    if (extra > 0) {
      this.toast.success(this.translate.instant('respImport.toast.propagated', { count: extra }));
    }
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

  protected toggleAllMatrix(): void {
    const rows = this.matrixPreview()?.rows ?? [];
    this.selected.set(this.allMatrixSelected() ? new Set() : new Set(rows.map((r) => r.key)));
  }

  protected toggleCatalog(key: number): void {
    const nodes = this.catalogPreview()?.nodes ?? [];
    this.selected.set(toggleCatalogNode(nodes, this.selected(), key));
  }

  protected toggleAllCatalog(): void {
    const nodes = this.catalogPreview()?.nodes ?? [];
    this.selected.set(this.allCatalogSelected() ? new Set() : new Set(nodes.map((n) => n.key)));
  }

  protected editDraft(key: string, patch: Partial<CreateNodeDraft>): void {
    this.nodeEdits.update((e) => ({ ...e, [key]: { ...e[key], ...patch } }));
  }

  // ── preview / commit ───────────────────────────────────

  protected runPreview(): void {
    const f = this.file();
    if (!f) return;
    this.loading.set(true);
    this.matrixPreview.set(null);
    this.catalogPreview.set(null);
    this.summary.set(null);
    this.selected.set(new Set());
    this.corrections.set({});
    this.nodeEdits.set({});
    this.attentionOnly.set(false);
    const form = new FormData();
    form.append('file', f);
    const entity = this.entity();
    this.api.postForm<MatrixPreview | CatalogPreview>(`/responsibility/${entity}/import/preview`, form).subscribe({
      next: (res) => {
        this.loading.set(false);
        if (entity === 'matrix') {
          const pv = res as MatrixPreview;
          this.matrixPreview.set(pv);
          this.selected.set(new Set(pv.rows.map((r) => r.key)));
        } else {
          const pv = res as CatalogPreview;
          this.catalogPreview.set(pv);
          this.selected.set(new Set(pv.nodes.map((n) => n.key)));
        }
      },
      error: (err) => {
        this.loading.set(false);
        this.showError(err);
      },
    });
  }

  protected async commitMatrix(): Promise<void> {
    const pv = this.matrixPreview();
    if (!pv || this.selected().size === 0 || this.committing()) return;
    if (!await this.confirmDestructiveMode()) return;
    const payload = buildMatrixCommit(
      pv.rows, this.selected(), this.corrections(), this.mode(), this.missing(), this.createDrafts()
    );
    this.sendCommit(
      '/responsibility/matrix/import/commit',
      splitMatrixCommit(payload, COMMIT_CHUNK_ROWS, crypto.randomUUID())
    );
  }

  protected async commitCatalog(): Promise<void> {
    const pv = this.catalogPreview();
    if (!pv || this.selected().size === 0 || this.committing()) return;
    if (!await this.confirmDestructiveMode()) return;
    const payload = buildCatalogCommit(pv.nodes, this.selected(), this.corrections(), this.mode());
    this.sendCommit(
      '/responsibility/catalog/import/commit',
      splitCatalogCommit(payload, COMMIT_CHUNK_ROWS, crypto.randomUUID())
    );
  }

  /** `replace` and `wipe` delete what isn't in the file — one click on the
   *  import button must not be enough for that. `merge` only adds. */
  private confirmDestructiveMode(): Promise<boolean> {
    const mode = this.mode();
    if (mode === 'merge') return Promise.resolve(true);
    return this.dialogs.ask({
      title: this.translate.instant('respImport.mode.' + mode),
      message: this.translate.instant(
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
    this.committing.set(true);
    from(parts).pipe(
      concatMap((p, i) => {
        if (parts.length > 1) this.commitProgress.set({ chunk: i + 1, chunks: parts.length });
        return this.api.post<CommitSummary | { pending: true }>(url, p);
      }),
      last()
    ).subscribe({
      next: (sum) => this.finishCommit(sum as CommitSummary),
      error: (err) => {
        this.committing.set(false);
        this.commitProgress.set(null);
        this.showError(err);
      },
    });
  }

  private finishCommit(sum: CommitSummary): void {
    this.committing.set(false);
    this.commitProgress.set(null);
    this.matrixPreview.set(null);
    this.catalogPreview.set(null);
    this.selected.set(new Set());
    this.summary.set(sum);
    this.toast.success(this.translate.instant('respImport.toast.done'));
    this.catalog.reload();
    this.matrix.reload();
  }

  protected reset(): void {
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
