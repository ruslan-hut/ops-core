import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, HostListener, Injector, afterNextRender, computed, inject, signal } from '@angular/core';
import { Subscription } from 'rxjs';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ownFailure } from '../../core/api-error.interceptor';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { NgTemplateOutlet } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ApiService } from '../../core/api.service';
import { DocumentsStore, PortalDocument } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import {
  DocDraft, DocPreview, InventoryFilter, InventoryLink,
  importPayload, draftFromPreview, filterInventory, importErrorKey, importWarningKey,
  inventoryStatus, joinInventory, linkOnlyPayload, providerIcon
} from './doc-import.logic';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DocEditorComponent } from './doc-editor.component';

type WizardStep = 'list' | 'paste' | 'upload' | 'editor';

/**
 * Document import wizard (/wiki/import, admin/chief). Screen 1 lists every
 * unique link from the responsibility matrix (GET /documents/link-inventory)
 * with per-link actions; fetch/paste/upload all converge on the shared
 * op-doc-editor, and commit lands on POST /documents. Editing an existing
 * document is its own page, /wiki/doc/:id/edit.
 */
@Component({
  selector: 'op-doc-import',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink, NgTemplateOutlet, FormsModule, TranslateModule,
    CardComponent, PageComponent, IconComponent, ButtonComponent, BadgeComponent, InputComponent,
    DocEditorComponent
  ],
  template: `
    <ds-page [heading]="(step() === 'editor' ? 'wiki.import.editorTitle' : 'wiki.import.title') | translate"
             [back]="{ label: 'nav.wiki' | translate, link: '/wiki' }">
      @if (projectId) {
        <p class="di__project">
          <ds-icon name="workspaces" [size]="16" />
          <span>{{ 'wiki.import.forProject' | translate: { name: projectName() } }}</span>
        </p>
      }

      @if (duplicateId()) {
        <aside role="alert" class="di__duplicate">
          {{ 'wiki.import.errors.duplicate_source' | translate }}
          <a [routerLink]="['/wiki/doc', duplicateId()]" target="_blank" rel="noopener">
            {{ 'wiki.import.compare' | translate }}
          </a>
        </aside>
      }
      @if (step() !== 'list' && (sourceUrl() || fileName())) {
        <p class="di__source">
          {{ 'wiki.import.source' | translate }}
          @if (activeLink?.title) { <strong>{{ activeLink?.title }}</strong> }
          @if (sourceUrl()) { <a [href]="sourceUrl()" target="_blank" rel="noopener">{{ sourceUrl() }}</a> }
          {{ fileName() }}
        </p>
      }
      @if (saving()) {
        <p role="status">{{ 'wiki.import.saving' | translate }}</p>
      }
      @switch (step()) {
        @case ('list') {
          <p class="di__lede ds-hide-phone">{{ 'wiki.import.lede' | translate }}</p>
          <!-- Warnings the server attached to the last commit. The editor that
               would have shown them is gone by then, so they surface here. -->
          @if (warnings().length) {
            <aside class="di__warnings">
              <div class="di__warnings-title">
                <ds-icon name="warning" [size]="16" />
                <span>{{ 'wiki.import.warningsTitle' | translate }}</span>
              </div>
              <ul>
                @for (w of warnings(); track $index) {
                  <li>{{ warningText(w) }}</li>
                }
              </ul>
            </aside>
          }
          <div class="di__add">
            <ds-input
              size="sm"
              class="di__add-input"
              [label]="'wiki.import.urlLabel' | translate"
              [disabled]="busy()"
              [placeholder]="'wiki.import.addUrlPlaceholder' | translate"
              [help]="'fieldHelp.docImport.addUrl' | translate"
              [ngModel]="addUrl()"
              (ngModelChange)="addUrl.set($event)">
              <ds-icon ds-input-leading name="add_link" [size]="16" />
            </ds-input>
            <ds-button variant="secondary" size="sm" [disabled]="busy() || !addUrl().trim()" [loading]="busyKey() === '__add__'"
                       [disabledReason]="!addUrl().trim() ? ('disabledReason.urlRequired' | translate) : null" data-origin="url" (click)="fetchUrl(addUrl(), null)">
              {{ 'wiki.import.addUrl' | translate }}
            </ds-button>
            <!-- A document that lives nowhere else (a review report, a note
                 written for OpsCore) has no link to start from. -->
            <ds-button variant="ghost" size="sm" data-origin="paste" (click)="startPaste(null)">
              <ds-icon ds-button-leading name="content_paste" [size]="16" />
              {{ 'wiki.import.pasteNoLink' | translate }}
            </ds-button>
            <ds-button variant="ghost" size="sm" data-origin="upload" (click)="startUpload(null)">
              <ds-icon ds-button-leading name="upload_file" [size]="16" />
              {{ 'wiki.import.uploadNoLink' | translate }}
            </ds-button>
          </div>

          @if (busy()) {
            <p class="di__source" role="status">{{ 'common.loading' | translate }} {{ sourceUrl() }}</p>
          }
          @if (!inventoryFailed() && inventory().length) {
            <div class="di__toolbar">
              <ds-input
                size="sm"
                [label]="'wiki.import.searchLabel' | translate"
                [placeholder]="'wiki.import.searchPlaceholder' | translate"
                [ngModel]="query()"
                (ngModelChange)="query.set($event)">
                <ds-icon ds-input-leading name="search" [size]="16" />
              </ds-input>
              <div class="di__filters">
                @for (f of filters; track f) {
                  <button
                    type="button"
                    class="di__filter"
                    [attr.aria-pressed]="filter() === f"
                    [class.di__filter--active]="filter() === f"
                    (click)="filter.set(f)">
                    {{ filterKey(f) | translate }}
                  </button>
                }
              </div>
            </div>
          }
          @if (inventoryFailed()) {
            <div role="alert">
              {{ 'wiki.import.inventoryFailed' | translate }}
              <ds-button variant="secondary" (click)="loadInventory()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          } @else if (loadingInv()) {
            <p class="di__muted">{{ 'common.loading' | translate }}</p>
          } @else if (!inventory().length) {
            <ds-card padding="md">
              <p class="di__muted">{{ 'wiki.import.emptyInventory' | translate }}</p>
            </ds-card>
          } @else if (!filtered().length) {
            <div role="status">
              {{ 'wiki.import.noMatches' | translate }}
              <ds-button variant="secondary" (click)="clearFilters()">{{ 'wiki.import.clearFilters' | translate }}</ds-button>
            </div>
          } @else {
            <!-- Desktop table -->
            <div class="ds-table-wrap ds-table-wrap--fit di__desktop">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th>{{ 'wiki.import.colLink' | translate }}</th>
                    <th>{{ 'wiki.import.colRefs' | translate }}</th>
                    <th>{{ 'wiki.import.colStatus' | translate }}</th>
                    <th class="di__th-actions">{{ 'wiki.import.colActions' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (l of filtered(); track l.normKey) {
                    <tr>
                      <td class="di__td-link">
                        <div class="di__link-title">
                          <ds-icon [name]="providerIcon(l.provider)" [size]="16" />
                          <span>{{ l.title || l.url }}</span>
                        </div>
                        <a class="di__link-url" [href]="l.url" target="_blank" rel="noopener">{{ l.url }}</a>
                      </td>
                      <td class="di__td-refs">
                        <button type="button" class="di__refs-toggle" [attr.aria-expanded]="expanded().has(l.normKey)" (click)="toggleRefs(l.normKey)">
                          {{ refsKey(l.references.length) | translate: { count: l.references.length } }}
                          <ds-icon [name]="expanded().has(l.normKey) ? 'expand_less' : 'expand_more'" [size]="14" />
                        </button>
                        @if (expanded().has(l.normKey)) {
                          <ul class="di__refs">
                            @for (r of l.references; track $index) {
                              <li>@if (r.field === 'document') {{{ r.docTitle }}<span class="di__ref-proc"> — {{ 'wiki.import.refDoc' | translate }}</span>} @else {{{ r.task }}@if (r.processName) {<span class="di__ref-proc"> — {{ r.processName }}</span>}}</li>
                            }
                          </ul>
                        }
                      </td>
                      <td class="di__td-status">
                        <ds-badge [variant]="l.document ? 'success' : 'neutral'">
                          {{ statusKey(l) | translate }}
                        </ds-badge>
                      </td>
                      <td class="di__td-actions">
                        <div class="di__actions">
                          <ng-container *ngTemplateOutlet="actions; context: { $implicit: l }" />
                        </div>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>

            <!-- Mobile cards -->
            <div class="di__mobile">
              @for (l of filtered(); track l.normKey) {
                <ds-card padding="md" stack="sm" class="di__mcard">
                  <div class="di__mcard-head">
                    <div class="di__link-title">
                      <ds-icon [name]="providerIcon(l.provider)" [size]="16" />
                      <span>{{ l.title || l.url }}</span>
                    </div>
                    <ds-badge [variant]="l.document ? 'success' : 'neutral'">
                      {{ statusKey(l) | translate }}
                    </ds-badge>
                  </div>
                  <a class="di__link-url" [href]="l.url" target="_blank" rel="noopener">{{ l.url }}</a>
                  <button type="button" class="di__refs-toggle" [attr.aria-expanded]="expanded().has(l.normKey)" (click)="toggleRefs(l.normKey)">
                    {{ refsKey(l.references.length) | translate: { count: l.references.length } }}
                    <ds-icon [name]="expanded().has(l.normKey) ? 'expand_less' : 'expand_more'" [size]="14" />
                  </button>
                  @if (expanded().has(l.normKey)) {
                    <ul class="di__refs">
                      @for (r of l.references; track $index) {
                        <li>@if (r.field === 'document') {{{ r.docTitle }}<span class="di__ref-proc"> — {{ 'wiki.import.refDoc' | translate }}</span>} @else {{{ r.task }}@if (r.processName) {<span class="di__ref-proc"> — {{ r.processName }}</span>}}</li>
                      }
                    </ul>
                  }
                  <div class="di__mcard-actions">
                    <ng-container *ngTemplateOutlet="actions; context: { $implicit: l }" />
                  </div>
                </ds-card>
              }
            </div>
          }

          <ng-template #actions let-l>
            @if (l.document) {
              <ds-button variant="secondary" size="sm" (click)="openDoc(l)">
                {{ 'wiki.import.actionOpen' | translate }}
              </ds-button>
            } @else {
              @if (l.fetchable) {
                <ds-button variant="primary" size="sm" [disabled]="busy()" [loading]="busyKey() === l.normKey" [attr.data-origin]="'url:' + l.normKey" (click)="fetchUrl(l.url, l)">
                  {{ 'wiki.import.actionFetch' | translate }}
                </ds-button>
              }
              <ds-button variant="secondary" size="sm" [attr.data-origin]="'paste:' + l.normKey" (click)="startPaste(l)">
                {{ 'wiki.import.actionPaste' | translate }}
              </ds-button>
              <ds-button variant="secondary" size="sm" [attr.data-origin]="'upload:' + l.normKey" (click)="startUpload(l)">
                {{ 'wiki.import.actionUpload' | translate }}
              </ds-button>
              <ds-button variant="ghost" size="sm" [loading]="linking().has(l.normKey)"
                         [disabled]="linking().has(l.normKey)" (click)="linkOnly(l)">
                {{ 'wiki.import.actionLinkOnly' | translate }}
              </ds-button>
            }
          </ng-template>
        }

        @case ('paste') {
          <ds-card padding="md" stack="md" class="di__panel">
            @if (pasteNotice()) {
              <aside class="di__warnings">
                <div class="di__warnings-title">
                  <ds-icon name="warning" [size]="16" />
                  <span>{{ pasteNotice() }}</span>
                </div>
              </aside>
            }
            <div class="di__field">
              <label class="di__label" for="di-paste">{{ 'wiki.import.pasteLabel' | translate }}</label>
              <p id="di-paste-hint" class="di__hint">{{ 'fieldHelp.docImport.paste' | translate }}</p>
              <textarea
                id="di-paste" aria-describedby="di-paste-hint"
                class="di__textarea"
                rows="14"
                [readOnly]="busy()"
                [ngModel]="pasteText()"
                (ngModelChange)="pasteText.set($event)"></textarea>
            </div>
            <div class="di__panel-actions">
              <ds-button variant="ghost" (click)="backToList()">{{ 'common.back' | translate }}</ds-button>
              <ds-button variant="primary" [disabled]="!pasteText().trim()" [loading]="busy()" (click)="runPaste()">
                {{ 'wiki.import.pasteRun' | translate }}
              </ds-button>
            </div>
          </ds-card>
        }

        @case ('upload') {
          <ds-card padding="md" stack="md" class="di__panel">
            <label class="di__label" for="di-file">{{ 'wiki.import.uploadLabel' | translate }}</label>
            <input
              id="di-file"
              class="di__file"
              type="file"
              [disabled]="busy()"
              accept=".docx,.pdf,.md,.markdown,.txt,.html,.htm"
              (change)="onFile($event)" />
            @if (busy()) { <p role="status">{{ 'wiki.import.parsing' | translate }} {{ fileName() }}</p> }
            <p class="di__hint">{{ 'wiki.import.uploadHint' | translate }}</p>
            <div class="di__panel-actions">
              <ds-button variant="ghost" (click)="backToList()">{{ 'common.back' | translate }}</ds-button>
            </div>
          </ds-card>
        }

        @case ('editor') {
          @if (draft(); as d) {
            <op-doc-editor
              [draft]="d"
              (draftChange)="updateDraft($event)"
              [projectId]="projectId"
              [attr.inert]="saving() ? '' : null"
              [warnings]="warnings()"
              [busy]="saving()"
              [cancelLabel]="'wiki.import.backToList' | translate"
              (save)="commit()"
              (cancel)="backToList()" />
          }
        }
      }
    </ds-page>
  `,
  styles: [`
    .di__lede {
      margin: 0;
      max-width: 62ch;
      color: var(--text-secondary);
      font-size: 0.9375rem;
      line-height: 1.55;
    }
    .di__duplicate, .di__source { overflow-wrap: anywhere; margin: 0; }
    .di__duplicate a, .di__source a { color: var(--accent); text-decoration: underline; }
    .di__muted { text-wrap: balance; color: var(--text-muted); margin: 0; }
    .di__project {
      display: inline-flex; align-items: center; gap: 0.375rem; align-self: flex-start;
      margin: 0.25rem 0 0; padding: 0.375rem 0.625rem;
      border-radius: var(--radius-md); background: var(--accent-soft);
      color: var(--text-primary); font-size: 0.875rem;
    }

    .di__toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      gap: 0.75rem;
    }
    .di__toolbar ds-input { flex: 1 1 240px; }
    .di__filters { display: inline-flex; gap: 0.25rem; }
    .di__filter {
      border: none;
      background: var(--surface-raised);
      color: var(--text-secondary);
      font: inherit;
      font-size: 0.8125rem;
      padding: 0.3125rem 0.75rem;
      border-radius: var(--radius-pill);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .di__filter--active {
      background: var(--accent);
      color: var(--accent-fg);
    }

    .di__add {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      gap: 0.5rem;
    }
    .di__add-input { flex: 1 1 280px; }

    /* Desktop table ↔ mobile cards (R2) */
    .di__desktop { display: none; }
    .di__mobile { display: flex; flex-direction: column; gap: 0.75rem; }
    @media (min-width: 1024px) {
      .di__desktop { display: block; }
      .di__mobile { display: none; }
    }

    .ds-table tbody td { vertical-align: top; }
    .di__td-link { max-width: 24rem; }
    .di__link-title {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      color: var(--text-primary);
      font-weight: 500;
    }
    .di__link-url {
      display: block;
      margin-top: 0.125rem;
      color: var(--text-muted);
      font-size: 0.75rem;
      text-decoration: none;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      max-width: 22rem;
    }
    @container (max-width: 759.98px) { .ds-table .di__link-url { max-width: 10rem; } }
    .di__link-url:hover { color: var(--accent); text-decoration: underline; }
    .di__refs-toggle {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      border: none;
      background: none;
      color: var(--text-secondary);
      font: inherit;
      font-size: 0.8125rem;
      cursor: pointer;
      padding: 0;
    }
    .di__refs-toggle:hover { color: var(--accent); }
    .di__refs {
      margin: 0.375rem 0 0;
      padding-left: 1rem;
      color: var(--text-secondary);
      font-size: 0.8125rem;
      display: flex;
      flex-direction: column;
      gap: 0.25rem;
    }
    .di__ref-proc { color: var(--text-muted); }
    .di__td-status { white-space: nowrap; }
    .ds-table .di__th-actions,.di__td-actions { text-align: right; }
    /* The flex box sits inside the cell: on the <td> itself it stops being a
       table cell, and its border no longer follows the row's height. */
    .di__actions {
      display: flex;
      flex-wrap: wrap;
      gap: 0.375rem;
      justify-content: flex-end;
    }

    /* Rhythm comes from stack="sm" on the card — see ds-card. */
    .di__mcard-head {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: 0.5rem;
    }
    /* A title that is a bare URL is one long word: let it shrink and wrap
       instead of pushing the card past a 360px viewport. */
    .di__mcard-head .di__link-title { min-width: 0; overflow-wrap: anywhere; }
    .di__mcard-head .di__link-title > span { min-width: 0; }
    .di__mcard-head ds-badge { flex-shrink: 0; }
    .di__mcard-actions {
      display: flex;
      flex-wrap: wrap;
      gap: 0.375rem;
      justify-content: flex-end;
    }
    .di__mcard .di__link-url { max-width: 100%; }

    /* Rhythm comes from stack="md" on the card — see ds-card. */
    .di__panel-actions {
      display: flex;
      justify-content: flex-end;
      gap: 0.5rem;
    }
    .di__label {
      color: var(--text-secondary);
      font-size: 0.8125rem;
      font-weight: 500;
    }
    .di__hint { margin: 0; color: var(--text-muted); font-size: 0.8125rem; }
    .di__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .di__textarea {
      width: 100%;
      resize: vertical;
      padding: 0.5rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-primary);
      font: inherit;
      font-size: 0.875rem;
      line-height: 1.5;
    }
    .di__textarea:focus {
      outline: none;
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .di__file { color: var(--text-secondary); font-size: 0.875rem; }

    .di__warnings {
      background: var(--priority-high-bg);
      border-radius: var(--radius-md);
      padding: 0.75rem 0.875rem;
      font-size: 0.875rem;
      color: var(--text-primary);
    }
    .di__warnings-title {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      font-weight: 600;
      margin-bottom: 0.25rem;
    }
    .di__warnings ul {
      margin: 0;
      padding-left: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 0.125rem;
    }

    .di__panel { max-width: 44rem; }
  `]
})
export class DocImportComponent {
  private readonly api = inject(ApiService);
  private readonly store = inject(DocumentsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  protected readonly filters: InventoryFilter[] = ['all', 'pending', 'done'];

  protected readonly step = signal<WizardStep>('list');
  protected readonly inventory = signal<InventoryLink[]>([]);
  protected readonly loadingInv = signal(false);
  protected readonly filter = signal<InventoryFilter>('all');
  protected readonly query = signal('');
  protected readonly expanded = signal<Set<string>>(new Set());
  protected readonly addUrl = signal('');

  protected readonly busy = signal(false);
  /** normKey of the row whose fetch is in flight (per-row spinner). */
  protected readonly busyKey = signal<string | null>(null);

  protected readonly draft = signal<DocDraft | null>(null);
  protected readonly warnings = signal<string[]>([]);
  private readonly rubrics = inject(WikiRubricsStore);
  private readonly dialogs = inject(ConfirmService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  private readonly destroyRef = inject(DestroyRef);
  private preview?: Subscription;
  private origin = '';
  private readonly plurals = new Map<string, Intl.PluralRules>();
  private explicitAccess = false;
  protected activeLink: InventoryLink | null = null;
  protected readonly inventoryFailed = signal(false);
  protected readonly fileName = signal('');
  protected readonly duplicateId = signal('');
  protected readonly saving = signal(false);
  protected readonly linking = signal(new Set<string>());
  protected readonly sourceUrl = signal('');
  private readonly dirty = computed(() => this.step() === 'editor' ||
    (this.step() === 'paste' && !!this.pasteText().trim()));

  protected refsKey(n: number): string {
    const lang = this.translate.currentLang || 'uk';
    const rules = this.plurals.get(lang) ?? new Intl.PluralRules(lang);
    this.plurals.set(lang, rules);
    return 'wiki.import.refsCount.' + rules.select(n);
  }

  private focus(selector: string, returnToOrigin = false): void {
    afterNextRender(() => {
      const root = this.host.nativeElement;
      const previous = returnToOrigin && this.origin
        ? Array.from(root.querySelectorAll<HTMLElement>('[data-origin] button'))
          .find(b => b.offsetWidth && b.closest('[data-origin]')?.getAttribute('data-origin') === this.origin)
        : undefined;
      (previous ?? root.querySelector<HTMLElement>(selector))?.focus();
    }, { injector: this.injector });
  }

  private rememberOrigin(): void {
    this.origin = document.activeElement?.closest('[data-origin]')?.getAttribute('data-origin') ?? '';
  }

  private stopPreview(): void {
    this.preview?.unsubscribe();
    this.busy.set(false);
    this.busyKey.set(null);
  }

  async canLeave(): Promise<boolean> {
    if (this.saving()) return false;
    return !this.dirty() || this.dialogs.ask({
      message: this.translate.instant('wiki.editor.discardConfirm'),
      confirmLabel: this.translate.instant('wiki.editor.discard'), danger: true,
    });
  }

  @HostListener('window:beforeunload', ['$event'])
  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.dirty() || this.saving()) event.preventDefault();
  }

  /** ?project=<id>: what is imported becomes that project's material. */
  protected readonly projectId = this.route.snapshot.queryParamMap.get('project') ?? '';
  protected readonly projectName = computed(() => this.projects.byId(this.projectId)?.name ?? '');

  protected readonly filtered = computed(() =>
    filterInventory(joinInventory(this.inventory(), this.store.list()), this.filter(), this.query()));

  protected readonly providerIcon = providerIcon;

  constructor() {
    // The editor used to live here as ?edit=<id>; old links land on its page.
    const editId = this.route.snapshot.queryParamMap.get('edit');
    if (editId) {
      this.router.navigate(['/wiki/doc', editId, 'edit'], { replaceUrl: true });
      return;
    }
    this.store.load(true).subscribe({ error: () => undefined });
    if (this.projectId) this.projects.load().subscribe({ error: () => undefined });
    this.loadInventory();
  }

  protected loadInventory(): void {
    this.inventoryFailed.set(false);
    this.loadingInv.set(true);
    this.api.get<{ links: InventoryLink[] }>('/documents/link-inventory', undefined, ownFailure()).subscribe({
      next: (res) => {
        this.inventory.set(res.links ?? []);
        this.loadingInv.set(false);
      },
      error: () => {
        this.loadingInv.set(false);
        this.inventoryFailed.set(true);
      }
    });
  }

  protected clearFilters(): void {
    this.filter.set('all');
    this.query.set('');
    this.focus('.di__toolbar input');
  }

  protected filterKey(f: InventoryFilter): string {
    return f === 'all' ? 'wiki.import.filterAll'
      : f === 'pending' ? 'wiki.import.filterPending' : 'wiki.import.filterDone';
  }

  protected statusKey(l: InventoryLink): string {
    return `wiki.docs.statuses.${inventoryStatus(l)}`;
  }

  protected toggleRefs(key: string): void {
    this.expanded.update((cur) => {
      const next = new Set(cur);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  protected openDoc(l: InventoryLink): void {
    if (!l.document) return;
    // Always the internal document page — this is the management context:
    // for a link-only entry it carries refresh (fetch content in place),
    // status change and delete, while the reader-facing wiki card still
    // opens the external URL.
    this.router.navigate(['/wiki/doc', l.document.id]);
  }

  // ── fetch path ─────────────────────────────────────────

  protected fetchUrl(url: string, link: InventoryLink | null): void {
    const u = url.trim();
    if (!u || this.busy()) return;
    this.rememberOrigin();
    this.duplicateId.set('');
    this.sourceUrl.set(u);
    this.activeLink = link;
    this.busyKey.set(link?.normKey ?? '__add__');
    this.busy.set(true);
    this.preview = this.api.post<DocPreview>('/documents/fetch-preview', { url: u })
      .pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (preview) => {
        this.busy.set(false);
        this.busyKey.set(null);
        this.openEditor(draftFromPreview(preview, link, u), preview.warnings ?? []);
      },
      error: (e) => {
        this.busy.set(false);
        this.busyKey.set(null);
        const code = e?.error?.code;
        const message = this.translate.instant(importErrorKey(code));
        this.toast.danger(message);
        // Not fetchable / not public → the manual paths still work; the
        // paste screen keeps the reason visible.
        if (code === 'unsupported_provider' || code === 'not_public') {
          this.startPaste(link ?? this.pseudoLink(u));
          this.pasteNotice.set(message);
        }
      }
    });
  }

  // ── paste path ─────────────────────────────────────────

  protected readonly pasteText = signal('');
  /** Visible explanation of why the fetch path dropped the user here —
   *  a toast alone disappears before it can be read. */
  protected readonly pasteNotice = signal<string | null>(null);

  protected startPaste(link: InventoryLink | null): void {
    if (!this.busy()) this.rememberOrigin();
    this.stopPreview();
    this.sourceUrl.set(link?.url ?? '');
    this.focus('#di-paste');
    this.activeLink = link;
    this.pasteText.set('');
    this.pasteNotice.set(null);
    this.step.set('paste');
  }

  protected runPaste(): void {
    const text = this.pasteText().trim();
    if (!text) return;
    const form = new FormData();
    form.append('file', new Blob([text], { type: 'text/markdown' }), 'pasted.md');
    this.runParse(form);
  }

  // ── upload path ────────────────────────────────────────

  protected startUpload(link: InventoryLink | null): void {
    if (!this.busy()) this.rememberOrigin();
    this.stopPreview();
    this.fileName.set('');
    this.sourceUrl.set(link?.url ?? '');
    this.activeLink = link;
    this.step.set('upload');
    this.focus('#di-file');
  }

  protected onFile(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file || this.busy()) return;
    this.fileName.set(file.name);
    const form = new FormData();
    form.append('file', file, file.name);
    this.runParse(form);
    input.value = '';
  }

  private runParse(form: FormData): void {
    if (this.busy()) return;
    const link = this.activeLink;
    this.busy.set(true);
    this.preview = this.api.postForm<DocPreview>('/documents/parse-preview', form)
      .pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (preview) => {
        this.busy.set(false);
        const d = draftFromPreview(preview, link, link?.url ?? '');
        d.status = 'manual';
        this.openEditor(d, preview.warnings ?? []);
      },
      error: (e) => {
        this.busy.set(false);
        this.toast.danger(this.translate.instant(importErrorKey(e?.error?.code)));
      }
    });
  }

  // ── link-only ──────────────────────────────────────────

  protected linkOnly(l: InventoryLink): void {
    if (this.linking().has(l.normKey)) return;
    this.linking.update(keys => new Set(keys).add(l.normKey));
    const finish = () => this.linking.update(keys => {
      const next = new Set(keys);
      next.delete(l.normKey);
      return next;
    });
    this.store.create(linkOnlyPayload(l, this.projectId)).subscribe({
      next: () => {
        finish();
        this.toast.success(this.translate.instant('wiki.import.committed'));
      },
      error: (e) => {
        finish();
        this.commitError(e);
      }
    });
  }

  // ── editor ─────────────────────────────────────────────

  private openEditor(d: DocDraft, warnings: string[]): void {
    this.explicitAccess = false;
    this.duplicateId.set('');
    this.draft.set(this.projectId ? { ...d, access: 'project', projectCount: 1 } : d);
    this.warnings.set(warnings);
    this.focus('.de__meta input');
    this.step.set('editor');
  }

  protected updateDraft(next: DocDraft): void {
    const prev = this.draft();
    if (!prev || this.saving()) return;
    if (prev.access !== next.access || prev.readers !== next.readers) this.explicitAccess = true;
    if (!this.projectId && next.rubricId !== prev.rubricId && !this.explicitAccess) {
      const rubric = this.rubrics.byId(next.rubricId);
      const old = this.rubrics.byId(prev.rubricId);
      next = {
        ...next, access: rubric?.access ?? '', readers: rubric?.readers ?? [],
        ownerUnitId: rubric?.ownerUnitId || (old?.ownerUnitId === next.ownerUnitId ? '' : next.ownerUnitId),
      };
    }
    this.draft.set(next);
  }

  protected warningText(code: string): string {
    const key = importWarningKey(code);
    return key ? this.translate.instant(key) : code;
  }

  protected async backToList(): Promise<void> {
    this.stopPreview();
    if (await this.canLeave()) this.reset();
  }

  private reset(): void {
    this.stopPreview();
    this.duplicateId.set('');
    this.sourceUrl.set('');
    this.pasteText.set('');
    this.fileName.set('');
    this.focus('.di__add-input input', true);
    this.step.set('list');
    this.draft.set(null);
    this.warnings.set([]);
    this.activeLink = null;
  }

  // ── commit ─────────────────────────────────────────────

  protected commit(): void {
    const d = this.draft();
    if (!d || !d.title.trim() || this.saving()) return;
    this.saving.set(true);
    this.duplicateId.set('');
    const payload = importPayload(d, this.projectId, this.explicitAccess);
    this.api.post<{ document: PortalDocument; warnings: string[] }>('/documents', payload).subscribe({
      next: (res) => {
        this.saving.set(false);
        this.toast.success(this.translate.instant('wiki.import.committed'));
        this.store.load(true).subscribe({ error: () => undefined });
        this.loadInventory();
        this.reset();
        // After reset(), which clears the editor's warnings — setting
        // them before meant the server's warnings were never seen.
        if (res.warnings?.length) this.warnings.set(res.warnings);
      },
      error: (e) => {
        this.saving.set(false);
        this.commitError(e);
      }
    });
  }

  private commitError(e: { error?: { code?: string; details?: { id?: string } } }): void {
    const code = e?.error?.code;
    this.toast.danger(this.translate.instant(importErrorKey(code)));
    const existingId = e?.error?.details?.id;
    if (code === 'duplicate_source' && existingId) {
      this.duplicateId.set(existingId);
      this.focus('.di__duplicate a');
    }
  }

  /** Wraps an ad-hoc URL in a link-shaped object for the paste fallback. */
  private pseudoLink(url: string): InventoryLink {
    return {
      url, title: '', provider: 'other', normKey: '', fetchable: false,
      references: []
    };
  }
}
