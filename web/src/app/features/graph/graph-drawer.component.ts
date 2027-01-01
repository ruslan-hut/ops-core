import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, input, output, signal, untracked } from '@angular/core';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { Observable, Subscription, map } from 'rxjs';
import { DatePipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { GraphStore } from '../../state/graph.store';
import { TranslationService } from '../../core/i18n/translation.service';
import {
  DEFECT_KEYS, GRAPH_KIND_META, GraphDefect, GraphEdge, GraphEnvelope, GraphHistoryRow, GraphKind, GraphNeighborhood, LINK_CLASSES
} from '../../shared/models';
import { dialogOpen } from '../../../ui/overlay';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';

type Tab = 'overview' | 'edges' | 'defects' | 'history';

class GraphRows<T> {
  readonly rows = signal<T[]>([]);
  readonly state = signal<'idle' | 'loading' | 'ready' | 'failed'>('idle');
  private request?: Subscription;
  private read?: () => Observable<T[]>;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.clear());
  }

  clear(): void {
    this.request?.unsubscribe();
    this.read = undefined;
    this.rows.set([]);
    this.state.set('idle');
  }

  load(read: () => Observable<T[]>): void {
    this.clear();
    this.read = read;
    this.state.set('loading');
    this.request = read().subscribe({
      next: rows => { this.rows.set(rows); this.state.set('ready'); },
      error: () => this.state.set('failed'),
    });
  }

  retry(): void {
    if (this.read && this.state() === 'failed') this.load(this.read);
  }
}

/** Which numbers of a card the overview shows first, in this order. */
const NUMBER_ORDER = [
  'tasks', 'tasksNoDoc', 'tasksNoDocExclWrong', 'tasksNoCover', 'subprocesses', 'zeroAnySubs', 'zeroCoverSubs',
  'positions', 'documents', 'links', 'tasksAll', 'positionsAll', 'processes', 'definedBy', 'assumedBy',
  'reliesOn', 'reliedOnBy', 'matches', 'defects', 'open', 'materials', 'attached', 'unattached',
];

/**
 * The entity drawer: the node's card (numbers, facts, the lists behind the
 * numbers), its stored edges with their classes, the defects touching it
 * and its history. Editors get the controls; everyone else reads. Follows
 * the task-panel drawer pattern (scrim, --z-drawer, Esc defers to dialogs).
 */
@Component({
  selector: 'op-graph-drawer',
  host: { '(document:keydown.escape)': 'onEscape($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CdkTrapFocus, TranslateModule, FormsModule, DatePipe, ButtonComponent, IconComponent, ChipComponent, BadgeComponent, InputComponent, SelectComponent],
  template: `
    <div class="gd__scrim" (click)="requestClose()" role="presentation"></div>
    <aside cdkTrapFocus [cdkTrapFocusAutoCapture]="true" class="gd" role="dialog" aria-modal="true" [attr.aria-label]="card().name">
      <header class="gd__head">
        <div class="gd__title-wrap">
          <span class="gd__kind"><ds-icon [name]="kindIcon()" [size]="16" />{{ kindLabel() | translate }}</span>
          <h2 class="ds-h3 gd__title">{{ card().name || card().key }}</h2>
          <div class="gd__ids">
            <code>{{ nodeKey() }}</code>
            @if (card().meta?.['graphId']; as gid) { <code>{{ gid }}</code> }
            @if (card().error; as err) { <ds-badge variant="danger">{{ err }}</ds-badge> }
          </div>
        </div>
        <button cdkFocusInitial type="button" class="gd__close" [disabled]="busy()" (click)="requestClose()" [attr.aria-label]="'common.close' | translate">
          <ds-icon name="close" [size]="20" />
        </button>
      </header>

      <nav class="gd__tabs" role="tablist">
        @for (t of tabs; track t.key) {
          <button type="button" role="tab" class="gd__tab" [class.gd__tab--active]="tab() === t.key"
                  [attr.aria-selected]="tab() === t.key" (click)="tab.set(t.key)">
            {{ t.labelKey | translate }}
            @if (t.count() !== null) { <span class="gd__count ds-tabular">{{ t.count() }}</span> }
          </button>
        }
      </nav>

      @if (store.error()) {
        <div class="gd__notice" role="alert">
          {{ ('graph.error.' + store.error()) | translate }}
          <ds-button size="sm" variant="secondary" (click)="store.reloadNode()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      <div class="gd__body" [attr.inert]="busy() ? '' : null" [attr.aria-busy]="busy()">
        @if (activeRead(); as read) {
          @if (read.state() === 'loading') {
            <p role="status" class="gd__hint">{{ 'common.loading' | translate }}</p>
          } @else if (read.state() === 'failed') {
            <div role="alert">
              {{ 'graph.tabFailed' | translate }}
              <ds-button size="sm" variant="secondary" (click)="read.retry()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
        }
        @switch (tab()) {
          @case ('overview') {
            @if (card().hint; as hint) { <p class="gd__hint">{{ hint }}</p> }
            @if (numbers().length > 0) {
              <div class="gd__numbers">
                @for (n of numbers(); track n.key) {
                  <div class="gd__num">
                    <span class="ds-metric ds-tabular">{{ n.value }}</span>
                    <span class="ds-caption">{{ n.label }}</span>
                  </div>
                }
              </div>
            }
            @if (metaRows().length > 0) {
              <dl class="gd__meta">
                @for (m of metaRows(); track m.key) {
                  <dt>{{ m.label }}</dt>
                  <dd>
                    @if (m.url) { <a [href]="m.url" target="_blank" rel="noopener">{{ m.value }}</a> }
                    @else { {{ m.value }} }
                  </dd>
                }
              </dl>
            }
            @for (group of listGroups(); track group.kind) {
              <section class="gd__group">
                <h3 class="gd__group-title">{{ group.label }} <span class="gd__count ds-tabular">{{ group.rows.length }}</span></h3>
                <ul class="gd__rows">
                  @for (row of group.rows; track $index) {
                    <li class="gd__row">
                      @if (row.key) {
                        <button type="button" class="gd__link" (click)="navigate.emit(row.key)">{{ row.title }}</button>
                      } @else {
                        <span>{{ row.title }}</span>
                      }
                      @if (row.count !== undefined) { <span class="gd__row-count ds-tabular">{{ row.count }}</span> }
                      @if (row.cls) { <ds-chip variant="status" [token]="classToken(row.cls)" size="sm">{{ classLabel(row.cls) | translate }}</ds-chip> }
                      @if (row.url) { <a class="gd__ext" [href]="row.url" target="_blank" rel="noopener" [attr.aria-label]="'graph.drawer.open' | translate"><ds-icon name="open_in_new" [size]="14" /></a> }
                      @if (row.byClass) { <span class="gd__byclass">{{ row.byClass }}</span> }
                    </li>
                  }
                </ul>
              </section>
            }
            @if (card().completeness.shown < card().completeness.total) {
              <p class="gd__hint">{{ 'graph.drawer.shown' | translate: { shown: card().completeness.shown, total: card().completeness.total } }}</p>
            }
            @if (conflict()) {
              <p role="alert" class="gd__hint">{{ 'graph.conflict' | translate }}</p>
              <ds-button size="sm" variant="secondary" (click)="resetConflict()">{{ 'graph.useCurrent' | translate }}</ds-button>
            }
            @if (editor() && kind() === 'document') {
              <section class="gd__group">
                <h3 class="gd__group-title">{{ 'graph.drawer.docFields' | translate }}</h3>
                <div class="gd__form">
                  <ds-select [label]="'graph.field.docType' | translate" [options]="docTypeOptions()" [ngModel]="docForm.docType" (valueChange)="editField('docType', $event)" />
                  <ds-select [label]="'graph.field.sensitivity' | translate" [options]="sensOptions()" [ngModel]="docForm.sensitivity" (valueChange)="editField('sensitivity', $event)" />
                  <ds-select [label]="'graph.field.structRead' | translate" [options]="structOptions()" [ngModel]="docForm.structRead" (valueChange)="editField('structRead', $event)" />
                  <ds-input [label]="'graph.field.docStatus' | translate" [ngModel]="docForm.docStatus" (valueChange)="editField('docStatus', $event)" />
                  <ds-button variant="primary" size="sm" [disabled]="!docDirty() || conflict() || blocked()" [loading]="busy()" (click)="saveDocFields()">{{ 'common.save' | translate }}</ds-button>
                </div>
              </section>
            }
            @if (editor() && kind() === 'process') {
              <section class="gd__group">
                <h3 class="gd__group-title">{{ 'graph.drawer.owner' | translate }}</h3>
                <div class="gd__form">
                  <ds-input [label]="'graph.field.ownerSearch' | translate" [ngModel]="ownerQuery()" (valueChange)="searchOwner($event)" />
                  @if (ownerRead.state() === 'loading') {
                    <span role="status">{{ 'common.loading' | translate }}</span>
                  } @else if (ownerRead.state() === 'failed') {
                    <div role="alert">
                      {{ 'graph.searchFailed' | translate }}
                      <ds-button size="sm" variant="secondary" (click)="ownerRead.retry()">{{ 'common.retry' | translate }}</ds-button>
                    </div>
                  } @else if (ownerRead.state() === 'ready' && !ownerOptions().length) {
                    <span role="status">{{ 'graph.noResults' | translate }}</span>
                  }
                  @if (ownerOptions().length > 0) {
                    <ds-select [label]="'graph.field.owner' | translate" [options]="ownerOptions()" [ngModel]="ownerPick()" (valueChange)="ownerPick.set($event)" />
                  }
                  <ds-button variant="primary" size="sm" [disabled]="!ownerPick() || conflict() || blocked()" [loading]="busy()" (click)="saveOwner()">{{ 'common.save' | translate }}</ds-button>
                </div>
              </section>
            }
          }
          @case ('edges') {
            @if (editor() && edgeTypeOptions().length) {
              <section class="gd__group">
                <h3 class="gd__group-title">{{ 'graph.drawer.addEdge' | translate }}</h3>
                <div class="gd__form">
                  <ds-select [label]="'graph.field.edgeType' | translate" [options]="edgeTypeOptions()" [ngModel]="edgeForm.r" (valueChange)="setRelation($event)" />
                  <ds-input [label]="'graph.field.target' | translate" [placeholder]="'graph.searchPlaceholder' | translate" [ngModel]="targetQuery()" (valueChange)="searchTarget($event)" />
                  @if (targetRead.state() === 'loading') {
                    <span role="status">{{ 'common.loading' | translate }}</span>
                  } @else if (targetRead.state() === 'failed') {
                    <div role="alert">
                      {{ 'graph.searchFailed' | translate }}
                      <ds-button size="sm" variant="secondary" (click)="targetRead.retry()">{{ 'common.retry' | translate }}</ds-button>
                    </div>
                  } @else if (targetRead.state() === 'ready' && !targetOptions().length) {
                    <span role="status">{{ 'graph.noResults' | translate }}</span>
                  }
                  @if (targetOptions().length > 0) {
                    <ds-select [label]="'graph.field.targetPick' | translate" [options]="targetOptions()" [ngModel]="edgeForm.target" (valueChange)="edgeForm.target = $event" />
                  }
                  @if (edgeForm.r === 'reg' || edgeForm.r === 'reg_proc') {
                    <ds-select [label]="'graph.field.class' | translate" [options]="classOptions()" [ngModel]="edgeForm.class" (valueChange)="edgeForm.class = $event" />
                  }
                  <ds-input [label]="'graph.field.why' | translate" [ngModel]="edgeForm.why" (valueChange)="edgeForm.why = $event" />
                  <ds-button variant="primary" size="sm" [disabled]="!edgeForm.target || blocked()" [loading]="busy()" (click)="addEdge()">{{ 'common.add' | translate }}</ds-button>
                </div>
              </section>
            }
            @if (edgesRead.state() === 'ready' && !edges().length) {
              <p class="gd__hint">{{ 'graph.drawer.noEdges' | translate }}</p>
            }
            <ul class="gd__rows">
              @for (e of edges(); track e.id) {
                <li class="gd__edge">
                  <div class="gd__edge-head">
                    <ds-badge variant="neutral">{{ ('graph.edge.' + e.r) | translate }}</ds-badge>
                    <button type="button" class="gd__link" (click)="navigate.emit(otherEnd(e).key)">{{ otherEndName(e) }}</button>
                    @if (e.class) { <ds-chip variant="status" [token]="classToken(e.class)" size="sm">{{ classLabel(e.class) | translate }}</ds-chip> }
                    @if (e.localEdit) { <ds-badge variant="accent">{{ 'graph.drawer.local' | translate }}</ds-badge> }
                    @if (e.status) { <ds-badge variant="success">{{ e.status }}</ds-badge> }
                  </div>
                  @if (e.why) { <p class="gd__why">{{ e.why }}</p> }
                  @if (e.evidence) { <p class="gd__why">{{ e.evidence }}</p> }
                  @if (editor() && !blocked()) {
                    <div class="gd__edge-actions">
                      @if (e.r === 'reg' || e.r === 'reg_proc') {
                        <ds-select [ariaLabel]="'graph.field.class' | translate" [options]="classOptions()" [ngModel]="e.class ?? ''" (valueChange)="setClass(e, $event)" />
                      }
                      @if (e.r === 'req' && !e.status) {
                        <ds-button variant="secondary" size="sm" (click)="confirmEdge(e)">{{ 'graph.actions.confirm' | translate }}</ds-button>
                      }
                      <ds-button variant="danger" size="sm" (click)="removeEdge(e)">{{ 'common.remove' | translate }}</ds-button>
                    </div>
                  }
                </li>
              }
            </ul>
          }
          @case ('defects') {
            @if (editor()) {
              <section class="gd__group">
                <h3 class="gd__group-title">{{ 'graph.drawer.addDefect' | translate }}</h3>
                <div class="gd__form">
                  <ds-select [label]="'graph.field.defectKey' | translate" [options]="defectKeyOptions()" [ngModel]="defectForm.key" (valueChange)="defectForm.key = $event" />
                  <ds-input [label]="'graph.field.defectText' | translate" [ngModel]="defectForm.text" (valueChange)="defectForm.text = $event" />
                  <ds-input [label]="'graph.field.defectEffect' | translate" [ngModel]="defectForm.effect" (valueChange)="defectForm.effect = $event" />
                  <ds-button variant="primary" size="sm" [disabled]="!defectForm.key || !defectForm.text || !defectForm.effect || blocked()" [loading]="busy()" (click)="addDefect()">{{ 'common.add' | translate }}</ds-button>
                </div>
              </section>
            }
            @if (defectsRead.state() === 'ready' && !defects().length) {
              <p class="gd__hint">{{ 'graph.drawer.noDefects' | translate }}</p>
            }
            <ul class="gd__rows">
              @for (d of defects(); track d.id) {
                <li class="gd__defect" [class.gd__defect--resolved]="d.status === 'resolved'">
                  <div class="gd__edge-head">
                    <code>{{ d.id }}</code>
                    @if (d.ref) { <code>{{ d.ref }}</code> }
                    <ds-badge variant="neutral">{{ d.key }}</ds-badge>
                    @if (d.status === 'resolved') { <ds-badge variant="success">{{ 'graph.defect.resolved' | translate }}</ds-badge> }
                  </div>
                  <p>{{ d.text }}</p>
                  <p class="gd__why">{{ d.effect }}</p>
                  @if (d.resolution) { <p class="gd__why">{{ d.resolution }}</p> }
                  @if (editor() && !blocked() && d.status !== 'resolved') {
                    <ds-button variant="secondary" size="sm" (click)="resolveDefect(d)">{{ 'graph.actions.resolve' | translate }}</ds-button>
                  }
                </li>
              }
            </ul>
          }
          @case ('history') {
            @if (historyRead.state() === 'ready' && !history().length) {
              <p class="gd__hint">{{ 'graph.drawer.noHistory' | translate }}</p>
            }
            <ul class="gd__rows">
              @for (h of history(); track h.id) {
                <li class="gd__history">
                  <span class="gd__when">{{ h.at | date: 'dd.MM.yyyy HH:mm' }}</span>
                  <span class="gd__who">{{ h.by }}</span>
                  <ds-badge variant="neutral">{{ h.action }}</ds-badge>
                  @if (h.note) { <span class="gd__why">{{ h.note }}</span> }
                </li>
              }
            </ul>
          }
        }
      </div>
    </aside>
  `,
  styles: [`
    .gd__scrim { position: fixed; inset: 0; z-index: var(--z-drawer); background: var(--overlay-scrim); backdrop-filter: blur(2px); }
    .gd { position: fixed; top: 0; right: 0; bottom: 0; width: 100%; max-width: 560px; z-index: calc(var(--z-drawer) + 1);
          display: flex; flex-direction: column; background: var(--surface-overlay); border-left: 1px solid var(--border-subtle);
          box-shadow: var(--shadow-4); animation: gd-slide var(--motion-base) var(--motion-ease); }
    @keyframes gd-slide { from { transform: translateX(20px); opacity: 0; } to { transform: translateX(0); opacity: 1; } }
    .gd__head { display: flex; gap: .75rem; align-items: flex-start; padding: 1rem 1rem .5rem; border-bottom: 1px solid var(--border-subtle); }
    .gd__title-wrap { flex: 1; min-width: 0; }
    .gd__kind { display: inline-flex; align-items: center; gap: .3rem; color: var(--text-muted); font-size: .78rem; text-transform: uppercase; letter-spacing: .04em; }
    .gd__title { margin: .2rem 0; overflow-wrap: anywhere; }
    .gd__ids { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; }
    .gd__ids code { font-size: .72rem; color: var(--text-muted); }
    .gd__notice { padding: .75rem 1rem; }
    .gd__close { min-width: 40px; min-height: 40px; border: 0; background: none; color: var(--text-secondary); cursor: pointer; padding: .25rem; border-radius: var(--radius-sm, 4px); }
    .gd__close:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .gd__tabs { display: flex; background: var(--surface-sunken); border-bottom: 1px solid var(--border-subtle); overflow-x: auto; }
    .gd__tab { flex: 1; border: 0; border-bottom: 2px solid transparent; background: none; padding: .6rem .5rem; color: var(--text-secondary);
               font: inherit; font-size: .85rem; cursor: pointer; white-space: nowrap; display: inline-flex; gap: .35rem; justify-content: center; align-items: center; }
    .gd__tab--active { color: var(--accent); border-bottom-color: var(--accent); }
    .gd__count { font-size: .72rem; color: var(--text-muted); background: var(--surface-raised); border-radius: var(--radius-pill, 999px); padding: 0 .4rem; }
    .gd__body { flex: 1; overflow: auto; padding: .75rem 1rem 1.5rem; display: flex; flex-direction: column; gap: 1rem; }
    .gd__hint { margin: 0; color: var(--text-muted); font-size: .85rem; }
    .gd__numbers { display: grid; grid-template-columns: repeat(2, 1fr); gap: .5rem; }
    .gd__num { display: flex; flex-direction: column; padding: .5rem .6rem; border: 1px solid var(--border-subtle); border-radius: var(--radius-sm, 4px); background: var(--surface-raised); }
    .gd__meta { display: grid; grid-template-columns: auto 1fr; gap: .25rem .75rem; margin: 0; font-size: .85rem; }
    .gd__meta dt { color: var(--text-muted); }
    .gd__meta dd { margin: 0; overflow-wrap: anywhere; }
    .gd__group { display: flex; flex-direction: column; gap: .4rem; }
    .gd__group-title { margin: 0; font-size: .8rem; text-transform: uppercase; letter-spacing: .04em; color: var(--text-muted); display: flex; align-items: center; gap: .4rem; }
    .gd__rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: .35rem; }
    .gd__row { display: flex; flex-wrap: wrap; align-items: center; gap: .4rem; padding: .35rem .5rem; border-radius: var(--radius-sm, 4px); background: var(--surface-raised); border: 1px solid var(--border-subtle); font-size: .875rem; }
    .gd__link { border: 0; background: none; padding: 0; color: var(--accent); cursor: pointer; font: inherit; text-align: left; overflow-wrap: anywhere; }
    .gd__link:hover { text-decoration: underline; }
    .gd__row-count { margin-left: auto; color: var(--text-secondary); }
    .gd__byclass { font-size: .72rem; color: var(--text-muted); width: 100%; }
    .gd__ext { color: var(--text-muted); display: inline-flex; }
    .gd__form { display: flex; flex-direction: column; gap: .5rem; }
    .gd__edge, .gd__defect, .gd__history { padding: .5rem .6rem; border: 1px solid var(--border-subtle); border-radius: var(--radius-sm, 4px); background: var(--surface-raised); display: flex; flex-direction: column; gap: .35rem; font-size: .875rem; }
    .gd__defect--resolved { opacity: .7; }
    .gd__edge-head { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; }
    .gd__edge-actions { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; }
    .gd__why { margin: 0; color: var(--text-muted); font-size: .8rem; }
    .gd__history { flex-direction: row; flex-wrap: wrap; align-items: center; }
    .gd__when { color: var(--text-muted); font-size: .78rem; }
    .gd__who { font-weight: 500; }
    @media (min-width: 768px) { .gd__numbers { grid-template-columns: repeat(3, 1fr); } }
  `],
})
export class GraphDrawerComponent {
  readonly card = input.required<GraphEnvelope>();
  readonly kind = input.required<GraphKind>();
  readonly nodeKey = input.required<string>();
  readonly neighborhood = input<GraphNeighborhood | null>(null);
  readonly editor = input<boolean>(false);
  readonly close = output<void>();
  readonly navigate = output<string>();

  protected readonly store = inject(GraphStore);
  private destroyed = false;
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);

  protected readonly tab = signal<Tab>('overview');
  protected readonly busy = signal(false);
  protected readonly edgesRead = new GraphRows<GraphEdge>();
  protected readonly defectsRead = new GraphRows<GraphDefect>();
  protected readonly historyRead = new GraphRows<GraphHistoryRow>();
  protected readonly activeRead = computed(() => {
    switch (this.tab()) {
      case 'edges': return this.edgesRead;
      case 'defects': return this.defectsRead;
      case 'history': return this.historyRead;
      default: return null;
    }
  });
  protected readonly edges = this.edgesRead.rows;
  protected readonly defects = this.defectsRead.rows;
  protected readonly history = this.historyRead.rows;
  protected readonly ownerQuery = signal('');
  protected readonly ownerRead = new GraphRows<DsSelectOption>();
  protected readonly ownerOptions = this.ownerRead.rows;
  protected readonly ownerPick = signal('');
  protected readonly targetQuery = signal('');
  protected readonly targetRead = new GraphRows<DsSelectOption>();
  protected readonly targetOptions = this.targetRead.rows;
  private readonly conflicts = new Set<keyof typeof this.docForm>();
  private ownerConflict = false;

  protected conflict(): boolean {
    return this.ownerConflict || [...this.conflicts].some(k => this.docForm[k] !== this.baseline[k]);
  }
  protected readonly blocked = computed(() => this.busy() || this.store.loading() || !!this.store.error()
    || !this.editor() || this.store.neighborhood()?.center !== this.nodeKey());
  protected edgeForm = { r: 'reg', target: '', class: 'describes', why: '' };
  protected defectForm = { key: '', text: '', effect: '' };
  protected docForm = { docType: '', docStatus: '', sensitivity: '', structRead: '' };

  protected readonly tabs: { key: Tab; labelKey: string; count: () => number | null }[] = [
    { key: 'overview', labelKey: 'graph.tabs.overview', count: () => null },
    { key: 'edges', labelKey: 'graph.tabs.edges', count: () => this.edgesRead.state() === 'ready' ? this.edges().length : null },
    { key: 'defects', labelKey: 'graph.tabs.defects', count: () => this.defectsRead.state() === 'ready' ? this.defects().length : null },
    { key: 'history', labelKey: 'graph.tabs.history', count: () => null },
  ];

  private currentKey = '';
  private baseline = { ...this.docForm };
  private ownerKey = '';

  constructor() {
    inject(DestroyRef).onDestroy(() => this.destroyed = true);
    effect(() => {
      const key = this.nodeKey();
      this.store.version();
      this.edgesRead.load(() => this.store.loadEdges(key).pipe(map(r => r.edges ?? [])));
      this.defectsRead.load(() => this.store.loadDefects(key).pipe(map(r => r.defects ?? [])));
      this.historyRead.load(() => this.store.loadHistory(key).pipe(map(r => r.history ?? [])));
    });
    effect(() => {
      const key = this.nodeKey();
      const meta = this.card().meta ?? {};
      untracked(() => {
        if (key !== this.currentKey) {
          this.currentKey = key;
          this.tab.set('overview');
          this.searchOwner('');
          this.resetEdge();
          this.defectForm = { key: '', text: '', effect: '' };
          this.baseline = this.fields(meta);
          this.docForm = { ...this.baseline };
          this.ownerKey = meta['ownerKey'] ?? '';
          this.resetConflict();
          return;
        }
        const updated = this.fields(meta);
        for (const field of Object.keys(updated) as (keyof typeof updated)[]) {
          if (this.docForm[field] === this.baseline[field] || this.docForm[field] === updated[field]) {
            this.docForm[field] = updated[field];
            this.conflicts.delete(field);
          } else if (this.baseline[field] !== updated[field]) {
            this.conflicts.add(field);
          }
        }
        this.baseline = updated;
        if (this.ownerPick() && (meta['ownerKey'] ?? '') !== this.ownerKey) this.ownerConflict = true;
        this.ownerKey = meta['ownerKey'] ?? '';
      });
    });
  }

  private fields(meta: Record<string, string>) {
    return { docType: meta['type'] ?? '', docStatus: meta['status'] ?? '',
      sensitivity: meta['sensitivity'] ?? '', structRead: meta['struct'] ?? '' };
  }

  protected resetConflict(): void {
    for (const field of this.conflicts) this.docForm[field] = this.baseline[field];
    this.conflicts.clear();
    if (this.ownerConflict) this.searchOwner('');
  }

  private resetEdge(): void {
    this.edgeForm = { r: this.defaultEdgeType(), target: '', class: 'describes', why: '' };
    this.searchTarget('');
  }

  protected editField(field: keyof typeof this.docForm, value: string): void {
    this.docForm[field] = value;
    if (this.baseline[field] === value) this.conflicts.delete(field);
  }

  protected docDirty(): boolean {
    return Object.entries(this.docForm).some(([field, value]) => this.baseline[field as keyof typeof this.baseline] !== value);
  }

  private dirty(): boolean {
    const f = this.defectForm;
    return this.docDirty() || !!(this.ownerPick() || this.edgeForm.target || this.edgeForm.why || f.key || f.text || f.effect)
      || this.edgeForm.r !== this.defaultEdgeType() || this.edgeForm.class !== 'describes';
  }

  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.dirty()) event.preventDefault();
  }

  canLeave(): boolean | Promise<boolean> {
    if (this.busy()) return false;
    return !this.dirty() || this.confirm.ask({
      message: this.translate.instant('ds.modal.discardBody'),
      confirmLabel: this.translate.instant('ds.modal.discard'),
      cancelLabel: this.translate.instant('ds.modal.keepEditing'),
      danger: true,
    });
  }

  protected async requestClose(): Promise<void> {
    if (await this.canLeave()) this.close.emit();
  }

  onEscape(event: KeyboardEvent): void {
    if (dialogOpen() || event.defaultPrevented) return;
    void this.requestClose();
  }

  protected kindIcon(): string { return GRAPH_KIND_META[this.kind()]?.icon ?? 'circle'; }
  protected kindLabel(): string { return GRAPH_KIND_META[this.kind()]?.labelKey ?? this.kind(); }
  protected classToken(c: string): string { return LINK_CLASSES.find((x) => x.value === c)?.token ?? 'backlog'; }
  protected classLabel(c: string): string { return LINK_CLASSES.find((x) => x.value === c)?.labelKey ?? c; }

  protected readonly numbers = computed(() => {
    this.i18n.lang();
    const nums = this.card().numbers ?? {};
    const keys = [...NUMBER_ORDER.filter((k) => nums[k] !== undefined), ...Object.keys(nums).filter((k) => !NUMBER_ORDER.includes(k) && !k.startsWith('class_') && !k.startsWith('total_') && k !== 'offset')];
    return keys.map((k) => ({ key: k, value: nums[k], label: this.label('graph.num.' + k, k) }));
  });

  protected readonly metaRows = computed(() => {
    this.i18n.lang();
    const meta = this.card().meta ?? {};
    // Keys and flags are for the agent; a reader gets names and words.
    const skip = new Set(['graphId', 'rule', 'consistency', 'ownerKey', 'ownerSet']);
    const rows = Object.keys(meta).filter((k) => !skip.has(k) && meta[k] !== '').map((k) => ({
      key: k, label: this.label('graph.meta.' + k, k), value: this.metaValue(meta[k]),
      url: k === 'url' || k === 'sourceUrl' || k === 'regulationUrl' ? meta[k] : '',
    }));
    if (meta['ownerSet'] === 'false' && !meta['owner']) {
      rows.unshift({ key: 'owner', label: this.label('graph.meta.owner', 'owner'), value: this.translate.instant('graph.meta.ownerUnset'), url: '' });
    }
    return rows;
  });

  private metaValue(v: string): string {
    if (v === 'true') return this.translate.instant('common.yes');
    if (v === 'false') return this.translate.instant('common.no');
    return v;
  }

  protected readonly listGroups = computed(() => {
    this.i18n.lang();
    const groups = new Map<string, { kind: string; label: string; rows: { key?: string; title: string; count?: number; cls?: string; url?: string; byClass?: string }[] }>();
    for (const raw of this.card().list ?? []) {
      const row = raw as Record<string, unknown>;
      const kind = String(row['kind'] ?? this.card().type ?? 'row');
      let g = groups.get(kind);
      if (!g) {
        g = { kind, label: this.label('graph.rowKind.' + kind, kind), rows: [] };
        groups.set(kind, g);
      }
      const title = String(row['name'] ?? row['title'] ?? row['task'] ?? row['text'] ?? row['key'] ?? '');
      const byClass = row['byClass'] as Record<string, number> | undefined;
      g.rows.push({
        key: typeof row['key'] === 'string' && this.card().key !== row['key'] ? (row['key'] as string) : undefined,
        title,
        count: typeof row['tasks'] === 'number' ? (row['tasks'] as number) : typeof row['count'] === 'number' ? (row['count'] as number) : undefined,
        cls: typeof row['class'] === 'string' ? (row['class'] as string) : undefined,
        url: typeof row['url'] === 'string' ? (row['url'] as string) : undefined,
        byClass: byClass ? Object.entries(byClass).map(([k, v]) => `${this.translate.instant(this.classLabel(k))}: ${v}`).join(' · ') : undefined,
      });
    }
    return Array.from(groups.values());
  });

  private label(key: string, fallback: string): string {
    const t = this.translate.instant(key);
    return t === key ? fallback : t;
  }

  protected otherEnd(e: GraphEdge): { key: string; kind: string } {
    return e.from.key === this.nodeKey() ? e.to : e.from;
  }

  protected otherEndName(e: GraphEdge): string {
    const other = this.otherEnd(e);
    const nb = this.neighborhood()?.nodes.find((n) => n.key === other.key);
    return nb ? nb.name : other.key;
  }

  private defaultEdgeType(): string {
    switch (this.kind()) {
      case 'process': return 'reg_proc';
      case 'concept': return 'defines';
      case 'direction': return 'in_dir';
      default: return 'reg';
    }
  }

  protected readonly edgeTypeOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const all: string[] = ['reg', 'reg_proc', 'req', 'defines', 'assumes', 'in_dir'];
    const allowed = all.filter((r) => {
      switch (this.kind()) {
        case 'document': return true;
        case 'task': return r === 'reg';
        case 'process': return r === 'reg_proc';
        case 'concept': return r === 'defines' || r === 'assumes';
        case 'direction': return r === 'in_dir';
        default: return false;
      }
    });
    return allowed.map((r) => ({ value: r, label: this.translate.instant('graph.edge.' + r) }));
  });

  protected readonly classOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return LINK_CLASSES.filter((c) => c.value !== 'unconfirmed').map((c) => ({ value: c.value, label: this.translate.instant(c.labelKey) }));
  });

  protected readonly defectKeyOptions = computed<DsSelectOption[]>(() => DEFECT_KEYS.map((k) => ({ value: k, label: k })));

  protected readonly docTypeOptions = computed<DsSelectOption[]>(() =>
    ['reg', 'instr', 'flow', 'form', 'tool', 'train', 'tmpl', 'tracker', 'registry', 'report', 'checklist', 'other'].map((t) => ({ value: t, label: t })));
  protected readonly sensOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return ['low', 'med', 'high'].map((s) => ({ value: s, label: this.translate.instant('graph.sensitivity.' + s) }));
  });
  protected readonly structOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return ['read', 'unread', 'unknown'].map((s) => ({ value: s, label: this.translate.instant('graph.struct.' + s) }));
  });

  private targetKind(): string {
    switch (this.edgeForm.r) {
      case 'reg': return this.kind() === 'document' ? 'task' : 'document';
      case 'reg_proc': return this.kind() === 'document' ? 'process' : 'document';
      case 'req': return 'document';
      case 'defines':
      case 'assumes': return this.kind() === 'document' ? 'concept' : 'document';
      case 'in_dir': return this.kind() === 'document' ? 'direction' : 'document';
      default: return '';
    }
  }

  protected setRelation(relation: string): void {
    if (relation === this.edgeForm.r) return;
    this.edgeForm.r = relation;
    this.searchTarget('');
  }

  protected searchTarget(q: string): void {
    this.edgeForm.target = '';
    this.targetQuery.set(q);
    this.lookup(this.targetRead, q, this.targetKind());
  }

  protected searchOwner(q: string): void {
    this.ownerConflict = false;
    this.ownerPick.set('');
    this.ownerQuery.set(q);
    this.lookup(this.ownerRead, q, 'position');
  }

  private lookup(read: GraphRows<DsSelectOption>, q: string, type: string): void {
    if (q.trim().length < 2) { read.clear(); return; }
    read.load(() => this.store.search(q.trim(), type).pipe(map(e => (e.list ?? [])
      .filter(r => r['type'] === type && !!r['key'])
      .map(r => ({ value: String(r['key']), label: String(r['name']), hint: String(r['info'] ?? '') })))));
  }

  private edgeEnds(target: string): { from: string; to: string } {
    const me = this.nodeKey();
    if (this.kind() === 'document') return { from: me, to: target };
    return { from: target, to: me };
  }

  protected addEdge(): void {
    if (!this.targetOptions().some(o => o.value === this.edgeForm.target)) return;
    const ends = this.edgeEnds(this.edgeForm.target);
    const { r, why } = this.edgeForm;
    const cls = r === 'reg' || r === 'reg_proc' ? this.edgeForm.class : undefined;
    this.run(this.store.createEdge({ r, ...ends, why, class: cls }), 'graph.toast.edgeAdded', () => this.resetEdge());
  }

  protected setClass(e: GraphEdge, cls: string): void {
    if (!this.edges().includes(e) || !cls || cls === e.class) return;
    this.run(this.store.patchEdge(e.id, { class: cls }), 'graph.toast.saved');
  }

  protected async removeEdge(e: GraphEdge): Promise<void> {
    const ok = await this.confirm.ask({ message: this.translate.instant('graph.confirm.removeEdge'), danger: true });
    if (!ok || !this.edges().includes(e)) return;
    this.run(this.store.deleteEdge(e.id), 'graph.toast.edgeRemoved');
  }

  protected confirmEdge(e: GraphEdge): void {
    if (!this.edges().includes(e)) return;
    this.run(this.store.confirmEdge(e.id), 'graph.toast.saved');
  }

  protected addDefect(): void {
    this.run(this.store.createDefect({ key: this.defectForm.key, object: this.nodeKey(), text: this.defectForm.text, effect: this.defectForm.effect }), 'graph.toast.defectAdded',
      () => { this.defectForm = { key: '', text: '', effect: '' }; });
  }

  protected async resolveDefect(d: GraphDefect): Promise<void> {
    const note = await this.confirm.prompt({ message: this.translate.instant('graph.confirm.resolveDefect') });
    if (note === null || !this.defects().includes(d)) return;
    this.run(this.store.patchDefect(d.id, { status: 'resolved', resolution: note }), 'graph.toast.saved');
  }

  protected saveDocFields(): void {
    if (this.conflict() || !this.docDirty()) return;
    const patch = Object.fromEntries(Object.entries(this.docForm)
      .filter(([k, v]) => this.baseline[k as keyof typeof this.baseline] !== v));
    this.run(this.store.patchNode(this.nodeKey(), patch), 'graph.toast.saved', () => {
      this.baseline = { ...this.docForm };
      this.conflicts.clear();
    });
  }

  protected saveOwner(): void {
    const key = this.ownerPick();
    const opt = this.ownerOptions().find((o) => o.value === key);
    if (!opt || this.conflict()) return;
    const unitId = key.startsWith('PS:') ? key.slice(3) : '';
    this.run(this.store.patchNode(this.nodeKey(), { owner: { raw: opt.label, unitId } }), 'graph.toast.saved', () => this.searchOwner(''));
  }

  private run(obs: Observable<unknown>, okKey: string, saved?: () => void): void {
    if (this.destroyed || this.blocked()) return;
    this.host.nativeElement.querySelector<HTMLElement>('.gd__tab--active')?.focus();
    this.busy.set(true);
    obs.subscribe({
      next: () => {
        this.busy.set(false);
        saved?.();
        this.store.invalidate();
        this.toast.success(this.translate.instant(okKey));
      },
      error: (err: unknown) => {
        this.busy.set(false);
        const e = err as { error?: { error?: string; code?: string } };
        this.toast.danger(e?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }
}
