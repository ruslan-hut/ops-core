import { Injectable, inject, signal } from '@angular/core';
import { Observable, map, switchMap, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { LogEntry, LogsResponse } from './logs.store';

/** The Telegram bot as the API process sees it (`GET /admin/system`). */
export interface AdminTelegram {
  /** False when no token is configured; nothing else is set then. */
  enabled: boolean;
  username?: string;
  /** Last getUpdates Telegram answered — at least every 30 s while alive. */
  lastPollAt?: string;
  lastOkAt?: string;
  lastError?: string;
  lastErrorAt?: string;
  lastErrorMethod?: string;
  failures24h: number;
  /** When this process started counting. */
  since?: string;
  /** Settings in force: an admin's override, else the configuration. */
  mentionPush: boolean;
  quietFrom: number;
  quietTo: number;
  /** Some setting was changed in the portal. */
  custom: boolean;
  /** The configuration's values, what a reset returns to. */
  defaults: { mentionPush: boolean; quietFrom: number; quietTo: number };
}

/** A change of the bot's settings; `reset` returns them to the configuration. */
export interface TelegramPatch {
  mentionPush?: boolean;
  quietFrom?: number;
  quietTo?: number;
  reset?: boolean;
}

export interface AdminMail {
  /** Mail actually goes out right now. */
  enabled: boolean;
  /** The switch in force (on still needs a key). */
  switch: boolean;
  provider?: string;
  sender?: string;
  senderName?: string;
  replyTo?: string;
  /** Where the key comes from; the key itself never leaves the server. */
  keySource: 'portal' | 'config' | 'none';
  keySetAt?: string;
  keySetBy?: string;
  /** Something was changed in the portal. */
  custom: boolean;
  /** The configuration's values, what a reset returns to. */
  defaults: { enabled: boolean; sender?: string; senderName?: string; replyTo?: string; keySet: boolean };
}

/** A change of the mail settings; `reset` returns them, the key included, to the configuration. */
export interface MailPatch {
  enabled?: boolean;
  senderEmail?: string;
  senderName?: string;
  replyTo?: string;
  reset?: boolean;
}

export interface AdminMcp {
  enabled: boolean;
  /** The URL a connector is given; set only while enabled. */
  endpoint?: string;
  workTasks: boolean;
  workTasksWrite: boolean;
  materials: boolean;
  materialsWrite: boolean;
  graphWrite: boolean;
  /** Absent when the count could not be read. */
  oauthClients?: number;
  /** A group was switched in the portal. */
  custom: boolean;
  /** The configuration's groups, what a reset returns to. */
  defaults: McpGroups;
}

/** The MCP endpoint's opt-in tool groups. */
export interface McpGroups {
  workTasks: boolean;
  workTasksWrite: boolean;
  materials: boolean;
  materialsWrite: boolean;
  graphWrite: boolean;
}

/** A change of the tool groups; `reset` returns them to the configuration. */
export type McpPatch = Partial<McpGroups> & { reset?: boolean };

export interface AdminSystem {
  telegram: AdminTelegram;
  mail: AdminMail;
  mcp: AdminMcp;
}

/** A dynamically registered MCP client (`GET /admin/oauth-clients`). */
export interface OAuthClient {
  id: string;
  name?: string;
  redirectUris: string[];
  createdAt: string;
}

/** An administration-journal entry (`GET /admin/audit`). */
export interface AuditEntry {
  id: string;
  at: string;
  actor: string;
  method: string;
  /** chi route pattern without /api/v1, e.g. /users/{id}. */
  route: string;
  params?: Record<string, string>;
  /** What was sent: secrets masked, long text cut. */
  body?: unknown;
  status: number;
}

/** One person's access to one column of the matrix: every way they have it,
 *  and for a section entered through a unit, which of the rule's units. */
export interface AccessCell {
  via: string[];
  unit?: string;
}

/** `GET /admin/access`: everyone who can sign in, with only the columns they
 *  hold. Columns are `admin`, the section keys in menu order, `graph_editor`,
 *  `wiki_editor` and `matrix_editor`. */
export interface AccessMatrix {
  columns: string[];
  people: { id: string; access: Record<string, AccessCell>; auto?: AccessAuto }[];
}

/** What a person holds without a switch, named at its source: the system
 *  role, the units 1C makes them head / team lead of, and the extra units an
 *  admin added to their chief scope on their card. */
export interface AccessAuto {
  admin?: boolean;
  heads?: string[];
  leads?: string[];
  extraUnits?: string[];
}

/** One change of a person's access (`GET /admin/access/{id}/history`). `what`
 *  is a matrix column, `payment_requests` / `payment_view_all` or
 *  `extra_units`; `on` is absent for the role and the extra units. */
export interface AccessHistoryRow {
  at: string;
  actor: string;
  what: string;
  on?: boolean;
  role?: string;
  units?: string[];
  source: 'audit' | 'section';
}

/** How many problem records the overview reads off the log ring. */
const RECENT_PROBLEMS = 200;

/** The administration console's own reads: the installation's state. */
@Injectable({ providedIn: 'root' })
export class AdminStore {
  private readonly api = inject(ApiService);
  private readonly _system = signal<AdminSystem | null>(null);

  readonly system = this._system.asReadonly();

  loadSystem(): Observable<AdminSystem> {
    return this.api.get<AdminSystem>('/admin/system').pipe(tap((s) => this._system.set(s)));
  }

  /** Saves the bot's settings, then reads the system state they show in. */
  patchTelegram(patch: TelegramPatch): Observable<AdminSystem> {
    return this.api.patch<unknown>('/admin/settings', { telegram: patch }).pipe(switchMap(() => this.loadSystem()));
  }

  /** Switches tool groups, then reads the system state they show in. */
  patchMcp(patch: McpPatch): Observable<AdminSystem> {
    return this.api.patch<unknown>('/admin/settings', { mcp: patch }).pipe(switchMap(() => this.loadSystem()));
  }

  /** Changes the mail settings, then reads the system state they show in. */
  patchMail(patch: MailPatch): Observable<AdminSystem> {
    return this.api.patch<unknown>('/admin/settings', { mail: patch }).pipe(switchMap(() => this.loadSystem()));
  }

  /** Sets the Brevo key override ("" returns to the configured key). */
  setMailKey(key: string): Observable<AdminSystem> {
    return this.api.put<unknown>('/admin/mail/key', { key }).pipe(switchMap(() => this.loadSystem()));
  }

  /** Sends one test message to the caller. */
  testMail(): Observable<{ sentTo: string }> {
    return this.api.post<{ sentTo: string }>('/admin/mail/test', {});
  }

  loadOAuthClients(): Observable<OAuthClient[]> {
    return this.api.get<{ clients: OAuthClient[] }>('/admin/oauth-clients').pipe(map((r) => r.clients ?? []));
  }

  /** A page of the administration journal, newest first; `before` (an entry
   *  id) pages back from the oldest entry already shown. */
  loadAudit(before?: string): Observable<{ entries: AuditEntry[]; more: boolean }> {
    return this.api.get<{ entries: AuditEntry[]; more: boolean }>('/admin/audit', { before, limit: '100' });
  }

  loadAccess(): Observable<AccessMatrix> {
    return this.api.get<AccessMatrix>('/admin/access');
  }

  /** One person's access changes, newest first. */
  loadAccessHistory(userId: string): Observable<AccessHistoryRow[]> {
    return this.api.get<{ rows: AccessHistoryRow[] }>(`/admin/access/${encodeURIComponent(userId)}/history`).pipe(
      map((r) => (Array.isArray(r?.rows) ? r.rows : [])),
    );
  }

  /** The newest warnings and errors in the log ring, access-log lines left
   *  out — what the overview counts and quotes. */
  loadRecentProblems(): Observable<LogEntry[]> {
    return this.api
      .get<LogsResponse>('/admin/logs', { level: 'warn', hideHttp: 'true', limit: String(RECENT_PROBLEMS) })
      .pipe(map((r) => r.entries));
  }
}
