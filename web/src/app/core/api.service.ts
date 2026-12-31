import { HttpClient, HttpContext, HttpParams } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';
import { environment } from '../../environments/environment';

@Injectable({ providedIn: 'root' })
export class ApiService {
  private readonly http = inject(HttpClient);
  private readonly base = environment.apiBase;

  get<T>(path: string, params?: Record<string, string | undefined>, context?: HttpContext): Observable<T> {
    let p = new HttpParams();
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        if (v !== undefined && v !== '') p = p.set(k, v);
      }
    }
    return this.http.get<T>(this.base + path, { params: p, context });
  }

  /** GET of a list with the size of the whole set it is a page of, from
   *  `X-Total-Count`. `total` is null when the server sent no such header. */
  getWithTotal<T>(path: string, params?: Record<string, string | undefined>): Observable<{ items: T; total: number | null }> {
    let p = new HttpParams();
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        if (v !== undefined && v !== '') p = p.set(k, v);
      }
    }
    return this.http.get<T>(this.base + path, { params: p, observe: 'response' }).pipe(
      map((res) => {
        const raw = res.headers.get('X-Total-Count');
        const n = raw === null ? NaN : Number(raw);
        return { items: res.body as T, total: Number.isFinite(n) ? n : null };
      }),
    );
  }

  post<T>(path: string, body: unknown, context?: HttpContext): Observable<T> {
    return this.http.post<T>(this.base + path, body, { context });
  }

  patch<T>(path: string, body: unknown, context?: HttpContext): Observable<T> {
    return this.http.patch<T>(this.base + path, body, { context });
  }

  /** PUT — whole-resource replace, for the endpoints where a partial update
   *  can't express "this field was deliberately left empty". */
  put<T>(path: string, body: unknown, context?: HttpContext): Observable<T> {
    return this.http.put<T>(this.base + path, body, { context });
  }

  delete<T>(path: string, context?: HttpContext): Observable<T> {
    return this.http.delete<T>(this.base + path, { context });
  }

  /** POST returning a binary blob — used for file downloads (e.g. PDF). */
  postBlob(path: string, body: unknown): Observable<Blob> {
    return this.http.post(this.base + path, body, { responseType: 'blob' });
  }

  /** GET returning a binary blob — file downloads behind the JWT (an <a href>
   *  cannot carry the Authorization header). */
  getBlob(path: string, context?: HttpContext): Observable<Blob> {
    return this.http.get(this.base + path, { responseType: 'blob', context });
  }

  /** GET of a file the server names (Content-Disposition), for downloads
   *  whose name carries what the server chose — a period, a list. */
  getFile(path: string, params?: Record<string, string | undefined>): Observable<{ blob: Blob; name: string | null }> {
    let p = new HttpParams();
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        if (v !== undefined && v !== '') p = p.set(k, v);
      }
    }
    return this.http.get(this.base + path, { params: p, responseType: 'blob', observe: 'response' }).pipe(
      map((res) => {
        const cd = res.headers.get('Content-Disposition') ?? '';
        const m = /filename="?([^";]+)"?/i.exec(cd);
        return { blob: res.body as Blob, name: m ? m[1] : null };
      }),
    );
  }

  /** POST multipart/form-data — the browser sets the boundary Content-Type
   *  itself, so no headers are passed here. Use for file-import previews. */
  postForm<T>(path: string, form: FormData): Observable<T> {
    return this.http.post<T>(this.base + path, form);
  }
}
