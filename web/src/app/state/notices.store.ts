import { Injectable, inject, signal } from '@angular/core';
import { Observable, map, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** A recipient as `GET /admin/notices` lists them. An account that can no
 *  longer sign in stays listed with `active: false` until it is removed. */
export interface NoticeRecipient {
  id: string;
  name: string;
  email: string;
  active: boolean;
  telegram: boolean;
}

/** One notice type 1C may raise, with who receives it. */
export interface NoticeType {
  type: string;
  recipients: NoticeRecipient[];
}

/** The trace of one dedup key: the last delivered event, how often it came back. */
export interface NoticeEvent {
  dedupKey: string;
  type: string;
  subject: string;
  text?: string;
  objectKey?: string;
  url?: string;
  recipients?: string[];
  firstAt: string;
  lastAt: string;
  seenAt: string;
  delivered: number;
  repeats?: number;
  repeatAt?: string;
}

/** Notices 1C raises for the team (`api/internal/notices`): who receives each
 *  type and what came in lately. Admin only. */
@Injectable({ providedIn: 'root' })
export class NoticesStore {
  private readonly api = inject(ApiService);

  private readonly _types = signal<NoticeType[]>([]);
  private readonly _events = signal<NoticeEvent[]>([]);
  private readonly _windowHours = signal(24);

  readonly types = this._types.asReadonly();
  readonly events = this._events.asReadonly();
  readonly windowHours = this._windowHours.asReadonly();

  load(): Observable<NoticeType[]> {
    return this.api.get<{ types: NoticeType[]; dedupWindowHours: number }>('/admin/notices').pipe(
      tap((r) => {
        this._types.set(r.types);
        this._windowHours.set(r.dedupWindowHours);
      }),
      map((r) => r.types),
    );
  }

  loadEvents(): Observable<NoticeEvent[]> {
    return this.api.get<{ events: NoticeEvent[] }>('/admin/notices/events', { limit: '50' }).pipe(
      map((r) => r.events),
      tap((rows) => this._events.set(rows)),
    );
  }

  /** Replaces the type's recipients; the answer is the list as stored. */
  setRecipients(type: string, emails: string[]): Observable<NoticeType> {
    return this.api.put<NoticeType>(`/admin/notices/${type}/recipients`, { emails }).pipe(
      tap((saved) => this._types.update((all) => all.map((t) => (t.type === saved.type ? saved : t)))),
    );
  }
}
