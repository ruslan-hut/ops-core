import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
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
@Injectable({ providedIn: 'root' })
export class LogsStore {
  private readonly api = inject(ApiService);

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
  }

  /** Fresh window for the current filters. */
  load(): Observable<LogsResponse> {
    this._loading.set(true);
    return this.fetch({ limit: String(PAGE) }).pipe(
      tap({
        next: (r) => {
          this._entries.set(r.entries ?? []);
          this._hasOlder.set((r.entries?.length ?? 0) >= PAGE);
          this._loading.set(false);
          this._error.set(false);
        },
        error: () => { this._loading.set(false); this._error.set(true); }
      })
    );
  }

  /** Everything newer than what we hold. */
  poll(): Observable<LogsResponse> {
    const after = this._lastSeq();
    return this.fetch({ after: after ? String(after) : undefined, limit: '1000' }).pipe(
      tap({
        next: (r) => {
          const fresh = r.entries ?? [];
          if (fresh.length) {
            this._entries.update((cur) => {
              const next = [...fresh, ...cur];
              if (next.length > MAX_CLIENT_ENTRIES) {
                this._hasOlder.set(true);
                return next.slice(0, MAX_CLIENT_ENTRIES);
              }
              return next;
            });
          }
          this._error.set(false);
        },
        error: () => this._error.set(true)
      })
    );
  }

  loadOlder(): Observable<LogsResponse> | null {
    const cur = this._entries();
    if (!cur.length) return null;
    const oldest = cur[cur.length - 1].seq;
    return this.fetch({ before: String(oldest), limit: String(PAGE) }).pipe(
      tap((r) => {
        const older = r.entries ?? [];
        this._entries.update((c) => [...c, ...older]);
        this._hasOlder.set(older.length >= PAGE);
      })
    );
  }

  private fetch(extra: Record<string, string | undefined>): Observable<LogsResponse> {
    const f = this._filters();
    return this.api.get<LogsResponse>('/admin/logs', {
      level: f.level === 'all' ? undefined : f.level,
      q: f.q.trim() || undefined,
      hideHttp: f.hideHttp ? 'true' : undefined,
      ...extra
    }).pipe(
      tap((r) => {
        this._lastSeq.set(r.lastSeq ?? 0);
        this._capacity.set(r.capacity ?? 0);
        this._stats.set(r.stats ?? null);
        this._file.set(r.file ?? null);
      })
    );
  }
}
