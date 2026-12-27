import { WikiIndexEntry } from '../state/wiki.store';
import { DocumentMeta, docIcon, isEmojiIcon } from '../state/documents.store';
import { anchorLabel, parseDocRef } from './review';

/** A task's /wiki ref, resolved for rendering. `route` is null when the
 *  target is gone (a deleted document, a retired article) — the row stays
 *  so whoever can edit sees it and removes it, instead of it vanishing. */
export interface WikiLinkView {
  ref: string;
  route: string[] | null;
  /** The section of the document the ref points at ("doc:<id>#<anchor>"). */
  fragment?: string;
  title: string;
  icon: string;
}

export interface WikiLinkOption { ref: string; title: string; }

const ARTICLE = 'article:';
const DOC = 'doc:';

export function resolveWikiLink(
  ref: string, articles: WikiIndexEntry[], docs: DocumentMeta[],
): WikiLinkView {
  if (ref.startsWith(ARTICLE)) {
    const slug = ref.slice(ARTICLE.length);
    const a = articles.find((x) => x.slug === slug);
    if (a) return { ref, route: ['/wiki', slug], title: a.title, icon: a.icon };
  } else if (ref.startsWith(DOC)) {
    const r = parseDocRef(ref);
    const d = r ? docs.find((x) => x.id === r.id) : undefined;
    if (r && d) {
      const icon = docIcon(d);
      const view: WikiLinkView = { ref, route: ['/wiki/doc', d.id], title: d.title, icon: isEmojiIcon(icon) ? 'article' : icon };
      // A section of a review report opens on the review screen, where the
      // sections carry their anchors.
      if (r.anchor) {
        return {
          ...view,
          route: d.category === 'review' ? ['/review', d.id] : view.route,
          fragment: r.anchor,
          title: `${d.title} · ${anchorLabel(r.anchor)}`,
        };
      }
      return view;
    }
  }
  return { ref, route: null, title: '', icon: 'link_off' };
}

/** What a picker can still offer: every article and document not already
 *  in `current`, articles in handbook order, documents by title. */
export function wikiLinkOptions(
  current: readonly string[], articles: WikiIndexEntry[], docs: DocumentMeta[],
): { articles: WikiLinkOption[]; docs: WikiLinkOption[] } {
  const cur = new Set(current);
  return {
    articles: articles
      .map((a) => ({ ref: ARTICLE + a.slug, title: a.title }))
      .filter((o) => !cur.has(o.ref)),
    docs: docs
      .map((d) => ({ ref: DOC + d.id, title: d.title }))
      .filter((o) => !cur.has(o.ref))
      .sort((a, b) => a.title.localeCompare(b.title)),
  };
}
