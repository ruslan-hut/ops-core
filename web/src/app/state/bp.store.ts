import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { BusinessProcess, BpStatus } from '../shared/models';

export type BpUpsert = Omit<BusinessProcess,
  'id' | 'status' | 'score' | 'createdBy' | 'createdAt' | 'updatedAt'>;

@Injectable({ providedIn: 'root' })
export class BpStore {
  private readonly api = inject(ApiService);
  private readonly _list = signal<BusinessProcess[]>([]);
  readonly list = this._list.asReadonly();

  readonly byStatus = computed(() => {
    const map: Record<BpStatus, BusinessProcess[]> = {
      draft: [], in_progress: [], done: [], archived: []
    };
    for (const b of this._list()) map[b.status].push(b);
    return map;
  });

  load(): Observable<BusinessProcess[]> {
    return this.api.get<BusinessProcess[]>('/bp')
      .pipe(tap((bs) => this._list.set(Array.isArray(bs) ? bs : [])));
  }

  create(payload: BpUpsert): Observable<BusinessProcess> {
    return this.api.post<BusinessProcess>('/bp', payload)
      .pipe(tap((b) => this._list.update((cur) =>
        cur.some((x) => x.id === b.id) ? cur : [b, ...cur])));
  }

  patch(id: string, payload: BpUpsert): Observable<BusinessProcess> {
    return this.api.patch<BusinessProcess>(`/bp/${id}`, payload)
      .pipe(tap((b) => this.replace(b)));
  }

  move(id: string, status: BpStatus): Observable<BusinessProcess> {
    return this.api.post<BusinessProcess>(`/bp/${id}/move`, { status })
      .pipe(tap((b) => this.replace(b)));
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/bp/${id}`)
      .pipe(tap(() => this._list.update((cur) => cur.filter((b) => b.id !== id))));
  }

  /** Submit a 30-day liveness review. isAlive=false reverts the BP to in_progress. */
  review(id: string, payload: { isAlive: boolean; notes: string }): Observable<BusinessProcess> {
    return this.api.post<BusinessProcess>(`/bp/${id}/review`, payload)
      .pipe(tap((b) => this.replace(b)));
  }

  private replace(b: BusinessProcess): void {
    this._list.update((cur) => cur.map((x) => (x.id === b.id ? b : x)));
  }

  applyCreated(b: BusinessProcess): void {
    this._list.update((cur) => {
      if (cur.some((x) => x.id === b.id)) return cur.map((x) => (x.id === b.id ? b : x));
      return [b, ...cur];
    });
  }
  applyUpdated(b: BusinessProcess): void {
    this._list.update((cur) => {
      if (!cur.some((x) => x.id === b.id)) return [b, ...cur];
      return cur.map((x) => (x.id === b.id ? b : x));
    });
  }
  applyDeleted(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
  }
}
