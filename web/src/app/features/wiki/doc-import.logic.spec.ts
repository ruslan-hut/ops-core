import { DocSection, DocumentMeta } from '../../state/documents.store';
import {
  DocDraft, InventoryLink, buildCommitPayload, sectionOptions, withCategory, draftFromPreview, filterInventory,
  importErrorKey, insertSection, joinInventory, linkOnlyPayload, moveSection, newSection,
  removeSection, sectionEditable, sectionText, updateSection, withOwner, withSectionText
} from './doc-import.logic';

function link(overrides: Partial<InventoryLink> = {}): InventoryLink {
  return {
    url: 'https://notion.so/x-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c',
    title: 'Regulation',
    provider: 'notion',
    normKey: 'notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c',
    fetchable: true,
    references: [{ rowId: 'RR1', task: 'Receiving goods', processName: 'Warehouse', field: 'regulations' }],
    ...overrides
  };
}

describe('doc-import.logic', () => {
  it('importErrorKey maps known codes and falls back', () => {
    expect(importErrorKey('not_public')).toBe('wiki.import.errors.not_public');
    expect(importErrorKey('weird_code')).toBe('wiki.import.errors.fetch_failed');
    expect(importErrorKey(undefined)).toBe('wiki.import.errors.fetch_failed');
  });

  it('filterInventory filters by import state and searches refs', () => {
    const links = [
      link(),
      link({ normKey: 'k2', title: 'Other', document: { id: 'DC1', title: 'Other', status: 'imported' } })
    ];
    expect(filterInventory(links, 'pending', '').length).toBe(1);
    expect(filterInventory(links, 'done', '').length).toBe(1);
    expect(filterInventory(links, 'all', 'receiving').length).toBe(2);
    expect(filterInventory(links, 'all', 'zzz').length).toBe(0);
  });

  it('draftFromPreview prefers the fetched title, falls back to the link label', () => {
    const preview = { title: '', kind: 'document' as const, sections: [], warnings: [] };
    const d = draftFromPreview(preview, link(), 'https://x');
    expect(d.title).toBe('Regulation');
    expect(d.status).toBe('imported');
    expect(d.sourceUrl).toBe('https://x');
  });

  it('buildCommitPayload trims and drops empty optionals', () => {
    const p = buildCommitPayload({
      title: '  T  ', summary: '', icon: '', kind: 'document', lang: 'uk',
      status: 'manual', sourceUrl: ' https://x ', sections: [], category: '', section: '',
      ownerUnitId: '', access: '', readers: [], rubricId: ''
    });
    expect(p['title']).toBe('T');
    expect('summary' in p).toBeFalse();
    expect('icon' in p).toBeFalse();
    expect(p['sourceUrl']).toBe('https://x');
  });

  it('buildCommitPayload always sends category and section, empty included', () => {
    const p = buildCommitPayload({
      title: 'R', summary: '', icon: '', kind: 'document', lang: 'uk',
      status: 'manual', sourceUrl: '', sections: [], category: 'review', section: '',
      ownerUnitId: '', access: '', readers: [], rubricId: ''
    });
    expect(p['category']).toBe('review');
    expect(p['section']).toBe('');
  });

  it('buildCommitPayload always says who reads the document, company spelled out', () => {
    const base: DocDraft = {
      title: 'R', summary: '', icon: '', kind: 'document', lang: 'uk',
      status: 'manual', sourceUrl: '', sections: [], category: '', section: '',
      ownerUnitId: 'MKT', access: '', readers: [], rubricId: 'WR1', projectCount: 2
    };
    const p = buildCommitPayload(base);
    expect(p['access']).toBe('company');
    expect(p['ownerUnitId']).toBe('MKT');
    expect(p['rubricId']).toBe('WR1');
    expect('projectCount' in p).toBeFalse();
    expect(buildCommitPayload({ ...base, access: 'department' })['access']).toBe('department');
  });

  it('withOwner sends a department document back to the company when its owner is cleared', () => {
    const d: DocDraft = {
      title: 'R', summary: '', icon: '', kind: 'document', lang: 'uk',
      status: 'manual', sourceUrl: '', sections: [], category: '', section: '',
      ownerUnitId: 'MKT', access: 'department', readers: [], rubricId: ''
    };
    expect(withOwner(d, 'SMM')).toEqual({ ...d, ownerUnitId: 'SMM' });
    expect(withOwner(d, '').access).toBe('');
    expect(withOwner({ ...d, access: 'project' }, '').access).toBe('project');
  });

  it('withCategory files a review into the review section only when it is open to the author', () => {
    const d: DocDraft = {
      title: 'R', summary: '', icon: '', kind: 'document', lang: 'uk',
      status: 'manual', sourceUrl: '', sections: [], category: '', section: '',
      ownerUnitId: '', access: '', readers: [], rubricId: ''
    };
    expect(withCategory(d, 'review', ['review']).section).toBe('review');
    expect(withCategory(d, 'review', ['influence']).section).toBe('');
    expect(withCategory({ ...d, section: 'influence' }, 'review', ['review', 'influence']).section).toBe('influence');
    expect(withCategory(d, 'spec', ['review']).section).toBe('');
  });

  it('sectionOptions keeps the current section even when it is not among the caller\'s', () => {
    expect(sectionOptions(['review'], '')).toEqual(['review']);
    expect(sectionOptions(['review'], 'review')).toEqual(['review']);
    expect(sectionOptions([], 'influence')).toEqual(['influence']);
  });

  it('importErrorKey knows the section errors', () => {
    expect(importErrorKey('section_forbidden')).toBe('wiki.import.errors.section_forbidden');
    expect(importErrorKey('invalid_section')).toBe('wiki.import.errors.invalid_section');
  });

  it('linkOnlyPayload marks miro links as diagrams', () => {
    expect(linkOnlyPayload(link())['kind']).toBe('document');
    expect(linkOnlyPayload(link({ provider: 'miro' }))['kind']).toBe('diagram');
  });

  it('section operations are immutable and bounds-safe', () => {
    const sections: DocSection[] = [
      { type: 'h1', text: 'A' }, { type: 'p', text: 'B' }
    ];
    const moved = moveSection(sections, 0, 1);
    expect(moved[0].text).toBe('B');
    expect(sections[0].text).toBe('A');
    expect(moveSection(sections, 1, 1)).toBe(sections);
    expect(removeSection(sections, 0).length).toBe(1);
    expect(removeSection(sections, 9)).toBe(sections);
    expect(updateSection(sections, 1, { text: 'C' })[1].text).toBe('C');
  });

  it('sectionText round-trips list items through newlines', () => {
    const list: DocSection = { type: 'list', items: ['one', 'two'] };
    expect(sectionText(list)).toBe('one\ntwo');
    expect(withSectionText(list, 'a\n\nb ').items).toEqual(['a', 'b']);
    expect(sectionEditable(list)).toBeTrue();
    expect(sectionEditable({ type: 'image', fileId: 'f1' })).toBeFalse();
  });

  it('joinInventory refreshes document joins from the live store list', () => {
    const links = [link(), link({ normKey: 'k2' })];
    const docs: DocumentMeta[] = [{
      id: 'DC9', title: 'New', kind: 'document', lang: 'uk', status: 'imported',
      source: { url: links[0].url, provider: 'notion', normKey: links[0].normKey, fetchedAt: '2026-08-01T10:00:00Z' },
      createdAt: '', updatedAt: ''
    }];
    const joined = joinInventory(links, docs);
    expect(joined[0].document?.id).toBe('DC9');
    expect(joined[0].document?.fetchedAt).toBe('2026-08-01T10:00:00Z');
    expect(joined[1].document).toBeUndefined();
  });

  it('joinInventory recomputes keys so stale stored normKeys still match', () => {
    const links = [link()];
    // Registered before the normalizer knew app.notion.com — stored key is
    // the generic "other:" form, but the URL resolves to the row's key.
    const docs: DocumentMeta[] = [{
      id: 'DC1', title: 'Old', kind: 'document', lang: 'uk', status: 'link_only',
      source: { url: links[0].url, provider: 'other', normKey: 'other:stale' },
      createdAt: '', updatedAt: ''
    }];
    expect(joinInventory(links, docs)[0].document?.id).toBe('DC1');
  });

  it('insertSection places a section anywhere, clamped to the ends', () => {
    const a: DocSection = { type: 'p', text: 'a' };
    const b: DocSection = { type: 'p', text: 'b' };
    const n: DocSection = { type: 'h2', text: 'n' };
    expect(insertSection([a, b], 1, n)).toEqual([a, n, b]);
    expect(insertSection([a, b], 0, n)).toEqual([n, a, b]);
    expect(insertSection([a, b], 2, n)).toEqual([a, b, n]);
    expect(insertSection([a, b], 9, n)).toEqual([a, b, n]);
    expect(insertSection([], -1, n)).toEqual([n]);
  });

  it('newSection gives every added type an editable, server-valid shape', () => {
    expect(newSection('code').lang).toBe('text');
    expect(newSection('list').items).toEqual([]);
    expect(newSection('callout').tone).toBe('info');
    expect(sectionEditable(newSection('h3'))).toBeTrue();
  });

  it('withSectionText keeps a checklist\'s ticks one per item', () => {
    const s: DocSection = { type: 'list', items: ['a', 'b'], checked: [true, false] };
    expect(withSectionText(s, 'b').checked).toEqual([false]);
    expect(withSectionText(s, 'b\na\na').checked).toEqual([false, true, false]);
    expect(withSectionText(s, 'a').checked).toEqual([true]);
    expect(withSectionText(s, 'a\nb\nc').checked).toEqual([true, false, false]);
    expect(withSectionText({ type: 'list', items: ['a'] }, 'a\nb').checked).toBeUndefined();
  });
});
