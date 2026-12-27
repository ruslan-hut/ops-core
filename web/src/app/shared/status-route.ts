import { TaskSummary, TaskStatus, allowedTransitions, recallsReview, returnsToPrep } from './models';

/** The statuses a task's status menu always lists, in reading order. */
export const MENU_STATUSES: TaskStatus[] = [
  'draft', 'awaiting_acceptance', 'awaiting_start', 'in_progress', 'awaiting_review', 'blocked', 'closed',
];

/** Why a status in the menu can't be picked. */
export type RouteBlock = 'current' | 'reviewer' | 'reopen' | 'inReview' | 'noRights';

/** The steps to get from the task's status to `to`, every one of them a move
 *  the server accepts on its own (`path` ends with `to`), or why there are
 *  none. */
export type StatusRoute = { path: TaskStatus[] } | { block: RouteBlock };

type RouteShape = Pick<TaskSummary, 'status' | 'tags' | 'reviewer'>;

/**
 * statusRoute: how the caller gets a task to `to` in one pick — a mirror of
 * the server's `tasks.Route`, which is what actually decides. Here it only
 * says what to offer and what to explain.
 *
 * Three cases, in this order:
 *
 * - `to` is where the task already is: no route.
 * - `to` is one legal move away: that move, and nothing else. A direct move
 *   the caller may not make is a refusal, never a detour — routing around a
 *   gate would let an ops task reach "awaiting start" through "in progress"
 *   and so past the release gate. This case is also what keeps archiving, and
 *   the deliberate moves below, reachable while being kept out of chains.
 * - otherwise the shortest chain of ordinary moves, each step allowed by the
 *   transition table and by `canStep` (the caller's per-move gate, asked with
 *   the status the task would have at that step).
 *
 * Sending reviewed work back (review -> awaiting start), the doer taking a
 * hand-in back (review -> in progress), returning accepted work to preparation (-> draft or acceptance) and reopening a closed task
 * (closed -> review) are someone's decision with a comment, so they are only
 * ever the whole route, never a step on the way, and nothing routes through
 * "archived".
 */
export function statusRoute(
  t: RouteShape,
  to: TaskStatus,
  canStep: (from: TaskStatus, to: TaskStatus) => boolean,
): StatusRoute {
  if (to === t.status) return { block: 'current' };
  if (allowedTransitions(t).includes(to)) {
    return canStep(t.status, to) ? { path: [to] } : { block: blockFor(t, to, canStep) };
  }
  const path = shortest(t, to, canStep);
  return path ? { path } : { block: blockFor(t, to, canStep) };
}

/** Why there is no route. */
function blockFor(
  t: RouteShape,
  to: TaskStatus,
  canStep: (from: TaskStatus, to: TaskStatus) => boolean,
): RouteBlock {
  // Closing a reviewed task is the reviewer's sign-off: when that step is
  // the one the caller lacks, saying who signs helps more than "no rights".
  if (to === 'closed' && t.reviewer && !canStep('awaiting_review', 'closed') && reaches(t, to)) {
    return 'reviewer';
  }
  // Out of a closed task or out of review there is one deliberate move, so
  // the rest is not a matter of rights: say which move comes first.
  if (t.status === 'closed') return 'reopen';
  if (t.status === 'awaiting_review') return 'inReview';
  return 'noRights';
}

/** Whether any route to `to` exists for someone allowed every move. */
function reaches(t: RouteShape, to: TaskStatus): boolean {
  if (to === t.status) return false;
  return allowedTransitions(t).includes(to) || shortest(t, to, () => true) !== null;
}

function shortest(
  t: RouteShape,
  to: TaskStatus,
  canStep: (from: TaskStatus, to: TaskStatus) => boolean,
): TaskStatus[] | null {
  const prev = new Map<TaskStatus, TaskStatus>();
  const queue: TaskStatus[] = [t.status];
  const seen = new Set<TaskStatus>([t.status]);
  while (queue.length) {
    const from = queue.shift()!;
    for (const next of allowedTransitions({ ...t, status: from })) {
      if (seen.has(next) || next === 'archived' || decision(from, next)) continue;
      if (!canStep(from, next)) continue;
      seen.add(next);
      prev.set(next, from);
      if (next === to) {
        const path: TaskStatus[] = [to];
        for (let s = prev.get(to)!; s !== t.status; s = prev.get(s)!) path.unshift(s);
        return path;
      }
      queue.push(next);
    }
  }
  return null;
}

/** A move that is a person's decision rather than a step of the work. */
function decision(from: TaskStatus, to: TaskStatus): boolean {
  return (from === 'awaiting_review' && to === 'awaiting_start') ||
    recallsReview(from, to) ||
    (from === 'closed' && to === 'awaiting_review') ||
    (from === 'awaiting_acceptance' && to === 'draft') ||
    returnsToPrep(from, to);
}
