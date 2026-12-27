import { Task, toSummary } from '../../shared/models';
import { groupMyTasks, recentlyDone } from './my-tasks.groups';

function task(id: string, over: Partial<Task>): Task {
  return { id, title: id, status: 'in_progress', responsible: [], createdBy: 'boss@x', ...over } as Task;
}

describe('groupMyTasks', () => {
  const me = 'Me@x';
  const tasks: Task[] = [
    task('handed-in', { status: 'awaiting_review', responsible: [{ email: 'dev@x', name: 'Dev' }], reviewer: { email: 'me@x', name: 'Me' } }),
    task('doing', { responsible: [{ email: 'me@x', name: 'Me' }] }),
    task('authored', { createdBy: 'me@x', responsible: [{ email: 'dev@x', name: 'Dev' }], reviewer: { email: 'me@x', name: 'Me' } }),
    task('watch', { responsible: [{ email: 'dev@x', name: 'Dev' }], participants: [{ email: 'me@x', name: 'Me' }] }),
    task('review-later', { responsible: [{ email: 'dev@x', name: 'Dev' }], reviewer: { email: 'me@x', name: 'Me' } }),
    task('not-mine', { responsible: [{ email: 'dev@x', name: 'Dev' }] }),
  ];

  it('puts each task in exactly one group', () => {
    const g = groupMyTasks(tasks, me);
    expect(g.review.map((t) => t.id)).toEqual(['handed-in']);
    expect(g.doing.map((t) => t.id)).toEqual(['doing', 'authored']);
    expect(g.watching.map((t) => t.id)).toEqual(['watch', 'review-later']);
  });

  it('leaves out closed and archived tasks', () => {
    const g = groupMyTasks([
      ...tasks,
      task('closed-mine', { status: 'closed', responsible: [{ email: 'me@x', name: 'Me' }] }),
      task('archived-authored', { status: 'archived', createdBy: 'me@x' }),
      task('closed-watched', { status: 'closed', watchers: [{ email: 'me@x', name: 'Me' }] }),
    ], me);
    const ids = [...g.review, ...g.doing, ...g.watching].map((t) => t.id);
    expect(ids).not.toContain('closed-mine');
    expect(ids).not.toContain('archived-authored');
    expect(ids).not.toContain('closed-watched');
    expect(ids.length).toBe(5);
  });

  it('shows nothing without a caller', () => {
    const g = groupMyTasks(tasks, '');
    expect(g.review.length + g.doing.length + g.watching.length).toBe(0);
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
