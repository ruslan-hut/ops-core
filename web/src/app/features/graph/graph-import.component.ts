import { ChangeDetectionStrategy, Component, OnInit, computed, inject, linkedSignal, signal } from '@angular/core';
import { Observable } from 'rxjs';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { GraphStore } from '../../state/graph.store';
import { OrgStore } from '../../state/org.store';
import { UsersStore } from '../../state/users.store';
import { TranslationService } from '../../core/i18n/translation.service';
import {
  GraphCorrections, GraphEmptySubprocess, GraphImportResult, GraphKindPlan, GraphPlan, GraphPlanItem, GraphPlanState, GraphRemembered,
} from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { SegComponent } from '../../../ui/primitives/seg.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

const KIND_ORDER = ['process', 'subprocess', 'task', 'position', 'employee', 'document', 'concept', 'direction', 'defect', 'edge'];
const STATES: GraphPlanState[] = ['new', 'linked', 'unchanged', 'changed', 'conflict', 'missing'];
const PAGE_SIZE = 50;

/**
 * graph.json import wizard: upload the architect's build (or pull it from
 * the Drive folder) → the server stages it and returns the plan — per kind
 * what is new, linked, unchanged, changed, in conflict with a local edit,
 * or missing from the file — plus the build's own consistency check →
 * decide keep/overwrite per conflict, match what the matcher could not →
 * commit. The portal keeps the truth afterwards; the next build comes in
 * the same way.
 */
@Component({
  selector: 'op-graph-import',
  host: { '(window:beforeunload)': 'beforeUnload($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    TranslateModule, FormsModule, RouterLink,
    CardComponent, SectionComponent, ButtonComponent, IconComponent, PageComponent, BadgeComponent,
    SegComponent, SelectComponent, FieldHelpDirective, HelpTipComponent,
  ],
  template: `
    <ds-page [heading]="'graphImport.title' | translate"
             [back]="{ label: 'nav.graph' | translate, link: '/graph' }">
      <p class="gi__lede ds-hide-phone">{{ 'graphImport.lede' | translate }}</p>

      @for (key of issues(); track key) {
        <div class="gi__error" role="alert">
          {{ ('graphImport.failed.' + key) | translate }}
          <ds-button size="sm" variant="secondary" (click)="loadReference(key)">{{ 'graphImport.retry' | translate }}</ds-button>
        </div>
      }
      @if (store.meta(); as meta) {
        <ds-card padding="md" class="gi__current">
          <ds-icon name="history" [size]="18" />
          <span>{{ 'graphImport.current' | translate: { built: meta.passport.built, v: meta.passport.v, by: meta.importedBy } }}</span>
          @if ((meta.consistency?.length ?? 0) > 0) {
            <ds-badge variant="danger">{{ 'graphImport.consistency.count' | translate: { n: meta.consistency!.length } }}</ds-badge>
          }
        </ds-card>
      }

      <ds-section class="gi__source" [heading]="'graphImport.source.heading' | translate" [eyebrow]="'graphImport.source.eyebrow' | translate">
        <ds-card padding="lg">
          <div class="gi__form">
            <div class="gi__file" [dsFieldHelp]="'fieldHelp.graph.file' | translate">
              <input #fileInput type="file" hidden [disabled]="loading()" accept=".json,application/json"
                     [attr.aria-label]="'graphImport.source.chooseFile' | translate" (change)="onFile($event)" />
              <ds-button variant="secondary" [disabled]="loading()" (click)="fileInput.click()">
                <ds-icon ds-button-leading name="attach_file" [size]="18" />
                {{ 'graphImport.source.chooseFile' | translate }}
              </ds-button>
              <ds-help-tip />
              @if (file(); as f) { <span class="gi__file-name">{{ f.name }}</span> }
            </div>
            <div class="gi__actions">
              <ds-button variant="primary" [disabled]="!file() || loading()" (click)="preview('file')">
                <ds-icon ds-button-leading name="search" [size]="18" />
                {{ 'graphImport.actions.preview' | translate }}
              </ds-button>
              <ds-button variant="secondary" [disabled]="loading()" (click)="preview('drive')">
                <ds-icon ds-button-leading name="cloud_download" [size]="18" />
                {{ 'graphImport.actions.drive' | translate }}
              </ds-button>
            </div>
          </div>
        </ds-card>
      </ds-section>

      @if (loading() && !plan()) {
        <ds-card padding="lg"><div class="gi__center" role="status"><ds-icon name="hourglass_top" [size]="32" /><span>{{ 'graphImport.loading' | translate }}</span></div></ds-card>
      }

      @if (!plan() && errorText(); as err) {
        <ds-card padding="md" class="gi__error" role="alert"><ds-icon name="error" [size]="20" /><span>{{ err }}</span></ds-card>
      }

      @if (result(); as res) {
        <ds-section [heading]="'graphImport.result.heading' | translate">
          <ds-card padding="lg">
            <div class="ds-stats">
              @for (r of resultRows(res); track r.key) {
                <div class="gi__stat">
                  <span class="ds-metric ds-tabular">{{ r.written }}</span>
                  <span class="ds-caption">{{ ('graphImport.kinds.' + r.key) | translate }}</span>
                  @if (r.kept || r.deleted || r.detached || r.skipped) {
                    <span class="gi__stat-sub">{{ 'graphImport.result.sub' | translate: { kept: r.kept, deleted: r.deleted, detached: r.detached, skipped: r.skipped } }}</span>
                  }
                </div>
              }
            </div>
            <p class="gi__hint">{{ 'graphImport.retargeted' | translate: { n: res.retargeted } }}</p>
            <p class="gi__hint" role="status">{{ 'graphImport.result.done' | translate: { built: res.passport.built } }}</p>
            <ds-button variant="primary" size="sm" routerLink="/graph">{{ 'graphImport.toGraph' | translate }}</ds-button>
          </ds-card>
        </ds-section>
      }

      @if (plan(); as p) {
        <ds-section [heading]="'graphImport.passport.heading' | translate">
          <ds-card padding="md">
            <dl class="gi__passport">
              <dt>{{ 'graphImport.passport.built' | translate }}</dt><dd>{{ p.passport.built }}</dd>
              <dt>{{ 'graphImport.passport.version' | translate }}</dt><dd>{{ p.passport.v }}</dd>
              <dt>{{ 'graphImport.passport.contract' | translate }}</dt><dd>{{ p.passport.contract }}</dd>
              <dt>{{ 'graphImport.passport.builder' | translate }}</dt><dd>{{ p.passport.builder }}</dd>
              <dt>{{ 'graphImport.passport.scope' | translate }}</dt><dd>{{ p.passport.scope }}</dd>
              @if (p.previous; as prev) {
                <dt>{{ 'graphImport.passport.previous' | translate }}</dt><dd>{{ prev.built }} · {{ prev.v }}</dd>
              }
            </dl>
          </ds-card>
        </ds-section>

        <ds-section [heading]="'graphImport.consistency.heading' | translate" [eyebrow]="'graphImport.consistency.eyebrow' | translate">
          <ds-card padding="md">
            @if (p.consistency.length === 0) {
              <p class="gi__ok"><ds-icon name="check_circle" [size]="18" />{{ 'graphImport.consistency.clean' | translate }}</p>
            } @else {
              <p class="gi__hint">{{ 'graphImport.consistency.intro' | translate: { n: p.consistency.length } }}</p>
              <ul class="gi__mismatch">
                @for (m of p.consistency.slice(0, mismatchLimit()); track $index) {
                  <li><code>{{ m.node }}</code> · {{ m.counter }}: {{ 'graphImport.consistency.row' | translate: { build: m.build, derived: m.derived } }}</li>
                }
              </ul>
              @if (p.consistency.length > mismatchLimit()) {
                <ds-button size="sm" variant="secondary" (click)="showMore()">{{ 'graphImport.more' | translate }}</ds-button>
              }
            }
            @if (skipped().length > 0) {
              <p class="gi__hint">{{ 'graphImport.skippedEdges' | translate: { list: skipped().join(', ') } }}</p>
            }
          </ds-card>
        </ds-section>

        <ds-section [heading]="'graphImport.kinds.heading' | translate">
          <div class="ds-table-wrap gi__desktop">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'graphImport.kinds.kind' | translate }}</th>
                  @for (s of states; track s) { <th class="ds-table__num">{{ ('graphImport.states.' + s) | translate }}</th> }
                </tr>
              </thead>
              <tbody>
                @for (k of kindRows(); track k.kind) {
                  <tr>
                    <td>{{ ('graphImport.kinds.' + k.kind) | translate }}</td>
                    <td class="ds-table__num">{{ k.plan.new }}</td>
                    <td class="ds-table__num">{{ k.plan.linked }}</td>
                    <td class="ds-table__num">{{ k.plan.unchanged }}</td>
                    <td class="ds-table__num">{{ k.plan.changed }}</td>
                    <td class="ds-table__num" [class.gi__warn]="k.plan.conflicts > 0">{{ k.plan.conflicts }}</td>
                    <td class="ds-table__num" [class.gi__warn]="k.plan.missing > 0">{{ k.plan.missing }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <div class="gi__mobile">
            @for (k of kindRows(); track k.kind) {
              <ds-card padding="md">
                <strong>{{ ('graphImport.kinds.' + k.kind) | translate }}</strong>
                <dl class="gi__kind-dl">
                  @for (s of states; track s) {
                    <dt>{{ ('graphImport.states.' + s) | translate }}</dt><dd class="ds-tabular">{{ count(k.plan, s) }}</dd>
                  }
                </dl>
              </ds-card>
            }
          </div>
        </ds-section>

        @if (p.unmatched.length > 0 || p.remembered.length > 0 || manualMatches().length > 0) {
          <ds-section [heading]="'graphImport.unmatched.heading' | translate" [eyebrow]="'graphImport.unmatched.eyebrow' | translate">
            <ds-card padding="md">
              @if (p.unmatched.length > 0) { <p class="gi__hint">{{ 'graphImport.unmatched.intro' | translate }}</p> }
              <ul class="gi__rows" [attr.inert]="loading() ? '' : null">
                @for (u of p.unmatched; track u.kind + u.raw) {
                  <li class="gi__row">
                    <ds-badge variant="neutral">{{ ('graph.kind.' + u.kind) | translate }}</ds-badge>
                    <span class="gi__raw">{{ u.raw }}</span>
                    @if (u.kind === 'position') {
                      <ds-select class="gi__pick" [ariaLabel]="u.raw" [options]="positionOptions()" [ngModel]="corrections().positions?.[u.raw] ?? ''" [clearable]="true"
                                 [placeholder]="'graphImport.unmatched.pick' | translate" (valueChange)="setCorrection('positions', u.raw, $event)" />
                    } @else if (u.kind === 'employee') {
                      <ds-select class="gi__pick" [ariaLabel]="u.raw" [options]="employeeOptions()" [ngModel]="corrections().employees?.[u.raw] ?? ''" [clearable]="true"
                                 [placeholder]="'graphImport.unmatched.pick' | translate" (valueChange)="setCorrection('employees', u.raw, $event)" />
                    } @else {
                      <span class="gi__hint">{{ 'graphImport.unmatched.asText' | translate }}</span>
                    }
                  </li>
                }
              </ul>
              @if (manualMatches().length) {
                <ul class="gi__rows" [attr.inert]="loading() ? '' : null">
                  @for (m of manualMatches(); track m.kind + m.raw) {
                    <li class="gi__row">
                      <ds-badge variant="neutral">{{ ('graph.kind.' + m.kind) | translate }}</ds-badge>
                      <span class="gi__raw">{{ m.raw }}</span>
                      <ds-select class="gi__pick" [ariaLabel]="m.raw" [options]="m.kind === 'position' ? positionOptions() : employeeOptions()"
                                 [ngModel]="m.id" [clearable]="true" [placeholder]="'graphImport.unmatched.pick' | translate"
                                 (valueChange)="setCorrection(m.group, m.raw, $event, m.remembered)" />
                    </li>
                  }
                </ul>
              }
              @if (p.remembered.length > 0) {
                <p class="gi__hint gi__sub-intro">{{ 'graphImport.unmatched.remembered.intro' | translate }}</p>
                <ul class="gi__rows" [attr.inert]="loading() ? '' : null">
                  @for (r of p.remembered; track r.kind + r.raw) {
                    <li class="gi__row">
                      <ds-badge variant="neutral">{{ ('graph.kind.' + r.kind) | translate }}</ds-badge>
                      <span class="gi__raw">{{ r.raw }}</span>
                      <ds-badge variant="accent">{{ ('graphImport.unmatched.remembered.' + r.source) | translate }}</ds-badge>
                      <ds-select class="gi__pick" [ariaLabel]="r.raw" [options]="r.kind === 'position' ? positionOptions() : employeeOptions()"
                                 [ngModel]="rememberedValue(r)" [clearable]="true"
                                 [placeholder]="'graphImport.unmatched.pick' | translate"
                                 (valueChange)="setCorrection(r.kind === 'position' ? 'positions' : 'employees', r.raw, $event, true)" />
                    </li>
                  }
                </ul>
              }
              @if (operation() === 'replan') {
                @if (loading()) { <p role="status">{{ 'graphImport.loading' | translate }}</p> }
                @if (errorText()) { <p role="alert" class="gi__error">{{ errorText() }}</p> }
                @if (decisionsReset()) { <p role="status">{{ 'graphImport.recheck' | translate }}</p> }
              }
              <ds-button variant="secondary" size="sm" [disabled]="loading()" (click)="replan()">{{ 'graphImport.actions.replan' | translate }}</ds-button>
            </ds-card>
          </ds-section>
        }

        @if (p.sheetDuplicates.length > 0) {
          <ds-section [heading]="'graphImport.duplicates.heading' | translate" [eyebrow]="'graphImport.duplicates.eyebrow' | translate">
            <ds-card padding="md">
              <p class="gi__hint">{{ 'graphImport.duplicates.intro' | translate }}</p>
              <div class="gi__bulk" [attr.inert]="loading() ? '' : null">
                <ds-button variant="ghost" size="sm" (click)="dropAll(true)">{{ 'graphImport.duplicates.all' | translate }}</ds-button>
                <ds-button variant="ghost" size="sm" [disabled]="dropRows().size === 0" (click)="dropAll(false)">{{ 'graphImport.duplicates.clear' | translate }}</ds-button>
              </div>
              <ul class="gi__rows" [attr.inert]="loading() ? '' : null">
                @for (d of p.sheetDuplicates; track d.rowId) {
                  <li class="gi__row">
                    <label class="gi__check">
                      <input type="checkbox" [checked]="dropRows().has(d.rowId)" (change)="toggleDrop(d.rowId)"
                             [attr.aria-label]="('graphImport.duplicates.drop' | translate) + ' ' + d.task + ' ' + d.rowId" />
                      <span class="gi__item-name">{{ d.task }}</span>
                    </label>
                    <code>{{ d.graphId }}</code>
                    <dl class="gi__dup">
                      <dt>{{ 'graphImport.duplicates.inSheets' | translate }}</dt>
                      <dd>{{ d.process || '—' }} / {{ d.subprocess || ('graphImport.duplicates.noSub' | translate) }}</dd>
                      <dt>{{ 'graphImport.duplicates.inGraph' | translate }}</dt>
                      <dd>{{ d.graphSubprocess || ('graphImport.duplicates.noSub' | translate) }}</dd>
                    </dl>
                  </li>
                }
              </ul>
            </ds-card>
          </ds-section>
        }

        @if (p.emptySubprocesses.length > 0) {
          <ds-section [heading]="'graphImport.empty.heading' | translate" [eyebrow]="'graphImport.empty.eyebrow' | translate">
            <ds-card padding="md">
              <p class="gi__hint">{{ 'graphImport.empty.intro' | translate }}</p>
              @if (detachable().length > 0) {
                <div class="gi__bulk" [attr.inert]="loading() ? '' : null">
                  <ds-button variant="ghost" size="sm" (click)="detachAll(true)">{{ 'graphImport.empty.all' | translate }}</ds-button>
                  <ds-button variant="ghost" size="sm" [disabled]="detach().size === 0" (click)="detachAll(false)">{{ 'graphImport.empty.clear' | translate }}</ds-button>
                </div>
              }
              <ul class="gi__rows" [attr.inert]="loading() ? '' : null">
                @for (e of p.emptySubprocesses; track e.processId + e.subprocessId) {
                  <li class="gi__row">
                    @if (e.inFile) {
                      <span class="gi__item-name">{{ e.subprocessName }}</span>
                      <span class="gi__hint">{{ e.processName }} · {{ 'graphImport.empty.inFile' | translate }}</span>
                    } @else {
                      <label class="gi__check">
                        <input type="checkbox" [checked]="detach().has(detachKey(e))" (change)="toggleDetach(e)"
                               [attr.aria-label]="('graphImport.empty.detach' | translate) + ' ' + e.processName + ' ' + e.subprocessName" />
                        <span class="gi__item-name">{{ e.subprocessName }}</span>
                      </label>
                      <span class="gi__hint">{{ e.processName }}</span>
                    }
                  </li>
                }
              </ul>
            </ds-card>
          </ds-section>
        }

        <ds-section [heading]="'graphImport.items.heading' | translate">
          <div class="gi__filters">
            <ds-select [ariaLabel]="'graphImport.kinds.kind' | translate" [options]="kindOptions()" [ngModel]="kindFilter()" (valueChange)="kindFilter.set($event)" />
            <ds-select [ariaLabel]="'graphImport.state' | translate" [options]="stateOptions()" [ngModel]="stateFilter()" (valueChange)="stateFilter.set($event)" />
          </div>
          @if (truncated()) { <p class="gi__hint">{{ 'graphImport.truncated' | translate }}</p> }
          @if (pages() > 1) {
            <div class="gi__bulk" [attr.inert]="loading() ? '' : null">
              <ds-button variant="secondary" size="sm" [disabled]="page() === 0" (click)="page.set(page() - 1)">{{ 'graphImport.prev' | translate }}</ds-button>
              <span role="status">{{ page() + 1 }} / {{ pages() }}</span>
              <ds-button variant="secondary" size="sm" [disabled]="page() + 1 >= pages()" (click)="page.set(page() + 1)">{{ 'graphImport.next' | translate }}</ds-button>
            </div>
          }
          @if (items().length === 0) {
            <ds-card padding="md"><p class="gi__hint">{{ 'graphImport.items.none' | translate }}</p></ds-card>
          }
          <ul class="gi__rows" [attr.inert]="loading() ? '' : null">
            @for (it of items(); track it.kind + it.key) {
              <li class="gi__row gi__item">
                <ds-badge [variant]="stateVariant(it.state)">{{ ('graphImport.states.' + it.state) | translate }}</ds-badge>
                <ds-badge variant="neutral">{{ ('graphImport.kinds.' + it.kind) | translate }}</ds-badge>
                <span class="gi__item-name">{{ it.name }}</span>
                @if (it.graphId) { <code>{{ it.graphId }}</code> }
                @if (it.fields?.length) {
                  <ul class="gi__fields">
                    @for (f of it.fields; track f.name) {
                      <li><strong>{{ f.name }}</strong>: <span class="gi__portal">{{ f.portal || '—' }}</span> → <span class="gi__file-val">{{ f.file || '—' }}</span></li>
                    }
                  </ul>
                }
                @if (it.state === 'conflict') {
                  <ds-seg class="gi__decision" [ariaLabel]="it.name + ' ' + it.key" [options]="isDeletion(it) ? deletionOptions() : decisionOptions()" [value]="overwrite().has(it.key) ? 'file' : 'keep'"
                          (change)="setDecision(it.key, $event)" [inline]="true" />
                }
              </li>
            }
          </ul>
        </ds-section>

        <ds-section [heading]="'graphImport.commit.heading' | translate">
          <ds-card padding="lg">
            <div class="gi__commit">
              <div class="gi__mode" [attr.inert]="loading() ? '' : null" [dsFieldHelp]="'fieldHelp.graph.mode' | translate">
                <label class="gi__radio"><input type="radio" name="mode" value="merge" [checked]="mode() === 'merge'" (change)="mode.set('merge')" /><span>{{ 'graphImport.mode.merge' | translate }}</span></label>
                <label class="gi__radio"><input type="radio" name="mode" value="replace" [checked]="mode() === 'replace'" (change)="mode.set('replace')" /><span>{{ 'graphImport.mode.replace' | translate }}</span></label>
                <ds-help-tip />
              </div>
              <p class="gi__hint">{{ ('graphImport.mode.' + mode() + 'Hint') | translate }}</p>
              <p class="gi__hint">{{ 'graphImport.commit.summary' | translate: { conflicts: totals().conflicts, overwrite: impact().overwrite, deleted: impact().deleted, missing: totals().missing } }}</p>
              @if (dropRows().size > 0 || detach().size > 0) {
                <p class="gi__hint">{{ 'graphImport.commit.cleanup' | translate: { rows: dropRows().size, subs: detach().size } }}</p>
              }
              @if (decisionsReset()) { <p role="status">{{ 'graphImport.recheck' | translate }}</p> }
              @if (pending()) {
                <p role="status">{{ 'graphImport.pending' | translate }}</p>
                <ds-button variant="secondary" [disabled]="loading()" (click)="replan()">{{ 'graphImport.actions.replan' | translate }}</ds-button>
              }
              @if (loading()) { <p role="status">{{ (operation() === 'commit' ? 'graphImport.saving' : 'graphImport.loading') | translate }}</p> }
              @if (errorText()) { <p class="gi__error" role="alert">{{ errorText() }}</p> }
              <ds-button variant="primary" [disabled]="loading() || pending()" (click)="commit()">
                <ds-icon ds-button-leading name="publish" [size]="18" />
                {{ 'graphImport.actions.commit' | translate }}
              </ds-button>
            </div>
          </ds-card>
        </ds-section>
      }
    </ds-page>
  `,
  styles: [`
    .gi__source { max-width: 44rem; }
    .gi__lede { margin: 0; color: var(--text-secondary); max-width: 48rem; }
    .gi__current, .gi__error, .gi__ok { display: flex; align-items: center; gap: .5rem; flex-wrap: wrap; }
    .gi__error { color: var(--status-blocked-fg); }
    .gi__ok { color: var(--status-done-fg); margin: 0; }
    .gi__form { display: flex; flex-direction: column; gap: .75rem; }
    .gi__file { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
    .gi__file-name, .gi__raw, .gi__fields, .gi__mismatch, code { overflow-wrap: anywhere; min-width: 0; }
    .gi__file-name { color: var(--text-secondary); font-size: .875rem; }
    .gi__actions { display: flex; flex-wrap: wrap; gap: .5rem; }
    .gi__center { display: flex; flex-direction: column; align-items: center; gap: .5rem; color: var(--text-muted); }
    .gi__hint { margin: 0; color: var(--text-muted); font-size: .85rem; }
    .gi__stat { display: flex; flex-direction: column; }
    .gi__stat-sub { font-size: .72rem; color: var(--text-muted); }
    .gi__passport { display: grid; grid-template-columns: auto 1fr; gap: .25rem .75rem; margin: 0; font-size: .875rem; }
    .gi__passport dt { color: var(--text-muted); }
    .gi__passport dd { margin: 0; overflow-wrap: anywhere; }
    .gi__mismatch { margin: .5rem 0 0; padding-left: 1.2rem; font-size: .85rem; }
    .gi__warn { color: var(--status-review-fg); font-weight: 600; }
    .gi__desktop { display: none; }
    .gi__mobile { display: flex; flex-direction: column; gap: .5rem; }
    .gi__kind-dl { display: grid; grid-template-columns: auto 1fr; gap: .15rem .75rem; margin: .5rem 0 0; font-size: .85rem; }
    .gi__kind-dl dd { margin: 0; text-align: right; }
    .gi__rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: .4rem; }
    .gi__row { display: flex; flex-wrap: wrap; align-items: center; gap: .4rem .6rem; padding: .5rem .6rem; border: 1px solid var(--border-subtle);
               border-radius: var(--radius-sm, 4px); background: var(--surface-raised); font-size: .875rem; }
    .gi__raw { font-weight: 500; }
    .gi__pick { min-width: min(16rem, 100%); flex: 1; }
    .gi__item-name { font-weight: 500; overflow-wrap: anywhere; }
    .gi__fields { width: 100%; margin: 0; padding-left: 1rem; font-size: .8rem; color: var(--text-secondary); }
    .gi__portal { color: var(--text-muted); }
    .gi__file-val { color: var(--text-primary); }
    .gi__decision { width: 100%; }
    .gi__sub-intro { margin: .75rem 0 .375rem; }
    .gi__bulk { align-items: center; display: flex; flex-wrap: wrap; gap: .25rem; margin: .5rem 0; }
    .gi__check { display: inline-flex; align-items: center; gap: .5rem; cursor: pointer; min-height: 32px; }
    .gi__check input { accent-color: var(--accent); }
    .gi__dup { width: 100%; display: grid; grid-template-columns: auto 1fr; gap: .125rem .625rem; margin: 0; font-size: .8125rem; color: var(--text-secondary); }
    .gi__dup dt { color: var(--text-muted); }
    .gi__dup dd { margin: 0; overflow-wrap: anywhere; }
    .gi__filters ds-select { flex: 1 1 14rem; }
    .gi__filters { display: flex; flex-wrap: wrap; gap: .5rem; margin-bottom: .5rem; }
    .gi__commit { display: flex; flex-direction: column; gap: .5rem; align-items: flex-start; }
    .gi__mode { display: flex; gap: 1rem; align-items: center; flex-wrap: wrap; }
    .gi__radio { min-height: 40px; display: inline-flex; align-items: center; gap: .35rem; cursor: pointer; }
    @media (min-width: 768px) {
      .gi__desktop { display: block; }
      .gi__mobile { display: none; }
    }
  `],
})
export class GraphImportComponent implements OnInit {
  protected readonly store = inject(GraphStore);
  private readonly org = inject(OrgStore);
  private readonly users = inject(UsersStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);

  protected readonly states = STATES;
  protected readonly file = signal<File | null>(null);
  protected readonly loading = signal(false);
  protected readonly plan = signal<GraphPlan | null>(null);
  protected readonly result = signal<GraphImportResult | null>(null);
  protected readonly mode = signal<'merge' | 'replace'>('merge');
  protected readonly overwrite = signal<Set<string>>(new Set());
  protected readonly kindFilter = signal('all');
  protected readonly stateFilter = signal('attention');
  protected readonly dropRows = signal<Set<string>>(new Set());
  protected readonly detach = signal<Set<string>>(new Set());
  protected readonly pending = signal(false);
  protected readonly decisionsReset = signal(false);
  protected readonly corrections = signal<GraphCorrections>({});
  protected readonly issues = signal<string[]>([]);
  protected readonly operation = signal<'preview' | 'replan' | 'commit'>('preview');
  protected readonly failure = signal<{ code: string; details?: Record<string, string> } | null>(null);
  protected readonly errorText = computed(() => {
    this.i18n.lang();
    const error = this.failure();
    if (!error) return '';
    const key = 'graphImport.error.' + error.code;
    const message = this.translate.instant(key, error.details);
    return message === key ? this.translate.instant('common.error') : message;
  });

  ngOnInit(): void {
    this.loadReference('meta');
    this.loadReference('positions');
    this.loadReference('employees');
  }

  protected loadReference(key: string): void {
    this.issues.update(keys => keys.filter(k => k !== key));
    const request: Observable<unknown> = key === 'meta' ? this.store.loadMeta()
      : key === 'positions' ? this.org.ensureLoaded() : this.users.load();
    request.subscribe({ error: err => {
      if (key !== 'meta' || err.status !== 404) this.issues.update(keys => [...new Set([...keys, key])]);
    } });
  }

  private dirty(): boolean {
    return !!this.plan() && (this.mode() === 'replace' || !!this.overwrite().size ||
      !!this.dropRows().size || !!this.detach().size ||
      Object.values(this.corrections()).some(map => Object.keys(map).length > 0));
  }

  canLeave(): boolean | Promise<boolean> {
    if (this.loading() && this.operation() === 'commit') return false;
    return !this.dirty() || this.confirm.ask({ message: this.translate.instant('graphImport.discard'), danger: true });
  }

  protected beforeUnload(event: BeforeUnloadEvent): void {
    if (this.dirty() || (this.loading() && this.operation() === 'commit')) event.preventDefault();
  }

  protected readonly positionOptions = computed<DsSelectOption[]>(() =>
    this.org.units().filter((u) => u.kind === 'position').map((u) => ({ value: u.id, label: u.name, hint: u.path, inactive: !u.active })));

  protected readonly employeeOptions = computed<DsSelectOption[]>(() =>
    this.users.users().filter((u) => !!u.email).map((u) => ({ value: u.email, label: u.name || u.email, hint: u.email })));

  protected readonly detachable = computed(() => (this.plan()?.emptySubprocesses ?? []).filter((e) => !e.inFile));

  protected readonly kindRows = computed(() => {
    const p = this.plan();
    if (!p) return [];
    return KIND_ORDER.filter((k) => p.kinds[k]).map((k) => ({ kind: k, plan: p.kinds[k] }));
  });

  protected readonly truncated = computed(() => this.kindRows().some(k => k.plan.truncated));
  private readonly rememberedKeys = new Set<string>();
  protected readonly manualMatches = computed(() => {
    const p = this.plan();
    const visible = new Set([...(p?.unmatched ?? []), ...(p?.remembered ?? [])].map(m => m.kind + m.raw));
    return (['positions', 'employees'] as const).flatMap(group => {
      const kind = group === 'positions' ? 'position' : 'employee';
      return Object.entries(this.corrections()[group] ?? {}).filter(([raw]) => !visible.has(kind + raw))
        .map(([raw, id]) => ({ group, kind, raw, id, remembered: this.rememberedKeys.has(group + raw) }));
    });
  });

  protected readonly totals = computed(() => {
    let conflicts = 0, missing = 0;
    for (const k of this.kindRows()) { conflicts += k.plan.conflicts; missing += k.plan.missing; }
    return { conflicts, missing };
  });

  protected readonly skipped = computed(() => Object.entries(this.plan()?.skippedEdges ?? {}).map(([k, v]) => `${k}: ${v}`));

  protected readonly kindOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [{ value: 'all', label: this.translate.instant('common.all') }, ...this.kindRows().map((k) => ({ value: k.kind, label: this.translate.instant('graphImport.kinds.' + k.kind) }))];
  });

  protected readonly stateOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'attention', label: this.translate.instant('graphImport.states.attention') },
      ...STATES.map((s) => ({ value: s, label: this.translate.instant('graphImport.states.' + s) })),
    ];
  });

  protected readonly decisionOptions = computed(() => {
    this.i18n.lang();
    return [
      { value: 'keep', label: this.translate.instant('graphImport.decision.keep') },
      { value: 'file', label: this.translate.instant('graphImport.decision.file') },
    ];
  });

  private readonly allItems = computed(() => {
    const p = this.plan();
    if (!p) return [] as (GraphPlanItem & { kind: string })[];
    const out: (GraphPlanItem & { kind: string })[] = [];
    for (const k of KIND_ORDER) {
      for (const it of p.kinds[k]?.items ?? []) out.push({ ...it, kind: k });
    }
    return out;
  });

  private readonly filtered = computed(() => {
    const kind = this.kindFilter();
    const state = this.stateFilter();
    return this.allItems().filter((it) =>
      (kind === 'all' || it.kind === kind) &&
      (state === 'attention' ? (it.state === 'conflict' || it.state === 'missing' || it.state === 'changed') : it.state === state));
  });

  protected readonly page = linkedSignal(() => { this.filtered(); return 0; });
  protected readonly pages = computed(() => Math.ceil(this.filtered().length / PAGE_SIZE));
  protected readonly items = computed(() => this.filtered().slice(this.page() * PAGE_SIZE, (this.page() + 1) * PAGE_SIZE));
  protected readonly mismatchLimit = linkedSignal(() => { this.plan(); return PAGE_SIZE; });
  protected showMore(): void { this.mismatchLimit.update(n => n + PAGE_SIZE); }
  protected readonly deletionOptions = computed(() => [
    this.decisionOptions()[0], { value: 'file', label: this.translate.instant('graphImport.remove') },
  ]);

  protected count(k: GraphKindPlan, s: GraphPlanState): number {
    switch (s) {
      case 'new': return k.new;
      case 'linked': return k.linked;
      case 'unchanged': return k.unchanged;
      case 'changed': return k.changed;
      case 'conflict': return k.conflicts;
      case 'missing': return k.missing;
    }
  }

  protected stateVariant(s: GraphPlanState): 'accent' | 'neutral' | 'danger' | 'success' {
    switch (s) {
      case 'new': return 'success';
      case 'conflict': return 'danger';
      case 'missing': return 'danger';
      case 'changed': return 'accent';
      default: return 'neutral';
    }
  }

  protected resultRows(res: GraphImportResult) {
    const keys = ['nodes', 'rows', 'documents', 'concepts', 'directions', 'defects', 'edges'] as const;
    return keys.map((k) => ({ key: k, ...res[k] }));
  }

  private resetPlan(): void {
    this.plan.set(null);
    this.mode.set('merge');
    this.rememberedKeys.clear();
    this.corrections.set({});
    this.pending.set(false);
    this.decisionsReset.set(false);
    this.overwrite.set(new Set());
    this.dropRows.set(new Set());
    this.detach.set(new Set());
    this.kindFilter.set('all');
    this.stateFilter.set('attention');
  }

  protected async onFile(ev: Event): Promise<void> {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file || this.loading() || (this.dirty() && !await this.canLeave())) return;
    this.resetPlan();
    this.file.set(file);
    this.result.set(null);
    this.failure.set(null);
  }

  protected async preview(source: 'file' | 'drive'): Promise<void> {
    const file = source === 'file' ? this.file() : null;
    if (this.loading() || (source === 'file' && !file) || (this.dirty() && !await this.canLeave())) return;
    this.resetPlan();
    this.file.set(file);
    this.start('preview');
    const request = file ? this.store.previewFile(file) : this.store.previewDrive();
    request.subscribe({ next: p => this.applyPlan(p), error: err => this.fail(err) });
  }

  protected replan(): void {
    const p = this.plan();
    if (!p || this.loading()) return;
    this.start('replan');
    this.store.replan(p.sessionId, this.corrections()).subscribe({
      next: np => this.applyPlan(np), error: err => this.fail(err),
    });
  }

  /**
   * A cleared unmatched pick is just dropped; a cleared remembered one is
   * sent as an empty id, which tells the server to forget it.
   */
  protected setCorrection(kind: 'positions' | 'employees', raw: string, value: string, remembered = false): void {
    const map = { ...(this.corrections()[kind] ?? {}) };
    if (value) map[raw] = value;
    else if (remembered || this.rememberedKeys.has(kind + raw)) map[raw] = '';
    else delete map[raw];
    this.corrections.update(current => ({ ...current, [kind]: map }));
    this.pending.set(true);
  }

  protected rememberedValue(r: GraphRemembered): string {
    const map = this.corrections()[r.kind === 'position' ? 'positions' : 'employees'] ?? {};
    return r.raw in map ? map[r.raw] : r.id;
  }

  protected toggleDrop(rowId: string): void {
    const next = new Set(this.dropRows());
    if (next.has(rowId)) next.delete(rowId); else next.add(rowId);
    this.dropRows.set(next);
  }

  protected dropAll(on: boolean): void {
    this.dropRows.set(on ? new Set((this.plan()?.sheetDuplicates ?? []).map((d) => d.rowId)) : new Set());
  }

  protected detachKey(e: GraphEmptySubprocess): string {
    return e.processId + '|' + e.subprocessId;
  }

  protected toggleDetach(e: GraphEmptySubprocess): void {
    const next = new Set(this.detach());
    const k = this.detachKey(e);
    if (next.has(k)) next.delete(k); else next.add(k);
    this.detach.set(next);
  }

  protected detachAll(on: boolean): void {
    this.detach.set(on ? new Set(this.detachable().map((e) => this.detachKey(e))) : new Set());
  }

  protected setDecision(key: string, v: string): void {
    const next = new Set(this.overwrite());
    if (v === 'file') next.add(key); else next.delete(key);
    this.overwrite.set(next);
  }

  protected isDeletion(it: GraphPlanItem): boolean {
    return !!it.fields?.some(f => f.name === 'presence' && f.file === 'absent');
  }

  protected readonly impact = computed(() => {
    const replace = this.mode() === 'replace';
    const kinds = this.plan()?.kinds;
    const drops = this.allItems().filter(it => it.state === 'conflict' && this.overwrite().has(it.key) && this.isDeletion(it)).length;
    return {
      overwrite: this.overwrite().size - drops,
      deleted: drops + (replace ? (kinds?.['edge']?.missing ?? 0) + (kinds?.['defect']?.missing ?? 0) : 0),
      detached: replace ? kinds?.['task']?.missing ?? 0 : 0,
      rows: this.dropRows().size, subs: this.detach().size,
      forgotten: Object.values(this.corrections()).reduce((n, map) => n + Object.values(map).filter(v => !v).length, 0),
    };
  });

  protected async commit(): Promise<void> {
    const p = this.plan();
    if (!p || this.loading() || this.pending()) return;
    const impact = this.impact();
    if (this.mode() === 'replace' || Object.values(impact).some(Boolean)) {
      const message = this.translate.instant('graphImport.confirm.commit', impact);
      if (!await this.confirm.ask({ message, danger: true }) || p !== this.plan() ||
          impact !== this.impact() || this.pending() || this.loading()) return;
    }
    this.start('commit');
    this.store.commit({
      sessionId: p.sessionId, mode: this.mode(), overwrite: Array.from(this.overwrite()),
      deleteMissing: this.mode() === 'replace', corrections: this.corrections(),
      dropRows: Array.from(this.dropRows()),
      detach: Array.from(this.detach()).map((k) => {
        const [process, subprocess] = k.split('|');
        return { process, subprocess };
      }),
    }).subscribe({
      next: (res) => {
        this.loading.set(false);
        this.result.set(res);
        this.resetPlan();
        this.toast.success(this.translate.instant('graphImport.toast.done'));
        this.loadReference('meta');
      },
      error: (err) => this.fail(err),
    });
  }

  private start(operation: 'preview' | 'replan' | 'commit'): void {
    this.operation.set(operation);
    this.loading.set(true);
    this.failure.set(null);
    this.result.set(null);
  }

  private applyPlan(p: GraphPlan): void {
    const previous = this.plan();
    if (previous && previous.sessionId !== p.sessionId) this.resetPlan();
    const selected = this.overwrite();
    const reviewed = new Map(this.allItems().filter(it => selected.has(it.key)).map(it => [it.key, JSON.stringify(it)]));
    for (const r of p.remembered) this.rememberedKeys.add((r.kind === 'position' ? 'positions' : 'employees') + r.raw);
    this.plan.set(p);
    const retained = new Set(this.allItems().filter(it => it.state === 'conflict' &&
      reviewed.get(it.key) === JSON.stringify(it)).map(it => it.key));
    this.decisionsReset.set(retained.size !== selected.size);
    this.overwrite.set(retained);
    const dups = new Set(p.sheetDuplicates.map(d => d.rowId));
    this.dropRows.update(ids => new Set([...ids].filter(id => dups.has(id))));
    const subs = new Set(this.detachable().map(e => this.detachKey(e)));
    this.detach.update(keys => new Set([...keys].filter(k => subs.has(k))));
    if (!p.kinds[this.kindFilter()] || this.decisionsReset()) this.kindFilter.set('all');
    this.stateFilter.set('attention');
    this.pending.set(false);
    this.loading.set(false);
  }

  private fail(err: unknown): void {
    this.loading.set(false);
    const error = (err as { error?: { code?: string; details?: Record<string, string> } })?.error;
    if (error?.code === 'session_expired') this.resetPlan();
    this.failure.set({ code: error?.code ?? '', details: error?.details });
  }
}
