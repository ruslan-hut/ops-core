import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** A raw sheet value tied (or not yet tied) to a real 1C position. */
export interface PositionRef {
  raw?: string;
  unitId?: string;
}

/** A raw sheet value tied (or not yet tied) to an OpsCore user. */
export interface EmployeeRef {
  raw?: string;
  email?: string;
}

export type CatalogKind = 'macro' | 'process' | 'subprocess';

/** One process_catalog node. The hierarchy is flat parent-pointer, same as
 *  the org tree — assemble on read. */
export interface CatalogNode {
  id: string;
  kind: CatalogKind;
  parentId?: string;
  /** Additional macro parents — the same process may sit in several macros. */
  extraParentIds?: string[];
  name: string;
  owner: PositionRef;
  order: number;
  source: 'import' | 'manual';
  createdAt: string;
  updatedAt: string;
  updatedBy?: string;
}

/** Every parent of a node: the primary plus extras, deduped. */
export function nodeParents(n: CatalogNode): string[] {
  const out = n.parentId ? [n.parentId] : [];
  for (const p of n.extraParentIds ?? []) {
    if (!out.includes(p)) out.push(p);
  }
  return out;
}

export interface CatalogNodeCreate {
  kind: CatalogKind;
  parentId?: string;
  name: string;
  owner?: PositionRef;
  order?: number;
}

export interface CatalogNodePatch {
  name?: string;
  owner?: PositionRef;
  order?: number;
  /** Processes only: replaces the macro set (first id becomes primary). */
  parentIds?: string[];
}

/** Whether a node's owner is present but unresolved — the red-flag state. */
export function ownerUnlinked(ref: PositionRef | undefined): boolean {
  return !!ref?.raw && !ref.unitId;
}

@Injectable({ providedIn: 'root' })
export class ProcessCatalogStore {
  private readonly api = inject(ApiService);

  private readonly _nodes = signal<CatalogNode[]>([]);
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);
  private loaded = false;

  readonly nodes = this._nodes.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  readonly byId = computed(() => {
    const m = new Map<string, CatalogNode>();
    for (const n of this._nodes()) m.set(n.id, n);
    return m;
  });

  readonly macros = computed(() => this._nodes().filter((n) => n.kind === 'macro'));
  readonly processes = computed(() => this._nodes().filter((n) => n.kind === 'process'));

  childrenOf(parentId: string): CatalogNode[] {
    return this._nodes().filter(
      (n) => n.parentId === parentId || n.extraParentIds?.includes(parentId)
    );
  }

  /** Options for a process dropdown, optionally scoped to one macro. Shared
   *  processes appear under every macro they belong to. */
  processOptions(macroId?: string): CatalogNode[] {
    const procs = this.processes();
    return macroId
      ? procs.filter((p) => p.parentId === macroId || p.extraParentIds?.includes(macroId))
      : procs;
  }

  /** Subprocesses of a process — shared subprocesses appear under every
   *  process they belong to, primary or extra. */
  subprocessOptions(processId: string): CatalogNode[] {
    if (!processId) return [];
    return this._nodes().filter(
      (n) => n.kind === 'subprocess' &&
        (n.parentId === processId || n.extraParentIds?.includes(processId))
    );
  }

  readonly unlinkedOwnerCount = computed(
    () => this._nodes().filter((n) => ownerUnlinked(n.owner)).length
  );

  load(force = false): Observable<{ nodes: CatalogNode[] }> {
    this._loading.set(true);
    if (force) this.loaded = false;
    const req = this.api.get<{ nodes: CatalogNode[] }>('/responsibility/catalog').pipe(
      tap({
        next: (r) => {
          this._nodes.set(r.nodes ?? []);
          this._loading.set(false);
          this._error.set(null);
          this.loaded = true;
        },
        error: () => {
          this._loading.set(false);
          this._error.set('load_failed');
        },
      })
    );
    return req;
  }

  ensureLoaded(): void {
    if (!this.loaded && !this._loading()) this.load().subscribe({ error: () => {} });
  }

  /** Realtime `responsibility.changed` → refetch; imports rewrite too much
   *  of the tree for a per-row patch to be worth modelling. */
  reload(): void {
    this.load(true).subscribe({ error: () => {} });
  }

  create(req: CatalogNodeCreate): Observable<CatalogNode> {
    return this.api.post<CatalogNode>('/responsibility/catalog', req).pipe(
      tap((n) => this._nodes.update((list) => [...list, n]))
    );
  }

  patch(id: string, req: CatalogNodePatch): Observable<CatalogNode> {
    return this.api.patch<CatalogNode>(`/responsibility/catalog/${id}`, req).pipe(
      tap((n) => this._nodes.update((list) => list.map((x) => (x.id === id ? n : x))))
    );
  }

  remove(id: string): Observable<void> {
    return this.api.delete<void>(`/responsibility/catalog/${id}`).pipe(
      tap(() => this._nodes.update((list) => list.filter((x) => x.id !== id)))
    );
  }
}
