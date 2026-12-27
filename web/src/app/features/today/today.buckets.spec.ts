import { buildTodayBuckets, buildWeekAhead } from './today.component';
import { Task } from '../../shared/models';

/** Today's bucketing is the screen's entire value — pin it. Buckets
 *  claim tasks top-to-bottom (a task appears in at most one), and the
 *  week list excludes anything already claimed. */
describe('buildTodayBuckets', () => {
  const NOW = new Date('2026-06-15T10:00:00Z').getTime();
  const H = 3_600_000;
  const D = 24 * H;

  const t = (over: Partial<Task>): Task => ({
    id: over.id ?? Math.random().toString(36).slice(2),
    title: 't', why: '', successCriteria: '',
    status: 'in_progress', priority: 'medium',
    responsible: [{ email: 'me@x', name: 'Me' }],
    steps: [], checkins: [], escalations: [], comments: [], history: [],
    createdBy: 'boss@x', createdAt: '', updatedAt: '',
    ...over,
  } as Task);

  it('splits overdue vs due-today vs week by deadline', () => {
    const all = [
      t({ id: 'over', deadline: new Date(NOW - 2 * D).toISOString() }),
      t({ id: 'today', deadline: new Date(NOW + 2 * H).toISOString() }),
      t({ id: 'week', deadline: new Date(NOW + 3 * D).toISOString() }),
    ];
    const buckets = buildTodayBuckets(all, 'me@x', NOW);
    const byKind = Object.fromEntries(buckets.map((b) => [b.kind, b.tasks.map((x) => x.id)]));
    expect(byKind['overdue']).toEqual(['over']);
    expect(byKind['dueToday']).toEqual(['today']);

    const claimed = new Set(buckets.flatMap((b) => b.tasks.map((x) => x.id)));
    expect(buildWeekAhead(all, 'me@x', NOW, claimed).map((x) => x.id)).toEqual(['week']);
  });

  it('reviewMine catches tasks awaiting my review; having written one is not enough', () => {
    const all = [t({
      id: 'rev', status: 'awaiting_review',
      reviewer: { email: 'me@x', name: 'M' },
      responsible: [{ email: 'worker@x', name: 'W' }],
    }), t({
      id: 'mine', status: 'awaiting_review',
      createdBy: 'me@x',
      responsible: [{ email: 'worker@x', name: 'W' }],
    })];
    const buckets = buildTodayBuckets(all, 'me@x', NOW);
    expect(buckets.length).toBe(1);
    expect(buckets[0].kind).toBe('reviewMine');
    expect(buckets[0].tasks.map((x) => x.id)).toEqual(['rev']);
  });

  it('work handed in for review is not overdue, due today or due this week for the doer', () => {
    const all = [
      t({ id: 'late', status: 'awaiting_review', reviewer: { email: 'lead@x', name: 'L' },
        deadline: new Date(NOW - 2 * D).toISOString() }),
      t({ id: 'today', status: 'awaiting_review', reviewer: { email: 'lead@x', name: 'L' },
        deadline: new Date(NOW + 2 * H).toISOString() }),
      t({ id: 'week', status: 'awaiting_review', reviewer: { email: 'lead@x', name: 'L' },
        deadline: new Date(NOW + 3 * D).toISOString() }),
    ];
    const buckets = buildTodayBuckets(all, 'me@x', NOW);
    expect(buckets).toEqual([]);
    expect(buildWeekAhead(all, 'me@x', NOW, new Set())).toEqual([]);
  });

  it('a review past its deadline stays in the reviewer\'s review bucket', () => {
    const all = [t({
      id: 'rev', status: 'awaiting_review', reviewer: { email: 'me@x', name: 'M' },
      responsible: [{ email: 'worker@x', name: 'W' }],
      deadline: new Date(NOW - 2 * D).toISOString(),
      reviewRequestedAt: new Date(NOW - 3 * D).toISOString(),
    })];
    expect(buildTodayBuckets(all, 'me@x', NOW).map((b) => b.kind)).toEqual(['reviewMine']);
  });

  it('a task claims only its most urgent bucket', () => {
    // Blocked AND overdue → overdue wins (it is listed first).
    const all = [t({ id: 'x', status: 'blocked', deadline: new Date(NOW - D).toISOString() })];
    const buckets = buildTodayBuckets(all, 'me@x', NOW);
    expect(buckets.map((b) => b.kind)).toEqual(['overdue']);
  });

  it('ignores closed/archived and other people\'s tasks', () => {
    const all = [
      t({ id: 'closed', status: 'closed', deadline: new Date(NOW - D).toISOString() }),
      t({ id: 'foreign', responsible: [{ email: 'other@x', name: 'O' }], deadline: new Date(NOW - D).toISOString() }),
    ];
    expect(buildTodayBuckets(all, 'me@x', NOW)).toEqual([]);
  });

  it('a task waiting for my acceptance is the decision, before its deadline', () => {
    const all = [
      t({
        id: 'acc', status: 'awaiting_acceptance', deadline: new Date(NOW - D).toISOString(),
        acceptance: [{ kind: 'sent', round: 1, by: 'boss@x', at: '' }],
      }),
      t({
        id: 'ret', status: 'draft', createdBy: 'me@x', responsible: [{ email: 'dev@x', name: 'D' }],
        acceptance: [
          { kind: 'sent', round: 1, by: 'me@x', at: '' },
          { kind: 'returned', round: 1, by: 'dev@x', at: '', reason: 'unclear', note: 'what?' },
        ],
      }),
    ];
    const buckets = buildTodayBuckets(all, 'me@x', NOW);
    expect(buckets.map((b) => [b.kind, b.tasks.map((x) => x.id)])).toEqual([
      ['acceptMine', ['acc']],
      ['returnedMine', ['ret']],
    ]);
  });

  // A snooze silences the nudges, never the commitments.
  it('keeps a sleeping task out of the nudge buckets and lists it under snoozed', () => {
    const asleep = new Date(NOW + 2 * D).toISOString();
    const all = [
      t({ id: 'stuck', status: 'blocked' }),
      t({ id: 'stuck-asleep', status: 'blocked', snoozedUntil: asleep }),
      t({ id: 'ready', status: 'awaiting_start' }),
      t({ id: 'ready-asleep', status: 'awaiting_start', snoozedUntil: asleep }),
    ];
    const byKind = Object.fromEntries(
      buildTodayBuckets(all, 'me@x', NOW).map((b) => [b.kind, b.tasks.map((x) => x.id)]));
    expect(byKind['blocked']).toEqual(['stuck']);
    expect(byKind['startReady']).toEqual(['ready']);
    expect(byKind['snoozed']).toEqual(['stuck-asleep', 'ready-asleep']);
  });

  it('a deadline outranks a snooze: late is late while it sleeps', () => {
    const all = [t({
      id: 'late', deadline: new Date(NOW - D).toISOString(),
      snoozedUntil: new Date(NOW + 2 * D).toISOString(),
    })];
    const byKind = Object.fromEntries(
      buildTodayBuckets(all, 'me@x', NOW).map((b) => [b.kind, b.tasks.map((x) => x.id)]));
    expect(byKind['overdue']).toEqual(['late']);
    expect(byKind['snoozed']).toBeUndefined();
  });

  // The date passing is what surfaces it — not the server's sweep, which may
  // be up to five minutes behind.
  it('surfaces a task whose snooze has run out, ahead of review and the nudges', () => {
    const all = [
      t({ id: 'back', snoozedUntil: new Date(NOW - 1).toISOString() }),
      t({ id: 'back-swept', snoozedUntil: new Date(NOW - H).toISOString(),
          snoozeWokeAt: new Date(NOW - H).toISOString() }),
      t({ id: 'ready', status: 'awaiting_start' }),
    ];
    const buckets = buildTodayBuckets(all, 'me@x', NOW);
    expect(buckets.map((b) => b.kind)).toEqual(['snoozeDue', 'startReady']);
    expect(buckets[0].tasks.map((x) => x.id)).toEqual(['back-swept', 'back']);
  });

  it('a snoozed task of somebody else is in none of my buckets', () => {
    const all = [t({
      id: 'theirs', responsible: [{ email: 'other@x', name: 'O' }],
      snoozedUntil: new Date(NOW - H).toISOString(),
    })];
    expect(buildTodayBuckets(all, 'me@x', NOW)).toEqual([]);
  });

  it('empty buckets are dropped; empty email yields nothing', () => {
    expect(buildTodayBuckets([], 'me@x', NOW)).toEqual([]);
    expect(buildTodayBuckets([t({})], '', NOW)).toEqual([]);
  });
});
