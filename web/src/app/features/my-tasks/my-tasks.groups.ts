import { TaskSummary, awaitsAcceptanceBy, isClosedStatus } from '../../shared/models';
import { awaitsSignOffBy, taskDoneBy, taskIsMine } from '../../shared/task-mine';
import { overdueForDoer } from '../../shared/task-overdue';

/** The open groups My Tasks shows, top to bottom: the caller's decisions,
 *  their work, their drafts, then what they only follow. */
export type MyTaskGroup = 'accept' | 'review' | 'doing' | 'drafts' | 'watching';
export const MY_TASK_GROUPS: readonly MyTaskGroup[] = ['accept', 'review', 'doing', 'drafts', 'watching'];

/**
 * The group of My Tasks a task belongs to, the first that fits:
 *   accept   — handed to the caller, who takes it or sends it back;
 *   review   — handed in and waiting for the caller's sign-off;
 *   drafts   — the caller's own drafts, returned ones included: nobody else
 *              can finish or release them;
 *   doing    — the caller does it; a task nobody does falls to its author, as
 *              on the server;
 *   watching — the caller follows it: watcher, participant, reviewer of work
 *              not handed in yet, or a doer of someone else's draft.
 * Null when it isn't on the page: closed, or work the caller only wrote and
 * someone else does — the board's "Mine" leaves that out too.
 */
export function myTaskGroup(t: TaskSummary, email: string | null | undefined): MyTaskGroup | null {
  const me = (email ?? '').toLowerCase();
  if (!me || isClosedStatus(t.status)) return null;
  if (awaitsAcceptanceBy(t, me)) return 'accept';
  if (awaitsSignOffBy(t, me)) return 'review';
  const author = (t.createdBy ?? '').toLowerCase() === me;
  if (t.status === 'draft') return author ? 'drafts' : taskIsMine(t, me) ? 'watching' : null;
  if (taskDoneBy(t, me) || (author && !t.ownerEmail && !(t.responsible ?? []).length)) return 'doing';
  return taskIsMine(t, me) ? 'watching' : null;
}

/** A row that keeps its place: what the task was, and where it stood, before
 *  the reader touched it. */
export interface HeldRow { group: MyTaskGroup; before: TaskSummary }

/** A row of the page. `live` is false once a held task has left the group it
 *  is still shown in. */
export interface MyTaskRow { task: TaskSummary; live: boolean }

/** How many tasks each group really has: a held row counts in the group its
 *  task belongs to now, not in the one it is still shown in. */
export function countMyTasks(tasks: readonly TaskSummary[], email: string | null | undefined): Record<MyTaskGroup, number> {
  const n: Record<MyTaskGroup, number> = { accept: 0, review: 0, doing: 0, drafts: 0, watching: 0 };
  for (const t of tasks) {
    const g = myTaskGroup(t, email);
    if (g) n[g]++;
  }
  return n;
}

/**
 * Splits the caller's tasks into groups, each in `order`. A held task is
 * placed and sorted by what it was before, so acting on a row never moves it
 * from under the pointer — unless it has come back needing a decision, which
 * must not hide in its old place.
 */
export function groupMyTasks(
  tasks: readonly TaskSummary[], email: string | null | undefined,
  order: TaskOrder = () => 0, held: ReadonlyMap<string, HeldRow> = new Map(),
): Record<MyTaskGroup, MyTaskRow[]> {
  const placed: Record<MyTaskGroup, { row: MyTaskRow; by: TaskSummary }[]> =
    { accept: [], review: [], doing: [], drafts: [], watching: [] };
  for (const task of tasks) {
    const now = myTaskGroup(task, email);
    const h = task.status === 'archived' ? undefined : held.get(task.id);
    if (h && !((now === 'accept' || now === 'review') && now !== h.group)) {
      placed[h.group].push({ row: { task, live: now === h.group }, by: h.before });
    } else if (now) {
      placed[now].push({ row: { task, live: true }, by: task });
    }
  }
  const sorted = (g: MyTaskGroup) => placed[g].sort((a, b) => order(a.by, b.by, g)).map((x) => x.row);
  return {
    accept: sorted('accept'), review: sorted('review'), doing: sorted('doing'),
    drafts: sorted('drafts'), watching: sorted('watching'),
  };
}

export type MyTaskSort = 'status' | 'title' | 'deadline' | 'priority';
export type TaskOrder = (a: TaskSummary, b: TaskSummary, group: MyTaskGroup) => number;

/** Stuck work first, then what is under way, then what can start; work the
 *  caller has handed over waits last. */
const STATUS_RANK: Record<string, number> = {
  blocked: 0, in_progress: 1, awaiting_start: 2, awaiting_acceptance: 3, awaiting_review: 4, draft: 5,
};
const PRIORITY_RANK: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 };

const time = (iso?: string) => (iso && Date.parse(iso)) || Number.POSITIVE_INFINITY;
/** Not a subtraction: two missing dates are equal, not NaN. */
const compare = (a: number, b: number) => (a === b ? 0 : a < b ? -1 : 1);
const byDeadline = (a: TaskSummary, b: TaskSummary) => compare(time(a.deadline), time(b.deadline));
const byPriority = (a: TaskSummary, b: TaskSummary) =>
  compare(PRIORITY_RANK[a.priority] ?? 9, PRIORITY_RANK[b.priority] ?? 9);

/** Row order inside a group. Every mode falls back to the deadline, then the
 *  priority. By status, reviews go by how long the work has been waiting, and
 *  the caller's own late work stands above the rest whatever its status. */
export function myTaskOrder(mode: MyTaskSort, now: number = Date.now()): TaskOrder {
  const late = (t: TaskSummary) => (overdueForDoer(t, now) ? 0 : 1);
  return (a, b, group) => {
    const rest = () => byDeadline(a, b) || byPriority(a, b);
    switch (mode) {
      case 'title': return (a.title || '').localeCompare(b.title || '') || rest();
      case 'deadline': return rest();
      case 'priority': return byPriority(a, b) || byDeadline(a, b);
      default:
        if (group === 'review') return compare(time(a.reviewRequestedAt), time(b.reviewRequestedAt)) || rest();
        return (group === 'doing' ? late(a) - late(b) : 0)
          || compare(STATUS_RANK[a.status] ?? 9, STATUS_RANK[b.status] ?? 9) || rest();
    }
  };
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
  const since = now - days * 24 * 60 * 60 * 1000;
  return tasks
    .filter((t) => t.status === 'closed' && taskDoneBy(t, email) && closedAt(t) >= since)
    .sort((a, b) => closedAt(b) - closedAt(a));
}
