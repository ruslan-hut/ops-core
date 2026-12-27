import { TaskSummary, isClosedStatus } from '../../shared/models';
import { awaitsSignOffBy, taskIsMine } from '../../shared/task-mine';

/** The three groups My Tasks shows, top to bottom. */
export type MyTaskGroup = 'review' | 'doing' | 'watching';
export const MY_TASK_GROUPS: readonly MyTaskGroup[] = ['review', 'doing', 'watching'];

/**
 * Splits the caller's tasks into the groups of My Tasks. Each task lands in
 * exactly one, the first that fits:
 *   review   — handed in and waiting for the caller's sign-off;
 *   doing    — the caller does it or asked for it (assignee, owner, author);
 *   watching — the caller follows it: watcher, participant, or reviewer of
 *              work not handed in yet.
 * Together they are the board's "Mine" lens (taskIsMine) plus the tasks the
 * caller authored, so the page never hides open work the board shows.
 * Closed and archived tasks are left out: this page is what is still on the
 * caller's plate, and a long history would bury it.
 */
export function groupMyTasks(tasks: readonly TaskSummary[], email: string | null | undefined): Record<MyTaskGroup, TaskSummary[]> {
  const out: Record<MyTaskGroup, TaskSummary[]> = { review: [], doing: [], watching: [] };
  const me = (email ?? '').toLowerCase();
  if (!me) return out;
  const is = (e?: string | null) => (e ?? '').toLowerCase() === me;
  for (const t of tasks) {
    if (isClosedStatus(t.status)) continue;
    if (awaitsSignOffBy(t, me)) out.review.push(t);
    else if (is(t.createdBy) || is(t.ownerEmail) || (t.responsible ?? []).some((p) => is(p.email))) out.doing.push(t);
    else if (taskIsMine(t, me)) out.watching.push(t);
  }
  return out;
}

/** How far back the "Closed" group of My Tasks reaches. */
export const DONE_WINDOW_DAYS = 7;

/** When a closed task reached "closed": its last move there, else its last
 *  update (imported rows carry no history). */
export function closedAt(t: TaskSummary): number {
  return (t.status === 'closed' && Date.parse(t.statusSince ?? '')) || Date.parse(t.updatedAt ?? '') || 0;
}

/**
 * The work the caller did and closed within the last `days`, newest first:
 * what goes into a weekly report. Only tasks they were a doer of (assignee or
 * owner), only "closed" (archived is a soft delete), and only a short window,
 * so the page stays what is on the caller's plate. The full history belongs
 * to the Archive view.
 */
export function recentlyDone(
  tasks: readonly TaskSummary[], email: string | null | undefined, now: number, days = DONE_WINDOW_DAYS,
): TaskSummary[] {
  const me = (email ?? '').toLowerCase();
  if (!me) return [];
  const is = (e?: string | null) => (e ?? '').toLowerCase() === me;
  const since = now - days * 24 * 60 * 60 * 1000;
  return tasks
    .filter((t) => t.status === 'closed'
      && (is(t.ownerEmail) || (t.responsible ?? []).some((p) => is(p.email)))
      && closedAt(t) >= since)
    .sort((a, b) => closedAt(b) - closedAt(a));
}
