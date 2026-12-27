import { TaskSummary } from '../../shared/models';

/**
 * Today's day switch — "Today / Tomorrow / Week" — and what each day
 * holds for me: what to START (the task's start date falls on it) and what is
 * DUE (its deadline does). A deadline says when to hand work in; a start date
 * says when to pick it up, and a week-long task without one gives no hint of
 * when that is. Pure, so the day arithmetic is spec'd without a component.
 *
 * Only open tasks I am responsible for. A task starting and due the same day
 * shows once, under "due".
 */
export type PlanDay = 'today' | 'tomorrow' | 'week';
export const PLAN_DAYS: readonly PlanDay[] = ['today', 'tomorrow', 'week'];

export interface DayPlan {
  /** Midnight of the day, local time. */
  day: Date;
  start: TaskSummary[];
  due: TaskSummary[];
}

const DAY_MS = 86_400_000;

export function dayStart(d: Date | number): Date {
  const x = new Date(d);
  x.setHours(0, 0, 0, 0);
  return x;
}

function addDays(d: Date, n: number): Date {
  const x = new Date(d);
  x.setDate(x.getDate() + n);
  return x;
}

function mine(t: TaskSummary, me: string): boolean {
  return t.status !== 'closed' && t.status !== 'archived' &&
    (t.responsible ?? []).some((p) => (p.email ?? '').toLowerCase() === me);
}

function inDay(iso: string | undefined, day: Date): boolean {
  if (!iso) return false;
  const ms = Date.parse(iso);
  return ms >= day.getTime() && ms < addDays(day, 1).getTime();
}

/** One day's plan. */
export function planFor(all: readonly TaskSummary[], meEmail: string, day: Date): DayPlan {
  const me = meEmail.toLowerCase();
  const d = dayStart(day);
  const due = all.filter((t) => mine(t, me) && inDay(t.deadline, d))
    .sort((a, b) => Date.parse(a.deadline!) - Date.parse(b.deadline!));
  const dueIds = new Set(due.map((t) => t.id));
  const start = all.filter((t) => mine(t, me) && !dueIds.has(t.id) && inDay(t.startDate, d))
    .sort((a, b) => (Date.parse(a.deadline ?? '') || Infinity) - (Date.parse(b.deadline ?? '') || Infinity));
  return { day: d, start, due };
}

/** Seven days from today, today first. */
export function planWeek(all: readonly TaskSummary[], meEmail: string, now: Date): DayPlan[] {
  const today = dayStart(now);
  return Array.from({ length: 7 }, (_, i) => planFor(all, meEmail, addDays(today, i)));
}

/** How many things a day (or the week) holds, for the switch's counts. */
export function planCount(p: DayPlan | DayPlan[]): number {
  return (Array.isArray(p) ? p : [p]).reduce((n, d) => n + d.start.length + d.due.length, 0);
}

/** Open tasks of mine due this week with no start date — "when do I begin?"
 *  is exactly what the start date is for. */
export function noStartThisWeek(all: readonly TaskSummary[], meEmail: string, now: Date): TaskSummary[] {
  const me = meEmail.toLowerCase();
  const from = dayStart(now).getTime();
  const to = from + 7 * DAY_MS;
  return all.filter((t) => mine(t, me) && !t.startDate && t.deadline &&
    Date.parse(t.deadline) >= from && Date.parse(t.deadline) < to);
}

/** Read `?day=` — anything unknown is today. */
export function dayFromParam(v: string | null | undefined): PlanDay {
  return (PLAN_DAYS as readonly string[]).includes(v ?? '') ? (v as PlanDay) : 'today';
}
