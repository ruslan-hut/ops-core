import { DocSearchHit, DocumentMeta, docIcon, isEmojiIcon } from '../state/documents.store';
import { normalizeDocUrl } from '../state/doc-url';
import { WikiIndexEntry } from '../state/wiki.store';
import { langLabel, versionsOf } from './doc-langs';
import { WikiRubric, rubricTree } from './wiki-rubrics';

/**
 * The wiki as a card index: every document and handbook article on one shelf
 * (rubric), searchable, with the language versions of a material and the
 * numbered versions of a document folded into one row. Languages fold only by
 * the link stored on the documents, v1/v2 by the title. Pure, so the screen
 * only renders what this decides.
 *
 * A document's shelf is, in order: the wiki section it is filed under (a
 * WikiRubric, two levels deep), the section of the training-materials
 * register it sits in (its knowledge-graph card), or a shelf named after its
 * type. A register section spelled like a top-level wiki section lands on
 * that wiki section's shelf. (Until the server's rubric migration runs, the
 * free-text `rubric` of a document stands in for the wiki section.)
 */

/** The document types the catalog tells apart — the knowledge-graph card's
 *  vocabulary plus the project-material categories. */
export const CATALOG_TYPES = [
  'reg', 'instr', 'flow', 'form', 'tool', 'tmpl', 'tracker', 'registry', 'report',
  'checklist', 'train', 'folder', 'container', 'brief', 'spec', 'plan', 'notes', 'review', 'other',
] as const;
export type CatalogType = typeof CATALOG_TYPES[number];

const TYPE_ICONS: Record<CatalogType, string> = {
  reg: 'gavel', instr: 'menu_book', flow: 'account_tree', form: 'assignment', tool: 'build',
  tmpl: 'content_copy', tracker: 'track_changes', registry: 'table_view', report: 'analytics',
  checklist: 'checklist', train: 'school', folder: 'folder', container: 'collections_bookmark',
  brief: 'description', spec: 'description', plan: 'event_note', notes: 'sticky_note_2',
  review: 'rate_review', other: 'article',
};

/** Shelves named after a type, for documents no rubric or register places.
 *  Operational ones (regulations, instructions, flows, tools) lead the index,
 *  ahead of the register; the rest follow it. */
const TYPE_SHELVES: Record<string, { key: string; order: number }> = {
  reg: { key: 'regulations', order: 10 },
  instr: { key: 'instructions', order: 11 },
  flow: { key: 'flows', order: 12 },
  form: { key: 'tools', order: 13 }, tool: { key: 'tools', order: 13 }, tmpl: { key: 'tools', order: 13 },
  tracker: { key: 'tools', order: 13 }, registry: { key: 'tools', order: 13 }, report: { key: 'tools', order: 13 },
  checklist: { key: 'tools', order: 13 }, folder: { key: 'tools', order: 13 }, container: { key: 'tools', order: 13 },
  train: { key: 'training', order: 900 },
  brief: { key: 'projectMaterials', order: 910 }, spec: { key: 'projectMaterials', order: 910 },
  plan: { key: 'projectMaterials', order: 910 }, notes: { key: 'projectMaterials', order: 910 },
  review: { key: 'reviews', order: 920 },
};
const OTHER_SHELF = { key: 'other', order: 999 };

/** The handbook's shelf key. */
export const HANDBOOK = 'handbook';
/** Lenses over the whole index rather than a rubric. */
export const SHELF_ALL = '';
export const SHELF_DEPT = 'dept';
export const SHELF_PROJECTS = 'projects';

/** A shelf of the index. A type shelf and the handbook carry an i18n key
 *  (`wiki.catalog.shelves.<labelKey>`); a rubric carries its own name. */
export interface Shelf {
  key: string;
  label: string;
  labelKey: string;
  order: number;
  /** A wiki section's place in the tree's reading order. */
  seq?: number;
  /** The wiki section behind the shelf. */
  rubricId?: string;
  /** A subsection's parent shelf. */
  parent?: string;
  /** "Section / Subsection" — a subsection's name outside the tree. */
  path?: string;
}

/** Where wiki sections stand in the index: after the handbook and the
 *  operational type shelves, ahead of the register. */
const RUBRIC_ORDER = 50;

/** The wiki sections as shelves: by id, and the top-level ones by name so a
 *  register section of that name joins them. */
export interface RubricShelves {
  byId: Map<string, Shelf>;
  byName: Map<string, Shelf>;
}

export function rubricShelves(list: readonly WikiRubric[]): RubricShelves {
  const byId = new Map<string, Shelf>();
  const byName = new Map<string, Shelf>();
  let seq = 0;
  for (const n of rubricTree(list)) {
    const top: Shelf = {
      key: `w:${n.rubric.id}`, label: n.rubric.title, labelKey: '', order: RUBRIC_ORDER, seq: seq++, rubricId: n.rubric.id,
    };
    byId.set(n.rubric.id, top);
    if (!byName.has(normText(top.label))) byName.set(normText(top.label), top);
    for (const c of n.children) {
      byId.set(c.id, {
        key: `w:${c.id}`, label: c.title, labelKey: '', order: RUBRIC_ORDER, seq: seq++, rubricId: c.id,
        parent: top.key, path: `${n.rubric.title} / ${c.title}`,
      });
    }
  }
  return { byId, byName };
}

const NO_RUBRICS: RubricShelves = { byId: new Map(), byName: new Map() };

export interface CatalogEntry {
  /** Document id, or `hb:<slug>` for a handbook article. */
  id: string;
  handbook: boolean;
  /** Title without emoji, as shown. */
  title: string;
  /** Title without its variant suffix — what a folded row shows. */
  base: string;
  /** A linked version's language mark ("UA", "PL"); otherwise what the title
   *  ends with ("ENG", "v2", …), empty when it carries none. */
  variant: string;
  /** The material's language versions, this one included, main one first.
   *  They sit on the main one's shelf and make one row. */
  versions?: CatalogEntry[];
  summary: string;
  icon: string;
  type: CatalogType | '';
  shelf: Shelf;
  /** Where it lives: a provider (notion, gdoc, …) or `opscore`. */
  source: string;
  /** Opens outside OpsCore (a link-only entry). */
  external: boolean;
  url: string;
  link: string[];
  updatedAt: string;
  /** Register position or handbook order; MAX_SAFE_INTEGER when none. */
  order: number;
  doc?: DocumentMeta;
  /** Everything search reads, normalised (normText). */
  text: string;
}

/** One line of the list: a document, or the versions of one. */
export interface CatalogRow {
  key: string;
  title: string;
  primary: CatalogEntry;
  /** Two or more when variants were folded; their chips link to each. */
  variants: CatalogEntry[];
  /** Found by its content, not its card: the passage that shows why. */
  snippet?: SnippetPart[];
}

/** A run of a snippet, marked when it is a matched word. */
export interface SnippetPart {
  text: string;
  mark: boolean;
}

/** Emoji, not every pictograph: ™ and © stay; a text-style symbol goes only
 *  when it is asked to draw as emoji (followed by U+FE0F, like a warning sign). */
const PICTOGRAPHS = /\p{Emoji_Presentation}|\p{Extended_Pictographic}\u{FE0F}|[\u{FE0F}\u{200D}]/gu;

/** A title as the UI shows it: no emoji (the UI renders none), single spaces. */
export function cleanTitle(s: string): string {
  return s.replace(PICTOGRAPHS, '').replace(/\s+/g, ' ').trim();
}

/** Text for matching: lower case, no apostrophes of any kind, ё as е, no
 *  emoji, single spaces. */
export function normText(s: string): string {
  return s
    .toLowerCase()
    .replace(PICTOGRAPHS, '')
    .replace(/[’ʼ'`]/g, '')
    .replace(/ё/g, 'е')
    .replace(/\s+/g, ' ')
    .trim();
}

/** The search box's words; every one must match. */
export function queryTokens(q: string): string[] {
  return normText(q).split(' ').filter(Boolean);
}

/** A register section arrives in capitals. The index shows it in sentence
 *  case, keeping Latin abbreviations (CRM, B2B) as they are. A name with any
 *  lower-case letter is left alone. */
export function shelfCase(s: string): string {
  const t = s.replace(/\s+/g, ' ').trim();
  if (!t || /\p{Ll}/u.test(t)) return t;
  const words = t.split(' ').map((w) => (/^[A-Z0-9&/+-]+$/.test(w) ? w : w.toLowerCase()));
  const out = words.join(' ');
  return out.charAt(0).toUpperCase() + out.slice(1);
}

/** The closing bracket is optional: titles come with it missing. */
const VARIANT_SUFFIX = /\s*\((UA|PL|ENG|EN|CZ|RU|DE|v\d+(?:\s*(?:[–/-])\s*v?\d+)?)\)?\s*$/i;

/** Splits "DARK PRO BASE (UA)" into its base and variant. */
export function splitVariant(title: string): { base: string; variant: string } {
  const m = title.match(VARIANT_SUFFIX);
  if (!m || m.index === undefined || m.index === 0) return { base: title, variant: '' };
  const v = m[1];
  return { base: title.slice(0, m.index).trim(), variant: /^v/i.test(v) ? v.toLowerCase() : v.toUpperCase() };
}

/** The catalog type of a document: its graph card, else its category, else a
 *  diagram is a flow. */
export function typeOf(d: DocumentMeta): CatalogType | '' {
  const t = d.graph?.docType;
  if (t && (CATALOG_TYPES as readonly string[]).includes(t)) return t as CatalogType;
  if (t) return 'other';
  switch (d.category) {
    case 'instruction': return 'instr';
    case 'brief': case 'spec': case 'plan': case 'notes': case 'review': case 'other': return d.category;
  }
  return d.kind === 'diagram' ? 'flow' : '';
}

function rubricShelf(name: string, rubrics: RubricShelves): Shelf {
  const cased = shelfCase(name);
  const label = cased.charAt(0).toUpperCase() + cased.slice(1);
  return rubrics.byName.get(normText(label)) ?? { key: `r:${normText(label)}`, label, labelKey: '', order: 500 };
}

/** The shelf a document sits on. Register order is filled in by
 *  buildEntries, which sees every document of a section. */
export function shelfOf(d: DocumentMeta, rubrics: RubricShelves = NO_RUBRICS): Shelf {
  const filed = d.rubricId ? rubrics.byId.get(d.rubricId) : undefined;
  if (filed) return filed;
  if (d.rubric?.trim()) return rubricShelf(d.rubric, rubrics);
  const section = d.graph?.catalog?.section;
  if (section?.trim()) return rubricShelf(section, rubrics);
  const t = TYPE_SHELVES[typeOf(d)] ?? OTHER_SHELF;
  return { key: `t:${t.key}`, label: '', labelKey: t.key, order: t.order };
}

function sourceOf(d: DocumentMeta): string {
  if (!d.source) return 'opscore';
  return normalizeDocUrl(d.source.url)?.provider ?? d.source.provider ?? 'other';
}

/** Every document and handbook article as an index card. */
export function buildEntries(
  docs: readonly DocumentMeta[], handbook: readonly WikiIndexEntry[], rubrics: readonly WikiRubric[] = [],
): CatalogEntry[] {
  const out: CatalogEntry[] = [];
  const shelves = rubricShelves(rubrics);
  const hbShelf: Shelf = { key: HANDBOOK, label: '', labelKey: HANDBOOK, order: 0 };
  for (const h of handbook) {
    const title = cleanTitle(h.title);
    out.push({
      id: `hb:${h.slug}`, handbook: true, title, base: title, variant: '',
      summary: h.subtitle || h.summary, icon: h.icon, type: '', shelf: hbShelf,
      source: 'opscore', external: false, url: '', link: ['/wiki', h.slug], updatedAt: '',
      order: h.order, text: normText([h.title, h.subtitle, h.summary].join(' ')),
    });
  }
  for (const d of docs) {
    const title = cleanTitle(d.title);
    const { base, variant } = splitVariant(title);
    const external = d.status === 'link_only' && !!d.source;
    const type = typeOf(d);
    const icon = d.icon && !isEmojiIcon(d.icon) ? d.icon : type ? TYPE_ICONS[type] : docIcon({ ...d, icon: undefined });
    const pos = d.graph?.catalog?.pos;
    const shelf = shelfOf(d, shelves);
    out.push({
      id: d.id, handbook: false, title, base, variant, summary: d.summary ?? '', icon, type,
      shelf, source: sourceOf(d), external, url: external ? d.source!.url : '',
      link: ['/wiki/doc', d.id], updatedAt: d.updatedAt,
      order: typeof pos === 'number' && pos > 0 ? pos : Number.MAX_SAFE_INTEGER, doc: d,
      text: normText([d.title, ...(d.graph?.aliases ?? []), d.graph?.catalog?.title ?? '', d.summary ?? '', d.rubric ?? '',
        shelf.rubricId ? (shelf.path ?? shelf.label) : '', d.graph?.catalog?.section ?? ''].join(' ')),
    });
  }
  // A rubric shelf sits where the register puts its first document; one the
  // register does not know follows the register. Its name is the one its
  // first document spells — register order, then the alphabet — so two
  // spellings of one rubric always show the same.
  const first = new Map<string, CatalogEntry>();
  const before = (a: CatalogEntry, b: CatalogEntry) =>
    a.order < b.order || (a.order === b.order && a.shelf.label.localeCompare(b.shelf.label, 'uk') < 0);
  for (const e of out) {
    if (!e.shelf.key.startsWith('r:')) continue;
    const cur = first.get(e.shelf.key);
    if (!cur || before(e, cur)) first.set(e.shelf.key, e);
  }
  for (const e of out) {
    const lead = first.get(e.shelf.key);
    if (!lead) continue;
    const order = lead.order === Number.MAX_SAFE_INTEGER ? 800 : 100 + Math.min(lead.order, 699);
    e.shelf = { ...e.shelf, label: lead.shelf.label, order };
  }
  linkVersions(out, docs);
  return out;
}

/** Joins the language versions the documents name: each entry of a material
 *  gets the whole set and its language's mark, and moves to the main
 *  version's shelf, so the material is counted and found in one place. */
function linkVersions(entries: readonly CatalogEntry[], docs: readonly DocumentMeta[]): void {
  const metas = new Map(docs.map((d) => [d.id, d] as const));
  const byId = new Map(entries.map((e) => [e.id, e] as const));
  for (const e of entries) {
    if (!e.doc || e.versions) continue;
    const set = versionsOf(e.doc, metas).map((d) => byId.get(d.id)!);
    if (!set.length) continue;
    const shelf = set[0].shelf;
    for (const v of set) {
      v.versions = set;
      v.shelf = shelf;
      v.variant = langLabel(v.doc!.lang);
    }
  }
}

export interface ShelfCount {
  shelf: Shelf;
  /** Rows on the shelf — a section's own and its subsections'. */
  count: number;
  /** 1 for a subsection, under its section in the tree. */
  depth: number;
}

function byShelf(a: Shelf, b: Shelf): number {
  return a.order - b.order || (a.seq ?? 0) - (b.seq ?? 0) ||
    a.label.localeCompare(b.label, 'uk') || a.labelKey.localeCompare(b.labelKey);
}

/** The shelves the entries fill, in index order, with their row counts. A
 *  wiki section nothing fills is listed when `showEmpty` says so (its owner
 *  has to see it to fill it), and a section is listed with any subsection
 *  that is. */
export function shelvesOf(
  entries: readonly CatalogEntry[], rubrics: readonly WikiRubric[] = [],
  showEmpty: (r: WikiRubric) => boolean = () => false,
): ShelfCount[] {
  const tree = rubricShelves(rubrics);
  const shelves = new Map<string, Shelf>();
  for (const e of entries) shelves.set(e.shelf.key, e.shelf);
  for (const r of rubrics) {
    const s = tree.byId.get(r.id);
    if (s && showEmpty(r)) shelves.set(s.key, s);
  }
  const byKey = new Map([...tree.byId.values()].map((s) => [s.key, s] as const));
  for (const s of [...shelves.values()]) {
    const parent = s.parent ? byKey.get(s.parent) : undefined;
    if (parent && !shelves.has(parent.key)) shelves.set(parent.key, parent);
  }
  return [...shelves.values()]
    .sort(byShelf)
    .map((shelf) => ({
      shelf,
      depth: shelf.parent && shelves.has(shelf.parent) ? 1 : 0,
      count: foldRows(entries.filter((e) => e.shelf.key === shelf.key || e.shelf.parent === shelf.key)).length,
    }));
}

export interface CatalogFilter {
  shelf: string;
  q: string;
  type: string;
  source: string;
  /** Only what opens in OpsCore — no link-only entries. */
  contentOnly: boolean;
}

/** Whether an entry is on a lens: the caller's department, their projects. */
export interface Lenses {
  inMyDepartment(unitId: string): boolean;
}

/** True when the entry belongs to the shelf or lens. */
export function onShelf(e: CatalogEntry, shelf: string, lenses: Lenses): boolean {
  switch (shelf) {
    case SHELF_ALL: return true;
    case SHELF_DEPT: return !!e.doc?.ownerUnitId && lenses.inMyDepartment(e.doc.ownerUnitId);
    case SHELF_PROJECTS: return !!e.doc?.projectIds?.length;
    default: return e.shelf.key === shelf || e.shelf.parent === shelf;
  }
}

export function filterEntries(entries: readonly CatalogEntry[], f: CatalogFilter, lenses: Lenses): CatalogEntry[] {
  const tokens = queryTokens(f.q);
  return entries.filter((e) =>
    onShelf(e, f.shelf, lenses) &&
    (!f.type || e.type === f.type) &&
    (!f.source || e.source === f.source) &&
    (!f.contentOnly || !e.external) &&
    tokens.every((t) => e.text.includes(t)));
}

function byEntry(a: CatalogEntry, b: CatalogEntry): number {
  return a.order - b.order || a.base.localeCompare(b.base, 'uk') || a.variant.localeCompare(b.variant);
}

function byVariant(a: CatalogEntry, b: CatalogEntry): number {
  return a.variant.localeCompare(b.variant, 'uk', { numeric: true });
}

const NUMBERED = /^v\d/;

/** Folds entries into rows. The language versions of a material are one row
 *  opening its main version, with every version on it whichever of them the
 *  entries hold. Numbered versions — v1/v2 of one title on one shelf — fold
 *  by the title. Rows are ordered as the shelf orders their first entry. */
export function foldRows(entries: readonly CatalogEntry[]): CatalogRow[] {
  const groups = new Map<string, CatalogEntry[]>();
  const leads = new Set(entries.map((e) => e.versions?.[0] ?? e));
  for (const e of [...leads].sort(byEntry)) {
    const key = !e.versions && NUMBERED.test(e.variant) ? `${e.shelf.key}|${normText(e.base)}` : `id|${e.id}`;
    groups.set(key, [...(groups.get(key) ?? []), e]);
  }
  const rows: CatalogRow[] = [];
  for (const [key, list] of groups) {
    if (list[0].versions) {
      rows.push({ key, title: list[0].base, primary: list[0], variants: list[0].versions });
      continue;
    }
    // Two documents claiming the same variant are two documents, not one.
    const repeats = new Set(list.map((e) => e.variant)).size < list.length;
    if (list.length === 1 || repeats) {
      for (const e of list) rows.push({ key: list.length === 1 ? key : `id|${e.id}`, title: e.title, primary: e, variants: [] });
      continue;
    }
    const variants = [...list].sort(byVariant);
    rows.push({ key, title: list[0].base, primary: variants[0], variants });
  }
  return rows;
}

/** A shelf's rows under its heading, for the whole-index view. */
export interface ShelfGroup {
  shelf: Shelf;
  rows: CatalogRow[];
}

export function groupByShelf(entries: readonly CatalogEntry[]): ShelfGroup[] {
  const byKey = new Map<string, CatalogEntry[]>();
  const shelves = new Map<string, Shelf>();
  for (const e of entries) {
    shelves.set(e.shelf.key, e.shelf);
    byKey.set(e.shelf.key, [...(byKey.get(e.shelf.key) ?? []), e]);
  }
  return [...shelves.values()].sort(byShelf).map((shelf) => ({ shelf, rows: foldRows(byKey.get(shelf.key) ?? []) }));
}

/** Search results: a title match ahead of a match elsewhere, then index order. */
export function rankRows(entries: readonly CatalogEntry[], q: string): CatalogRow[] {
  const tokens = queryTokens(q);
  const inTitle = (e: CatalogEntry) => tokens.every((t) => normText(e.title).includes(t));
  const rows = foldRows(entries);
  return rows
    .map((r, i) => ({ r, i, title: [r.primary, ...r.variants].some(inTitle) }))
    .sort((a, b) => Number(b.title) - Number(a.title) || byShelf(a.r.primary.shelf, b.r.primary.shelf) || a.i - b.i)
    .map((x) => x.r);
}

/** The icon of a catalog type. */
export function typeIcon(t: CatalogType | ''): string {
  return t ? TYPE_ICONS[t] : 'article';
}

/** The shortest query the content search answers. */
export const MIN_CONTENT_QUERY = 3;

/** The query the content search is asked, or '' when it is too short to ask:
 *  normalised, so typing a space or changing case asks nothing new. */
export function contentQuery(q: string): string {
  const n = normText(q);
  return [...n].length >= MIN_CONTENT_QUERY ? n : '';
}

/** Whether the hits answered for one query may stand for another while its
 *  own are on the way: only a narrowing of it, whose hits are among them —
 *  a different query would show rows it does not find. */
export function hitsServe(answered: string, asked: string): boolean {
  return !!answered && !!asked && asked.startsWith(answered);
}

/** A snippet cut at its marks. Ranges out of order, overlapping or outside
 *  the text are tolerated — the server's word, not ours. */
export function snippetParts(snippet: string, marks: readonly (readonly [number, number])[]): SnippetPart[] {
  const parts: SnippetPart[] = [];
  let at = 0;
  for (const [s, e] of [...marks].sort((a, b) => a[0] - b[0])) {
    const from = Math.max(s, at);
    const to = Math.min(e, snippet.length);
    if (to <= from) continue;
    if (from > at) parts.push({ text: snippet.slice(at, from), mark: false });
    parts.push({ text: snippet.slice(from, to), mark: true });
    at = to;
  }
  if (at < snippet.length) parts.push({ text: snippet.slice(at), mark: false });
  return parts;
}

/** The search results with what the documents' content found added under
 *  what their cards found. `pool` is the index as filtered by everything but
 *  the query (shelf, type, source), so a content hit keeps to the same
 *  shelf; `hits` come best first. A document already listed is not listed
 *  again. Variants found together fold into one row, placed by its best
 *  hit and showing that hit's passage. */
export function mergeContentHits(
  metaRows: readonly CatalogRow[], pool: readonly CatalogEntry[], hits: readonly DocSearchHit[],
): CatalogRow[] {
  if (!hits.length) return [...metaRows];
  const listed = new Set(metaRows.flatMap((r) => [r.primary.id, ...r.variants.map((v) => v.id)]));
  const rank = new Map(hits.map((h, i) => [h.id, i] as const));
  const found = pool.filter((e) => !e.handbook && rank.has(e.id) && !listed.has(e.id));
  const rows = foldRows(found).map((r) => {
    const best = (r.variants.length ? r.variants : [r.primary])
      .filter((e) => rank.has(e.id))
      .reduce((a, b) => (rank.get(b.id)! < rank.get(a.id)! ? b : a));
    const hit = hits[rank.get(best.id)!];
    return { at: rank.get(best.id)!, row: { ...r, key: `c|${r.key}`, snippet: snippetParts(hit.snippet, hit.marks) } };
  });
  return [...metaRows, ...rows.sort((a, b) => a.at - b.at).map((x) => x.row)];
}
