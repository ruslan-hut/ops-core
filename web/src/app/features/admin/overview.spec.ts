import { AuthUser } from '../../shared/models';
import { AiAdminView } from '../../state/ai.store';
import { AdminSystem } from '../../state/admin.store';
import { IntegrationSettings, OnecHealth, OrgProblem } from '../../state/integrations.store';
import { LogEntry } from '../../state/logs.store';
import { OverviewInput, POLL_STALE_MS, TileKey, buildOverview } from './overview';

const NOW = new Date('2026-11-20T12:00:00Z');
const ago = (ms: number) => new Date(NOW.getTime() - ms).toISOString();
const H = 3_600_000;

function system(over: Partial<AdminSystem['telegram']> = {}): AdminSystem {
  return {
    telegram: {
      enabled: true, username: 'ops_bot', lastPollAt: ago(10_000), failures24h: 0,
      since: ago(48 * H), mentionPush: true, quietFrom: 21, quietTo: 8,
      custom: false, defaults: { mentionPush: true, quietFrom: 21, quietTo: 8 }, ...over,
    },
    mail: { enabled: true, switch: true, provider: 'brevo', sender: 'ops@example.com', keySource: 'config', custom: false,
      defaults: { enabled: true, sender: 'ops@example.com', keySet: true } },
    mcp: { enabled: true, workTasks: true, workTasksWrite: false, materials: false, materialsWrite: false, graphWrite: false, oauthClients: 2,
      custom: false, defaults: { workTasks: true, workTasksWrite: false, materials: false, materialsWrite: false, graphWrite: false } },
  };
}

function onec(problems: OrgProblem[] = [], stale = false): OnecHealth {
  const e = { count: 3, lastWrite: ago(2 * H), ageHours: 2, stale };
  return { units: e, activeUnits: 3, employees: e, assignments: e, problems, problemsByKind: {} };
}

function settings(over: Partial<IntegrationSettings> = {}): IntegrationSettings {
  return {
    onecWelcomeMail: false, onecKeyConfigured: true,
    guide: { enabled: true, aiReady: true, model: '', models: [], maxTurns: 12, maxIterations: 8, timeoutSec: 90, promptCustom: false },
    ...over,
  };
}

function ai(over: Partial<AiAdminView> = {}, calls = 20, errors = 0): AiAdminView {
  const s = { model: '', calls, errors, inputTokens: 0, outputTokens: 0, costUsd: 1.5 };
  return {
    enabled: true, keyConfigured: true, defaultModel: 'm1',
    models: [{ id: 'm1', label: 'Model One', inputPerMTok: 1, outputPerMTok: 1 }],
    hourlyLimit: 30, stats: { since: ago(30 * 24 * H), byModel: [], window: s, allTime: s, recent: [] },
    ...over,
  };
}

function user(over: Partial<AuthUser>): AuthUser {
  return { id: over.email ?? 'u', email: 'u@x', name: 'U', systemRole: 'user', onecRef: 'ref', ...over } as AuthUser;
}

function input(over: Partial<OverviewInput> = {}): OverviewInput {
  return {
    system: system(), onec: onec(), settings: settings(), ai: ai(),
    users: [user({ email: 'a@x', telegramChatId: '1' }), user({ email: 'b@x' })],
    logs: [], logCap: 200, ...over,
  };
}

const stateOf = (o: ReturnType<typeof buildOverview>, k: TileKey) => o.tiles.find((t) => t.key === k)!.state;

describe('buildOverview', () => {
  it('reads all-green when every part is healthy', () => {
    const o = buildOverview(input(), NOW);
    expect(o.tiles.every((t) => t.state === 'ok')).toBeTrue();
    expect(o.attention).toEqual([]);
  });

  it('shows a failed read as unknown, never as healthy', () => {
    const o = buildOverview(input({ system: null, onec: null, users: null }), NOW);
    expect(stateOf(o, 'telegram')).toBe('unknown');
    expect(stateOf(o, 'onec')).toBe('unknown');
    expect(stateOf(o, 'accounts')).toBe('unknown');
    expect(o.tiles.find((t) => t.key === 'accounts')!.metric).toBeNull();
  });

  it('fails the bot when it stopped polling, but not while it is starting', () => {
    const stopped = buildOverview(input({ system: system({ lastPollAt: ago(POLL_STALE_MS + 1000) }) }), NOW);
    expect(stateOf(stopped, 'telegram')).toBe('fail');
    expect(stopped.attention[0].key).toBe('tgNotPolling');

    const starting = buildOverview(input({ system: system({ lastPollAt: undefined, since: ago(20_000) }) }), NOW);
    expect(stateOf(starting, 'telegram')).toBe('unknown');
  });

  it('counts linked people among those who can sign in', () => {
    const users = [
      user({ email: 'a@x', telegramChatId: '1', telegramPaused: true }),
      user({ email: 'b@x' }),
      user({ email: 'gone@x', accountState: 'inactive', telegramChatId: '2' }),
      user({ email: 'bot@x', systemRole: 'agent' }),
    ];
    const t = buildOverview(input({ users }), NOW).tiles.find((x) => x.key === 'telegram')!;
    expect(t.metric).toBe('1/2');
    expect(t.facts.find((f) => f.key === 'tgPaused')!.params).toEqual({ n: 1 });
  });

  it('turns the bot off, not red, when no token is configured', () => {
    const o = buildOverview(input({ system: { ...system(), telegram: { ...system().telegram, enabled: false } } }), NOW);
    expect(stateOf(o, 'telegram')).toBe('off');
    expect(o.attention).toEqual([]);
  });

  it('ranks a critical 1C problem as a failure ahead of warnings', () => {
    const problems: OrgProblem[] = [{ kind: 'cycle', ref: 'u1' } as OrgProblem, { kind: 'unassigned_employee', ref: 'e1' } as OrgProblem];
    const o = buildOverview(input({ onec: onec(problems, true), logs: [{ seq: 1, time: ago(H), level: 'error', msg: 'boom' }] }), NOW);
    expect(stateOf(o, 'onec')).toBe('fail');
    expect(o.attention.map((a) => a.state)).toEqual(['fail', 'warn', 'warn', 'warn', 'warn', 'warn']);
    expect(o.attention[0].key).toBe('onecCritical');
  });

  it('calls the 1C feed off when no key was ever issued and nothing arrived', () => {
    const never = { count: 0, stale: true };
    const o = buildOverview(input({
      onec: { units: never, activeUnits: 0, employees: never, assignments: never, problems: [], problemsByKind: {} },
      settings: settings({ onecKeyConfigured: false }),
    }), NOW);
    expect(stateOf(o, 'onec')).toBe('off');
  });

  it('warns on AI errors only past the share and the minimum of calls', () => {
    expect(stateOf(buildOverview(input({ ai: ai({}, 20, 5) }), NOW), 'ai')).toBe('warn');
    expect(stateOf(buildOverview(input({ ai: ai({}, 5, 3) }), NOW), 'ai')).toBe('ok');
    expect(stateOf(buildOverview(input({ ai: ai({ keyConfigured: false }) }), NOW), 'ai')).toBe('fail');
    expect(stateOf(buildOverview(input({ ai: ai({ enabled: false }) }), NOW), 'ai')).toBe('off');
  });

  it('fails the guide when it is on but the AI module cannot run it', () => {
    const s = settings();
    const o = buildOverview(input({ settings: { ...s, guide: { ...s.guide, aiReady: false } } }), NOW);
    expect(stateOf(o, 'guide')).toBe('fail');
  });

  it('warns when the welcome mail is on but no mail goes out', () => {
    const sys = system();
    const o = buildOverview(input({ system: { ...sys, mail: { ...sys.mail, enabled: false, switch: false } }, settings: settings({ onecWelcomeMail: true }) }), NOW);
    expect(stateOf(o, 'mail')).toBe('warn');
    expect(o.attention.map((a) => a.key)).toContain('mailWelcomeLost');
  });

  it('counts only the last day of the log, and says when the read was capped', () => {
    const logs: LogEntry[] = [
      { seq: 3, time: ago(H), level: 'error', msg: 'latest' },
      { seq: 2, time: ago(2 * H), level: 'warn', msg: 'w' },
      { seq: 1, time: ago(30 * H), level: 'error', msg: 'old' },
    ];
    const t = buildOverview(input({ logs }), NOW).tiles.find((x) => x.key === 'logs')!;
    expect(t.metric).toBe(1);
    expect(t.facts).toContain({ key: 'logLastError', params: { msg: 'latest' } });

    const full = buildOverview(input({ logs: logs.slice(0, 2), logCap: 2 }), NOW).tiles.find((x) => x.key === 'logs')!;
    expect(full.metric).toBe('1+');
  });

  it('warns about people the 1C tree does not know', () => {
    const users = [user({ email: 'a@x' }), user({ email: 'b@x', onecRef: undefined }), user({ email: 'bot@x', systemRole: 'agent', onecRef: undefined })];
    const o = buildOverview(input({ users }), NOW);
    expect(stateOf(o, 'accounts')).toBe('warn');
    expect(o.attention.find((a) => a.key === 'accNoOnec')!.params).toEqual({ n: 1 });
  });
});
