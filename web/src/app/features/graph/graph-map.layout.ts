import { hierarchy, pack, type HierarchyCircularNode } from 'd3-hierarchy';

import { GraphKind, GraphMap } from '../../shared/models';

/**
 * The whole-graph map's geometry, pure: the cluster tree packed into nested
 * circles, the cut that decides which circles are drawn collapsed at a
 * given zoom, and the edges merged onto what the cut leaves visible. The
 * canvas component only draws what these return.
 */

/** One circle of the layout: a cluster, or a node (always a leaf). */
export interface MapCircle {
  id: number;
  kind: 'cluster' | 'node';
  /** Index into map.clusters or map.nodes. */
  ref: number;
  x: number;
  y: number;
  r: number;
  depth: number;
  parent: number;
  children: number[];
  /** Range of this circle's leaves in Layout.leaves: [leafStart, leafEnd). */
  leafStart: number;
  leafEnd: number;
}

export interface MapLayout {
  circles: MapCircle[];
  /** Node index → its circle id (-1 when filtered out). */
  nodeCircle: Int32Array;
  /** Node indices in depth-first order; a circle's leaves are a range. */
  leaves: Int32Array;
  /** Top-level circle ids. */
  roots: number[];
  width: number;
  height: number;
}

export interface MapFilter {
  hiddenKinds: ReadonlySet<string>;
  hideUnassigned: boolean;
}

type Datum =
  | { t: 'root'; children: Datum[] }
  | { t: 'cluster'; i: number; children: Datum[] }
  | { t: 'node'; i: number };

/** Which nodes survive the filter. */
export function visibleNodes(map: GraphMap, f: MapFilter): boolean[] {
  const unassigned = new Set<number>();
  if (f.hideUnassigned) {
    map.clusters.forEach((c, i) => {
      if (c.kind === 'unassigned') unassigned.add(i);
    });
  }
  const inUnassigned = (c: number): boolean => {
    for (let x = c; x >= 0; x = map.clusters[x].parent) {
      if (unassigned.has(x)) return true;
    }
    return false;
  };
  return map.nodes.map((n) => !f.hiddenKinds.has(n.kind) && !(unassigned.size > 0 && inUnassigned(n.c)));
}

/**
 * Packs the cluster tree into a size × size square. Deterministic: siblings
 * are ordered by size (desc) then id, so the same map always lands the same
 * way and a regrouping doesn't shuffle what stays put.
 */
export function packLayout(map: GraphMap, show: boolean[], size = 1000): MapLayout {
  const kids: Datum[][] = map.clusters.map(() => []);
  const top: Datum[] = [];
  const clusterD: Datum[] = map.clusters.map((_, i) => ({ t: 'cluster', i, children: kids[i] }));
  map.clusters.forEach((c, i) => (c.parent >= 0 ? kids[c.parent] : top).push(clusterD[i]));
  map.nodes.forEach((n, i) => {
    if (show[i]) kids[n.c].push({ t: 'node', i });
  });
  const root: Datum = { t: 'root', children: top };

  const h = hierarchy<Datum>(root, (d) => (d.t === 'node' ? null : d.children))
    .sum((d) => (d.t === 'node' ? 1 : 0));
  // Drop clusters left empty by the filter: pack would give them radius 0
  // and the cut would still draw their ring.
  h.each((n) => {
    if (n.children) n.children = n.children.filter((c) => (c.value ?? 0) > 0);
    if (n.children && n.children.length === 0) delete n.children;
  });
  const sortKey = (d: Datum): string =>
    d.t === 'cluster' ? 'c' + map.clusters[d.i].id : d.t === 'node' ? 'n' + map.nodes[d.i].key : '';
  h.sort((a, b) => (b.value ?? 0) - (a.value ?? 0) || (sortKey(a.data) < sortKey(b.data) ? -1 : 1));

  const packed = pack<Datum>()
    .size([size, size])
    // Padding is in output units and is asked before a node's radius is
    // known, so it scales with the member count: a big cluster leaves a
    // wider rim for its label than a subprocess of three.
    .padding((n) => (n.depth === 0 ? 6 : Math.min(12, 1.5 + Math.sqrt(n.value ?? 1) * 0.35)))(h);

  const circles: MapCircle[] = [];
  const nodeCircle = new Int32Array(map.nodes.length).fill(-1);
  const leaves: number[] = [];
  const roots: number[] = [];

  const visit = (n: HierarchyCircularNode<Datum>, parent: number, depth: number): number => {
    const d = n.data;
    if (d.t === 'root') {
      for (const c of n.children ?? []) roots.push(visit(c, -1, 0));
      return -1;
    }
    const id = circles.length;
    const circle: MapCircle = {
      id, kind: d.t, ref: d.i, x: n.x, y: n.y, r: n.r, depth, parent,
      children: [], leafStart: leaves.length, leafEnd: leaves.length,
    };
    circles.push(circle);
    if (d.t === 'node') {
      nodeCircle[d.i] = id;
      leaves.push(d.i);
    } else {
      for (const c of n.children ?? []) circle.children.push(visit(c, id, depth + 1));
    }
    circle.leafEnd = leaves.length;
    return id;
  };
  visit(packed, -1, 0);
  return { circles, nodeCircle, leaves: Int32Array.from(leaves), roots, width: size, height: size };
}

/** What the canvas draws at one zoom level. */
export interface MapCut {
  /** Clusters drawn open (outline + label on the rim), outermost first. */
  open: number[];
  /** Clusters drawn collapsed (filled bubble with a count). */
  bubbles: number[];
  /** Node circles drawn as dots. */
  dots: number[];
  /** Node index → the circle that stands for it now (-1 = filtered out). */
  rep: Int32Array;
  /** Changes whenever the set of collapsed clusters does. */
  signature: string;
}

/**
 * The cut at zoom scale k. A cluster is collapsed — nothing inside it is
 * drawn — while its on-screen radius is below `threshold` px, or while
 * opening it would crowd its direct children into less than
 * `areaPerChild` px² each (a subprocess of 600 tasks stays a bubble until
 * the dots would be big enough to tell apart). 0 / 0 opens everything. A
 * cluster of kind `all` never collapses.
 */
export function visibleCut(map: GraphMap, layout: MapLayout, k: number, threshold: number, areaPerChild = 0): MapCut {
  const open: number[] = [];
  const bubbles: number[] = [];
  const dots: number[] = [];
  const rep = new Int32Array(map.nodes.length).fill(-1);
  const walk = (id: number): void => {
    const c = layout.circles[id];
    if (c.kind === 'node') {
      dots.push(id);
      rep[c.ref] = id;
      return;
    }
    const sr = c.r * k;
    const collapse = map.clusters[c.ref].kind !== 'all' && (sr < threshold || sr * sr < areaPerChild * c.children.length);
    if (collapse) {
      bubbles.push(id);
      for (let i = c.leafStart; i < c.leafEnd; i++) rep[layout.leaves[i]] = id;
      return;
    }
    open.push(id);
    for (const ch of c.children) walk(ch);
  };
  for (const r of layout.roots) walk(r);
  return { open, bubbles, dots, rep, signature: bubbles.join(',') };
}

/** One drawn edge: between two visible circles, standing for count edges. */
export interface MapEdge {
  a: number;
  b: number;
  count: number;
  /** Set when the line stands for exactly one edge. */
  rel?: string;
  cls?: string;
}

export interface EdgeFilter {
  /** Link classes to hide (reg / reg_proc edges only). */
  hiddenClasses: ReadonlySet<string>;
}

/** Relations the nesting already shows: a task inside its subprocess's
 *  circle needs no line to it. */
const CONTAINMENT = new Set(['sub_of', 'in_sub', 'in_proc']);

const redundantCache = new WeakMap<GraphMap, Uint8Array>();

/** Marks the containment edges whose ends sit in one cluster chain (same
 *  cluster, or one inside the other). The flat `all` cluster contains
 *  nothing in that sense — there the line is the only structure shown. */
export function redundantEdges(map: GraphMap): Uint8Array {
  const hit = redundantCache.get(map);
  if (hit) return hit;
  const out = new Uint8Array(map.edges.length);
  const within = (inner: number, outer: number): boolean => {
    for (let c = inner; c >= 0; c = map.clusters[c].parent) if (c === outer) return true;
    return false;
  };
  map.edges.forEach(([from, to, rel], i) => {
    if (!CONTAINMENT.has(map.rels[rel])) return;
    const a = map.nodes[from].c;
    const b = map.nodes[to].c;
    if (map.clusters[a]?.kind === 'all' || map.clusters[b]?.kind === 'all') return;
    if (within(a, b) || within(b, a)) out[i] = 1;
  });
  redundantCache.set(map, out);
  return out;
}

/**
 * Merges every edge onto the circles that stand for its ends. Edges inside
 * one collapsed bubble disappear, and so do containment edges the nesting
 * already draws; edges between the same two visible circles become one
 * line counting them.
 */
export function aggregateEdges(map: GraphMap, cut: MapCut, f: EdgeFilter): MapEdge[] {
  const byPair = new Map<number, MapEdge>();
  const n = Math.max(1, cut.rep.length * 4 + 1);
  const redundant = redundantEdges(map);
  for (let i = 0; i < map.edges.length; i++) {
    if (redundant[i]) continue;
    const [from, to, rel, cls] = map.edges[i];
    const className = cls >= 0 ? map.classes[cls] : '';
    if (className && f.hiddenClasses.has(className)) continue;
    let a = cut.rep[from];
    let b = cut.rep[to];
    if (a < 0 || b < 0 || a === b) continue;
    if (a > b) [a, b] = [b, a];
    const key = a * n + b;
    const e = byPair.get(key);
    if (e) {
      e.count++;
      e.rel = undefined;
      e.cls = undefined;
    } else {
      byPair.set(key, { a, b, count: 1, rel: map.rels[rel], cls: className || undefined });
    }
  }
  return Array.from(byPair.values());
}

/** Clusters containing a node, outermost first (for breadcrumbs, search). */
export function ancestorsOf(layout: MapLayout, circle: number): number[] {
  const out: number[] = [];
  for (let c = layout.circles[circle]?.parent ?? -1; c >= 0; c = layout.circles[c].parent) out.unshift(c);
  return out;
}

/** Display bucket a cluster colours itself with (a --graph-node-* token). */
export function clusterTone(kind: string): GraphKind {
  switch (kind) {
    case 'macro':
    case 'process': return 'process';
    case 'subprocess': return 'subprocess';
    case 'unit': return 'position';
    case 'direction':
    case 'section': return 'direction';
    default: return 'task';
  }
}

/** The circle under a point in layout coordinates: a dot or a bubble first,
 *  else the innermost open cluster containing it; -1 for empty space. */
export function hitTest(layout: MapLayout, cut: MapCut, x: number, y: number, slack = 0): number {
  const inside = (id: number, extra: number): boolean => {
    const c = layout.circles[id];
    const dx = x - c.x;
    const dy = y - c.y;
    return dx * dx + dy * dy <= (c.r + extra) * (c.r + extra);
  };
  let best = -1;
  let bestD = Infinity;
  for (const list of [cut.dots, cut.bubbles]) {
    for (const id of list) {
      if (!inside(id, slack)) continue;
      const c = layout.circles[id];
      const d = Math.hypot(x - c.x, y - c.y) - c.r;
      if (d < bestD) { best = id; bestD = d; }
    }
  }
  if (best >= 0) return best;
  for (const id of cut.open) {
    if (inside(id, 0) && (best < 0 || layout.circles[id].depth > layout.circles[best].depth)) best = id;
  }
  return best;
}
