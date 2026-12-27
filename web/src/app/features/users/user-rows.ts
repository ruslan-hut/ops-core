import { matchesQuery } from '../../../ui/search';
import { AuthUser } from '../../shared/models';
import { AccessCell } from '../../state/admin.store';
import { isMergeLeftover } from '../../state/users.store';

/** The narrowings of the user table — each a question an admin asks of it. */
export const USER_FILTERS = ['all', 'admins', 'agents', 'noOnec', 'mustChange', 'noTelegram', 'stale', 'noLogin', 'inactive'] as const;
export type UserFilter = (typeof USER_FILTERS)[number];

export type UserSort = 'name' | 'department' | 'role' | 'seen';

/** Days without a sign-in after which an account reads as unused. */
export const STALE_DAYS = 30;

const DAY_MS = 24 * 3_600_000;

/** The account's state as the table shows it. Empty counts as active, like
 *  the server's `CanLogin`. */
export function accountState(u: AuthUser): 'active' | 'no_login' | 'inactive' {
  return u.accountState ?? 'active';
}

/** Whole days since the last sign-in or refresh; null when never seen. */
export function daysSinceSeen(u: AuthUser, now: Date): number | null {
  if (!u.lastSeenAt) return null;
  return Math.max(0, Math.floor((now.getTime() - Date.parse(u.lastSeenAt)) / DAY_MS));
}

/** The grants an admin switches on the person's card, from their matrix row. */
export function cardGrants(access: Record<string, AccessCell> | undefined): string[] {
  if (!access) return [];
  const out: string[] = [];
  if (access['graph_editor']) out.push('graph_editor');
  if (access['wiki_editor']) out.push('wiki_editor');
  if (access['matrix_editor']) out.push('matrix_editor');
  const pay = access['payment_requests'];
  if (pay && pay.via.some((v) => v === 'grant' || v === 'view_all')) out.push('payment_requests');
  return out;
}

function matchesFilter(u: AuthUser, f: UserFilter, now: Date): boolean {
  const state = accountState(u);
  switch (f) {
    case 'all': return state !== 'inactive';
    case 'admins': return state !== 'inactive' && u.systemRole === 'admin';
    case 'agents': return state !== 'inactive' && u.systemRole === 'agent';
    case 'noOnec': return state === 'active' && u.systemRole !== 'agent' && !u.onecRef;
    case 'mustChange': return state === 'active' && !!u.mustChangePassword;
    case 'noTelegram': return state === 'active' && u.systemRole !== 'agent' && !u.telegramChatId;
    case 'stale': {
      if (state !== 'active' || u.systemRole === 'agent') return false;
      const days = daysSinceSeen(u, now);
      return days === null || days >= STALE_DAYS;
    }
    case 'noLogin': return state === 'no_login';
    case 'inactive': return state === 'inactive';
  }
}

/** The rows for a filter and a search over name, email, posts and department.
 *  Merge leftovers are never rows; departed people show only under their own
 *  filter, so the default list is the people who are still here. */
export function filterUsers(users: readonly AuthUser[], q: string, f: UserFilter, now: Date): AuthUser[] {
  return users.filter((u) => !isMergeLeftover(u) && matchesFilter(u, f, now) &&
    matchesQuery(q, u.name, u.email, u.positionName, u.departmentName, ...(u.posts ?? []).map((p) => p.positionName)));
}

/** How many rows each filter would give, the search applied. */
export function filterCounts(users: readonly AuthUser[], q: string, now: Date): Record<UserFilter, number> {
  return Object.fromEntries(USER_FILTERS.map((f) => [f, filterUsers(users, q, f, now).length])) as Record<UserFilter, number>;
}

function sortValue(u: AuthUser, key: UserSort): string {
  switch (key) {
    case 'name': return u.name || u.email || '';
    case 'department': return u.departmentName ?? '';
    // Raw code: 'admin' < 'agent' < 'user' groups the privileged first and
    // stays put when the language changes.
    case 'role': return u.systemRole ?? '';
    case 'seen': return u.lastSeenAt ?? '';
  }
}

/** Sorted copy. Blanks sink to the bottom in both directions — an unplaced or
 *  never-seen person is never what the sort was flipped to find. Recency sorts
 *  newest first on the ascending click. */
export function sortUsers(users: readonly AuthUser[], key: UserSort, dir: 1 | -1): AuthUser[] {
  const d = key === 'seen' ? -dir : dir;
  return [...users].sort((a, b) => {
    const x = sortValue(a, key);
    const y = sortValue(b, key);
    if (!x !== !y) return x ? -1 : 1;
    return d * x.localeCompare(y, 'uk', { numeric: true, sensitivity: 'base' });
  });
}
