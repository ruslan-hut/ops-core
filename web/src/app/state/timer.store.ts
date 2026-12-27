import { Injectable, computed, inject, signal } from '@angular/core';
import { ApiService } from '../core/api.service';
import { SessionStore } from './session.store';
import { Task } from '../shared/models';

/** The caller's running stopwatch, as the shell indicator needs it —
 *  `GET /tasks/time/running`. Mirrors `tasks.runningTimerResp`. */
export interface RunningTimer {
  taskId: string;
  title: string;
  /** ISO timestamp the clock started at. The elapsed figure is derived from
   *  it on every tick, so a tab left open overnight stays correct. */
  startedAt: string;
}

/**
 * The one running stopwatch, held apart from TasksStore so the shell can show
 * it on every screen.
 *
 * Why its own store and its own endpoint rather than a scan over the loaded
 * task list: the indicator has to be right on `/wiki`, `/users`, `/dashboard`
 * — screens that never fetch `/tasks` — and right immediately after a hard
 * reload. A derived-from-the-list version is empty exactly when the user is
 * most likely to have forgotten the clock is running.
 *
 * The snapshot has two writers, and they cannot disagree because the server
 * allows one clock per person:
 *
 *   - `refresh()` — the cold read on app boot, and the repair path after a
 *     conflict (another tab stopped the timer).
 *   - `observe(task)` — every Task the app receives, funnelled through
 *     TasksStore, so a start/stop from the panel and a realtime `task.updated`
 *     from another device both land here without a round trip.
 */
@Injectable({ providedIn: 'root' })
export class TimerStore {
  private readonly api = inject(ApiService);
  private readonly session = inject(SessionStore);

  private readonly _running = signal<RunningTimer | null>(null);
  readonly running = this._running.asReadonly();
  readonly isRunning = computed(() => this._running() !== null);

  /** Cold-load. A 204 arrives as a null body, which is the "no timer" answer.
   *  Errors are swallowed: an indicator that can't load shows nothing, and a
   *  toast about it is noise the user can't act on. */
  refresh(): void {
    this.api.get<RunningTimer | null>('/tasks/time/running').subscribe({
      next: (r) => this._running.set(r?.taskId ? r : null),
      error: () => {/* silent — see above */},
    });
  }

  /**
   * Folds a task the app just received into the snapshot: adopt it when it
   * carries the caller's stopwatch, drop the snapshot when the task it points
   * at no longer does.
   *
   * Only ever looks at the caller's own timer. A colleague's running clock is
   * not something this indicator can act on, and the server's one-clock-per-
   * person rule is what lets a single snapshot be the whole truth.
   */
  observe(t: Task): void {
    const me = this.session.user()?.email?.trim().toLowerCase() ?? '';
    if (!me) return;
    const mine = (t.timeTimers ?? []).find((x) => x.author.trim().toLowerCase() === me);
    if (mine) {
      this._running.set({ taskId: t.id, title: t.title, startedAt: mine.startedAt });
      return;
    }
    if (this._running()?.taskId === t.id) this._running.set(null);
  }

  /** Called on logout — the store is a root singleton, so without this the
   *  next user to log in on this tab would see the previous one's clock until
   *  the cold read came back. */
  clear(): void {
    this._running.set(null);
  }
}
