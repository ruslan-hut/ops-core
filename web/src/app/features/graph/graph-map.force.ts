import { forceCollide, forceLink, forceManyBody, forceSimulation, forceX, forceY, type SimulationNodeDatum } from 'd3-force';

import { GraphMap } from '../../shared/models';
import { MapCircle, MapLayout } from './graph-map.layout';

/**
 * The flat "whole web" layout for the map's `none` grouping: a force
 * simulation over every visible node and edge, run a few ticks per frame so
 * thousands of nodes never block the page, and handed out as an ordinary
 * MapLayout (one `all` cluster holding every dot) after each chunk so the
 * canvas shows it settling.
 */

interface FNode extends SimulationNodeDatum { i: number; }

const SIZE = 1000;
const DOT_R = 4;
const MAX_TICKS = 300;
const TICKS_PER_FRAME = 12;

export interface ForceRun {
  stop(): void;
}

export function runForceLayout(
  map: GraphMap,
  show: boolean[],
  hiddenClasses: ReadonlySet<string>,
  onFrame: (layout: MapLayout, done: boolean) => void,
): ForceRun {
  const nodes: FNode[] = [];
  const at = new Int32Array(map.nodes.length).fill(-1);
  map.nodes.forEach((_, i) => {
    if (!show[i]) return;
    at[i] = nodes.length;
    // A deterministic spiral start: the same map settles the same way.
    const a = nodes.length * 2.399963;
    const r = 6 * Math.sqrt(nodes.length);
    nodes.push({ i, x: Math.cos(a) * r, y: Math.sin(a) * r });
  });
  const links: { source: number; target: number }[] = [];
  for (const [from, to, , cls] of map.edges) {
    if (at[from] < 0 || at[to] < 0) continue;
    if (cls >= 0 && hiddenClasses.has(map.classes[cls])) continue;
    links.push({ source: at[from], target: at[to] });
  }
  const sim = forceSimulation<FNode>(nodes)
    .force('charge', forceManyBody<FNode>().strength(-18).distanceMax(260))
    .force('link', forceLink<FNode, { source: number; target: number }>(links).distance(24).strength(0.25))
    .force('collide', forceCollide<FNode>(DOT_R + 1.5))
    .force('x', forceX<FNode>(0).strength(0.04))
    .force('y', forceY<FNode>(0).strength(0.04))
    .stop();

  let ticks = 0;
  let raf = 0;
  let stopped = false;
  const frame = (): void => {
    if (stopped) return;
    const n = Math.min(TICKS_PER_FRAME, MAX_TICKS - ticks);
    sim.tick(n);
    ticks += n;
    const done = ticks >= MAX_TICKS || sim.alpha() < sim.alphaMin();
    onFrame(toLayout(map, nodes), done);
    if (!done) raf = requestAnimationFrame(frame);
  };
  raf = requestAnimationFrame(frame);
  return {
    stop: () => {
      stopped = true;
      cancelAnimationFrame(raf);
    },
  };
}

/** Scales the simulation into the SIZE square under one `all` circle. */
function toLayout(map: GraphMap, nodes: FNode[]): MapLayout {
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const n of nodes) {
    x0 = Math.min(x0, n.x ?? 0); x1 = Math.max(x1, n.x ?? 0);
    y0 = Math.min(y0, n.y ?? 0); y1 = Math.max(y1, n.y ?? 0);
  }
  const span = Math.max(1, x1 - x0, y1 - y0);
  const scale = (SIZE - 40) / span;
  const cx = (x0 + x1) / 2;
  const cy = (y0 + y1) / 2;
  const allCluster = Math.max(0, map.clusters.findIndex((c) => c.kind === 'all'));
  const circles: MapCircle[] = [{
    id: 0, kind: 'cluster', ref: allCluster, x: SIZE / 2, y: SIZE / 2, r: SIZE / 2 * Math.SQRT2,
    depth: 0, parent: -1, children: [], leafStart: 0, leafEnd: nodes.length,
  }];
  const nodeCircle = new Int32Array(map.nodes.length).fill(-1);
  const leaves = new Int32Array(nodes.length);
  nodes.forEach((n, j) => {
    const id = circles.length;
    circles.push({
      id, kind: 'node', ref: n.i,
      x: SIZE / 2 + ((n.x ?? 0) - cx) * scale, y: SIZE / 2 + ((n.y ?? 0) - cy) * scale,
      r: DOT_R, depth: 1, parent: 0, children: [], leafStart: j, leafEnd: j + 1,
    });
    circles[0].children.push(id);
    nodeCircle[n.i] = id;
    leaves[j] = n.i;
  });
  return { circles, nodeCircle, leaves, roots: [0], width: SIZE, height: SIZE };
}
