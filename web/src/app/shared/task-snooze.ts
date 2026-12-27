import { TaskSummary } from './models';

/**
 * The one place that reads a task's snooze, mirrored from `TaskSummary.Snoozed` /
 * `TaskSummary.SnoozeDue` server-side (api/internal/tasks/model.go). Both answers
 * come off the clock rather than off `snoozeWokeAt`, exactly as the server's
 * do: the sweeper runs every five minutes, and a task promised back at noon
 * must read as back at noon, not at 12:05.
 *
 * Asleep and come-back are the two halves of one field, and they are never
 * both true.
 */

/** Deferred to a moment that hasn't arrived: the task is asleep. */
export function taskSnoozed(t: TaskSummary, now = Date.now()): boolean {
  return !!t.snoozedUntil && new Date(t.snoozedUntil).getTime() > now;
}

/**
 * Deferred and the date has come: the task is waiting to be picked up or put
 * off again. It stays this way until a person answers it — that is what keeps
 * a reminder from being lost by not looking at it.
 */
export function taskSnoozeDue(t: TaskSummary, now = Date.now()): boolean {
  return !!t.snoozedUntil && new Date(t.snoozedUntil).getTime() <= now;
}
