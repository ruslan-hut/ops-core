import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** One entry of the server's model allow-list. Prices are USD per million
 *  tokens, used for the admin cost estimate. */
export interface AiModel {
  id: string;
  label: string;
  inputPerMTok: number;
  outputPerMTok: number;
}

/** What any signed-in client needs: whether to offer AI actions at all. */
export interface AiStatus {
  enabled: boolean;
  defaultModel: string;
  models: AiModel[];
}

export interface AiModelStats {
  model: string;
  calls: number;
  errors: number;
  inputTokens: number;
  outputTokens: number;
  costUsd: number;
}

export interface AiUsageEntry {
  at: string;
  actor: string;
  feature: string;
  ref?: string;
  model: string;
  inputTokens: number;
  outputTokens: number;
  costUsd: number;
  durationMs: number;
  error?: string;
}

/** Admin view. The API key is never returned — only whether one is set
 *  and its last four characters. */
export interface AiAdminView {
  enabled: boolean;
  keyConfigured: boolean;
  keyHint?: string;
  keySetAt?: string;
  keySetBy?: string;
  defaultModel: string;
  models: AiModel[];
  hourlyLimit: number;
  stats: {
    since: string;
    byModel: AiModelStats[];
    window: AiModelStats;
    allTime: AiModelStats;
    recent: AiUsageEntry[];
  };
}

/** A draft for the unpack form. Checkpoint dates are YYYY-MM-DD. */
export interface UnpackSuggestion {
  why: string;
  successCriteria: string;
  howTo: string;
  resources: string;
  reportTo: string;
  checkpoints: { date: string; what: string }[];
}

export interface AiCallCost {
  model: string;
  inputTokens: number;
  outputTokens: number;
  costUsd: number;
}

/**
 * Client side of the AI assistant. Status is loaded once per session and
 * drives whether AI buttons render; every model call goes through the
 * server, which holds the key.
 */
@Injectable({ providedIn: 'root' })
export class AiStore {
  private readonly api = inject(ApiService);

  private readonly _status = signal<AiStatus | null>(null);
  readonly status = this._status.asReadonly();
  private statusRequested = false;

  /** Fetch the status once; later calls are no-ops. A failure leaves AI
   *  hidden, which is the right degrade for an optional helper. */
  ensureStatus(): void {
    if (this.statusRequested) return;
    this.statusRequested = true;
    this.api.get<AiStatus>('/ai/status').subscribe({
      next: (s) => this._status.set(s),
      error: () => { this.statusRequested = false; },
    });
  }

  suggestUnpack(taskId: string, model: string): Observable<{ suggestion: UnpackSuggestion } & AiCallCost> {
    return this.api.post<{ suggestion: UnpackSuggestion } & AiCallCost>(
      `/tasks/${taskId}/unpack/suggest`, { model });
  }

  // ── Admin ──────────────────────────────────────────────────────

  private readonly _admin = signal<AiAdminView | null>(null);
  readonly admin = this._admin.asReadonly();

  loadAdmin(): Observable<AiAdminView> {
    return this.api.get<AiAdminView>('/admin/ai').pipe(tap((v) => this.applyAdmin(v)));
  }

  patchAdmin(body: { enabled?: boolean; defaultModel?: string; hourlyLimit?: number }): Observable<AiAdminView> {
    return this.api.patch<AiAdminView>('/admin/ai', body).pipe(tap((v) => this.applyAdmin(v)));
  }

  /** An empty key removes it (and switches the module off). */
  setKey(apiKey: string): Observable<AiAdminView> {
    return this.api.put<AiAdminView>('/admin/ai/key', { apiKey }).pipe(tap((v) => this.applyAdmin(v)));
  }

  testKey(): Observable<{ ok: boolean; model: string; latencyMs: number; costUsd: number }> {
    return this.api.post<{ ok: boolean; model: string; latencyMs: number; costUsd: number }>('/admin/ai/test', {});
  }

  /** Keep the session's status in step with what the admin just changed,
   *  so the unpack button appears or disappears without a reload. */
  private applyAdmin(v: AiAdminView): void {
    this._admin.set(v);
    this._status.set({ enabled: v.enabled && v.keyConfigured, defaultModel: v.defaultModel, models: v.models });
  }
}
