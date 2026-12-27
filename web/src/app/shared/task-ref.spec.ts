import { linkRefsHtml, shortTaskRef, splitLinks, splitTaskRefs, taskRefFromQuery, taskRefPath } from './task-ref';

describe('task-ref', () => {
  describe('taskRefFromQuery', () => {
    const full = 'Tc32d41b2-f27b-456c-ab5a-35e066b66012';
    const cases: [query: string, want: string][] = [
      // The cases of TestTaskRefPrefix (api/internal/tasks/ref_test.go).
      ['Tc32d41b2', 'Tc32d41b2'],
      ['tC32D41B2', 'Tc32d41b2'],
      ['c32d41b2', 'Tc32d41b2'],
      [' Tc32d41b2-f27b ', 'Tc32d41b2-f27b'],
      [full, full],
      ['T0034ff..', 'T0034ff'],
      ['T0034ff…', 'T0034ff'],
      ['Tc32d41', 'Tc32d41'],
      ['Tc32d4', ''],
      ['beef', ''],
      ['PL-670', ''],
      ['T-c32d41b2', ''],
      ['', ''],
      [full + '-00', ''],
      // Words and phrases.
      ['facade', 'Tfacade'],
      ['report', ''],
      ['fix c32d41b2', ''],
      // Pasted links.
      ['https://ops.example.com/task/Tc32d41b2', 'Tc32d41b2'],
      ['https://ops.example.com/task/Tc32d41b2/?x=1#c', 'Tc32d41b2'],
      ['/task/' + full, full],
      ['/task/Tc32d41b2%E2%80%A6', 'Tc32d41b2'],
      ['https://ops.example.com/t/c32d41b2', 'Tc32d41b2'],
      [`https://ops.example.com/work/board?open=${full}`, full],
      [`https://ops.example.com/work/list?scope=team&open=${full}&q=x`, full],
      ['https://ops.example.com/work/board?open=1', ''],
      ['https://ops.example.com/projects/c32d41b2', ''],
      ['/task/%E0%A4%A', ''],
    ];
    for (const [query, want] of cases) {
      it(`${JSON.stringify(query)} → ${JSON.stringify(want)}`, () => {
        expect(taskRefFromQuery(query)).toBe(want);
      });
    }
  });

  it('shortens an id to T + 8 hex', () => {
    expect(shortTaskRef('Tc32d41b2-f27b-456c-ab5a-35e066b66012')).toBe('Tc32d41b2');
  });

  it('builds the /task path', () => {
    expect(taskRefPath('Tc32d41b2')).toBe('/task/Tc32d41b2');
  });

  it('finds short and full ids in text', () => {
    const parts = splitTaskRefs('see Tc32d41b2 and (T0bd5ac3a-0a59-4456-ae40-8503ce4af285).');
    expect(parts.filter((p) => p.kind === 'task').map((p) => p.value)).toEqual([
      'Tc32d41b2',
      'T0bd5ac3a-0a59-4456-ae40-8503ce4af285',
    ]);
    expect(parts.map((p) => p.value).join('')).toBe(
      'see Tc32d41b2 and (T0bd5ac3a-0a59-4456-ae40-8503ce4af285).');
  });

  it('leaves words and uppercase hex alone', () => {
    expect(splitTaskRefs('Tdeadbee Tabcdefgh TC32D41B2 xTc32d41b2')
      .some((p) => p.kind === 'task')).toBeFalse();
  });

  it('links refs in html text but not inside links', () => {
    const html = '<p>blocked by Tc32d41b2</p><a href="https://x">Tc32d41b2</a>';
    const out = linkRefsHtml(html);
    expect(out).toContain('<p>blocked by <a href="/task/Tc32d41b2">Tc32d41b2</a></p>');
    expect(out).toContain('<a href="https://x">Tc32d41b2</a>');
  });

  it('returns html without refs untouched', () => {
    const html = '<p>no refs <b>here</b></p>';
    expect(linkRefsHtml(html)).toBe(html);
  });

  it('finds web addresses and drops trailing punctuation', () => {
    const parts = splitLinks('Figma: https://www.figma.com/design/abc?node-id=0-1&t=X, then Tc32d41b2.');
    expect(parts).toEqual([
      { kind: 'text', value: 'Figma: ' },
      { kind: 'url', value: 'https://www.figma.com/design/abc?node-id=0-1&t=X' },
      { kind: 'text', value: ', then ' },
      { kind: 'task', value: 'Tc32d41b2' },
      { kind: 'text', value: '.' },
    ]);
  });

  it('keeps a bracket the address opened, drops one it did not', () => {
    expect(splitLinks('(see https://en.wikipedia.org/wiki/A_(b))').filter((p) => p.kind === 'url'))
      .toEqual([{ kind: 'url', value: 'https://en.wikipedia.org/wiki/A_(b)' }]);
    expect(splitLinks('(https://x.com/a)').filter((p) => p.kind === 'url'))
      .toEqual([{ kind: 'url', value: 'https://x.com/a' }]);
  });

  it('does not take a task id inside an address', () => {
    expect(splitLinks('https://ops.example.com/task/Tc32d41b2').map((p) => p.kind)).toEqual(['url']);
  });

  it('links bare addresses in html into new tabs, not inside links', () => {
    const out = linkRefsHtml('<p>doc https://docs.google.com/d/1 ok</p><a href="https://y">https://y</a>');
    expect(out).toContain(
      '<p>doc <a href="https://docs.google.com/d/1" target="_blank" rel="noopener noreferrer">https://docs.google.com/d/1</a> ok</p>');
    expect(out).toContain('<a href="https://y">https://y</a>');
  });
});
