import { DeadlineChange, Escalation, Task } from '../../shared/models';
import { buildTimeline, groupByDay, localDay, quoteText, timelineCounts } from './task-timeline';

/** Minimal task with only the event arrays the timeline reads. */
const task = (over: Partial<Task>): Task => ({
  id: 't1', title: 'T', why: '', successCriteria: '',
  status: 'in_progress', priority: 'medium',
  responsible: [], watchers: [], isUnpacked: false,
  steps: [], checkins: [], escalations: [], comments: [], history: [],
  createdBy: 'boss@x', createdAt: '2026-06-01T09:00:00Z', updatedAt: '',
  ...over,
} as Task);

describe('buildTimeline', () => {
  const full = task({
    comments: [{ id: 'c1', author: 'a@x', name: 'A', text: 'hello', at: '2026-06-01T12:00:00Z' }],
    checkins: [{
      id: 'k1', author: 'b@x', name: 'B', progress: 'half done',
      nextStep: 'finish', at: '2026-06-01T13:00:00Z',
    }],
    escalations: [{
      id: 'e1', level: 2, reason: 'blocked on design',
      initiator: 'c@x', initiatorName: 'C', createdAt: '2026-06-01T14:00:00Z',
    }],
    history: [{ to: 'in_progress', by: 'a@x', at: '2026-06-01T11:00:00Z' }],
  });

  it('files deadline moves with the history, dates and reason kept', () => {
    const t = task({
      history: [{ to: 'in_progress', by: 'a@x', at: '2026-06-01T11:00:00Z' }],
      deadlineChanges: [{
        from: '2026-06-05T15:00:00Z', to: '2026-06-08T15:00:00Z', by: 'a@x', byName: 'A',
        at: '2026-06-02T10:00:00Z', via: 'request', reason: 'supplier late',
      }],
    });
    const rows = buildTimeline(t, 'history');
    expect(rows.map((i) => i.kind)).toEqual(['deadline', 'history']);
    expect(rows[0]).toEqual(jasmine.objectContaining({
      name: 'A', from: '2026-06-05T15:00:00Z', to: '2026-06-08T15:00:00Z', via: 'request', reason: 'supplier late',
    }));
    expect(buildTimeline(t, 'comment').length).toBe(0);
  });

  it('files people changes with the history: who, the list, added and removed', () => {
    const t = task({
      history: [{ to: 'in_progress', by: 'a@x', at: '2026-06-01T11:00:00Z' }],
      peopleChanges: [{
        field: 'responsible', added: [{ email: 'c@x', name: 'C' }], removed: [{ email: 'a@x', name: 'A' }],
        by: 'lead@x', byName: 'Lead', at: '2026-06-03T09:00:00Z',
      }],
    });
    const rows = buildTimeline(t, 'history');
    expect(rows.map((i) => i.kind)).toEqual(['people', 'history']);
    expect(rows[0].name).toBe('Lead');
    expect(rows[0].people?.field).toBe('responsible');
    expect(rows[0].people?.added?.[0].email).toBe('c@x');
    expect(rows[0].people?.removed?.[0].email).toBe('a@x');
    expect(buildTimeline(t, 'comment').length).toBe(0);
  });

  it('puts what happened on the parts into the whole job\'s feed', () => {
    const part = task({
      id: 'p1', title: 'Part', parentId: 't1', responsible: [{ email: 'd@x', name: 'Doer' }],
      history: [{ to: 'draft', by: 'boss@x', at: '2026-06-01T10:00:00Z' }, { from: 'draft', to: 'in_progress', by: 'd@x', at: '2026-06-02T10:00:00Z' }],
      steps: [{ id: 's', title: 'Photos', done: true, doneBy: 'd@x', doneAt: '2026-06-03T10:00:00Z' }, { id: 's2', title: 'Open', done: false }],
      deadlineChanges: [{ from: '2026-06-05T15:00:00Z', to: '2026-06-06T15:00:00Z', by: 'd@x', at: '2026-06-04T10:00:00Z', via: 'edit' }],
    });
    const rows = buildTimeline(task({}), 'parts', [part]);
    expect(rows.map((r) => r.action)).toEqual(['deadline', 'step', 'moved', 'created']);
    expect(rows[1]).toEqual(jasmine.objectContaining({ name: 'Doer', step: 'Photos', part: { id: 'p1', title: 'Part' } }));
    expect(buildTimeline(task({}), 'comment', [part]).length).toBe(0);
  });

  it('merges every kind of event into one feed', () => {
    expect(buildTimeline(full).map((i) => i.kind))
      .toEqual(['escalation', 'checkin', 'comment', 'history']);
  });

  it('orders newest first', () => {
    const ats = buildTimeline(full).map((i) => i.at);
    expect(ats).toEqual([...ats].sort().reverse());
  });

  it('carries the source object for the rich rows', () => {
    const [esc, chk] = buildTimeline(full);
    // Both render markup with fields the flat row shape does not carry.
    expect(chk.checkin?.nextStep).toBe('finish');
    expect(esc.escalation?.level).toBe(2);
  });

  it('drops an empty history `from` rather than rendering an empty arm', () => {
    const t = task({ history: [{ from: '', to: 'draft', by: 'a@x', at: '2026-06-01T10:00:00Z' }] });
    expect(buildTimeline(t)[0].from).toBeUndefined();
  });

  it('names the history actor: stamped name, then a person the task knows, then the email', () => {
    const t = task({
      responsible: [{ email: 'r@x', name: 'Resp' }],
      history: [
        { to: 'closed', by: 'chief@x', byName: 'Chief', at: '2026-06-01T15:00:00Z' },
        { to: 'awaiting_review', by: 'R@x', at: '2026-06-01T14:00:00Z' },
        { to: 'in_progress', by: 'stranger@x', at: '2026-06-01T13:00:00Z' },
      ],
    });
    expect(buildTimeline(t, 'history').map((i) => i.name ?? i.author))
      .toEqual(['Chief', 'Resp', 'stranger@x']);
  });

  it('marks a comment its author edited', () => {
    const t = task({ comments: [
      { id: 'c1', author: 'a@x', name: 'A', text: 'v2', at: '2026-06-01T12:00:00Z', editedAt: '2026-06-01T12:05:00Z' },
      { id: 'c2', author: 'a@x', name: 'A', text: 'as posted', at: '2026-06-01T12:01:00Z' },
    ] });
    const byId = new Map(buildTimeline(t).map((i) => [i.id, i.edited]));
    expect(byId.get('c1')).toBeTrue();
    expect(byId.get('c2')).toBeFalse();
  });

  it('filters to one kind', () => {
    expect(buildTimeline(full, 'escalation').map((i) => i.kind)).toEqual(['escalation']);
    expect(buildTimeline(full, 'comment').map((i) => i.kind)).toEqual(['comment']);
    expect(buildTimeline(full, 'history').map((i) => i.kind)).toEqual(['history']);
  });

  it('survives a task whose arrays are missing', () => {
    // Older documents, and anything hand-built in a test, can arrive without
    // them; the feed should be empty rather than throw.
    const bare = { ...task({}), comments: undefined, checkins: undefined,
                   escalations: undefined, history: undefined } as unknown as Task;
    expect(buildTimeline(bare)).toEqual([]);
  });
});

describe('escalation resolved with a new deadline', () => {
  const escalation = (over: Partial<Escalation>): Escalation => ({
    id: 'e1', level: 2, reason: 'missed', initiator: 'system', initiatorName: 'Auto-escalation',
    createdAt: '2026-12-01T09:00:00Z', resolvedAt: '2026-12-04T15:13:00.120Z', resolution: 'new plan',
    ...over,
  });
  const move = (over: Partial<DeadlineChange> = {}): DeadlineChange => ({
    from: '2026-12-04T16:00:00Z', to: '2026-12-11T16:00:00Z', by: 'roman@x', byName: 'Roman',
    at: '2026-12-04T15:13:00.120Z', via: 'escalation', reason: 'new plan', ...over,
  });

  it('is one row: who resolved it and the move, no deadline row beside it', () => {
    const t = task({
      escalations: [escalation({ resolvedBy: 'roman@x', resolvedByName: 'Roman' })],
      deadlineChanges: [move()],
    });
    const rows = buildTimeline(t);
    expect(rows.map((i) => i.kind)).toEqual(['escalation']);
    expect(rows[0]).toEqual(jasmine.objectContaining({
      resolvedBy: 'Roman', resolvedBySystem: false,
      deadlineMove: { from: '2026-12-04T16:00:00Z', to: '2026-12-11T16:00:00Z' },
    }));
  });

  it('folds an old resolution with no author, taking the author from the move a few ms apart', () => {
    const t = task({
      escalations: [escalation({ resolvedAt: '2026-12-04T15:13:00.118Z' })],
      deadlineChanges: [move()],
    });
    const rows = buildTimeline(t);
    expect(rows.map((i) => i.kind)).toEqual(['escalation']);
    expect(rows[0].resolvedBy).toBe('Roman');
    expect(rows[0].deadlineMove?.to).toBe('2026-12-11T16:00:00Z');
  });

  it('leaves both rows when nothing pairs them, and the old resolution without an author', () => {
    const t = task({
      escalations: [escalation({})],
      deadlineChanges: [move({ at: '2026-12-04T15:20:00Z' }), move({ via: 'edit' })],
    });
    const rows = buildTimeline(t);
    expect(rows.map((i) => i.kind).sort()).toEqual(['deadline', 'deadline', 'escalation']);
    const esc = rows.find((i) => i.kind === 'escalation')!;
    expect(esc.resolvedBy).toBeUndefined();
    expect(esc.deadlineMove).toBeUndefined();
  });

  it('pairs each move once, nearest first', () => {
    const t = task({
      escalations: [
        escalation({ id: 'a', resolvedAt: '2026-12-04T15:13:00.000Z' }),
        escalation({ id: 'b', resolvedAt: '2026-12-04T15:13:01.000Z' }),
      ],
      deadlineChanges: [move({ at: '2026-12-04T15:13:00.900Z', to: '2026-12-12T16:00:00Z' })],
    });
    const rows = buildTimeline(t, 'escalation');
    expect(rows.find((i) => i.id === 'b')!.deadlineMove?.to).toBe('2026-12-12T16:00:00Z');
    expect(rows.find((i) => i.id === 'a')!.deadlineMove).toBeUndefined();
  });

  it('says the system resolved it when no person did', () => {
    const t = task({ escalations: [escalation({ resolvedBy: 'system', resolvedByName: 'Auto-escalation' })] });
    const [row] = buildTimeline(t);
    expect(row.resolvedBySystem).toBeTrue();
    expect(row.resolvedBy).toBeUndefined();
  });

  it('keeps the move in the history filter folded too', () => {
    const t = task({ escalations: [escalation({ resolvedBy: 'roman@x' })], deadlineChanges: [move()] });
    expect(buildTimeline(t, 'history')).toEqual([]);
  });
});

describe('timelineCounts', () => {
  it('counts each kind', () => {
    const t = task({
      comments: [
        { id: 'c1', author: 'a', name: 'A', text: 'x', at: '2026-06-01T12:00:00Z' },
        { id: 'c2', author: 'a', name: 'A', text: 'y', at: '2026-06-01T12:01:00Z' },
      ],
      escalations: [{
        id: 'e1', level: 1, reason: 'r', initiator: 'a', initiatorName: 'A',
        createdAt: '2026-06-01T12:02:00Z',
      }],
    });
    expect(timelineCounts(t)).toEqual({ comment: 2, checkin: 0, escalation: 1 });
  });
});

describe('field changes and days', () => {
  it('files field changes with the history, carrying the status and role', () => {
    const t = task({
      history: [{ to: 'in_progress', by: 'a@x', at: '2026-06-01T11:00:00Z' }],
      fieldChanges: [{
        field: 'priority', from: 'medium', to: 'high', by: 'chief@x', byName: 'Chief',
        at: '2026-06-02T08:00:00Z', status: 'in_progress', role: 'chief',
      }],
    });
    const rows = buildTimeline(t, 'history');
    expect(rows.map((i) => i.kind)).toEqual(['field', 'history']);
    expect(rows[0]).toEqual(jasmine.objectContaining({ name: 'Chief', status: 'in_progress', role: 'chief' }));
    expect(rows[0].change?.to).toBe('high');
    expect(buildTimeline(t, 'comment').length).toBe(0);
  });

  it('groups a feed by the local day, keeping its order', () => {
    const at = (d: number, h: number) => new Date(2026, 5, d, h, 0).toISOString();
    const days = groupByDay([
      { kind: 'history', at: at(3, 18) }, { kind: 'comment', at: at(3, 9) },
      { kind: 'history', at: at(2, 23) }, { kind: 'history', at: at(1, 0) },
    ]);
    expect(days.map((d) => d.day)).toEqual(['2026-06-03', '2026-06-02', '2026-06-01']);
    expect(days[0].items.map((i) => i.kind)).toEqual(['history', 'comment']);
    expect(localDay('nope')).toBe('');
  });
});

describe('quoteText', () => {
  it('reads a stored HTML description as text', () => {
    expect(quoteText('<p>First &amp;gt; second</p><p>Line<br>new&nbsp;end</p>'))
      .toBe('First &gt; second\nLine\nnew end');
  });

  it('keeps lists, drops a tag the cut left open', () => {
    expect(quoteText('<ul><li>one</li><li>two &lt;3&gt;</li></ul><p class="x')).toBe('- one\n- two <3>');
  });

  it('passes plain text through', () => {
    expect(quoteText('  why: a < b, plain text \n')).toBe('why: a < b, plain text');
    expect(quoteText('A & B')).toBe('A & B');
  });

  it('does not run markup', () => {
    expect(quoteText('<img src=x onerror="alert(1)">x&#33;')).toBe('x!');
  });
});
