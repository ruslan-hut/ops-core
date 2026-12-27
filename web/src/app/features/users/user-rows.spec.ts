import { AuthUser } from '../../shared/models';
import { cardGrants, daysSinceSeen, filterCounts, filterUsers, sortUsers } from './user-rows';

const NOW = new Date('2026-11-20T12:00:00Z');
const daysAgo = (n: number) => new Date(NOW.getTime() - n * 86_400_000).toISOString();

function u(over: Partial<AuthUser>): AuthUser {
  return { id: over.email ?? 'x', email: 'x@x', name: 'X', systemRole: 'user', onecRef: 'ref', lastSeenAt: daysAgo(1), ...over } as AuthUser;
}

const users: AuthUser[] = [
  u({ email: 'ann@x', name: 'Ann', systemRole: 'admin', departmentName: 'IT', telegramChatId: '1' }),
  u({ email: 'bob@x', name: 'Bob', onecRef: undefined, mustChangePassword: true, lastSeenAt: undefined }),
  u({ email: 'cid@x', name: 'Cid', lastSeenAt: daysAgo(40), departmentName: 'Sales' }),
  u({ email: 'bot@x', name: 'Bot', systemRole: 'agent', onecRef: undefined, lastSeenAt: undefined }),
  u({ email: 'dan@x', name: 'Dan', accountState: 'no_login' }),
  u({ email: 'eve@x', name: 'Eve', accountState: 'inactive' }),
  u({ email: 'old@x', name: 'Old', accountState: 'inactive', onecRef: undefined }), // a merge leftover
];

const ids = (list: AuthUser[]) => list.map((x) => x.email);

describe('user rows', () => {
  it('lists the people still here by default, never a merge leftover', () => {
    expect(ids(filterUsers(users, '', 'all', NOW))).toEqual(['ann@x', 'bob@x', 'cid@x', 'bot@x', 'dan@x']);
    expect(ids(filterUsers(users, '', 'inactive', NOW))).toEqual(['eve@x']);
  });

  it('answers the admin questions', () => {
    expect(ids(filterUsers(users, '', 'noOnec', NOW))).toEqual(['bob@x']);
    expect(ids(filterUsers(users, '', 'mustChange', NOW))).toEqual(['bob@x']);
    expect(ids(filterUsers(users, '', 'noTelegram', NOW))).toEqual(['bob@x', 'cid@x']);
    expect(ids(filterUsers(users, '', 'stale', NOW))).toEqual(['bob@x', 'cid@x']);
    expect(ids(filterUsers(users, '', 'agents', NOW))).toEqual(['bot@x']);
    expect(ids(filterUsers(users, '', 'noLogin', NOW))).toEqual(['dan@x']);
  });

  it('counts every filter with the search applied', () => {
    const c = filterCounts(users, 'sales', NOW);
    expect(c.all).toBe(1);
    expect(c.stale).toBe(1);
    expect(c.admins).toBe(0);
  });

  it('sorts blanks last and recency newest first', () => {
    expect(ids(sortUsers(filterUsers(users, '', 'all', NOW), 'department', 1)).slice(0, 2)).toEqual(['ann@x', 'cid@x']);
    expect(ids(sortUsers(filterUsers(users, '', 'all', NOW), 'seen', 1))[0]).toBe('ann@x');
    const seen = sortUsers(filterUsers(users, '', 'all', NOW), 'seen', 1);
    expect(seen[seen.length - 1].lastSeenAt).toBeUndefined();
  });

  it('reads whole days since the last visit', () => {
    expect(daysSinceSeen(u({ lastSeenAt: daysAgo(3) }), NOW)).toBe(3);
    expect(daysSinceSeen(u({ lastSeenAt: undefined }), NOW)).toBeNull();
  });

  it('takes from the matrix only the grants switched on the card', () => {
    expect(cardGrants({
      graph_editor: { via: ['grant'] },
      payment_requests: { via: ['position'] },
      review: { via: ['unit'] },
    })).toEqual(['graph_editor']);
    expect(cardGrants({ payment_requests: { via: ['onec', 'view_all'] }, wiki_editor: { via: ['grant'] } }))
      .toEqual(['wiki_editor', 'payment_requests']);
    expect(cardGrants(undefined)).toEqual([]);
  });
});
