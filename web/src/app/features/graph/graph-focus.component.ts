import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, afterNextRender, computed, effect, inject, input, output, signal, untracked, viewChild
} from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { GRAPH_KIND_META, GraphKind, GraphNeighborhood } from '../../shared/models';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { FocusRow, NARROW, focusLayout } from './focus-layout';

/**
 * Focus mode: one node and its neighbourhood, drawn over the map rather
 * than instead of it — the map stays mounted underneath, dimmed by this
 * panel's translucent surface, so leaving focus lands exactly where the
 * reader was. The geometry is focus-layout.ts (neighbours listed by kind,
 * either side of the node); this component only paints it as SVG, so every
 * colour is a token and each row is a focusable button.
 */
@Component({
  selector: 'op-graph-focus',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, IconComponent],
  template: `
    <div class="gf">
      <div class="gf__bar">
        <button type="button" class="gf__back" (click)="back.emit()">
          <ds-icon name="arrow_back" [size]="18" />
          <span>{{ backLabel() ? ('graph.focus.backTo' | translate: { name: backLabel() }) : ('graph.focus.backToMap' | translate) }}</span>
        </button>
        <div class="gf__actions">
          <ng-content />
        </div>
      </div>
      <div class="gf__scroll" #scroll>
        @if (loading() && !layout().center) {
          <div class="gf__note">{{ 'common.loading' | translate }}</div>
        }
        @if (layout(); as l) {
          @if (l.center; as c) {
            <svg class="gf__svg" [attr.width]="l.width" [attr.height]="l.height" [attr.viewBox]="'0 0 ' + l.width + ' ' + l.height"
                 role="group" [attr.aria-label]="'graph.focus.aria' | translate: { name: c.name }">
              <g class="gf__in">
                @for (r of l.rows; track r.key + ':' + r.depth) {
                  <path [attr.d]="curve(r)" [class]="'gf__edge gf__edge--' + r.tone" [class.gf__edge--far]="r.depth === 2"
                        [class.gf__edge--lit]="hot() === r.key" [class.gf__edge--local]="r.local" />
                }
                @for (h of l.headers; track h.id) {
                  <g class="gf__head" [attr.transform]="'translate(' + h.x + ',' + h.y + ')'">
                    <circle r="4" [class]="'gf__dot--' + h.kind" />
                    <text [attr.x]="h.anchor === 'end' ? -10 : 10" [attr.text-anchor]="h.anchor" dy="0.35em">
                      {{ kindLabel(h.kind) | translate }} · {{ h.count }}
                    </text>
                  </g>
                }
                @for (r of l.rows; track r.key + ':' + r.depth) {
                  <g class="gf__row" [class.gf__row--far]="r.depth === 2" [class.gf__row--hot]="hot() === r.key"
                     tabindex="0" role="button" [attr.aria-label]="r.name"
                     (click)="pick.emit(r.key)" (keydown.enter)="pick.emit(r.key)" (keydown.space)="$event.preventDefault(); pick.emit(r.key)"
                     (pointerenter)="hot.set(r.key)" (pointerleave)="hot.set('')" (focus)="hot.set(r.key)" (blur)="hot.set('')">
                    <!-- The hit area: the dot and its whole label. -->
                    <rect class="gf__hit" [attr.x]="hitX(r)" [attr.y]="r.y - 16" [attr.width]="hitW(r)" height="32" rx="4" />
                    <circle [attr.cx]="r.x" [attr.cy]="r.y" [attr.r]="r.depth === 2 ? 3.5 : 5" [class]="'gf__dot--' + r.kind" />
                    <text [attr.x]="r.labelX" [attr.y]="r.y" [attr.text-anchor]="r.anchor" dy="0.35em">{{ r.label }}</text>
                    <title>{{ r.name }}{{ r.extra ? ' · ' + r.extra : '' }}{{ r.cls ? ' · ' + (classLabel(r.cls) | translate) : '' }}</title>
                  </g>
                }
                @for (mo of l.mores; track mo.id) {
                  <g class="gf__more" tabindex="0" role="button" (click)="expand(mo.id)" (keydown.enter)="expand(mo.id)"
                     (keydown.space)="$event.preventDefault(); expand(mo.id)">
                    <rect class="gf__hit" [attr.x]="mo.anchor === 'end' ? mo.x - 96 : mo.x" [attr.y]="mo.y - 16" width="96" height="32" />
                    <text [attr.x]="mo.x" [attr.y]="mo.y" [attr.text-anchor]="mo.anchor" dy="0.35em">{{ 'graph.focus.more' | translate: { n: mo.n } }}</text>
                  </g>
                }
                <g class="gf__center" tabindex="0" role="button" [attr.aria-label]="'graph.focus.openCard' | translate"
                   (click)="card.emit()" (keydown.enter)="card.emit()" (keydown.space)="$event.preventDefault(); card.emit()">
                  <circle class="gf__target" [attr.cx]="c.x" [attr.cy]="c.y" r="18" />
                  <circle [attr.cx]="c.x" [attr.cy]="c.y" r="13" [class]="'gf__dot--' + c.kind" />
                  @if (l.narrow) {
                    <text [attr.x]="c.x + 22" [attr.y]="c.labelY" dy="0.35em">{{ c.label }}</text>
                  } @else {
                    <text [attr.x]="c.x" [attr.y]="c.labelY" text-anchor="middle" dy="0.35em">{{ c.label }}</text>
                  }
                  <title>{{ c.name }}</title>
                </g>
              </g>
            </svg>
            @if (tall()) {
              <!-- Room to scroll the last rows out from under the corner trail. -->
              <div class="gf__spacer"></div>
            }
          }
        }
        @if (truncated()) {
          <div class="gf__trunc">{{ 'graph.canvas.truncated' | translate }}</div>
        }
      </div>
    </div>
  `,
  styles: [`
    :host { position: absolute; inset: 0; z-index: 2; display: block; }
    /* Translucent: the map shows through, dimmed — that is the "you are
       still on the map" cue. */
    .gf { position: absolute; inset: 0; display: flex; flex-direction: column; border-radius: var(--radius-md, 8px);
          background: color-mix(in srgb, var(--surface-sunken) 95%, transparent); }
    .gf__bar { display: flex; align-items: center; justify-content: space-between; gap: .5rem; padding: .5rem .5rem 0; flex-wrap: wrap; }
    .gf__back { display: inline-flex; align-items: center; gap: .35rem; min-height: 2.5rem; max-width: 100%; padding: 0 .75rem 0 .5rem; border: 0;
                border-radius: var(--radius-sm, 4px); background: var(--surface-raised); box-shadow: var(--shadow-card); color: var(--text-primary);
                font: inherit; font-size: .85rem; font-weight: 500; cursor: pointer; }
    .gf__back span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 22rem; }
    .gf__back:hover { color: var(--accent); }
    .gf__actions { display: flex; align-items: center; gap: .35rem; flex-wrap: wrap; }
    .gf__scroll { position: relative; flex: 1; min-height: 0; overflow-y: auto; scrollbar-gutter: stable; }
    .gf__svg { display: block; width: 100%; }
    .gf__spacer { height: 12rem; }
    .gf__note { position: absolute; inset: 0; display: grid; place-items: center; color: var(--text-muted); }
    .gf__trunc { position: sticky; left: .5rem; bottom: .5rem; display: inline-block; margin: 0 0 .5rem .5rem; padding: .25rem .5rem;
                 border-radius: var(--radius-sm, 4px); background: var(--surface-raised); color: var(--text-muted); font-size: .75rem; box-shadow: var(--shadow-card); }
    .gf__in { animation: gf-in var(--motion-base, 200ms) var(--motion-ease, ease-out); transform-origin: center; }
    @keyframes gf-in { from { opacity: 0; transform: scale(.97); } to { opacity: 1; transform: none; } }
    @media (prefers-reduced-motion: reduce) { .gf__in { animation: none; } }

    .gf__edge { fill: none; stroke: var(--graph-edge-structure); stroke-width: 1.2; stroke-opacity: .55; }
    .gf__edge--describes { stroke: var(--graph-edge-describes); }
    .gf__edge--tool { stroke: var(--graph-edge-tool); }
    .gf__edge--concerns { stroke: var(--graph-edge-concerns); stroke-dasharray: 5 4; }
    .gf__edge--wrong { stroke: var(--graph-edge-wrong); stroke-dasharray: 2 4; }
    .gf__edge--req { stroke: var(--graph-edge-req); }
    .gf__edge--concept { stroke: var(--graph-edge-concept); stroke-dasharray: 6 3; }
    .gf__edge--direction { stroke: var(--graph-edge-direction); }
    .gf__edge--defect { stroke: var(--graph-node-defect); stroke-dasharray: 1 3; }
    .gf__edge--far { stroke-opacity: .35; stroke-width: 1; }
    .gf__edge--local { stroke-opacity: .9; }
    .gf__edge--lit { stroke-opacity: 1; stroke-width: 2.4; }

    .gf__head text { font: 600 11px/1 var(--font-sans); fill: var(--text-muted); text-transform: uppercase; letter-spacing: .04em; }
    .gf__row { cursor: pointer; outline: none; }
    .gf__row text { font: 500 12px/1 var(--font-sans); fill: var(--text-secondary); }
    .gf__row--far text { font-size: 11px; fill: var(--text-muted); }
    .gf__hit { fill: transparent; }
    .gf__row:hover .gf__hit, .gf__row--hot .gf__hit { fill: var(--surface-raised); }
    .gf__row:focus-visible .gf__hit { fill: var(--surface-raised); stroke: var(--accent); stroke-width: 1.5; }
    .gf__row--hot text { fill: var(--text-primary); }
    .gf__row circle { stroke: var(--surface-raised); stroke-width: 1.5; }
    .gf__more { cursor: pointer; outline: none; }
    .gf__more text { font: 600 12px/1 var(--font-sans); fill: var(--accent); }
    .gf__more:hover text, .gf__more:focus-visible text { text-decoration: underline; }
    .gf__center { cursor: pointer; outline: none; }
    .gf__center .gf__target { fill: transparent; }
    .gf__center circle:not(.gf__target) { stroke: var(--accent); stroke-width: 3; }
    .gf__center:focus-visible circle:not(.gf__target) { stroke-width: 5; }
    .gf__center text { font: 600 14px/1 var(--font-display); fill: var(--text-primary);
                       paint-order: stroke; stroke: var(--surface-sunken); stroke-width: 4px; }

    .gf__dot--process { fill: var(--graph-node-process); }
    .gf__dot--subprocess { fill: var(--graph-node-subprocess); }
    .gf__dot--task { fill: var(--graph-node-task); }
    .gf__dot--position { fill: var(--graph-node-position); }
    .gf__dot--employee { fill: var(--graph-node-employee); }
    .gf__dot--document { fill: var(--graph-node-document); }
    .gf__dot--concept { fill: var(--graph-node-concept); }
    .gf__dot--direction { fill: var(--graph-node-direction); }
    .gf__dot--defect { fill: var(--graph-node-defect); }
  `],
})
export class GraphFocusComponent {
  readonly neighborhood = input<GraphNeighborhood | null>(null);
  readonly loading = input(false);
  /** Where "back" goes: the previous node's name, or empty for the map. */
  readonly backLabel = input('');
  readonly pick = output<string>();
  readonly card = output<void>();
  readonly back = output<void>();

  private readonly scroll = viewChild.required<ElementRef<HTMLDivElement>>('scroll');
  private readonly destroyRef = inject(DestroyRef);

  private readonly size = signal({ w: 800, h: 480 });
  private readonly expanded = signal<ReadonlySet<string>>(new Set());
  protected readonly hot = signal('');

  protected readonly layout = computed(() => {
    const { w, h } = this.size();
    return focusLayout(this.neighborhood(), {
      width: w, height: h, maxPerGroup: w < NARROW ? 6 : 12, expanded: this.expanded(),
    });
  });

  /** Lists longer than the lens on a wide screen: the corner trail would cover the last rows. */
  protected readonly tall = computed(() => {
    const l = this.layout();
    return !l.narrow && l.height > this.size().h;
  });

  protected readonly truncated = computed(() => !!this.neighborhood()?.truncated);

  constructor() {
    afterNextRender(() => {
      const el = this.scroll().nativeElement;
      const measure = (width: number, height: number): void => {
        this.size.set({ w: Math.max(280, Math.floor(width)), h: Math.max(240, Math.floor(height)) });
      };
      measure(el.clientWidth, el.clientHeight);
      const ro = new ResizeObserver(([{ contentRect }]) => measure(contentRect.width, contentRect.height));
      ro.observe(el);
      this.destroyRef.onDestroy(() => ro.disconnect());
    });
    // A new centre starts collapsed and at the top.
    effect(() => {
      this.neighborhood()?.center;
      untracked(() => {
        this.expanded.set(new Set());
        this.hot.set('');
        const el = this.scroll()?.nativeElement;
        if (el) el.scrollTop = 0;
      });
    });
  }

  protected expand(id: string): void {
    const next = new Set(this.expanded());
    next.add(id);
    this.expanded.set(next);
  }

  protected curve(r: FocusRow): string {
    if (r.curve === 'v') {
      // Drop from the parent, then turn into the row: a tree elbow.
      return `M${r.fromX},${r.fromY} C${r.fromX},${r.y} ${r.fromX},${r.y} ${r.x},${r.y}`;
    }
    const mx = (r.fromX + r.x) / 2;
    return `M${r.fromX},${r.fromY} C${mx},${r.fromY} ${mx},${r.y} ${r.x},${r.y}`;
  }

  /** The row's clickable band: dot plus label, in the label's direction. */
  protected hitX(r: FocusRow): number {
    const w = this.labelW(r);
    return r.anchor === 'end' ? r.labelX - w - 4 : r.x - 8;
  }

  protected hitW(r: FocusRow): number {
    return this.labelW(r) + Math.abs(r.labelX - r.x) + 12;
  }

  private labelW(r: FocusRow): number {
    return Array.from(r.label).length * 6.4;
  }

  protected kindLabel(k: GraphKind): string { return GRAPH_KIND_META[k]?.labelKey ?? k; }
  protected classLabel(c: string): string {
    return c === 'describes_media' ? 'graph.class.describesMedia' : 'graph.class.' + c;
  }
}
