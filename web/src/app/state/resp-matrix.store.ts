import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { PositionRef } from './process-catalog.store';

/** One current occupant of a 1C position (derived, read-only). */
export interface AutoHolder {
  name: string;
  email: string;
}

/** One responsibility_rows document — a task line of the matrix, carrying
 *  exactly one process/subprocess pair. A task performed in several
 *  processes is several rows sharing the subprocess and task. Display names
 *  survive unlinking; empty ids/email with a raw value = red cell. */
export interface MatrixRow {
  id: string;
  processId?: string;
  processName: string;
  subprocessId?: string;
  subprocessName?: string;
  task: string;
  /** The main role; empty = a plain-text task with nobody responsible. */
  position: PositionRef;
  /** The task's other roles — one task done by several roles is one row. */
  extraPositions?: PositionRef[];
  /** Everyone holding one of the row's linked roles in 1C now, derived
   *  server-side at read time (never stored) — the people responsible.
   *  Empty with a linked role = a vacancy. */
  autoEmployees?: AutoHolder[];
  tools?: string[];
  regulations?: string[];
  flowchartUrl?: string;
  order: number;
  source: 'import' | 'manual';
  createdAt: string;
  updatedAt: string;
  updatedBy?: string;
}

export interface MatrixRowUpsert {
  processId?: string;
  processName?: string;
  subprocessId?: string;
  subprocessName?: string;
  task?: string;
  position?: PositionRef;
  extraPositions?: PositionRef[];
  tools?: string[];
  regulations?: string[];
  flowchartUrl?: string;
  order?: number;
}

/** One process entry of a batch create; position overrides the shared one. */
export interface BatchProcessEntry {
  processId: string;
  position?: PositionRef;
}

/** POST /responsibility/matrix/batch — one subprocess in many processes
 *  becomes one row per process, sharing the task and the rest. */
export interface MatrixBatchCreate {
  subprocessId: string;
  processes: BatchProcessEntry[];
  task: string;
  position?: PositionRef;
  extraPositions?: PositionRef[];
  tools?: string[];
  regulations?: string[];
  flowchartUrl?: string;
  order?: number;
}

/** POST /responsibility/matrix/relink — the "also fix the others" half of
 *  the editor's fan-out prompt: after one row's position was corrected via
 *  the dropdown, apply the same pick to every other row still carrying the
 *  previous value, as its main or an extra role. matchId targets rows linked
 *  to the old id; an empty matchId with matchRaw targets unlinked rows by
 *  raw sheet text. */
export interface MatrixRelinkReq {
  field: 'position';
  matchId?: string;
  matchRaw?: string;
  newId: string;
  excludeId?: string;
}

/** A tools/regulations entry split for display. Imports write linked cells
 *  as markdown-style `[Назва](https://…)` (title from the sheet cell, URL
 *  from the cell's hyperlink); bare URLs and free-text names pass through. */
export interface LinkRef {
  label: string;
  url?: string;
  /** Set when the URL matches an imported company document — the UI
   *  routes to /wiki/doc/{docId} instead of the external target. */
  docId?: string;
}

const MD_LINK = /^\[(.+)\]\((https?:\/\/\S+)\)$/;

export function parseLinkEntry(entry: string): LinkRef {
  const s = entry.trim();
  const md = MD_LINK.exec(s);
  if (md) return { label: md[1], url: md[2] };
  if (/^https?:\/\/\S+$/.test(s)) return { label: s, url: s };
  return { label: s };
}

/** Same normalization the server's matcher applies to matrix identity —
 *  lowercase + collapsed whitespace. */
export function normTask(s: string): string {
  return s.toLowerCase().trim().replace(/\s+/g, ' ');
}

/** The row's roles, the main one first; empty references skipped. Mirrors
 *  the server's Row.Positions. */
export function rowPositions(r: MatrixRow): PositionRef[] {
  return [r.position, ...(r.extraPositions ?? [])].filter((p) => !!p && !!(p.raw || p.unitId));
}

/** Mirrors the server's Row.Unlinked predicate — keep the two in sync. A
 *  row without a role is a plain-text task, not unlinked. */
export function rowUnlinked(r: MatrixRow): boolean {
  if (r.processName && !r.processId) return true;
  if (r.subprocessName && !r.subprocessId) return true;
  return rowPositions(r).some((p) => !!p.raw && !p.unitId);
}

/** «Без власника»: a role matched to 1C that nobody holds — mirrors the
 *  server's Row.Vacant. */
export function rowVacant(r: MatrixRow): boolean {
  return rowPositions(r).some((p) => !!p.unitId) && !(r.autoEmployees ?? []).length;
}

/** The catalog's placeholder subprocess (data, not UI copy) — the same task
 *  identity as no subprocess at all, as the server's matrixMergeKey has it. */
const NO_SUBPROCESS_KEY = normTask('[підпроцес не вказано]');

/** Duplicate identity mirrors the server's merge key: process + subprocess +
 *  task. The same task under different processes is the expected fan-out of
 *  a multi-process subprocess, not a duplicate. */
function dupKey(r: MatrixRow): string {
  let sub = normTask(r.subprocessName ?? '');
  if (sub === NO_SUBPROCESS_KEY) sub = '';
  return `${normTask(r.processName ?? '')}|${sub}|${normTask(r.task)}`;
}

@Injectable({ providedIn: 'root' })
export class RespMatrixStore {
  private readonly api = inject(ApiService);

  private readonly _rows = signal<MatrixRow[]>([]);
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);
  private loaded = false;

  readonly rows = this._rows.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  /** Client-side view filters — the full set is loaded once and filtered
   *  locally so toggling is instant. */
  readonly filterProcessId = signal('');
  readonly filterSubprocessId = signal('');
  readonly filterPositionUnit = signal('');
  readonly filterTask = signal('');
  readonly filterUnlinkedOnly = signal(false);
  readonly filterVacantOnly = signal(false);
  readonly filterDuplicatesOnly = signal(false);

  /** Row identities that occur more than once (process+subprocess+task).
   *  Repeats are usually import artifacts — the same sheet line landing
   *  twice — so they get their own review filter. */
  private readonly duplicateKeys = computed<Set<string>>(() => {
    const counts = new Map<string, number>();
    for (const r of this._rows()) {
      if (!normTask(r.task)) continue;
      const k = dupKey(r);
      counts.set(k, (counts.get(k) ?? 0) + 1);
    }
    return new Set([...counts].filter(([, n]) => n > 1).map(([k]) => k));
  });

  readonly filtered = computed(() => {
    let rows = this._rows();
    const pid = this.filterProcessId();
    if (pid) {
      rows = rows.filter((r) => r.processId === pid);
    }
    const sid = this.filterSubprocessId();
    if (sid) {
      rows = rows.filter((r) => r.subprocessId === sid);
    }
    const unit = this.filterPositionUnit();
    if (unit) {
      rows = rows.filter((r) => rowPositions(r).some((p) => p.unitId === unit));
    }
    const taskQ = this.filterTask().trim().toLowerCase();
    if (taskQ) {
      rows = rows.filter((r) => r.task.toLowerCase().includes(taskQ));
    }
    if (this.filterUnlinkedOnly()) rows = rows.filter(rowUnlinked);
    if (this.filterVacantOnly()) rows = rows.filter(rowVacant);
    if (this.filterDuplicatesOnly()) {
      const dups = this.duplicateKeys();
      // Stable sort groups copies of a row next to each other for comparison.
      rows = rows
        .filter((r) => dups.has(dupKey(r)))
        .sort((a, b) => dupKey(a).localeCompare(dupKey(b)));
    }
    return rows;
  });

  readonly unlinkedCount = computed(() => this._rows().filter(rowUnlinked).length);
  readonly vacantCount = computed(() => this._rows().filter(rowVacant).length);

  readonly duplicateCount = computed(() => {
    const dups = this.duplicateKeys();
    return this._rows().filter((r) => dups.has(dupKey(r))).length;
  });

  /** True for a row the duplicates filter would surface — lets the list
   *  badge repeated rows even while the filter is off. */
  isDuplicate(r: MatrixRow): boolean {
    return this.duplicateKeys().has(dupKey(r));
  }

  load(force = false): Observable<{ rows: MatrixRow[] }> {
    this._loading.set(true);
    if (force) this.loaded = false;
    return this.api.get<{ rows: MatrixRow[] }>('/responsibility/matrix').pipe(
      tap({
        next: (r) => {
          this._rows.set(r.rows ?? []);
          this._loading.set(false);
          this._error.set(null);
          this.loaded = true;
        },
        error: () => {
          this._loading.set(false);
          this._error.set('load_failed');
        },
      })
    );
  }

  ensureLoaded(): void {
    if (!this.loaded && !this._loading()) this.load().subscribe({ error: () => {} });
  }

  /** Realtime `responsibility.changed` → refetch (imports can rewrite the
   *  whole set; a granular patch stream isn't worth it). */
  reload(): void {
    this.load(true).subscribe({ error: () => {} });
  }

  create(req: MatrixRowUpsert): Observable<MatrixRow> {
    return this.api.post<MatrixRow>('/responsibility/matrix', req).pipe(
      tap((row) => this._rows.update((list) => [...list, row]))
    );
  }

  createBatch(req: MatrixBatchCreate): Observable<{ rows: MatrixRow[] }> {
    return this.api.post<{ rows: MatrixRow[] }>('/responsibility/matrix/batch', req).pipe(
      tap((r) => this._rows.update((list) => [...list, ...(r.rows ?? [])]))
    );
  }

  patch(id: string, req: MatrixRowUpsert): Observable<MatrixRow> {
    return this.api.patch<MatrixRow>(`/responsibility/matrix/${id}`, req).pipe(
      tap((row) => this._rows.update((list) => list.map((x) => (x.id === id ? row : x))))
    );
  }

  /** Fan-out relink. The server matches with its own (stricter) name
   *  normalization, so the fresh row set is refetched instead of patched
   *  locally — the client-side count shown in the prompt is an estimate. */
  relink(req: MatrixRelinkReq): Observable<{ updated: number }> {
    return this.api.post<{ updated: number }>('/responsibility/matrix/relink', req).pipe(
      tap(() => this.reload())
    );
  }

  remove(id: string): Observable<void> {
    return this.api.delete<void>(`/responsibility/matrix/${id}`).pipe(
      tap(() => this._rows.update((list) => list.filter((x) => x.id !== id)))
    );
  }
}
