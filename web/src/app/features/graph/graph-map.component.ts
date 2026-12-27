import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, afterNextRender,
  effect, inject, input, output, signal, untracked, viewChild
} from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { select } from 'd3-selection';
import { zoom, zoomIdentity, type ZoomBehavior, type ZoomTransform } from 'd3-zoom';
// selection.transition() for the animated zooms (d3-zoom loads it at
// runtime anyway; the import makes the typing explicit, not inherited).
import 'd3-transition';

import { ThemeService } from '../../core/theme.service';
import { GRAPH_KINDS, GRAPH_KIND_META, GraphKind, GraphMap } from '../../shared/models';
import { IconComponent } from '../../../ui/primitives/icon.component';
import {
  MapCut, MapEdge, MapLayout, aggregateEdges, ancestorsOf, clusterTone, hitTest, packLayout, visibleCut, visibleNodes
} from './graph-map.layout';
import { ForceRun, runForceLayout } from './graph-map.force';
import { edgeTone } from './focus-layout';

/** Which edges the map draws: only the hovered / selected node's, or all. */
export type MapLinks = 'hover' | 'all';

/** The map's viewport: the zoom transform and the canvas size, px. */
export interface MapView { x: number; y: number; k: number; w: number; h: number }

/** How eagerly clusters open: below `r` px on screen, or with less than
 *  `area` px² for each direct child, a cluster is drawn collapsed. `all`
 *  opens everything at any zoom. */
export type MapDetail = 'top' | 'auto' | 'all';
const OPEN_AT: Record<MapDetail, { r: number; area: number }> = {
  top: { r: 160, area: 600 },
  auto: { r: 48, area: 150 },
  all: { r: 0, area: 0 },
};

/** Screen sizes, px. */
const BUBBLE_LABEL_MIN_R = 18;
const OPEN_LABEL_MIN_R = 40;
const DOT_LABEL_MIN_R = 6;
const DOT_LABEL_MAX = 400;
/** Alpha of what is not linked to the hovered node. */
const DIM = 0.22;
/** Hover intent: the pointer rests this long on a dot before the map dims,
 *  so sweeping across dots doesn't flash the whole map. */
const HOVER_IN_MS = 90;
/** Grace after leaving a dot: reaching the next one in time switches
 *  straight to it, without the map un-dimming in the gap between them. */
const HOVER_OUT_MS = 220;
/** How long the dim takes to fade in or out. */
const DIM_FADE_MS = 160;
const FOCUS_DOT_R = 14;

interface Palette {
  bg: string; wash: string; text: string; textMuted: string; halo: string; accent: string; raised: string; font: string;
  kind: Record<string, string>;
  edge: Record<string, string>;
}

interface Hover { x: number; y: number; title: string; lines: string[] }
interface Crumb { id: number; name: string }

/**
 * The whole-graph map: the grouping tree packed into nested circles on a
 * <canvas> (thousands of nodes — an SVG re-rendered per frame does not
 * keep up), pan and zoom by d3-zoom. Which clusters are open is decided by
 * their size on screen every frame (graph-map.layout.ts), so zooming out
 * collapses them into bubbles and zooming in opens them; edges are merged
 * onto whatever is visible. Colours are the --graph-* design tokens, read
 * from the computed style whenever the theme changes.
 */
@Component({
  selector: 'op-graph-map',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, IconComponent],
  template: `
    <div class="gm" #host>
      <canvas #canvas class="gm__canvas" role="img" [attr.aria-label]="'graph.map.aria' | translate"></canvas>
      @if (crumbs().length > 0) {
        <nav class="gm__crumbs" [attr.aria-label]="'graph.map.crumbs' | translate">
          <button type="button" class="gm__crumb" (click)="fit(true)">
            <ds-icon name="hub" [size]="14" />{{ 'graph.map.everything' | translate }}
          </button>
          @for (c of crumbs(); track c.id) {
            <ds-icon name="chevron_right" [size]="14" class="gm__crumb-sep" />
            <button type="button" class="gm__crumb" (click)="zoomToCircle(c.id)">{{ c.name }}</button>
          }
        </nav>
      }
      <div class="gm__controls">
        <button type="button" class="gm__ctl" (click)="zoomBy(1.5)" [attr.aria-label]="'graph.canvas.zoomIn' | translate"><ds-icon name="add" [size]="18" /></button>
        <button type="button" class="gm__ctl" (click)="zoomBy(1 / 1.5)" [attr.aria-label]="'graph.canvas.zoomOut' | translate"><ds-icon name="remove" [size]="18" /></button>
        <button type="button" class="gm__ctl" (click)="fit(true)" [attr.aria-label]="'graph.canvas.fit' | translate"><ds-icon name="center_focus_strong" [size]="18" /></button>
      </div>
      @if (settling()) {
        <div class="gm__note">{{ 'graph.map.settling' | translate }}</div>
      }
      @if (hover(); as h) {
        <div class="gm__tip" [style.left.px]="h.x" [style.top.px]="h.y">
          <strong>{{ h.title }}</strong>
          @for (l of h.lines; track $index) { <span>{{ l }}</span> }
        </div>
      }
    </div>
  `,
  styles: [`
    :host { display: block; height: 100%; }
    .gm { position: relative; width: 100%; height: 100%; min-height: 360px; border-radius: var(--radius-md, 8px);
          background: var(--surface-sunken); overflow: hidden; touch-action: none; }
    .gm__canvas { width: 100%; height: 100%; display: block; cursor: grab; }
    .gm__canvas:active { cursor: grabbing; }
    .gm__canvas--point { cursor: pointer; }
    .gm__controls { position: absolute; right: .5rem; top: .5rem; display: flex; flex-direction: column; gap: .25rem; }
    .gm__ctl { display: grid; place-items: center; width: 2.5rem; height: 2.5rem; border-radius: var(--radius-sm, 4px); border: 1px solid var(--border-default);
               background: var(--surface-raised); color: var(--text-primary); cursor: pointer; }
    .gm__ctl:hover { border-color: var(--accent); }
    .gm__crumbs { position: absolute; left: .5rem; top: .5rem; right: 3.5rem; display: flex; flex-wrap: wrap; align-items: center; gap: .125rem;
                  pointer-events: none; }
    .gm__crumb { pointer-events: auto; display: inline-flex; align-items: center; gap: .25rem; max-width: 16rem; min-height: 32px; padding: 0 .5rem;
                 border: 0; border-radius: var(--radius-sm, 4px); background: var(--surface-raised); box-shadow: var(--shadow-card);
                 color: var(--text-primary); font: inherit; font-size: .8rem; cursor: pointer; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .gm__crumb:hover { color: var(--accent); }
    .gm__crumb-sep { color: var(--text-muted); }
    .gm__note { position: absolute; left: .5rem; bottom: .5rem; padding: .25rem .5rem; border-radius: var(--radius-sm, 4px);
                background: var(--surface-raised); color: var(--text-muted); font-size: .75rem; box-shadow: var(--shadow-card); }
    .gm__tip { position: absolute; z-index: 2; pointer-events: none; display: flex; flex-direction: column; gap: .125rem; max-width: 20rem;
               padding: .4rem .6rem; border-radius: var(--radius-sm, 4px); background: var(--surface-overlay, var(--surface-raised));
               box-shadow: var(--shadow-2); color: var(--text-primary); font-size: .78rem; }
    .gm__tip span { color: var(--text-secondary); }
  `],
})
export class GraphMapComponent {
  readonly map = input<GraphMap | null>(null);
  readonly detail = input<MapDetail>('auto');
  readonly hiddenKinds = input<ReadonlySet<string>>(new Set());
  readonly hiddenClasses = input<ReadonlySet<string>>(new Set());
  readonly hideUnassigned = input(false);
  readonly selected = input('');
  readonly links = input<MapLinks>('hover');
  /** Node indices of a path to draw (graph-path.ts), or null. */
  readonly path = input<readonly number[] | null>(null);
  /** A node key picked (empty: selection cleared). */
  readonly pick = output<string>();

  private readonly host = viewChild.required<ElementRef<HTMLDivElement>>('host');
  private readonly canvas = viewChild.required<ElementRef<HTMLCanvasElement>>('canvas');
  private readonly theme = inject(ThemeService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  /** The clusters the view is zoomed into, outermost first. */
  readonly crumbs = signal<Crumb[]>([]);
  protected readonly hover = signal<Hover | null>(null);
  protected readonly settling = signal(false);
  /** The current layout, for the minimap (no recompute there). */
  readonly layoutSig = signal<MapLayout | null>(null);
  /** The viewport, for the minimap's rectangle. */
  readonly view = signal<MapView>({ x: 0, y: 0, k: 1, w: 800, h: 480 });

  private layout: MapLayout | null = null;
  private cut: MapCut | null = null;
  private cutK = -1;
  private edges: MapEdge[] = [];
  private edgesFor = '';
  private t: ZoomTransform = zoomIdentity;
  private zoomer: ZoomBehavior<HTMLCanvasElement, unknown> | null = null;
  private w = 800;
  private h = 480;
  private dpr = 1;
  private raf = 0;
  private palette: Palette | null = null;
  private fitted = false;
  private force: ForceRun | null = null;
  private crumbKey = '';
  private layoutFor = '';
  /** The hovered circle the map is drawn for (-1: none) — `hoverWant`
   *  after the intent / grace delays. */
  private hoverId = -1;
  /** The circle actually under the pointer right now. */
  private hoverWant = -1;
  private hoverTimer: ReturnType<typeof setTimeout> | undefined;
  /** The last hovered circle, kept while the dim fades out. */
  private lastHover = -1;
  /** 0 = nothing dimmed, 1 = fully dimmed; eased towards its target per frame. */
  private dimLevel = 0;
  private lastFrame = 0;
  private tipTimer: ReturnType<typeof setTimeout> | undefined;
  private tipId = -1;
  private tipText: { title: string; lines: string[] } | null = null;
  private degree: Int32Array | null = null;
  private degreeFor: GraphMap | null = null;

  constructor() {
    afterNextRender(() => {
      const el = this.host().nativeElement;
      const cv = this.canvas().nativeElement;
      this.measure();
      const ro = new ResizeObserver(() => this.measure());
      ro.observe(el);
      this.zoomer = zoom<HTMLCanvasElement, unknown>()
        .scaleExtent([0.05, 400])
        .on('zoom', (ev: { transform: ZoomTransform }) => {
          this.t = ev.transform;
          this.hover.set(null);
          clearTimeout(this.tipTimer);
          this.tipId = -1;
          this.clearHover();
          this.publishView();
          this.schedule();
        });
      select(cv).call(this.zoomer).on('dblclick.zoom', null);
      cv.addEventListener('pointermove', this.onMove);
      cv.addEventListener('pointerleave', this.onLeave);
      cv.addEventListener('click', this.onClick);
      this.destroyRef.onDestroy(() => {
        ro.disconnect();
        cv.removeEventListener('pointermove', this.onMove);
        cv.removeEventListener('pointerleave', this.onLeave);
        cv.removeEventListener('click', this.onClick);
        cancelAnimationFrame(this.raf);
        clearTimeout(this.hoverTimer);
        clearTimeout(this.tipTimer);
        this.force?.stop();
      });
      this.rebuild();
    });
    // Data or filters → a new layout.
    effect(() => {
      this.map(); this.hiddenKinds(); this.hideUnassigned(); this.hiddenClasses();
      untracked(() => this.rebuild());
    });
    // Detail / selection → just a redraw (the cut is recomputed per frame).
    effect(() => {
      this.detail(); this.selected(); this.links(); this.path();
      untracked(() => { this.cutK = -1; this.schedule(); });
    });
    // Theme → reread the tokens on the next frame (the attribute is set by then).
    effect(() => {
      this.theme.effective();
      untracked(() => { this.palette = null; this.schedule(); });
    });
  }

  // --- public API for the host -----------------------------------------

  /** Zooms to a node so it and its clusters are open, and selects it. */
  focusNode(key: string): void {
    const m = this.map();
    const l = this.layout;
    if (!m || !l) return;
    const i = m.nodes.findIndex((n) => n.key === key);
    const id = i >= 0 ? l.nodeCircle[i] : -1;
    if (id < 0) return;
    const c = l.circles[id];
    const open = OPEN_AT[this.detail()];
    let k = FOCUS_DOT_R / c.r;
    // Every cluster around it must clear both collapse rules.
    for (const a of ancestorsOf(l, id)) {
      const ac = l.circles[a];
      k = Math.max(k, (open.r * 1.1) / ac.r, (Math.sqrt(open.area * ac.children.length) * 1.05) / ac.r);
    }
    this.zoomTo(c.x, c.y, k, true);
  }

  /** Pans so a layout point is in the middle, keeping the zoom (the minimap). */
  centerOn(x: number, y: number): void {
    this.zoomTo(x, y, this.t.k, false);
  }

  /** Zooms to take in a set of nodes (a path), opening the clusters around them. */
  showNodes(indices: readonly number[]): void {
    const l = this.layout;
    if (!l || indices.length === 0) return;
    if (indices.length === 1) {
      const key = this.map()?.nodes[indices[0]]?.key;
      if (key) this.focusNode(key);
      return;
    }
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const i of indices) {
      const c = l.circles[l.nodeCircle[i]];
      if (!c) continue;
      x0 = Math.min(x0, c.x - c.r); x1 = Math.max(x1, c.x + c.r);
      y0 = Math.min(y0, c.y - c.r); y1 = Math.max(y1, c.y + c.r);
    }
    if (!Number.isFinite(x0)) return;
    const k = Math.min(400, (Math.min(this.w / (x1 - x0 || 1), this.h / (y1 - y0 || 1))) * 0.7);
    this.zoomTo((x0 + x1) / 2, (y0 + y1) / 2, k, true);
  }

  fit(animate: boolean): void {
    if (!this.layout) return;
    const k = Math.min(this.w, this.h) / Math.max(this.layout.width, this.layout.height) * 0.94;
    this.zoomTo(this.layout.width / 2, this.layout.height / 2, k, animate);
    this.fitted = true;
  }

  protected zoomToCircle(id: number): void {
    const c = this.layout?.circles[id];
    if (!c) return;
    this.zoomTo(c.x, c.y, (Math.min(this.w, this.h) / (2 * c.r)) * 0.92, true);
  }

  protected zoomBy(f: number): void {
    if (!this.zoomer) return;
    select(this.canvas().nativeElement).transition().duration(this.motion(200)).call(this.zoomer.scaleBy, f);
  }

  // --- layout ------------------------------------------------------------

  private rebuild(): void {
    const m = this.map();
    if (!this.zoomer) return;
    this.force?.stop();
    this.force = null;
    this.settling.set(false);
    // Circle ids change with the layout: a held hover would point elsewhere.
    this.clearHover();
    this.tipId = -1;
    if (!m) {
      this.layout = null;
      this.layoutSig.set(null);
      this.schedule();
      return;
    }
    const show = visibleNodes(m, { hiddenKinds: this.hiddenKinds(), hideUnassigned: this.hideUnassigned() });
    // A new grouping fits the view again; a filter change keeps the zoom.
    const refit = this.layoutFor !== m.by + m.version || !this.fitted;
    this.layoutFor = m.by + m.version;
    this.cutK = -1;
    this.edgesFor = '';
    if (m.by === 'none') {
      this.settling.set(true);
      let first = true;
      this.force = runForceLayout(m, show, this.hiddenClasses(), (layout, done) => {
        this.layout = layout;
        this.layoutSig.set(layout);
        this.cutK = -1;
        this.edgesFor = '';
        if (first && refit) this.fit(false);
        first = false;
        if (done) this.settling.set(false);
        this.schedule();
      });
      return;
    }
    this.layout = packLayout(m, show);
    this.layoutSig.set(this.layout);
    if (refit) this.fit(false);
    this.schedule();
  }

  // --- interaction -------------------------------------------------------

  private zoomTo(x: number, y: number, k: number, animate: boolean): void {
    if (!this.zoomer) return;
    const t = zoomIdentity.translate(this.w / 2 - k * x, this.h / 2 - k * y).scale(k);
    const sel = select(this.canvas().nativeElement);
    if (animate && this.motion(1) > 0) sel.transition().duration(450).call(this.zoomer.transform, t);
    else sel.call(this.zoomer.transform, t);
  }

  private motion(ms: number): number {
    return typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : ms;
  }

  private toWorld(ev: MouseEvent): [number, number] {
    const r = this.canvas().nativeElement.getBoundingClientRect();
    return this.t.invert([ev.clientX - r.left, ev.clientY - r.top]) as [number, number];
  }

  private hitAt(ev: MouseEvent): number {
    if (!this.layout || !this.cut) return -1;
    const [x, y] = this.toWorld(ev);
    return hitTest(this.layout, this.cut, x, y, 4 / this.t.k);
  }

  private readonly onMove = (ev: PointerEvent): void => {
    if (ev.buttons !== 0 || ev.pointerType === 'touch') return;
    const id = this.hitAt(ev);
    const cv = this.canvas().nativeElement;
    const c = id >= 0 ? this.layout!.circles[id] : null;
    const pointy = !!c && (c.kind === 'node' || this.cut!.bubbles.includes(id));
    cv.classList.toggle('gm__canvas--point', pointy);
    this.wantHover(pointy ? id : -1);
    clearTimeout(this.tipTimer);
    if (!pointy) {
      // Kept a moment, so crossing the gap to the next dot doesn't blink it.
      if (this.hover()) this.tipTimer = setTimeout(() => { this.hover.set(null); this.tipId = -1; }, HOVER_OUT_MS);
      return;
    }
    const r = cv.getBoundingClientRect();
    const x = Math.max(4, Math.min(ev.clientX - r.left + 14, this.w - 220));
    const y = Math.max(4, Math.min(ev.clientY - r.top + 14, this.h - 80));
    // The text is worked out once per circle, not on every pointer move.
    if (id !== this.tipId || !this.tipText) {
      this.tipId = id;
      this.tipText = this.describe(id);
    }
    this.hover.set({ x, y, ...this.tipText });
  };

  private readonly onLeave = (): void => {
    clearTimeout(this.tipTimer);
    this.hover.set(null);
    this.tipId = -1;
    this.wantHover(-1);
  };

  /** Points the hover at a circle (or nothing) through the intent / grace
   *  delays; moving from one dot straight to another switches at once. */
  private wantHover(id: number): void {
    if (id === this.hoverWant) return;
    this.hoverWant = id;
    clearTimeout(this.hoverTimer);
    if (id >= 0 && this.hoverId >= 0) {
      this.hoverId = id;
      this.schedule();
      return;
    }
    if (id === this.hoverId) return;
    this.hoverTimer = setTimeout(() => {
      this.hoverId = this.hoverWant;
      this.schedule();
    }, id >= 0 ? HOVER_IN_MS : HOVER_OUT_MS);
  }

  /** Drops the hover at once (a pan or zoom moves everything under the pointer). */
  private clearHover(): void {
    clearTimeout(this.hoverTimer);
    this.hoverWant = -1;
    this.hoverId = -1;
    this.lastHover = -1;
    this.dimLevel = 0;
  }

  private readonly onClick = (ev: MouseEvent): void => {
    const id = this.hitAt(ev);
    if (id < 0) {
      this.pick.emit('');
      return;
    }
    const c = this.layout!.circles[id];
    if (c.kind === 'node') {
      this.pick.emit(this.map()!.nodes[c.ref].key);
      return;
    }
    // A bubble, or the background of an open cluster: zoom into it.
    this.zoomToCircle(id);
  };

  private describe(id: number): { title: string; lines: string[] } {
    const m = this.map()!;
    const c = this.layout!.circles[id];
    const tr = (k: string, p?: Record<string, unknown>): string => this.translate.instant(k, p);
    if (c.kind === 'node') {
      const n = m.nodes[c.ref];
      const lines = [tr(GRAPH_KIND_META[n.kind]?.labelKey ?? n.kind)];
      if (n.alt) lines.push(tr('graph.map.alsoIn', { n: n.alt }));
      return { title: n.name, lines };
    }
    const counts = new Map<GraphKind, number>();
    for (let i = c.leafStart; i < c.leafEnd; i++) {
      const k = m.nodes[this.layout!.leaves[i]].kind;
      counts.set(k, (counts.get(k) ?? 0) + 1);
    }
    const parts = GRAPH_KINDS.filter((k) => counts.get(k)).map((k) => `${tr(GRAPH_KIND_META[k].labelKey)} ${counts.get(k)}`);
    return {
      title: this.clusterName(c.ref),
      lines: [tr('graph.map.nodes', { n: c.leafEnd - c.leafStart }), parts.join(' · '), tr('graph.map.clickToOpen')],
    };
  }

  private clusterName(ref: number): string {
    const cl = this.map()!.clusters[ref];
    if (cl.kind === 'unassigned') return this.translate.instant('graph.map.unassigned');
    if (cl.kind === 'all') return this.translate.instant('graph.map.everything');
    return cl.name || this.translate.instant('graph.map.unnamed');
  }

  // --- drawing -----------------------------------------------------------

  private measure(): void {
    const el = this.host().nativeElement;
    const cv = this.canvas().nativeElement;
    this.w = Math.max(200, el.clientWidth);
    this.h = Math.max(200, el.clientHeight);
    this.dpr = Math.min(2, window.devicePixelRatio || 1);
    cv.width = Math.round(this.w * this.dpr);
    cv.height = Math.round(this.h * this.dpr);
    this.publishView();
    if (!this.fitted && this.layout) this.fit(false);
    this.schedule();
  }

  private publishView(): void {
    this.view.set({ x: this.t.x, y: this.t.y, k: this.t.k, w: this.w, h: this.h });
  }

  /** Links per node, for which dot labels claim space first. */
  private degreeOf(m: GraphMap): Int32Array {
    if (this.degree && this.degreeFor === m) return this.degree;
    const d = new Int32Array(m.nodes.length);
    for (const [a, b] of m.edges) { d[a]++; d[b]++; }
    this.degree = d;
    this.degreeFor = m;
    return d;
  }

  private schedule(): void {
    if (this.raf) return;
    this.raf = requestAnimationFrame(() => {
      this.raf = 0;
      this.draw();
    });
  }

  private readPalette(): Palette {
    const cs = getComputedStyle(this.host().nativeElement);
    // A missing token falls back to the host's own text colour (itself a
    // token) — never to a literal.
    const fg = cs.color;
    const v = (n: string, fb = fg): string => cs.getPropertyValue(n).trim() || fb;
    const kind: Record<string, string> = {};
    for (const k of GRAPH_KINDS) kind[k] = v(`--graph-node-${k}`);
    const edge: Record<string, string> = {};
    for (const e of ['structure', 'describes', 'tool', 'concerns', 'wrong', 'req', 'concept', 'direction']) edge[e] = v(`--graph-edge-${e}`);
    edge['defect'] = kind['defect'];
    return {
      bg: v('--surface-sunken', 'transparent'), wash: v('--graph-cluster-wash', 'transparent'),
      text: v('--text-primary'), textMuted: v('--text-secondary'), halo: v('--surface-sunken', 'transparent'),
      accent: v('--accent'), raised: v('--surface-raised', 'transparent'), kind, edge,
      font: cs.fontFamily || 'sans-serif',
    };
  }

  private draw(): void {
    const cv = this.canvas().nativeElement;
    const ctx = cv.getContext('2d');
    if (!ctx) return;
    const p = (this.palette ??= this.readPalette());
    ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    ctx.fillStyle = p.bg;
    ctx.fillRect(0, 0, this.w, this.h);
    const m = this.map();
    const l = this.layout;
    if (!m || !l) return;
    const k = this.t.k;

    if (k !== this.cutK || !this.cut) {
      const open = OPEN_AT[this.detail()];
      this.cut = visibleCut(m, l, k, open.r, open.area);
      this.cutK = k;
    }
    const cut = this.cut;
    const edgeKey = cut.signature + '|' + l.circles.length;
    if (edgeKey !== this.edgesFor) {
      this.edges = aggregateEdges(m, cut, { hiddenClasses: this.hiddenClasses() });
      this.edgesFor = edgeKey;
    }

    // Viewport in world units, for culling.
    const [vx0, vy0] = this.t.invert([0, 0]);
    const [vx1, vy1] = this.t.invert([this.w, this.h]);
    const onScreen = (x: number, y: number, r: number): boolean => x + r >= vx0 && x - r <= vx1 && y + r >= vy0 && y - r <= vy1;

    const selId = this.selectedCircle();
    const selRep = selId >= 0 ? this.repOf(selId) : -1;
    // What the reader points at: the hovered dot or bubble, else the selection.
    // The dim eases in and out; while it fades out the last hover still
    // stands, so its lines and neighbours fade with it instead of popping.
    const live = this.hoverId >= 0 && this.hoverId < l.circles.length ? this.hoverId : -1;
    if (live >= 0) this.lastHover = live;
    const now = performance.now();
    const dt = this.lastFrame ? Math.min(48, now - this.lastFrame) : 16;
    const target = live >= 0 ? 1 : 0;
    const step = this.motion(1) > 0 ? dt / DIM_FADE_MS : 1;
    this.dimLevel = target > this.dimLevel ? Math.min(target, this.dimLevel + step) : Math.max(target, this.dimLevel - step);
    const fading = this.dimLevel !== target;
    this.lastFrame = fading ? now : 0;
    if (this.dimLevel === 0 && live < 0) this.lastHover = -1;
    const hovId = live >= 0 ? live : this.lastHover >= 0 && this.lastHover < l.circles.length ? this.lastHover : -1;
    const focus = hovId >= 0 ? hovId : selRep;
    const showAll = this.links() === 'all';

    // The focus's lines, and the circles at their far ends.
    const touching: MapEdge[] = [];
    const near = new Set<number>();
    if (focus >= 0) {
      near.add(focus);
      for (const e of this.edges) {
        if (e.a !== focus && e.b !== focus) continue;
        touching.push(e);
        near.add(e.a === focus ? e.b : e.a);
      }
    }
    // A hover dims what is not linked to it; a standing selection does not.
    const dimOthers = hovId >= 0 && this.dimLevel > 0;
    const dimAlpha = 1 - (1 - DIM) * this.dimLevel;
    const alphaOf = (id: number): number => (dimOthers && !near.has(id) ? dimAlpha : 1);
    // A hover's own lines fade with its dim; a selection's stand.
    const lineFade = hovId >= 0 ? this.dimLevel : 1;

    // The path, as the circles standing for its nodes now (consecutive
    // nodes inside one bubble collapse into one stop).
    const pathStops: number[] = [];
    for (const i of this.path() ?? []) {
      const r = cut.rep[i];
      if (r >= 0 && pathStops[pathStops.length - 1] !== r) pathStops.push(r);
    }
    const onPath = new Set(pathStops);

    ctx.save();
    ctx.setTransform(this.dpr * k, 0, 0, this.dpr * k, this.dpr * this.t.x, this.dpr * this.t.y);

    // Open clusters: a wash and a ring in the cluster's tone.
    for (const id of cut.open) {
      const c = l.circles[id];
      const cl = m.clusters[c.ref];
      if (cl.kind === 'all' || !onScreen(c.x, c.y, c.r)) continue;
      ctx.beginPath();
      ctx.arc(c.x, c.y, c.r, 0, Math.PI * 2);
      ctx.fillStyle = p.wash;
      ctx.fill();
      ctx.globalAlpha = 0.45;
      ctx.strokeStyle = p.kind[clusterTone(cl.kind)];
      ctx.lineWidth = 1.2 / k;
      ctx.stroke();
      ctx.globalAlpha = 1;
    }

    // Edges, merged. By default only the focus's are drawn — the full set
    // is a hairball at company scale; `links=all` brings it back.
    const lineW = (e: MapEdge): number => Math.min(9, 0.7 + Math.sqrt(e.count) * 0.9) / k;
    if (showAll) {
      for (const e of this.edges) {
        if (focus >= 0 && (e.a === focus || e.b === focus)) continue;
        const a = l.circles[e.a], b = l.circles[e.b];
        if (Math.max(a.x, b.x) < vx0 || Math.min(a.x, b.x) > vx1 || Math.max(a.y, b.y) < vy0 || Math.min(a.y, b.y) > vy1) continue;
        // A line between two dots is one fact; a line into a bubble stands for
        // many, and fades with how few it stands for.
        const dotToDot = a.kind === 'node' && b.kind === 'node';
        const base = dotToDot && e.count === 1 ? 0.5 : Math.min(0.55, 0.08 + 0.07 * Math.sqrt(e.count));
        ctx.globalAlpha = focus >= 0 ? 0.08 : base;
        ctx.strokeStyle = e.count > 1 ? p.edge['structure'] : p.edge[edgeTone(e.rel, e.cls)];
        ctx.lineWidth = lineW(e);
        ctx.beginPath();
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
        ctx.stroke();
      }
    }
    for (const e of touching) {
      const a = l.circles[e.a], b = l.circles[e.b];
      // One fact keeps its own colour; a merged or plain structural line is the accent.
      const tone = e.count === 1 ? edgeTone(e.rel, e.cls) : 'structure';
      ctx.globalAlpha = 0.9 * lineFade;
      ctx.strokeStyle = tone === 'structure' ? p.accent : p.edge[tone];
      ctx.lineWidth = Math.max(lineW(e), 1.6 / k);
      ctx.beginPath();
      ctx.moveTo(a.x, a.y);
      ctx.lineTo(b.x, b.y);
      ctx.stroke();
    }
    if (pathStops.length > 1) {
      ctx.globalAlpha = 1;
      ctx.strokeStyle = p.accent;
      ctx.lineWidth = 3.5 / k;
      ctx.lineJoin = 'round';
      ctx.beginPath();
      pathStops.forEach((id, i) => {
        const c = l.circles[id];
        if (i === 0) ctx.moveTo(c.x, c.y); else ctx.lineTo(c.x, c.y);
      });
      ctx.stroke();
    }
    ctx.globalAlpha = 1;

    // Collapsed bubbles.
    for (const id of cut.bubbles) {
      const c = l.circles[id];
      if (!onScreen(c.x, c.y, c.r)) continue;
      const tone = p.kind[clusterTone(m.clusters[c.ref].kind)];
      const lit = id === focus || id === selRep || onPath.has(id);
      const a = alphaOf(id);
      ctx.beginPath();
      ctx.arc(c.x, c.y, c.r, 0, Math.PI * 2);
      ctx.globalAlpha = 0.22 * a;
      ctx.fillStyle = tone;
      ctx.fill();
      ctx.globalAlpha = 0.85 * a;
      ctx.strokeStyle = lit ? p.accent : tone;
      ctx.lineWidth = (lit ? 3 : 1.5) / k;
      ctx.stroke();
      ctx.globalAlpha = 1;
    }

    // Dots.
    let dotsOnScreen = 0;
    for (const id of cut.dots) {
      const c = l.circles[id];
      if (!onScreen(c.x, c.y, c.r)) continue;
      dotsOnScreen++;
      ctx.globalAlpha = alphaOf(id);
      ctx.beginPath();
      ctx.arc(c.x, c.y, c.r, 0, Math.PI * 2);
      ctx.fillStyle = p.kind[m.nodes[c.ref].kind] ?? p.kind['task'];
      ctx.fill();
      const lit = id === selId || id === focus || onPath.has(id);
      if (c.r * k > 3 || lit) {
        ctx.strokeStyle = lit ? p.accent : p.raised;
        ctx.lineWidth = (lit ? 3 : 1) / k;
        ctx.stroke();
      }
    }
    ctx.globalAlpha = 1;
    ctx.restore();

    // Labels, in screen space so the type stays crisp at any zoom.
    ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.lineJoin = 'round';
    // Greedy placement: a label is drawn only where no earlier one is, so
    // what the reader is looking at claims space first — the selection, the
    // hovered node and its neighbours, the path — then cluster titles, then
    // bubbles by size and dots by how linked they are.
    const placed = new LabelGrid();
    const label = (text: string, x: number, y: number, size: number, weight: number, color: string, force = false): void => {
      ctx.font = `${weight} ${size}px ${p.font}`;
      const w = ctx.measureText(text).width;
      if (!placed.claim(x - w / 2 - 2, y - size / 2 - 1, w + 4, size + 2) && !force) return;
      ctx.lineWidth = 3;
      ctx.strokeStyle = p.halo;
      ctx.strokeText(text, x, y);
      ctx.fillStyle = color;
      ctx.fillText(text, x, y);
    };
    const nameOf = (id: number): string => {
      const c = l.circles[id];
      return c.kind === 'node' ? m.nodes[c.ref].name : this.clusterName(c.ref);
    };
    const labelled = new Set<number>();
    /** The name under a circle in focus. */
    const lead = (id: number, weight: number, force: boolean): void => {
      if (id < 0 || labelled.has(id)) return;
      const c = l.circles[id];
      if (!onScreen(c.x, c.y, c.r)) return;
      labelled.add(id);
      const [sx, sy] = this.t.apply([c.x, c.y]);
      label(fitText(nameOf(id), 260, 12), sx, sy + c.r * k + 10, 12, weight, p.text, force);
    };
    if (selId >= 0 && cut.dots.includes(selId)) lead(selId, 600, true);
    lead(focus, 600, true);
    for (const id of pathStops) lead(id, 600, false);
    for (const id of near) lead(id, 500, false);

    for (const id of cut.open) {
      const c = l.circles[id];
      const cl = m.clusters[c.ref];
      const sr = c.r * k;
      if (cl.kind === 'all' || sr < OPEN_LABEL_MIN_R || !onScreen(c.x, c.y, c.r)) continue;
      const [sx, sy] = this.t.apply([c.x, c.y - c.r]);
      if (sy + 12 < 0 || sy > this.h) continue;
      label(fitText(this.clusterName(c.ref), sr * 1.2, 12), sx, sy + 12, 12, 600, p.textMuted);
    }
    // Labels of the dimmed part go once the dim is half in, and come back
    // at the same point on the way out — one switch, not a flicker.
    const hideDimmed = dimOthers && this.dimLevel > 0.5;
    const visible = (id: number, minR: number): boolean => {
      const c = l.circles[id];
      return !labelled.has(id) && c.r * k >= minR && onScreen(c.x, c.y, c.r) && !(hideDimmed && !near.has(id));
    };
    // Bigger bubbles first: they stand for more.
    const bubbles = cut.bubbles.filter((id) => visible(id, BUBBLE_LABEL_MIN_R)).sort((a, b) => l.circles[b].r - l.circles[a].r);
    for (const id of bubbles) {
      const c = l.circles[id];
      const sr = c.r * k;
      const [sx, sy] = this.t.apply([c.x, c.y]);
      const count = String(c.leafEnd - c.leafStart);
      if (sr < 34) {
        label(count, sx, sy, 12, 700, p.text);
        continue;
      }
      label(fitText(this.clusterName(c.ref), sr * 1.8, 12), sx, sy - 8, 12, 600, p.text);
      label(count, sx, sy + 9, 12, 700, p.textMuted);
    }
    if (dotsOnScreen <= DOT_LABEL_MAX) {
      const deg = this.degreeOf(m);
      const dots = cut.dots.filter((id) => visible(id, DOT_LABEL_MIN_R)).sort((a, b) => deg[l.circles[b].ref] - deg[l.circles[a].ref]);
      for (const id of dots) {
        const c = l.circles[id];
        const sr = c.r * k;
        const [sx, sy] = this.t.apply([c.x, c.y]);
        label(fitText(m.nodes[c.ref].name, Math.max(80, sr * 5), 11), sx, sy + sr + 9, 11, 500, p.textMuted);
      }
    }
    this.updateCrumbs();
    if (fading) this.schedule();
  }

  private selectedCircle(): number {
    const key = this.selected();
    const m = this.map();
    if (!key || !m || !this.layout) return -1;
    const i = m.nodes.findIndex((n) => n.key === key);
    return i >= 0 ? this.layout.nodeCircle[i] : -1;
  }

  /** The visible circle standing for a node circle under the current cut. */
  private repOf(nodeCircle: number): number {
    const c = this.layout!.circles[nodeCircle];
    return this.cut?.rep[c.ref] ?? -1;
  }

  /** The deepest open cluster that fills most of the view, and its chain. */
  private updateCrumbs(): void {
    const l = this.layout;
    const cut = this.cut;
    const m = this.map();
    if (!l || !cut || !m) return;
    const [cx, cy] = this.t.invert([this.w / 2, this.h / 2]);
    const minD = Math.min(this.w, this.h) * 0.6;
    let best = -1;
    for (const id of cut.open) {
      const c = l.circles[id];
      if (m.clusters[c.ref].kind === 'all') continue;
      if (2 * c.r * this.t.k < minD) continue;
      if (Math.hypot(cx - c.x, cy - c.y) > c.r) continue;
      if (best < 0 || c.depth > l.circles[best].depth) best = id;
    }
    const chain = best >= 0 ? [...ancestorsOf(l, best), best] : [];
    const key = chain.join(',');
    if (key === this.crumbKey) return;
    this.crumbKey = key;
    this.crumbs.set(chain.map((id) => ({ id, name: this.clusterName(l.circles[id].ref) })));
  }
}

/** Screen rectangles already holding a label, bucketed by 64px cells. */
class LabelGrid {
  private readonly cells = new Map<number, [number, number, number, number][]>();

  /** Takes the rectangle when it is free; false when it overlaps a taken one. */
  claim(x: number, y: number, w: number, h: number): boolean {
    const keys: number[] = [];
    for (let cx = Math.floor(x / 64); cx <= Math.floor((x + w) / 64); cx++) {
      for (let cy = Math.floor(y / 64); cy <= Math.floor((y + h) / 64); cy++) keys.push(cx * 100003 + cy);
    }
    for (const key of keys) {
      for (const [rx, ry, rw, rh] of this.cells.get(key) ?? []) {
        if (x < rx + rw && rx < x + w && y < ry + rh && ry < y + h) return false;
      }
    }
    for (const key of keys) {
      const list = this.cells.get(key);
      if (list) list.push([x, y, w, h]); else this.cells.set(key, [[x, y, w, h]]);
    }
    return true;
  }
}

/** Shortens text to roughly fit maxPx at the given font size. */
function fitText(s: string, maxPx: number, size: number): string {
  const max = Math.max(4, Math.floor(maxPx / (size * 0.56)));
  const r = Array.from(s.trim());
  return r.length <= max ? s.trim() : r.slice(0, max - 1).join('') + '…';
}
