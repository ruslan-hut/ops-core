import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { ownFailure } from '../core/api-error.interceptor';
import { SessionStore } from './session.store';
import {
  SickCreatePayload,
  SickRecord,
  VacationCreatePayload,
  VacationRequest,
  VacationStatus,
} from '../shared/models';

/**
 * VacationsStore is the client cache for /vacation-requests. The list
 * holds the full, role-filtered set returned by the server (employee →
 * own; manager → own + queue; admin → all), so derived signals like
 * `mine()` / `pendingForMeToDecide()` can split it without re-fetching.
 *
 * Changes round-trip through the server and update the local cache on
 * success — there's no realtime store-merge for `vacation.*` events
 * yet; callers who care can refresh by calling `load()`.
 */
@Injectable({ providedIn: 'root' })
export class VacationsStore {
  private readonly api = inject(ApiService);
  private readonly session = inject(SessionStore);

  private readonly _list = signal<VacationRequest[]>([]);
  private readonly _loading = signal(false);
  private readonly _sicks = signal<SickRecord[]>([]);

  readonly list = this._list.asReadonly();
  readonly loading = this._loading.asReadonly();
  /** Caller's own sick records, newest-first. Loaded by loadSicks(). */
  readonly sicks = this._sicks.asReadonly();

  /** Requests the current user filed themselves. */
  readonly mine = computed<VacationRequest[]>(() => {
    const me = this.session.user()?.email?.toLowerCase() ?? '';
    if (!me) return [];
    return this._list().filter((r) => r.userEmail.toLowerCase() === me);
  });

  /** Pending requests this user is the assigned approver on; an admin
   *  sees all pending, an unassigned one included. */
  readonly pendingForMeToDecide = computed<VacationRequest[]>(() => {
    const u = this.session.user();
    if (!u) return [];
    const me = u.email.toLowerCase();
    const isAdmin = u.systemRole === 'admin';
    const isManager = this.session.isChief();
    return this._list().filter((r) => {
      if (r.status !== 'pending') return false;
      // The requester themselves shouldn't see their own request as
      // "decide-on-me" — even if they're the manager (rare org chart).
      if (r.userEmail.toLowerCase() === me) return false;
      if (isAdmin) return true;
      if (!isManager) return false;
      // Mirrors vacations.canDecide: a request with no approver is the
      // admins' queue, a chief decides only what is assigned to them.
      return !!r.approverEmail && r.approverEmail.toLowerCase() === me;
    });
  });

  load(status?: VacationStatus): Observable<VacationRequest[]> {
    this._loading.set(true);
    const q = status ? `?status=${encodeURIComponent(status)}` : '';
    return this.api.get<VacationRequest[]>(`/vacation-requests${q}`, undefined, ownFailure()).pipe(
      tap({
        next: (l) => { this._list.set(Array.isArray(l) ? l : []); this._loading.set(false); },
        error: () => this._loading.set(false),
      }),
    );
  }

  create(payload: VacationCreatePayload): Observable<VacationRequest> {
    return this.api.post<VacationRequest>('/vacation-requests', payload).pipe(
      tap((r) => this._list.update((cur) => [r, ...cur])),
    );
  }

  approve(id: string, note?: string, force = false): Observable<VacationRequest> {
    return this.api.post<VacationRequest>(`/vacation-requests/${id}/approve`, {
      note: note ?? '',
      force,
    }).pipe(tap((r) => this.replace(r)));
  }

  reject(id: string, note?: string): Observable<VacationRequest> {
    return this.api.post<VacationRequest>(`/vacation-requests/${id}/reject`, { note: note ?? '' }).pipe(
      tap((r) => this.replace(r)),
    );
  }

  cancel(id: string): Observable<VacationRequest> {
    return this.api.post<VacationRequest>(`/vacation-requests/${id}/cancel`, {}).pipe(
      tap((r) => this.replace(r)),
    );
  }

  private replace(r: VacationRequest): void {
    this._list.update((cur) => {
      const i = cur.findIndex((x) => x.id === r.id);
      if (i < 0) return [r, ...cur];
      const next = cur.slice();
      next[i] = r;
      return next;
    });
  }

  // ── Sick records (Phase H2.3) ─────────────────────────────────────────

  loadSicks(): Observable<SickRecord[]> {
    return this.api.get<SickRecord[]>('/sick-records', undefined, ownFailure()).pipe(
      tap((l) => this._sicks.set(Array.isArray(l) ? l : [])),
    );
  }

  createSick(payload: SickCreatePayload): Observable<SickRecord> {
    return this.api.post<SickRecord>('/sick-records', payload).pipe(
      tap((r) => this._sicks.update((cur) => [r, ...cur])),
    );
  }

  deleteSick(id: string): Observable<void> {
    return this.api.delete<void>(`/sick-records/${id}`).pipe(
      tap(() => this._sicks.update((cur) => cur.filter((x) => x.id !== id))),
    );
  }
}
