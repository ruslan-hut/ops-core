import { computed, signal } from '@angular/core';
import { Observable, Subscription } from 'rxjs';

/** One page of a task list split into active and closed work, as the API
 *  answers it (`tasks.TaskPage`): the page and how many the half holds. */
export interface TaskPage<T> {
  items: T[];
  total: number;
}

/** `active` — open work, nearest deadline first; `closed` — closed and
 *  archived, most recently closed first. */
export type TaskPageState = 'active' | 'closed';

export const TASK_PAGE_SIZE = 25;

export type TaskPageFetch<T> = (offset: number, limit: number) => Observable<TaskPage<T>>;

/** The server's cap on one page (tasks.maxPageLimit). */
const MAX_PAGE = 100;

/**
 * One half of a paged task list: the pages read so far, the half's total and
 * "show more". `load()` starts over from the first page (dropping any answer
 * still in flight); `more()` appends the next one; `refresh()` reads again as
 * many as are shown, keeping them on screen until the answer lands; `clear()`
 * forgets everything. Nothing is asked until `load()` or `refresh()` is
 * called, so a closed half behind a toggle costs nothing.
 */
export class PagedTasks<T extends { id: string }> {
  private readonly _items = signal<T[]>([]);
  private readonly _total = signal(0);
  private readonly _loading = signal(false);
  private readonly _failed = signal(false);
  private readonly _loaded = signal(false);
  private sub: Subscription | null = null;
  private last: { offset: number; limit: number } | null = null;

  readonly items = this._items.asReadonly();
  readonly total = this._total.asReadonly();
  readonly loading = this._loading.asReadonly();
  /** The last request failed; `retry()` asks it again. */
  readonly failed = this._failed.asReadonly();
  /** The first page has arrived at least once since the last `load()`. */
  readonly loaded = this._loaded.asReadonly();
  readonly hasMore = computed(() => this._items().length < this._total());

  constructor(private readonly fetch: TaskPageFetch<T>, private readonly size = TASK_PAGE_SIZE) {}

  load(): void {
    this.clear();
    this.ask(0, this.size);
  }

  refresh(): void {
    this.ask(0, Math.min(MAX_PAGE, Math.max(this.size, this._items().length)));
  }

  more(): void {
    if (this._loading()) return;
    this.ask(this._items().length, this.size);
  }

  retry(): void {
    if (this.last && !this._loading()) this.ask(this.last.offset, this.last.limit);
  }

  clear(): void {
    this.dispose();
    this._items.set([]);
    this._total.set(0);
    this._loaded.set(false);
    this._loading.set(false);
    this._failed.set(false);
    this.last = null;
  }

  private ask(offset: number, limit: number): void {
    this.sub?.unsubscribe();
    this.last = { offset, limit };
    this._loading.set(true);
    this._failed.set(false);
    this.sub = this.fetch(offset, limit).subscribe({
      next: (page) => {
        const seen = new Set(offset > 0 ? this._items().map((t) => t.id) : []);
        // A task that moved up while the pages were read would show twice.
        const fresh = (page.items ?? []).filter((t) => !seen.has(t.id));
        this._items.set(offset > 0 ? [...this._items(), ...fresh] : fresh);
        this._total.set(page.total ?? 0);
        this._loaded.set(true);
        this._loading.set(false);
      },
      error: () => {
        this._loading.set(false);
        this._failed.set(true);
      },
    });
  }

  /** Stops the request in flight — for the screen going away. */
  dispose(): void {
    this.sub?.unsubscribe();
    this.sub = null;
  }
}
