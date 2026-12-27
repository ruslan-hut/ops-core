import { GraphMap } from '../../shared/models';
import { aggregateEdges, ancestorsOf, hitTest, packLayout, visibleCut, visibleNodes } from './graph-map.layout';

/** Two top clusters: A (with sub-cluster A1) and an unassigned bucket. */
function fixture(): GraphMap {
  return {
    by: 'process',
    version: 'v1',
    clusters: [
      { id: 'p:A', parent: -1, level: 0, kind: 'process', key: 'A', name: 'A', size: 5, byKind: {} },
      { id: 's:A1', parent: 0, level: 1, kind: 'subprocess', key: 'A1', name: 'A1', size: 3, byKind: {} },
      { id: 'unassigned', parent: -1, level: 0, kind: 'unassigned', name: '', size: 2, byKind: {} },
    ],
    nodes: [
      { key: 'A', kind: 'process', name: 'A', c: 0 },
      { key: 'D', kind: 'document', name: 'D', c: 0 },
      { key: 'A1', kind: 'subprocess', name: 'A1', c: 1 },
      { key: 'T1', kind: 'task', name: 'T1', c: 1 },
      { key: 'T2', kind: 'task', name: 'T2', c: 1 },
      { key: 'X', kind: 'concept', name: 'X', c: 2 },
      { key: 'Y', kind: 'task', name: 'Y', c: 2 },
    ],
    edges: [
      [3, 2, 0, -1], // T1 in_sub A1
      [4, 2, 0, -1], // T2 in_sub A1
      [1, 3, 1, 0],  // D reg T1 describes
      [1, 4, 1, 1],  // D reg T2 wrong
      [5, 1, 2, -1], // X — D
      [6, 3, 2, -1], // Y — T1
    ],
    rels: ['in_sub', 'reg', 'defines'],
    classes: ['describes', 'wrong'],
  };
}

const ALL = { hiddenKinds: new Set<string>(), hideUnassigned: false };
const NO_CLASSES = { hiddenClasses: new Set<string>() };

describe('graph map layout', () => {
  it('packs every child inside its parent', () => {
    const m = fixture();
    const l = packLayout(m, visibleNodes(m, ALL));
    expect(l.circles.filter((c) => c.kind === 'node').length).toBe(7);
    for (const c of l.circles) {
      if (c.parent < 0) continue;
      const p = l.circles[c.parent];
      expect(Math.hypot(c.x - p.x, c.y - p.y) + c.r).toBeLessThanOrEqual(p.r + 1e-6);
    }
    // A1's leaves are a contiguous range holding exactly its three nodes.
    const a1 = l.circles.find((c) => c.kind === 'cluster' && m.clusters[c.ref].id === 's:A1')!;
    const keys = Array.from(l.leaves.slice(a1.leafStart, a1.leafEnd)).map((i) => m.nodes[i].key).sort();
    expect(keys).toEqual(['A1', 'T1', 'T2']);
  });

  it('is deterministic', () => {
    const m = fixture();
    const a = packLayout(m, visibleNodes(m, ALL));
    const b = packLayout(fixture(), visibleNodes(m, ALL));
    expect(a.circles.map((c) => [c.x, c.y, c.r])).toEqual(b.circles.map((c) => [c.x, c.y, c.r]));
  });

  it('collapses small clusters and opens them as the zoom grows', () => {
    const m = fixture();
    const l = packLayout(m, visibleNodes(m, ALL));
    const far = visibleCut(m, l, 0.0001, 48);
    expect(far.bubbles.length).toBe(2);
    expect(far.dots.length).toBe(0);
    // Every node stands behind one of the two top bubbles.
    expect(new Set(Array.from(far.rep)).size).toBe(2);

    const near = visibleCut(m, l, 1000, 48);
    expect(near.bubbles.length).toBe(0);
    expect(near.dots.length).toBe(7);
    expect(far.signature).not.toBe(near.signature);

    const all = visibleCut(m, l, 0.0001, 0);
    expect(all.dots.length).toBe(7);
  });

  it('merges edges onto visible circles and drops the internal ones', () => {
    const m = fixture();
    const l = packLayout(m, visibleNodes(m, ALL));
    const far = visibleCut(m, l, 0.0001, 48);
    const e = aggregateEdges(m, far, NO_CLASSES);
    // Inside A: everything internal; between A and unassigned: X—D and Y—T1.
    expect(e.length).toBe(1);
    expect(e[0].count).toBe(2);
    expect(e[0].rel).toBeUndefined();

    // Open: T1/T2 in_sub A1 are drawn by the nesting, not by a line.
    const near = visibleCut(m, l, 1000, 48);
    const ne = aggregateEdges(m, near, NO_CLASSES);
    expect(ne.length).toBe(4);
    expect(ne.some((x) => x.rel === 'in_sub')).toBeFalse();
    expect(ne.find((x) => x.cls === 'describes')?.rel).toBe('reg');
    expect(aggregateEdges(m, near, { hiddenClasses: new Set(['wrong']) }).length).toBe(3);
  });

  it('keeps a crowded cluster collapsed until its children have room', () => {
    const m = fixture();
    const l = packLayout(m, visibleNodes(m, ALL));
    const a1 = l.circles.find((c) => c.kind === 'cluster' && m.clusters[c.ref].id === 's:A1')!;
    // Big enough on screen by radius alone, too crowded by area.
    const k = 60 / a1.r;
    const crowded = visibleCut(m, l, k, 48, (60 * 60) / 3 + 1);
    expect(crowded.bubbles).toContain(a1.id);
    const roomy = visibleCut(m, l, k, 48, (60 * 60) / 3 - 1);
    expect(roomy.bubbles).not.toContain(a1.id);
  });

  it('keeps containment lines in the flat layout', () => {
    const base = fixture();
    const m: GraphMap = {
      ...base,
      clusters: [{ id: 'all', parent: -1, level: 0, kind: 'all', name: '', size: 7, byKind: {} }],
      nodes: base.nodes.map((n) => ({ ...n, c: 0 })),
    };
    const l = packLayout(m, visibleNodes(m, ALL));
    const e = aggregateEdges(m, visibleCut(m, l, 1, 48), NO_CLASSES);
    expect(e.filter((x) => x.rel === 'in_sub').length).toBe(2);
  });

  it('filters kinds and the unassigned bucket out of the pack', () => {
    const m = fixture();
    const show = visibleNodes(m, { hiddenKinds: new Set(['task']), hideUnassigned: true });
    expect(show).toEqual([true, true, true, false, false, false, false]);
    const l = packLayout(m, show);
    expect(l.circles.some((c) => c.kind === 'cluster' && m.clusters[c.ref].kind === 'unassigned')).toBeFalse();
    expect(l.nodeCircle[3]).toBe(-1);
  });

  it('never collapses the flat "all" cluster', () => {
    const m: GraphMap = {
      ...fixture(),
      clusters: [{ id: 'all', parent: -1, level: 0, kind: 'all', name: '', size: 7, byKind: {} }],
      nodes: fixture().nodes.map((n) => ({ ...n, c: 0 })),
    };
    const l = packLayout(m, visibleNodes(m, ALL));
    expect(visibleCut(m, l, 0.0001, 48).dots.length).toBe(7);
  });

  it('hit-tests dots before clusters and lists ancestors', () => {
    const m = fixture();
    const l = packLayout(m, visibleNodes(m, ALL));
    const near = visibleCut(m, l, 1000, 48);
    const t1 = l.circles[l.nodeCircle[3]];
    expect(hitTest(l, near, t1.x, t1.y)).toBe(t1.id);
    const anc = ancestorsOf(l, t1.id).map((id) => m.clusters[l.circles[id].ref].id);
    expect(anc).toEqual(['p:A', 's:A1']);
    expect(hitTest(l, near, -50, -50)).toBe(-1);
  });
});
