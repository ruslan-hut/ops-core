import { matchesQuery } from '../../../ui/search';
import { AuthUser } from '../../shared/models';
import { AccessAuto, AccessCell, AccessMatrix } from '../../state/admin.store';

/** A row of the "by people" view: the matrix row with who the person is. */
export interface MatrixPerson {
  id: string;
  name: string;
  email: string;
  department: string;
  access: Record<string, AccessCell>;
  auto?: AccessAuto;
}

/** Joins the matrix with the directory, sorted by name. A row whose person
 *  the directory does not hold keeps its id as the name rather than vanish. */
export function joinPeople(matrix: AccessMatrix, users: readonly AuthUser[]): MatrixPerson[] {
  const byId = new Map(users.map((u) => [u.id, u]));
  return matrix.people
    .map((row) => {
      const u = byId.get(row.id);
      return {
        id: row.id,
        name: u?.name || u?.email || row.id,
        email: u?.email ?? '',
        department: u?.departmentName ?? '',
        access: row.access,
        ...(row.auto ? { auto: row.auto } : {}),
      };
    })
    .sort((a, b) => a.name.localeCompare(b.name, 'uk'));
}

/** How many people hold each column. */
export function countByColumn(matrix: AccessMatrix): Record<string, number> {
  const out: Record<string, number> = Object.fromEntries(matrix.columns.map((c) => [c, 0]));
  for (const row of matrix.people) {
    for (const col of Object.keys(row.access)) out[col] = (out[col] ?? 0) + 1;
  }
  return out;
}

/** The rows matching a search over name, email and department, and — when a
 *  column is chosen — only those who hold it. */
export function filterPeople(people: readonly MatrixPerson[], q: string, column: string): MatrixPerson[] {
  return people.filter((p) => (!column || !!p.access[column]) && matchesQuery(q, p.name, p.email, p.department));
}
