import { DestroyRef, Signal, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, ParamMap, Router, convertToParamMap } from '@angular/router';

import { TaskSummary } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { WorkScope, taskTouches } from './work-scope';

/** Option value for "my zone" in the units field: the units the caller heads,
 *  carried in the URL as `zone=1` rather than as a unit list. */
export const MY_ZONE = '@zone';

/** Option value for "outside any project" in the projects field. */
export const NO_PROJECT = '@none';

/**
 * The filter axes the board and the task list share, behind their filter
 * sheets: people, tags, units and projects. Each is a set of picked values —
 * within one field a task needs to match any of them, across fields all of
 * them. Empty means no narrowing.
 *
 * The URL vocabulary is the one saved views were already built from —
 * `responsible`, `tag`, `role`, `zone` — now comma lists; a single value, as
 * older links and views carry it, reads as a list of one. `project` replaces
 * `dept` (the free-text project department), which is no longer read.
 */
export class WorkFilters {
  /** Lower-cased emails: the owner or a responsible person is one of them. */
  readonly people = signal<string[]>([]);
  readonly tags = signal<string[]>([]);
  /** Org unit ids, plus MY_ZONE for the units the caller heads. */
  readonly units = signal<string[]>([]);
  /** Project ids, plus NO_PROJECT. */
  readonly projects = signal<string[]>([]);
  /** The search box. Remembered with the picks but neither counted nor reset
   *  by them — it stays on screen — and never written to the URL: written
   *  there on every keystroke, the router's echo would land behind the typing.
   *  A `q` in the URL (a link, a saved view — `q=` clears) still sets it. */
  readonly query = signal('');

  /** How many values are picked — what the filter toggle advertises. */
  readonly count = computed(() =>
    this.people().length + this.tags().length + this.units().length + this.projects().length);

  reset(): void {
    this.people.set([]);
    this.tags.set([]);
    this.units.set([]);
    this.projects.set([]);
  }

  /** Where the last picks come from when a URL names no filter at all — set
   *  by `rememberWorkFilters`; null keeps the URL as the only source. */
  fallback: (() => ParamMap) | null = null;

  /** True once the first params were applied — nothing is remembered before
   *  that, so the empty initial state can't overwrite the stored picks. */
  readonly applied = signal(false);

  /** A URL that names any filter axis is explicit and wins (a saved view, a
   *  shared link, a reload). Otherwise the remembered picks come back. The
   *  search follows `q` when the URL has one; otherwise it is what this view
   *  already holds or, on arrival, the remembered one. */
  applyParams(qp: ParamMap): void {
    const stored = this.fallback?.() ?? null;
    this.query.set(qp.get('q') ?? (this.applied() ? this.query() : stored?.get('q') ?? ''));
    if (stored && !WORK_FILTER_KEYS.some((k) => qp.has(k))) qp = stored;
    this.applied.set(true);
    this.people.set(csv(qp.get('responsible')).map((e) => e.toLowerCase()));
    this.tags.set(csv(qp.get('tag')));
    const units = csv(qp.get('role'));
    if (qp.get('zone') === '1') units.unshift(MY_ZONE);
    this.units.set(units);
    this.projects.set(csv(qp.get('project')));
  }

  /** Writes the non-empty axes into a saved-view / deep-link param bag. */
  writeParams(p: Record<string, string>): void {
    if (this.people().length) p['responsible'] = this.people().join(',');
    if (this.tags().length) p['tag'] = this.tags().join(',');
    const units = this.units().filter((u) => u !== MY_ZONE);
    if (units.length) p['role'] = units.join(',');
    if (this.units().includes(MY_ZONE)) p['zone'] = '1';
    if (this.projects().length) p['project'] = this.projects().join(',');
  }

  /**
   * The picks and the search as GET /tasks params — the server's half of
   * `matcher` and `taskSearchText`, for the tasks the loaded window misses.
   * MY_ZONE travels as `zone=1` (the server reads the caller's units from the
   * token), no project as `none`. Values are sorted so the same picks make the
   * same request. `search: false` leaves the search out, for a view that has
   * no search box. Empty when nothing narrows.
   */
  serverParams(opts: { search?: boolean } = {}): Record<string, string> {
    const p: Record<string, string> = {};
    const q = this.query().trim();
    if (q && opts.search !== false) p['search'] = q;
    const list = (vs: readonly string[]) => [...vs].sort().join(',');
    if (this.people().length) p['done_by'] = list(this.people());
    if (this.tags().length) p['tag'] = list(this.tags());
    const units = this.units().filter((u) => u !== MY_ZONE);
    if (units.length) p['unit'] = list(units);
    if (this.units().includes(MY_ZONE)) p['zone'] = '1';
    if (this.projects().length) p['project'] = list(this.projects().map((x) => (x === NO_PROJECT ? 'none' : x)));
    return p;
  }

  /**
   * A predicate for the current picks, built once per filtering pass.
   * `myScope` is the caller's chief subtree, for MY_ZONE.
   */
  matcher(myScope: ReadonlySet<string>): (t: TaskSummary) => boolean {
    const people = new Set(this.people());
    const tags = new Set(this.tags());
    const units = new Set(this.units());
    // Someone heading nothing has no zone: the choice no-ops rather than
    // emptying the screen (it is only offered to chiefs, but a link can carry it).
    const zone = units.delete(MY_ZONE) && myScope.size > 0;
    const projects = new Set(this.projects());
    const noProject = projects.delete(NO_PROJECT);
    return (t) => {
      if (people.size && !taskTouches(t, people)) return false;
      if (tags.size && !(t.tags ?? []).some((tag) => tags.has(tag))) return false;
      if (units.size || zone) {
        const u = t.unitId ?? '';
        if (!units.has(u) && !(zone && myScope.has(u))) return false;
      }
      if (projects.size || noProject) {
        const p = t.linkedProjectId ?? '';
        if (!(p ? projects.has(p) : noProject)) return false;
      }
      return true;
    };
  }
}

/** The lens as GET /tasks params: the narrower three are server lenses, "All"
 *  is whatever the caller may read. */
export function scopeParams(s: WorkScope): Record<string, string> {
  return s === 'all' ? {} : { lens: s };
}

/** The timeline's own narrowing as GET /tasks params: bars that can land in
 *  the days from `start` up to the end of `end`, open ones unless done is
 *  shown, and only project work when asked. */
export function timelineParams(start: Date, end: Date, hideDone: boolean, projectsOnly: boolean): Record<string, string> {
  const after = new Date(end);
  after.setDate(after.getDate() + 1);
  const p: Record<string, string> = {
    deadline_from: start.toISOString(),
    deadline_to: after.toISOString(),
  };
  if (hideDone) p['open'] = '1';
  if (projectsOnly) p['project'] = 'any';
  return p;
}

/** The part of a task id a search may be — hex and dashes, the leading T
 *  optional, at least four hex digits — or '' when it is a word. Mirrors the
 *  server's `tasks.idFragment`: a shorter run matched here but not there would
 *  show a card and drop it when the server's answer lands. */
export function idFragment(q: string): string {
  const s = q.trim().toLowerCase().replace(/^t/, '');
  if (s.length > 36 || !/^[0-9a-f-]*$/.test(s)) return '';
  return s.replace(/-/g, '').length >= 4 ? s : '';
}

/** Whether a task answers a lower-cased search: its id when the search may
 *  be part of one (anywhere in it, a pasted "Tc32d41b2" or "eb39"), else the
 *  fields of `taskSearchText`. */
export function taskMatchesSearch(t: TaskSummary, q: string, unitName: (id: string) => string): boolean {
  const frag = idFragment(q);
  return (frag !== '' && t.id.toLowerCase().includes(frag)) || taskSearchText(t, unitName).includes(q);
}

/** What a search is matched against besides the id: title, process, the
 *  unit's name, the owner and every responsible — so a manager can type
 *  "marina" and see her tasks. The unit by name, not by its 1C GUID: nobody
 *  types a GUID. Lower-cased; the server's search reads the same fields. */
export function taskSearchText(t: TaskSummary, unitName: (id: string) => string): string {
  return [
    t.title,
    t.processName ?? '',
    unitName(t.unitId ?? ''),
    t.ownerEmail ?? '',
    ...(t.responsible ?? []).flatMap((p) => [p.name, p.email]),
  ].join(' ').toLowerCase();
}

/** The filter keys of the URL — for a distinct guard on queryParamMap. */
export const WORK_FILTER_KEYS = ['responsible', 'tag', 'role', 'zone', 'project'] as const;

const STORAGE_KEY = 'work.filters';

/**
 * Keeps a view's filters across visits, the way the scope lens is kept
 * (work-scope.ts): the picks are remembered per device and shared by the board
 * and the list, so a department picked once is still picked the next time Work
 * opens. Every change is also written into the URL (replacing the history
 * entry), so a reload and a switch between views — the Work host preserves the
 * query string — show the same picks rather than whatever the arrival URL said.
 * The search is remembered too, but only here, not in the URL; the Work host
 * drops `q` on a view switch, so a stale arrival `q` can't override it.
 * `url: false` leaves the URL to a screen that has more of its own to write there:
 * two writers at once cancel each other's navigation.
 * Call in an injection context: `readonly wf = rememberWorkFilters(new WorkFilters())`.
 */
export function rememberWorkFilters(wf: WorkFilters, opts: { url?: boolean } = {}): WorkFilters {
  const router = inject(Router);
  const route = inject(ActivatedRoute);
  wf.fallback = () => convertToParamMap(readStored());
  effect(() => {
    if (!wf.applied()) return;
    const p: Record<string, string> = {};
    wf.writeParams(p);
    const q = wf.query().trim();
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(q ? { ...p, q } : p));
    } catch { /* private mode — the picks just won't survive a reload */ }
  });
  if (opts.url !== false) effect(() => {
    if (!wf.applied()) return;
    const p: Record<string, string> = {};
    wf.writeParams(p);
    const qp: Record<string, string | null> = {};
    for (const k of WORK_FILTER_KEYS) qp[k] = p[k] ?? null;
    untracked(() => void router.navigate([], {
      relativeTo: route, queryParams: qp, queryParamsHandling: 'merge', replaceUrl: true,
    }));
  });
  return wf;
}

/**
 * Asks the server for the list a Work view's filters select
 * (`TasksStore.query`): the store holds only the newest tasks, and filtering
 * them in the browser would show a few of someone's tasks as all of them.
 * `extra` is the view's own narrowing (the timeline's period), `match` its
 * test for one task — what keeps the answer current as tasks change. Returns
 * whether the server's answer is in: the view then renders
 * `TasksStore.filtered()` as is, and otherwise runs `match` over the window.
 * Call in an injection context.
 */
export function reachFilteredTasks(wf: WorkFilters, opts: {
  scope: Signal<WorkScope>;
  match: Signal<(t: TaskSummary) => boolean>;
  extra?: Signal<Record<string, string>>;
  search?: boolean;
}): Signal<boolean> {
  const tasks = inject(TasksStore);
  const owner = {};
  effect(() => {
    const params = {
      ...wf.serverParams({ search: opts.search }),
      ...scopeParams(opts.scope()),
      ...(opts.extra?.() ?? {}),
    };
    const match = opts.match();
    untracked(() => tasks.query(owner, params, match));
  });
  inject(DestroyRef).onDestroy(() => tasks.release(owner));
  return computed(() => tasks.filtered() !== null);
}

/** "Showing N of M" for a Work view: the query's answer when it is itself a
 *  prefix, or the window when nothing narrows it and it is capped. Null when
 *  what is on screen is the whole set (or the answer is still on its way). */
export function shownOfTotal(tasks: TasksStore): { shown: number; total: number } | null {
  const f = tasks.filtered();
  if (f !== null) return tasks.filteredCapped() ? { shown: f.length, total: tasks.filteredTotal() } : null;
  if (!tasks.capped() || tasks.querying()) return null;
  return { shown: tasks.tasks().length, total: tasks.total() };
}

/** True when the URL's filter axes say exactly what `wf` already holds — the
 *  echo of `rememberWorkFilters` writing the URL, not a new instruction. */
export function sameWorkFilters(wf: WorkFilters, qp: ParamMap): boolean {
  const probe = new WorkFilters();
  probe.applyParams(qp);
  const a: Record<string, string> = {};
  const b: Record<string, string> = {};
  wf.writeParams(a);
  probe.writeParams(b);
  return WORK_FILTER_KEYS.every((k) => (a[k] ?? '') === (b[k] ?? ''));
}

function readStored(): Record<string, string> {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}');
    if (!raw || typeof raw !== 'object') return {};
    const out: Record<string, string> = {};
    for (const k of [...WORK_FILTER_KEYS, 'q']) if (typeof raw[k] === 'string') out[k] = raw[k];
    return out;
  } catch {
    return {};
  }
}

function csv(v: string | null): string[] {
  return v ? v.split(',').map((s) => s.trim()).filter(Boolean) : [];
}
