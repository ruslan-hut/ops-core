import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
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
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

const KIND_ORDER = ['process', 'subprocess', 'task', 'position', 'employee', 'document', 'concept', 'direction', 'defect', 'edge'];
const STATES: GraphPlanState[] = ['new', 'linked', 'unchanged', 'changed', 'conflict', 'missing'];
const MAX_RENDERED = 800;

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
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    TranslateModule, FormsModule, RouterLink,
    CardComponent, SectionComponent, ButtonComponent, IconComponent, EyebrowComponent, BadgeComponent,
    SegComponent, SelectComponent, FieldHelpDirective, HelpTipComponent,
  ],
  template: `
    <div class="gi">
      <header class="gi__head">
        <div>
          <ds-eyebrow domain="process" scope="org" />
          <h1 class="ds-h1">{{ 'graphImport.title' | translate }}</h1>
          <p class="gi__lede">{{ 'graphImport.lede' | translate }}</p>
        </div>
        <ds-button variant="ghost" size="sm" routerLink="/graph">
          <ds-icon ds-button-leading name="hub" [size]="18" />
          {{ 'graphImport.toGraph' | translate }}
        </ds-button>
      </header>

      @if (store.meta(); as meta) {
        <ds-card padding="md" class="gi__current">
          <ds-icon name="history" [size]="18" />
          <span>{{ 'graphImport.current' | translate: { built: meta.passport.built, v: meta.passport.v, by: meta.importedBy } }}</span>
          @if ((meta.consistency?.length ?? 0) > 0) {
            <ds-badge variant="danger">{{ 'graphImport.consistency.count' | translate: { n: meta.consistency!.length } }}</ds-badge>
          }
        </ds-card>
      }

      <ds-section [heading]="'graphImport.source.heading' | translate" [eyebrow]="'graphImport.source.eyebrow' | translate">
        <ds-card padding="lg">
          <div class="gi__form">
            <div class="gi__file" [dsFieldHelp]="'fieldHelp.graph.file' | translate">
              <input #fileInput type="file" class="gi__file-input" accept=".json,application/json"
                     [attr.aria-label]="'graphImport.source.chooseFile' | translate" (change)="onFile($event)" />
              <ds-button variant="secondary" (click)="fileInput.click()">
                <ds-icon ds-button-leading name="attach_file" [size]="18" />
                {{ 'graphImport.source.chooseFile' | translate }}
              </ds-button>
              <ds-help-tip />
              @if (file(); as f) { <span class="gi__file-name">{{ f.name }}</span> }
            </div>
            <div class="gi__actions">
              <ds-button variant="primary" [disabled]="!file() || loading()" (click)="previewFile()">
                <ds-icon ds-button-leading name="search" [size]="18" />
                {{ 'graphImport.actions.preview' | translate }}
              </ds-button>
              <ds-button variant="secondary" [disabled]="loading()" (click)="previewDrive()">
                <ds-icon ds-button-leading name="cloud_download" [size]="18" />
                {{ 'graphImport.actions.drive' | translate }}
              </ds-button>
            </div>
          </div>
        </ds-card>
      </ds-section>

      @if (loading()) {
        <ds-card padding="lg"><div class="gi__center"><ds-icon name="hourglass_top" [size]="32" /><span>{{ 'graphImport.loading' | translate }}</span></div></ds-card>
      }

      @if (errorText(); as err) {
        <ds-card padding="md" class="gi__error"><ds-icon name="error" [size]="20" /><span>{{ err }}</span></ds-card>
      }

      @if (result(); as res) {
        <ds-section [heading]="'graphImport.result.heading' | translate">
          <ds-card padding="lg">
            <div class="gi__stats">
              @for (r of resultRows(res); track r.key) {
                <div class="gi__stat">
                  <span class="ds-metric ds-tabular">{{ r.written }}</span>
                  <span class="ds-caption">{{ ('graphImport.kinds.' + r.key) | translate }}</span>
                  @if (r.kept || r.deleted || r.detached) {
                    <span class="gi__stat-sub">{{ 'graphImport.result.sub' | translate: { kept: r.kept, deleted: r.deleted, detached: r.detached } }}</span>
                  }
                </div>
              }
            </div>
            <p class="gi__hint">{{ 'graphImport.result.done' | translate: { built: res.passport.built } }}</p>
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
                @for (m of p.consistency.slice(0, 50); track $index) {
                  <li><code>{{ m.node }}</code> · {{ m.counter }}: {{ 'graphImport.consistency.row' | translate: { build: m.build, derived: m.derived } }}</li>
                }
              </ul>
            }
            @if (skipped().length > 0) {
              <p class="gi__hint">{{ 'graphImport.skippedEdges' | translate: { list: skipped().join(', ') } }}</p>
            }
          </ds-card>
        </ds-section>

        <ds-section [heading]="'graphImport.kinds.heading' | translate">
          <ds-card padding="none" class="gi__desktop">
            <table class="gi__table">
              <thead>
                <tr>
                  <th>{{ 'graphImport.kinds.kind' | translate }}</th>
                  @for (s of states; track s) { <th class="ds-tabular">{{ ('graphImport.states.' + s) | translate }}</th> }
                </tr>
              </thead>
              <tbody>
                @for (k of kindRows(); track k.kind) {
                  <tr>
                    <td>{{ ('graphImport.kinds.' + k.kind) | translate }}</td>
                    <td class="ds-tabular">{{ k.plan.new }}</td>
                    <td class="ds-tabular">{{ k.plan.linked }}</td>
                    <td class="ds-tabular">{{ k.plan.unchanged }}</td>
                    <td class="ds-tabular">{{ k.plan.changed }}</td>
                    <td class="ds-tabular" [class.gi__warn]="k.plan.conflicts > 0">{{ k.plan.conflicts }}</td>
                    <td class="ds-tabular" [class.gi__warn]="k.plan.missing > 0">{{ k.plan.missing }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </ds-card>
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

        @if (p.unmatched.length > 0 || p.remembered.length > 0) {
          <ds-section [heading]="'graphImport.unmatched.heading' | translate" [eyebrow]="'graphImport.unmatched.eyebrow' | translate">
            <ds-card padding="md">
              @if (p.unmatched.length > 0) { <p class="gi__hint">{{ 'graphImport.unmatched.intro' | translate }}</p> }
              <ul class="gi__rows">
                @for (u of p.unmatched; track u.kind + u.raw) {
                  <li class="gi__row">
                    <ds-badge variant="neutral">{{ ('graph.kind.' + u.kind) | translate }}</ds-badge>
                    <span class="gi__raw">{{ u.raw }}</span>
                    @if (u.kind === 'position') {
                      <ds-select class="gi__pick" [options]="positionOptions()" [ngModel]="corrections.positions?.[u.raw] ?? ''" [clearable]="true"
                                 [placeholder]="'graphImport.unmatched.pick' | translate" (valueChange)="setCorrection('positions', u.raw, $event)" />
                    } @else if (u.kind === 'employee') {
                      <ds-select class="gi__pick" [options]="employeeOptions()" [ngModel]="corrections.employees?.[u.raw] ?? ''" [clearable]="true"
                                 [placeholder]="'graphImport.unmatched.pick' | translate" (valueChange)="setCorrection('employees', u.raw, $event)" />
                    } @else {
                      <span class="gi__hint">{{ 'graphImport.unmatched.asText' | translate }}</span>
                    }
                  </li>
                }
              </ul>
              @if (p.remembered.length > 0) {
                <p class="gi__hint gi__sub-intro">{{ 'graphImport.unmatched.remembered.intro' | translate }}</p>
                <ul class="gi__rows">
                  @for (r of p.remembered; track r.kind + r.raw) {
                    <li class="gi__row">
                      <ds-badge variant="neutral">{{ ('graph.kind.' + r.kind) | translate }}</ds-badge>
                      <span class="gi__raw">{{ r.raw }}</span>
                      <ds-badge variant="accent">{{ ('graphImport.unmatched.remembered.' + r.source) | translate }}</ds-badge>
                      <ds-select class="gi__pick" [options]="r.kind === 'position' ? positionOptions() : employeeOptions()"
                                 [ngModel]="rememberedValue(r)" [clearable]="true"
                                 [placeholder]="'graphImport.unmatched.pick' | translate"
                                 (valueChange)="setCorrection(r.kind === 'position' ? 'positions' : 'employees', r.raw, $event, true)" />
                    </li>
                  }
                </ul>
              }
              <ds-button variant="secondary" size="sm" [disabled]="loading()" (click)="replan()">{{ 'graphImport.actions.replan' | translate }}</ds-button>
            </ds-card>
          </ds-section>
        }

        @if (p.sheetDuplicates.length > 0) {
          <ds-section [heading]="'graphImport.duplicates.heading' | translate" [eyebrow]="'graphImport.duplicates.eyebrow' | translate">
            <ds-card padding="md">
              <p class="gi__hint">{{ 'graphImport.duplicates.intro' | translate }}</p>
              <div class="gi__bulk">
                <ds-button variant="ghost" size="sm" (click)="dropAll(true)">{{ 'graphImport.duplicates.all' | translate }}</ds-button>
                <ds-button variant="ghost" size="sm" [disabled]="dropRows().size === 0" (click)="dropAll(false)">{{ 'graphImport.duplicates.clear' | translate }}</ds-button>
              </div>
              <ul class="gi__rows">
                @for (d of p.sheetDuplicates; track d.rowId) {
                  <li class="gi__row">
                    <label class="gi__check">
                      <input type="checkbox" [checked]="dropRows().has(d.rowId)" (change)="toggleDrop(d.rowId)"
                             [attr.aria-label]="'graphImport.duplicates.drop' | translate" />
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
                <div class="gi__bulk">
                  <ds-button variant="ghost" size="sm" (click)="detachAll(true)">{{ 'graphImport.empty.all' | translate }}</ds-button>
                  <ds-button variant="ghost" size="sm" [disabled]="detach().size === 0" (click)="detachAll(false)">{{ 'graphImport.empty.clear' | translate }}</ds-button>
                </div>
              }
              <ul class="gi__rows">
                @for (e of p.emptySubprocesses; track e.processId + e.subprocessId) {
                  <li class="gi__row">
                    @if (e.inFile) {
                      <span class="gi__item-name">{{ e.subprocessName }}</span>
                      <span class="gi__hint">{{ e.processName }} · {{ 'graphImport.empty.inFile' | translate }}</span>
                    } @else {
                      <label class="gi__check">
                        <input type="checkbox" [checked]="detach().has(detachKey(e))" (change)="toggleDetach(e)"
                               [attr.aria-label]="'graphImport.empty.detach' | translate" />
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
            <ds-seg [options]="kindOptions()" [value]="kindFilter()" (change)="kindFilter.set($event)" [inline]="true" />
            <ds-seg [options]="stateOptions()" [value]="stateFilter()" (change)="stateFilter.set($event)" [inline]="true" />
          </div>
          @if (items().length === 0) {
            <ds-card padding="md"><p class="gi__hint">{{ 'graphImport.items.none' | translate }}</p></ds-card>
          }
          <ul class="gi__rows">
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
                  <ds-seg class="gi__decision" [options]="decisionOptions()" [value]="overwrite().has(it.key) ? 'file' : 'keep'"
                          (change)="setDecision(it.key, $event)" [inline]="true" />
                }
              </li>
            }
          </ul>
          @if (itemsTruncated()) { <p class="gi__hint">{{ 'graphImport.items.truncated' | translate: { n: MAX_RENDERED } }}</p> }
        </ds-section>

        <ds-section [heading]="'graphImport.commit.heading' | translate">
          <ds-card padding="lg">
            <div class="gi__commit">
              <div class="gi__mode" [dsFieldHelp]="'fieldHelp.graph.mode' | translate">
                <label class="gi__radio"><input type="radio" name="mode" value="merge" [checked]="mode() === 'merge'" (change)="mode.set('merge')" /><span>{{ 'graphImport.mode.merge' | translate }}</span></label>
                <label class="gi__radio"><input type="radio" name="mode" value="replace" [checked]="mode() === 'replace'" (change)="mode.set('replace')" /><span>{{ 'graphImport.mode.replace' | translate }}</span></label>
                <ds-help-tip />
              </div>
              <p class="gi__hint">{{ ('graphImport.mode.' + mode() + 'Hint') | translate }}</p>
              <p class="gi__hint">{{ 'graphImport.commit.summary' | translate: { conflicts: totals().conflicts, overwrite: overwrite().size, missing: totals().missing } }}</p>
              @if (dropRows().size > 0 || detach().size > 0) {
                <p class="gi__hint">{{ 'graphImport.commit.cleanup' | translate: { rows: dropRows().size, subs: detach().size } }}</p>
              }
              <ds-button variant="primary" [disabled]="loading()" (click)="commit()">
                <ds-icon ds-button-leading name="publish" [size]="18" />
                {{ 'graphImport.actions.commit' | translate }}
              </ds-button>
            </div>
          </ds-card>
        </ds-section>
      }
    </div>
  `,
  styles: [`
    .gi { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1200px; width: 100%; margin-inline: auto; box-sizing: border-box; }
    @media (min-width: 768px) { .gi { padding: 2rem; } }
    .gi__head { display: flex; flex-wrap: wrap; gap: .75rem 1rem; align-items: flex-start; justify-content: space-between; }
    .gi__lede { margin: .25rem 0 0; color: var(--text-secondary); max-width: 60ch; }
    .gi__current, .gi__error, .gi__ok { display: flex; align-items: center; gap: .5rem; flex-wrap: wrap; }
    .gi__error { color: var(--status-blocked-fg); }
    .gi__ok { color: var(--status-done-fg); margin: 0; }
    .gi__form { display: flex; flex-direction: column; gap: .75rem; }
    .gi__file { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
    .gi__file-input { position: absolute; width: 1px; height: 1px; opacity: 0; }
    .gi__file-name { color: var(--text-secondary); font-size: .875rem; }
    .gi__actions { display: flex; flex-wrap: wrap; gap: .5rem; }
    .gi__center { display: flex; flex-direction: column; align-items: center; gap: .5rem; color: var(--text-muted); }
    .gi__hint { margin: 0; color: var(--text-muted); font-size: .85rem; }
    .gi__stats { display: grid; grid-template-columns: repeat(2, 1fr); gap: .75rem; margin-bottom: .75rem; }
    .gi__stat { display: flex; flex-direction: column; }
    .gi__stat-sub { font-size: .72rem; color: var(--text-muted); }
    .gi__passport { display: grid; grid-template-columns: auto 1fr; gap: .25rem .75rem; margin: 0; font-size: .875rem; }
    .gi__passport dt { color: var(--text-muted); }
    .gi__passport dd { margin: 0; overflow-wrap: anywhere; }
    .gi__mismatch { margin: .5rem 0 0; padding-left: 1.2rem; font-size: .85rem; }
    .gi__table { width: 100%; border-collapse: collapse; font-size: .875rem; }
    .gi__table th, .gi__table td { padding: .5rem .75rem; text-align: left; border-bottom: 1px solid var(--border-subtle); }
    .gi__table th:not(:first-child), .gi__table td:not(:first-child) { text-align: right; }
    .gi__warn { color: var(--status-review-fg); font-weight: 600; }
    .gi__desktop { display: none; }
    .gi__mobile { display: flex; flex-direction: column; gap: .5rem; }
    .gi__kind-dl { display: grid; grid-template-columns: auto 1fr; gap: .15rem .75rem; margin: .5rem 0 0; font-size: .85rem; }
    .gi__kind-dl dd { margin: 0; text-align: right; }
    .gi__rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: .4rem; }
    .gi__row { display: flex; flex-wrap: wrap; align-items: center; gap: .4rem .6rem; padding: .5rem .6rem; border: 1px solid var(--border-subtle);
               border-radius: var(--radius-sm, 4px); background: var(--surface-raised); font-size: .875rem; }
    .gi__raw { font-weight: 500; }
    .gi__pick { min-width: 16rem; flex: 1; }
    .gi__item-name { font-weight: 500; overflow-wrap: anywhere; }
    .gi__fields { width: 100%; margin: 0; padding-left: 1rem; font-size: .8rem; color: var(--text-secondary); }
    .gi__portal { color: var(--text-muted); }
    .gi__file-val { color: var(--text-primary); }
    .gi__decision { width: 100%; }
    .gi__sub-intro { margin: .75rem 0 .375rem; }
    .gi__bulk { display: flex; flex-wrap: wrap; gap: .25rem; margin: .5rem 0; }
    .gi__check { display: inline-flex; align-items: center; gap: .5rem; cursor: pointer; min-height: 32px; }
    .gi__check input { accent-color: var(--accent); }
    .gi__dup { width: 100%; display: grid; grid-template-columns: auto 1fr; gap: .125rem .625rem; margin: 0; font-size: .8125rem; color: var(--text-secondary); }
    .gi__dup dt { color: var(--text-muted); }
    .gi__dup dd { margin: 0; overflow-wrap: anywhere; }
    .gi__filters { display: flex; flex-wrap: wrap; gap: .5rem; margin-bottom: .5rem; }
    .gi__commit { display: flex; flex-direction: column; gap: .5rem; align-items: flex-start; }
    .gi__mode { display: flex; gap: 1rem; align-items: center; flex-wrap: wrap; }
    .gi__radio { display: inline-flex; align-items: center; gap: .35rem; cursor: pointer; }
    @media (min-width: 768px) {
      .gi__stats { grid-template-columns: repeat(4, 1fr); }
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

  protected readonly MAX_RENDERED = MAX_RENDERED;
  protected readonly states = STATES;
  protected readonly file = signal<File | null>(null);
  protected readonly loading = signal(false);
  protected readonly errorText = signal('');
  protected readonly plan = signal<GraphPlan | null>(null);
  protected readonly result = signal<GraphImportResult | null>(null);
  protected readonly mode = signal<'merge' | 'replace'>('merge');
  protected readonly overwrite = signal<Set<string>>(new Set());
  protected readonly kindFilter = signal('all');
  protected readonly stateFilter = signal('attention');
  protected readonly dropRows = signal<Set<string>>(new Set());
  protected readonly detach = signal<Set<string>>(new Set());
  protected corrections: GraphCorrections = {};

  ngOnInit(): void {
    this.store.loadMeta().subscribe({ error: () => {} });
    this.org.ensureLoaded().subscribe({ error: () => {} });
    this.users.load().subscribe({ error: () => {} });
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

  protected readonly totals = computed(() => {
    let conflicts = 0, missing = 0;
    for (const k of this.kindRows()) { conflicts += k.plan.conflicts; missing += k.plan.missing; }
    return { conflicts, missing };
  });

  protected readonly skipped = computed(() => Object.entries(this.plan()?.skippedEdges ?? {}).map(([k, v]) => `${k}: ${v}`));

  protected readonly kindOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [{ value: 'all', label: this.translate.instant('common.all') }, ...this.kindRows().map((k) => ({ value: k.kind, label: this.translate.instant('graphImport.kinds.' + k.kind) }))];
  });

  protected readonly stateOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'attention', label: this.translate.instant('graphImport.states.attention') },
      ...STATES.map((s) => ({ value: s, label: this.translate.instant('graphImport.states.' + s) })),
    ];
  });

  protected readonly decisionOptions = computed<DsSegOption[]>(() => {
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

  protected readonly items = computed(() => this.filtered().slice(0, MAX_RENDERED));
  protected readonly itemsTruncated = computed(() => this.filtered().length > MAX_RENDERED);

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

  protected resultRows(res: GraphImportResult): { key: string; written: number; kept: number; deleted: number; detached: number }[] {
    const keys = ['nodes', 'rows', 'documents', 'concepts', 'directions', 'defects', 'edges'] as const;
    return keys.map((k) => ({ key: k, written: res[k].written, kept: res[k].kept, deleted: res[k].deleted, detached: res[k].detached }));
  }

  protected onFile(ev: Event): void {
    const input = ev.target as HTMLInputElement;
    this.file.set(input.files?.[0] ?? null);
    this.plan.set(null);
    this.result.set(null);
  }

  protected previewFile(): void {
    const f = this.file();
    if (!f) return;
    this.start();
    this.store.previewFile(f).subscribe({ next: (p) => this.applyPlan(p), error: (err) => this.fail(err) });
  }

  protected previewDrive(): void {
    this.start();
    this.store.previewDrive().subscribe({ next: (p) => this.applyPlan(p), error: (err) => this.fail(err) });
  }

  protected replan(): void {
    const p = this.plan();
    if (!p) return;
    this.start();
    this.store.replan(p.sessionId, this.corrections).subscribe({ next: (np) => this.applyPlan(np), error: (err) => this.fail(err) });
  }

  /**
   * A cleared unmatched pick is just dropped; a cleared remembered one is
   * sent as an empty id, which tells the server to forget it.
   */
  protected setCorrection(kind: 'positions' | 'employees', raw: string, value: string, remembered = false): void {
    const map = { ...(this.corrections[kind] ?? {}) };
    if (value) map[raw] = value;
    else if (remembered) map[raw] = '';
    else delete map[raw];
    this.corrections = { ...this.corrections, [kind]: map };
  }

  protected rememberedValue(r: GraphRemembered): string {
    const map = this.corrections[r.kind === 'position' ? 'positions' : 'employees'] ?? {};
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

  protected async commit(): Promise<void> {
    const p = this.plan();
    if (!p) return;
    if (this.mode() === 'replace' || this.overwrite().size > 0 || this.dropRows().size > 0 || this.detach().size > 0) {
      const ok = await this.confirm.ask({ message: this.translate.instant('graphImport.confirm.commit'), danger: true });
      if (!ok) return;
    }
    this.start();
    this.store.commit({
      sessionId: p.sessionId, mode: this.mode(), overwrite: Array.from(this.overwrite()),
      deleteMissing: this.mode() === 'replace', corrections: this.corrections,
      dropRows: Array.from(this.dropRows()),
      detach: Array.from(this.detach()).map((k) => {
        const [process, subprocess] = k.split('|');
        return { process, subprocess };
      }),
    }).subscribe({
      next: (res) => {
        this.loading.set(false);
        this.result.set(res);
        this.plan.set(null);
        this.overwrite.set(new Set());
        this.dropRows.set(new Set());
        this.detach.set(new Set());
        this.corrections = {};
        this.toast.success(this.translate.instant('graphImport.toast.done'));
        this.store.loadMeta().subscribe({ error: () => {} });
      },
      error: (err) => this.fail(err),
    });
  }

  private start(): void {
    this.loading.set(true);
    this.errorText.set('');
    this.result.set(null);
  }

  private applyPlan(p: GraphPlan): void {
    this.loading.set(false);
    this.plan.set(p);
    this.overwrite.set(new Set());
    // Keep only the checks the new plan still offers.
    const dups = new Set(p.sheetDuplicates.map((d) => d.rowId));
    this.dropRows.set(new Set(Array.from(this.dropRows()).filter((id) => dups.has(id))));
    const subs = new Set(p.emptySubprocesses.filter((e) => !e.inFile).map((e) => this.detachKey(e)));
    this.detach.set(new Set(Array.from(this.detach()).filter((k) => subs.has(k))));
    this.stateFilter.set('attention');
  }

  private fail(err: unknown): void {
    this.loading.set(false);
    const e = err as { error?: { error?: string; code?: string; details?: { got?: string; want?: string } } };
    const code = e?.error?.code ?? '';
    const key = 'graphImport.error.' + code;
    const t = this.translate.instant(key, e?.error?.details ?? {});
    this.errorText.set(t !== key ? t : (e?.error?.error ?? this.translate.instant('common.error')));
  }
}
