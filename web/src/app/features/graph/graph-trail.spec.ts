import { TRAIL_CAP, backTarget, rename, visit } from './graph-trail';

const s = (key: string, name = '') => ({ key, name });

describe('graph trail', () => {
  it('appends a new node', () => {
    expect(visit([s('A')], s('B')).map((x) => x.key)).toEqual(['A', 'B']);
  });

  it('keeps the trail when the same node lands again, filling a late name', () => {
    const t = visit([s('A'), s('B')], { key: 'B', name: 'Bee', kind: 'task' });
    expect(t.map((x) => x.key)).toEqual(['A', 'B']);
    expect(t[1].name).toBe('Bee');
    expect(t[1].kind).toBe('task');
  });

  it('cuts back to a node already in the trail instead of looping', () => {
    const t = visit([s('A'), s('B'), s('C')], s('A'));
    expect(t.map((x) => x.key)).toEqual(['A']);
  });

  it('keeps a known name when the revisit carries none', () => {
    const t = visit([s('A', 'Alpha'), s('B')], s('A'));
    expect(t[0].name).toBe('Alpha');
  });

  it('drops the oldest steps past the cap', () => {
    let t = [] as ReturnType<typeof visit>;
    for (let i = 0; i < TRAIL_CAP + 3; i++) t = visit(t, s('N' + i));
    expect(t.length).toBe(TRAIL_CAP);
    expect(t[0].key).toBe('N3');
    expect(t[t.length - 1].key).toBe('N' + (TRAIL_CAP + 2));
  });

  it('renames without touching other steps, and returns the same array when nothing changes', () => {
    const t = [s('A'), s('B')];
    const r = rename(t, 'B', 'Bee', 'document');
    expect(r[1]).toEqual({ key: 'B', name: 'Bee', kind: 'document' });
    expect(r[0]).toBe(t[0]);
    expect(rename(r, 'B', 'Bee', 'document')).toBe(r);
  });

  it('goes back to the previous node, or to the map from the first', () => {
    expect(backTarget([s('A'), s('B')])).toBe('A');
    expect(backTarget([s('A')])).toBe('');
    expect(backTarget([])).toBe('');
  });
});
