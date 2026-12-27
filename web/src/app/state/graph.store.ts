import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, map, tap } from 'rxjs';

import { ApiService } from '../core/api.service';
import {
  GraphConcept, GraphCorrections, GraphDefect, GraphDetach, GraphDirection, GraphEdge, GraphEnvelope,
  GraphHistoryRow, GraphImportResult, GraphMap, GraphMapBy, GraphMeta, GraphNodeResponse, GraphPlan
} from '../shared/models';

/**
 * The knowledge-graph store: the node the explorer is looking at (card +
 * neighborhood), the search envelope, the overview, and the writes an
 * editor makes from the drawer. Reads are envelopes straight from the
 * access methods; writes go through /graph/* and the server broadcasts
 * `graph.changed`, on which RealtimeService calls invalidate() so the
 * current node refetches.
 */
@Injectable({ providedIn: 'root' })
export class GraphStore {
  private readonly api = inject(ApiService);

  private readonly _node = signal<GraphNodeResponse | null>(null);
  private readonly _nodeKey = signal('');
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);
  private readonly _overview = signal<GraphEnvelope | null>(null);
  private readonly _edges = signal<GraphEdge[]>([]);
  private readonly _defects = signal<GraphDefect[]>([]);
  private readonly _history = signal<GraphHistoryRow[]>([]);
  private readonly _meta = signal<GraphMeta | null>(null);
  private readonly _version = signal(0);
  private readonly _map = signal<GraphMap | null>(null);
  private readonly _mapLoading = signal(false);
  private readonly _mapError = signal<string | null>(null);

  readonly node = this._node.asReadonly();
  readonly nodeKey = this._nodeKey.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();
  readonly overview = this._overview.asReadonly();
  readonly edges = this._edges.asReadonly();
  readonly defects = this._defects.asReadonly();
  readonly history = this._history.asReadonly();
  readonly meta = this._meta.asReadonly();
  /** Bumped on every graph.changed; components refetch what they show. */
  readonly version = this._version.asReadonly();
  /** The whole-graph map for the grouping last asked for (GET /graph/map). */
  readonly map = this._map.asReadonly();
  readonly mapLoading = this._mapLoading.asReadonly();
  readonly mapError = this._mapError.asReadonly();

  readonly card = computed(() => this._node()?.card ?? null);
  readonly neighborhood = computed(() => this._node()?.neighborhood ?? null);

  /** Maps already fetched, per grouping + defects; dropped on graph.changed. */
  private readonly mapCache = new Map<string, GraphMap>();
  private mapWant: { by: GraphMapBy; defects: boolean } | null = null;

  /** Loads the map for a grouping. A grouping seen before switches back
   *  instantly from the cache; the server's ETag makes a refetch cheap. */
  loadMap(by: GraphMapBy, defects = false): void {
    const key = `${by}|${defects}`;
    this.mapWant = { by, defects };
    const cached = this.mapCache.get(key);
    if (cached) {
      this._map.set(cached);
      this._mapError.set(null);
      return;
    }
    this._mapLoading.set(true);
    this._mapError.set(null);
    this.api.get<GraphMap>('/graph/map', { by, defects: defects ? '1' : undefined }).subscribe({
      next: (m) => {
        const norm: GraphMap = { ...m, clusters: m.clusters ?? [], nodes: m.nodes ?? [], edges: m.edges ?? [], rels: m.rels ?? [], classes: m.classes ?? [] };
        this.mapCache.set(key, norm);
        // A slower answer for a grouping the reader already left is cached, not shown.
        if (this.mapWant?.by === by && this.mapWant.defects === defects) {
          this._map.set(norm);
          this._mapLoading.set(false);
        }
      },
      error: (err) => {
        if (this.mapWant?.by === by && this.mapWant.defects === defects) {
          this._mapLoading.set(false);
          this._mapError.set(err?.error?.code ?? 'load_failed');
        }
      },
    });
  }

  /** Neighborhood options the explorer last asked with (kept for refetch). */
  private lastOpts: { hops: number; types?: string; classes?: string } = { hops: 1 };

  loadNode(key: string, opts: { hops?: number; types?: string; classes?: string } = {}): Observable<GraphNodeResponse> {
    this._nodeKey.set(key);
    this._loading.set(true);
    this._error.set(null);
    this.lastOpts = { hops: opts.hops ?? this.lastOpts.hops, types: opts.types, classes: opts.classes };
    return this.api.get<GraphNodeResponse>(`/graph/node/${encodeURIComponent(key)}`, {
      hops: String(this.lastOpts.hops),
      types: this.lastOpts.types,
      classes: this.lastOpts.classes,
    }).pipe(tap({
      next: (r) => { this._node.set(r); this._loading.set(false); },
      error: (err) => { this._loading.set(false); this._node.set(null); this._error.set(err?.error?.code ?? 'load_failed'); },
    }));
  }

  reloadNode(): void {
    const key = this._nodeKey();
    if (!key) return;
    this.loadNode(key, this.lastOpts).subscribe({ error: () => {} });
  }

  clearNode(): void {
    this._nodeKey.set('');
    this._node.set(null);
    this._error.set(null);
  }

  search(q: string, type?: string): Observable<GraphEnvelope> {
    return this.api.get<GraphEnvelope>('/graph/search', { q, type });
  }

  loadOverview(): Observable<GraphEnvelope> {
    return this.api.get<GraphEnvelope>('/graph/overview').pipe(tap((e) => this._overview.set(e)));
  }

  loadMeta(): Observable<GraphMeta> {
    return this.api.get<GraphMeta>('/graph/import/last').pipe(tap({
      next: (m) => this._meta.set(m),
      error: () => this._meta.set(null),
    }));
  }

  loadEdges(key: string): Observable<{ edges: GraphEdge[] }> {
    return this.api.get<{ edges: GraphEdge[] }>('/graph/edges', { key }).pipe(tap((r) => this._edges.set(r.edges ?? [])));
  }

  loadDefects(node: string): Observable<{ defects: GraphDefect[] }> {
    return this.api.get<{ defects: GraphDefect[] }>('/graph/defects', { node }).pipe(tap((r) => this._defects.set(r.defects ?? [])));
  }

  loadHistory(key: string): Observable<{ history: GraphHistoryRow[]; total: number }> {
    return this.api.get<{ history: GraphHistoryRow[]; total: number }>('/graph/history', { key, limit: '50' })
      .pipe(tap((r) => this._history.set(r.history ?? [])));
  }

  // --- writes (graph_editor) ------------------------------------------

  createEdge(body: { r: string; from: string; to: string; class?: string; origin?: string; why?: string; evidence?: string }): Observable<GraphEdge> {
    return this.api.post<GraphEdge>('/graph/edges', body);
  }

  patchEdge(id: string, body: { class?: string; why?: string; origin?: string }): Observable<GraphEdge> {
    return this.api.patch<GraphEdge>(`/graph/edges/${id}`, body);
  }

  deleteEdge(id: string): Observable<void> {
    return this.api.delete<void>(`/graph/edges/${id}`);
  }

  confirmEdge(id: string, evidence?: string): Observable<GraphEdge> {
    return this.api.post<GraphEdge>(`/graph/edges/${id}/confirm`, { evidence: evidence ?? '' });
  }

  rejectEdge(id: string): Observable<void> {
    return this.api.post<void>(`/graph/edges/${id}/reject`, {});
  }

  createConcept(body: { name: string; kind?: string; aliases?: string[] }): Observable<GraphConcept> {
    return this.api.post<GraphConcept>('/graph/concepts', body);
  }

  createDirection(body: { name: string }): Observable<GraphDirection> {
    return this.api.post<GraphDirection>('/graph/directions', body);
  }

  createDefect(body: { key: string; object: string; text: string; effect: string; processes?: string[] }): Observable<GraphDefect> {
    return this.api.post<GraphDefect>('/graph/defects', body);
  }

  patchDefect(id: string, body: { status?: string; resolution?: string; text?: string; effect?: string }): Observable<GraphDefect> {
    return this.api.patch<GraphDefect>(`/graph/defects/${id}`, body);
  }

  patchNode(key: string, body: Record<string, unknown>): Observable<unknown> {
    return this.api.patch<unknown>(`/graph/node/${encodeURIComponent(key)}`, body);
  }

  // --- import ---------------------------------------------------------

  previewFile(file: File): Observable<GraphPlan> {
    const form = new FormData();
    form.append('file', file, file.name);
    return this.api.postForm<GraphPlan>('/graph/import/preview', form).pipe(map(normalizePlan));
  }

  previewDrive(): Observable<GraphPlan> {
    return this.api.post<GraphPlan>('/graph/import/preview', { source: 'drive' }).pipe(map(normalizePlan));
  }

  replan(sessionId: string, corrections: GraphCorrections): Observable<GraphPlan> {
    return this.api.post<GraphPlan>('/graph/import/preview', { sessionId, corrections }).pipe(map(normalizePlan));
  }

  commit(body: {
    sessionId: string; mode: string; overwrite: string[]; deleteMissing: boolean; corrections: GraphCorrections;
    dropRows: string[]; detach: GraphDetach[];
  }): Observable<GraphImportResult> {
    return this.api.post<GraphImportResult>('/graph/import/commit', body);
  }

  /** Called by RealtimeService on graph.changed. */
  invalidate(): void {
    this._version.update((v) => v + 1);
    this.reloadNode();
    if (this._overview()) this.loadOverview().subscribe({ error: () => {} });
    this.mapCache.clear();
    if (this.mapWant && this._map()) this.loadMap(this.mapWant.by, this.mapWant.defects);
  }
}

/** Empty lists may arrive as null (Go nil slices); the review screen reads
 *  .length on them, so they become [] here, once. */
function normalizePlan(p: GraphPlan): GraphPlan {
  const kinds: GraphPlan['kinds'] = {};
  for (const [k, kp] of Object.entries(p.kinds ?? {})) {
    kinds[k] = { ...kp, items: kp.items ?? [] };
  }
  return {
    ...p, kinds, consistency: p.consistency ?? [], unmatched: p.unmatched ?? [],
    remembered: p.remembered ?? [], sheetDuplicates: p.sheetDuplicates ?? [], emptySubprocesses: p.emptySubprocesses ?? [],
  };
}
