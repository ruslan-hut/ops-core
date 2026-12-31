import { Injectable, inject, signal } from '@angular/core';
import { Observable, Subject, defer, of, switchMap, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Person, Playbook, PlaybookRun, PlaybookStep, RunDetail } from '../shared/models';

/** What a step's per-launch assignment is keyed by: its 1C position, else
 *  the legacy role code older steps still carry. Mirrors the server's
 *  PlaybookStep.roleKey — the two must agree or a pick silently misses. */
export function stepRoleKey(s: Pick<PlaybookStep, 'ownerRole' | 'ownerUnitId'>): string {
  return s.ownerUnitId || s.ownerRole || '';
}

export interface PlaybookCreate {
  name: string;
  description?: string;
  steps?: (Omit<PlaybookStep, 'id' | 'order'> & { id?: string })[];
}

/** Patch payload for /playbooks/:id. Each field is optional — undefined =
 *  no change, value = replace. The server validates the steps DAG when
 *  steps is supplied. */
export interface PlaybookPatch {
  name?: string;
  description?: string;
  steps?: Omit<PlaybookStep, 'order'>[];
}

export interface InstantiatePayload {
  name: string;
  startDate: string;
  /** Optional fallback responsible for any step that has no role-specific
   *  assignment (and for steps that have no ownerRole at all). */
  defaultResponsible?: Person;
  /** Per-role assignments, keyed by stepRoleKey (position id, or a legacy
   *  role code such as CMO). */
  assignments?: Record<string, Person>;
}

@Injectable({ providedIn: 'root' })
export class PlaybooksStore {
  private readonly api = inject(ApiService);

  private readonly _list      = signal<Playbook[]>([]);
  private readonly _runs       = signal<PlaybookRun[]>([]);
  private readonly _runDetail  = signal<RunDetail | null>(null);

  readonly list      = this._list.asReadonly();
  readonly runs       = this._runs.asReadonly();
  readonly runDetail  = this._runDetail.asReadonly();
  /** null invalidates any open run after a reconnect or bulk task change. */
  readonly runChanged = new Subject<string | null>();

  clearRunDetail(): void {
    this._runDetail.set(null);
  }

  load(includeArchived = false): Observable<Playbook[]> {
    const params = includeArchived ? '?archived=true' : '';
    return this.api.get<Playbook[]>(`/playbooks${params}`)
      .pipe(tap((ps) => this._list.set(Array.isArray(ps) ? ps : [])));
  }

  loadTemplate(id: string): Observable<Playbook> {
    return this.api.get<Playbook>(`/playbooks/${encodeURIComponent(id)}`);
  }

  create(payload: PlaybookCreate): Observable<Playbook> {
    return this.api.post<Playbook>('/playbooks', payload)
      .pipe(tap((p) => this._list.update((cur) =>
        cur.some((x) => x.id === p.id) ? cur : [p, ...cur])));
  }

  patch(id: string, payload: PlaybookPatch): Observable<Playbook> {
    return this.api.patch<Playbook>(`/playbooks/${id}`, payload)
      .pipe(tap((p) => this._list.update((cur) => cur.map((x) => x.id === id ? p : x))));
  }

  archive(id: string): Observable<void> {
    return this.api.post<void>(`/playbooks/${id}/archive`, {})
      .pipe(tap(() => this._list.update((cur) => cur.filter((p) => p.id !== id))));
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/playbooks/${id}`)
      .pipe(tap(() => this._list.update((cur) => cur.filter((p) => p.id !== id))));
  }

  instantiate(id: string, payload: InstantiatePayload): Observable<PlaybookRun> {
    return this.api.post<PlaybookRun>(`/playbooks/${id}/instantiate`, payload)
      .pipe(tap((run) => this._runs.update((cur) =>
        cur.some((x) => x.id === run.id) ? cur : [run, ...cur])));
  }

  private runsRequest = 0;

  loadRuns(playbookId = ''): Observable<PlaybookRun[]> {
    const params = playbookId ? `?playbookId=${encodeURIComponent(playbookId)}` : '';
    return defer(() => {
      const request = ++this.runsRequest;
      const snapshot = this._runs();
      return this.api.get<PlaybookRun[]>(`/runs${params}`).pipe(switchMap(rows => {
        if (request !== this.runsRequest) return of(this._runs());
        // A write or realtime event overtook the read. Fetch a fresh full
        // list so that an initial load still includes older runs.
        if (snapshot !== this._runs()) return this.loadRuns(playbookId);
        this._runs.set(Array.isArray(rows) ? rows : []);
        return of(this._runs());
      }));
    });
  }

  reschedule(id: string, startDate: string): Observable<PlaybookRun> {
    return this.api.patch<PlaybookRun>(`/runs/${id}/reschedule`, { startDate })
      .pipe(tap((run) => this._runs.update((cur) => cur.map((r) => r.id === id ? run : r))));
  }

  loadRunDetail(id: string): Observable<RunDetail> {
    return this.api.get<RunDetail>(`/runs/${id}`)
      .pipe(tap((d) => this._runDetail.set(d)));
  }

  cancelRun(id: string): Observable<void> {
    return this.api.post<void>(`/runs/${id}/cancel`, {})
      .pipe(tap(() => this._runs.update((cur) =>
        cur.map((r) => r.id === id ? { ...r, status: 'cancelled' as const } : r)
      )));
  }

  /** Admin-only hard delete: the run and every task it spawned. */
  deleteRun(id: string): Observable<void> {
    return this.api.delete<void>(`/runs/${id}`)
      .pipe(tap(() => this.applyRunDeleted(id)));
  }

  // ── Realtime ──────────────────────────────────────────────────────────────

  applyCreated(p: Playbook): void {
    this._list.update((cur) => {
      if (cur.some((x) => x.id === p.id)) return cur;
      return [p, ...cur];
    });
  }

  applyUpdated(p: Playbook): void {
    this._list.update((cur) => cur.map((x) => x.id === p.id ? p : x));
  }

  applyArchived(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
  }

  applyDeleted(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
  }

  applyRunCreated(run: PlaybookRun): void {
    this._runs.update((cur) => {
      if (cur.some((x) => x.id === run.id)) return cur;
      return [run, ...cur];
    });
  }

  applyRunUpdated(run: PlaybookRun): void {
    this.runChanged.next(run.id);
    this._runs.update((cur) => cur.map((x) => x.id === run.id ? run : x));
  }

  applyRunCancelled(id: string): void {
    this.runChanged.next(id);
    this._runs.update((cur) =>
      cur.map((x) => x.id === id ? { ...x, status: 'cancelled' as const } : x)
    );
  }

  applyRunDeleted(id: string): void {
    this.runChanged.next(id);
    this._runs.update((cur) => cur.filter((x) => x.id !== id));
    if (this._runDetail()?.run.id === id) this._runDetail.set(null);
  }
}
