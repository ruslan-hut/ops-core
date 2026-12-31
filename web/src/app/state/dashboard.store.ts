import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Dashboard } from '../shared/models';
import type { WorkScope } from '../features/work/work-scope';

@Injectable({ providedIn: 'root' })
export class DashboardStore {
  private readonly api = inject(ApiService);
  private readonly _data = signal<Dashboard | null>(null);
  private readonly _loading = signal(false);
  private readonly _error = signal(false);

  readonly data = this._data.asReadonly();
  readonly loading = this._loading.asReadonly();
  /** True when the last load failed — lets the screen tell "failed" apart
   *  from "still loading" instead of rendering nothing. */
  readonly error = this._error.asReadonly();

  /** The last lens asked for, so a reload stays on it. */
  private request = 0;
  private scope: WorkScope = 'mine';

  load(scope: WorkScope = this.scope): Observable<Dashboard> {
    const request = ++this.request;
    this.scope = scope;
    this._data.set(null);
    this._loading.set(true);
    this._error.set(false);
    return this.api.get<Dashboard>(`/dashboard?scope=${scope}`).pipe(
      tap({
        next: (d) => {
          if (request !== this.request) return;
          this._data.set(d);
          this._loading.set(false);
        },
        error: () => {
          if (request !== this.request) return;
          this._loading.set(false);
          this._error.set(true);
        }
      })
    );
  }

  /** Phase L4 — dismiss a BP-candidate hint. Admin/manager only. The dashboard
   *  reloads after the request lands so the candidate row disappears without
   *  bespoke local-state surgery; the row count is small enough that a full
   *  reload is cheaper than maintaining a derived signal. */
  dismissCandidate(id: string): Observable<void> {
    return this.api.post<void>(`/bp-candidates/${id}/dismiss`, {})
      .pipe(tap(() => this.load().subscribe({ error: () => {} })));
  }
}
