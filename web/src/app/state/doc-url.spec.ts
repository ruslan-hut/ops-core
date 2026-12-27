import { normalizeDocUrl } from './doc-url';

describe('normalizeDocUrl', () => {
  it('extracts notion page ids from pretty and uuid urls', () => {
    const pretty = normalizeDocUrl('https://www.notion.so/ws/Регламент-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c');
    const uuid = normalizeDocUrl('https://www.notion.so/8a3f0b2c-1d2e-4f5a-8b3c-9d0e1f2a3b4c');
    expect(pretty?.key).toBe('notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c');
    expect(uuid?.key).toBe(pretty?.key);
    expect(pretty?.fetchable).toBeTrue();
  });

  it('handles notion.site domains and query params', () => {
    const r = normalizeDocUrl('https://team.notion.site/Page-8A3F0B2C1D2E4F5A8B3C9D0E1F2A3B4C?pvs=4');
    expect(r?.provider).toBe('notion');
    expect(r?.key).toBe('notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c');
  });

  it('recognises the current app.notion.com share links', () => {
    const r = normalizeDocUrl('https://app.notion.com/p/workspace/Sample-Event-34f00000a0cc80e5bbcbd1f8d00d431c');
    expect(r?.provider).toBe('notion');
    expect(r?.key).toBe('notion:34f00000a0cc80e5bbcbd1f8d00d431c');
    expect(r?.fetchable).toBeTrue();
  });

  it('extracts the page id from notion peek-view ?p= links', () => {
    const r = normalizeDocUrl('https://www.notion.so/workspace?p=8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c');
    expect(r?.key).toBe('notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c');
    expect(r?.fetchable).toBeTrue();
  });

  it('detects google docs, sheets, slides and drive forms', () => {
    expect(normalizeDocUrl('https://docs.google.com/document/d/1AbC_def-123/edit?usp=sharing')?.key).toBe('gdoc:1AbC_def-123');
    expect(normalizeDocUrl('https://docs.google.com/spreadsheets/d/1XyZ/edit#gid=0')).toEqual(
      jasmine.objectContaining({ provider: 'gsheet', key: 'gsheet:1XyZ', fetchable: false }));
    expect(normalizeDocUrl('https://docs.google.com/presentation/d/1P/edit')?.provider).toBe('gslide');
    expect(normalizeDocUrl('https://drive.google.com/file/d/1FileId/view')?.key).toBe('gdrive:1FileId');
    expect(normalizeDocUrl('https://drive.google.com/open?id=1OpenId')?.key).toBe('gdrive:1OpenId');
  });

  it('keeps the trailing = in miro board ids', () => {
    const r = normalizeDocUrl('https://miro.com/app/board/uXjVN0tqEQ0=/?share_link_id=1');
    expect(r?.key).toBe('miro:uXjVN0tqEQ0=');
    expect(r?.fetchable).toBeTrue();
  });

  it('canonicalises unknown urls: strips fragments, utm params, trailing slash', () => {
    const r = normalizeDocUrl('https://example.com/Wiki/Page/?utm_source=x&a=1#frag');
    expect(r?.provider).toBe('other');
    expect(r?.key).toBe('other:https://example.com/Wiki/Page?a=1');
  });

  it('rejects invalid urls', () => {
    expect(normalizeDocUrl('')).toBeNull();
    expect(normalizeDocUrl('not a url')).toBeNull();
    expect(normalizeDocUrl('ftp://x.com/a')).toBeNull();
  });
});
