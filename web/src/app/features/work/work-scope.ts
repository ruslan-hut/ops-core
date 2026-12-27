/**
 * The Work screen's scope lens — Mine / My team / All — shared by all four
 * views.
 *
 * One value for the whole screen: picking "Mine" on the board means the table,
 * the calendar and the timeline open on "Mine" too, and a fresh visit to Work
 * opens on the last choice (default "Mine"). The value lives in
 * `WorkScopeStore` and is remembered per device; `?scope=` in the URL wins on
 * arrival, so saved views and shared links still pin a lens. When the reader
 * changes it, the view writes it back into the URL — the Work host preserves
 * the query string on a view switch, so a stale `?scope=` from a deep link can
 * never override what was just picked.
 */
import { DestroyRef, Injectable, Signal, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import { distinctUntilChanged, map } from 'rxjs';
import { TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { taskDoneBy, taskIsMine } from '../../shared/task-mine';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { DsSegOption } from '../../../ui/primitives/seg.component';

/** Doing — the tasks I am responsible for; Mine — also the ones I take part
 *  in, watch or review; My team; All. */
export type WorkScope = 'doing' | 'mine' | 'team' | 'all';

export const DEFAULT_WORK_SCOPE: WorkScope = 'mine';

const STORAGE_KEY = 'work.scope';

/**
 * Reads a scope out of a URL value. Accepts the names the views used before
 * they shared one lens (`reports` on the board, `me` on the calendar), so old
 * saved views and bookmarks keep meaning what they meant. Anything else is
 * null — "not specified", not an error.
 */
export function parseWorkScope(v: string | null | undefined): WorkScope | null {
  switch (v) {
    case 'doing': return 'doing';
    case 'mine': case 'me': return 'mine';
    case 'team': case 'reports': return 'team';
    case 'all': return 'all';
    default: return null;
  }
}

/** The lens actually applied: "My team" falls back to "Mine" for someone who
 *  has no team to show, without forgetting the choice — the team list loads
 *  asynchronously, and a chief should not lose their lens to the race. */
export function effectiveWorkScope(s: WorkScope, canTeam: boolean): WorkScope {
  return s === 'team' && !canTeam ? 'mine' : s;
}

/**
 * Who "My team" means: the caller's own units, and the people in them.
 *
 * A unit, not a department. Everyone — an employee, a team lead, a chief —
 * reads this lens as "the subdivision I work in", so a designer sees the design
 * unit rather than the whole marketing department, and a team lead sees the
 * unit they lead rather than every colleague their department read-scope
 * reaches. The department is what "All" is for.
 */
export interface WorkTeam {
  /** Units the caller heads (`scope`) or leads (`lead`), each already a
   *  flattened subtree, plus the unit their own post sits in. */
  readonly units: ReadonlySet<string>;
  /** Lower-cased addresses of the people in those units — a task they own or
   *  are responsible for counts even when it is filed under another unit. */
  readonly emails: ReadonlySet<string>;
}

/** The lens has nothing to show: no unit, nobody. */
export const NO_WORK_TEAM: WorkTeam = { units: new Set<string>(), emails: new Set<string>() };

/** Whether there is a team to offer the lens for. */
export function hasWorkTeam(t: WorkTeam): boolean {
  return t.units.size > 0 || t.emails.size > 0;
}

/** Whether a task is owned by, or assigned to, any of `emails` (lower-cased).
 *  Also the "responsible" filter's rule — doing the work is what counts,
 *  authoring it is not. */
export function taskTouches(t: TaskSummary, emails: ReadonlySet<string>): boolean {
  if (emails.size === 0) return false;
  if (emails.has((t.ownerEmail ?? '').toLowerCase())) return true;
  return (t.responsible ?? []).some((p) => emails.has((p.email ?? '').toLowerCase()));
}

/** A task belongs to the team when it is filed under one of its units, or
 *  when its owner or any responsible is one of its people. */
export function taskInTeam(t: TaskSummary, team: WorkTeam): boolean {
  if (t.unitId && team.units.has(t.unitId)) return true;
  return taskTouches(t, team.emails);
}

/** "Mine" is the shared rule (shared/task-mine.ts — creating a task doesn't
 *  make it yours); "My team" is the caller's own unit and its people; "All"
 *  is everything they can see, their whole department included. */
export function taskInWorkScope(t: TaskSummary, s: WorkScope, meLower: string, team: WorkTeam): boolean {
  switch (s) {
    case 'doing': return taskDoneBy(t, meLower);
    case 'mine': return taskIsMine(t, meLower);
    case 'team': return taskInTeam(t, team);
    default: return true;
  }
}

/**
 * The caller's team, shared by every screen that offers the lens.
 *
 * Units come from the session claims, so an employee gets one without any
 * request. People come from `GET /team/my` when the caller has it, narrowed to
 * the units above. A screen that wants the people side loads
 * `UsersStore.loadMyTeam()` as it already does; the units work without it.
 */
@Injectable({ providedIn: 'root' })
export class WorkTeamStore {
  private readonly session = inject(SessionStore);
  private readonly users = inject(UsersStore);

  readonly team = computed<WorkTeam>(() => {
    const units = new Set<string>(
      [...this.session.scope(), ...this.session.lead(), this.session.unitId()].filter(Boolean));
    const emails = new Set<string>();
    for (const u of this.users.myTeam()) {
      const mine = [u.departmentId, ...(u.posts ?? []).map((p) => p.departmentId)]
        .some((id) => !!id && units.has(id));
      if (mine && u.email) emails.add(u.email.toLowerCase());
    }
    return { units, emails };
  });

  /** Whether to offer the lens at all. */
  readonly has = computed(() => hasWorkTeam(this.team()));
}

/** The lens as <ds-seg> options, narrowest first: Doing → Mine → My team →
 *  All. Team is offered only when there is one; counts, when given, ride in
 *  the labels. */
export function workScopeOptions(
  translate: TranslateService,
  canTeam: boolean,
  counts?: { doing?: number; mine: number; team: number },
): DsSegOption<WorkScope>[] {
  const label = (key: WorkScope, n?: number) =>
    n === undefined
      ? translate.instant('work.scope.' + key)
      : translate.instant('work.scope.' + key + 'Count', { count: n });
  const opts: DsSegOption<WorkScope>[] = [
    { value: 'doing', icon: 'assignment_ind', label: label('doing', counts?.doing) },
    { value: 'mine', icon: 'person', label: label('mine', counts?.mine) },
  ];
  if (canTeam) opts.push({ value: 'team', icon: 'groups', label: label('team', counts?.team) });
  opts.push({ value: 'all', icon: 'public', label: label('all') });
  return opts;
}

/** The remembered lens. Root-provided so it outlives a view switch. */
@Injectable({ providedIn: 'root' })
export class WorkScopeStore {
  private readonly _scope = signal<WorkScope>(readStored());
  readonly scope = this._scope.asReadonly();

  set(s: WorkScope): void {
    this._scope.set(s);
    try {
      localStorage.setItem(STORAGE_KEY, s);
    } catch { /* private mode — the choice just won't survive a reload */ }
  }
}

function readStored(): WorkScope {
  try {
    return parseWorkScope(localStorage.getItem(STORAGE_KEY)) ?? DEFAULT_WORK_SCOPE;
  } catch {
    return DEFAULT_WORK_SCOPE;
  }
}

/**
 * Binds a Work view to the shared lens. Call in an injection context.
 *
 * Applies `?scope=` whenever it changes (arrival, a saved view, a view switch)
 * and returns a setter for the view's control, which stores the choice and
 * writes it into the URL — replacing the history entry, since a lens change is
 * not a navigation worth a Back press.
 */
export function bindWorkScope(): { scope: Signal<WorkScope>; set: (s: WorkScope) => void } {
  const store = inject(WorkScopeStore);
  const route = inject(ActivatedRoute);
  const router = inject(Router);
  route.queryParamMap
    .pipe(
      map((qp) => parseWorkScope(qp.get('scope'))),
      distinctUntilChanged(),
      takeUntilDestroyed(inject(DestroyRef)),
    )
    .subscribe((s) => { if (s) store.set(s); });
  return {
    scope: store.scope,
    set: (s: WorkScope) => {
      store.set(s);
      router.navigate([], {
        relativeTo: route,
        queryParams: { scope: s },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      });
    },
  };
}
