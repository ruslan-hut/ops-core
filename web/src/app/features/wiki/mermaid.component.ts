import {
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  signal,
  viewChild
} from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ThemeService } from '../../core/theme.service';
import { copyText } from '../../shared/clipboard';

let uid = 0;

const ZOOM_MIN = 0.25;
const ZOOM_MAX = 5;
const ZOOM_STEP = 1.25;
const WHEEL_STEP = 1.15;

/**
 * Renders mermaid diagram source into an inline SVG. The mermaid library
 * (~500 kB) is lazy-loaded on first use so it never lands in the initial
 * bundle. Re-renders when the theme flips — colours come from the design
 * tokens at render time, so both themes match the app. On any render
 * error the raw source is shown instead (same fallback the reader used
 * before charts existed).
 *
 * Wide process charts shrink to unreadable size when squeezed into the
 * article column, so the viewer carries its own controls: zoom in/out
 * (buttons or ctrl/cmd + wheel, anchored on the cursor), a percentage
 * readout that snaps back to fit-to-width, drag-to-pan once the chart
 * overflows, double-click to flip between fit and 100%, and a
 * full-screen overlay for reading a large chart edge to edge (Escape
 * closes it). Zoom is a plain width override on the SVG — vectors stay
 * crisp at any scale.
 */
@Component({
  selector: 'op-mermaid',
  standalone: true,
  imports: [TranslateModule, ButtonComponent, IconComponent],
  template: `
    @if (failed()) {
      <pre class="mmd__fallback">{{ source() }}</pre>
    }
    <div class="mmd" [class.mmd--full]="full()" [hidden]="failed()">
      @if (!failed()) {
        <div class="mmd__bar">
          <ds-button variant="ghost" size="sm"
                     [title]="'wiki.docs.diagram.zoomOut' | translate"
                     [ariaLabel]="'wiki.docs.diagram.zoomOut' | translate"
                     (click)="zoomBy(1 / step)">
            <ds-icon ds-button-leading name="zoom_out" [size]="16" />
          </ds-button>
          <ds-button variant="ghost" size="sm" class="mmd__pct"
                     [title]="'wiki.docs.diagram.fit' | translate"
                     [ariaLabel]="'wiki.docs.diagram.fit' | translate"
                     (click)="fit()">
            <span class="ds-tabular">{{ pct() }}%</span>
          </ds-button>
          <ds-button variant="ghost" size="sm"
                     [title]="'wiki.docs.diagram.zoomIn' | translate"
                     [ariaLabel]="'wiki.docs.diagram.zoomIn' | translate"
                     (click)="zoomBy(step)">
            <ds-icon ds-button-leading name="zoom_in" [size]="16" />
          </ds-button>
          <ds-button variant="ghost" size="sm"
                     [title]="'wiki.docs.diagram.viewSource' | translate"
                     [ariaLabel]="'wiki.docs.diagram.viewSource' | translate"
                     [attr.aria-pressed]="showSource()"
                     (click)="showSource.set(!showSource())">
            <ds-icon ds-button-leading [name]="showSource() ? 'code_off' : 'code'" [size]="16" />
          </ds-button>
          <ds-button variant="ghost" size="sm"
                     [title]="(full() ? 'wiki.docs.diagram.exitFull' : 'wiki.docs.diagram.expand') | translate"
                     [ariaLabel]="(full() ? 'wiki.docs.diagram.exitFull' : 'wiki.docs.diagram.expand') | translate"
                     (click)="toggleFull()">
            <ds-icon ds-button-leading [name]="full() ? 'fullscreen_exit' : 'fullscreen'" [size]="16" />
          </ds-button>
        </div>
      }
      <div class="mmd__viewport" #viewport
           [class.mmd__viewport--panning]="panning()"
           (wheel)="onWheel($event)"
           (pointerdown)="onPointerDown($event)"
           (pointermove)="onPointerMove($event)"
           (pointerup)="endPan($event)"
           (pointercancel)="endPan($event)"
           (dblclick)="onDblClick()">
        <div class="mmd__host" #host></div>
      </div>
      @if (showSource() && !failed()) {
        <div class="mmd__src">
          <div class="mmd__src-head">
            <ds-icon name="account_tree" [size]="16" />
            <span>{{ 'wiki.docs.diagram.source' | translate }}</span>
            <ds-button variant="ghost" size="sm" (click)="copySource()">
              <ds-icon ds-button-leading name="content_copy" [size]="16" />
              {{ 'wiki.docs.diagram.copy' | translate }}
            </ds-button>
          </div>
          <pre class="mmd__src-pre">{{ source() }}</pre>
        </div>
      }
    </div>
  `,
  styles: [`
    :host { display: block; }
    .mmd { position: relative; }
    .mmd__bar {
      position: absolute;
      top: 0.375rem;
      right: 0.375rem;
      z-index: 2;
      display: flex;
      align-items: center;
      gap: 1px;
      padding: 2px;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-1);
    }
    .mmd__pct span {
      display: inline-block;
      min-width: 2.75rem;
      text-align: center;
      font-size: 0.75rem;
      color: var(--text-secondary);
    }
    .mmd__viewport {
      overflow: auto;
      cursor: grab;
      /* Room for the toolbar so it never covers the chart's first row. */
      padding-top: 2.75rem;
    }
    .mmd__viewport--panning {
      cursor: grabbing;
      user-select: none;
    }
    .mmd__host svg {
      display: block;
      margin: 0 auto;
      max-width: 100%;
      height: auto;
    }
    .mmd--full {
      position: fixed;
      inset: 0;
      z-index: var(--z-modal);
      background: var(--surface-canvas);
      display: flex;
      flex-direction: column;
    }
    .mmd--full .mmd__bar {
      top: 0.75rem;
      right: 0.75rem;
    }
    .mmd--full .mmd__viewport {
      flex: 1;
      padding: 3.25rem 1rem 1rem;
    }
    .mmd__src {
      margin-top: 0.5rem;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
      overflow: hidden;
    }
    .mmd__src-head {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      padding: 0.375rem 0.375rem 0.375rem 0.75rem;
      border-bottom: 1px solid var(--border-subtle);
      color: var(--text-secondary);
      font-size: 0.8125rem;
      font-weight: 500;
    }
    .mmd__src-head span { flex: 1; }
    .mmd__src-pre {
      margin: 0;
      padding: 0.75rem 1rem;
      max-height: 20rem;
      overflow: auto;
      color: var(--text-secondary);
      font-size: 0.8125rem;
      line-height: 1.55;
      white-space: pre;
    }
    .mmd--full .mmd__src {
      margin: 0 1rem 1rem;
      flex-shrink: 0;
    }
    .mmd--full .mmd__src-pre { max-height: 30vh; }
    .mmd__fallback {
      margin: 0;
      padding: 0.875rem 1rem;
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      color: var(--text-secondary);
      font-size: 0.875rem;
      white-space: pre-wrap;
      line-height: 1.6;
    }
  `]
})
export class MermaidComponent {
  private readonly theme = inject(ThemeService);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly host = viewChild.required<ElementRef<HTMLDivElement>>('host');
  private readonly viewport = viewChild.required<ElementRef<HTMLDivElement>>('viewport');

  readonly source = input.required<string>();
  protected readonly failed = signal(false);

  protected readonly step = ZOOM_STEP;
  /** null = fit-to-width (the default); a number = explicit scale of the
   *  chart's natural size. */
  private readonly zoom = signal<number | null>(null);
  protected readonly full = signal(false);
  protected readonly panning = signal(false);
  protected readonly showSource = signal(false);

  private readonly naturalW = signal(0);
  private readonly containerW = signal(0);

  /** What fit-to-width currently resolves to — charts narrower than the
   *  column stay at natural size (fit never upscales). */
  private readonly fitScale = computed(() => {
    const nw = this.naturalW();
    const cw = this.containerW();
    return nw > 0 && cw > 0 ? Math.min(1, cw / nw) : 1;
  });
  private readonly effScale = computed(() => this.zoom() ?? this.fitScale());
  protected readonly pct = computed(() => Math.round(this.effScale() * 100));

  private pan: { x: number; y: number; left: number; top: number } | null = null;
  private readonly escListener = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && this.full()) this.toggleFull();
  };

  constructor() {
    effect((onCleanup) => {
      const src = this.source();
      const dark = this.theme.effective() === 'dark';
      const el = this.host().nativeElement;
      let cancelled = false;
      onCleanup(() => { cancelled = true; });
      this.render(src, dark, el, () => cancelled);
    });

    // Keep the SVG's width in sync with the zoom state, including right
    // after a theme-flip re-render replaces the element.
    effect(() => {
      this.zoom();
      this.naturalW();
      this.applyView();
    });

    effect((onCleanup) => {
      const vp = this.viewport().nativeElement;
      const ro = new ResizeObserver((entries) => {
        const w = entries[0]?.contentRect.width ?? 0;
        if (w > 0) this.containerW.set(w);
      });
      ro.observe(vp);
      onCleanup(() => ro.disconnect());
    });

    window.addEventListener('keydown', this.escListener);
    this.destroyRef.onDestroy(() => {
      window.removeEventListener('keydown', this.escListener);
      if (this.full()) document.body.style.overflow = '';
    });
  }

  protected fit(): void {
    this.zoom.set(null);
  }

  protected async copySource(): Promise<void> {
    if (await copyText(this.source())) {
      this.toast.success(this.translate.instant('wiki.docs.diagram.copied'));
    } else {
      this.toast.danger(this.translate.instant('wiki.docs.diagram.copyFailed'));
    }
  }

  protected zoomBy(factor: number, anchorX?: number, anchorY?: number): void {
    const vp = this.viewport().nativeElement;
    const rect = vp.getBoundingClientRect();
    const px = anchorX ?? rect.width / 2;
    const py = anchorY ?? rect.height / 2;
    const before = this.effScale();
    const after = Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, before * factor));
    if (after === before) return;
    const contentX = (vp.scrollLeft + px) / before;
    const contentY = (vp.scrollTop + py) / before;
    this.zoom.set(after);
    // Re-anchor after the width change lands so the point under the
    // cursor (or the viewport centre) stays put.
    requestAnimationFrame(() => {
      vp.scrollLeft = contentX * after - px;
      vp.scrollTop = contentY * after - py;
    });
  }

  protected toggleFull(): void {
    this.full.set(!this.full());
    document.body.style.overflow = this.full() ? 'hidden' : '';
  }

  protected onWheel(e: WheelEvent): void {
    if (!e.ctrlKey && !e.metaKey) return;
    e.preventDefault();
    const rect = this.viewport().nativeElement.getBoundingClientRect();
    this.zoomBy(e.deltaY < 0 ? WHEEL_STEP : 1 / WHEEL_STEP, e.clientX - rect.left, e.clientY - rect.top);
  }

  protected onDblClick(): void {
    this.zoom.set(this.zoom() === null ? 1 : null);
  }

  protected onPointerDown(e: PointerEvent): void {
    // Touch keeps the native scroll gesture; mouse/pen drag pans.
    if (e.pointerType === 'touch' || e.button !== 0) return;
    const vp = this.viewport().nativeElement;
    this.pan = { x: e.clientX, y: e.clientY, left: vp.scrollLeft, top: vp.scrollTop };
    this.panning.set(true);
    vp.setPointerCapture(e.pointerId);
  }

  protected onPointerMove(e: PointerEvent): void {
    if (!this.pan) return;
    const vp = this.viewport().nativeElement;
    vp.scrollLeft = this.pan.left - (e.clientX - this.pan.x);
    vp.scrollTop = this.pan.top - (e.clientY - this.pan.y);
  }

  protected endPan(e: PointerEvent): void {
    if (!this.pan) return;
    this.pan = null;
    this.panning.set(false);
    const vp = this.viewport().nativeElement;
    if (vp.hasPointerCapture(e.pointerId)) vp.releasePointerCapture(e.pointerId);
  }

  private applyView(): void {
    const svg = this.host().nativeElement.querySelector('svg');
    if (!svg) return;
    const z = this.zoom();
    if (z === null) {
      svg.style.maxWidth = '';
      svg.style.width = '';
    } else {
      svg.style.maxWidth = 'none';
      svg.style.width = `${this.naturalW() * z}px`;
      svg.style.height = 'auto';
    }
  }

  private async render(
    src: string,
    dark: boolean,
    el: HTMLDivElement,
    cancelled: () => boolean
  ): Promise<void> {
    try {
      const mermaid = (await import('mermaid')).default;
      const styles = getComputedStyle(document.documentElement);
      const token = (name: string, fallback: string) =>
        styles.getPropertyValue(name).trim() || fallback;
      mermaid.initialize({
        startOnLoad: false,
        securityLevel: 'strict',
        theme: 'base',
        fontFamily: token('--font-sans', 'system-ui, sans-serif'),
        themeVariables: {
          darkMode: dark,
          background: token('--surface-raised', dark ? '#1c1a17' : '#ffffff'),
          primaryColor: token('--surface-sunken', dark ? '#26231f' : '#f3f2ee'),
          primaryTextColor: token('--text-primary', dark ? '#f0eee9' : '#1a1814'),
          primaryBorderColor: token('--border-strong', dark ? '#4a463f' : '#cfccc4'),
          secondaryColor: token('--accent-soft', 'rgba(184, 84, 31, .1)'),
          lineColor: token('--text-muted', '#8a857c'),
          textColor: token('--text-primary', dark ? '#f0eee9' : '#1a1814')
        }
      });
      const { svg } = await mermaid.render(`op-mmd-${++uid}`, src);
      if (cancelled()) return;
      el.innerHTML = svg;
      const rendered = el.querySelector('svg');
      const vb = rendered?.viewBox?.baseVal;
      this.naturalW.set(vb && vb.width > 0 ? vb.width : rendered?.getBoundingClientRect().width ?? 0);
      this.applyView();
      this.failed.set(false);
    } catch {
      if (!cancelled()) this.failed.set(true);
    }
  }
}
