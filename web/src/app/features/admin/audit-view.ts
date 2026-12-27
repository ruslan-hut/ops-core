/**
 * Turns an administration-journal entry (`GET /admin/audit`) into what the
 * journal screen shows: an area, a named action, what it was on, and what was
 * sent. Pure: names of people, units and sections come in as lookups.
 */
import { AuditEntry } from '../../state/admin.store';

export type { AuditEntry };

/** Where in the console a change belongs; the journal filters by it. */
export const AUDIT_AREAS = ['users', 'access', 'integrations', 'ai', 'content', 'tasks', 'other'] as const;
export type AuditArea = (typeof AUDIT_AREAS)[number];

/** Known actions: `METHOD route` → i18n key under `adminJournal.actions` and
 *  its area. A route not listed still shows, under `other`, by its pattern. */
const ACTIONS: Record<string, { key: string; area: AuditArea }> = {
  'POST /users': { key: 'userCreate', area: 'users' },
  'PATCH /users/{id}': { key: 'userPatch', area: 'users' },
  'DELETE /users/{id}': { key: 'userDelete', area: 'users' },
  'POST /users/{id}/merge': { key: 'userMerge', area: 'users' },
  'POST /users/{id}/reset-password': { key: 'passwordReset', area: 'users' },
  'POST /users/{id}/revoke-sessions': { key: 'sessionsRevoke', area: 'users' },
  'PUT /users/{id}/payment-request-access': { key: 'paymentAccess', area: 'access' },
  'PUT /users/{id}/wiki-editor': { key: 'wikiEditor', area: 'access' },
  'PUT /admin/sections/{key}': { key: 'sectionRule', area: 'access' },
  'PUT /admin/sections/{key}/people/{id}': { key: 'sectionPerson', area: 'access' },
  'POST /admin/services': { key: 'serviceCreate', area: 'access' },
  'PATCH /admin/services/{id}': { key: 'servicePatch', area: 'access' },
  'POST /admin/services/{id}/secret': { key: 'serviceSecret', area: 'access' },
  'PUT /admin/services/{id}/grants/{userId}': { key: 'serviceGrant', area: 'access' },
  'DELETE /admin/services/{id}/grants/{userId}': { key: 'serviceRevoke', area: 'access' },
  'POST /users/{id}/telegram/pause': { key: 'telegramPause', area: 'integrations' },
  'DELETE /users/{id}/telegram': { key: 'telegramUnlink', area: 'integrations' },
  'PATCH /admin/settings': { key: 'settings', area: 'integrations' },
  'POST /admin/settings/onec-key': { key: 'onecKey', area: 'integrations' },
  'POST /admin/settings/onec-audit-runner-key': { key: 'onecAuditRunnerKey', area: 'integrations' },
  'PUT /admin/mail/key': { key: 'mailKey', area: 'integrations' },
  'POST /admin/mail/test': { key: 'mailTest', area: 'integrations' },
  'POST /admin/payment-requests/recheck': { key: 'paymentRecheckAll', area: 'integrations' },
  'POST /admin/payment-requests/{ref}/recheck': { key: 'paymentRecheck', area: 'integrations' },
  'PUT /admin/notices/{type}/recipients': { key: 'noticeRecipients', area: 'integrations' },
  'PUT /admin/settings/guide-prompt': { key: 'guidePrompt', area: 'ai' },
  'DELETE /admin/settings/guide-prompt': { key: 'guidePromptRevert', area: 'ai' },
  'PATCH /admin/ai': { key: 'ai', area: 'ai' },
  'PUT /admin/ai/key': { key: 'aiKey', area: 'ai' },
  'POST /tasks/bulk-delete': { key: 'tasksPurge', area: 'tasks' },
  'DELETE /tasks/{id}/purge': { key: 'taskPurge', area: 'tasks' },
  'DELETE /runs/{id}': { key: 'runDelete', area: 'tasks' },
  'POST /responsibility/catalog': { key: 'catalogCreate', area: 'content' },
  'PATCH /responsibility/catalog/{id}': { key: 'catalogPatch', area: 'content' },
  'DELETE /responsibility/catalog/{id}': { key: 'catalogDelete', area: 'content' },
  'POST /responsibility/matrix': { key: 'matrixCreate', area: 'content' },
  'POST /responsibility/matrix/batch': { key: 'matrixCreate', area: 'content' },
  'PATCH /responsibility/matrix/{id}': { key: 'matrixPatch', area: 'content' },
  'POST /responsibility/matrix/relink': { key: 'matrixRelink', area: 'content' },
  'DELETE /responsibility/matrix/{id}': { key: 'matrixDelete', area: 'content' },
  'POST /responsibility/catalog/import/commit': { key: 'catalogImport', area: 'content' },
  'POST /responsibility/matrix/import/commit': { key: 'matrixImport', area: 'content' },
  'POST /documents/import': { key: 'documentImport', area: 'content' },
  // Retired route: kept so journal rows from before its removal keep their name.
  'POST /documents/{id}/refresh': { key: 'documentRefresh', area: 'content' },
};

/** Names the screen knows; a missing one falls back to the raw id. */
export interface AuditLookups {
  user(id: string): string | undefined;
  unit(id: string): string | undefined;
  section(key: string): string | undefined;
}

/** One `field: value` line of what was sent. */
export interface AuditDetail {
  field: string;
  value: string;
}

export interface AuditRow {
  entry: AuditEntry;
  area: AuditArea;
  /** i18n key under `adminJournal.actions`, or null for an unknown route. */
  actionKey: string | null;
  /** What the change was on, named where the lookups can. */
  target: string;
  details: AuditDetail[];
}

export function describeEntry(e: AuditEntry, names: AuditLookups): AuditRow {
  const known = ACTIONS[`${e.method} ${e.route}`];
  return {
    entry: e,
    area: known?.area ?? 'other',
    actionKey: known?.key ?? null,
    target: target(e, names),
    details: details(e.body, names),
  };
}

function target(e: AuditEntry, names: AuditLookups): string {
  const p = e.params ?? {};
  if (p['id'] && e.route.startsWith('/users/')) return names.user(p['id']) ?? p['id'];
  if (p['key'] && e.route.startsWith('/admin/sections/')) return names.section(p['key']) ?? p['key'];
  return Object.values(p).join(', ');
}

/** The sent body as flat lines. Lists of unit or user ids read as names. */
function details(body: unknown, names: AuditLookups): AuditDetail[] {
  if (!body || typeof body !== 'object' || Array.isArray(body)) return [];
  return Object.entries(body as Record<string, unknown>).map(([field, v]) => ({ field, value: show(field, v, names) }));
}

function show(field: string, v: unknown, names: AuditLookups): string {
  if (Array.isArray(v)) {
    const name = field === 'unitIds' || field === 'extraUnits' ? names.unit
      : field === 'userIds' ? names.user
      : null;
    return v.map((x) => (name && typeof x === 'string' ? name(x) ?? x : scalar(x))).join(', ') || '—';
  }
  return scalar(v);
}

function scalar(v: unknown): string {
  if (v === null || v === undefined || v === '') return '—';
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

/** Rows matching an area, an actor and a search over action, target and details. */
export function filterRows(rows: readonly AuditRow[], area: string, actor: string, q: string, label: (r: AuditRow) => string): AuditRow[] {
  const needle = q.trim().toLowerCase();
  return rows.filter((r) => (!area || r.area === area) && (!actor || r.entry.actor === actor) &&
    (!needle || [label(r), r.target, r.entry.actor, ...r.details.map((d) => `${d.field} ${d.value}`)]
      .join(' ').toLowerCase().includes(needle)));
}
