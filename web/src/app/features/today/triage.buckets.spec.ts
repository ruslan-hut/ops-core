import { buildTriageBuckets } from './triage.buckets';
import { Task } from '../../shared/models';

describe('buildTriageBuckets', () => {
  const NOW = new Date('2026-06-15T10:00:00Z').getTime();
  const D = 86_400_000;

  const t = (over: Partial<Task>): Task => ({
    id: over.id ?? Math.random().toString(36).slice(2),
    title: 't', why: '', successCriteria: '',
    status: 'draft', priority: 'medium',
    responsible: [], steps: [], checkins: [], escalations: [],
    comments: [], history: [],
    createdBy: 'boss@x',
    createdAt: new Date(NOW - D).toISOString(),
    updatedAt: new Date(NOW - D).toISOString(),
    ...over,
  } as Task);

  it('claims most-fundamental gap first (unrouted beats noResp)', () => {
    const all = [t({ id: 'a' })]; // no macro, no responsible, no deadline
    const buckets = buildTriageBuckets(all, new Set(['marketing']), false, NOW);
    expect(buckets.map((b) => b.kind)).toEqual(['unrouted']);
  });

  it('owner_email counts as having a responsible', () => {
    const all = [t({
      id: 'x', processMacro: 'marketing',
      ownerEmail: 'cmo@x', deadline: new Date(NOW + D).toISOString(),
    })];
    expect(buildTriageBuckets(all, new Set(['marketing']), false, NOW)).toEqual([]);
  });

  it('filters out tasks outside the viewer\'s zone (non-admin)', () => {
    const all = [t({ id: 'foreign', processMacro: 'B2C' })];
    expect(buildTriageBuckets(all, new Set(['marketing']), false, NOW)).toEqual([]);
  });

  it('admin sees every zone', () => {
    const all = [t({ id: 'foreign', processMacro: 'B2C' })];
    const buckets = buildTriageBuckets(all, new Set(), true, NOW);
    expect(buckets.length).toBe(1);
  });

  it('untagged tasks surface even for non-admin (shared triage pool)', () => {
    const all = [t({ id: 'untagged' })]; // no processMacro at all
    const buckets = buildTriageBuckets(all, new Set(['marketing']), false, NOW);
    expect(buckets[0].kind).toBe('unrouted');
  });

  it('aging bucket only catches drafts past AGING_DAYS that are not unpacked', () => {
    const all = [
      // Has responsible AND deadline, so it survives prior buckets;
      // 5d old, draft, not unpacked → aging.
      t({
        id: 'aged', processMacro: 'marketing',
        responsible: [{ email: 'me@x', name: 'M' }],
        deadline: new Date(NOW + D).toISOString(),
        isUnpacked: false,
        createdAt: new Date(NOW - 5 * D).toISOString(),
      }),
      // Same shape but unpacked — out.
      t({
        id: 'unpacked', processMacro: 'marketing',
        responsible: [{ email: 'me@x', name: 'M' }],
        deadline: new Date(NOW + D).toISOString(),
        isUnpacked: true,
        createdAt: new Date(NOW - 5 * D).toISOString(),
      }),
    ];
    const buckets = buildTriageBuckets(all, new Set(['marketing']), false, NOW);
    expect(buckets.length).toBe(1);
    expect(buckets[0].kind).toBe('aging');
    expect(buckets[0].tasks.map((x) => x.id)).toEqual(['aged']);
  });

  it('closed and archived never appear', () => {
    const all = [
      t({ id: 'c', status: 'closed' }),
      t({ id: 'a', status: 'archived' }),
    ];
    expect(buildTriageBuckets(all, new Set(), true, NOW)).toEqual([]);
  });

  it('within a bucket, newest gap first', () => {
    const all = [
      t({ id: 'old', createdAt: new Date(NOW - 10 * D).toISOString() }),
      t({ id: 'new', createdAt: new Date(NOW - 1 * D).toISOString() }),
    ];
    const b = buildTriageBuckets(all, new Set(), true, NOW)[0];
    expect(b.tasks.map((x) => x.id)).toEqual(['new', 'old']);
  });
});
