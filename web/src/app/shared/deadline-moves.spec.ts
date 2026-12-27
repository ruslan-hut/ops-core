import { DeadlineChange, Task } from './models';
import { deadlineSlippers, effectiveMoves } from './deadline-moves';

const now = Date.parse('2026-11-05T12:00:00Z');
const iso = (days: number) => new Date(now + days * 86_400_000).toISOString();
const mv = (from: number, to: number, at: number, by = 'x@x') =>
  ({ from: iso(from), to: iso(to), at: iso(at), by, via: 'edit' as const });
const task = (over: Partial<Task>): Task => ({
  id: 't', title: 'T', status: 'in_progress', priority: 'medium', responsible: [],
  ...over,
} as Task);

describe('effectiveMoves', () => {
  it('drops a move undone by the same person right away', () => {
    const a = mv(1, 3, -1);
    const undo = { from: iso(3), to: iso(1), at: new Date(Date.parse(a.at) + 60_000).toISOString(), by: 'x@x', via: 'edit' as const };
    expect(effectiveMoves([a, undo, mv(1, 4, 0)]).length).toBe(1);
  });
});

describe('deadlineSlippers', () => {
  it('counts moves in the window per responsible and flags a pattern', () => {
    const dev = { email: 'Dev@x', name: 'Dev' };
    const list = deadlineSlippers([
      task({ id: 'a', responsible: [dev], deadline: iso(5), deadlineChanges: [mv(1, 3, -5), mv(3, 5, -2)] }),
      task({ id: 'b', responsible: [dev], deadline: iso(-1), deadlineChanges: [mv(-3, -1, -4)] }),
      task({ id: 'c', responsible: [{ email: 'ok@x', name: 'Ok' }], deadline: iso(2), deadlineChanges: [mv(1, 2, -40)] }),
      task({ id: 'd', responsible: [{ email: 'one@x', name: 'One' }], deadline: iso(2), deadlineChanges: [mv(1, 2, -1)] }),
    ], now);
    expect(list.map((s) => s.email)).toEqual(['dev@x', 'one@x']);
    expect(list[0]).toEqual(jasmine.objectContaining({ moves: 3, tasksMoved: 2, overdue: 1, systemic: true, worstTaskId: 'a' }));
    expect(list[1].systemic).toBeFalse();
  });
});

describe('effectiveMoves and a return from review', () => {
  it('leaves out the time given back on a return from review', () => {
    const log = [
      { to: '2026-12-08T10:00:00Z', via: 'edit', by: 'a@x', at: '2026-12-07T09:00:00Z' },
      { from: '2026-12-08T10:00:00Z', to: '2026-12-10T10:00:00Z', via: 'review_return', by: 'lead@x', at: '2026-12-09T09:00:00Z' },
    ] as DeadlineChange[];
    expect(effectiveMoves(log).map((m) => m.via)).toEqual(['edit']);
  });
});
