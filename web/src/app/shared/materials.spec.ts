import { DocumentMeta } from '../state/documents.store';
import { filterMaterials, isMaterial, linkCandidates, projectMaterials } from './materials';

function doc(id: string, over: Partial<DocumentMeta> = {}): DocumentMeta {
  return {
    id, title: id, kind: 'document', lang: 'uk', status: 'manual',
    createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', ...over
  };
}

describe('materials', () => {
  const list = [
    doc('brief', { title: 'Бриф DARK Flow', projectIds: ['p1'], category: 'brief', updatedAt: '2026-11-10T00:00:00Z' }),
    doc('mock', { title: 'Макети', projectIds: ['p1', 'p2'], category: 'spec', updatedAt: '2026-11-12T00:00:00Z' }),
    doc('plan', { title: 'План запуску', projectIds: ['p2'], category: 'plan' }),
    doc('wiki', { title: 'Регламент складу' }),
    doc('link', { title: 'Зовнішній бриф', status: 'link_only' }),
  ];

  it('isMaterial needs a project', () => {
    expect(isMaterial(list[0])).toBeTrue();
    expect(isMaterial(list[3])).toBeFalse();
    expect(isMaterial({ projectIds: [] })).toBeFalse();
  });

  it('filterMaterials keeps project documents only, newest first', () => {
    const ids = (f: Parameters<typeof filterMaterials>[1]) => filterMaterials(list, f).map((d) => d.id);
    expect(ids({ project: '', category: '', q: '' })).toEqual(['mock', 'brief', 'plan']);
    expect(ids({ project: 'p2', category: '', q: '' })).toEqual(['mock', 'plan']);
    expect(ids({ project: '', category: 'brief', q: '' })).toEqual(['brief']);
    expect(ids({ project: '', category: '', q: 'dark бриф' })).toEqual(['brief']);
    expect(ids({ project: 'p2', category: 'brief', q: '' })).toEqual([]);
  });

  it('projectMaterials lists one project', () => {
    expect(projectMaterials(list, 'p1').map((d) => d.id)).toEqual(['mock', 'brief']);
  });

  it('linkCandidates skips the project\'s own and link-only documents, and needs a query', () => {
    expect(linkCandidates(list, 'p1', '')).toEqual([]);
    expect(linkCandidates(list, 'p1', 'бриф').map((d) => d.id)).toEqual([]);
    expect(linkCandidates(list, 'p2', 'бриф').map((d) => d.id)).toEqual(['brief']);
    expect(linkCandidates(list, 'p1', 'регламент').map((d) => d.id)).toEqual(['wiki']);
    expect(linkCandidates(list, 'p1', 'а', 1).length).toBe(1);
  });
});
