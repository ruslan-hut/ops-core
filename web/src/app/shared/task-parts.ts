import { Task } from './models';

/**
 * A task split between people: the parent is the whole job, held by its
 * coordinator; each part is a subtask with one doer, its own deadline and
 * status.
 *
 * How far along a job is comes from the server, not from the loaded task list:
 * a part is filed in its doer's department, so the parts one reader can see
 * are not the parts there are, and `GET /tasks/{id}/parts` answers with both
 * (rows for what may be read, counts for what exists). Counting the loaded
 * list instead told whoever couldn't see into another department that a job
 * was finished when somebody's part was still open.
 */
export interface PartsSummary {
  /** The parts this reader may open — never more than `total`. */
  parts: Task[];
  total: number;
  done: number;
  /** Parts nobody has finished. Zero is the job's own "done" gate. */
  open: number;
  /** Parts that exist and this reader can't see. */
  hidden: number;
}

export const NO_PARTS: PartsSummary = { parts: [], total: 0, done: 0, open: 0, hidden: 0 };

/** One part per person, as the quick-create split builds them. */
export interface PartDraft { email: string; name: string; title: string; deadline: string; }

/** Why a split can't be created yet, or null. A part due after the whole job
 *  is a plan that can't hold; a part without a title says nothing. */
export function splitProblem(parts: readonly PartDraft[], parentDeadline: string | null): 'noTitle' | 'afterParent' | null {
  if (parts.some((p) => !p.title.trim())) return 'noTitle';
  if (parentDeadline && parts.some((p) => p.deadline && Date.parse(p.deadline) > Date.parse(parentDeadline))) return 'afterParent';
  return null;
}

/** How many parts the server refused a finish over, or null for any other
 *  error. Finishing a job with open parts is a decision, so the server says
 *  no once and the caller asks the person before repeating it. */
export function openPartsRefused(e: unknown): number | null {
  const err = (e as { error?: { code?: string; details?: { open?: number } } })?.error;
  if (err?.code !== 'parts_open') return null;
  return err.details?.open ?? 1;
}

/** The status somebody else moved the task to while this move was being
 *  prepared, or null when the refusal was something else. The server plans a
 *  move from the status it read, so it refuses rather than landing on top of
 *  a move it didn't know about. */
export function movedMeanwhileTo(e: unknown): string | null {
  const err = (e as { error?: { code?: string; details?: { status?: string } } })?.error;
  if (err?.code !== 'status_changed') return null;
  return err.details?.status ?? '';
}
