import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, finalize, map, of, switchMap, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

export type LogLevel = 'debug' | 'info' | 'warn' | 'error';

/** One captured record. Attrs are flattened to dotted keys server-side
 *  (`group.key`), so the screen can render them as pills directly. */
export interface LogEntry {
  seq: number;
  time: string;
  level: LogLevel;
  msg: string;
  attrs?: Record<string, unknown>;
}

export interface LogMinute {
  t: number;
  debug: number;
  info: number;
  warn: number;
  error: number;
}

export interface LogStats {
  byLevel: Record<LogLevel, number>;
  perMinute: LogMinute[];
}

export interface LogFileInfo {
  enabled: boolean;
  path?: string;
}

export interface LogsResponse {
  entries: LogEntry[];
  ringId?: string;
  lastSeq: number;
  capacity: number;
  stats: LogStats;
  file: LogFileInfo;
}

/** Minimum level; `all` sends no level param. */
export type LogLevelFilter = 'all' | LogLevel;

export interface LogFilters {
  level: LogLevelFilter;
  q: string;
  hideHttp: boolean;
}

/** Client-side cap: live mode prepends forever, the tab shouldn't. */
const MAX_CLIENT_ENTRIES = 2000;
const PAGE = 200;

/**
 * Admin view of the API's in-memory log ring. The server keeps the last N
 * records; this store holds a window of them, grows it from the top while
 * live (cursor `after=lastSeq`) and from the bottom on "load older"
 * (`before=<oldest seq>`).
 */
@Injectable()
export class LogsStore {
  private readonly api = inject(ApiService);

  private ringId?: string;
  private initialized = false;
  readonly windowVersion = signal(0);
  readonly gap = signal(false);
  private readonly _entries = signal<LogEntry[]>([]);
  private readonly _lastSeq = signal(0);
  private readonly _capacity = signal(0);
  private readonly _stats = signal<LogStats | null>(null);
  private readonly _file = signal<LogFileInfo | null>(null);
  private readonly _loading = signal(false);
  private readonly _error = signal(false);
  private readonly _hasOlder = signal(false);
  private readonly _filters = signal<LogFilters>({ level: 'all', q: '', hideHttp: false });

  readonly entries = this._entries.asReadonly();
  readonly lastSeq = this._lastSeq.asReadonly();
  readonly capacity = this._capacity.asReadonly();
  readonly stats = this._stats.asReadonly();
  readonly file = this._file.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();
  readonly hasOlder = this._hasOlder.asReadonly();
  readonly filters = this._filters.asReadonly();

  readonly bufferedTotal = computed(() => {
    const s = this._stats();
    if (!s) return 0;
    return s.byLevel.debug + s.byLevel.info + s.byLevel.warn + s.byLevel.error;
  });

  setFilters(patch: Partial<LogFilters>): void {
    this._filters.update((f) => ({ ...f, ...patch }));
    this.initialized = false;
    this._entries.set([]);
    this._hasOlder.set(false);
    this.gap.set(false);
  }

  private accept(r: LogsResponse): void {
    this.ringId = r.ringId;
    this._lastSeq.set(r.lastSeq);
    this._capacity.set(r.capacity);
    this._stats.set(r.stats);
    this._file.set(r.file);
    this._error.set(false);
    this.initialized = true;
  }

  private restarted(r: LogsResponse): boolean {
    return r.ringId !== this.ringId || r.lastSeq < this._lastSeq();
  }

  load(): Observable<number> {
    this._loading.set(true);
    this.initialized = false;
    return this.fetch({ limit: String(PAGE) }).pipe(
      map((r) => {
        this.accept(r);
        this.windowVersion.update(n => n + 1);
        this.gap.set(false);
        this._entries.set(r.entries ?? []);
        this._hasOlder.set((r.entries?.length ?? 0) >= PAGE);
        return 0;
      }),
      tap({ error: () => this._error.set(true) }),
      finalize(() => this._loading.set(false)),
    );
  }

  /** Returns the number of prepended rows. */
  poll(): Observable<number> {
    if (!this.initialized) return this.load();
    const after = this._lastSeq();
    return this.fetch({ after: String(after), limit: '1000' }).pipe(
      switchMap((r) => {
        if (this.restarted(r)) return this.load();
        const fresh = r.entries ?? [];
        // The API returns newest first. Fill the second half of the client
        // window before advancing past a full page of matching records.
        if (fresh.length < 1000) return of(this.prepend(r, fresh, after));
        return this.fetch({ after: String(after), before: String(fresh[fresh.length - 1].seq), limit: '1000' }).pipe(
          switchMap((next) => {
            if (this.restarted(next) || next.lastSeq < r.lastSeq) return this.load();
            return of(this.prepend(r, [...fresh, ...(next.entries ?? [])], after, next.lastSeq));
          }),
        );
      }),
      tap({ error: () => this._error.set(true) }),
    );
  }

  private prepend(r: LogsResponse, fresh: LogEntry[], after: number, latest = r.lastSeq): number {
    this.accept(r);
    const expired = latest - after > r.capacity;
    if (expired || fresh.length >= MAX_CLIENT_ENTRIES) this.gap.set(true);
    if (fresh.length || expired) {
      const rows = expired ? fresh : [...fresh, ...this._entries()];
      if (expired) this._hasOlder.set(false);
      if (rows.length > MAX_CLIENT_ENTRIES || fresh.length >= MAX_CLIENT_ENTRIES) this._hasOlder.set(true);
      this._entries.set(rows.slice(0, MAX_CLIENT_ENTRIES));
    }
    return fresh.length;
  }

  loadOlder(): Observable<number> | null {
    const oldest = this._entries().at(-1);
    if (!oldest || !this.initialized) return null;
    return this.fetch({ before: String(oldest.seq), limit: String(PAGE) }).pipe(
      switchMap((r) => {
        if (this.restarted(r)) return this.load();
        const older = r.entries ?? [];
        this._entries.update((c) => [...c, ...older]);
        this._hasOlder.set(older.length >= PAGE);
        return of(0);
      }),
    );
  }

  private fetch(extra: Record<string, string | undefined>): Observable<LogsResponse> {
    const f = this._filters();
    return this.api.get<LogsResponse>('/admin/logs', {
      level: f.level === 'all' ? undefined : f.level,
      q: f.q.trim() || undefined,
      hideHttp: f.hideHttp ? 'true' : undefined,
      ...extra
    });
  }
}
