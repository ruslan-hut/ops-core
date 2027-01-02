import { Project, ProjectMilestone, TaskSummary } from '../../shared/models';
import { overdueForDoer } from '../../shared/task-overdue';
import { calendarDays, dayKey } from './map-rows';

export const periods = ['week', 'month', 'quarter', 'year'] as const;
export type Period = typeof periods[number];

/** A calendar period cut into cells: a day each, or a week from its Monday.
 *  Weeks at the edges are whole, so a week holds the same tasks everywhere. */
export interface OverviewGrid {
  period: Period;
  /** First and last day of the calendar period. */
  from: string;
  to: string;
  days: string[];
  cells: string[];
  /** Days in a cell. */
  step: 1 | 7;
}

const noon = (day: string) => new Date(day + 'T12:00:00');

export function periodStart(period: Period, day: string): string {
  const d = noon(day);
  if (period === 'week') return calendarDays(d, 0, 1)[0];
  if (period === 'month') d.setDate(1);
  if (period === 'quarter') d.setMonth(d.getMonth() - d.getMonth() % 3, 1);
  if (period === 'year') d.setMonth(0, 1);
  return dayKey(d);
}

/** The start of the period `way` periods from the one holding `day`. */
export function movePeriod(period: Period, day: string, way: number): string {
  const d = noon(periodStart(period, day));
  if (period === 'week') d.setDate(d.getDate() + 7 * way);
  else d.setMonth(d.getMonth() + way * { month: 1, quarter: 3, year: 12 }[period]);
  return dayKey(d);
}

export function overviewGrid(period: Period, day: string): OverviewGrid {
  const from = periodStart(period, day);
  const last = noon(movePeriod(period, from, 1));
  last.setDate(last.getDate() - 1);
  const to = dayKey(last);
  const step = period === 'week' || period === 'month' ? 1 : 7;
  const days: string[] = [];
  const end = step === 7 ? calendarDays(last, 0, 1)[6] : to;
  for (const d = noon(step === 7 ? periodStart('week', from) : from); dayKey(d) <= end; d.setDate(d.getDate() + 1)) {
    days.push(dayKey(d));
  }
  return { period, from, to, days, step, cells: days.filter((_, i) => i % step === 0) };
}

/** A row of the overview: open tasks by the cell their deadline falls in. */
export interface Heat {
  cells: ReadonlyMap<string, TaskSummary[]>;
  /** Everything in the cells. */
  period: TaskSummary[];
  /** Late on the doer's side, whatever period is shown. */
  late: TaskSummary[];
  undated: TaskSummary[];
}

export function heatOf(tasks: readonly TaskSummary[], grid: OverviewGrid, now = Date.now()): Heat {
  const cells = new Map<string, TaskSummary[]>();
  const heat = { cells, period: [] as TaskSummary[], late: [] as TaskSummary[], undated: [] as TaskSummary[] };
  const at = new Map(grid.days.map((day, i) => [day, grid.cells[Math.floor(i / grid.step)]]));
  for (const t of tasks) {
    if (!t.deadline) {
      heat.undated.push(t);
      continue;
    }
    if (overdueForDoer(t, now)) heat.late.push(t);
    const cell = at.get(dayKey(new Date(t.deadline)));
    if (!cell) continue;
    heat.period.push(t);
    const list = cells.get(cell);
    if (list) list.push(t); else cells.set(cell, [t]);
  }
  return heat;
}

/** The tasks behind a count: a cell's, or one of the row's own. */
export function tasksAt(heat: Heat, column: string): TaskSummary[] {
  return column === 'period' || column === 'late' || column === 'undated' ? heat[column] : heat.cells.get(column) ?? [];
}

/** Lowest count of each level. A week's top level is the overload the map
 *  reports: more than 15 tasks (projects.weeklyLimit). */
const LEVELS = { 1: [1, 2, 3, 4, 5], 7: [1, 3, 6, 10, 16] } as const;

/** 0 to 5. `share` widens the steps for a row that adds up many others. */
export function heatLevel(count: number, step: 1 | 7, share = 1): number {
  return LEVELS[step].filter((min, i) => count >= (i ? (min - 1) * share + 1 : 1)).length;
}

/** The ranges the levels stand for, for the legend. */
export function heatRanges(step: 1 | 7): string[] {
  return LEVELS[step].map((min, i, all) => {
    const max = all[i + 1] - 1;
    return i === all.length - 1 ? min + '+' : min === max ? String(min) : `${min}–${max}`;
  });
}

/** Open tasks by the person they wait on: each responsible and the owner once,
 *  as the overload check counts them (analytics.WorkloadAssignees). */
export function byPerson(tasks: readonly TaskSummary[]): Map<string, TaskSummary[]> {
  const people = new Map<string, TaskSummary[]>();
  for (const t of tasks) {
    const emails = new Set([...(t.responsible ?? []).map(p => p.email), t.ownerEmail].map(e => e?.toLowerCase()));
    for (const email of emails) {
      if (!email) continue;
      const list = people.get(email);
      if (list) list.push(t); else people.set(email, [t]);
    }
  }
  return people;
}

/** A project's life and milestones on the grid, in percent of its width. */
export function planOf(p: Project, grid: OverviewGrid) {
  const total = grid.days.length;
  const first = grid.days[0];
  const last = grid.days[total - 1];
  const milestones = p.milestones ?? [];
  const points = milestones.map(m => ({ m, day: grid.days.indexOf(m.date.slice(0, 10)) }))
    .filter(x => x.day >= 0).map(({ m, day }) => ({ m, left: (day + .5) * 100 / total }));
  const dates = milestones.map(m => m.date.slice(0, 10)).sort();
  const end = [dates.at(-1), p.endDate?.slice(0, 10)].filter(d => !!d).sort().at(-1);
  const start = [dates[0], (p.startDate || p.createdAt)?.slice(0, 10)].filter(d => !!d).sort()[0];
  if (!end || !start || end < first || start > last) return { points, line: null };
  const from = start < first ? 0 : (grid.days.indexOf(start) + .5) * 100 / total;
  const to = end > last ? 100 : (grid.days.indexOf(end) + .5) * 100 / total;
  return { points, line: to > from ? { left: from, width: to - from } : null };
}

export function milestoneStatus(m: ProjectMilestone, today: string): 'done' | 'late' | 'planned' {
  return m.doneAt ? 'done' : m.date.slice(0, 10) < today ? 'late' : 'planned';
}
