import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, afterNextRender, computed, effect, inject, input, output, signal, viewChild
} from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { ThemeService } from '../../core/theme.service';
import { GRAPH_KINDS, GRAPH_KIND_META, GraphKind, GraphMap } from '../../shared/models';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { MapLayout, clusterTone } from './graph-map.layout';
import type { MapView } from './graph-map.component';
import { TrailStep } from './graph-trail';

const W = 184;
const H = 124;
/** Trail rows shown; older ones collapse into "+N earlier". */
const ROWS = 5;
const STORE_KEY = 'opscore.graph.minimap';

/**
 * The corner of the graph screen: where you are and how you got there. A
 * small overview of the whole map (its outer clusters, the viewport as a
 * rectangle, every focused node as a dot joined in the order visited) and,
 * under it, the trail as rows — any of them one click back. Click or drag
 * the overview to move the map. It draws from the map's own layout, so
 * nothing is laid out twice.
 */
@Component({
  selector: 'op-graph-minimap',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, IconComponent],
  template: `
    <div class="mm" #host [class.mm--open]="open()">
      @if (open()) {
        <div class="mm__head">
          <span class="ds-caption">{{ 'graph.trail.title' | translate }}</span>
          <button type="button" class="mm__btn" (click)="setOpen(false)" [attr.aria-label]="'graph.trail.hide' | translate">
            <ds-icon name="close_fullscreen" [size]="16" />
          </button>
        </div>
        @if (showOverview()) {
          <canvas #canvas class="mm__canvas" [style.width.px]="W" [style.height.px]="H" role="img"
                  [attr.aria-label]="'graph.trail.overview' | translate"
                  (pointerdown)="onDown($event)" (pointermove)="onDrag($event)" (pointerup)="onUp($event)" (pointercancel)="onUp($event)"></canvas>
        }
        <ol class="mm__trail">
          @if (hiddenSteps() > 0) {
            <li class="mm__more ds-caption">{{ 'graph.trail.earlier' | translate: { n: hiddenSteps() } }}</li>
          }
          <li>
            <button type="button" class="mm__step" [class.mm__step--here]="trail().length === 0" (click)="jump.emit(-1)"
                    [attr.aria-current]="trail().length === 0 ? 'step' : null">
              <ds-icon name="map" [size]="16" />
              <span>{{ mapLabel() || ('graph.trail.map' | translate) }}</span>
            </button>
          </li>
          @for (s of shownSteps(); track s.i) {
            <li>
              <button type="button" class="mm__step" [class.mm__step--here]="s.i === trail().length - 1" (click)="jump.emit(s.i)"
                      [attr.aria-current]="s.i === trail().length - 1 ? 'step' : null" [title]="s.step.name">
                <ds-icon [name]="icon(s.step.kind)" [size]="16" />
                <span>{{ s.step.name || ('common.loading' | translate) }}</span>
              </button>
            </li>
          }
        </ol>
      } @else {
        <button type="button" class="mm__toggle" (click)="setOpen(true)" [attr.aria-label]="'graph.trail.show' | translate"
                [title]="'graph.trail.show' | translate">
          <ds-icon name="route" [size]="20" />
          @if (trail().length > 0) { <span class="mm__badge ds-tabular">{{ trail().length }}</span> }
        </button>
      }
    </div>
  `,
  styles: [`
    :host { position: absolute; right: .5rem; bottom: .5rem; z-index: 3; }
    /* An overlay on the map: separated by its shadow, no border (E3). */
    .mm { background: var(--surface-raised); box-shadow: var(--shadow-2); border-radius: var(--radius-md, 8px); }
    .mm--open { width: 13rem; padding: .4rem .5rem .5rem; display: flex; flex-direction: column; gap: .35rem; }
    .mm__head { display: flex; align-items: center; justify-content: space-between; }
    .mm__head .ds-caption { color: var(--text-muted); }
    .mm__btn { display: grid; place-items: center; width: 2rem; height: 2rem; border: 0; background: none; border-radius: var(--radius-sm, 4px);
               color: var(--text-muted); cursor: pointer; }
    .mm__btn:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .mm__canvas { display: block; border-radius: var(--radius-sm, 4px); background: var(--surface-sunken); cursor: crosshair; touch-action: none; }
    .mm__trail { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: .1rem; }
    .mm__more { padding: 0 .4rem; color: var(--text-muted); }
    .mm__step { width: 100%; display: flex; align-items: center; gap: .4rem; min-height: 32px; padding: 0 .4rem; border: 0; border-radius: var(--radius-sm, 4px);
                background: none; color: var(--text-secondary); font: inherit; font-size: .8rem; text-align: left; cursor: pointer; }
    .mm__step span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
    .mm__step ds-icon { flex: none; color: var(--text-muted); }
    .mm__step:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .mm__step--here { color: var(--text-primary); font-weight: 600; background: var(--surface-sunken); }
    .mm__step--here ds-icon { color: var(--accent); }
    .mm__toggle { position: relative; display: grid; place-items: center; width: 2.5rem; height: 2.5rem; border: 0; border-radius: var(--radius-md, 8px);
                  background: none; color: var(--text-primary); cursor: pointer; }
    .mm__toggle:hover { color: var(--accent); }
    .mm__badge { position: absolute; top: -.3rem; right: -.3rem; min-width: 1.1rem; height: 1.1rem; padding: 0 .25rem; border-radius: 999px;
                 background: var(--accent); color: var(--accent-fg, var(--surface-raised)); font-size: .68rem; line-height: 1.1rem; text-align: center; }
  `],
})
export class GraphMinimapComponent {
  readonly map = input<GraphMap | null>(null);
  readonly layout = input<MapLayout | null>(null);
  readonly view = input<MapView | null>(null);
  readonly trail = input<readonly TrailStep[]>([]);
  /** The cluster the map is zoomed into, to name the map row. */
  readonly mapLabel = input('');
  /** A layout point to centre the map on. */
  readonly pan = output<{ x: number; y: number }>();
  /** A trail index to go back to; -1 is the map. */
  readonly jump = output<number>();

  protected readonly W = W;
  protected readonly H = H;
  private readonly canvas = viewChild<ElementRef<HTMLCanvasElement>>('canvas');
  private readonly host = viewChild.required<ElementRef<HTMLDivElement>>('host');
  private readonly theme = inject(ThemeService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly open = signal(readOpen());
  /** The overview needs room; a phone gets the trail alone. */
  protected readonly wide = signal(true);
  protected readonly showOverview = computed(() => this.wide() && !!this.layout());

  protected readonly hiddenSteps = computed(() => Math.max(0, this.trail().length - ROWS));
  protected readonly shownSteps = computed(() => {
    const t = this.trail();
    const from = Math.max(0, t.length - ROWS);
    return t.slice(from).map((step, j) => ({ step, i: from + j }));
  });

  /** The outer circles, drawn once per layout and theme. */
  private base: HTMLCanvasElement | null = null;
  private baseFor: MapLayout | null = null;
  private baseTheme = '';
  private dragging = false;

  constructor() {
    afterNextRender(() => {
      const mq = matchMedia('(min-width: 768px)');
      const sync = (): void => this.wide.set(mq.matches);
      sync();
      mq.addEventListener('change', sync);
      this.destroyRef.onDestroy(() => mq.removeEventListener('change', sync));
    });
    effect(() => {
      // Redraw whenever anything drawn changes; the canvas exists only while open.
      this.layout(); this.view(); this.trail(); this.theme.effective(); this.showOverview();
      const cv = this.canvas()?.nativeElement;
      if (cv) requestAnimationFrame(() => this.draw(cv));
    });
  }

  protected setOpen(v: boolean): void {
    this.open.set(v);
    try { localStorage.setItem(STORE_KEY, v ? '1' : '0'); } catch { /* storage blocked: the default stands */ }
  }

  protected icon(kind?: GraphKind): string {
    return kind ? GRAPH_KIND_META[kind]?.icon ?? 'circle' : 'circle';
  }

  // --- overview ----------------------------------------------------------

  private scale(l: MapLayout): { s: number; ox: number; oy: number } {
    const s = Math.min(W / l.width, H / l.height);
    return { s, ox: (W - l.width * s) / 2, oy: (H - l.height * s) / 2 };
  }

  private draw(cv: HTMLCanvasElement): void {
    const l = this.layout();
    const m = this.map();
    const ctx = cv.getContext('2d');
    if (!ctx) return;
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    if (cv.width !== W * dpr) { cv.width = W * dpr; cv.height = H * dpr; }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, W, H);
    if (!l || !m) return;
    const cs = getComputedStyle(this.host().nativeElement);
    const v = (n: string): string => cs.getPropertyValue(n).trim() || cs.color;
    const themeKey = this.theme.effective();
    if (!this.base || this.baseFor !== l || this.baseTheme !== themeKey) {
      this.base = this.drawBase(l, m, dpr, v);
      this.baseFor = l;
      this.baseTheme = themeKey;
    }
    ctx.drawImage(this.base, 0, 0, W, H);
    const { s, ox, oy } = this.scale(l);
    const accent = v('--accent');

    // The trail: focused nodes the map holds, joined in order.
    const pts: [number, number][] = [];
    const index = new Map<string, number>();
    m.nodes.forEach((n, i) => index.set(n.key, i));
    for (const step of this.trail()) {
      const i = index.get(step.key);
      const c = i !== undefined ? l.circles[l.nodeCircle[i]] : undefined;
      if (c) pts.push([ox + c.x * s, oy + c.y * s]);
    }
    ctx.strokeStyle = accent;
    ctx.fillStyle = accent;
    if (pts.length > 1) {
      ctx.lineWidth = 1.25;
      ctx.globalAlpha = 0.8;
      ctx.beginPath();
      pts.forEach(([x, y], i) => (i ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      ctx.stroke();
    }
    ctx.globalAlpha = 1;
    pts.forEach(([x, y], i) => {
      ctx.beginPath();
      ctx.arc(x, y, i === pts.length - 1 ? 3.5 : 2.2, 0, Math.PI * 2);
      ctx.fill();
    });

    // The viewport.
    const vw = this.view();
    if (vw && vw.k > 0) {
      const x0 = ox + (-vw.x / vw.k) * s;
      const y0 = oy + (-vw.y / vw.k) * s;
      const w = (vw.w / vw.k) * s;
      const h = (vw.h / vw.k) * s;
      ctx.strokeStyle = v('--text-primary');
      ctx.lineWidth = 1.25;
      ctx.globalAlpha = 0.9;
      // Never smaller than a few px, or a deep zoom loses the rectangle.
      const mw = Math.max(4, w);
      const mh = Math.max(4, h);
      ctx.strokeRect(x0 + (w - mw) / 2, y0 + (h - mh) / 2, mw, mh);
      ctx.globalAlpha = 1;
    }
  }

  private drawBase(l: MapLayout, m: GraphMap, dpr: number, v: (n: string) => string): HTMLCanvasElement {
    const c = document.createElement('canvas');
    c.width = W * dpr;
    c.height = H * dpr;
    const ctx = c.getContext('2d')!;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const { s, ox, oy } = this.scale(l);
    const tones: Record<string, string> = {};
    for (const k of GRAPH_KINDS) tones[k] = v(`--graph-node-${k}`);
    // Top clusters and one level inside: enough to recognise the shape.
    const draw = (id: number, depth: number): void => {
      const cc = l.circles[id];
      const r = cc.r * s;
      if (r < 0.8) return;
      ctx.beginPath();
      ctx.arc(ox + cc.x * s, oy + cc.y * s, r, 0, Math.PI * 2);
      const tone = cc.kind === 'node' ? tones[m.nodes[cc.ref].kind] : tones[clusterTone(m.clusters[cc.ref].kind)];
      ctx.globalAlpha = cc.kind === 'node' ? 0.7 : depth === 0 ? 0.12 : 0.22;
      ctx.fillStyle = tone ?? tones['task'];
      ctx.fill();
      if (cc.kind === 'cluster' && depth < 1) for (const ch of cc.children) draw(ch, depth + 1);
    };
    for (const r of l.roots) {
      const rc = l.circles[r];
      // A flat `all` root is just a frame: draw what it holds instead.
      if (rc.kind === 'cluster' && m.clusters[rc.ref].kind === 'all') {
        for (const ch of rc.children) draw(ch, 1);
      } else draw(r, 0);
    }
    ctx.globalAlpha = 1;
    return c;
  }

  // --- pan by click / drag ----------------------------------------------

  private toLayout(ev: PointerEvent): { x: number; y: number } | null {
    const l = this.layout();
    const cv = this.canvas()?.nativeElement;
    if (!l || !cv) return null;
    const r = cv.getBoundingClientRect();
    const { s, ox, oy } = this.scale(l);
    return { x: (ev.clientX - r.left - ox) / s, y: (ev.clientY - r.top - oy) / s };
  }

  protected onDown(ev: PointerEvent): void {
    this.dragging = true;
    (ev.target as Element).setPointerCapture?.(ev.pointerId);
    const p = this.toLayout(ev);
    if (p) this.pan.emit(p);
  }

  protected onDrag(ev: PointerEvent): void {
    if (!this.dragging) return;
    const p = this.toLayout(ev);
    if (p) this.pan.emit(p);
  }

  protected onUp(ev: PointerEvent): void {
    this.dragging = false;
    (ev.target as Element).releasePointerCapture?.(ev.pointerId);
  }
}

/** Open unless the reader closed it on this device; closed by default on a phone. */
function readOpen(): boolean {
  try {
    const v = localStorage.getItem(STORE_KEY);
    if (v === '1') return true;
    if (v === '0') return false;
  } catch { /* storage blocked */ }
  return typeof matchMedia === 'undefined' || matchMedia('(min-width: 768px)').matches;
}
