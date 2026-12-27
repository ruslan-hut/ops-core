import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, map, of, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import type { DsPerson } from '../../ui';

/** One row of `GET /people` — the directory every signed-in user may read. */
export interface DirectoryPerson {
  email: string;
  name: string;
  positionName?: string;
  departmentName?: string;
  /** Whether the caller may make this person a project's responsible or a
   *  routine's doer (server-side `tasks.Assignable`). A hint for pickers;
   *  the server still checks. */
  assignable: boolean;
  /** Whether the caller may put a task on this person (server-side
   *  `tasks.AssignableTask`): anyone the org structure places — they accept
   *  the task or send it back. */
  taskAssignable?: boolean;
  /** Sits in the caller's own unit — a doer may add them to their task as a
   *  co-doer without a chief (server-side `tasks.CoDoersAdded`). */
  /** Who this person answers to in the 1C tree — offered first as the
   *  reviewer of their work. */
  chiefEmail?: string;
}

/**
 * The staff directory behind every person picker.
 *
 * Distinct from `UsersStore`, which holds the full `/users` record and is
 * readable by chiefs and admins only. Pickers used to borrow names from
 * whatever tasks and projects happened to be cached, which left a new user —
 * whose cache held nobody — with no way to pick anyone.
 *
 * Cached for the session, like the org units: it changes when 1C pushes or an
 * admin adds someone, not between two clicks.
 */
@Injectable({ providedIn: 'root' })
export class PeopleStore {
  private readonly api = inject(ApiService);

  private readonly _people = signal<DirectoryPerson[]>([]);
  private readonly _loaded = signal(false);

  readonly people = this._people.asReadonly();

  /** Everyone, shaped for `<ds-person-picker>` — post and department as the hint. */
  readonly options = computed<DsPerson[]>(() => this._people().map(toOption));
  /** Only the people the caller may assign — for responsible fields. */
  readonly assignableOptions = computed<DsPerson[]>(() =>
    this._people().filter((p) => p.assignable).map(toOption));

  /** The list per circle, so a caller reading it on every change-detection
   *  pass gets the same array back. A fresh one each time is a changed
   *  `[people]` input: NG0100 in dev, and the picker rebuilding its options on
   *  every pass in production. Dropped whenever the directory reloads. */
  private readonly inCircle = new Map<string, DsPerson[]>();
  private inCircleFor: DirectoryPerson[] = [];

  /** Everyone a task may be put on — for a task's responsible fields. */
  readonly taskAssignableOptions = computed<DsPerson[]>(() =>
    this._people().filter((p) => p.taskAssignable).map(toOption));

  /** `taskAssignableOptions` plus the people of the project the work sits in,
   *  for the few the structure doesn't place (server-side
   *  tasks.AssignableTask). Pass `PermissionService.assignableCircle`, which
   *  is empty unless the caller is in that circle themselves. */
  assignableIn(circle: readonly string[]): DsPerson[] {
    if (circle.length === 0) return this.taskAssignableOptions();
    const all = this._people();
    if (this.inCircleFor !== all) {
      this.inCircle.clear();
      this.inCircleFor = all;
    }
    const key = circle.join(',');
    let out = this.inCircle.get(key);
    if (!out) {
      out = all.filter((p) => p.taskAssignable || circle.includes(p.email.toLowerCase())).map(toOption);
      if (this.inCircle.size > 32) this.inCircle.clear();
      this.inCircle.set(key, out);
    }
    return out;
  }

  /** The chiefs of `emails`, in order, without duplicates and without
   *  anyone in `emails` — the reviewers to suggest for that work. */
  chiefsOf(emails: readonly string[]): DsPerson[] {
    const doing = new Set(emails.map((e) => e.toLowerCase()));
    const byEmail = new Map(this._people().map((p) => [p.email.toLowerCase(), p] as const));
    const out: DsPerson[] = [];
    for (const e of doing) {
      const chief = byEmail.get(e)?.chiefEmail?.toLowerCase();
      if (!chief || doing.has(chief) || out.some((o) => o.email.toLowerCase() === chief)) continue;
      const p = byEmail.get(chief);
      if (p) out.push(toOption(p));
    }
    return out;
  }

  /** Loads once per session. Subsequent calls are a no-op. */
  ensureLoaded(): Observable<DirectoryPerson[]> {
    if (this._loaded()) return of(this._people());
    return this.load();
  }

  load(): Observable<DirectoryPerson[]> {
    return this.api.get<DirectoryPerson[]>('/people').pipe(
      map((r) => (Array.isArray(r) ? r : [])),
      tap((people) => {
        this._people.set(people);
        this._loaded.set(true);
      })
    );
  }
}

function toOption(p: DirectoryPerson): DsPerson {
  const hint = [p.positionName, p.departmentName].filter(Boolean).join(' · ');
  return { email: p.email, name: p.name, hint: hint || undefined };
}
