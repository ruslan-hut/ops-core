/**
 * The wiki's section tree (api documents.Rubric, GET /wiki/rubrics): two
 * levels — a section and its subsections. Pure, so the catalog, the editors
 * and their specs read the same tree.
 */

export interface WikiRubric {
  id: string;
  title: string;
  /** Absent for a top-level section. */
  parentId?: string;
  /** Sorts siblings, ascending. */
  order: number;
  /** The access a new document filed here starts with (never 'project');
   *  closes nothing itself. */
  access?: '' | 'chiefs' | 'department' | 'people';
  ownerUnitId?: string;
  readers?: string[];
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  updatedBy?: string;
}

export interface RubricNode {
  rubric: WikiRubric;
  children: WikiRubric[];
}

/** Siblings in their order, the name settling a tie. */
export function bySibling(a: WikiRubric, b: WikiRubric): number {
  return a.order - b.order || a.title.localeCompare(b.title, 'uk') || a.id.localeCompare(b.id);
}

/** The tree, sorted. A subsection whose parent is gone stands at the top. */
export function rubricTree(list: readonly WikiRubric[]): RubricNode[] {
  const ids = new Set(list.map((r) => r.id));
  const tops = list.filter((r) => !r.parentId || !ids.has(r.parentId)).sort(bySibling);
  return tops.map((rubric) => ({
    rubric,
    children: list.filter((r) => r.parentId === rubric.id).sort(bySibling),
  }));
}

/** The tree in reading order: each section followed by its subsections. */
export function rubricsInOrder(list: readonly WikiRubric[]): WikiRubric[] {
  return rubricTree(list).flatMap((n) => [n.rubric, ...n.children]);
}

/** "Section / Subsection" — how a subsection is named outside the tree. */
export function rubricPath(r: WikiRubric, list: readonly WikiRubric[]): string {
  const parent = r.parentId ? list.find((p) => p.id === r.parentId) : undefined;
  return parent ? `${parent.title} / ${r.title}` : r.title;
}

export interface RubricOption {
  value: string;
  label: string;
}

/** The sections a document may be filed into, in reading order: those `may`
 *  allows, plus `keep` — where the document already is — so a select never
 *  loses its value. */
export function rubricOptions(
  list: readonly WikiRubric[], may: (r: WikiRubric) => boolean, keep = '',
): RubricOption[] {
  return rubricsInOrder(list)
    .filter((r) => may(r) || r.id === keep)
    .map((r) => ({ value: r.id, label: rubricPath(r, list) }));
}

/** The order that moves a rubric one place up (-1) or down (+1) among its
 *  siblings without touching theirs — a number between the two it lands
 *  between. Null when it is already at that end. */
export function moveOrder(list: readonly WikiRubric[], id: string, dir: -1 | 1): number | null {
  const ids = new Set(list.map((r) => r.id));
  const parentOf = (r: WikiRubric) => (r.parentId && ids.has(r.parentId) ? r.parentId : '');
  const me = list.find((r) => r.id === id);
  if (!me) return null;
  const sibs = list.filter((r) => parentOf(r) === parentOf(me)).sort(bySibling);
  const at = sibs.findIndex((r) => r.id === id);
  const to = at + dir;
  if (to < 0 || to >= sibs.length) return null;
  const past = sibs[to + dir];
  if (!past) return sibs[to].order + dir;
  return (sibs[to].order + past.order) / 2;
}

/** Error codes of the section endpoints with their own copy. */
const RUBRIC_ERROR_CODES = new Set([
  'forbidden', 'duplicate_rubric', 'rubric_not_empty', 'rubric_too_deep', 'invalid_rubric', 'unknown_rubric', 'missing_title',
]);

/** i18n key of a section endpoint's error, a generic one when it has none. */
export function rubricErrorKey(code: unknown): string {
  const c = typeof code === 'string' ? code : '';
  if (RUBRIC_ERROR_CODES.has(c)) return `wiki.rubrics.errors.${c}`;
  // A section's default access is refused with the documents' own codes.
  return ACCESS_ERROR_CODES.has(c) ? `wiki.import.errors.${c}` : 'common.error';
}

const ACCESS_ERROR_CODES = new Set(['invalid_access', 'owner_required', 'owner_forbidden', 'unknown_reader', 'too_many_readers']);
