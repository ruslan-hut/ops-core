import { ChangeCount, ChangedTask, TaskChangesFilter } from '../../state/analytics.store';

/** What a click on a bar or a person narrows the drill-down list to. */
export interface ChangePick {
  kind: 'field' | 'status' | 'role' | 'editor';
  key: string;
}

/** One bar: its label, its count and its length against the longest. */
export interface ChangeBar {
  key: string;
  label: string;
  changes: number;
  share: number;
}

/** The bars of a breakdown, in the server's order (most first). */
export function changeBars(counts: readonly ChangeCount[], label: (key: string) => string): ChangeBar[] {
  const max = Math.max(1, ...counts.map((c) => c.changes));
  return counts.map((c) => ({ key: c.key, label: label(c.key), changes: c.changes, share: c.changes / max }));
}

/** The changed tasks a pick leaves: those with a change of that field, at that
 *  status, in that role, or by that person. No pick, all of them. */
export function changeListFilter(list: readonly ChangedTask[], pick: ChangePick | null): ChangedTask[] {
  if (!pick) return [...list];
  const by: Record<ChangePick['kind'], (t: ChangedTask) => string[]> = {
    field: (t) => t.fields, status: (t) => t.statuses, role: (t) => t.roles, editor: (t) => t.editors,
  };
  return list.filter((t) => by[pick.kind](t).includes(pick.key));
}

/** The default period: the last 30 days up to today, in the reader's dates. */
export function defaultPeriod(today: Date): TaskChangesFilter {
  const iso = (d: Date) => {
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  };
  const from = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 29);
  return { from: iso(from), to: iso(today) };
}

/** The filter after a change, or null when it should be ignored: a cleared
 *  date keeps the previous one, and a period turned inside out is swapped. */
export function periodPatch(cur: TaskChangesFilter, patch: Partial<TaskChangesFilter>): TaskChangesFilter | null {
  if (('from' in patch && !patch.from) || ('to' in patch && !patch.to)) return null;
  const next = { ...cur, ...patch };
  if (next.from > next.to) [next.from, next.to] = [next.to, next.from];
  return next;
}
