import { AccessAuto, AccessCell, AccessHistoryRow } from '../../state/admin.store';
import { SectionKey, SectionView } from '../../state/sections.store';

/** The grants an admin switches on a person. `payment_view_all` is the second
 *  payment switch (reads every request); it has no matrix column of its own. */
export type GrantKey = 'graph_editor' | 'wiki_editor' | 'matrix_editor' | 'payment_requests' | 'payment_view_all';

export const GRANT_KEYS: readonly GrantKey[] = [
  'graph_editor', 'wiki_editor', 'matrix_editor', 'payment_requests', 'payment_view_all',
];

/** One switch of the panel's "granted by hand" block: a grant held by the
 *  person, or their name in a section's rule. Never a right that comes from a
 *  unit, the role or 1C — those are automatic lines. */
export interface ManualSwitch {
  kind: 'grant' | 'section';
  key: GrantKey | SectionKey;
  on: boolean;
  /** The person enters the section by role anyway: switching their name off
   *  would not close it to them. */
  alsoByRole?: boolean;
  /** The person enters through a unit of the rule anyway. */
  alsoByUnit?: boolean;
}

/** Where the column's grant is read off the matrix row. */
function grantOn(access: Record<string, AccessCell>, key: GrantKey): boolean {
  switch (key) {
    case 'payment_requests': return !!access['payment_requests']?.via.includes('grant');
    case 'payment_view_all': return !!access['payment_requests']?.via.includes('view_all');
    default: return !!access[key]?.via.includes('grant');
  }
}

/** The person's switches: every grant, then every section whose rule an admin
 *  writes (a module-managed section answers for itself and has none), in the
 *  order the server lists them. */
export function manualSwitches(
  personId: string, access: Record<string, AccessCell>, sections: readonly SectionView[],
): ManualSwitch[] {
  const out: ManualSwitch[] = GRANT_KEYS.map((key) => ({ kind: 'grant', key, on: grantOn(access, key) }));
  for (const s of sections) {
    if (s.managedByModule) continue;
    const via = access[s.key]?.via ?? [];
    out.push({
      kind: 'section',
      key: s.key,
      on: s.users.some((u) => u.id === personId),
      alsoByRole: via.includes('role') || undefined,
      alsoByUnit: via.includes('unit') || undefined,
    });
  }
  return out;
}

/** One line of the "automatic" block: a right nobody switched on, and where
 *  it comes from. `where` says where it is changed instead. */
export type AutoLine =
  | { kind: 'admin'; where: 'card' }
  | { kind: 'head'; unit: string; where: 'onec' }
  | { kind: 'lead'; unit: string; where: 'onec' }
  | { kind: 'extra'; unit: string; where: 'card' }
  | { kind: 'sectionUnit'; section: string; unit: string; where: 'rule' }
  | { kind: 'sectionRole'; section: string; where: 'card' }
  | { kind: 'payment'; via: 'onec' | 'position' | 'approver'; where: 'onec' | 'live' };

/** The automatic lines in the order a reader asks: who they are (role, posts,
 *  extra units), then what that opens (sections through a unit or the role,
 *  payment requests from 1C). */
export function autoLines(
  auto: AccessAuto | undefined, access: Record<string, AccessCell>, columns: readonly string[],
): AutoLine[] {
  const out: AutoLine[] = [];
  if (auto?.admin) out.push({ kind: 'admin', where: 'card' });
  for (const unit of auto?.heads ?? []) out.push({ kind: 'head', unit, where: 'onec' });
  for (const unit of auto?.leads ?? []) out.push({ kind: 'lead', unit, where: 'onec' });
  for (const unit of auto?.extraUnits ?? []) out.push({ kind: 'extra', unit, where: 'card' });
  for (const col of columns) {
    const cell = access[col];
    if (!cell) continue;
    if (col === 'payment_requests') {
      if (cell.via.includes('onec')) out.push({ kind: 'payment', via: 'onec', where: 'onec' });
      if (cell.via.includes('position')) out.push({ kind: 'payment', via: 'position', where: 'onec' });
      if (cell.via.includes('approver')) out.push({ kind: 'payment', via: 'approver', where: 'live' });
      continue;
    }
    if (col === 'admin') continue;
    if (cell.via.includes('unit') && cell.unit) out.push({ kind: 'sectionUnit', section: col, unit: cell.unit, where: 'rule' });
    if (cell.via.includes('role')) out.push({ kind: 'sectionRole', section: col, where: 'card' });
  }
  return out;
}

/** A history row as the panel says it: the i18n key of the change and its
 *  interpolation values (`name` is the column key, resolved by the host). */
export interface HistoryLine {
  at: string;
  actor: string;
  what: string;
  textKey: string;
  role?: string;
  units?: string[];
}

export function historyLines(rows: readonly AccessHistoryRow[]): HistoryLine[] {
  return rows.map((r) => {
    const base = { at: r.at, actor: r.actor, what: r.what };
    if (r.what === 'admin') {
      return { ...base, textKey: r.role === 'admin' ? 'adminAccess.person.history.roleAdmin' : 'adminAccess.person.history.roleOther', role: r.role };
    }
    if (r.what === 'extra_units') {
      return { ...base, textKey: r.units?.length ? 'adminAccess.person.history.extraSet' : 'adminAccess.person.history.extraCleared', units: r.units ?? [] };
    }
    return { ...base, textKey: r.on ? 'adminAccess.person.history.on' : 'adminAccess.person.history.off' };
  });
}
