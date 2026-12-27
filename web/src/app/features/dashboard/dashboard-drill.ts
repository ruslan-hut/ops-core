import { TaskSummary } from '../../shared/models';
import { effectiveMoves } from '../../shared/deadline-moves';
import { overdueForDoer } from '../../shared/task-overdue';

/**
 * The Overview's metric tiles and what each one opens into. One definition
 * for the number on the tile and the list under it, so they can never
 * disagree — the reason the counts are taken from the loaded tasks in the
 * lens rather than from GET /dashboard. Same rules as the server's totals:
 * archived is out, "done" is closed, overdue is a task past its deadline while
 * the work is still the doers' (shared/task-overdue.ts — not in review). "moved" is a task whose deadline moved in the last 30 days.
 */
export type DrillKind = 'total' | 'done' | 'overdue' | 'blocked' | 'review' | 'moved';

export const MOVED_WINDOW_DAYS = 30;

const open = (t: TaskSummary) => t.status !== 'closed' && t.status !== 'archived';

export function inDrill(t: TaskSummary, kind: DrillKind, now: number): boolean {
  if (t.status === 'archived') return false;
  switch (kind) {
    case 'total': return true;
    case 'done': return t.status === 'closed';
    case 'overdue': return overdueForDoer(t, now);
    case 'blocked': return t.status === 'blocked';
    case 'review': return t.status === 'awaiting_review';
    case 'moved': {
      const cutoff = now - MOVED_WINDOW_DAYS * 86_400_000;
      return effectiveMoves(t.deadlineChanges).some((m) => Date.parse(m.at) >= cutoff);
    }
  }
}

export type DrillCounts = Record<DrillKind, number>;

export function drillCounts(tasks: readonly TaskSummary[], now: number): DrillCounts {
  const c: DrillCounts = { total: 0, done: 0, overdue: 0, blocked: 0, review: 0, moved: 0 };
  for (const t of tasks) {
    for (const k of Object.keys(c) as DrillKind[]) if (inDrill(t, k, now)) c[k]++;
  }
  return c;
}

/** The tasks behind a tile, in the order a reader acts on them: the most
 *  pressing first for each kind. */
export function drillTasks(tasks: readonly TaskSummary[], kind: DrillKind, now: number): TaskSummary[] {
  const due = (t: TaskSummary) => (t.deadline ? Date.parse(t.deadline) : Infinity);
  const list = tasks.filter((t) => inDrill(t, kind, now));
  switch (kind) {
    case 'done': return list.sort((a, b) => closedAt(b) - closedAt(a));
    case 'moved': return list.sort((a, b) =>
      effectiveMoves(b.deadlineChanges).length - effectiveMoves(a.deadlineChanges).length || due(a) - due(b));
    case 'blocked':
    case 'review': return list.sort((a, b) => since(a, kind) - since(b, kind));
    case 'total': return list.sort((a, b) => Number(!open(a)) - Number(!open(b)) || due(a) - due(b));
    default: return list.sort((a, b) => due(a) - due(b));
  }
}

/** When the task last moved to closed (0 if it never did). */
export function closedAt(t: TaskSummary): number {
  return lastMoveTo(t, 'closed');
}

/** When the task entered its current blocked / review state — longest
 *  waiting first. */
export function since(t: TaskSummary, kind: 'blocked' | 'review'): number {
  return lastMoveTo(t, kind === 'blocked' ? 'blocked' : 'awaiting_review') || Date.parse(t.updatedAt ?? '') || 0;
}

/** The last move into `status`, read off the row: only the move into the
 *  status the task is in now is known (TaskSummary.statusSince). */
function lastMoveTo(t: TaskSummary, status: string): number {
  return t.status === status ? Date.parse(t.statusSince ?? '') || 0 : 0;
}
