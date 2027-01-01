import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { Subscription } from 'rxjs';
import { ownFailure } from '../core/api-error.interceptor';
import { ApiService } from '../core/api.service';
import { MeDashboard } from '../shared/models';

@Injectable()
export class MeStore {
  private readonly api = inject(ApiService);
  private readonly _data = signal<MeDashboard | null>(null);
  private readonly _loading = signal(false);
  private readonly _error = signal(false);

  readonly data = this._data.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  private request?: Subscription;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.request?.unsubscribe());
  }

  load(): void {
    this.request?.unsubscribe();
    this._loading.set(true);
    this._error.set(false);
    this.request = this.api.get<MeDashboard>('/me/dashboard', undefined, ownFailure()).subscribe({
      next: (d) => { this._data.set(d); this._loading.set(false); },
      error: () => { this._data.set(null); this._loading.set(false); this._error.set(true); },
    });
  }
}
