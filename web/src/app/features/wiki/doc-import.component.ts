import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ApiService } from '../../core/api.service';
import { DocumentsStore, PortalDocument } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import {
  DocDraft, DocPreview, InventoryFilter, InventoryLink,
  buildCommitPayload, draftFromPreview, filterInventory, importErrorKey, importWarningKey,
  inventoryStatus, joinInventory, linkOnlyPayload, providerIcon
} from './doc-import.logic';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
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
    NgTemplateOutlet, FormsModule, RouterLink, TranslateModule,
    CardComponent, IconComponent, ButtonComponent, BadgeComponent, InputComponent,
    DocEditorComponent, FieldHelpDirective, HelpTipComponent
  ],
  template: `
    <div class="di">
      <a class="di__back" routerLink="/wiki">
        <ds-icon name="arrow_back" [size]="16" />
        <span>{{ 'wiki.backToIndex' | translate }}</span>
      </a>

      <header class="di__head">
        <h1 class="ds-h1">{{ 'wiki.import.title' | translate }}</h1>
        <p class="di__lede">{{ 'wiki.import.lede' | translate }}</p>
        @if (projectId) {
          <p class="di__project">
            <ds-icon name="workspaces" [size]="16" />
            <span>{{ 'wiki.import.forProject' | translate: { name: projectName() } }}</span>
          </p>
        }
      </header>

      @switch (step()) {
        @case ('list') {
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
          <div class="di__toolbar">
            <ds-input
              size="sm"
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
                  [class.di__filter--active]="filter() === f"
                  (click)="filter.set(f)">
                  {{ filterKey(f) | translate }}
                </button>
              }
            </div>
          </div>

          <div class="di__add">
            <ds-input
              size="sm"
              class="di__add-input"
              [placeholder]="'wiki.import.addUrlPlaceholder' | translate"
              [help]="'fieldHelp.docImport.addUrl' | translate"
              [ngModel]="addUrl()"
              (ngModelChange)="addUrl.set($event)">
              <ds-icon ds-input-leading name="add_link" [size]="16" />
            </ds-input>
            <ds-button variant="secondary" size="sm" [disabled]="!addUrl().trim()" [disabledReason]="('disabledReason.urlRequired' | translate)" (click)="fetchUrl(addUrl(), null)">
              {{ 'wiki.import.addUrl' | translate }}
            </ds-button>
            <!-- A document that lives nowhere else (a review report, a note
                 written for OpsCore) has no link to start from. -->
            <ds-button variant="ghost" size="sm" (click)="startPaste(null)">
              <ds-icon ds-button-leading name="content_paste" [size]="16" />
              {{ 'wiki.import.pasteNoLink' | translate }}
            </ds-button>
            <ds-button variant="ghost" size="sm" (click)="startUpload(null)">
              <ds-icon ds-button-leading name="upload_file" [size]="16" />
              {{ 'wiki.import.uploadNoLink' | translate }}
            </ds-button>
          </div>

          @if (loadingInv()) {
            <p class="di__muted">{{ 'common.loading' | translate }}</p>
          } @else if (!inventory().length) {
            <ds-card padding="md">
              <p class="di__muted">{{ 'wiki.import.emptyInventory' | translate }}</p>
            </ds-card>
          } @else {
            <!-- Desktop table -->
            <ds-card padding="none" class="di__desktop">
              <table class="di__table">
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
                        <button type="button" class="di__refs-toggle" (click)="toggleRefs(l.normKey)">
                          {{ 'wiki.import.refsCount' | translate: { count: l.references.length } }}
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
            </ds-card>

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
                  <button type="button" class="di__refs-toggle" (click)="toggleRefs(l.normKey)">
                    {{ 'wiki.import.refsCount' | translate: { count: l.references.length } }}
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
                <ds-button variant="primary" size="sm" [loading]="busyKey() === l.normKey" (click)="fetchUrl(l.url, l)">
                  {{ 'wiki.import.actionFetch' | translate }}
                </ds-button>
              }
              <ds-button variant="secondary" size="sm" (click)="startPaste(l)">
                {{ 'wiki.import.actionPaste' | translate }}
              </ds-button>
              <ds-button variant="secondary" size="sm" (click)="startUpload(l)">
                {{ 'wiki.import.actionUpload' | translate }}
              </ds-button>
              <ds-button variant="ghost" size="sm" [loading]="linkOnlyKey() === l.normKey"
                         [disabled]="linkOnlyKey() === l.normKey" (click)="linkOnly(l)">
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
            <div class="di__field" [dsFieldHelp]="'fieldHelp.docImport.paste' | translate">
              <label class="di__label" for="di-paste">{{ 'wiki.import.pasteLabel' | translate }}<ds-help-tip /></label>
              <textarea
                id="di-paste"
                class="di__textarea"
                rows="14"
                [ngModel]="pasteText()"
                (ngModelChange)="pasteText.set($event)"></textarea>
            </div>
            <div class="di__panel-actions">
              <ds-button variant="ghost" (click)="backToList()">{{ 'common.back' | translate }}</ds-button>
              <ds-button variant="primary" [disabled]="!pasteText().trim()" [disabledReason]="('disabledReason.textRequired' | translate)" [loading]="busy()" (click)="runPaste()">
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
              accept=".docx,.pdf,.md,.markdown,.txt,.html,.htm"
              (change)="onFile($event)" />
            <p class="di__hint">{{ 'wiki.import.uploadHint' | translate }}</p>
            <div class="di__panel-actions">
              <ds-button variant="ghost" (click)="backToList()">{{ 'common.back' | translate }}</ds-button>
            </div>
          </ds-card>
        }

        @case ('editor') {
          @if (draft(); as d) {
            <h2 class="ds-h2 di__editor-title">{{ 'wiki.import.editorTitle' | translate }}</h2>
            <op-doc-editor
              [draft]="d"
              (draftChange)="draft.set($event)"
              [warnings]="warnings()"
              [busy]="busy()"
              [propertiesOpen]="true"
              [cancelLabel]="'wiki.import.backToList' | translate"
              (save)="commit()"
              (cancel)="backToList()" />
          }
        }
      }
    </div>
  `,
  styles: [`
    /* A size container, so the commit bar can tell how close the page's right
       edge comes to the FAB. It has to be the full-width host (.di is capped
       at 1100px and would hide the gutter). Containment makes the host the
       containing block for position: fixed — an overlay added here must
       re-parent to the body the way ds-select's panel does. */
    :host { display: block; container-type: inline-size; }
    .di {
      max-width: 1100px;
      margin: 0 auto;
      padding: 1.75rem 1.25rem 4rem;
      display: flex;
      flex-direction: column;
      gap: 1.25rem;
    }
    .di__back {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      align-self: flex-start;
      color: var(--text-secondary);
      text-decoration: none;
      font-size: 0.8125rem;
      font-weight: 500;
    }
    .di__back:hover { color: var(--accent); }
    .di__head { display: flex; flex-direction: column; gap: 0.375rem; }
    .di__head h1 { margin: 0; }
    .di__lede {
      margin: 0;
      max-width: 62ch;
      color: var(--text-secondary);
      font-size: 0.9375rem;
      line-height: 1.55;
    }
    .di__muted { color: var(--text-muted); margin: 0; }
    .di__project {
      display: inline-flex; align-items: center; gap: 0.375rem; align-self: flex-start;
      margin: 0.25rem 0 0; padding: 0.375rem 0.625rem;
      border-radius: var(--radius-md); background: var(--accent-soft);
      color: var(--text-primary); font-size: 0.875rem;
    }

    .di__toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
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
      align-items: center;
      gap: 0.5rem;
    }
    .di__add-input { flex: 1 1 280px; }

    /* Desktop table ↔ mobile cards (R2) */
    .di__desktop { display: none; }
    .di__mobile { display: flex; flex-direction: column; gap: 0.75rem; }
    @media (min-width: 768px) {
      .di__desktop { display: block; overflow-x: auto; }
      .di__mobile { display: none; }
    }

    .di__table {
      width: 100%;
      border-collapse: collapse;
      font-size: 0.875rem;
    }
    .di__table th {
      text-align: left;
      padding: 0.625rem 0.875rem;
      color: var(--text-muted);
      font-weight: 600;
      font-size: 0.75rem;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      border-bottom: 1px solid var(--border-subtle);
      white-space: nowrap;
    }
    .di__table td {
      padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: top;
    }
    .di__table tbody tr:last-child > * { border-bottom: none; }
    .di__table tr:last-child td { border-bottom: none; }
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
    .di__table .di__th-actions, .di__td-actions { text-align: right; }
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

    .di__editor-title { margin: 0; }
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
  private activeLink: InventoryLink | null = null;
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

  private loadInventory(): void {
    this.loadingInv.set(true);
    this.api.get<{ links: InventoryLink[] }>('/documents/link-inventory').subscribe({
      next: (res) => {
        this.inventory.set(res.links ?? []);
        this.loadingInv.set(false);
      },
      error: (e) => {
        this.loadingInv.set(false);
        this.toast.danger(this.translate.instant(importErrorKey(e?.error?.code)));
      }
    });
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
    if (!u) return;
    this.activeLink = link;
    this.busyKey.set(link?.normKey ?? '__add__');
    this.busy.set(true);
    this.api.post<DocPreview>('/documents/fetch-preview', { url: u }).subscribe({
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
    this.activeLink = link;
    this.step.set('upload');
  }

  protected onFile(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    const form = new FormData();
    form.append('file', file, file.name);
    this.runParse(form);
    input.value = '';
  }

  private runParse(form: FormData): void {
    this.busy.set(true);
    this.api.postForm<DocPreview>('/documents/parse-preview', form).subscribe({
      next: (preview) => {
        this.busy.set(false);
        const link = this.activeLink;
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

  /** Link whose link-only record is being created — guards a double click
   *  from posting the same document twice. */
  protected readonly linkOnlyKey = signal<string | null>(null);

  protected linkOnly(l: InventoryLink): void {
    if (this.linkOnlyKey()) return;
    this.linkOnlyKey.set(l.normKey);
    this.api.post<{ document: PortalDocument }>('/documents', linkOnlyPayload(l)).subscribe({
      next: () => {
        this.linkOnlyKey.set(null);
        this.toast.success(this.translate.instant('wiki.import.committed'));
        this.store.load(true).subscribe({ error: () => undefined });
      },
      error: (e) => {
        this.linkOnlyKey.set(null);
        this.commitError(e);
      }
    });
  }

  // ── editor ─────────────────────────────────────────────

  private openEditor(d: DocDraft, warnings: string[]): void {
    this.draft.set(d);
    this.warnings.set(warnings);
    this.step.set('editor');
  }

  protected warningText(code: string): string {
    const key = importWarningKey(code);
    return key ? this.translate.instant(key) : code;
  }

  protected backToList(): void {
    this.step.set('list');
    this.draft.set(null);
    this.warnings.set([]);
    this.activeLink = null;
  }

  // ── commit ─────────────────────────────────────────────

  protected commit(): void {
    const d = this.draft();
    if (!d || !d.title.trim()) return;
    this.busy.set(true);
    const payload = buildCommitPayload(d);
    if (this.projectId) payload['projectIds'] = [this.projectId];
    this.api.post<{ document: PortalDocument; warnings: string[] }>('/documents', payload).subscribe({
      next: (res) => {
        this.busy.set(false);
        this.toast.success(this.translate.instant('wiki.import.committed'));
        this.store.load(true).subscribe({ error: () => undefined });
        this.loadInventory();
        this.backToList();
        // After backToList(), which clears the editor's warnings — setting
        // them before meant the server's warnings were never seen.
        if (res.warnings?.length) this.warnings.set(res.warnings);
      },
      error: (e) => {
        this.busy.set(false);
        this.commitError(e);
      }
    });
  }

  private commitError(e: { error?: { code?: string; details?: { id?: string } } }): void {
    const code = e?.error?.code;
    this.toast.danger(this.translate.instant(importErrorKey(code)));
    const existingId = e?.error?.details?.id;
    if (code === 'duplicate_source' && existingId) {
      this.router.navigate(['/wiki/doc', existingId]);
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
