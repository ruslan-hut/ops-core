import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { MeDashboard } from '../shared/models';

@Injectable({ providedIn: 'root' })
export class MeStore {
  private readonly api = inject(ApiService);
  private readonly _data = signal<MeDashboard | null>(null);
  private readonly _loading = signal(false);
  private readonly _error = signal(false);

  readonly data = this._data.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  load(): Observable<MeDashboard> {
    this._loading.set(true);
    this._error.set(false);
    return this.api.get<MeDashboard>('/me/dashboard').pipe(
      tap({
        next: (d) => { this._data.set(d); this._loading.set(false); },
        error: () => { this._loading.set(false); this._error.set(true); }
      })
    );
  }
}
