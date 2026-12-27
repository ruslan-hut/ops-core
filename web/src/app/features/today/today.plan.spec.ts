import { Task } from '../../shared/models';
import { dayFromParam, noStartThisWeek, planCount, planFor, planWeek } from './today.plan';

const now = new Date(2026, 10, 6, 10, 0); // Fri 06.11.2026 10:00
const at = (days: number, h = 18) => { const d = new Date(now); d.setDate(d.getDate() + days); d.setHours(h, 0, 0, 0); return d.toISOString(); };
const me = { email: 'Me@x', name: 'Me' };
const task = (id: string, over: Partial<Task>): Task => ({
  id, title: id, status: 'in_progress', priority: 'medium', responsible: [me], ...over,
} as Task);

describe('today plan', () => {
  const tasks = [
    task('dueTomorrow', { deadline: at(1) }),
    task('startTomorrow', { startDate: at(1, 9), deadline: at(4) }),
    task('bothTomorrow', { startDate: at(1, 9), deadline: at(1) }),
    task('noStart', { deadline: at(3) }),
    task('closed', { status: 'closed', deadline: at(1) }),
    task('someoneElse', { deadline: at(1), responsible: [{ email: 'x@x', name: 'X' }] }),
  ];

  it('splits a day into start and due, mine and open only', () => {
    const p = planFor(tasks, 'me@x', new Date(2026, 10, 7, 15));
    expect(p.due.map((t) => t.id)).toEqual(['dueTomorrow', 'bothTomorrow']);
    expect(p.start.map((t) => t.id)).toEqual(['startTomorrow']);
    expect(planCount(p)).toBe(3);
  });

  it('lays out seven days from today', () => {
    const w = planWeek(tasks, 'me@x', now);
    expect(w.length).toBe(7);
    expect(w[0].day.getDate()).toBe(6);
    expect(planCount(w)).toBe(5); // 3 tomorrow + noStart due + startTomorrow due on day 4
  });

  it('finds this week\'s tasks with no start date', () => {
    expect(noStartThisWeek(tasks, 'me@x', now).map((t) => t.id)).toEqual(['dueTomorrow', 'noStart']);
  });

  it('reads the day param', () => {
    expect(dayFromParam('week')).toBe('week');
    expect(dayFromParam('nope')).toBe('today');
    expect(dayFromParam(null)).toBe('today');
  });
});
