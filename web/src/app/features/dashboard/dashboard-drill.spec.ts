import { Task } from '../../shared/models';
import { drillCounts, drillTasks } from './dashboard-drill';

const now = Date.parse('2026-11-05T12:00:00Z');
const iso = (d: number) => new Date(now + d * 86_400_000).toISOString();
const task = (id: string, over: Partial<Task>): Task => ({
  id, title: id, status: 'in_progress', priority: 'medium', responsible: [], history: [], ...over,
} as Task);

describe('dashboard drill', () => {
  const tasks = [
    task('late', { deadline: iso(-2) }),
    task('blk', { status: 'blocked', deadline: iso(3), history: [{ from: 'in_progress', to: 'blocked', by: 'x', at: iso(-4) }] }),
    task('rev', { status: 'awaiting_review', deadline: iso(1) }),
    task('done', { status: 'closed', deadline: iso(-3), history: [{ to: 'closed', by: 'x', at: iso(-1) }] }),
    task('arch', { status: 'archived', deadline: iso(-9) }),
    task('moved', { deadline: iso(5), deadlineChanges: [{ from: iso(2), to: iso(5), by: 'x', at: iso(-1), via: 'edit' }] }),
    task('oldmove', { deadline: iso(5), deadlineChanges: [{ from: iso(-40), to: iso(5), by: 'x', at: iso(-40), via: 'edit' }] }),
  ];

  it('counts each tile by the same rule as its list', () => {
    expect(drillCounts(tasks, now)).toEqual({ total: 6, done: 1, overdue: 1, blocked: 1, review: 1, moved: 1 });
    for (const k of ['total', 'done', 'overdue', 'blocked', 'review', 'moved'] as const) {
      expect(drillTasks(tasks, k, now).length).toBe(drillCounts(tasks, now)[k]);
    }
  });

  it('lists open work first, nearest deadline first', () => {
    const total = drillTasks(tasks, 'total', now).map((t) => t.id);
    expect(total[0]).toBe('late');
    expect(total[total.length - 1]).toBe('done');
    expect(drillTasks(tasks, 'overdue', now).map((t) => t.id)).toEqual(['late']);
  });
});
