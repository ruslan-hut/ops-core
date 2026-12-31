import { Injectable, inject, signal } from '@angular/core';
import { Observable, map, tap } from 'rxjs';

import { ApiService } from '../core/api.service';
import { taskRefFromQuery } from '../shared/task-ref';

/** Mirrors api/internal/onecaudit/model.go. */
export type AuditStatus =
  | 'queued' | 'studying' | 'plan_review' | 'checking' | 'conclusions_review' | 'accepted' | 'dropped';
export type CheckStatus = 'proposed' | 'approved' | 'rejected' | 'done';
export type Verdict = 'logic_error' | 'user_error' | 'design_conflict' | 'dead_code' | 'undetermined';
export type RunOutcome = 'ok' | 'limit' | 'error';

/** The stages that take a report; 5 is the checks. */
export const REPORT_STAGES = [0, 1, 2, 3, 4, 6] as const;
export const VERDICTS: readonly Verdict[] = ['logic_error', 'user_error', 'design_conflict', 'dead_code', 'undetermined'];

/** Metadata types that may be put in the queue (onecaudit.AuditTypes). */
export const AUDIT_TYPES = [
  'Document', 'Catalog', 'InformationRegister', 'AccumulationRegister',
  'ChartOfCharacteristicTypes', 'BusinessProcess', 'Task', 'DataProcessor',
] as const;

export interface AuditObject {
  id: string;
  key: string;
  metaType: string;
  metaName: string;
  status: AuditStatus;
  priority: number;
  origin: { kind: 'owner' | 'found'; fromObject?: string; reason?: string };
  stagesDone: number[];
  taskIds: string[];
  acceptance?: { state: 'pending' | 'accepted' | 'returned'; version?: number; by?: string; at?: string; comment?: string };
  /** Set while the owner has it off the queue; from is the status it goes back to. */
  drop?: { reason: string; by: string; at: string; from: AuditStatus };
  createdAt: string;
  createdBy: string;
  updatedAt: string;
}

export interface QueueRow extends AuditObject {
  checks: Partial<Record<CheckStatus, number>>;
}

export interface NextStep {
  kind: string;
  objectId?: string;
  object?: string;
  checkId?: string;
}

export interface AuditReport {
  id: string;
  objectId: string;
  stage: number;
  version: number;
  markdown?: string;
  by: string;
  byRole: 'agent' | 'owner';
  runId?: string;
  at: string;
}

export interface AuditComment {
  id: string;
  by: string;
  byRole: 'agent' | 'owner';
  at: string;
  text: string;
}

export interface AuditCheck {
  id: string;
  objectId: string;
  n: number;
  hypothesis: string;
  rationale?: string;
  agentPriority?: number;
  ownerPriority?: number;
  status: CheckStatus;
  decidedBy?: string;
  decidedAt?: string;
  verdict?: Verdict;
  conclusion?: string;
  taskId?: string;
  verdictAt?: string;
  comments: AuditComment[];
  proposedAt: string;
}

export interface AuditRun {
  id: string;
  at: string;
  objectId?: string;
  checkId?: string;
  step: string;
  model?: string;
  tokensIn: number;
  tokensOut: number;
  costUsd: number;
  durationMs: number;
  outcome: RunOutcome;
  note?: string;
  created: string[];
}

export interface AuditCard {
  object: AuditObject;
  reports: AuditReport[];
  versions: AuditReport[];
  checks: AuditCheck[];
  runs: AuditRun[];
}

/** Names come in batches of at most this many references. */
const RESOLVE_BATCH = 500;

/**
 * The «Аудит 1С» section's data, read per screen, and the names 1C has for
 * the references in it. Names are asked for once per session; a reference
 * the server could not name stays a UUID on screen.
 */
@Injectable({ providedIn: 'root' })
export class OneCAuditStore {
  private readonly api = inject(ApiService);

  /** Reference (Type:uuid) → name; grows as screens ask. */
  readonly names = signal<ReadonlyMap<string, string>>(new Map());
  /** False once the server said no resolver is set up. */
  readonly resolverConfigured = signal(true);
  private readonly asked = new Set<string>();
  /** The last object the server said changed (onec_audit.changed); screens
   *  showing it read it again. */
  readonly changed = signal<{ id: string; seq: number } | null>(null);
  private changes = 0;

  applyChanged(id: string): void {
    this.changed.set({ id, seq: ++this.changes });
  }

  queue(): Observable<{ objects: QueueRow[]; next: NextStep }> {
    return this.api.get('/onec-audit/objects');
  }

  findTasks(query: string): Observable<{ id: string; title: string }[]> {
    const ref = taskRefFromQuery(query);
    if (ref) {
      return this.api.get<{ tasks: { id: string; title: string }[] }>(`/tasks/resolve/${encodeURIComponent(ref)}`)
        .pipe(map(r => r.tasks ?? []));
    }
    return this.api.get<{ id: string; title: string }[]>('/tasks', { view: 'summary', search: query, limit: '20' });
  }

  card(id: string): Observable<AuditCard> {
    return this.api.get(`/onec-audit/objects/${encodeURIComponent(id)}`);
  }

  stageVersions(id: string, stage: number): Observable<AuditReport[]> {
    return this.api.get<{ reports: AuditReport[] }>(`/onec-audit/objects/${encodeURIComponent(id)}/reports/${stage}`)
      .pipe(map((r) => r.reports));
  }

  enqueue(body: { type: string; name: string; reason?: string; priority?: number }): Observable<{ object: AuditObject; created: boolean; dropped: boolean }> {
    return this.api.post('/onec-audit/objects', body);
  }

  patch(id: string, body: { priority?: number; taskIds?: string[] }): Observable<AuditObject> {
    return this.api.patch<{ object: AuditObject }>(`/onec-audit/objects/${encodeURIComponent(id)}`, body)
      .pipe(map((r) => r.object));
  }

  drop(id: string, reason: string): Observable<AuditObject> {
    return this.api.post<{ object: AuditObject }>(`/onec-audit/objects/${encodeURIComponent(id)}/drop`, { reason })
      .pipe(map((r) => r.object));
  }

  restore(id: string): Observable<AuditObject> {
    return this.api.post<{ object: AuditObject }>(`/onec-audit/objects/${encodeURIComponent(id)}/restore`, {})
      .pipe(map((r) => r.object));
  }

  decide(checkId: string, body: { status?: 'approved' | 'rejected'; priority?: number }): Observable<{ check: AuditCheck; object: AuditObject }> {
    return this.api.post(`/onec-audit/checks/${encodeURIComponent(checkId)}/decision`, body);
  }

  comment(checkId: string, text: string): Observable<AuditCheck> {
    return this.api.post<{ check: AuditCheck }>(`/onec-audit/checks/${encodeURIComponent(checkId)}/comments`, { text })
      .pipe(map((r) => r.check));
  }

  accept(id: string, accept: boolean, comment: string, version: number): Observable<AuditObject> {
    return this.api.post<{ object: AuditObject }>(`/onec-audit/objects/${encodeURIComponent(id)}/acceptance`, { accept, comment, version })
      .pipe(map((r) => r.object));
  }

  /** Asks for the names of the references not asked for yet. */
  resolve(refs: readonly string[]): void {
    const fresh = refs.filter((r) => !this.asked.has(r));
    if (fresh.length === 0 || !this.resolverConfigured()) return;
    fresh.forEach((r) => this.asked.add(r));
    for (let i = 0; i < fresh.length; i += RESOLVE_BATCH) {
      const batch = fresh.slice(i, i + RESOLVE_BATCH);
      this.api.post<{ names: Record<string, string>; configured: boolean; degraded: boolean }>('/onec-audit/resolve', { refs: batch })
        .pipe(tap((r) => {
          this.resolverConfigured.set(r.configured);
          // A failed call is asked again on the next screen.
          if (r.degraded) batch.filter((ref) => !(ref in r.names)).forEach((ref) => this.asked.delete(ref));
        }))
        .subscribe({
          next: (r) => {
            const keys = Object.keys(r.names);
            if (keys.length === 0) return;
            this.names.update((m) => {
              const next = new Map(m);
              keys.forEach((k) => next.set(k, r.names[k]));
              return next;
            });
          },
          error: () => batch.forEach((ref) => this.asked.delete(ref)),
        });
    }
  }
}
