import {
  FILE_ACCEPT, columnLabel, decodeText, externalHref, fileIcon, fileViewKind, isNumericCell, parseDelimited,
  renderMarkdown, viewableSections,
} from './file-view';

describe('fileViewKind', () => {
  const kind = (name: string, mimeType: string) => fileViewKind({ name, mimeType });
  const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';
  const DOCX = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';

  it('tells text formats apart by extension, whatever the case', () => {
    expect(kind('notes.txt', 'text/plain')).toBe('text');
    expect(kind('no-extension', 'text/plain')).toBe('text');
    expect(kind('a.json', 'text/plain')).toBe('text');
    expect(kind('ТЗ (B2B).MD', 'text/plain')).toBe('markdown');
    expect(kind('a.markdown', 'text/plain')).toBe('markdown');
    expect(kind('a.csv', 'text/plain')).toBe('table');
    expect(kind('a.tsv', 'text/plain')).toBe('table');
  });

  it('goes by the stored type for the rest, not the name', () => {
    expect(kind('a.xlsx', XLSX)).toBe('workbook');
    expect(kind('a.xlsm', 'application/vnd.ms-excel.sheet.macroEnabled.12')).toBe('workbook');
    expect(kind('a.pdf', 'application/pdf')).toBe('pdf');
    expect(kind('renamed.csv', 'application/pdf')).toBe('pdf');
    expect(kind('a.md', 'video/mp4')).toBeNull();
    expect(kind('a.png', 'image/png')).toBeNull();
    expect(kind('a.xlsx', 'application/zip')).toBeNull();
    expect(kind('Бриф.docx', DOCX)).toBe('document');
    expect(kind('renamed.xlsx', DOCX)).toBe('document');
    expect(kind('a.docx', 'application/zip')).toBeNull();
  });

  it('gives tables their own icon', () => {
    expect(fileIcon(XLSX, 'a.xlsx')).toBe('table_chart');
    expect(fileIcon('text/plain', 'a.csv')).toBe('table_chart');
    expect(fileIcon('text/plain', 'a.md')).toBe('description');
    expect(fileIcon('application/pdf')).toBe('picture_as_pdf');
    expect(fileIcon(DOCX, 'a.docx')).toBe('article');
  });

  it('lets the pickers choose what can be viewed', () => {
    for (const ext of ['.md', '.csv', '.xlsx', '.xlsm', '.docx', 'application/pdf']) {
      expect(FILE_ACCEPT).toContain(ext);
    }
  });
});

describe('decodeText', () => {
  const uk = 'Привіт, їжак';

  it('reads UTF-8, dropping a byte-order mark', () => {
    const utf8 = new TextEncoder().encode(uk);
    expect(decodeText(utf8)).toBe(uk);
    expect(decodeText(new Uint8Array([0xef, 0xbb, 0xbf, ...utf8]))).toBe(uk);
  });

  it('falls back to Windows-1251 on bytes that are not UTF-8', () => {
    // "Привіт" in Windows-1251.
    expect(decodeText(new Uint8Array([0xcf, 0xf0, 0xe8, 0xe2, 0xb3, 0xf2]))).toBe('Привіт');
  });

  it('follows a UTF-16 byte-order mark', () => {
    expect(decodeText(new Uint8Array([0xff, 0xfe, 0x1f, 0x04, 0x40, 0x04]))).toBe('Пр');
    expect(decodeText(new Uint8Array([0xfe, 0xff, 0x04, 0x1f, 0x04, 0x40]))).toBe('Пр');
  });

  it('copes with an empty file', () => {
    expect(decodeText(new Uint8Array())).toBe('');
  });
});

describe('parseDelimited', () => {
  it('finds the delimiter from the first line', () => {
    expect(parseDelimited('a,b\n1,2\n').rows).toEqual([['a', 'b'], ['1', '2']]);
    expect(parseDelimited('a;b\n1,5;2\n').rows).toEqual([['a', 'b'], ['1,5', '2']]);
    expect(parseDelimited('a\tb\n').rows).toEqual([['a', 'b']]);
    expect(parseDelimited('one column\nsecond\n').rows).toEqual([['one column'], ['second']]);
  });

  it('ignores delimiters inside quotes when looking for it', () => {
    expect(parseDelimited('"a,b,c";d\n').rows).toEqual([['a,b,c', 'd']]);
  });

  it('honours the extension of a .tsv and Excel\'s sep= line', () => {
    expect(parseDelimited('a,b\tc\n', 'x.tsv').rows).toEqual([['a,b', 'c']]);
    expect(parseDelimited('sep=;\r\na,b;c\r\n').rows).toEqual([['a,b', 'c']]);
  });

  it('reads quoted fields with delimiters, line breaks and doubled quotes', () => {
    expect(parseDelimited('"a,1","line\nbreak","say ""hi"""\n').rows)
      .toEqual([['a,1', 'line\nbreak', 'say "hi"']]);
  });

  it('handles CRLF, CR, a missing last newline and blank cells', () => {
    expect(parseDelimited('a,b\r\n1,\r\n,2').rows).toEqual([['a', 'b'], ['1', ''], ['', '2']]);
    expect(parseDelimited('a,b\r1,2\r').rows).toEqual([['a', 'b'], ['1', '2']]);
    expect(parseDelimited('').rows).toEqual([]);
  });

  it('stops at the row cap and says so', () => {
    expect(parseDelimited('1\n2\n3\n', '', 2)).toEqual({ rows: [['1'], ['2']], truncated: true });
    expect(parseDelimited('1\n2\n3', '', 2)).toEqual({ rows: [['1'], ['2']], truncated: true });
    expect(parseDelimited('1\n2\n', '', 2)).toEqual({ rows: [['1'], ['2']], truncated: false });
  });
});

describe('table helpers', () => {
  it('names columns like Excel', () => {
    expect([0, 25, 26, 27, 701, 702].map(columnLabel)).toEqual(['A', 'Z', 'AA', 'AB', 'ZZ', 'AAA']);
  });

  it('tells numbers from text', () => {
    for (const n of ['1', '-12.5', '1 200,50', '15%']) expect(isNumericCell(n)).toBe(true);
    for (const t of ['', 'a1', '2026-11-05', 'SKU 12']) expect(isNumericCell(t)).toBe(false);
  });
});

describe('renderMarkdown', () => {
  it('renders GFM: formatting, links, tables, code', async () => {
    const html = await renderMarkdown('# T\n\n**b** [l](https://x.dev)\n\n| a |\n|---|\n| 1 |\n\n```\n<b>\n```\n');
    expect(html).toContain('<h1>T</h1>');
    expect(html).toContain('<strong>b</strong>');
    expect(html).toContain('<a href="https://x.dev">l</a>');
    expect(html).toContain('<table>');
    expect(html).toContain('&lt;b&gt;');
  });

  it('shows raw HTML as text, block and inline', async () => {
    const block = await renderMarkdown('<script>alert(1)</script>\n');
    expect(block).not.toContain('<script');
    expect(block).toContain('&lt;script&gt;');
    const inline = await renderMarkdown('hi <img src=x onerror=alert(1)> there\n');
    expect(inline).not.toContain('<img');
    expect(inline).toContain('&lt;img');
  });

  it('turns pictures into links, so a file cannot fetch anything by being read', async () => {
    const html = await renderMarkdown('![pixel "x"](https://evil.test/p.png)\n');
    expect(html).not.toContain('<img');
    expect(html).toContain('<a href="https://evil.test/p.png">pixel &quot;x&quot;</a>');
  });

  it('draws task-list boxes without inputs', async () => {
    const html = await renderMarkdown('- [x] done\n- [ ] open\n');
    expect(html).not.toContain('<input');
    expect(html).toContain('ds-md__check--on');
    expect(html).toContain('done');
  });
});

describe('externalHref', () => {
  it('lets only web and mail links out', () => {
    expect(externalHref('https://x.dev/a')).toBe('https://x.dev/a');
    expect(externalHref('mailto:a@b.c')).toBe('mailto:a@b.c');
    for (const bad of ['javascript:alert(1)', 'unsafe:javascript:alert(1)', '/tasks/1', '#a', '', null]) {
      expect(externalHref(bad)).toBeNull();
    }
  });
});

describe('viewableSections', () => {
  it('keeps what the viewer draws and drops the rest', () => {
    const png = 'data:image/png;base64,iVBORw0KGgo=';
    const got = viewableSections([
      { type: 'h1', text: 'Назва' },
      { type: 'p', text: '' },
      { type: 'list', items: ['a'] },
      { type: 'list', items: [] },
      { type: 'table', rows: [['a', 'b']], header: true },
      { type: 'image', src: png },
      { type: 'image', src: 'https://tracker.example/pixel.png' },
      { type: 'image', src: 'data:image/svg+xml;base64,PHN2Zz4=' },
      { type: 'video', src: png },
    ]);
    expect(got.map((s) => s.type)).toEqual(['h1', 'list', 'table', 'image']);
    expect(got[3].src).toBe(png);
  });

  it('reads a missing answer as nothing', () => {
    expect(viewableSections(null)).toEqual([]);
    expect(viewableSections(undefined)).toEqual([]);
  });
});
