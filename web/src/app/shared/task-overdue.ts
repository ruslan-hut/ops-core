
/**
 * Overdue, for the doer and for the reviewer — the client's mirror of the
 * server's tasks.Task.OverdueForDoer / ReviewOverdue (api/internal/tasks/overdue.go).
 * The server decides what escalates; these only say how a row is drawn.
 */

/** The fields the rules read; a task, or a brief of one from a report. */
export interface OverdueFields {
  status: string;
  deadline?: string;
  reviewRequestedAt?: string;
}

/** Whether the deadline is the doers' to keep: the task is open and not
 *  handed in for review. Work waiting on its reviewer is no longer late on the
 *  doer's side. */
export function deadlineOnDoer(t: Pick<OverdueFields, 'status'>): boolean {
  return t.status !== 'closed' && t.status !== 'archived' && t.status !== 'awaiting_review';
}

/** Past its deadline while the work is still the doers'. */
export function overdueForDoer(t: OverdueFields, now: number = Date.now()): boolean {
  return !!t.deadline && Date.parse(t.deadline) < now && deadlineOnDoer(t);
}

/** The same wall-clock time on the next working day, Monday to Friday, in the
 *  browser's zone (the team's: OpsCore's). The server counts in its configured
 *  working days; this is the display copy. */
export function addWorkday(ms: number): number {
  const d = new Date(ms);
  do {
    d.setDate(d.getDate() + 1);
  } while (d.getDay() === 0 || d.getDay() === 6);
  return d.getTime();
}

/** When the review becomes late: max(deadline, handed in + one working day).
 *  Null when the task is not in review or has no deadline. */
export function reviewDueAt(t: OverdueFields): number | null {
  if (t.status !== 'awaiting_review' || !t.deadline) return null;
  const deadline = Date.parse(t.deadline);
  if (!t.reviewRequestedAt) return deadline;
  return Math.max(deadline, addWorkday(Date.parse(t.reviewRequestedAt)));
}

/** The review has waited past reviewDueAt — the reviewer's delay. */
export function reviewOverdue(t: OverdueFields, now: number = Date.now()): boolean {
  const due = reviewDueAt(t);
  return due !== null && now > due;
}
