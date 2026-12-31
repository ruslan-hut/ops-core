import { DocAccess, DocCategory, DocKind, DocSection, DocStatus, DocumentMeta, PortalDocument } from '../../state/documents.store';
import { normalizeDocUrl } from '../../state/doc-url';

/**
 * Pure logic behind the document import wizard (doc-import.component).
 * Kept template-free so the sorting, payload assembly and section edit
 * operations stay unit-testable — same split as resp-import.logic.
 */

/** One row of GET /documents/link-inventory. */
export interface InventoryLink {
  url: string;
  title: string;
  provider: string;
  normKey: string;
  fetchable: boolean;
  references: InventoryRef[];
  document?: InventoryDoc;
}

export interface InventoryRef {
  rowId?: string;
  task?: string;
  processName?: string;
  field: 'tools' | 'regulations' | 'flowchart' | 'document';
  /** Set when field === 'document': the wiki document whose link
   *  sections ("related pages") reference this URL. */
  docId?: string;
  docTitle?: string;
}

export interface InventoryDoc {
  id: string;
  title: string;
  status: DocStatus;
  fetchedAt?: string;
}

/** Shared preview shape of fetch-preview / parse-preview. */
export interface DocPreview {
  provider?: string;
  normKey?: string;
  title: string;
  kind: DocKind;
  sections: DocSection[];
  warnings: string[];
  /** Pre-conversion source (Notion block JSON, exported HTML, extracted
   *  text) — shown in the editor's raw pane so parsing losses are visible
   *  and can be reported for parser upgrades. Never committed. */
  raw?: string;
}

/** Editable metadata the wizard's editor step maintains. */
export interface DocDraft {
  title: string;
  summary: string;
  icon: string;
  kind: DocKind;
  lang: string;
  status: DocStatus;
  sourceUrl: string;
  sections: DocSection[];
  category: DocCategory;
  /** Restricted section the document is closed to; '' = open to everyone. */
  section: string;
  /** Unit that keeps the document; '' = none. */
  ownerUnitId: string;
  access: DocAccess;
  /** The people a 'people' document is open to (lower-case emails). */
  readers: string[];
  /** Wiki section (WikiRubric id); '' = by register section or type. */
  rubricId: string;
  /** Transient: how many projects the document serves (the wizard does not
   *  edit bindings). Not part of the commit. */
  projectCount?: number;
  /** Transient raw source for the raw pane — not part of the commit. */
  raw?: string;
}

/** Error codes the import endpoints return that have their own i18n copy. */
const IMPORT_ERROR_CODES = new Set([
  'invalid_url', 'unsupported_provider', 'not_public',
  'notion_not_configured', 'miro_not_configured',
  'unsupported_format', 'parse_failed', 'too_large',
  'duplicate_source', 'fetch_failed',
  'invalid_sections', 'invalid_status', 'missing_title',
  'invalid_category', 'invalid_section', 'section_forbidden',
  'invalid_access', 'owner_required', 'project_required', 'graph_backed', 'owner_forbidden',
  'invalid_rubric', 'unknown_rubric', 'rubric_forbidden', 'unknown_reader', 'too_many_readers',
  'invalid_lang', 'lang_linked',
]);

/** Maps a backend error code to its i18n key, generic fallback included. */
export function importErrorKey(code: unknown): string {
  const c = typeof code === 'string' ? code : '';
  return `wiki.import.errors.${IMPORT_ERROR_CODES.has(c) ? c : 'fetch_failed'}`;
}

/** Import warnings with their own copy; anything else is shown as sent. */
const IMPORT_WARNING_CODES = new Set(['pdf_best_effort', 'no_preview']);

/** i18n key of an import warning, or null when it has none. */
export function importWarningKey(code: string): string | null {
  return IMPORT_WARNING_CODES.has(code) ? `wiki.import.warnings.${code}` : null;
}

/** Wizard status filter values. */
export type InventoryFilter = 'all' | 'pending' | 'done';

/** Filters + searches the inventory list (already server-sorted). */
export function filterInventory(
  links: InventoryLink[], filter: InventoryFilter, query: string
): InventoryLink[] {
  const q = query.trim().toLowerCase();
  return links.filter((l) => {
    if (filter === 'pending' && l.document) return false;
    if (filter === 'done' && !l.document) return false;
    if (!q) return true;
    return (
      l.title.toLowerCase().includes(q) ||
      l.url.toLowerCase().includes(q) ||
      l.references.some((r) =>
        (r.task ?? '').toLowerCase().includes(q) ||
        (r.docTitle ?? '').toLowerCase().includes(q) ||
        (r.processName ?? '').toLowerCase().includes(q))
    );
  });
}

/** Builds the draft the editor step starts from after a preview. */
export function draftFromPreview(
  preview: DocPreview, link: InventoryLink | null, sourceUrl: string
): DocDraft {
  return {
    title: preview.title || link?.title || '',
    summary: '',
    icon: '',
    kind: preview.kind,
    lang: 'uk',
    status: 'imported',
    sourceUrl,
    sections: preview.sections,
    category: '',
    section: '',
    ownerUnitId: '',
    access: '',
    readers: [],
    rubricId: '',
    raw: preview.raw
  };
}

/** The draft an existing document is edited as. */
export function draftFromDocument(doc: PortalDocument): DocDraft {
  return {
    title: doc.title,
    summary: doc.summary ?? '',
    icon: doc.icon ?? '',
    kind: doc.kind,
    lang: doc.lang,
    status: doc.status,
    sourceUrl: doc.source?.url ?? '',
    sections: doc.sections ?? [],
    category: doc.category ?? '',
    section: doc.section ?? '',
    ownerUnitId: doc.ownerUnitId ?? '',
    access: doc.access ?? '',
    readers: doc.readers ?? [],
    rubricId: doc.rubricId ?? '',
    projectCount: doc.projectIds?.length ?? 0
  };
}

/** Draft for the manual-paste path (no preview round-trip yet). */
export function emptyDraft(sourceUrl: string, title: string): DocDraft {
  return {
    title, summary: '', icon: '', kind: 'document', lang: 'uk',
    status: 'manual', sourceUrl, sections: [], category: '', section: '',
    ownerUnitId: '', access: '', readers: [], rubricId: ''
  };
}

/** POST /documents payload from a finished draft. */
export function buildCommitPayload(d: DocDraft): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    title: d.title.trim(),
    kind: d.kind,
    lang: d.lang,
    status: d.status,
    sections: d.sections,
    category: d.category,
    // Always explicit: left out, the server files a review into the review
    // section even for someone the section is closed to (403).
    section: d.section,
    // Explicit too: left out, a new document with an owner would default to
    // its department.
    ownerUnitId: d.ownerUnitId,
    access: d.access || 'company',
    rubricId: d.rubricId
  };
  if (d.access === 'people') payload['readers'] = d.readers;
  if (d.summary.trim()) payload['summary'] = d.summary.trim();
  if (d.icon) payload['icon'] = d.icon;
  if (d.sourceUrl.trim()) payload['sourceUrl'] = d.sourceUrl.trim();
  return payload;
}

// Omitted access lets POST /documents apply the current rubric or project policy.
// Keep the shared edit payload explicit for PATCH and intentional overrides.
export function importPayload(d: DocDraft, projectId: string, explicit: boolean): Record<string, unknown> {
  const body = buildCommitPayload(d);
  if (projectId) body['projectIds'] = [projectId];
  if (!explicit && (projectId || d.rubricId)) {
    delete body['access'];
    delete body['readers'];
  }
  return body;
}

/** Sets the owner unit. Without an owner a department document has no
 *  department, so it goes back to the whole company. */
export function withOwner(d: DocDraft, ownerUnitId: string): DocDraft {
  const access = !ownerUnitId && d.access === 'department' ? '' : d.access;
  return { ...d, ownerUnitId, access };
}

/** Picks a category; a review goes to the review section by default when the
 *  author may open it and has not chosen a section yet. */
export function withCategory(d: DocDraft, category: DocCategory, mine: readonly string[]): DocDraft {
  const section = category === 'review' && !d.section && mine.includes('review') ? 'review' : d.section;
  return { ...d, category, section };
}

/** Sections offered in the picker: the caller's own, plus the document's
 *  current one so an edit never shows a blank choice. */
export function sectionOptions(mine: readonly string[], current: string): string[] {
  return current && !mine.includes(current) ? [...mine, current] : [...mine];
}

/** Payload for one-click link-only registration. */
export function linkOnlyPayload(link: InventoryLink, projectId = ''): Record<string, unknown> {
  return {
    ...(projectId ? { projectIds: [projectId] } : {}),
    title: link.title || link.url,
    kind: link.provider === 'miro' ? 'diagram' : 'document',
    lang: 'uk',
    status: 'link_only',
    sourceUrl: link.url,
    sections: []
  };
}

// ── Section edit operations (immutable) ──────────────────────────────

export function moveSection(sections: DocSection[], index: number, delta: -1 | 1): DocSection[] {
  const target = index + delta;
  if (index < 0 || index >= sections.length || target < 0 || target >= sections.length) {
    return sections;
  }
  const next = [...sections];
  [next[index], next[target]] = [next[target], next[index]];
  return next;
}

export function removeSection(sections: DocSection[], index: number): DocSection[] {
  if (index < 0 || index >= sections.length) return sections;
  return sections.filter((_, i) => i !== index);
}

export function updateSection(sections: DocSection[], index: number, patch: Partial<DocSection>): DocSection[] {
  if (index < 0 || index >= sections.length) return sections;
  return sections.map((s, i) => (i === index ? { ...s, ...patch } : s));
}

/** The single editable text slot of a section, by type. */
export function sectionText(s: DocSection): string {
  if (s.type === 'list') return (s.items ?? []).join('\n');
  return s.text ?? '';
}

/** Writes the edited text back into the right slot. A checklist keeps one
 *  tick per item: the server refuses a list whose ticks and items differ. */
export function withSectionText(s: DocSection, text: string): DocSection {
  if (s.type === 'list') {
    const items = text.split('\n').map((l) => l.trim()).filter(Boolean);
    if (!s.checked?.length) return { ...s, items };
    // Bulk edits can reorder rows. Match each occurrence once, including duplicates.
    const ticks = new Map<string, boolean[]>();
    (s.items ?? []).forEach((item, i) => {
      const key = item.trim();
      if (!ticks.has(key)) ticks.set(key, []);
      ticks.get(key)!.push(s.checked?.[i] ?? false);
    });
    const checked = items.map(item => ticks.get(item)?.shift() ?? false);
    return { ...s, items, checked };
  }
  return { ...s, text };
}

/** Section types the editor writes by hand, in the order its "add" offers them. */
export const ADDABLE_SECTION_TYPES = ['p', 'h1', 'h2', 'h3', 'list', 'quote', 'callout', 'example', 'code'] as const;
export type AddableSectionType = typeof ADDABLE_SECTION_TYPES[number];

/** True when the section's text is editable in the editor. */
export function sectionEditable(s: DocSection): boolean {
  return (ADDABLE_SECTION_TYPES as readonly string[]).includes(s.type);
}

/** An empty section of a type, valid as the server sees it: a code block
 *  needs a language. */
export function newSection(type: AddableSectionType): DocSection {
  switch (type) {
    case 'list': return { type, items: [] };
    case 'callout': return { type, text: '', tone: 'info' };
    case 'code': return { type, text: '', lang: 'text' };
    default: return { type, text: '' };
  }
}

/** Inserts a section before `index` (index === length appends). */
export function insertSection(sections: DocSection[], index: number, section: DocSection): DocSection[] {
  const at = Math.max(0, Math.min(index, sections.length));
  return [...sections.slice(0, at), section, ...sections.slice(at)];
}

/** Provider display icon (Material Symbols). */
export function providerIcon(provider: string): string {
  switch (provider) {
    case 'notion': return 'article';
    case 'gdoc': return 'description';
    case 'gdrive': return 'folder_open';
    case 'gsheet': return 'table_chart';
    case 'gslide': return 'co_present';
    case 'miro': return 'account_tree';
    default: return 'link';
  }
}

/** Meta of the matching registered document, for the status chip. */
export function inventoryStatus(l: InventoryLink): DocStatus | 'none' {
  return l.document?.status ?? 'none';
}

/** Re-joins a fresh documents list onto a stale inventory (after a commit
 *  the realtime event may land before the inventory reload). Keys are
 *  recomputed from the source URL, not read from the stored normKey —
 *  documents registered before a normalizer upgrade must keep matching
 *  their rows (same healing as the server-side inventory join). */
export function joinInventory(links: InventoryLink[], docs: DocumentMeta[]): InventoryLink[] {
  const byKey = new Map<string, DocumentMeta>();
  for (const d of docs) {
    if (!d.source) continue;
    const key = normalizeDocUrl(d.source.url)?.key ?? d.source.normKey;
    if (key) byKey.set(key, d);
  }
  return links.map((l) => {
    const d = byKey.get(l.normKey);
    if (!d) return { ...l, document: undefined };
    return {
      ...l,
      document: { id: d.id, title: d.title, status: d.status, fetchedAt: d.source?.fetchedAt }
    };
  });
}
