import { AuthUser } from '../../shared/models';
import { AccessMatrix } from '../../state/admin.store';
import { countByColumn, filterPeople, joinPeople } from './access-matrix';

const matrix: AccessMatrix = {
  columns: ['admin', 'review', 'influence'],
  people: [
    { id: 'u2', access: { review: { via: ['unit'], unit: 'IT' } } },
    { id: 'u1', access: { admin: { via: ['role'] }, review: { via: ['person'] } } },
    { id: 'ghost', access: {} },
  ],
};

const users = [
  { id: 'u1', email: 'olena@x', name: 'Olena Koval', departmentName: 'IT' },
  { id: 'u2', email: 'ihor@x', name: 'Ihor Savchuk', departmentName: 'Marketing' },
] as AuthUser[];

describe('access matrix', () => {
  it('joins the directory and sorts by name, keeping unknown ids', () => {
    const rows = joinPeople(matrix, users);
    expect(rows.map((r) => r.id)).toEqual(['ghost', 'u2', 'u1']);
    expect(rows.find((r) => r.id === 'ghost')!.name).toBe('ghost');
    expect(rows.find((r) => r.id === 'u2')!.department).toBe('Marketing');
  });

  it('counts the holders of every column, zero included', () => {
    expect(countByColumn(matrix)).toEqual({ admin: 1, review: 2, influence: 0 });
  });

  it('filters by a column and by the search together', () => {
    const rows = joinPeople(matrix, users);
    expect(filterPeople(rows, '', 'review').map((r) => r.id)).toEqual(['u2', 'u1']);
    expect(filterPeople(rows, 'mark', 'review').map((r) => r.id)).toEqual(['u2']);
    expect(filterPeople(rows, 'olena', '').map((r) => r.id)).toEqual(['u1']);
    expect(filterPeople(rows, '', 'influence')).toEqual([]);
  });
});
