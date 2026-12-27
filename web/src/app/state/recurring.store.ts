import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Recurring } from '../shared/models';

export type RecurringUpsert = Omit<Recurring,
  'id' | 'createdBy' | 'createdAt' | 'lastCreated'>;

@Injectable({ providedIn: 'root' })
export class RecurringStore {
  private readonly api = inject(ApiService);
  private readonly _list = signal<Recurring[]>([]);
  readonly list = this._list.asReadonly();

  load(): Observable<Recurring[]> {
    return this.api.get<Recurring[]>('/recurring')
      .pipe(tap((rs) => this._list.set(Array.isArray(rs) ? rs : [])));
  }

  create(payload: RecurringUpsert): Observable<Recurring> {
    return this.api.post<Recurring>('/recurring', payload)
      .pipe(tap((r) => this._list.update((cur) =>
        cur.some((x) => x.id === r.id) ? cur : [r, ...cur])));
  }

  patch(id: string, payload: RecurringUpsert): Observable<Recurring> {
    return this.api.patch<Recurring>(`/recurring/${id}`, payload)
      .pipe(tap((r) => this._list.update((cur) => cur.map((x) => (x.id === id ? r : x)))));
  }

  toggleActive(id: string, current: Recurring): Observable<Recurring> {
    const payload: RecurringUpsert = {
      title: current.title,
      why: current.why ?? '',
      successCriteria: current.successCriteria ?? '',
      description: current.description ?? '',
      processName: current.processName,
      processMacro: current.processMacro,
      ownerRole: current.ownerRole,
      ownerEmail: current.ownerEmail,
      responsible: current.responsible,
      priority: current.priority,
      schedule: current.schedule,
      weekday: current.weekday,
      time: current.time,
      steps: current.steps,
      active: !current.active
    };
    return this.patch(id, payload);
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/recurring/${id}`)
      .pipe(tap(() => this._list.update((cur) => cur.filter((r) => r.id !== id))));
  }

  applyCreated(r: Recurring): void {
    this._list.update((cur) => {
      if (cur.some((x) => x.id === r.id)) return cur.map((x) => (x.id === r.id ? r : x));
      return [r, ...cur];
    });
  }
  applyUpdated(r: Recurring): void {
    this._list.update((cur) => {
      if (!cur.some((x) => x.id === r.id)) return [r, ...cur];
      return cur.map((x) => (x.id === r.id ? r : x));
    });
  }
  applyDeleted(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
  }
}
