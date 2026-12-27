import { Task, toSummary } from './models';

describe('toSummary', () => {
  const t = {
    id: 'T1', title: 'x', status: 'blocked', priority: 'medium', responsible: [], watchers: [], steps: [],
    description: '<p>long</p>',
    comments: [{ id: 'c1' }, { id: 'c2' }],
    escalations: [{ id: 'e1' }, { id: 'e2', resolvedAt: '2026-12-01T00:00:00Z' }],
    checkins: [{ at: '2026-12-02T10:00:00.5Z' }, { at: '2026-12-02T10:00:00Z' }],
    history: [
      { from: 'in_progress', to: 'blocked', by: 'a', at: '2026-12-01T00:00:00Z' },
      { from: 'blocked', to: 'in_progress', by: 'a', at: '2026-12-02T00:00:00Z' },
      { from: 'in_progress', to: 'blocked', by: 'a', at: '2026-12-03T00:00:00Z' },
      { from: 'blocked', to: 'blocked', by: 'a', at: '2026-12-04T00:00:00Z', reason: 'rewritten' },
    ],
  } as unknown as Task;

  it('works out what the server sends on a row and drops the logs', () => {
    const row = toSummary(t) as unknown as Record<string, unknown>;
    expect(row['commentCount']).toBe(2);
    expect(row['openEscalations']).toBe(1);
    expect(row['lastCheckinAt']).toBe('2026-12-02T10:00:00.5Z');
    expect(row['statusSince']).toBe('2026-12-03T00:00:00Z');
    for (const f of ['description', 'comments', 'history', 'checkins', 'escalations']) {
      expect(f in row).withContext(f).toBeFalse();
    }
    expect(row['title']).toBe('x');
  });
});
