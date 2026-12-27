import { TaskSummary } from './models';

/**
 * Whether the task is this person's own work — the "Mine" lens on the board,
 * the timeline and the calendar. They do it (owner, responsible), take part in
 * it, watch it or sign it off (reviewer, in any status). Creating a task doesn't make
 * it yours. Mirrors the server's tasks.Task.IsMine / Query.AttachedTo, which
 * back `GET /tasks?lens=mine` and MCP list_work_tasks.
 */
export function taskIsMine(t: TaskSummary, email: string | null | undefined): boolean {
  const me = (email ?? '').toLowerCase();
  if (!me) return false;
  const is = (e?: string) => (e ?? '').toLowerCase() === me;
  if (is(t.ownerEmail)) return true;
  for (const list of [t.responsible, t.participants, t.watchers]) {
    if ((list ?? []).some((p) => is(p.email))) return true;
  }
  return is(t.reviewer?.email);
}

/**
 * Whether this person does the task: its responsible, or its owner (the legacy
 * field that also moves the work along). The "Doing" lens — narrower than
 * "Mine", which adds taking part, watching and reviewing. Mirrors
 * tasks.Task.IsDoneBy / Query.DoneBy (`GET /tasks?lens=doing`).
 */
export function taskDoneBy(t: TaskSummary, email: string | null | undefined): boolean {
  const me = (email ?? '').toLowerCase();
  if (!me) return false;
  if ((t.ownerEmail ?? '').toLowerCase() === me) return true;
  return (t.responsible ?? []).some((p) => (p.email ?? '').toLowerCase() === me);
}

/**
 * Whether the task sits in review waiting for this person: its reviewer, or
 * the author when it has none (it reached review before reviewers existed).
 * Mirrors tasks.Task.AwaitsSignOffBy.
 */
export function awaitsSignOffBy(t: TaskSummary, email: string | null | undefined): boolean {
  const me = (email ?? '').toLowerCase();
  if (!me || t.status !== 'awaiting_review') return false;
  return (t.reviewer?.email ?? '').toLowerCase() === me;
}
