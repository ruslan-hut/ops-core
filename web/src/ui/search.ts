/**
 * The one rule for "does this text match what the user typed", shared by every
 * picker and search box in the design system.
 *
 * Each word of the query must occur somewhere in the haystack — anywhere, not
 * only at the start — and the words may come in any order. So "ксен", "артеменко
 * ксен" and "ксенія артеменко" all find "Артеменко Ксенія Андріївна", and "managerof"
 * finds her by email. Matching only the start of the whole label meant a
 * person could be found by surname alone, and only by the first letters of it.
 */

/** Lowercase, unify the apostrophe variants Ukrainian names are typed with
 *  (Мар'яна / Марʼяна / Мар’яна), collapse whitespace. */
export function normSearch(s: string | null | undefined): string {
  return (s ?? '')
    .toLowerCase()
    .replace(/[’ʼ`´]/g, "'")
    .trim()
    .replace(/\s+/g, ' ');
}

/** The query's words, normalised. Empty for a blank query. */
export function searchTokens(query: string | null | undefined): string[] {
  const q = normSearch(query);
  return q ? q.split(' ') : [];
}

/**
 * True when every word of `query` occurs in at least one of `fields`. Words
 * may be split across fields — "артеменко managerof" matches a name and an email
 * together. A blank query matches everything.
 */
export function matchesQuery(query: string | null | undefined, ...fields: (string | null | undefined)[]): boolean {
  const tokens = searchTokens(query);
  if (tokens.length === 0) return true;
  const hay = fields.map(normSearch).join(' ');
  return tokens.every((t) => hay.includes(t));
}
