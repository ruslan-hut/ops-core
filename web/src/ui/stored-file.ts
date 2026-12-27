import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';

/** Image types every browser renders. HEIC is accepted on upload (iPhone's
 *  default) but only Safari shows it — elsewhere it stays a file to download. */
const PREVIEWABLE_IMAGES = new Set(['image/jpeg', 'image/png', 'image/gif', 'image/webp']);

/** Whether a stored file is shown as a picture (thumbnail, viewer). */
export function isPreviewableImage(mime: string | null | undefined): boolean {
  return PREVIEWABLE_IMAGES.has((mime ?? '').toLowerCase());
}

/**
 * A pasted picture arrives as "image.png" (or with no name at all); give it
 * a name that says what it is and when: screenshot-2026-10-30-19-03-25.png,
 * local wall-clock time. A file with a real name keeps it.
 */
export function namePastedFile(f: File, index = 0, count = 1): File {
  if (f.name && f.name !== 'image.png') return f;
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  const stamp = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}-${pad(d.getHours())}-${pad(d.getMinutes())}-${pad(d.getSeconds())}`;
  const ext = (f.type.split('/')[1] || 'png').replace('jpeg', 'jpg');
  return new File([f], `screenshot-${stamp}${count > 1 ? '-' + (index + 1) : ''}.${ext}`, { type: f.type });
}

/** Where a stored file's bytes are read: its own address when it has one,
 *  otherwise GET /files/{id}. */
export function storedFileUrl(f: { id: string; url?: string }): string {
  return f.url || `/api/v1/files/${encodeURIComponent(f.id)}`;
}

/**
 * Reads stored files (GET /api/v1/files/{id}). That endpoint takes the token
 * in the Authorization header only, which a bare `<a href>` or `<img src>`
 * cannot send — so a download goes through HttpClient (the auth interceptor
 * adds the token) and is handed to the browser as a blob. Pictures use
 * `[dsFileSrc]` (file-src.directive.ts) for the same reason.
 */
@Injectable({ providedIn: 'root' })
export class StoredFileService {
  private readonly http = inject(HttpClient);

  blob(id: string): Observable<Blob> {
    return this.blobAt(storedFileUrl({ id }));
  }

  /** The bytes at a file's address (`storedFileUrl`). */
  blobAt(url: string): Observable<Blob> {
    return this.http.get(url, { responseType: 'blob' });
  }

  /** Saves the file under its name. Errors surface to the caller. */
  download(id: string, name: string): Observable<void> {
    return this.save(this.blob(id), name);
  }

  /** Saves the file at a file's address under its name. */
  downloadAt(url: string, name: string): Observable<void> {
    return this.save(this.blobAt(url), name);
  }

  /** Saves every file on one parent as a single zip (GET /files/archive). */
  downloadAll(scope: string, scopeRef: string, name: string): Observable<void> {
    const params = { scope, scopeRef };
    return this.save(this.http.get('/api/v1/files/archive', { params, responseType: 'blob' }), name);
  }

  /** Saves a blob the client itself built (the task's Markdown export) down
   *  the same path as a stored file. */
  saveBlob(blob: Blob, name: string): void {
    this.handOff(blob, name);
  }

  private save(source: Observable<Blob>, name: string): Observable<void> {
    return new Observable<void>((sub) => {
      const s = source.subscribe({
        next: (blob) => {
          this.handOff(blob, name);
          sub.next();
          sub.complete();
        },
        error: (e) => sub.error(e),
      });
      return () => s.unsubscribe();
    });
  }

  private handOff(blob: Blob, name: string): void {
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    document.body.append(a);
    a.click();
    a.remove();
    // Revoke after the click has been handed to the browser.
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}
