import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, input, linkedSignal, output, signal, untracked } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { FileFrameComponent, fileFrameKind } from '../../../ui/primitives/file-frame.component';
import { FileViewerComponent } from '../../../ui/primitives/file-viewer.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { DsViewerImage, ImageViewerComponent } from '../../../ui/primitives/image-viewer.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FileViewTarget, fileIcon, pdfViewable } from '../../../ui/file-view';
import { StoredFileService } from '../../../ui/stored-file';
import { PaymentRequestFile, PaymentRequestFileKind } from '../../shared/models';
import { FilePick, pickedIndex } from '../../shared/payment-request-archive';
import { PaymentRequestsStore } from '../../state/payment-requests.store';

type DocState = 'loading' | 'ready' | 'onecDown' | 'onecOff' | 'tooLarge' | 'failed';

const KIND_ICON: Record<PaymentRequestFileKind, string> = {
  invoice: 'receipt_long',
  payment: 'payments',
  other: 'description',
};

/** Longest file name a switcher segment carries; the whole name is its label for readers. */
const SEG_NAME_MAX = 22;

/**
 * The invoice of a payment request as 1C keeps it: the first file shown in
 * place (a PDF in the browser's viewer, a picture scaled to fit), a switcher
 * when there are several, full screen and download. Fills the box it is given —
 * the column beside the request from 1024px, the modal below that.
 */
@Component({
  selector: 'op-payment-request-doc',
  imports: [TranslateModule, ButtonComponent, FileFrameComponent, FileViewerComponent, IconComponent, ImageViewerComponent, SegComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'prdd', '[class.prdd--empty]': 'empty()' },
  template: `
    @if (context()) { <strong class="prdd__context ds-tabular">{{ context() }}</strong> }
    <header class="prdd__head">
      <span class="prdd__title">{{ 'paymentRequests.doc.title' | translate }}</span>
      @if (current(); as f) {
        @if (canExpand()) {
          <ds-button variant="ghost" size="icon" (click)="expand()"
                     [ariaLabel]="'paymentRequests.doc.fullscreen' | translate" [title]="'paymentRequests.doc.fullscreen' | translate">
            <ds-icon name="open_in_full" [size]="18" />
          </ds-button>
        }
        <ds-button variant="ghost" size="icon" (click)="download(f)"
                   [ariaLabel]="'paymentRequests.doc.download' | translate" [title]="'paymentRequests.doc.download' | translate">
          <ds-icon name="download" [size]="18" />
        </ds-button>
      }
      @if (closable()) {
        <ds-button variant="ghost" size="icon" (click)="closed.emit()" [ariaLabel]="'common.close' | translate">
          <ds-icon name="close" [size]="18" />
        </ds-button>
      }
    </header>

    @if (files().length > 1 || (at() === -1 && files().length > 0)) {
      <ds-seg class="prdd__seg" [inline]="true" [options]="options()" [value]="at()" (change)="switchFile($any($event))"
              [ariaLabel]="'paymentRequests.doc.files' | translate" />
    }

    <div class="prdd__body">
      @switch (state()) {
        @case ('loading') {
          <p class="prdd__state">{{ 'common.loading' | translate }}</p>
        }
        @case ('onecDown') {
          <div class="prdd__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'paymentRequests.doc.onecDown' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        }
        @case ('onecOff') {
          <div class="prdd__state">
            <ds-icon name="link_off" [size]="32" />
            <span>{{ 'paymentRequests.doc.onecOff' | translate }}</span>
          </div>
        }
        @case ('tooLarge') {
          <div class="prdd__state">
            <ds-icon name="error" [size]="32" />
            <span>{{ 'paymentRequests.doc.tooLarge' | translate }}</span>
          </div>
        }
        @case ('failed') {
          <div class="prdd__state">
            <ds-icon name="error" [size]="32" />
            <span>{{ 'paymentRequests.doc.failed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        }
        @case ('ready') {
          @if (current(); as f) {
            @if (inPlace(f)) {
              <ds-file-frame class="prdd__frame" [file]="currentTarget()!" />
            } @else {
              <div class="prdd__state">
                <ds-icon [name]="icon(f)" [size]="32" />
                <span class="prdd__name">{{ f.name }}</span>
                <span class="prdd__hint">{{ 'paymentRequests.doc.notShown' | translate }}</span>
                <ds-button variant="secondary" size="sm" (click)="download(f)">{{ 'paymentRequests.doc.download' | translate }}</ds-button>
              </div>
            }
            @if (f.kind || f.source === 'basis' || f.origin === 'auto') {
              <p class="prdd__source">
                @if (f.kind) {
                  <span class="prdd__kind">{{ 'paymentRequests.doc.kind.' + f.kind | translate }}</span>
                }
                @if (f.origin === 'auto') {
                  <span>{{ 'paymentRequests.archive.autoHint' | translate }}</span>
                }
                @if (f.source === 'basis') {
                  <span>{{ 'paymentRequests.doc.basis' | translate }}</span>
                }
              </p>
            }
          } @else if (at() === -1) {
            <div class="prdd__state" role="alert">
              <strong class="prdd__name">{{ selected()?.name }}</strong>
              {{ 'paymentRequests.card.fileMissing' | translate }}
              <ds-button size="sm" variant="secondary" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          } @else {
            <div class="prdd__state">
              <ds-icon name="draft" [size]="32" />
              <span>{{ 'paymentRequests.doc.empty' | translate }}</span>
            </div>
          }
        }
      }
    </div>

    @if (viewing(); as v) {
      <ds-file-viewer [file]="v" (closed)="viewing.set(null)" />
    }
    @if (imagesOpen()) {
      <ds-image-viewer [images]="images()" [index]="imageAt()" [open]="true" (closed)="imagesOpen.set(false)" />
    }
  `,
  styles: [`
    :host { display: flex; flex-direction: column; gap: 0.5rem; min-height: 0; height: 100%; }
    .prdd__context { font-size: .875rem; overflow-wrap: anywhere; text-wrap: balance; }
    :host(.prdd--empty:not(.prd__docmodal)) { flex-direction: row; flex-wrap: wrap; align-items: center; }
    :host(.prdd--empty) .prdd__body { background: transparent; }
    :host(.prdd--empty) .prdd__state { flex-direction: row; padding: 0; justify-content: flex-start; font-size: .875rem; }
    :host(.prdd--empty) .prdd__state ds-icon { display: none; }
    .prdd__head { display: flex; align-items: center; gap: 0.25rem; min-height: 2rem; }
    .prdd__title { flex: 1; min-width: 0; font-weight: 600; }
    .prdd__seg { align-self: flex-start; max-width: 100%; overflow-x: auto; }
    .prdd__body {
      flex: 1; min-height: 0; display: flex; flex-direction: column;
      border-radius: var(--radius-md); background: var(--surface-sunken); overflow: hidden;
    }
    .prdd__frame { flex: 1; }
    .prdd__state {
      overflow-y: auto;
      flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 0.75rem;
      margin: 0; padding: 2rem 1rem; text-align: center; color: var(--text-secondary);
    }
    .prdd__name { font-weight: 600; color: var(--text-primary); overflow-wrap: anywhere; }
    .prdd__hint { font-size: 0.8125rem; color: var(--text-muted); max-width: 24rem; }
    .prdd__source {
      display: flex; flex-wrap: wrap; gap: 0.25rem 0.75rem;
      margin: 0; padding: 0.375rem 0.75rem; font-size: 0.75rem; color: var(--text-secondary);
    }
    .prdd__kind { font-weight: 600; color: var(--text-primary); }
  `],
})
export class PaymentRequestDocComponent {
  private readonly store = inject(PaymentRequestsStore);
  private readonly stored = inject(StoredFileService);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  /** Numbers the reads: only the latest one's answer lands. */
  private read = 0;

  readonly ref = input.required<string>();
  /** In a modal: the header carries a close button. */
  readonly closable = input(false);
  readonly context = input('');
  readonly switched = output<void>();
  protected readonly empty = computed(() => this.state() === 'ready' && !this.files().length && !this.selected());
  /** The file to show, once the list has it. A new object asks again, even for the same file. */
  readonly selected = input<FilePick | null>(null);
  readonly closed = output<void>();

  protected readonly state = signal<DocState>('loading');
  protected readonly files = signal<PaymentRequestFile[]>([]);
  /** The file shown: the first of a new list, the selected one, or the one switched to since. */
  protected readonly at = linkedSignal<{ files: PaymentRequestFile[]; pick: FilePick | null }, number>({
    source: () => ({ files: this.files(), pick: this.selected() }),
    computation: ({ files, pick }, prev) => {
      if (pick) return pickedIndex(files, pick);
      return prev?.source.files === files ? prev.value : 0;
    },
  });
  protected readonly current = computed(() => this.files()[this.at()] ?? null);
  /** Built once per file: a new object per render would make the frame read it again. */
  protected readonly currentTarget = computed(() => {
    const f = this.current();
    return f ? this.target(f) : null;
  });

  protected readonly options = computed<DsSegOption<number>[]>(() =>
    this.files().map((f, i) => ({
      value: i,
      label: shortName(f.name),
      icon: (f.kind && KIND_ICON[f.kind]) || fileIcon(f.mimeType, f.name),
      ariaLabel: f.kind ? `${this.translate.instant(`paymentRequests.doc.kind.${f.kind}`)}: ${f.name}` : f.name,
    })));

  protected readonly viewing = signal<FileViewTarget | null>(null);
  protected readonly imagesOpen = signal(false);
  protected readonly images = computed<DsViewerImage[]>(() =>
    this.files().filter((f) => fileFrameKind(f) === 'image').map((f) => this.target(f)));
  protected readonly imageAt = computed(() => {
    const f = this.current();
    return f ? Math.max(0, this.images().findIndex((img) => img.id === this.target(f).id)) : 0;
  });

  protected readonly canExpand = computed(() => {
    const f = this.current();
    const kind = f ? fileFrameKind(f) : null;
    return kind === 'image' || (kind === 'pdf' && pdfViewable());
  });

  constructor() {
    effect(() => {
      this.ref();
      untracked(() => this.load());
    });
  }

  protected switchFile(index: number): void {
    this.at.set(index);
    this.switched.emit();
  }

  protected load(): void {
    const read = ++this.read;
    this.state.set('loading');
    this.files.set([]);
    this.store.files(this.ref()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (files) => {
        if (read !== this.read) return;
        this.files.set(files);
        this.state.set('ready');
      },
      error: (err: HttpErrorResponse) => {
        if (read !== this.read) return;
        this.files.set([]);
        const code = err.error?.code;
        this.state.set(code === 'onec_unavailable' ? 'onecDown'
          : code === 'onec_disabled' ? 'onecOff'
          : code === 'onec_too_large' ? 'tooLarge'
          : 'failed');
      },
    });
  }

  /** A PDF only where the browser frames one; on a phone it is downloaded. */
  protected inPlace(f: PaymentRequestFile): boolean {
    const kind = fileFrameKind(f);
    return f.viewable && (kind === 'image' || (kind === 'pdf' && pdfViewable()));
  }

  protected target(f: PaymentRequestFile): FileViewTarget {
    return {
      id: `${this.ref()}#${f.n}`,
      name: f.name,
      mimeType: f.mimeType,
      sizeBytes: f.sizeBytes,
      url: this.store.fileUrl(this.ref(), f.n),
    };
  }

  protected icon(f: PaymentRequestFile): string {
    return fileIcon(f.mimeType, f.name);
  }

  protected expand(): void {
    const f = this.current();
    if (!f) return;
    if (fileFrameKind(f) === 'image') {
      this.imagesOpen.set(true);
    } else {
      this.viewing.set(this.target(f));
    }
  }

  protected download(f: PaymentRequestFile): void {
    this.stored.downloadAt(`${this.store.fileUrl(this.ref(), f.n)}?download=1`, f.name)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({ error: () => this.toasts.danger(this.translate.instant('ds.imageViewer.downloadFailed')) });
  }
}

function shortName(name: string): string {
  return name.length <= SEG_NAME_MAX ? name : `${name.slice(0, SEG_NAME_MAX - 1)}…`;
}
