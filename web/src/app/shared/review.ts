import { TaskSummary } from './models';
import { ReviewMark } from '../state/reviews.store';

/** A task's ref to a portal document, a section of it when anchored:
 *  "doc:<id>" or "doc:<id>#<anchor>" (api tasks.cleanWikiLinks). */
export interface DocRef {
  id: string;
  anchor?: string;
}

const DOC = 'doc:';

export function parseDocRef(ref: string): DocRef | null {
  if (!ref.startsWith(DOC)) return null;
  const body = ref.slice(DOC.length);
  const hash = body.indexOf('#');
  if (hash < 0) return body ? { id: body } : null;
  const id = body.slice(0, hash);
  const anchor = body.slice(hash + 1);
  if (!id) return null;
  return anchor ? { id, anchor } : { id };
}

export function docRef(id: string, anchor?: string): string {
  return anchor ? `${DOC}${id}#${anchor}` : DOC + id;
}

/** How an anchor reads next to a document's title: a finding by its number
 *  ("f-2-1" → "2.1"), a heading by its words. */
export function anchorLabel(anchor: string): string {
  if (anchor.startsWith('f-')) return anchor.slice(2).replace(/-/g, '.');
  if (anchor.startsWith('s-')) return anchor.slice(2).replace(/-/g, ' ');
  return anchor;
}

/** Material Symbols per mark — the report's own glyphs stay out of the UI. */
export const REVIEW_MARK_ICON: Record<ReviewMark, string> = {
  bug: 'bug_report',
  risk: 'warning',
  quality: 'tune',
  metadata: 'schema',
  clean: 'task_alt',
  check: 'help',
};

/** Groups the tasks linked to one document by the anchor they point at; a
 *  link to the whole document is under ''. A task linked twice to one anchor
 *  is listed once. */
export function tasksByAnchor(tasks: readonly TaskSummary[], docId: string): Map<string, TaskSummary[]> {
  const out = new Map<string, TaskSummary[]>();
  for (const t of tasks) {
    const anchors = new Set<string>();
    for (const ref of t.wikiLinks ?? []) {
      const r = parseDocRef(ref);
      if (r && r.id === docId) anchors.add(r.anchor ?? '');
    }
    for (const a of anchors) {
      const list = out.get(a) ?? [];
      list.push(t);
      out.set(a, list);
    }
  }
  return out;
}
