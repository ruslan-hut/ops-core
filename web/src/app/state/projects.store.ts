import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, Subject, defer, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import {
  Project, ProjectConflicts, ProjectDecision, ProjectDetail, ProjectKind, ProjectLink, ProjectMap, ProjectMilestone, ProjectMode,
  ProjectRelation, ProjectRelationType, ProjectStatus, Task, Visibility
} from '../shared/models';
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
  direction?: string;
  mode?: ProjectMode;
  /** Only with mode `retiring` (422 retire_date_without_mode). */
  retireOn?: string;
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
  /** "" clears. */
  direction?: string;
  /** "" is the ordinary mode. Leaving `retiring` clears retireOn. */
  mode?: ProjectMode;
  retireOn?: string;
}

/** POST and PATCH of a milestone; on create title and date are required. */
export interface MilestonePayload {
  title?: string;
  date?: string;
  /** "" reopens it. */
  doneAt?: string;
  /** Replaces the tasks the caller can see; the hidden ones stay. */
  taskIds?: string[];
}

export interface CreateRelationPayload {
  from: string;
  to: string;
  type: ProjectRelationType;
  note: string;
  fromMilestoneId?: string;
  toMilestoneId?: string;
}

/** The pair is fixed: another pair is another relation. */
export interface PatchRelationPayload {
  type?: ProjectRelationType;
  note?: string;
  /** "" takes the milestone off. */
  fromMilestoneId?: string;
  toMilestoneId?: string;
}

export interface CreateDecisionPayload {
  title: string;
  date: string;
  text?: string;
  projectIds: string[];
  taskIds?: string[];
}

export interface PatchDecisionPayload extends Partial<CreateDecisionPayload> {
  /** true stamps the review, false takes it off. */
  reviewed?: boolean;
  /** "" puts the decision back in force. */
  supersededBy?: string;
}

@Injectable({ providedIn: 'root' })
export class ProjectsStore {
  private readonly api = inject(ApiService);

  private readonly _projects = signal<Project[]>([]);
  readonly projects = this._projects.asReadonly();
  private readonly removed = new Subject<string>();
  readonly removed$ = this.removed.asObservable();

  private readonly _map = signal<ProjectMap | null>(null);
  /** The project map, null until `loadMap` first succeeds. */
  readonly map = this._map.asReadonly();
  /** Number of the newest map request. 0 — nobody asked for the map yet, so
   *  events don't fetch it. */
  private mapRequest = 0;
  /** Answers to requests up to this one are dropped: a newer one has been
   *  applied, or the map was changed here since they were sent. */
  private mapSettled = 0;
  private mapPending = false;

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
        cur.some((x) => x.id === p.id) ? cur : [p, ...cur])),
      tap(() => this.refreshMap())
    );
  }

  patch(id: string, body: PatchProjectPayload): Observable<Project> {
    return this.api.patch<Project>(`/projects/${id}`, body).pipe(
      tap((p) => this._projects.update((cur) =>
        cur.map((x) => (x.id === id ? p : x)))),
      tap((p) => this.editMap((m) => ({
        ...m,
        projects: m.projects.map((x) => (x.id === id ? { ...p, summary: x.summary } : x)).filter((x) => x.status === 'active')
      })))
    );
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/projects/${id}`).pipe(
      tap(() => this.applyDeleted(id))
    );
  }

  // ── Map: milestones, relations, decisions ───────────────────────────

  loadMap(): Observable<ProjectMap> {
    return defer(() => {
      const request = ++this.mapRequest;
      this.mapPending = true;
      const settle = () => { if (request === this.mapRequest) this.mapPending = false; };
      return this.api.get<ProjectMap>('/projects/map').pipe(
        tap({
          next: (m) => {
            settle();
            if (request <= this.mapSettled) return;
            this.mapSettled = request;
            this._map.set(m);
            // The list learns the milestones' tasks here: events name none.
            const read = new Map(m.projects.map((p) => [p.id, p.milestones]));
            this._projects.update((cur) => cur.map((p) => (read.has(p.id) ? { ...p, milestones: read.get(p.id) } : p)));
          },
          error: settle
        })
      );
    });
  }

  /** Reads the map again if anyone has asked for it. */
  refreshMap(): void {
    if (this.mapRequest) this.loadMap().subscribe({ error: () => undefined });
  }

  /** What the server finds wrong with the map. Not kept: dates and tasks age it. */
  loadConflicts(): Observable<ProjectConflicts> {
    return this.api.get<ProjectConflicts>('/projects/conflicts');
  }

  addMilestone(projectId: string, body: MilestonePayload): Observable<ProjectMilestone> {
    return this.api.post<ProjectMilestone>(`/projects/${projectId}/milestones`, body).pipe(
      tap((m) => this.editMilestones(projectId, (ms) => upsert(ms, m))));
  }

  patchMilestone(projectId: string, id: string, body: MilestonePayload): Observable<ProjectMilestone> {
    return this.api.patch<ProjectMilestone>(`/projects/${projectId}/milestones/${id}`, body).pipe(
      tap((m) => this.editMilestones(projectId, (ms) => upsert(ms, m))));
  }

  deleteMilestone(projectId: string, id: string): Observable<void> {
    return this.api.delete<void>(`/projects/${projectId}/milestones/${id}`).pipe(tap(() => {
      this.editMilestones(projectId, (ms) => ms.filter((m) => m.id !== id));
      this.editMap((m) => ({
        ...m,
        relations: m.relations.map((r) => ({
          ...r,
          fromMilestoneId: r.fromMilestoneId === id ? undefined : r.fromMilestoneId,
          toMilestoneId: r.toMilestoneId === id ? undefined : r.toMilestoneId
        }))
      }));
    }));
  }

  addRelation(body: CreateRelationPayload): Observable<ProjectRelation> {
    return this.api.post<ProjectRelation>('/projects/relations', body).pipe(
      tap((r) => this.editMap((m) => ({ ...m, relations: upsert(m.relations, r) }))));
  }

  patchRelation(id: string, body: PatchRelationPayload): Observable<ProjectRelation> {
    return this.api.patch<ProjectRelation>(`/projects/relations/${id}`, body).pipe(
      tap((r) => this.editMap((m) => ({ ...m, relations: upsert(m.relations, r) }))));
  }

  deleteRelation(id: string): Observable<void> {
    return this.api.delete<void>(`/projects/relations/${id}`).pipe(
      tap(() => this.editMap((m) => ({ ...m, relations: m.relations.filter((r) => r.id !== id) }))));
  }

  addDecision(body: CreateDecisionPayload): Observable<ProjectDecision> {
    return this.api.post<ProjectDecision>('/projects/decisions', body).pipe(
      tap((d) => this.editMap((m) => ({ ...m, decisions: latestFirst(upsert(m.decisions, d)) }))));
  }

  patchDecision(id: string, body: PatchDecisionPayload): Observable<ProjectDecision> {
    return this.api.patch<ProjectDecision>(`/projects/decisions/${id}`, body).pipe(
      tap((d) => this.editMap((m) => ({ ...m, decisions: latestFirst(upsert(m.decisions, d)) }))));
  }

  /** The decisions it superseded are in force again. */
  deleteDecision(id: string): Observable<void> {
    return this.api.delete<void>(`/projects/decisions/${id}`).pipe(
      tap(() => this.editMap((m) => ({
        ...m,
        decisions: m.decisions.filter((d) => d.id !== id)
          .map((d) => (d.supersededBy === id ? { ...d, status: 'active' as const, supersededBy: undefined } : d))
      }))));
  }

  /** Applies a saved change to the map. A map request still on its way was made
   *  before the change, so it is made again. */
  private editMap(edit: (m: ProjectMap) => ProjectMap): void {
    this._map.update((m) => m && edit(m));
    this.mapSettled = this.mapRequest;
    if (this.mapPending) this.refreshMap();
  }

  private editMilestones(projectId: string, edit: (ms: ProjectMilestone[]) => ProjectMilestone[]): void {
    const apply = <P extends Project>(ps: P[]): P[] => ps.map((p) => (p.id === projectId
      ? { ...p, milestones: edit(p.milestones ?? []).sort((a, b) => a.date.localeCompare(b.date) || a.id.localeCompare(b.id)) }
      : p));
    this._projects.update(apply);
    this.editMap((m) => ({ ...m, projects: apply(m.projects) }));
  }

  // ── Realtime apply helpers — called by RealtimeService ──────────────

  applyCreated(p: Project): void {
    this._projects.update((cur) => {
      if (cur.some((x) => x.id === p.id)) return cur.map((x) => (x.id === p.id ? p : x));
      return [p, ...cur];
    });
    this.refreshMap();
  }

  /** An event goes to every reader alike, so its milestones name no tasks:
   *  the ones already known stay until the next read. */
  applyUpdated(p: Project): void {
    this._projects.update((cur) => {
      const had = cur.find((x) => x.id === p.id);
      if (!had) return [p, ...cur];
      const next = {
        ...p,
        milestones: p.milestones?.map((m) => {
          const known = had.milestones?.find((x) => x.id === m.id);
          return { ...m, taskIds: known?.taskIds, hiddenTasks: known?.hiddenTasks };
        })
      };
      return cur.map((x) => (x.id === p.id ? next : x));
    });
    this.refreshMap();
  }

  /** Also sent when a project closes to this person: its part of the map goes at
   *  once, without waiting for the new read. */
  applyDeleted(id: string): void {
    this.removed.next(id);
    this._projects.update((cur) => cur.filter((p) => p.id !== id));
    this._map.update((m) => m && {
      projects: m.projects.filter((p) => p.id !== id),
      relations: m.relations.filter((r) => r.from !== id && r.to !== id),
      decisions: m.decisions.filter((d) => !d.projectIds.includes(id))
    });
    this.mapSettled = this.mapRequest;
    this.refreshMap();
  }
}

function upsert<T extends { id: string }>(list: T[], item: T): T[] {
  return list.some((x) => x.id === item.id) ? list.map((x) => (x.id === item.id ? item : x)) : [...list, item];
}

/** The server's order of decisions. */
function latestFirst(ds: ProjectDecision[]): ProjectDecision[] {
  return [...ds].sort((a, b) => b.date.localeCompare(a.date) || b.createdAt.localeCompare(a.createdAt));
}
