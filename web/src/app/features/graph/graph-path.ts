import { GraphMap } from '../../shared/models';

/** A shortest path between two map nodes: node indices from start to end,
 *  and for each hop the relation of the edge taken (rels[i] joins
 *  nodes[i] and nodes[i + 1]). */
export interface MapPath {
  nodes: number[];
  rels: string[];
  classes: string[];
}

/**
 * Shortest path between two nodes of the map, by breadth-first search over
 * every edge the map carries, both ways (a link means "these two are
 * related", whichever end the importer wrote first). Edges of a hidden
 * link class are skipped, so the path agrees with what the map shows.
 * Null when the two are not connected; a one-node path when from === to.
 * Ties go to the edge listed first, so the answer is stable.
 */
export function shortestPath(map: GraphMap, from: number, to: number, hiddenClasses: ReadonlySet<string> = new Set()): MapPath | null {
  const n = map.nodes.length;
  if (from < 0 || to < 0 || from >= n || to >= n) return null;
  if (from === to) return { nodes: [from], rels: [], classes: [] };

  // Adjacency as CSR: offsets per node, then (neighbour, edge index) pairs.
  const deg = new Int32Array(n + 1);
  const usable = (i: number): boolean => {
    const c = map.edges[i][3];
    return !(c >= 0 && hiddenClasses.has(map.classes[c]));
  };
  for (let i = 0; i < map.edges.length; i++) {
    if (!usable(i)) continue;
    const [a, b] = map.edges[i];
    deg[a + 1]++;
    deg[b + 1]++;
  }
  for (let i = 0; i < n; i++) deg[i + 1] += deg[i];
  const fill = deg.slice(0, n);
  const nbr = new Int32Array(deg[n]);
  const via = new Int32Array(deg[n]);
  for (let i = 0; i < map.edges.length; i++) {
    if (!usable(i)) continue;
    const [a, b] = map.edges[i];
    nbr[fill[a]] = b; via[fill[a]++] = i;
    nbr[fill[b]] = a; via[fill[b]++] = i;
  }

  const prev = new Int32Array(n).fill(-1);
  const prevEdge = new Int32Array(n).fill(-1);
  prev[from] = from;
  const queue = new Int32Array(n);
  let head = 0;
  let tail = 0;
  queue[tail++] = from;
  while (head < tail) {
    const u = queue[head++];
    if (u === to) break;
    for (let j = deg[u]; j < deg[u + 1]; j++) {
      const v = nbr[j];
      if (prev[v] >= 0) continue;
      prev[v] = u;
      prevEdge[v] = via[j];
      queue[tail++] = v;
    }
  }
  if (prev[to] < 0) return null;

  const nodes: number[] = [];
  const edges: number[] = [];
  for (let v = to; v !== from; v = prev[v]) {
    nodes.push(v);
    edges.push(prevEdge[v]);
  }
  nodes.push(from);
  nodes.reverse();
  edges.reverse();
  return {
    nodes,
    rels: edges.map((e) => map.rels[map.edges[e][2]] ?? ''),
    classes: edges.map((e) => (map.edges[e][3] >= 0 ? map.classes[map.edges[e][3]] : '')),
  };
}
