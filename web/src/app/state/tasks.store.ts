import { DestroyRef, Injectable, Signal, computed, inject, signal } from '@angular/core';
import { Observable, Subject, catchError, forkJoin, map, of, switchMap, take, tap, timer } from 'rxjs';
import { ApiService } from '../core/api.service';
import { ownFailure } from '../core/api-error.interceptor';
import { TimerStore } from './timer.store';
import { NotificationsStore } from './notifications.store';
import { AcceptanceDecision, Task, TaskStatus, TaskSummary, Priority, Person, TargetMetric, Visibility, toSummary } from '../shared/models';
import { PartsSummary } from '../shared/task-parts';

/** `ownFailure`: the caller reports a lost connection or a server error itself. */
export interface WriteOptions { ownFailure?: boolean }

function contextOf(opts: WriteOptions | undefined) { return opts?.ownFailure ? ownFailure() : undefined; }

// Shape for POST /tasks. Server accepts `steps` as an array of titles (not Step objects)
// so we keep this decoupled from the rich Task model.
export interface CreateTaskPayload {
  title: string;
  why: string;
  successCriteria: string;
  /** Optional only for ops tasks (OPS_TAG). */
  deadline?: string;
  restricted?: boolean;
  visibility?: Visibility;
  responsible: Person[];
  /** Who signs the work off. Omit for the server default (the author,
   *  unless ops or self-assigned); null — no review. */
  reviewer?: Person | null;
  /** Department to file the task under (admins and chiefs); omit to take
   *  it from the first responsible. */
  unitId?: string;
  description?: string;
  priority?: Priority;
  kpiBonus?: number;
  processName?: string;
  processMacro?: string;
  /** Third tier of the responsibility-map cascade. */
  subprocess?: string;
  // No `ownerRole` / `targetMetric`: the server dropped both (the process-role
  // axis, and single-metric in favour of `targetMetrics`) and decodes with
  // DisallowUnknownFields, so sending either fails the whole create with a
  // 400 "invalid body". Keep this interface a subset of tasks.createReq.
  ownerEmail?: string;
  notionUrl?: string;
  steps?: string[];
  tags?: string[];
  linkedBpId?: string;
  /** Subtask creation — when set, the new task is created as a child
   *  of the given parent. Server validates existence. */
  parentId?: string;
  /** Initial Finish-to-Start dependency list. Server rejects
   *  self-refs / cycles / missing direct ids at create time. */
  dependsOn?: string[];
  /** Link the new task into a user-built Project. Optional. */
  linkedProjectId?: string;
  /** Colour mark (one of `LABEL_COLORS`). Applies only while the task
   *  belongs to no project — in one, the project's colour wins. */
  color?: string;
  /** Optional: when work on the task should begin. ISO timestamp. */
  startDate?: string;
  /** Initial set of participants. Server de-dupes by email. */
  participants?: Person[];
  /** /wiki documentation refs — `article:<slug>` / `doc:<id>`. */
  wikiLinks?: string[];
}

/** Wire shape for unpack — checkpoints go round-trip with their ids so the
 *  server preserves done-state on edits. */
export interface UnpackCheckpointDraft {
  id?: string;
  date: string;
  what: string;
  doneAt?: string;
}

/** What one GET /tasks brings back — the server's own maximum
 *  (maxListLimit). Past it the list is a prefix, not the whole set, which
 *  `capped` reports. */
const LIST_LIMIT = 1000;

/** How long a filter state rests before it is asked — a typed search is
 *  one request, not one per keystroke. */
const QUERY_DEBOUNCE_MS = 300;

/** Same params, same key, whatever order they were built in. */
function paramsKey(p: Record<string, string>): string {
  return Object.keys(p).filter((k) => p[k] !== '').sort().map((k) => `${k}=${p[k]}`).join('&');
}

/** What a batch did: tasks changed, and those it may not change. */
export interface BulkResult { updated: number; skipped: number }

@Injectable({ providedIn: 'root' })
export class TasksStore {
  private readonly api = inject(ApiService);
  /** Every Task that passes through here is offered to the running-timer
   *  snapshot the shell indicator renders. One funnel, so a stopwatch started
   *  in the panel, stopped from the pill, or moved by another device all reach
   *  it the same way. */
  private readonly timers = inject(TimerStore);
  private readonly notifs = inject(NotificationsStore);

  /** The list window: rows (GET /tasks?view=summary), not whole tasks. */
  private readonly _tasks = signal<TaskSummary[]>([]);
  /** Whole tasks, read one by one for the card (`fetchOne`) and kept current
   *  by every write's answer and every realtime event about them. */
  private readonly _bodies = signal<ReadonlyMap<string, Task>>(new Map());
  private readonly _loading = signal(false);
  private readonly _loadFailed = signal(false);
  private readonly _capped = signal(false);
  private readonly _total = signal(0);
  private readonly _filtered = signal<TaskSummary[] | null>(null);
  private readonly _filteredTotal = signal(0);
  private readonly _querying = signal(false);
  private readonly queryState = signal<'idle' | 'pending' | 'error'>('idle');
  readonly queryPending = computed(() => this.queryState() === 'pending');
  readonly queryFailed = computed(() => this.queryState() === 'error');
  private queryOwner: object | null = null;
  private queryKey = '';
  private queryParams: Record<string, string>[] = [];
  private queryMatch: ((t: TaskSummary) => boolean) | null = null;
  private readonly queries = new Subject<Record<string, string>[] | null>();
  /** Fires once a query has settled, answered or failed. */
  private readonly asked = new Subject<void>();
  /** Tasks read one by one (`fetchOne`) — a deep link, a notification, a
   *  closed or restricted task outside the window. `load()` replaces the
   *  window, so without this a reload after a socket reconnect dropped the
   *  task an open panel was showing. */
  private readonly pinned = new Set<string>();

  readonly tasks = this._tasks.asReadonly();
  /** Run summaries are server-scoped, so a changed task needs a fresh aggregate. */
  readonly linkedRunChanged = new Subject<string>();
  readonly loading = this._loading.asReadonly();
  /** True when the last load came back full: the server has more tasks than
   *  this list holds. Screens that count the list — the Overview tiles —
   *  must say so rather than present a short count as the whole picture. */
  readonly capped = this._capped.asReadonly();
  /** How many tasks the caller may read in all — what a capped list is short of. */
  readonly total = this._total.asReadonly();
  /** The server's answer to the current `query`; null while there is none to
   *  show — no filter, a whole window, or the answer still on its way. */
  readonly filtered = this._filtered.asReadonly();
  /** A screen has a filter set — the window alone doesn't answer it. */
  readonly querying = this._querying.asReadonly();
  /** How many tasks the current query matches on the server. */
  readonly filteredTotal = this._filteredTotal.asReadonly();
  /** The answer is itself a prefix: more tasks match than came back. */
  readonly filteredCapped = computed(() => {
    const f = this._filtered();
    return f !== null && this._filteredTotal() > f.length;
  });

  constructor() {
    this.queries.pipe(
      switchMap((sets) => !sets ? of(null) : timer(QUERY_DEBOUNCE_MS).pipe(
        switchMap(() => forkJoin(sets.map((p) => this.api.getWithTotal<TaskSummary[]>('/tasks', {
          ...p, view: 'summary', limit: String(LIST_LIMIT),
        })))),
        map((replies) => ({ sets, replies })),
        catchError(() => of({ sets, replies: null })),
      )),
    ).subscribe((res) => {
      if (res?.replies) this.answer(res.sets, res.replies);
      this.queryState.set(res && !res.replies ? 'error' : 'idle');
      this.asked.next();
    });
  }

  /** True when the last `load()` did not come back.
   *
   *  An empty `tasks` array means two very different things — "nothing is
   *  assigned to you" and "we could not ask" — and a screen that can't tell
   *  them apart renders the cheerful one. On Today that meant an unreachable
   *  backend showing "all clear, nothing needs your attention", which is the
   *  worst thing an operations system can say when it is actually blind.
   *  Screens with a reassuring empty state must check this first. */
  readonly loadFailed = this._loadFailed.asReadonly();

  /** Id of the task that just moved optimistically — drives the brief
   *  "settle" flash on its card/row so the user sees the change land.
   *  Cleared after the animation window (or on rollback). */
  private readonly _settled = signal<string | null>(null);
  readonly settledTaskId = this._settled.asReadonly();
  private settleTimer: ReturnType<typeof setTimeout> | undefined;

  private pulse(id: string): void {
    clearTimeout(this.settleTimer);
    this._settled.set(id);
    this.settleTimer = setTimeout(() => this._settled.set(null), 700);
  }
  readonly byStatus = computed(() => {
    const map: Record<TaskStatus, TaskSummary[]> = {
      draft: [], awaiting_acceptance: [], awaiting_start: [], in_progress: [], blocked: [],
      awaiting_review: [], closed: [], archived: []
    };
    for (const t of this._tasks()) map[t.status]?.push(t);
    return map;
  });

  /** O(1) lookup of subtasks via parentId index — recomputed only when
   *  the underlying tasks list changes. Top-level tasks are not in the
   *  map (they have no parentId). */
  readonly subtasksByParent = computed<Map<string, TaskSummary[]>>(() => {
    const out = new Map<string, TaskSummary[]>();
    for (const t of this._tasks()) {
      if (!t.parentId) continue;
      const arr = out.get(t.parentId) ?? [];
      arr.push(t);
      out.set(t.parentId, arr);
    }
    return out;
  });

  /** Direct subtasks of `parentId`. Returns [] when there are none. */
  subtasksOf(parentId: string): TaskSummary[] {
    return this.subtasksByParent().get(parentId) ?? [];
  }

  /** Find by id — O(N) scan over the loaded list. Returns undefined
   *  if the task isn't loaded; callers should fall back to a fetch. */
  byId(id: string): TaskSummary | undefined {
    return this._tasks().find((t) => t.id === id) ?? this._filtered()?.find((t) => t.id === id);
  }

  /** The whole task, once `fetchOne` has read it — what the card shows. */
  body(id: string): Task | undefined {
    return this._bodies().get(id);
  }

  private setBody(t: Task): void {
    this._bodies.update((cur) => new Map(cur).set(t.id, t));
  }

  /** Keeps a body already read in step with a newer copy; one never read stays unread. */
  private refreshBody(t: Task): void {
    if (this._bodies().has(t.id)) this.setBody(t);
  }

  private patchBody(id: string, fn: (t: Task) => Task): void {
    const b = this._bodies().get(id);
    if (b) this.setBody(fn(b));
  }

  load(): Observable<TaskSummary[]> {
    this._loading.set(true);
    return this.api.getWithTotal<TaskSummary[]>('/tasks', { view: 'summary', limit: String(LIST_LIMIT) }).pipe(
      map(({ items, total }) => {
        // Guard against servers returning null for empty collections.
        const page = Array.isArray(items) ? items : [];
        const inWindow = new Set(page.map((t) => t.id));
        const outside = this._tasks().filter((t) => this.pinned.has(t.id) && !inWindow.has(t.id));
        const list = outside.length ? [...outside, ...page] : page;
        this._tasks.set(list);
        // Kept as they were until read again: the reload may follow missed events.
        for (const t of outside) this.refreshPinned(t.id);
        this._capped.set(total !== null ? total > page.length : page.length >= LIST_LIMIT);
        this._total.set(total ?? page.length);
        this._loading.set(false);
        this._loadFailed.set(false);
        // A fresh window: the current query is asked again — or, now that the
        // window turns out to be whole, dropped.
        this.ask();
        return page;
      }),
      tap({
        error: () => {
          this._loading.set(false);
          this._loadFailed.set(true);
        }
      })
    );
  }

  /**
   * The list a screen's filters select, answered by the server.
   *
   * `load()` holds the newest LIST_LIMIT tasks, and the screens filter that
   * array in the browser — right while it is the whole set, and short once it
   * is `capped`: a filter then shows the matches that happen to be recent as
   * if they were all of them. While capped, `query` asks GET /tasks with the
   * screen's whole filter state and `filtered` holds the answer, which the
   * screen shows instead of the window. While the window is whole, nothing is
   * asked and `filtered` stays null.
   *
   * One query at a time — the screen on view owns it (`owner`, released with
   * `release`). A new filter state cancels the request in flight and empties
   * `filtered` until its own answer lands; the same state asks nothing. Empty
   * params mean no filter. Several param sets ask for their union — a list no
   * single filter describes, like "mine, and what I wrote". `match` is the
   * screen's own test for a task, used to keep `filtered` current as tasks
   * change under it.
   */
  query(owner: object, params: Record<string, string> | Record<string, string>[],
        match?: (t: TaskSummary) => boolean): void {
    this.queryOwner = owner;
    this.queryMatch = match ?? null;
    const sets = (Array.isArray(params) ? params : [params]).filter((p) => paramsKey(p) !== '');
    const key = sets.map(paramsKey).join('|');
    if (key === this.queryKey) return;
    this.queryKey = key;
    this.queryParams = sets;
    this._querying.set(key !== '');
    this._filtered.set(null);
    this._filteredTotal.set(0);
    this.ask();
  }

  /** Drops the query when its screen goes, unless another screen has since
   *  taken it over. */
  release(owner: object): void {
    if (this.queryOwner === owner) this.query(owner, {});
  }

  retryQuery(): void {
    if (this.queryFailed()) this.ask();
  }

  private ask(): void {
    const sets = this.queryKey && this._capped() ? this.queryParams : null;
    this.queryState.set(sets ? 'pending' : 'idle');
    this.queries.next(sets);
    if (!this._capped()) {
      this._filtered.set(null);
      this._filteredTotal.set(0);
    }
  }

  private answer(sets: Record<string, string>[], replies: { items: TaskSummary[]; total: number | null }[]): void {
    // switchMap already dropped the replies of earlier states; this guards a
    // reply that raced a `query` made while it was being delivered.
    if (sets.map(paramsKey).join('|') !== this.queryKey) return;
    const seen = new Set<string>();
    const items: TaskSummary[] = [];
    let short = 0;
    for (const r of replies) {
      const list = Array.isArray(r.items) ? r.items : [];
      short += Math.max(0, (r.total ?? list.length) - list.length);
      for (const t of list) {
        if (seen.has(t.id)) continue;
        seen.add(t.id);
        items.push(t);
      }
    }
    this._filtered.set(items);
    this._filteredTotal.set(items.length + short);
  }

  /** Reads the whole task — what the card opens with, and the single read
   *  for a task the list doesn't hold (a deep link, a notification). Keeps
   *  the body and upserts the row; the server answers 404 both for a missing
   *  task and one outside the caller's scope. */
  fetchOne(id: string, opts?: WriteOptions): Observable<Task> {
    return this.api.get<Task>(`/tasks/${encodeURIComponent(id)}`, undefined, contextOf(opts)).pipe(
      tap((t) => {
        this.setBody(t);
        const row = toSummary(t);
        const inWindow = this._tasks().some((x) => x.id === t.id);
        if (!inWindow) this.pinned.add(t.id);
        this._tasks.update((cur) => inWindow
          ? cur.map((x) => (x.id === t.id ? row : x))
          : [row, ...cur]);
        this.mapFiltered(t.id, () => row);
        this.timers.observe(t);
      })
    );
  }

  /** Re-reads a pinned task the window doesn't hold. A 404 means it is gone
   *  or out of reach now, so it leaves the store; any other failure keeps the
   *  copy for the next load. */
  private refreshPinned(id: string): void {
    this.fetchOne(id).subscribe({
      error: (e: { status?: number }) => {
        if (e?.status !== 404) return;
        this.pinned.delete(id);
        this._tasks.update((cur) => cur.filter((t) => t.id !== id));
        this._filtered.update((cur) => cur && cur.filter((t) => t.id !== id));
        this.dropBody(id);
      },
    });
  }

  create(payload: CreateTaskPayload): Observable<Task> {
    return this.api.post<Task>('/tasks', payload).pipe(
      // Upsert, not prepend: the realtime `task.created` echo often lands
      // before the HTTP response, and has already put this task in the list.
      tap((t) => {
        this.setBody(t);
        const row = toSummary(t);
        this._tasks.update((cur) =>
          cur.some((x) => x.id === t.id)
            ? cur.map((x) => (x.id === t.id ? row : x))
            : [row, ...cur]);
        this.syncFiltered(row);
      })
    );
  }

  /** The parts of a job, keyed by its id — rows the reader may open plus the
   *  counts of every part there is (`GET /tasks/{id}/parts`). Kept apart from
   *  `tasks` because the two answer different questions: that list is what one
   *  reader may read, and a job's progress must not depend on it. */
  private readonly _parts = signal<Record<string, PartsSummary>>({});
  readonly partsById = this._parts.asReadonly();

  loadParts(id: string): Observable<PartsSummary> {
    return this.api.get<PartsSummary>(`/tasks/${id}/parts`).pipe(
      tap((p) => this._parts.update((cur) => ({ ...cur, [id]: p }))),
    );
  }

  move(id: string, status: TaskStatus, reason?: string, learningNote?: string,
       opts?: { withOpenParts?: boolean } & WriteOptions): Observable<Task> {
    // Optimistic: paint the new status immediately so a drag-drop or a
    // guide-strip click lands without waiting on the round-trip. The
    // server response (or the echoed realtime event) replaces the local
    // copy with the authoritative doc; on error we roll back to the
    // pre-move snapshot and the caller's error handler toasts.
    const prev = this.byId(id);
    if (prev && prev.status !== status) {
      this._tasks.update((cur) => cur.map((x) => (x.id === id ? { ...x, status } : x)));
      this.mapFiltered(id, (x) => ({ ...x, status }));
      this.patchBody(id, (x) => ({ ...x, status }));
      this.pulse(id);
    }
    const prevBody = this.body(id);
    return this.api.post<Task>(`/tasks/${id}/move`,
      { status, reason, learningNote, withOpenParts: opts?.withOpenParts }, contextOf(opts)).pipe(
      tap({
        next: (t) => this.replace(t),
        error: () => {
          if (prev) this.replaceRow(prev);
          if (prevBody) this.setBody(prevBody);
          this._settled.set(null);
        },
      })
    );
  }

  setBlockedReason(id: string, reason: string): Observable<Task> {
    return this.api.put<Task>(`/tasks/${id}/blocked-reason`, { reason })
      .pipe(tap((t) => this.replace(t)));
  }

  /**
   * Defer the task until `until` (ISO), with a note of what to come back and
   * do. Re-arms a task that has already come back, which is how "one more
   * day" works.
   */
  snooze(id: string, until: string, reason = ''): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/snooze`, { until, reason })
      .pipe(tap((t) => this.replace(t)));
  }

  /** Stop deferring: picked up now, or the reminder acknowledged. */
  unsnooze(id: string): Observable<Task> {
    return this.api.delete<Task>(`/tasks/${id}/snooze`).pipe(tap((t) => this.replace(t)));
  }

  addComment(id: string, text: string, mentions?: string[], opts?: WriteOptions): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/comments`, { text, mentions: mentions ?? [] }, contextOf(opts))
      .pipe(tap((t) => this.replace(t)));
  }

  /** Author only. Mentions are left as they were. */
  editComment(id: string, commentId: string, text: string): Observable<Task> {
    return this.api.patch<Task>(`/tasks/${id}/comments/${commentId}`, { text })
      .pipe(tap((t) => this.replace(t)));
  }

  /** Author only; the comment's attached files go with it. */
  deleteComment(id: string, commentId: string): Observable<Task> {
    return this.api.delete<Task>(`/tasks/${id}/comments/${commentId}`)
      .pipe(tap((t) => this.replace(t)));
  }

  addKudos(id: string, text: string): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/kudos`, { text }).pipe(tap((t) => this.replace(t)));
  }

  addCheckin(id: string, progress: string, nextStep: string, metric = '', blockers = ''): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/checkins`,
      { progress, nextStep, metric, blockers }).pipe(tap((t) => this.replace(t)));
  }

  /** Tick (or untick) one checkpoint laid out at unpack. */
  setCheckpointDone(id: string, cpId: string, done: boolean): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/checkpoints/${cpId}`, { done })
      .pipe(tap((t) => this.replace(t)));
  }

  // ── Checklist (steps) ──────────────────────────────────────────────
  //
  // Add / patch / delete / reorder map directly to the server's
  // /tasks/{id}/steps{/...} endpoints. Each returns the full updated
  // task so the local store stays in sync via replace().

  addStep(taskId: string, title: string): Observable<Task> {
    return this.api.post<Task>(`/tasks/${taskId}/steps`, { title })
      .pipe(tap((t) => this.replace(t)));
  }

  patchStep(taskId: string, stepId: string, patch: { title?: string; done?: boolean }): Observable<Task> {
    return this.api.patch<Task>(`/tasks/${taskId}/steps/${stepId}`, patch)
      .pipe(tap((t) => this.replace(t)));
  }

  deleteStep(taskId: string, stepId: string): Observable<Task> {
    return this.api.delete<Task>(`/tasks/${taskId}/steps/${stepId}`)
      .pipe(tap((t) => this.replace(t)));
  }

  reorderSteps(taskId: string, stepIds: string[]): Observable<Task> {
    return this.api.post<Task>(`/tasks/${taskId}/steps/reorder`, { stepIds })
      .pipe(tap((t) => this.replace(t)));
  }

  // ── Time tracking ──────────────────────────────────────────────────
  //
  // Each call returns the whole updated task, so replace() keeps the log,
  // the running-timer list and the server-maintained total in step without
  // the store ever doing its own arithmetic.

  /** Start the caller's stopwatch. The server refuses (409 `timer_running`)
   *  when one is already running anywhere — see runningTimerTask(). */
  startTimer(id: string): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/time/start`, {})
      .pipe(tap((t) => this.replace(t)));
  }

  /** Stop the stopwatch and record the span. `discard` throws the span away
   *  instead — the escape hatch for a timer left running overnight. */
  stopTimer(id: string, comment = '', discard = false): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/time/stop`, { comment, discard })
      .pipe(tap((t) => this.replace(t)));
  }

  /** Log an amount without a stopwatch. `startedAt` back-dates the entry. */
  addTimeEntry(id: string, minutes: number, comment = '', startedAt?: string): Observable<Task> {
    const body: Record<string, unknown> = { minutes, comment };
    if (startedAt) body['startedAt'] = startedAt;
    return this.api.post<Task>(`/tasks/${id}/time`, body).pipe(tap((t) => this.replace(t)));
  }

  /** Rewrite one entry's note. The amount is deliberately not editable —
   *  the task's total is denormalised from it, and a log whose amounts can be
   *  revised after the fact stops being evidence. Wrong amount → delete and
   *  log again, which leaves the correction visible. */
  updateTimeEntryComment(taskId: string, entryId: string, comment: string): Observable<Task> {
    return this.api.patch<Task>(`/tasks/${taskId}/time/${entryId}`, { comment })
      .pipe(tap((t) => this.replace(t)));
  }

  deleteTimeEntry(taskId: string, entryId: string): Observable<Task> {
    return this.api.delete<Task>(`/tasks/${taskId}/time/${entryId}`)
      .pipe(tap((t) => this.replace(t)));
  }

  /** The task this person currently has a stopwatch on, if any.
   *
   *  Derived from the loaded list rather than fetched: a caller can always
   *  see the tasks they are attached to, so their own running timer is
   *  necessarily in scope, and one clock per person is a server invariant. */
  runningTimerTask(email: string): TaskSummary | undefined {
    const me = email.trim().toLowerCase();
    if (!me) return undefined;
    return this._tasks().find((t) =>
      (t.timeTimers ?? []).some((x) => x.author.trim().toLowerCase() === me));
  }

  addEscalation(id: string, level: 1 | 2 | 3, reason: string): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/escalations`, { level, reason })
      .pipe(tap((t) => this.replace(t)));
  }

  resolveEscalation(taskId: string, escId: string, resolution: string, newDeadline?: string): Observable<Task> {
    const body: Record<string, unknown> = { resolution };
    if (newDeadline) body['newDeadline'] = newDeadline;
    return this.api.post<Task>(`/tasks/${taskId}/escalations/${escId}/resolve`, body)
      .pipe(tap((t) => this.replace(t)));
  }

  /** Ask for a new deadline. The assignee can't set one directly any more. */
  requestDeadlineChange(id: string, proposedDeadline: string, reason: string): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/deadline-requests`, { proposedDeadline, reason })
      .pipe(tap((t) => this.replace(t)));
  }

  /** Approve or reject a pending deadline request. */
  decideDeadlineChange(taskId: string, reqId: string, approve: boolean, note = ''): Observable<Task> {
    return this.api.post<Task>(`/tasks/${taskId}/deadline-requests/${reqId}/decide`, { approve, note })
      .pipe(tap((t) => this.replace(t)));
  }

  /** The decision of someone a task waits for: take it, or send it back to
   *  its author with a reason code and a note. */
  respondAcceptance(taskId: string, body: AcceptanceDecision, opts?: WriteOptions): Observable<Task> {
    return this.api.post<Task>(`/tasks/${taskId}/acceptance`, body, contextOf(opts))
      .pipe(tap((t) => this.replace(t)));
  }

  /** Reassign a task, and/or move it to another org unit. `reviewer: null`
   *  clears the reviewer in the same write — the server rejects a reviewer
   *  who would end up among the assignees. */
  reassign(id: string, responsible?: { email: string; name: string }[], unitId?: string,
           reviewer?: null): Observable<Task> {
    const body: Record<string, unknown> = {};
    if (responsible) body['responsible'] = responsible;
    if (unitId !== undefined) body['unitId'] = unitId;
    if (reviewer === null) body['reviewer'] = null;
    return this.api.patch<Task>(`/tasks/${id}`, body).pipe(tap((t) => this.replace(t)));
  }

  /** `why` / `successCriteria` are optional on create but required to
   *  unpack; the server falls back to what the task already carries, so
   *  sending them is how the unpack form lets the manager fill the gap. */
  unpack(id: string, fields: {
    why: string; successCriteria: string;
    howTo: string; resources: string; reportTo: string;
  }, checkpoints: UnpackCheckpointDraft[] = []): Observable<Task> {
    return this.api.post<Task>(`/tasks/${id}/unpack`, { ...fields, checkpoints })
      .pipe(tap((t) => this.replace(t)));
  }

  patch(id: string, patch: {
    /** Rename in place. Server rejects empty-after-trim (422). */
    title?: string;
    /** Rich-text HTML; '' clears. */
    description?: string;
    /** '' clears, except on an unpacked task (422 missing_purpose). */
    why?: string;
    successCriteria?: string;
    /** New deadline in ISO. Clearing is not allowed server-side. */
    deadline?: string;
    priority?: Priority;
    tags?: string[];
    linkedBpId?: string;
    targetMetric?: TargetMetric | null;
    /** Pass [] to clear, omit to keep the current list. Server
     *  de-dupes by email. */
    participants?: Person[];
    /** Subtask re-parent. Empty string = make top-level. */
    parentId?: string;
    /** Move the task into / out of a Project. Empty string clears,
     *  omit to keep current. */
    linkedProjectId?: string;
    /** Colour mark (one of `LABEL_COLORS`); '' clears it. Shown only
     *  while the task belongs to no project. */
    color?: string;
    /** Full replacement of the Finish-to-Start dependency list. Pass
     *  [] to clear; omit to keep current. */
    dependsOn?: string[];
    /** Full replacement of the /wiki refs (`article:<slug>` /
     *  `doc:<id>`). Pass [] to clear; omit to keep current. */
    wikiLinks?: string[];
    /** Close (true) or open (false) the task — creator or admin only. */
    restricted?: boolean;
    /** Widen who may read it; '' is the department rule. Same gate. */
    visibility?: Visibility;
    /** Who signs the work off; null clears it (closes without review). */
    reviewer?: Person | null;
    /** Optional start date in ISO. null clears (sent as JSON null
     *  via **time.Time). */
    startDate?: string | null;
  }, opts?: WriteOptions): Observable<Task> {
    return this.api.patch<Task>(`/tasks/${id}`, patch, contextOf(opts)).pipe(tap((t) => this.replace(t)));
  }

  /** Reverse listing: tasks that were created from / reference a given BP. */
  listByBp(bpId: string): Observable<Task[]> {
    return this.api.get<Task[]>(`/bp/${bpId}/tasks`);
  }

  delete(id: string): Observable<void> {
    // Soft delete: the server archives the task (keeps the doc) and
    // broadcasts task.updated, not task.deleted. Optimistically move it
    // to `archived` to match — removing it here would only get it
    // re-inserted by the echoed applyUpdated. Its inbox rows are erased
    // server-side, so drop them locally too.
    return this.api.delete<void>(`/tasks/${id}`).pipe(
      tap(() => {
        this._tasks.update((cur) =>
          cur.map((t) => (t.id === id ? { ...t, status: 'archived' as TaskStatus } : t))
        );
        this.mapFiltered(id, (t) => ({ ...t, status: 'archived' as TaskStatus }));
        this.patchBody(id, (t) => ({ ...t, status: 'archived' as TaskStatus }));
        this.notifs.dropTasks([id]);
      })
    );
  }

  /** Answers once the list, and the filter's own answer when there is one,
   *  have been read again, so the caller sees which
   *  tasks the batch left where they were. */
  private thenReload() {
    return switchMap((r: BulkResult) => this.load().pipe(
      switchMap(() => this._capped() && this.queryKey ? this.asked.pipe(take(1)) : of(null)),
      map(() => r),
      catchError(() => of(r)),
    ));
  }

  bulkMove(ids: string[], status: TaskStatus, reason?: string): Observable<BulkResult> {
    return this.api.post<BulkResult>('/tasks/bulk-move', { ids, status, reason }).pipe(this.thenReload());
  }

  bulkPriority(ids: string[], priority: Priority): Observable<BulkResult> {
    return this.api.post<BulkResult>('/tasks/bulk-priority', { ids, priority }).pipe(this.thenReload());
  }

  /** Admin-only: permanently remove every task whose id is in `ids`.
   *  Server gates with RequireSystemAdmin — non-admin callers get 403
   *  before the handler runs. UI hides the action behind the same
   *  isSystemAdmin() check so the button doesn't even render. */
  bulkDelete(ids: string[]): Observable<{ deleted: number }> {
    return this.api.post<{ deleted: number }>('/tasks/bulk-delete', { ids })
      .pipe(tap(() => {
        this.notifs.dropTasks(ids);
        this.load().subscribe();
      }));
  }

  /** Admin-only: permanently remove one task with its inbox rows, files
   *  and bonus records. The server broadcasts tasks.reload; dropping it
   *  here keeps the acting client from flashing the stale row. */
  purge(id: string): Observable<void> {
    return this.api.delete<void>(`/tasks/${id}/purge`).pipe(
      tap(() => {
        this.pinned.delete(id);
        this._tasks.update((cur) => cur.filter((t) => t.id !== id));
        this._filtered.update((cur) => cur && cur.filter((t) => t.id !== id));
        this.dropBody(id);
        this.notifs.dropTasks([id]);
      })
    );
  }

  /** A write's answer: the whole task, so the body is kept as well as the row. */
  private replace(t: Task): void {
    if (t.linkedRunId) this.linkedRunChanged.next(t.linkedRunId);
    this.setBody(t);
    this.replaceRow(toSummary(t));
    // Outside the update() on purpose: the task may not be in the list (the
    // panel can be opened on a screen that never loaded it), and the timer
    // snapshot must still follow the response.
    this.timers.observe(t);
  }

  private replaceRow(row: TaskSummary): void {
    this._tasks.update((cur) => cur.map((x) => (x.id === row.id ? row : x)));
    this.mapFiltered(row.id, () => row);
  }

  private dropBody(id: string): void {
    if (!this._bodies().has(id)) return;
    this._bodies.update((cur) => {
      const next = new Map(cur);
      next.delete(id);
      return next;
    });
  }

  /** Applies a local change to a task the query's answer holds. A local edit
   *  never drops it — that is what reopening the panel on it would do. */
  private mapFiltered(id: string, fn: (t: TaskSummary) => TaskSummary): void {
    this._filtered.update((cur) => cur && (cur.some((x) => x.id === id)
      ? cur.map((x) => (x.id === id ? fn(x) : x))
      : cur));
  }

  /** Brings the query's answer up to date with a task that changed on the
   *  server: in while the screen's test still takes it, out once it doesn't. */
  private syncFiltered(t: TaskSummary): void {
    const keep = this.queryMatch ? this.queryMatch(t) : true;
    this._filtered.update((cur) => {
      if (!cur) return cur;
      const has = cur.some((x) => x.id === t.id);
      if (!keep) return has ? cur.filter((x) => x.id !== t.id) : cur;
      return has ? cur.map((x) => (x.id === t.id ? t : x)) : [t, ...cur];
    });
  }

  // ── Realtime apply helpers — called by RealtimeService ──────────────

  applyCreated(t: Task): void {
    if (t.linkedRunId) this.linkedRunChanged.next(t.linkedRunId);
    const row = toSummary(t);
    // Avoid dupes if the originating client also got this via HTTP response.
    this._tasks.update((cur) => {
      if (cur.some((x) => x.id === t.id)) return cur.map((x) => (x.id === t.id ? row : x));
      return [row, ...cur];
    });
    this.refreshBody(t);
    this.syncFiltered(row);
    this.timers.observe(t);
    this.pulse(t.id);
  }

  applyUpdated(t: Task): void {
    if (t.linkedRunId) this.linkedRunChanged.next(t.linkedRunId);
    const row = toSummary(t);
    this._tasks.update((cur) => {
      if (!cur.some((x) => x.id === t.id)) return [row, ...cur];
      return cur.map((x) => (x.id === t.id ? row : x));
    });
    // An open card follows the event: the payload is the whole task.
    this.refreshBody(t);
    this.syncFiltered(row);
    this.timers.observe(t);
    // Pulse the card/row so changes made by *other* clients are seen,
    // not silently swapped. Echoes of this client's own optimistic
    // moves just extend the already-running flash window.
    this.pulse(t.id);
  }

}

/**
 * A screen's own list through `TasksStore.query`: the server's answer to
 * `params` once the window is capped, the window run through `match` while it
 * is whole or the answer is still on its way. Released with the screen. Call
 * in an injection context.
 */
export function queryTasks(params: Record<string, string> | Record<string, string>[], match: (t: TaskSummary) => boolean): Signal<TaskSummary[]> {
  const tasks = inject(TasksStore);
  const owner = {};
  tasks.query(owner, params, match);
  inject(DestroyRef).onDestroy(() => tasks.release(owner));
  return computed(() => tasks.filtered() ?? tasks.tasks().filter(match));
}
