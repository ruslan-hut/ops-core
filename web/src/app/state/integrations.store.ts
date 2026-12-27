import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** Runtime integration settings. The 1C API key is never returned by any
 *  read — `onecKeyConfigured` is all the server will say about it. */
/** One model of the AI module's allow-list. */
export interface AiModelOption { id: string; label: string; }

/** Bot-guide runtime settings. The guide has no key of its own: it runs on
 *  the AI module's key, so `aiReady` (AI switched on with a key) is needed
 *  on top of `enabled`. `model` empty = follow the AI module's default. */
export interface GuideSettings {
  enabled: boolean;
  aiReady: boolean;
  model: string;
  models: AiModelOption[];
  maxTurns: number;
  maxIterations: number;
  timeoutSec: number;
  /** An admin override of the Мозок instruction is active. */
  promptCustom: boolean;
  promptSetAt?: string;
  promptSetBy?: string;
}

/** The instruction editor's read. `text` is what the guide uses now;
 *  `fileText` is the version shipped with the deploy. */
export interface GuidePrompt {
  source: 'custom' | 'file' | 'none';
  text: string;
  fileText: string;
  setAt?: string;
  setBy?: string;
  maxBytes: number;
  mounted: boolean;
}

export type GuidePatch = Partial<Pick<GuideSettings, 'enabled' | 'model' | 'maxTurns' | 'maxIterations' | 'timeoutSec'>>;

/** One entry of the instruction's history. `text` is present only when a
 *  single version is fetched; a `reverted` entry never has one. */
export interface PromptVersion {
  id: string;
  at: string;
  by: string;
  action: 'saved' | 'reverted';
  bytes: number;
  note?: string;
  restoredFrom?: string;
  text?: string;
}

export interface IntegrationSettings {
  onecWelcomeMail: boolean;
  guide: GuideSettings;
  onecKeyConfigured: boolean;
  onecKeyRotatedAt?: string;
  onecKeyRotatedBy?: string;
  /** The office PCs' cleanup reports key — same contract as the 1C key. */
  workstationKeyConfigured?: boolean;
  workstationKeyRotatedAt?: string;
  workstationKeyRotatedBy?: string;
  onecAuditRunnerKeyConfigured?: boolean;
  onecAuditRunnerKeyRotatedAt?: string;
  onecAuditRunnerKeyRotatedBy?: string;
  onecAuditRunnerEmail?: string;
  updatedAt?: string;
  updatedBy?: string;
}

/** One broken reference found while building the org tree. `kind` mirrors
 *  the Go ProblemKind values and the `orgtree.*` log keys. */
export interface OrgProblem {
  kind:
    | 'dangling_parent'
    | 'self_parent'
    | 'cycle'
    | 'depth_exceeded'
    | 'unknown_position'
    | 'unknown_employee'
    | 'unassigned_employee'
    | 'headless_unit'
    | 'vacant_chief_position'
    | 'multiple_chief_positions'
    /** Not a tree problem: 1C sent no first name or no surname, so the
     *  display name can't be put in "Ім'я Прізвище" order. Folded in from
     *  `OnecHealth.unnamedEmployees` so it lists with the rest. */
    | 'employee_unnamed';
  /** The offending 1C Ref_Key. Kept because an operator fixing the push
   *  searches 1C by it — but it is a GUID, so the screen shows `refName`
   *  whenever the server could resolve one. */
  ref: string;
  refName?: string;
  /** The second key involved, when the problem is about a pair. */
  relatedRef?: string;
  relatedRefName?: string;
  /** Server-side prose, for the log. The screen phrases the row from
   *  `kind` instead — `detail` is English only. */
  detail?: string;
}

export interface EntityHealth {
  count: number;
  lastWrite?: string;
  ageHours?: number;
  stale: boolean;
}

export interface OnecHealth {
  treeBuiltAt?: string;
  units: EntityHealth;
  activeUnits: number;
  employees: EntityHealth;
  assignments: EntityHealth;
  problems: OrgProblem[];
  problemsByKind: Record<string, number>;
  /** People 1C sent without a first name or a surname (departed excluded). */
  unnamedEmployees?: { ref: string; email?: string; name: string }[];
}

export interface SyncRun {
  id: string;
  entity: 'units' | 'employees' | 'assignments';
  op: 'upsert' | 'delete';
  at: string;
  sourceIp?: string;
  rows: number;
  dryRun?: boolean;
  durMs: number;
  created: number;
  updated: number;
  retired?: number;
  skipped?: number;
  mailed?: number;
  reasons?: string[];
  error?: string;
}

/**
 * Admin view of the 1C integration: the runtime settings, the health of the
 * pushed structure, and the ingest audit trail.
 *
 * There is no write surface for the structure itself — 1C owns it. The only
 * mutations here are the welcome-mail switch and key rotation.
 */
@Injectable({ providedIn: 'root' })
export class IntegrationsStore {
  private readonly api = inject(ApiService);

  private readonly _settings = signal<IntegrationSettings | null>(null);
  private readonly _health = signal<OnecHealth | null>(null);
  private readonly _runs = signal<SyncRun[]>([]);
  private readonly _loading = signal(false);

  readonly settings = this._settings.asReadonly();
  readonly health = this._health.asReadonly();
  readonly runs = this._runs.asReadonly();
  readonly loading = this._loading.asReadonly();

  loadSettings(): Observable<IntegrationSettings> {
    return this.api.get<IntegrationSettings>('/admin/settings')
      .pipe(tap((s) => this._settings.set(s)));
  }

  loadHealth(): Observable<OnecHealth> {
    this._loading.set(true);
    return this.api.get<OnecHealth>('/admin/onec/health').pipe(
      tap({
        next: (h) => { this._health.set(h); this._loading.set(false); },
        error: () => this._loading.set(false)
      })
    );
  }

  loadLog(): Observable<{ runs: SyncRun[] }> {
    return this.api.get<{ runs: SyncRun[] }>('/admin/onec/log')
      .pipe(tap((r) => this._runs.set(Array.isArray(r?.runs) ? r.runs : [])));
  }

  setWelcomeMail(on: boolean): Observable<IntegrationSettings> {
    return this.api.patch<IntegrationSettings>('/admin/settings', { onecWelcomeMail: on })
      .pipe(tap((s) => this._settings.set(s)));
  }

  patchGuide(patch: GuidePatch): Observable<IntegrationSettings> {
    return this.api.patch<IntegrationSettings>('/admin/settings', { guide: patch })
      .pipe(tap((s) => this._settings.set(s)));
  }

  loadGuidePrompt(): Observable<GuidePrompt> {
    return this.api.get<GuidePrompt>('/admin/settings/guide-prompt');
  }

  /** Saving or reverting the prompt changes `guide.promptCustom`, so the
   *  settings are re-read afterwards. */
  saveGuidePrompt(text: string, note = '', restoredFrom = ''): Observable<GuidePrompt> {
    return this.api.put<GuidePrompt>('/admin/settings/guide-prompt', { text, note, restoredFrom })
      .pipe(tap(() => this.loadSettings().subscribe({ error: () => {} })));
  }

  revertGuidePrompt(): Observable<GuidePrompt> {
    return this.api.delete<GuidePrompt>('/admin/settings/guide-prompt')
      .pipe(tap(() => this.loadSettings().subscribe({ error: () => {} })));
  }

  loadPromptVersions(offset = 0, limit = 30): Observable<{ versions: PromptVersion[]; total: number; offset: number }> {
    return this.api.get<{ versions: PromptVersion[]; total: number; offset: number }>(
      `/admin/settings/guide-prompt/versions?offset=${offset}&limit=${limit}`
    );
  }

  loadPromptVersion(id: string): Observable<PromptVersion> {
    return this.api.get<PromptVersion>(`/admin/settings/guide-prompt/versions/${encodeURIComponent(id)}`);
  }

  /** Rotates the push key. The plaintext comes back exactly once — the
   *  caller must show it immediately, because no read path returns it. */
  rotateWorkstationKey(): Observable<{ apiKey: string; settings: IntegrationSettings }> {
    return this.api.post<{ apiKey: string; settings: IntegrationSettings }>(
      '/admin/settings/workstation-key', {}
    ).pipe(tap((r) => this._settings.set(r.settings)));
  }

  rotateOnecAuditRunnerKey(): Observable<{ apiKey: string; settings: IntegrationSettings }> {
    return this.api.post<{ apiKey: string; settings: IntegrationSettings }>(
      '/admin/settings/onec-audit-runner-key', {}
    ).pipe(tap((r) => this._settings.set(r.settings)));
  }

  /** The agent account the run wrapper writes as; '' unsets it. */
  setOnecAuditRunnerEmail(email: string): Observable<IntegrationSettings> {
    return this.api.patch<IntegrationSettings>('/admin/settings', { onecAuditRunnerEmail: email })
      .pipe(tap((s) => this._settings.set(s)));
  }

  rotateOnecKey(): Observable<{ apiKey: string; settings: IntegrationSettings }> {
    return this.api.post<{ apiKey: string; settings: IntegrationSettings }>(
      '/admin/settings/onec-key', {}
    ).pipe(tap((r) => this._settings.set(r.settings)));
  }
}
