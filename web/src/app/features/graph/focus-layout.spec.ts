import { GraphNbEdge, GraphNbNode, GraphNeighborhood } from '../../shared/models';
import { fitLabel, focusLayout } from './focus-layout';

/** A document with 40 tasks, 18 concepts, a position and a process. */
function fixture(hop2 = false): GraphNeighborhood {
  const nodes: GraphNbNode[] = [{ key: 'D', kind: 'document', name: 'The document', depth: 0 }];
  const edges: GraphNbEdge[] = [];
  for (let i = 0; i < 40; i++) {
    nodes.push({ key: 'T' + i, kind: 'task', name: 'Task number ' + String(i).padStart(2, '0'), depth: 1 });
    edges.push({ r: 'reg', from: 'D', to: 'T' + i, class: i === 0 ? 'wrong' : 'describes' });
  }
  for (let i = 0; i < 18; i++) {
    nodes.push({ key: 'C' + i, kind: 'concept', name: 'Concept ' + i, depth: 1 });
    edges.push({ r: 'defines', from: 'D', to: 'C' + i });
  }
  nodes.push({ key: 'P', kind: 'position', name: 'Position', depth: 1 });
  edges.push({ r: 'reg', from: 'P', to: 'D' });
  nodes.push({ key: 'PR', kind: 'process', name: 'Process', depth: 1 });
  edges.push({ r: 'reg_proc', from: 'D', to: 'PR' });
  if (hop2) {
    for (let i = 0; i < 9; i++) {
      nodes.push({ key: 'X' + i, kind: 'task', name: 'Far ' + i, depth: 2 });
      edges.push({ r: 'reg', from: 'P', to: 'X' + i });
    }
  }
  return { center: 'D', nodes, edges };
}

const opts = (width = 1200, expanded: string[] = []) => ({ width, height: 600, maxPerGroup: 12, expanded: new Set(expanded) });

/** True when two rows' label boxes would overlap. */
function overlap(a: { labelX: number; y: number; label: string; anchor: string }, b: typeof a): boolean {
  const box = (r: typeof a) => {
    const w = r.label.length * 6.4;
    const x0 = r.anchor === 'end' ? r.labelX - w : r.labelX;
    return [x0, r.y - 7, x0 + w, r.y + 7];
  };
  const [ax0, ay0, ax1, ay1] = box(a);
  const [bx0, by0, bx1, by1] = box(b);
  return ax0 < bx1 && bx0 < ax1 && ay0 < by1 && by0 < ay1;
}

describe('focus layout', () => {
  it('reserves room for the larger central label between the two columns', () => {
    const graph = fixture();
    const name = 'Long task title '.repeat(6).trim();
    graph.nodes[0].name = name;
    const { center, rows } = focusLayout(graph, opts(1526));
    expect(center!.name).toBe(name);
    expect(center!.label.length * 8.5).toBeLessThan(2 * Math.abs(rows[0].x - center!.x));
  });

  it('groups neighbours by kind and collapses a long group into +N', () => {
    const l = focusLayout(fixture(), opts());
    const kinds = l.headers.map((h) => h.kind);
    expect(kinds).toEqual(jasmine.arrayContaining(['process', 'position', 'task', 'concept']));
    expect(l.headers.find((h) => h.kind === 'task')!.count).toBe(40);
    expect(l.rows.filter((r) => r.kind === 'task').length).toBe(12);
    const more = l.mores.find((m) => m.id.endsWith(':task'))!;
    expect(more.n).toBe(28);
  });

  it('shows the whole group once expanded', () => {
    const first = focusLayout(fixture(), opts());
    const id = first.mores.find((m) => m.id.endsWith(':task'))!.id;
    const l = focusLayout(fixture(), opts(1200, [id]));
    expect(l.rows.filter((r) => r.kind === 'task').length).toBe(40);
  });

  it('never overlaps two labels, on either width', () => {
    for (const w of [1200, 360]) {
      const l = focusLayout(fixture(true), opts(w, ['g:l:task', 'g:r:task', 'g:n:task']));
      for (let i = 0; i < l.rows.length; i++) {
        for (let j = i + 1; j < l.rows.length; j++) {
          expect(overlap(l.rows[i], l.rows[j])).withContext(`${w}: ${l.rows[i].key} / ${l.rows[j].key}`).toBeFalse();
        }
      }
    }
  });

  it('splits groups across both sides of the centre, labels pointing outwards', () => {
    const l = focusLayout(fixture(), opts());
    const cx = l.center!.x;
    expect(l.rows.some((r) => r.x < cx)).toBeTrue();
    expect(l.rows.some((r) => r.x > cx)).toBeTrue();
    for (const r of l.rows) expect(r.anchor).toBe(r.x < cx ? 'end' : 'start');
  });

  it('puts a wrong link last in its group and colours it', () => {
    const l = focusLayout(fixture(), opts(1200, ['g:l:task', 'g:r:task']));
    const tasks = l.rows.filter((r) => r.kind === 'task');
    expect(tasks[tasks.length - 1].key).toBe('T0');
    expect(tasks[tasks.length - 1].tone).toBe('wrong');
    expect(tasks[0].tone).toBe('describes');
  });

  it('hangs hop-2 nodes under the neighbour they link to, capped', () => {
    const l = focusLayout(fixture(true), opts());
    const p = l.rows.find((r) => r.key === 'P')!;
    const kids = l.rows.filter((r) => r.depth === 2);
    expect(kids.length).toBe(4);
    for (const k of kids) {
      expect(k.fromX).toBe(p.x);
      expect(k.fromY).toBe(p.y);
    }
    expect(l.mores.find((m) => m.id === 'r:P')!.n).toBe(5);
  });

  it('stacks one column under the node on a phone', () => {
    const l = focusLayout(fixture(), opts(360));
    expect(l.narrow).toBeTrue();
    expect(new Set(l.rows.filter((r) => r.depth === 1).map((r) => r.x)).size).toBe(1);
    expect(l.height).toBeGreaterThan(600);
  });

  it('answers an empty layout for no neighbourhood', () => {
    expect(focusLayout(null, opts()).center).toBeNull();
  });

  it('truncates long names with an ellipsis', () => {
    expect(fitLabel('a'.repeat(100), 64).length).toBe(10);
    expect(fitLabel('short', 640)).toBe('short');
  });
});
