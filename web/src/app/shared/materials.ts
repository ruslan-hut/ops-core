import { DocCategory, DocumentMeta } from '../state/documents.store';
import { normText, queryTokens } from './doc-catalog';

/**
 * Project materials: portal documents bound to one or more projects
 * (`projectIds`). Pure selection rules behind the project card's materials
 * block and the /projects/materials list.
 */

/** A document is a material when it serves at least one project. */
export function isMaterial(d: Pick<DocumentMeta, 'projectIds'>): boolean {
  return (d.projectIds?.length ?? 0) > 0;
}

/** Every word of the query in the title or the summary. */
function matches(d: DocumentMeta, tokens: readonly string[]): boolean {
  if (!tokens.length) return true;
  const hay = normText(`${d.title} ${d.summary ?? ''}`);
  return tokens.every((t) => hay.includes(t));
}

/** Newest first, then by title — what changed last is what people look for. */
function byRecent(a: DocumentMeta, b: DocumentMeta): number {
  return b.updatedAt.localeCompare(a.updatedAt) || a.title.localeCompare(b.title, 'uk');
}

export interface MaterialFilter {
  /** A project id; '' = every project. */
  project: string;
  /** A category; '' = any. */
  category: DocCategory;
  q: string;
}

/** The materials list: documents serving a project, narrowed by the filter. */
export function filterMaterials(list: readonly DocumentMeta[], f: MaterialFilter): DocumentMeta[] {
  const tokens = queryTokens(f.q);
  return list
    .filter((d) => isMaterial(d))
    .filter((d) => !f.project || (d.projectIds ?? []).includes(f.project))
    .filter((d) => !f.category || d.category === f.category)
    .filter((d) => matches(d, tokens))
    .sort(byRecent);
}

/** One project's materials, newest first. */
export function projectMaterials(list: readonly DocumentMeta[], projectId: string): DocumentMeta[] {
  return filterMaterials(list, { project: projectId, category: '', q: '' });
}

/** Documents that may be bound to a project: not already its own, not a
 *  link-only entry (nothing to read in OpsCore), matching the query. Capped,
 *  since the portal holds hundreds. */
export function linkCandidates(
  list: readonly DocumentMeta[], projectId: string, q: string, limit = 20
): DocumentMeta[] {
  const tokens = queryTokens(q);
  if (!tokens.length) return [];
  return list
    .filter((d) => d.status !== 'link_only' && !(d.projectIds ?? []).includes(projectId))
    .filter((d) => matches(d, tokens))
    .sort((a, b) => a.title.localeCompare(b.title, 'uk'))
    .slice(0, limit);
}
