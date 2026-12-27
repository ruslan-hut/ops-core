import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal } from '@angular/core';
import { DomSanitizer, SafeResourceUrl } from '@angular/platform-browser';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from './icon.component';
import { ButtonComponent } from './button.component';
import { FileViewTarget } from '../file-view';
import { StoredFileService, isPreviewableImage, storedFileUrl } from '../stored-file';

/** What a frame shows a file as. */
export type FileFrameKind = 'pdf' | 'image';

/** Whether `ds-file-frame` can show this file. A PDF also needs a browser
 *  that frames one (`pdfViewable`), which is the host's call. */
export function fileFrameKind(f: Pick<FileViewTarget, 'mimeType'>): FileFrameKind | null {
  const mime = (f.mimeType ?? '').toLowerCase();
  if (mime === 'application/pdf') return 'pdf';
  return isPreviewableImage(mime) ? 'image' : null;
}

/**
 * A stored PDF or picture shown in place, filling its box: the PDF in the
 * browser's own viewer inside a frame, the picture scaled to fit. The bytes
 * come through HttpClient (the token rides in the Authorization header only)
 * and are shown from an object URL, revoked when the file changes or the frame
 * goes. `ds-file-viewer` frames its PDFs with it; a page may host it directly.
 *
 * Usage: <ds-file-frame [file]="f" />
 */
@Component({
  selector: 'ds-file-frame',
  standalone: true,
  imports: [TranslateModule, IconComponent, ButtonComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'ds-ff' },
  template: `
    @switch (state()) {
      @case ('loading') {
        <p class="ds-ff__status">{{ 'ds.fileViewer.loading' | translate }}</p>
      }
      @case ('failed') {
        <div class="ds-ff__status">
          <ds-icon name="error" [size]="32" />
          <p>{{ 'ds.fileViewer.failed' | translate }}</p>
          <ds-button variant="secondary" size="sm" (click)="retry()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @case ('ready') {
        @if (kind() === 'pdf') {
          <iframe class="ds-ff__pdf" [src]="url()" [title]="file().name"></iframe>
        } @else {
          <img class="ds-ff__img" [src]="url()" [alt]="file().name" />
        }
      }
    }
  `,
  styles: [`
    :host { display: flex; flex-direction: column; min-height: 0; }
    .ds-ff__status {
      display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 0.75rem;
      flex: 1; margin: 0; padding: 3rem 1rem; text-align: center; color: var(--text-secondary);
    }
    .ds-ff__status p { margin: 0; }
    .ds-ff__pdf { display: block; flex: 1; width: 100%; min-height: 0; border: none; }
    .ds-ff__img { display: block; flex: 1; width: 100%; min-height: 0; object-fit: contain; }
  `],
})
export class FileFrameComponent {
  readonly file = input.required<FileViewTarget>();

  private readonly stored = inject(StoredFileService);
  private readonly sanitizer = inject(DomSanitizer);

  protected readonly kind = computed(() => fileFrameKind(this.file()));
  protected readonly state = signal<'loading' | 'ready' | 'failed'>('loading');
  protected readonly url = signal<SafeResourceUrl | null>(null);
  private readonly attempt = signal(0);

  constructor() {
    effect((onCleanup) => {
      const f = this.file();
      const kind = this.kind();
      this.attempt();
      this.url.set(null);
      if (!kind) {
        this.state.set('failed');
        return;
      }
      this.state.set('loading');
      let objectUrl: string | null = null;
      const sub = this.stored.blobAt(storedFileUrl(f)).subscribe({
        next: (blob) => {
          // Typed here rather than by the response: a frame must never render
          // anything but what the file was stored as.
          objectUrl = URL.createObjectURL(new Blob([blob], { type: kind === 'pdf' ? 'application/pdf' : f.mimeType }));
          this.url.set(this.sanitizer.bypassSecurityTrustResourceUrl(objectUrl));
          this.state.set('ready');
        },
        error: () => this.state.set('failed'),
      });
      onCleanup(() => {
        sub.unsubscribe();
        if (objectUrl) URL.revokeObjectURL(objectUrl);
      });
    });
  }

  protected retry(): void {
    this.attempt.update((n) => n + 1);
  }
}
