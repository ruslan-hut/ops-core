import type { DsHealth } from '../../../ui';
import { AuthUser } from '../../shared/models';
import { AiAdminView } from '../../state/ai.store';
import { AdminSystem } from '../../state/admin.store';
import { IntegrationSettings, OnecHealth } from '../../state/integrations.store';
import { LogEntry } from '../../state/logs.store';
import { problemSeverity } from './org-problems';

/**
 * The administration overview: one tile per part of the installation, and the
 * list of what needs a look. Pure — every read the board is made of comes in,
 * a `null` meaning that read failed, and a failed read is shown as unknown
 * rather than as healthy.
 */

export type HealthState = DsHealth;

export type TileKey = 'onec' | 'telegram' | 'ai' | 'guide' | 'mail' | 'mcp' | 'logs' | 'accounts';

/** One line under a tile's number: an i18n key under `adminOverview.facts`,
 *  its params, and an age the screen phrases ("3 h ago"). */
export interface Fact {
  key: string;
  params?: Record<string, string | number>;
  ageHours?: number;
}

export interface OverviewTile {
  key: TileKey;
  state: HealthState;
  /** Where the tile leads. */
  link: string;
  /** The tile's number or short value; null when the read failed. */
  metric: string | number | null;
  facts: Fact[];
}

export interface AttentionItem {
  state: 'warn' | 'fail';
  tile: TileKey;
  /** i18n key under `adminOverview.attention`. */
  key: string;
  params?: Record<string, string | number>;
  link: string;
}

export interface Overview {
  tiles: OverviewTile[];
  /** Failures first, then warnings, each in tile order. */
  attention: AttentionItem[];
}

export interface OverviewInput {
  system: AdminSystem | null;
  onec: OnecHealth | null;
  settings: IntegrationSettings | null;
  ai: AiAdminView | null;
  users: AuthUser[] | null;
  /** Warnings and errors from the log ring, newest first. */
  logs: LogEntry[] | null;
  /** How many records the log read was capped at. */
  logCap: number;
}

/** The long poll answers at least every 30 s; two minutes without an answer
 *  means the bot has stopped receiving messages. */
export const POLL_STALE_MS = 2 * 60_000;

const DAY_MS = 24 * 3_600_000;

/** Share of failed AI calls over the window that reads as a warning, once
 *  there are enough calls for a share to mean anything. */
const AI_ERROR_SHARE = 0.1;
const AI_MIN_CALLS = 10;

const LINKS: Record<TileKey, string> = {
  onec: '/admin/integrations/onec',
  telegram: '/admin/integrations/telegram',
  ai: '/admin/ai',
  guide: '/admin/ai',
  mail: '/admin/integrations/mail',
  mcp: '/admin/integrations/mcp',
  logs: '/admin/logs',
  accounts: '/admin/users',
};

type Built = { tile: OverviewTile; attention: AttentionItem[] };

export function buildOverview(input: OverviewInput, now: Date): Overview {
  const built: Built[] = [
    onecTile(input),
    telegramTile(input, now),
    aiTile(input),
    guideTile(input),
    mailTile(input),
    mcpTile(input),
    logsTile(input, now),
    accountsTile(input),
  ];
  const all = built.flatMap((b) => b.attention);
  return {
    tiles: built.map((b) => b.tile),
    attention: [...all.filter((a) => a.state === 'fail'), ...all.filter((a) => a.state === 'warn')],
  };
}

function tile(key: TileKey, state: HealthState, metric: string | number | null, facts: Fact[] = []): OverviewTile {
  return { key, state, link: LINKS[key], metric, facts };
}

function note(tile: TileKey, state: 'warn' | 'fail', key: string, params?: Record<string, string | number>): AttentionItem {
  return { state, tile, key, params, link: LINKS[tile] };
}

function unknown(key: TileKey): Built {
  return { tile: tile(key, 'unknown', null), attention: [] };
}

function onecTile({ onec, settings }: OverviewInput): Built {
  if (!onec) return unknown('onec');
  const entities = [
    ['units', onec.units],
    ['employees', onec.employees],
    ['assignments', onec.assignments],
  ] as const;
  const written = entities.filter(([, e]) => e.lastWrite);
  const freshest = written.length ? Math.min(...written.map(([, e]) => e.ageHours ?? Infinity)) : undefined;
  const critical = onec.problems.filter((p) => problemSeverity(p.kind) === 'critical').length;
  const other = onec.problems.length - critical;
  const unnamed = onec.unnamedEmployees?.length ?? 0;

  const facts: Fact[] = [
    freshest === undefined ? { key: 'onecNever' } : { key: 'onecLastWrite', ageHours: freshest },
    { key: 'onecProblems', params: { n: onec.problems.length + unnamed } },
  ];
  const attention: AttentionItem[] = [];
  // Without a key 1C cannot push at all: the feed is off, not failing.
  if (settings && !settings.onecKeyConfigured && written.length === 0) {
    return { tile: tile('onec', 'off', onec.employees.count, [{ key: 'onecNoKey' }, facts[1]]), attention };
  }
  if (critical > 0) attention.push(note('onec', 'fail', 'onecCritical', { n: critical }));
  if (written.length === 0) {
    attention.push(note('onec', 'warn', 'onecNever'));
  } else {
    for (const [name, e] of entities) {
      if (e.stale) attention.push(note('onec', 'warn', 'onecStale', { entity: name }));
    }
  }
  if (other + unnamed > 0) attention.push(note('onec', 'warn', 'onecProblems', { n: other + unnamed }));
  const state: HealthState = critical > 0 ? 'fail' : attention.length > 0 ? 'warn' : 'ok';
  return { tile: tile('onec', state, onec.employees.count, facts), attention };
}

/** People who can sign in: not departed, not without a login (1C sent no
 *  email), not an AI agent's account. */
function signInPeople(users: AuthUser[]): AuthUser[] {
  return users.filter((u) => (u.accountState ?? 'active') === 'active' && u.systemRole !== 'agent');
}

function telegramTile({ system, users }: OverviewInput, now: Date): Built {
  if (!system) return unknown('telegram');
  const t = system.telegram;
  if (!t.enabled) return { tile: tile('telegram', 'off', null, [{ key: 'tgNoToken' }]), attention: [] };

  const people = users ? signInPeople(users) : null;
  const linked = people?.filter((u) => u.telegramChatId) ?? [];
  const paused = linked.filter((u) => u.telegramPaused).length;
  const metric = people ? `${linked.length}/${people.length}` : null;
  const facts: Fact[] = [{ key: 'tgBot', params: { name: t.username ?? '' } }];
  if (people) facts.push({ key: 'tgPaused', params: { n: paused } });
  facts.push({ key: 'tgFailures', params: { n: t.failures24h } });

  const attention: AttentionItem[] = [];
  const since = t.since ? Date.parse(t.since) : NaN;
  const lastPoll = t.lastPollAt ? Date.parse(t.lastPollAt) : NaN;
  const starting = Number.isNaN(lastPoll) && !Number.isNaN(since) && now.getTime() - since < POLL_STALE_MS;
  let state: HealthState = 'ok';
  if (starting) {
    state = 'unknown';
  } else if (Number.isNaN(lastPoll) || now.getTime() - lastPoll > POLL_STALE_MS) {
    state = 'fail';
    attention.push(note('telegram', 'fail', 'tgNotPolling'));
  } else if (t.failures24h > 0) {
    state = 'warn';
    attention.push(note('telegram', 'warn', 'tgFailures', { n: t.failures24h }));
  }
  return { tile: tile('telegram', state, metric, facts), attention };
}

function aiTile({ ai }: OverviewInput): Built {
  if (!ai) return unknown('ai');
  const w = ai.stats.window;
  const facts: Fact[] = [
    { key: 'aiCalls', params: { n: w.calls, errors: w.errors } },
    { key: 'aiModel', params: { model: modelLabel(ai, ai.defaultModel) } },
  ];
  const cost = '$' + w.costUsd.toFixed(2);
  if (!ai.enabled) return { tile: tile('ai', 'off', cost, facts), attention: [] };
  if (!ai.keyConfigured) {
    return { tile: tile('ai', 'fail', cost, facts), attention: [note('ai', 'fail', 'aiNoKey')] };
  }
  if (w.calls >= AI_MIN_CALLS && w.errors / w.calls > AI_ERROR_SHARE) {
    return { tile: tile('ai', 'warn', cost, facts), attention: [note('ai', 'warn', 'aiErrors', { n: w.errors, calls: w.calls })] };
  }
  return { tile: tile('ai', 'ok', cost, facts), attention: [] };
}

function modelLabel(ai: AiAdminView | null, id: string): string {
  return ai?.models.find((m) => m.id === id)?.label ?? id;
}

function guideTile({ settings, ai }: OverviewInput): Built {
  if (!settings) return unknown('guide');
  const g = settings.guide;
  const model = modelLabel(ai, g.model || ai?.defaultModel || '');
  const facts: Fact[] = [{ key: g.promptCustom ? 'guidePromptCustom' : 'guidePromptFile' }];
  if (!g.enabled) return { tile: tile('guide', 'off', model || null, facts), attention: [] };
  if (!g.aiReady) {
    return { tile: tile('guide', 'fail', model || null, facts), attention: [note('guide', 'fail', 'guideNoAi')] };
  }
  return { tile: tile('guide', 'ok', model || null, facts), attention: [] };
}

function mailTile({ system, settings }: OverviewInput): Built {
  if (!system) return unknown('mail');
  const m = system.mail;
  const welcome = settings?.onecWelcomeMail ?? false;
  const facts: Fact[] = [{ key: welcome ? 'mailWelcomeOn' : 'mailWelcomeOff' }];
  if (m.enabled) return { tile: tile('mail', 'ok', m.sender ?? null, facts), attention: [] };
  if (welcome) {
    return { tile: tile('mail', 'warn', null, facts), attention: [note('mail', 'warn', 'mailWelcomeLost')] };
  }
  return { tile: tile('mail', 'off', null, facts), attention: [] };
}

function mcpTile({ system }: OverviewInput): Built {
  if (!system) return unknown('mcp');
  const m = system.mcp;
  if (!m.enabled) return { tile: tile('mcp', 'off', null), attention: [] };
  const on = (['workTasks', 'materials', 'graphWrite'] as const).filter((k) => m[k]);
  const facts: Fact[] = [{ key: 'mcpGroups', params: { n: on.length + 1 } }];
  return { tile: tile('mcp', 'ok', m.oauthClients ?? null, facts), attention: [] };
}

function logsTile({ logs, logCap }: OverviewInput, now: Date): Built {
  if (!logs) return unknown('logs');
  const recent = logs.filter((e) => now.getTime() - Date.parse(e.time) <= DAY_MS);
  const errors = recent.filter((e) => e.level === 'error');
  const warns = recent.length - errors.length;
  // A full read whose oldest record is still inside the day undercounts.
  const capped = logs.length >= logCap && recent.length === logs.length;
  const facts: Fact[] = [{ key: capped ? 'logWarnsAtLeast' : 'logWarns', params: { n: warns } }];
  if (errors[0]) facts.push({ key: 'logLastError', params: { msg: errors[0].msg } });
  const metric = capped ? `${errors.length}+` : errors.length;
  if (errors.length > 0) {
    return { tile: tile('logs', 'warn', metric, facts), attention: [note('logs', 'warn', 'logErrors', { n: metric })] };
  }
  return { tile: tile('logs', 'ok', metric, facts), attention: [] };
}

function accountsTile({ users }: OverviewInput): Built {
  if (!users) return unknown('accounts');
  const active = signInPeople(users);
  const noOnec = active.filter((u) => !u.onecRef).length;
  const facts: Fact[] = [
    { key: 'accAdmins', params: { n: users.filter((u) => u.systemRole === 'admin' && u.accountState !== 'inactive').length } },
    { key: 'accMustChange', params: { n: active.filter((u) => u.mustChangePassword).length } },
    { key: 'accNoLogin', params: { n: users.filter((u) => u.accountState === 'no_login').length } },
    { key: 'accInactive', params: { n: users.filter((u) => u.accountState === 'inactive').length } },
  ];
  if (noOnec > 0) {
    return { tile: tile('accounts', 'warn', active.length, facts), attention: [note('accounts', 'warn', 'accNoOnec', { n: noOnec })] };
  }
  return { tile: tile('accounts', 'ok', active.length, facts), attention: [] };
}
