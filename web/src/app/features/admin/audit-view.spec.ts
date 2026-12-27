import { AuditEntry, AuditLookups, describeEntry, filterRows } from './audit-view';

const names: AuditLookups = {
  user: (id) => ({ U1: 'Olena', U2: 'Ihor' } as Record<string, string>)[id],
  unit: (id) => ({ IT: 'IT dept' } as Record<string, string>)[id],
  section: (k) => ({ review: 'Review' } as Record<string, string>)[k],
};

function entry(over: Partial<AuditEntry>): AuditEntry {
  return { id: 'x', at: '2026-11-20T12:00:00Z', actor: 'admin@x', method: 'PATCH', route: '/users/{id}', status: 200, ...over };
}

describe('audit view', () => {
  it('names a known action, its area and the person it was on', () => {
    const r = describeEntry(entry({ params: { id: 'U1' }, body: { graphEditor: true, systemRole: 'admin' } }), names);
    expect(r.actionKey).toBe('userPatch');
    expect(r.area).toBe('users');
    expect(r.target).toBe('Olena');
    expect(r.details).toEqual([{ field: 'graphEditor', value: 'true' }, { field: 'systemRole', value: 'admin' }]);
  });

  it('reads a section rule with unit and people names', () => {
    const r = describeEntry(entry({
      method: 'PUT', route: '/admin/sections/{key}', params: { key: 'review' },
      body: { unitIds: ['IT', 'GONE'], userIds: ['U2'] },
    }), names);
    expect(r.area).toBe('access');
    expect(r.target).toBe('Review');
    expect(r.details).toEqual([{ field: 'unitIds', value: 'IT dept, GONE' }, { field: 'userIds', value: 'Ihor' }]);
  });

  it('keeps an unknown route under other, by its pattern', () => {
    const r = describeEntry(entry({ method: 'POST', route: '/admin/new-thing', body: { on: true } }), names);
    expect(r.actionKey).toBeNull();
    expect(r.area).toBe('other');
    expect(r.target).toBe('');
  });

  it('shows an empty or absent value as a dash', () => {
    const r = describeEntry(entry({ body: { key: '', list: [] } }), names);
    expect(r.details.map((d) => d.value)).toEqual(['—', '—']);
  });

  it('filters by area, actor and text together', () => {
    const rows = [
      describeEntry(entry({ params: { id: 'U1' }, body: { systemRole: 'admin' } }), names),
      describeEntry(entry({ actor: 'b@x', method: 'PUT', route: '/admin/sections/{key}', params: { key: 'review' } }), names),
    ];
    const label = (r: { actionKey: string | null }) => r.actionKey ?? '';
    expect(filterRows(rows, 'access', '', '', label).length).toBe(1);
    expect(filterRows(rows, '', 'admin@x', '', label).length).toBe(1);
    expect(filterRows(rows, '', '', 'olena', label).length).toBe(1);
    expect(filterRows(rows, '', '', 'systemrole admin', label).length).toBe(1);
  });
});
