import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Project, ProjectDetail, ProjectKind, ProjectLink, ProjectStatus, Task, Visibility } from '../shared/models';
import { TaskPage, TaskPageState } from '../shared/paged-tasks';

/** Payload for POST /projects. Server defaults status=active, so the
 *  caller doesn't need to send it. */
export interface CreateProjectPayload {
  name: string;
  /** Required, unique regardless of case, immutable after create. */
  slug: string;
  /** Server default: initiative. A product must not carry startDate,
   *  endDate, successCriteria, kpiBonus, targetMetrics or parentId
   *  (422 not_for_product). */
  kind?: ProjectKind;
  /** Initiatives only — id of an existing product. */
  parentId?: string;
  links?: ProjectLink[];
  description?: string;
  why?: string;
  successCriteria?: string;
  responsible?: { email: string; name: string }[];
  participants?: { email: string; name: string }[];
  tags?: string[];
  kpiBonus?: number;
  targetMetrics?: { name: string; value: number; unit: string }[];
  priority?: string;
  /** Colour mark every task in the project wears (one of `LABEL_COLORS`);
   *  omit or "" for unmarked. */
  color?: string;
  processMacro?: string;
  processName?: string;
  startDate?: string;
  endDate?: string;
  department?: string;
  /** Department (admins and chiefs); omit for the default — the first
   *  responsible's unit, else the author's. */
  ownerUnitId?: string;
  visibility?: Visibility;
  restricted?: boolean;
}

/** Patch shape for PATCH /projects/:id. Pointer-semantics on the
 *  string fields are emulated by omitting vs. sending empty string
 *  (server treats empty as "clear"). */
export interface PatchProjectPayload {
  name?: string;
  /** Switching to product clears the initiative-only fields server-side
   *  (and turns completed into active); a product with initiatives can't
   *  become an initiative (422 product_has_initiatives). */
  kind?: ProjectKind;
  /** "" detaches the initiative from its product. */
  parentId?: string;
  /** Full replacement; [] clears. */
  links?: ProjectLink[];
  description?: string;
  why?: string;
  successCriteria?: string;
  responsible?: { email: string; name: string }[];
  participants?: { email: string; name: string }[];
  tags?: string[];
  kpiBonus?: number;
  // Pass [] to clear all targets; pass a list to replace. Omitting the
  // key on patch is a no-op. Blank-name entries are dropped server-side.
  targetMetrics?: { name: string; value: number; unit: string }[];
  priority?: string;
  /** Colour mark (one of `LABEL_COLORS`); "" clears it. */
  color?: string;
  processMacro?: string;
  processName?: string;
  startDate?: string;
  endDate?: string;
  status?: ProjectStatus;
  department?: string;
  ownerUnitId?: string;
  /** Creator or admin only. */
  visibility?: Visibility;
  /** Creator or admin only. Refused (people_outside_project) while a live task
   *  names someone outside the circle. */
  restricted?: boolean;
}

@Injectable({ providedIn: 'root' })
export class ProjectsStore {
  private readonly api = inject(ApiService);

  private readonly _projects = signal<Project[]>([]);
  readonly projects = this._projects.asReadonly();

  /** O(1) lookup of the active subset (excludes archived). Used by
   *  the task-create form's project picker — archived projects stay
   *  pickable too in the full list, but the picker only shows active
   *  by default so a user doesn't accidentally re-anchor work to a
   *  dead container. */
  readonly active = computed(() =>
    this._projects().filter((p) => p.status !== 'archived')
  );

  /** Products that can take a new initiative — the parent picker. */
  readonly activeProducts = computed(() =>
    this._projects().filter((p) => p.kind === 'product' && p.status === 'active')
  );

  load(withProgress = false): Observable<(Project & { completionPct?: number })[]> {
    return this.api.get<(Project & { completionPct?: number })[]>(withProgress ? '/projects?progress=1' : '/projects').pipe(
      tap((ps) => this._projects.set(Array.isArray(ps) ? ps : []))
    );
  }

  byId(id: string): Project | undefined {
    return this._projects().find((p) => p.id === id);
  }

  get(id: string): Observable<ProjectDetail> {
    // Detail is not cached locally — every visit to /projects/:id
    // refetches so the counts (which the kanban can change out-of-band)
    // stay current.
    return this.api.get<ProjectDetail>(`/projects/${id}`);
  }

  /** One page of the project's tasks the caller may read, active or closed. */
  tasksPage(id: string, state: TaskPageState, offset: number, limit: number): Observable<TaskPage<Task>> {
    return this.api.get<TaskPage<Task>>(`/projects/${encodeURIComponent(id)}/tasks`,
      { state, offset: String(offset), limit: String(limit) });
  }

  create(payload: CreateProjectPayload): Observable<Project> {
    return this.api.post<Project>('/projects', payload).pipe(
      tap((p) => this._projects.update((cur) =>
        cur.some((x) => x.id === p.id) ? cur : [p, ...cur]))
    );
  }

  patch(id: string, body: PatchProjectPayload): Observable<Project> {
    return this.api.patch<Project>(`/projects/${id}`, body).pipe(
      tap((p) => this._projects.update((cur) =>
        cur.map((x) => (x.id === id ? p : x))))
    );
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/projects/${id}`).pipe(
      tap(() => this._projects.update((cur) => cur.filter((p) => p.id !== id)))
    );
  }

  // ── Realtime apply helpers — called by RealtimeService ──────────────

  applyCreated(p: Project): void {
    this._projects.update((cur) => {
      if (cur.some((x) => x.id === p.id)) return cur.map((x) => (x.id === p.id ? p : x));
      return [p, ...cur];
    });
  }

  applyUpdated(p: Project): void {
    this._projects.update((cur) => {
      if (!cur.some((x) => x.id === p.id)) return [p, ...cur];
      return cur.map((x) => (x.id === p.id ? p : x));
    });
  }

  applyDeleted(id: string): void {
    this._projects.update((cur) => cur.filter((p) => p.id !== id));
  }
}
