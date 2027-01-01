import { GraphKind, GraphNbEdge, GraphNbNode, GraphNeighborhood } from '../../shared/models';

/**
 * The focus lens's geometry, pure. A node's neighbourhood laid out as the
 * reader scans it: the node in the middle, its neighbours as lists grouped
 * by kind (a header with the count, then one row per neighbour), split into
 * a left and a right column so both stay short, and a curve from the
 * centre to each row. A hop-2 neighbour is indented under the neighbour it
 * hangs off. Lists can't overlap, so no label ever covers another — the
 * radial force star this replaces drew sixty spokes and stacked the text.
 *
 * Below `NARROW` px it is one column under the node (a phone).
 */

export const NARROW = 640;
const ROW = 34;
const HEAD = 30;
const GROUP_GAP = 14;
const PAD = 20;
const INDENT = 18;
/** Average glyph width of the 12px label font, for truncating to a width. */
const CHAR_PX = 6.4;
const CENTER_CHAR_PX = 8.5;
/** Hop-2 rows kept under one neighbour before "+N". */
const CHILD_MAX = 4;

/** Order the groups are dealt out in: what a node belongs to first, then
 *  what describes it, then the work, then the vocabulary. */
const KIND_ORDER: readonly GraphKind[] = [
  'process', 'subprocess', 'direction', 'position', 'employee', 'document', 'task', 'concept', 'defect',
];

export interface FocusOpts {
  width: number;
  /** The lens's visible height: a short neighbourhood is centred in it. */
  height: number;
  /** Rows a group shows before collapsing the rest into "+N". */
  maxPerGroup: number;
  /** Group / row ids the reader expanded (`g:<side>:<kind>`, `r:<key>`). */
  expanded: ReadonlySet<string>;
}

export type Anchor = 'start' | 'end';

export interface FocusCenter {
  key: string;
  name: string;
  kind: GraphKind;
  x: number;
  y: number;
  label: string;
  labelY: number;
}

export interface FocusRow {
  key: string;
  name: string;
  kind: GraphKind;
  depth: number;
  x: number;
  y: number;
  labelX: number;
  anchor: Anchor;
  label: string;
  extra?: string;
  /** Where its line starts: the centre, or the neighbour a hop-2 row hangs off. */
  fromX: number;
  fromY: number;
  /** 'h' bends horizontally (centre → column), 'v' drops then turns (a tree elbow). */
  curve: 'h' | 'v';
  tone: string;
  local: boolean;
  rel: string;
  cls?: string;
}

export interface FocusHeader {
  id: string;
  kind: GraphKind;
  count: number;
  x: number;
  y: number;
  anchor: Anchor;
}

export interface FocusMore {
  id: string;
  n: number;
  x: number;
  y: number;
  anchor: Anchor;
}

export interface FocusLayout {
  width: number;
  height: number;
  narrow: boolean;
  center: FocusCenter | null;
  rows: FocusRow[];
  headers: FocusHeader[];
  mores: FocusMore[];
}

interface Item { node: GraphNbNode; edge: GraphNbEdge | null; children: Item[] }
interface Group { kind: GraphKind; items: Item[] }

/** The tone of an edge (a --graph-edge-* token suffix), shared with the map. */
export function edgeTone(rel?: string, cls?: string): string {
  switch (rel) {
    case 'reg':
    case 'reg_proc':
      switch (cls) {
        case 'describes':
        case 'describes_media': return 'describes';
        case 'tool': return 'tool';
        case 'concerns': return 'concerns';
        case 'wrong': return 'wrong';
        default: return 'structure';
      }
    case 'req': return 'req';
    case 'defines':
    case 'assumes': return 'concept';
    case 'in_dir': return 'direction';
    case 'defect': return 'defect';
    default: return 'structure';
  }
}

/** Which of several edges between the same two nodes speaks for them: a
 *  covering link over a mere mention, anything over a wrong one. */
const CLASS_RANK: Record<string, number> = { describes: 0, describes_media: 1, tool: 2, concerns: 4, wrong: 6 };
function edgeRank(e: GraphNbEdge): number {
  return e.class ? CLASS_RANK[e.class] ?? 3 : 3;
}

/** Shortens text to fit px at the label font; the full name is the tooltip. */
export function fitLabel(s: string, px: number, charPx = CHAR_PX): string {
  const max = Math.max(6, Math.floor(px / charPx));
  const r = Array.from(s.trim());
  return r.length <= max ? s.trim() : r.slice(0, max - 1).join('') + '…';
}

export function focusLayout(nb: GraphNeighborhood | null, o: FocusOpts): FocusLayout {
  const empty: FocusLayout = { width: o.width, height: o.height, narrow: o.width < NARROW, center: null, rows: [], headers: [], mores: [] };
  if (!nb) return empty;
  const c = nb.nodes.find((n) => n.key === nb.center) ?? nb.nodes.find((n) => n.depth === 0);
  if (!c) return empty;

  // The strongest edge between each pair, keyed both ways.
  const best = new Map<string, GraphNbEdge>();
  for (const e of nb.edges) {
    for (const k of [e.from + '\n' + e.to, e.to + '\n' + e.from]) {
      const had = best.get(k);
      if (!had || edgeRank(e) < edgeRank(had)) best.set(k, e);
    }
  }
  const edgeOf = (a: string, b: string): GraphNbEdge | null => best.get(a + '\n' + b) ?? null;

  const byName = (a: Item, b: Item): number =>
    Number(a.edge?.class === 'wrong') - Number(b.edge?.class === 'wrong') || a.node.name.localeCompare(b.node.name);

  const d1 = nb.nodes.filter((n) => n.depth === 1 && n.key !== c.key);
  const items = new Map<string, Item>();
  for (const n of d1) items.set(n.key, { node: n, edge: edgeOf(c.key, n.key), children: [] });
  // A hop-2 node hangs off the first neighbour it is linked to.
  for (const n of nb.nodes) {
    if (n.depth !== 2) continue;
    for (const e of nb.edges) {
      const other = e.from === n.key ? e.to : e.to === n.key ? e.from : '';
      const parent = other ? items.get(other) : undefined;
      if (parent) {
        parent.children.push({ node: n, edge: edgeOf(other, n.key), children: [] });
        break;
      }
    }
  }
  for (const it of items.values()) it.children.sort(byName);

  const groups: Group[] = [];
  for (const kind of KIND_ORDER) {
    const list = Array.from(items.values()).filter((it) => it.node.kind === kind).sort(byName);
    if (list.length) groups.push({ kind, items: list });
  }
  // Kinds outside the known order still show, last.
  const known = new Set<string>(KIND_ORDER);
  const rest = Array.from(items.values()).filter((it) => !known.has(it.node.kind)).sort(byName);
  if (rest.length) groups.push({ kind: rest[0].node.kind, items: rest });

  const out: FocusLayout = { ...empty };
  const shown = (g: Group, side: string): { items: Item[]; more: number } => {
    const open = o.expanded.has(`g:${side}:${g.kind}`) || g.items.length <= o.maxPerGroup + 1;
    return open ? { items: g.items, more: 0 } : { items: g.items.slice(0, o.maxPerGroup), more: g.items.length - o.maxPerGroup };
  };
  const childrenOf = (it: Item): { items: Item[]; more: number } => {
    const open = o.expanded.has('r:' + it.node.key) || it.children.length <= CHILD_MAX + 1;
    return open ? { items: it.children, more: 0 } : { items: it.children.slice(0, CHILD_MAX), more: it.children.length - CHILD_MAX };
  };
  const groupHeight = (g: Group, side: string): number => {
    const s = shown(g, side);
    let h = HEAD + s.items.length * ROW + (s.more ? ROW : 0);
    for (const it of s.items) {
      const ch = childrenOf(it);
      h += ch.items.length * ROW + (ch.more ? ROW : 0);
    }
    return h;
  };

  /** Lays one column of groups from y0 down; returns its bottom. */
  const column = (gs: Group[], side: 'l' | 'r' | 'n', dotX: number, labelPx: number, from: { x: number; y: number }, y0: number): number => {
    const dir = side === 'l' ? -1 : 1;
    const anchor: Anchor = side === 'l' ? 'end' : 'start';
    const labelOff = (x: number): number => x + dir * 10;
    let y = y0;
    for (const g of gs) {
      out.headers.push({ id: `g:${side}:${g.kind}`, kind: g.kind, count: g.items.length, x: dotX, y: y + HEAD / 2 + 2, anchor });
      y += HEAD;
      const s = shown(g, side);
      for (const it of s.items) {
        const ry = y + ROW / 2;
        out.rows.push(row(it, 1, dotX, ry, labelOff(dotX), anchor, labelPx, from.x, from.y, side === 'n' ? 'v' : 'h'));
        y += ROW;
        const ch = childrenOf(it);
        const cx = dotX + dir * INDENT;
        for (const kid of ch.items) {
          out.rows.push(row(kid, 2, cx, y + ROW / 2, labelOff(cx), anchor, labelPx - INDENT, dotX, ry, 'v'));
          y += ROW;
        }
        if (ch.more) {
          out.mores.push({ id: 'r:' + it.node.key, n: ch.more, x: labelOff(cx), y: y + ROW / 2, anchor });
          y += ROW;
        }
      }
      if (s.more) {
        out.mores.push({ id: `g:${side}:${g.kind}`, n: s.more, x: labelOff(dotX), y: y + ROW / 2, anchor });
        y += ROW;
      }
      y += GROUP_GAP;
    }
    return y - (gs.length ? GROUP_GAP : 0);
  };

  if (o.width < NARROW) {
    out.narrow = true;
    const cx = PAD + 8;
    const cy = PAD + 10;
    out.center = { key: c.key, name: c.name, kind: c.kind, x: cx, y: cy, label: fitLabel(c.name, o.width - cx - 40, CENTER_CHAR_PX), labelY: cy };
    const bottom = column(groups, 'n', cx + INDENT, o.width - cx - INDENT - 16 - PAD, { x: cx, y: cy }, cy + 22);
    out.height = Math.max(o.height, bottom + PAD);
    return out;
  }

  // Deal groups to the shorter side; the first goes left.
  const left: Group[] = [];
  const right: Group[] = [];
  let hl = 0;
  let hr = 0;
  for (const g of groups) {
    if (hl <= hr) { left.push(g); hl += groupHeight(g, 'l') + GROUP_GAP; }
    else { right.push(g); hr += groupHeight(g, 'r') + GROUP_GAP; }
  }
  const cx = o.width / 2;
  const off = Math.max(110, Math.min(240, o.width * 0.17));
  const labelPx = cx - off - 10 - PAD;
  const tall = Math.max(hl, hr, 60);
  const height = Math.max(o.height, tall + PAD * 2);
  const cy = height / 2;
  out.center = { key: c.key, name: c.name, kind: c.kind, x: cx, y: cy, label: fitLabel(c.name, off * 2 - 30, CENTER_CHAR_PX), labelY: cy + 30 };
  column(left, 'l', cx - off, labelPx, { x: cx, y: cy }, cy - (hl - GROUP_GAP) / 2);
  column(right, 'r', cx + off, labelPx, { x: cx, y: cy }, cy - (hr - GROUP_GAP) / 2);
  out.height = height;
  return out;

  function row(it: Item, depth: number, x: number, y: number, labelX: number, anchor: Anchor, px: number,
               fromX: number, fromY: number, curve: 'h' | 'v'): FocusRow {
    const e = it.edge;
    return {
      key: it.node.key, name: it.node.name, kind: it.node.kind, depth, x, y, labelX, anchor,
      label: fitLabel(it.node.name, px), extra: it.node.extra, fromX, fromY, curve,
      tone: edgeTone(e?.r, e?.class), local: !!e?.local, rel: e?.r ?? '', cls: e?.class,
    };
  }
}
