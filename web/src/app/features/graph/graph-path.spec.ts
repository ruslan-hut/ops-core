import { GraphMap } from '../../shared/models';
import { shortestPath } from './graph-path';

/** A — B — C — D, plus a shortcut A — D through a `wrong` link, and E alone. */
function fixture(): GraphMap {
  const node = (key: string) => ({ key, kind: 'task' as const, name: key, c: 0 });
  return {
    by: 'none',
    version: 'v1',
    clusters: [{ id: 'all', parent: -1, level: 0, kind: 'all', name: '', size: 5, byKind: {} }],
    nodes: [node('A'), node('B'), node('C'), node('D'), node('E')],
    edges: [
      [0, 1, 0, -1],
      [2, 1, 0, -1], // written the other way round: still walkable
      [2, 3, 1, 0],
      [3, 0, 1, 1],
    ],
    rels: ['req', 'reg'],
    classes: ['describes', 'wrong'],
  };
}

describe('graph path', () => {
  it('takes the shortest route, in either edge direction', () => {
    const p = shortestPath(fixture(), 0, 3)!;
    expect(p.nodes).toEqual([0, 3]);
    expect(p.classes).toEqual(['wrong']);
  });

  it('skips edges of a hidden class', () => {
    const p = shortestPath(fixture(), 0, 3, new Set(['wrong']))!;
    expect(p.nodes).toEqual([0, 1, 2, 3]);
    expect(p.rels).toEqual(['req', 'req', 'reg']);
    expect(p.classes).toEqual(['', '', 'describes']);
  });

  it('answers null for nodes that are not connected', () => {
    expect(shortestPath(fixture(), 0, 4)).toBeNull();
  });

  it('answers a one-node path from a node to itself, and null for bad indices', () => {
    expect(shortestPath(fixture(), 2, 2)!.nodes).toEqual([2]);
    expect(shortestPath(fixture(), -1, 2)).toBeNull();
    expect(shortestPath(fixture(), 0, 9)).toBeNull();
  });
});
