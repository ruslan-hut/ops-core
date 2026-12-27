import { resolveWikiLink, wikiLinkOptions } from './wiki-links';
import { WikiIndexEntry } from '../state/wiki.store';
import { DocumentMeta } from '../state/documents.store';

const articles: WikiIndexEntry[] = [
  { slug: 'task-standard', order: 1, icon: 'task_alt', title: 'Task standard', subtitle: '', summary: '' },
  { slug: 'recurring', order: 2, icon: 'event_repeat', title: 'Recurring', subtitle: '', summary: '' },
];
const doc = (id: string, title: string, icon?: string): DocumentMeta => ({
  id, title, icon, kind: 'document', lang: 'uk', status: 'imported', createdAt: '', updatedAt: '',
});
const docs = [doc('DC2', 'Zeta'), doc('DC1', 'Alpha', '\u{1F4C4}')];

describe('resolveWikiLink', () => {
  it('routes an article to its slug', () => {
    expect(resolveWikiLink('article:recurring', articles, docs))
      .toEqual({ ref: 'article:recurring', route: ['/wiki', 'recurring'], title: 'Recurring', icon: 'event_repeat' });
  });

  it('routes a document and swaps an emoji icon for a ligature', () => {
    const v = resolveWikiLink('doc:DC1', articles, docs);
    expect(v.route).toEqual(['/wiki/doc', 'DC1']);
    expect(v.title).toBe('Alpha');
    expect(v.icon).toBe('article');
  });

  it('opens a section of a review report on the review screen', () => {
    const report = { ...doc('DC3', 'Review'), category: 'review' as const };
    const v = resolveWikiLink('doc:DC3#f-2-1', articles, [...docs, report]);
    expect(v.route).toEqual(['/review', 'DC3']);
    expect(v.fragment).toBe('f-2-1');
    expect(v.title).toBe('Review · 2.1');
  });

  it('keeps an anchor on an ordinary document in the portal', () => {
    const v = resolveWikiLink('doc:DC2#s-intro', articles, docs);
    expect(v.route).toEqual(['/wiki/doc', 'DC2']);
    expect(v.fragment).toBe('s-intro');
  });

  it('keeps an unknown ref as unresolved rather than dropping it', () => {
    for (const ref of ['doc:DC404', 'doc:DC404#f-1', 'article:gone', 'junk']) {
      expect(resolveWikiLink(ref, articles, docs)).toEqual({ ref, route: null, title: '', icon: 'link_off' });
    }
  });
});

describe('wikiLinkOptions', () => {
  it('drops what is already linked and sorts documents by title', () => {
    const o = wikiLinkOptions(['article:task-standard', 'doc:DC9'], articles, docs);
    expect(o.articles.map((x) => x.ref)).toEqual(['article:recurring']);
    expect(o.docs.map((x) => x.title)).toEqual(['Alpha', 'Zeta']);
  });
});
