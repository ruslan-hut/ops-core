import {
  ChangeDetectionStrategy, Component, DestroyRef, ViewEncapsulation, computed, effect, inject, input, output, signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { TranslateService } from '@ngx-translate/core';
import { Observable, from, map, of, switchMap } from 'rxjs';

import { ModalComponent } from './modal.component';
import { IconComponent } from './icon.component';
import { SegComponent, DsSegOption } from './seg.component';
import { ButtonComponent } from './button.component';
import { FileFrameComponent } from './file-frame.component';
import { ToastService } from './toast.service';
import { StoredFileService, storedFileUrl } from '../stored-file';
import {
  DocSection, FILE_VIEW_MAX_BYTES, FileViewKind, FileViewTarget, columnLabel, decodeText, externalHref, fileViewKind,
  isNumericCell, parseDelimited, renderMarkdown, viewableSections,
} from '../file-view';

/** One sheet of a table view; a CSV is a workbook of one. */
interface ViewSheet {
  name: string;
  rows: string[][];
  truncated: boolean;
}

/** GET /files/{id}/sheets */
interface WorkbookPreview {
  sheets: ViewSheet[];
  truncated: boolean;
}

/** GET /files/{id}/document */
interface DocumentPreview {
  sections: DocSection[];
  warnings: string[];
  truncated: boolean;
}

type Loaded =
  | { kind: 'text'; text: string }
  | { kind: 'markdown'; text: string; html: string }
  | { kind: 'table'; sheets: ViewSheet[]; truncated: boolean }
  | { kind: 'document'; sections: DocSection[]; note: 'truncated' | 'partial' | null }
  | { kind: 'pdf' };

type ViewState = 'loading' | 'ready' | 'tooLarge' | 'failed';

/** Rows drawn at first and added per press: a sheet's cap is thousands of rows
 *  of tens of cells, more than a tab should lay out to show the first screen. */
const ROWS_STEP = 500;

/**
 * Reads a stored file in place: text, Markdown, CSV/TSV, Excel workbooks, Word
 * documents and,
 * where the browser can show one in a frame, PDF. Rides on `ds-modal`, so it
 * stacks above the task drawer, traps focus and closes on Esc and the scrim.
 * Mount it for the file being read (`@if`); pictures have `ds-image-viewer`.
 *
 * Usage: <ds-file-viewer [file]="f" (closed)="f = null" />
 */
let nextViewerId = 0;

@Component({
  selector: 'ds-file-viewer',
  standalone: true,
  imports: [ModalComponent, IconComponent, SegComponent, ButtonComponent, FileFrameComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-modal [open]="true" size="full" [ariaLabel]="file().name" (closed)="closed.emit()">
      <div class="ds-fv">
        <header class="ds-fv__head">
          <span class="ds-fv__name" [title]="file().name">{{ file().name }}</span>
          @if (markdown()) {
            <ds-seg [inline]="true" [iconOnly]="true" [options]="markdownModes()"
                    [value]="markdownMode()" (change)="markdownMode.set($any($event))"
                    [ariaLabel]="t('ds.fileViewer.mode')" />
          }
          <button type="button" class="ds-fv__btn" (click)="download()"
                  [attr.aria-label]="t('ds.imageViewer.download')" [title]="t('ds.imageViewer.download')">
            <ds-icon name="download" [size]="20" />
          </button>
          <button type="button" class="ds-fv__btn" (click)="closed.emit()" [attr.aria-label]="t('common.close')">
            <ds-icon name="close" [size]="20" />
          </button>
        </header>

        @if (tableData(); as table) {
          @if (table.sheets.length > 1) {
            <!-- A real tablist: only the open tab is a tab stop, left/right
                 move between them, and each one names the panel it fills. -->
            <div class="ds-fv__tabs" role="tablist" [attr.aria-label]="t('ds.fileViewer.sheets')"
                 (keydown)="onTabsKey($event, table.sheets.length)">
              @for (s of table.sheets; track $index) {
                <button type="button" class="ds-fv__tab" role="tab" [id]="tabId($index)"
                        [class.ds-fv__tab--active]="$index === sheetAt()"
                        [attr.aria-selected]="$index === sheetAt()"
                        [attr.aria-controls]="panelId"
                        [attr.tabindex]="$index === sheetAt() ? 0 : -1"
                        [title]="s.name" (click)="pickSheet($index)">{{ s.name }}</button>
              }
            </div>
          }
          @if (table.truncated || sheet()?.truncated) {
            <p class="ds-fv__note">
              <ds-icon name="info" [size]="16" />
              {{ t('ds.fileViewer.truncated') }}
            </p>
          }
        }

        @if (docData()?.note; as note) {
          <p class="ds-fv__note">
            <ds-icon name="info" [size]="16" />
            {{ t(note === 'truncated' ? 'ds.fileViewer.truncated' : 'ds.fileViewer.partial') }}
          </p>
        }

        <!-- Scrollable, so it is a tab stop; named, so the stop says what it
             holds, and a sheet's panel when the file is a workbook. -->
        <div class="ds-fv__body" tabindex="0" [id]="panelId"
             [attr.role]="tableData() ? 'tabpanel' : 'group'"
             [attr.aria-labelledby]="tableData() && tableData()!.sheets.length > 1 ? tabId(sheetAt()) : null"
             [attr.aria-label]="tableData() && tableData()!.sheets.length > 1 ? null : file().name">
          @switch (state()) {
            @case ('loading') {
              <p class="ds-fv__status">{{ t('ds.fileViewer.loading') }}</p>
            }
            @case ('tooLarge') {
              <div class="ds-fv__status">
                <ds-icon name="download" [size]="32" />
                <p>{{ t('ds.fileViewer.tooLarge') }}</p>
                <ds-button variant="secondary" (click)="download()">{{ t('ds.imageViewer.download') }}</ds-button>
              </div>
            }
            @case ('failed') {
              <div class="ds-fv__status">
                <ds-icon name="error" [size]="32" />
                <p>{{ t('ds.fileViewer.failed') }}</p>
                <ds-button variant="secondary" (click)="download()">{{ t('ds.imageViewer.download') }}</ds-button>
              </div>
            }
            @case ('ready') {
              @if (plainText(); as text) {
                <pre class="ds-fv__text">{{ text }}</pre>
              } @else if (markdown() && markdownMode() === 'rendered') {
                <div class="ds-md" [innerHTML]="markdown()!.html" (click)="onMarkdownClick($event)"></div>
              } @else if (docData()?.sections?.length) {
                <!-- What the server's docx reader produces, drawn as text: no
                     HTML from the file, pictures only inline (viewableSections). -->
                <div class="ds-md ds-fv__doc">
                  @for (s of docData()!.sections; track $index) {
                    @switch (s.type) {
                      @case ('h1') { <h1>{{ s.text }}</h1> }
                      @case ('h2') { <h2>{{ s.text }}</h2> }
                      @case ('h3') { <h3>{{ s.text }}</h3> }
                      @case ('quote') { <blockquote>{{ s.text }}</blockquote> }
                      @case ('list') {
                        @if (s.ordered) {
                          <ol [attr.start]="s.start || null">
                            @for (item of s.items; track $index) { <li>{{ item }}</li> }
                          </ol>
                        } @else {
                          <ul>
                            @for (item of s.items; track $index) { <li>{{ item }}</li> }
                          </ul>
                        }
                      }
                      @case ('table') {
                        <table>
                          @for (row of s.rows; track $index; let first = $first) {
                            <tr>
                              @for (cell of row; track $index) {
                                @if (first && s.header) { <th scope="col">{{ cell }}</th> } @else { <td>{{ cell }}</td> }
                              }
                            </tr>
                          }
                        </table>
                      }
                      @case ('image') { <img [src]="s.src" [alt]="s.alt ?? ''" loading="lazy" /> }
                      @default { <p>{{ s.text }}</p> }
                    }
                  }
                </div>
              } @else if (isPdf()) {
                <ds-file-frame class="ds-fv__pdf" [file]="file()" />
              } @else if (tableData()) {
                @if (rows().length === 0) {
                  <p class="ds-fv__status">{{ t('ds.fileViewer.emptySheet') }}</p>
                } @else {
                  <table class="ds-fv__table ds-tabular">
                    <thead>
                      <tr>
                        <th class="ds-fv__rownum" scope="col"></th>
                        @for (c of columns(); track c) { <th scope="col">{{ c }}</th> }
                      </tr>
                    </thead>
                    <tbody>
                      @for (row of rows(); track $index) {
                        <tr>
                          <th class="ds-fv__rownum" scope="row">{{ $index + 1 }}</th>
                          @for (cell of row; track $index) {
                            <td [class.ds-fv__num]="isNumeric(cell)">{{ cell }}</td>
                          }
                        </tr>
                      }
                    </tbody>
                  </table>
                  @if (hiddenRows() > 0) {
                    <div class="ds-fv__more">
                      <ds-button variant="secondary" size="sm" (click)="shownRows.set(shownRows() + step)">
                        {{ t('ds.fileViewer.showMore') }}
                      </ds-button>
                    </div>
                  }
                }
              } @else {
                <p class="ds-fv__status">{{ t('ds.fileViewer.empty') }}</p>
              }
            }
          }
        </div>
      </div>
    </ds-modal>
  `,
  styles: [`
    /* The panel's own max-height, less its borders: a fixed frame, so a table's
       sticky header and a PDF have a scroller of their own. */
    .ds-fv { display: flex; flex-direction: column; height: calc(100dvh - 2rem - 2px); min-height: 0; }
    .ds-fv__head {
      display: flex; align-items: center; gap: 0.5rem; flex-shrink: 0;
      padding: 0.5rem 0.5rem 0.5rem 1rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .ds-fv__name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .ds-fv__btn {
      display: inline-flex; align-items: center; justify-content: center;
      width: 40px; height: 40px; flex-shrink: 0;
      border: none; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary); cursor: pointer;
    }
    .ds-fv__btn:hover { background: var(--surface-sunken); color: var(--text-primary); }

    .ds-fv__tabs {
      display: flex; gap: 0.25rem; flex-shrink: 0;
      padding: 0.25rem 0.5rem; overflow-x: auto;
      background: var(--surface-sunken);
    }
    .ds-fv__tab {
      flex-shrink: 0; max-width: 16rem; min-height: 32px; padding: 0 0.75rem;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
      border: none; border-radius: var(--radius-sm);
      background: transparent; color: var(--text-secondary);
      font: inherit; font-size: 0.8125rem; cursor: pointer;
    }
    .ds-fv__tab:hover { color: var(--text-primary); }
    .ds-fv__tab--active { background: var(--surface-overlay); color: var(--text-primary); box-shadow: var(--shadow-1); }

    .ds-fv__note {
      display: flex; align-items: center; gap: 0.375rem; flex-shrink: 0; margin: 0;
      padding: 0.375rem 1rem;
      background: var(--surface-sunken);
      color: var(--text-secondary); font-size: 0.8125rem;
    }

    .ds-fv__body { flex: 1; min-height: 0; overflow: auto; }
    .ds-fv__status {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 3rem 1rem; text-align: center; color: var(--text-secondary);
    }
    .ds-fv__status p { margin: 0; }

    .ds-fv__text {
      margin: 0; padding: 1rem;
      font-family: var(--font-mono);
      font-size: 0.8125rem; line-height: 1.5;
      white-space: pre-wrap; overflow-wrap: anywhere;
    }
    .ds-fv__pdf { height: 100%; }

    /* Sized by its content, so a wide sheet scrolls rather than crushing its
       columns. Sideways scrolling is the point of a spreadsheet, on a phone
       too: unlike a list, its columns mean something only side by side. */
    .ds-fv__table { width: max-content; border-collapse: separate; border-spacing: 0; font-size: 0.8125rem; }
    .ds-fv__table th, .ds-fv__table td {
      padding: 0.25rem 0.5rem; max-width: 24rem; min-width: 3rem;
      border-right: 1px solid var(--border-subtle);
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: top; white-space: pre-wrap; overflow-wrap: anywhere;
    }
    .ds-fv__table th {
      background: var(--surface-sunken); color: var(--text-muted);
      font-weight: 500; text-align: center;
    }
    .ds-fv__table thead th { position: sticky; top: 0; z-index: 1; }
    .ds-fv__table .ds-fv__rownum { position: sticky; left: 0; z-index: 1; min-width: 2.5rem; }
    .ds-fv__table thead .ds-fv__rownum { z-index: 2; }
    .ds-fv__num { text-align: right; }
    .ds-fv__more { position: sticky; left: 0; width: max-content; padding: 0.75rem 1rem; }

    .ds-fv__doc p, .ds-fv__doc li, .ds-fv__doc td, .ds-fv__doc th, .ds-fv__doc blockquote { white-space: pre-wrap; }
    .ds-fv__doc img { display: block; max-width: 100%; height: auto; margin: 0 0 0.75em; }
  `],
})
export class FileViewerComponent {
  readonly file = input.required<FileViewTarget>();
  readonly closed = output<void>();

  private readonly http = inject(HttpClient);
  private readonly stored = inject(StoredFileService);
  private readonly translate = inject(TranslateService);
  private readonly toasts = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly step = ROWS_STEP;
  protected readonly state = signal<ViewState>('loading');
  private readonly loaded = signal<Loaded | null>(null);

  protected readonly plainText = computed(() => {
    const l = this.loaded();
    if (l?.kind === 'text') return l.text;
    return l?.kind === 'markdown' && this.markdownMode() === 'source' ? l.text : '';
  });
  protected readonly markdown = computed(() => {
    const l = this.loaded();
    return l?.kind === 'markdown' ? l : null;
  });
  protected readonly isPdf = computed(() => this.loaded()?.kind === 'pdf');
  protected readonly docData = computed(() => {
    const l = this.loaded();
    return l?.kind === 'document' ? l : null;
  });
  protected readonly tableData = computed(() => {
    const l = this.loaded();
    return l?.kind === 'table' ? l : null;
  });

  protected readonly markdownMode = signal<'rendered' | 'source'>('rendered');
  protected readonly markdownModes = computed<DsSegOption[]>(() => [
    { value: 'rendered', label: this.t('ds.fileViewer.rendered'), icon: 'visibility' },
    { value: 'source', label: this.t('ds.fileViewer.source'), icon: 'code' },
  ]);

  protected readonly sheetAt = signal(0);
  protected readonly sheet = computed(() => this.tableData()?.sheets[this.sheetAt()] ?? null);
  protected readonly shownRows = signal(ROWS_STEP);
  protected readonly rows = computed(() => (this.sheet()?.rows ?? []).slice(0, this.shownRows()));
  protected readonly hiddenRows = computed(() => (this.sheet()?.rows.length ?? 0) - this.rows().length);
  /** The widest shown row decides the columns; rows may be shorter. */
  protected readonly columns = computed(() => {
    const width = this.rows().reduce((w, r) => Math.max(w, r.length), 0);
    return Array.from({ length: width }, (_, i) => columnLabel(i));
  });

  protected readonly isNumeric = isNumericCell;
  protected t(key: string): string { return this.translate.instant(key); }

  constructor() {
    effect((onCleanup) => {
      const f = this.file();
      const kind = fileViewKind(f);
      this.state.set('loading');
      this.loaded.set(null);
      this.sheetAt.set(0);
      this.shownRows.set(ROWS_STEP);
      if (!kind) {
        this.state.set('failed');
        return;
      }
      if (f.sizeBytes > FILE_VIEW_MAX_BYTES[kind]) {
        this.state.set('tooLarge');
        return;
      }
      const sub = this.load(f, kind).subscribe({
        next: (l) => {
          this.loaded.set(l);
          this.state.set('ready');
        },
        error: (err: unknown) => {
          const code = err instanceof HttpErrorResponse ? err.error?.code : '';
          this.state.set(code === 'too_large_to_preview' ? 'tooLarge' : 'failed');
        },
      });
      onCleanup(() => sub.unsubscribe());
    });
  }

  private load(f: FileViewTarget, kind: FileViewKind): Observable<Loaded> {
    if (kind === 'workbook') {
      return this.http.get<WorkbookPreview>(`/api/v1/files/${encodeURIComponent(f.id)}/sheets`).pipe(
        map((wb) => ({ kind: 'table' as const, sheets: wb.sheets ?? [], truncated: wb.truncated })),
      );
    }
    if (kind === 'document') {
      return this.http.get<DocumentPreview>(`/api/v1/files/${encodeURIComponent(f.id)}/document`).pipe(
        map((doc): Loaded => ({
          kind: 'document',
          sections: viewableSections(doc.sections),
          note: doc.truncated ? 'truncated' : (doc.warnings?.length ? 'partial' : null),
        })),
      );
    }
    // A PDF is read by the frame that shows it.
    if (kind === 'pdf') return of<Loaded>({ kind: 'pdf' });
    const blob$ = this.stored.blobAt(storedFileUrl(f));
    const text$ = blob$.pipe(
      switchMap((blob) => from(blob.arrayBuffer())),
      map((buf) => decodeText(new Uint8Array(buf))),
    );
    if (kind === 'markdown') {
      return text$.pipe(switchMap((text) =>
        from(renderMarkdown(text)).pipe(map((html): Loaded => ({ kind: 'markdown', text, html })))));
    }
    if (kind === 'table') {
      return text$.pipe(map((text): Loaded => {
        const { rows, truncated } = parseDelimited(text, f.name);
        return { kind: 'table', sheets: [{ name: f.name, rows, truncated }], truncated: false };
      }));
    }
    return text$.pipe(map((text): Loaded => ({ kind: 'text', text })));
  }

  protected pickSheet(index: number): void {
    this.sheetAt.set(index);
    this.shownRows.set(ROWS_STEP);
  }

  private readonly uid = nextViewerId++;
  protected readonly panelId = `ds-fv-panel-${this.uid}`;
  protected tabId(index: number): string { return `ds-fv-tab-${this.uid}-${index}`; }

  /** Left / right / Home / End over the sheet tabs, as a tablist does. */
  protected onTabsKey(e: KeyboardEvent, count: number): void {
    const at = this.sheetAt();
    const to = e.key === 'ArrowRight' ? (at + 1) % count
      : e.key === 'ArrowLeft' ? (at - 1 + count) % count
      : e.key === 'Home' ? 0
      : e.key === 'End' ? count - 1
      : -1;
    if (to < 0) return;
    e.preventDefault();
    this.pickSheet(to);
    const tabs = e.currentTarget as HTMLElement;
    (tabs.children[to] as HTMLElement | undefined)?.focus();
  }

  /** Links in a rendered file leave for a new tab, or stay put: the file sits
   *  over the app, and the app is not what it links to. */
  protected onMarkdownClick(e: MouseEvent): void {
    const a = (e.target as Element | null)?.closest?.('a');
    if (!a) return;
    e.preventDefault();
    const href = externalHref(a.getAttribute('href'));
    if (href) window.open(href, '_blank', 'noopener,noreferrer');
  }

  protected download(): void {
    const f = this.file();
    this.stored.downloadAt(storedFileUrl(f), f.name)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({ error: () => this.toasts.danger(this.t('ds.imageViewer.downloadFailed')) });
  }
}
