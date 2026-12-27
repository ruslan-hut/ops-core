import { DeadlineChange, TaskSummary } from './models';
import { overdueForDoer } from './task-overdue';

/** How soon a move put straight back by the same person counts as a
 *  mis-click undone (the toast's Undo) — mirrors analytics.undoWindow. */
const UNDO_MS = 15 * 60 * 1000;

/** A task's deadline moves without the ones undone straight away, and without
 *  the time a return from review gives back (`review_return`), which is no
 *  postponement — mirrors tasks.EffectiveMoves. */
export function effectiveMoves(log: readonly DeadlineChange[] | undefined): DeadlineChange[] {
  const src = (log ?? []).filter((m) => m.via !== 'review_return');
  const out: DeadlineChange[] = [];
  for (let i = 0; i < src.length; i++) {
    const a = src[i], b = src[i + 1];
    if (b && a.from && a.by.toLowerCase() === b.by.toLowerCase()
        && Date.parse(b.to) === Date.parse(a.from)) {
      const gap = Date.parse(b.at) - Date.parse(a.at);
      if (gap >= 0 && gap <= UNDO_MS) { i++; continue; }
    }
    out.push(a);
  }
  return out;
}

/** One person's deadline record over a window, on the tasks they do. */
export interface Slipper {
  email: string;
  name?: string;
  /** Moves in the window on tasks they are responsible for. */
  moves: number;
  /** How many of their tasks moved in the window. */
  tasksMoved: number;
  /** Their open tasks past the deadline right now. */
  overdue: number;
  /** The open task of theirs that moved most — where a click lands. */
  worstTaskId?: string;
  /** Moves often enough to be a pattern, not a bad week. */
  systemic: boolean;
}

/** Thresholds for `systemic`: three moves in the window, or two tasks moved. */
export const SYSTEMIC_MOVES = 3;
export const SYSTEMIC_TASKS = 2;

/**
 * Who keeps moving deadlines: per responsible person, moves in the last
 * `windowDays`, how many tasks, how many open tasks are overdue now. Only
 * people with at least one move; systemic ones first, then by moves.
 */
export function deadlineSlippers(tasks: readonly TaskSummary[], now: number, windowDays = 30): Slipper[] {
  const cutoff = now - windowDays * 86_400_000;
  const by = new Map<string, Slipper & { worstMoves: number }>();
  const get = (email: string, name?: string) => {
    const e = email.trim().toLowerCase();
    let s = by.get(e);
    if (!s) {
      s = { email: e, name, moves: 0, tasksMoved: 0, overdue: 0, systemic: false, worstMoves: 0 };
      by.set(e, s);
    }
    if (!s.name && name) s.name = name;
    return s;
  };
  for (const t of tasks) {
    const open = t.status !== 'closed' && t.status !== 'archived';
    const moves = effectiveMoves(t.deadlineChanges);
    const inWindow = moves.filter((m) => Date.parse(m.at) >= cutoff).length;
    const late = overdueForDoer(t, now);
    for (const p of t.responsible ?? []) {
      if (!p.email) continue;
      if (!inWindow && !late) continue;
      const s = get(p.email, p.name);
      if (inWindow) { s.moves += inWindow; s.tasksMoved++; }
      if (late) s.overdue++;
      if (open && moves.length > s.worstMoves) { s.worstMoves = moves.length; s.worstTaskId = t.id; }
    }
  }
  return [...by.values()]
    .filter((s) => s.moves > 0)
    .map(({ worstMoves: _w, ...s }) => ({ ...s, systemic: s.moves >= SYSTEMIC_MOVES || s.tasksMoved >= SYSTEMIC_TASKS }))
    .sort((a, b) => Number(b.systemic) - Number(a.systemic) || b.moves - a.moves || b.overdue - a.overdue || a.email.localeCompare(b.email));
}
