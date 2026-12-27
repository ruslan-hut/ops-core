import { Directive, ElementRef, OnDestroy, effect, inject, input } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Subscription } from 'rxjs';

/**
 * Loads a stored file blob into an <img> or <video> through HttpClient so
 * the auth interceptor can attach the Bearer token — GET /files/{id} is
 * Authorization-header-only, which a bare `src` attribute cannot satisfy.
 * The blob becomes an object URL, revoked on destroy/change (a local blob
 * also gives <video> free seeking — no Range requests involved).
 *
 * While loading the element carries `ds-file-loading`, after a failed load
 * `ds-file-failed` — hosts size placeholders off those.
 *
 * A value starting with "/" is the file's own address (`storedFileUrl`)
 * rather than an id.
 *
 * Usage: <img [dsFileSrc]="section.fileId" [alt]="section.alt ?? ''" />
 *        <video [dsFileSrc]="section.fileId" controls></video>
 */
@Directive({
  selector: 'img[dsFileSrc], video[dsFileSrc]',
  standalone: true
})
export class FileSrcDirective implements OnDestroy {
  readonly dsFileSrc = input.required<string>();

  private readonly http = inject(HttpClient);
  private readonly el = inject<ElementRef<HTMLImageElement | HTMLVideoElement>>(ElementRef);
  private objectUrl: string | null = null;
  private sub: Subscription | null = null;

  constructor() {
    effect(() => {
      const fileId = this.dsFileSrc();
      this.cleanup();
      this.el.nativeElement.classList.remove('ds-file-failed');
      if (!fileId) return;
      this.el.nativeElement.classList.add('ds-file-loading');
      this.sub = this.http
        .get(fileId.startsWith('/') ? fileId : `/api/v1/files/${fileId}`, { responseType: 'blob' })
        .subscribe({
          next: (blob) => {
            this.objectUrl = URL.createObjectURL(blob);
            this.el.nativeElement.src = this.objectUrl;
            this.el.nativeElement.classList.remove('ds-file-loading');
          },
          error: () => {
            this.el.nativeElement.classList.remove('ds-file-loading');
            this.el.nativeElement.classList.add('ds-file-failed');
          }
        });
    });
  }

  ngOnDestroy(): void {
    this.cleanup();
  }

  private cleanup(): void {
    this.sub?.unsubscribe();
    this.sub = null;
    if (this.objectUrl) {
      URL.revokeObjectURL(this.objectUrl);
      this.objectUrl = null;
    }
  }
}
