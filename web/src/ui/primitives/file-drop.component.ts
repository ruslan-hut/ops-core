import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, ViewChild,
  ViewEncapsulation, computed, inject, input, output, signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { CommonModule } from '@angular/common';
import { HttpClient, HttpEventType } from '@angular/common/http';
import { TranslateService } from '@ngx-translate/core';

import { ConfirmService } from './confirm.service';
import { IconComponent } from './icon.component';
import { FileSrcDirective } from './file-src.directive';
import { DsViewerImage, ImageViewerComponent } from './image-viewer.component';
import { FileViewerComponent } from './file-viewer.component';
import { StoredFileService, isPreviewableImage } from '../stored-file';
import { FILE_ACCEPT, fileIcon, opensInViewer } from '../file-view';
import { ToastService } from './toast.service';

/** Wire shape of a persisted file row (mirrors files.File on the
 *  backend, minus the binary Data field which is hidden by JSON tag). */
export interface DsFileMeta {
  id: string;
  name: string;
  mimeType: string;
  sizeBytes: number;
  uploadedBy: string;
  uploadedAt: string;
  scope: string;
  scopeRef: string;
}

/** A file mid-upload — used by the local list so we can show a
 *  progress bar without a server round-trip. Becomes a DsFileMeta
 *  once the upload completes. */
interface PendingUpload {
  key: string;       // local-only id for ngFor track-by
  file: File;
  progress: number;  // 0..1
  error?: string;
}

/**
 * Drag-and-drop file upload primitive. Uploads to /api/v1/files via
 * multipart POST. Reads `scope` + `scopeRef` as inputs and tags every
 * upload with them; the parent gates permission server-side.
 *
 * Usage:
 *   <ds-file-drop scope="task" [scopeRef]="taskId"
 *                 (uploaded)="onUploaded($event)" />
 *
 * Renders a drop zone + existing-files list + per-upload progress
 * row. The existing-files list is owned by the host — pass `[files]`
 * to render, then refresh after `(uploaded)` fires.
 */
@Component({
  selector: 'ds-file-drop',
  standalone: true,
  imports: [CommonModule, IconComponent, FileSrcDirective, ImageViewerComponent, FileViewerComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ds-fd"
         [class.ds-fd--dragging]="isDragging()"
         [class.ds-fd--compact]="compact()"
         (dragenter)="onDragEnter($event)"
         (dragover)="onDragOver($event)"
         (dragleave)="onDragLeave($event)"
         (drop)="onDrop($event)">

      <!-- Compact: pictures as a grid of thumbnails, the rest as rows. -->
      @if (compact() && images().length > 0) {
        <ul class="ds-fd__grid">
          @for (f of images(); track f.id) {
            <li class="ds-fd__tile">
              <button type="button" class="ds-fd__tile-btn" (click)="view(f)"
                      [title]="f.name"
                      [attr.aria-label]="t('ds.imageViewer.open') + ' ' + f.name">
                <img [dsFileSrc]="f.id" [alt]="f.name" loading="lazy" />
              </button>
              @if (canDelete(f)) {
                <button type="button" class="ds-fd__tile-del"
                        (click)="deleteFile(f)"
                        [attr.aria-label]="t('ds.fileDrop.delete')">
                  <ds-icon name="close" [size]="12" />
                </button>
              }
            </li>
          }
        </ul>
      }

      @if (listed().length > 0) {
        <ul class="ds-fd__list">
          @for (f of listed(); track f.id) {
            <li class="ds-fd__item">
              <span class="ds-fd__icon">
                <ds-icon [name]="iconFor(f)" [size]="16" />
              </span>
              @if (isImage(f.mimeType)) {
                <button type="button" class="ds-fd__thumb-link" (click)="view(f)"
                        [attr.aria-label]="t('ds.imageViewer.open') + ' ' + f.name">
                  <img class="ds-fd__thumb" [dsFileSrc]="f.id" [alt]="f.name" loading="lazy" />
                </button>
              }
              <button type="button" class="ds-fd__name"
                      (click)="open(f)"
                      [title]="f.name">{{ f.name }}</button>
              <span class="ds-fd__size">{{ formatSize(f.sizeBytes) }}</span>
              @if (canDelete(f)) {
                <button type="button" class="ds-fd__del"
                        (click)="deleteFile(f)"
                        [attr.aria-label]="t('ds.fileDrop.delete')">
                  <ds-icon name="close" [size]="14" />
                </button>
              }
            </li>
          }
        </ul>
      }

      @for (p of pending(); track p.key) {
        <div class="ds-fd__pending"
             [class.ds-fd__pending--error]="!!p.error">
          <span class="ds-fd__name">{{ p.file.name }}</span>
          @if (p.error) {
            <span class="ds-fd__error">{{ p.error }}</span>
          } @else {
            <div class="ds-fd__bar">
              <div class="ds-fd__bar-fill" [style.width.%]="p.progress * 100"></div>
            </div>
          }
        </div>
      }

      @if (!disabled() && compact()) {
        <label class="ds-fd__add">
          <ds-icon name="attach_file" [size]="16" />
          <span>{{ t('ds.fileDrop.add') }}</span>
          <input type="file" class="ds-fd__input"
                 [accept]="accept()"
                 [multiple]="multiple()"
                 (change)="onPick($event)" />
        </label>
      } @else if (!disabled()) {
        <label class="ds-fd__zone">
          <ds-icon name="upload_file" [size]="20" />
          <span class="ds-fd__zone-label">{{ t('ds.fileDrop.drop') }}</span>
          <span class="ds-fd__zone-hint">{{ hint() || t('ds.fileDrop.hint') }}</span>
          <input #picker type="file" class="ds-fd__input"
                 [accept]="accept()"
                 [multiple]="multiple()"
                 (change)="onPick($event)" />
        </label>
      }
      @if (camera() && !disabled()) {
        <label class="ds-fd__camera">
          <ds-icon name="photo_camera" [size]="16" />
          <span>{{ t('ds.fileDrop.camera') }}</span>
          <input type="file" class="ds-fd__input" accept="image/*" capture="environment"
                 (change)="onPick($event)" />
        </label>
      }
    </div>
    @if (viewing(); as v) {
      <ds-image-viewer [images]="v.images" [index]="v.index" [open]="true" (closed)="viewing.set(null)" />
    }
    @if (reading(); as r) {
      <ds-file-viewer [file]="r" (closed)="reading.set(null)" />
    }
  `,
  styles: [`
    .ds-fd {
      display: flex; flex-direction: column;
      gap: 0.5rem;
    }
    .ds-fd--dragging .ds-fd__zone {
      border-color: var(--accent);
      background: var(--accent-soft);
    }

    .ds-fd__zone {
      display: flex; flex-direction: column; align-items: center;
      gap: 0.25rem;
      padding: 1rem;
      border: 1px dashed var(--border-strong);
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  border-color var(--motion-fast) var(--motion-ease);
      color: var(--text-secondary);
    }
    .ds-fd__zone:hover {
      background: var(--surface-raised);
      border-color: var(--border-default);
    }
    .ds-fd__zone-label { font-size: 0.875rem; font-weight: 500; color: var(--text-primary); }
    .ds-fd__zone-hint { font-size: 0.75rem; color: var(--text-muted); }
    /* Visually hidden but still in the tab order, so the zone is reachable by
       keyboard; the ring is drawn on the zone the input lives in. */
    .ds-fd__zone { position: relative; }
    .ds-fd__input {
      position: absolute;
      width: 1px; height: 1px;
      padding: 0; margin: -1px;
      overflow: hidden;
      clip: rect(0 0 0 0);
      clip-path: inset(50%);
      white-space: nowrap;
      border: 0;
    }
    .ds-fd__zone:has(.ds-fd__input:focus-visible) {
      outline: 2px solid var(--focus-ring);
      outline-offset: 2px;
    }

    .ds-fd__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .ds-fd__item {
      display: grid;
      grid-template-columns: auto auto 1fr auto auto;
      align-items: center; gap: 0.5rem;
      padding: 0.375rem 0.5rem;
      background: var(--surface-canvas);
      border-radius: var(--radius-sm);
      font-size: 0.8125rem;
    }
    .ds-fd__icon {
      display: inline-flex; align-items: center; justify-content: center;
      width: 24px; height: 24px;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
    }
    .ds-fd__grid {
      display: grid; grid-template-columns: repeat(auto-fill, minmax(72px, 1fr));
      gap: 0.5rem; list-style: none; margin: 0; padding: 0;
    }
    .ds-fd__tile { position: relative; aspect-ratio: 1; }
    .ds-fd__tile-btn {
      display: block; width: 100%; height: 100%; padding: 0; cursor: zoom-in;
      border: 1px solid var(--border-subtle); border-radius: var(--radius-sm);
      background: var(--surface-sunken); overflow: hidden;
    }
    .ds-fd__tile-btn img { display: block; width: 100%; height: 100%; object-fit: cover; }
    .ds-fd__tile-del {
      position: absolute; top: 0.25rem; right: 0.25rem;
      display: inline-flex; align-items: center; justify-content: center;
      width: 24px; height: 24px; padding: 0; cursor: pointer;
      border: none; border-radius: var(--radius-pill);
      background: var(--surface-overlay); color: var(--text-secondary);
      box-shadow: var(--shadow-2);
    }
    .ds-fd__tile-del:hover { color: var(--text-primary); }
    .ds-fd__add {
      position: relative;
      display: inline-flex; align-items: center; gap: 0.375rem; align-self: flex-start;
      min-height: 32px; padding: 0.25rem 0.625rem; cursor: pointer;
      border: 1px dashed var(--border-strong); border-radius: var(--radius-md);
      color: var(--text-secondary); font-size: 0.8125rem;
    }
    .ds-fd__add:hover { color: var(--accent); border-color: var(--accent); }
    .ds-fd__camera {
      position: relative;
      display: inline-flex; align-items: center; justify-content: center; gap: 0.375rem;
      min-height: 40px; padding: 0.25rem 0.75rem; cursor: pointer;
      border: 1px solid var(--border-strong); border-radius: var(--radius-md);
      color: var(--text-primary); font-size: 0.875rem;
    }
    .ds-fd__camera:has(.ds-fd__input:focus-visible) { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
    /* A camera is what a phone has; a desktop picker would only repeat the zone. */
    @media (pointer: fine) { .ds-fd__camera { display: none; } }
    .ds-fd--compact.ds-fd--dragging {
      outline: 2px dashed var(--accent); outline-offset: 4px; border-radius: var(--radius-md);
    }
    .ds-fd__thumb-link {
      display: inline-flex; padding: 0; border: none; background: none; cursor: zoom-in;
    }
    .ds-fd__thumb {
      width: 32px; height: 32px;
      object-fit: cover;
      border-radius: var(--radius-sm);
      border: 1px solid var(--border-subtle);
    }
    .ds-fd__name {
      color: var(--text-primary);
      text-decoration: none;
      padding: 0; border: none; background: none; font: inherit; text-align: left;
      cursor: pointer;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
      min-width: 0;
    }
    .ds-fd__name:hover { text-decoration: underline; color: var(--accent); }
    .ds-fd__size {
      font-size: 0.6875rem; color: var(--text-muted);
      font-variant-numeric: tabular-nums;
    }
    .ds-fd__del {
      display: inline-flex; align-items: center; justify-content: center;
      width: 22px; height: 22px;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted); border-radius: 50%;
    }
    .ds-fd__del:hover { background: var(--surface-sunken); color: var(--status-blocked-fg); }

    .ds-fd__pending {
      display: flex; flex-direction: column; gap: 0.25rem;
      padding: 0.375rem 0.5rem;
      background: var(--surface-canvas);
      border-radius: var(--radius-sm);
      font-size: 0.8125rem;
    }
    .ds-fd__pending--error { background: var(--status-blocked-bg); }
    .ds-fd__bar { height: 3px; background: var(--surface-sunken); border-radius: var(--radius-pill); overflow: hidden; }
    .ds-fd__bar-fill { height: 100%; background: var(--accent); transition: width 120ms linear; }
    .ds-fd__error { color: var(--status-blocked-fg); font-size: 0.75rem; }
  `],
})
export class FileDropComponent {
  private readonly http = inject(HttpClient);
  private readonly translate = inject(TranslateService);
  private readonly toasts = inject(ToastService);
  private readonly stored = inject(StoredFileService);
  private readonly dialogs = inject(ConfirmService);
  private readonly destroyRef = inject(DestroyRef);

  /** Backend scope tag. "task" or "comment". */
  readonly scope = input.required<string>();
  /** Parent id this upload attaches to. */
  readonly scopeRef = input.required<string>();
  /** Existing files to render. Host owns the list and refreshes on (uploaded). */
  readonly files = input<DsFileMeta[]>([]);
  /** Current user's email — used by canDelete() to gate the × button. */
  readonly currentUserEmail = input('');
  /** When true, the drop zone hides — used in read-only contexts. */
  readonly disabled = input(false);
  /** Pictures as a thumbnail grid and a small "add" control instead of the
   *  drop zone — for a host where the files are content (a task's Overview).
   *  Dropping onto the block still uploads. */
  readonly compact = input(false);
  /** When true, the picker accepts multiple files (default true). */
  readonly multiple = input(true);
  /** `accept` attribute on the file input; a host can pass a tighter list
   *  (e.g. only images). */
  readonly accept = input(FILE_ACCEPT);
  /** Replaces the zone's default limits line, for a parent with its own. */
  readonly hint = input('');
  /** Adds a "Take a photo" button that opens the phone's camera. */
  readonly camera = input(false);
  /** Runs before an upload and resolves the scopeRef to tag it with — for a
   *  parent created on its first file (a new payment request draft). null
   *  drops the upload. */
  readonly prepare = input<(() => Promise<string | null>) | null>(null);

  readonly uploaded = output<DsFileMeta>();
  readonly deleted = output<string>();
  /** Files not yet stored (waiting for `prepare` or uploading), so a host can hold a submit until they land. */
  readonly pendingChange = output<number>();
  private preparing = 0;

  @ViewChild('picker') private picker!: ElementRef<HTMLInputElement>;

  protected readonly pending = signal<PendingUpload[]>([]);
  protected readonly isDragging = signal(false);

  protected t(key: string): string { return this.translate.instant(key); }

  protected onPick(ev: Event): void {
    const input = ev.target as HTMLInputElement;
    if (!input.files) return;
    this.handleFiles(Array.from(input.files));
    input.value = '';
  }

  /** dragenter/dragleave fire for every child the pointer crosses, and the
   *  leave from the wrapper can arrive before the enter on a child (or with
   *  the child as target), so a target check left the highlight stuck on.
   *  Counting enters against leaves is the reliable form. */
  private dragDepth = 0;

  protected onDragEnter(ev: DragEvent): void {
    ev.preventDefault();
    this.dragDepth++;
    this.isDragging.set(true);
  }
  protected onDragOver(ev: DragEvent): void {
    ev.preventDefault();
  }
  protected onDragLeave(_ev: DragEvent): void {
    this.dragDepth = Math.max(0, this.dragDepth - 1);
    if (this.dragDepth === 0) this.isDragging.set(false);
  }
  protected onDrop(ev: DragEvent): void {
    ev.preventDefault();
    this.dragDepth = 0;
    this.isDragging.set(false);
    if (!ev.dataTransfer) return;
    this.handleFiles(Array.from(ev.dataTransfer.files));
  }

  private async handleFiles(files: File[]): Promise<void> {
    if (files.length === 0) return;
    let ref = this.scopeRef();
    const prepare = this.prepare();
    if (prepare) {
      this.preparing += files.length;
      this.emitPending();
      let prepared: string | null = null;
      try {
        prepared = await prepare();
      } catch {
        prepared = null;
      } finally {
        this.preparing -= files.length;
      }
      if (!prepared) {
        this.emitPending();
        return;
      }
      ref = prepared;
    }
    for (const f of files) this.upload(f, ref);
  }

  private emitPending(): void {
    this.pendingChange.emit(this.preparing + this.pending().filter((p) => !p.error).length);
  }

  private upload(file: File, scopeRef: string): void {
    const key = 'p' + Math.random().toString(36).slice(2);
    const row: PendingUpload = { key, file, progress: 0 };
    this.pending.update((rows) => [...rows, row]);
    this.emitPending();

    const fd = new FormData();
    fd.append('scope', this.scope());
    fd.append('scopeRef', scopeRef);
    fd.append('file', file, file.name);

    this.http.post<DsFileMeta>('/api/v1/files', fd, {
      reportProgress: true,
      observe: 'events',
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (ev) => {
        if (ev.type === HttpEventType.UploadProgress && ev.total) {
          const progress = Math.min(1, ev.loaded / ev.total);
          this.pending.update((rows) =>
            rows.map((p) => (p.key === key ? { ...p, progress } : p)));
        }
        if (ev.type === HttpEventType.Response && ev.body) {
          this.pending.update((rows) => rows.filter((p) => p.key !== key));
          this.uploaded.emit(ev.body);
          this.emitPending();
        }
      },
      error: (err) => {
        const message = err?.error?.code === 'bad_type'
          ? this.t('ds.fileDrop.badType')
          : err?.error?.error ?? this.t('ds.fileDrop.uploadFailed');
        this.pending.update((rows) =>
          rows.map((p) => (p.key === key ? { ...p, error: message } : p)));
        this.emitPending();
        // Leave the row visible for a few seconds so the user sees
        // the error; auto-clear after 5s so it doesn't pile up.
        setTimeout(() => {
          this.pending.update((rows) => rows.filter((p) => p.key !== key));
        }, 5000);
      },
    });
  }

  protected async deleteFile(f: DsFileMeta): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.t('ds.fileDrop.deleteConfirm'),
      confirmLabel: this.t('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.http.delete(`/api/v1/files/${f.id}`)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: () => this.deleted.emit(f.id),
        error: (err) => this.toasts.danger(
          err?.error?.error ?? this.t('ds.fileDrop.deleteFailed')),
      });
  }

  protected canDelete(f: DsFileMeta): boolean {
    if (this.disabled()) return false;
    const me = this.currentUserEmail();
    return me !== '' && (f.uploadedBy || '').toLowerCase() === me.toLowerCase();
  }

  protected isImage(mime: string): boolean {
    return isPreviewableImage(mime);
  }

  protected readonly images = computed(() => this.files().filter((f) => this.isImage(f.mimeType)));
  /** Rows: everything, or in compact mode what the grid doesn't show. */
  protected readonly listed = computed(() =>
    this.compact() ? this.files().filter((f) => !this.isImage(f.mimeType)) : this.files());

  /** Pictures of the list, for the viewer's previous / next. */
  protected readonly viewing = signal<{ images: DsViewerImage[]; index: number } | null>(null);

  protected view(f: DsFileMeta): void {
    const images = this.files()
      .filter((x) => this.isImage(x.mimeType))
      .map((x) => ({ id: x.id, name: x.name }));
    this.viewing.set({ images, index: Math.max(0, images.findIndex((x) => x.id === f.id)) });
  }

  /** The file being read in `ds-file-viewer`. */
  protected readonly reading = signal<DsFileMeta | null>(null);

  /** A row's name: read it here when it can be, otherwise save it. */
  protected open(f: DsFileMeta): void {
    if (this.isImage(f.mimeType)) this.view(f);
    else if (opensInViewer(f)) this.reading.set(f);
    else this.download(f);
  }

  protected download(f: DsFileMeta): void {
    this.stored.download(f.id, f.name)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({ error: () => this.toasts.danger(this.t('ds.imageViewer.downloadFailed')) });
  }

  protected iconFor(f: DsFileMeta): string {
    return fileIcon(f.mimeType, f.name);
  }

  /** Human-friendly byte size. KB / MB only — the cap is 200 MiB. */
  protected formatSize(bytes: number): string {
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB';
    return (bytes / 1024 / 1024).toFixed(1) + ' MB';
  }
}
