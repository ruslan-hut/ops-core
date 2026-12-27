import { Task, TaskSummary, toSummary } from '../../shared/models';
import { HeldRow, MyTaskGroup, countMyTasks, groupMyTasks, myTaskOrder, recentlyDone } from './my-tasks.groups';

function task(id: string, over: Partial<Task>): Task {
  return { id, title: id, status: 'in_progress', responsible: [], createdBy: 'boss@x', ...over } as Task;
}
const dev = { email: 'dev@x', name: 'Dev' };
const meP = { email: 'me@x', name: 'Me' };

describe('groupMyTasks', () => {
  const me = 'Me@x';
  const ids = (g: { task: TaskSummary }[]) => g.map((r) => r.task.id);
  const sent = [{ kind: 'sent' as const, round: 1, by: 'boss@x', at: '' }];
  const tasks: Task[] = [
    task('handed-over', { status: 'awaiting_acceptance', responsible: [meP], acceptance: sent }),
    task('handed-in', { status: 'awaiting_review', responsible: [dev], reviewer: meP }),
    task('doing', { responsible: [meP] }),
    task('nobody', { createdBy: 'me@x' }),
    task('my-draft', { status: 'draft', createdBy: 'me@x', responsible: [dev] }),
    task('watch', { responsible: [dev], participants: [meP] }),
    task('authored-and-reviewed', { createdBy: 'me@x', responsible: [dev], reviewer: meP }),
    task('their-draft', { status: 'draft', responsible: [meP] }),
    task('only-authored', { createdBy: 'me@x', responsible: [dev] }),
    task('not-mine', { responsible: [dev] }),
  ];

  it('puts each task in exactly one group, and leaves out what the caller only wrote', () => {
    const g = groupMyTasks(tasks, me);
    expect(ids(g.accept)).toEqual(['handed-over']);
    expect(ids(g.review)).toEqual(['handed-in']);
    expect(ids(g.doing)).toEqual(['doing', 'nobody']);
    expect(ids(g.drafts)).toEqual(['my-draft']);
    expect(ids(g.watching)).toEqual(['watch', 'authored-and-reviewed', 'their-draft']);
  });

  it('leaves out closed and archived tasks, and everything without a caller', () => {
    const closed = [
      task('closed-mine', { status: 'closed', responsible: [meP] }),
      task('archived-authored', { status: 'archived', createdBy: 'me@x' }),
    ];
    expect(Object.values(groupMyTasks(closed, me)).flat()).toEqual([]);
    expect(Object.values(groupMyTasks(tasks, '')).flat()).toEqual([]);
  });

  describe('a held row', () => {
    const order = myTaskOrder('status');
    const hold = (t: Task, group: MyTaskGroup) => new Map<string, HeldRow>([[t.id, { group, before: t }]]);
    const before = task('b', { status: 'awaiting_start', responsible: [meP] });
    const rest = [task('a', { responsible: [meP] }), task('c', { status: 'awaiting_review', responsible: [meP] })];

    it('keeps its place through a status change', () => {
      const moved = { ...before, status: 'blocked' as const };
      expect(ids(groupMyTasks([...rest, moved], me, order).doing)).toEqual(['b', 'a', 'c']);
      expect(ids(groupMyTasks([...rest, moved], me, order, hold(before, 'doing')).doing)).toEqual(['a', 'b', 'c']);
    });

    it('counts where its task is now', () => {
      const taken = task('t', { status: 'awaiting_start', responsible: [meP] });
      expect(countMyTasks([taken, ...rest], me)).toEqual({ accept: 0, review: 0, doing: 3, drafts: 0, watching: 0 });
      expect(groupMyTasks([taken], me, order, hold(taken, 'accept')).accept.length).toBe(1);
    });

    it('stays after its group is done with it, uncounted', () => {
      const review = tasks[1];
      const g = groupMyTasks([{ ...review, status: 'closed' }], me, order, hold(review, 'review'));
      expect(g.review.map((r) => [r.task.id, r.live])).toEqual([['handed-in', false]]);
    });

    it('gives way when the task comes back for a decision', () => {
      const now = { ...before, status: 'awaiting_review' as const, responsible: [dev], reviewer: meP };
      const g = groupMyTasks([now], me, order, hold(before, 'doing'));
      expect(ids(g.review)).toEqual(['b']);
      expect(g.doing).toEqual([]);
    });

    it('goes when the task is deleted', () => {
      const g = groupMyTasks([{ ...before, status: 'archived' }], me, order, hold(before, 'doing'));
      expect(g.doing).toEqual([]);
    });
  });
});

describe('myTaskOrder', () => {
  const now = Date.parse('2026-11-20T10:00:00Z');
  const sorted = (mode: Parameters<typeof myTaskOrder>[0], group: MyTaskGroup, list: Task[]) =>
    [...list].sort((a, b) => myTaskOrder(mode, now)(a, b, group)).map((t) => t.id);

  it('puts late work the caller does above the rest, and only there', () => {
    const list = [
      task('stuck', { status: 'blocked', deadline: '2026-12-24T10:00:00Z' }),
      task('late', { status: 'awaiting_start', deadline: '2026-11-18T10:00:00Z' }),
      task('late-stuck', { status: 'blocked', deadline: '2026-11-19T10:00:00Z' }),
      task('handed-in', { status: 'awaiting_review', deadline: '2026-11-01T10:00:00Z' }),
    ];
    expect(sorted('status', 'doing', list)).toEqual(['late-stuck', 'late', 'stuck', 'handed-in']);
    expect(sorted('status', 'watching', list)).toEqual(['late-stuck', 'stuck', 'late', 'handed-in']);
  });

  it('breaks ties by deadline, then priority; no deadline goes last', () => {
    const list = [
      task('none', {}),
      task('late', { deadline: '2026-12-30T10:00:00Z', priority: 'low' }),
      task('soon-low', { deadline: '2026-12-24T10:00:00Z', priority: 'low' }),
      task('soon-high', { deadline: '2026-12-24T10:00:00Z', priority: 'high' }),
      task('stuck', { status: 'blocked', deadline: '2027-01-24T10:00:00Z' }),
    ];
    expect(sorted('status', 'doing', list)).toEqual(['stuck', 'soon-high', 'soon-low', 'late', 'none']);
    expect(sorted('priority', 'doing', list).slice(0, 2)).toEqual(['soon-high', 'soon-low']);
  });

  it('puts the longest-waiting review first', () => {
    const list = [
      task('new', { deadline: '2026-12-01T10:00:00Z', reviewRequestedAt: '2026-12-20T10:00:00Z' }),
      task('old', { deadline: '2026-12-25T10:00:00Z', reviewRequestedAt: '2026-12-10T10:00:00Z' }),
    ];
    expect(sorted('status', 'review', list)).toEqual(['old', 'new']);
  });
});

describe('recentlyDone', () => {
  const now = Date.parse('2026-11-13T12:00:00Z');
  const closed = (id: string, at: string, over: Partial<Task> = {}): Task => task(id, {
    status: 'closed', responsible: [{ email: 'me@x', name: 'Me' }],
    history: [{ to: 'closed', by: 'me@x', at }], ...over,
  });

  it('lists what the caller closed within the window, newest first', () => {
    const list = recentlyDone([
      closed('mon', '2026-11-09T10:00:00Z'),
      closed('thu', '2026-11-12T10:00:00Z'),
      closed('old', '2026-11-01T10:00:00Z'),
      closed('theirs', '2026-11-12T10:00:00Z', { responsible: [{ email: 'dev@x', name: 'Dev' }] }),
      closed('deleted', '2026-11-12T10:00:00Z', { status: 'archived' }),
      task('open', { responsible: [{ email: 'me@x', name: 'Me' }] }),
    ].map(toSummary), 'Me@x', now);
    expect(list.map((t) => t.id)).toEqual(['thu', 'mon']);
  });

  it('dates a reopened task by its last close', () => {
    const t = closed('again', '2026-11-12T10:00:00Z');
    t.history = [{ to: 'closed', by: 'me@x', at: '2026-10-01T10:00:00Z' }, { from: 'closed', to: 'awaiting_review', by: 'boss@x', at: '2026-11-11T10:00:00Z' }, ...t.history];
    expect(recentlyDone([toSummary(t)], 'me@x', now).length).toBe(1);
  });
});
