import { anchorLabel, docRef, parseDocRef, tasksByAnchor } from './review';
import { Task } from './models';

const task = (id: string, wikiLinks: string[]): Task => ({ id, wikiLinks } as unknown as Task);

describe('review refs', () => {
  it('parses a document ref with and without an anchor', () => {
    expect(parseDocRef('doc:DC1')).toEqual({ id: 'DC1' });
    expect(parseDocRef('doc:DC1#f-2-1')).toEqual({ id: 'DC1', anchor: 'f-2-1' });
    expect(parseDocRef('doc:DC1#')).toEqual({ id: 'DC1' });
  });

  it('refuses what is not a document ref', () => {
    for (const ref of ['article:x', 'doc:', 'doc:#f-1', 'DC1']) {
      expect(parseDocRef(ref)).withContext(ref).toBeNull();
    }
  });

  it('round-trips through docRef', () => {
    expect(parseDocRef(docRef('DC1', 's-баги'))).toEqual({ id: 'DC1', anchor: 's-баги' });
    expect(docRef('DC1')).toBe('doc:DC1');
  });

  it('labels an anchor', () => {
    expect(anchorLabel('f-2-1')).toBe('2.1');
    expect(anchorLabel('s-документы-отгрузки')).toBe('документы отгрузки');
  });
});

describe('tasksByAnchor', () => {
  it('groups by anchor, the whole document under the empty key', () => {
    const tasks = [
      task('T1', ['doc:DC1#f-1', 'doc:DC1#f-1', 'doc:DC2#f-1']),
      task('T2', ['doc:DC1#f-1', 'doc:DC1']),
      task('T3', ['article:x']),
    ];
    const m = tasksByAnchor(tasks, 'DC1');
    expect(m.get('f-1')?.map((t) => t.id)).toEqual(['T1', 'T2']);
    expect(m.get('')?.map((t) => t.id)).toEqual(['T2']);
    expect(m.size).toBe(2);
  });
});
