import {
  ChangeDetectionStrategy, Component, EventEmitter, HostListener, Input, Output, ViewEncapsulation, inject, signal
} from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { ModalComponent } from './modal.component';
import { IconComponent } from './icon.component';
import { FileSrcDirective } from './file-src.directive';
import { StoredFileService, storedFileUrl } from '../stored-file';
import { ToastService } from './toast.service';

/** A stored picture the viewer can show. */
export interface DsViewerImage {
  id: string;
  name: string;
  /** The picture's own address, when its module serves it (`storedFileUrl`). */
  url?: string;
}

/**
 * Full-size view of stored pictures — attachments, comment screenshots —
 * with previous / next across the set it was opened from and a download.
 * Rides on `ds-modal`, so it stacks above the task drawer, traps focus and
 * closes on Esc and the scrim. Arrow keys page through the set.
 *
 * Usage: <ds-image-viewer [images]="imgs" [index]="i" [open]="!!imgs"
 *                         (closed)="imgs = null" />
 */
@Component({
  selector: 'ds-image-viewer',
  standalone: true,
  imports: [ModalComponent, IconComponent, FileSrcDirective],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-modal [open]="open" size="xl" [ariaLabel]="current()?.name ?? ''" (closed)="closed.emit()">
      @if (current(); as img) {
        <div class="ds-iv">
          <header class="ds-iv__head">
            <span class="ds-iv__name" [title]="img.name">{{ img.name }}</span>
            @if (images.length > 1) {
              <span class="ds-iv__count ds-tabular">{{ at() + 1 }} / {{ images.length }}</span>
            }
            <button type="button" class="ds-iv__btn" (click)="download(img)"
                    [attr.aria-label]="t('ds.imageViewer.download')" [title]="t('ds.imageViewer.download')">
              <ds-icon name="download" [size]="20" />
            </button>
            <button type="button" class="ds-iv__btn" (click)="closed.emit()"
                    [attr.aria-label]="t('common.close')">
              <ds-icon name="close" [size]="20" />
            </button>
          </header>
          <div class="ds-iv__stage">
            @if (images.length > 1) {
              <button type="button" class="ds-iv__nav ds-iv__nav--prev" (click)="step(-1)"
                      [attr.aria-label]="t('ds.imageViewer.prev')">
                <ds-icon name="chevron_left" [size]="28" />
              </button>
            }
            <img class="ds-iv__img" [dsFileSrc]="img.url || img.id" [alt]="img.name" />
            @if (images.length > 1) {
              <button type="button" class="ds-iv__nav ds-iv__nav--next" (click)="step(1)"
                      [attr.aria-label]="t('ds.imageViewer.next')">
                <ds-icon name="chevron_right" [size]="28" />
              </button>
            }
          </div>
        </div>
      }
    </ds-modal>
  `,
  styles: [`
    .ds-iv { display: flex; flex-direction: column; min-height: 0; }
    .ds-iv__head {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.5rem 0.5rem 0.5rem 1rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .ds-iv__name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .ds-iv__count { color: var(--text-muted); font-size: 0.8125rem; }
    .ds-iv__btn, .ds-iv__nav {
      display: inline-flex; align-items: center; justify-content: center;
      width: 40px; height: 40px; flex-shrink: 0;
      border: none; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary); cursor: pointer;
    }
    .ds-iv__btn:hover, .ds-iv__nav:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .ds-iv__stage {
      position: relative; display: flex; align-items: center; justify-content: center;
      background: var(--surface-sunken);
      min-height: 12rem;
    }
    .ds-iv__img {
      display: block; max-width: 100%;
      max-height: calc(100dvh - 8rem);
      object-fit: contain;
    }
    .ds-iv__img.ds-file-loading { min-height: 12rem; min-width: 12rem; }
    .ds-iv__nav {
      position: absolute; top: 50%; transform: translateY(-50%);
      background: var(--surface-overlay); box-shadow: var(--shadow-2);
    }
    .ds-iv__nav--prev { left: 0.5rem; }
    .ds-iv__nav--next { right: 0.5rem; }
  `],
})
export class ImageViewerComponent {
  @Input() images: DsViewerImage[] = [];
  @Input() set index(v: number) { this.at.set(Math.max(0, v || 0)); }
  @Input() open = false;
  @Output() readonly closed = new EventEmitter<void>();

  private readonly translate = inject(TranslateService);
  private readonly files = inject(StoredFileService);
  private readonly toasts = inject(ToastService);

  protected readonly at = signal(0);

  protected t(key: string): string { return this.translate.instant(key); }

  protected current(): DsViewerImage | undefined {
    if (this.images.length === 0) return undefined;
    return this.images[Math.min(this.at(), this.images.length - 1)];
  }

  protected step(d: number): void {
    const n = this.images.length;
    if (n < 2) return;
    this.at.set((this.at() + d + n) % n);
  }

  protected download(img: DsViewerImage): void {
    this.files.downloadAt(storedFileUrl(img), img.name).subscribe({
      error: () => this.toasts.danger(this.t('ds.imageViewer.downloadFailed')),
    });
  }

  @HostListener('document:keydown', ['$event'])
  protected onKey(e: KeyboardEvent): void {
    if (!this.open) return;
    if (e.key === 'ArrowLeft') { this.step(-1); e.preventDefault(); }
    if (e.key === 'ArrowRight') { this.step(1); e.preventDefault(); }
  }
}
