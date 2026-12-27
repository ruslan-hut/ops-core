import { Directive, ElementRef, HostListener, Input, OnDestroy, inject } from '@angular/core';

let nextId = 0;

/** The one tooltip on screen. Field help sits on a wrapper that can contain
 *  controls with tooltips of their own; without this rule the two would
 *  stack on top of each other. */
let active: TooltipDirective | null = null;

/** True while focusQuietly runs; focus() dispatches focusin synchronously. */
let quietFocus = false;

/**
 * Focuses `el` without showing its tooltip. For a field the app focuses by
 * itself when a dialog opens: nobody asked about it, and the label would cover
 * the dialog's header. Hovering still shows it.
 */
export function focusQuietly(el: HTMLElement): void {
  quietFocus = true;
  try {
    el.focus();
  } finally {
    quietFocus = false;
  }
}

/**
 * `[dsTooltip]` — a small floating label shown next to the host on hover or
 * keyboard focus. Its main job is telling people *why* a control is disabled,
 * which a greyed-out button alone never does.
 *
 * An empty / null text renders nothing, so a template can bind the reason
 * unconditionally: `[dsTooltip]="canSave() ? null : ('x.whyNot' | translate)"`.
 *
 * The label is appended to `<body>` with `position: fixed`, so it escapes
 * `overflow: hidden` parents (modals, drawers, cards). Styles live in
 * `ui/tooltip.css`.
 *
 * Note: a native `<button disabled>` swallows click/mousedown, but modern
 * browsers still dispatch pointer enter/leave on it, which is all this
 * needs. `<ds-button>` goes further and routes pointer events to its host
 * while it has a reason to show — see `disabledReason` there.
 */
@Directive({
  selector: '[dsTooltip]',
  standalone: true,
})
export class TooltipDirective implements OnDestroy {
  private readonly host = inject(ElementRef<HTMLElement>);
  private readonly id = `ds-tooltip-${++nextId}`;
  private tip: HTMLElement | null = null;
  private touchTimer: ReturnType<typeof setTimeout> | null = null;
  /** When a finger last went down on the host — see onFocus. */
  private lastTouchAt = 0;
  private showTimer: ReturnType<typeof setTimeout> | null = null;
  private _text: string | null = null;

  @Input('dsTooltip')
  set text(v: string | null | undefined) {
    this._text = v?.trim() ? v : null;
    if (!this._text) this.hide();
    else if (this.tip) this.tip.textContent = this._text;
  }
  get text(): string | null { return this._text; }

  /** Hover delay in ms before the label appears. 0 (the default) keeps the
   *  disabled-reason behaviour of showing at once; field help uses a short
   *  delay so sweeping the pointer across a form doesn't flash every hint. */
  @Input() dsTooltipDelay = 0;

  /** Where the label goes. 'top' (the default) flips below when there is no
   *  room; 'end' sits to the right of the host — for icon-only rails, where
   *  a label above would cover the neighbouring item. */
  @Input() dsTooltipPlacement: 'top' | 'end' = 'top';

  /** Set by a wrapping directive that can switch the label off as a whole
   *  (field help, when the user turned hints off). Checked on every show. */
  suppressed: () => boolean = () => false;

  @HostListener('pointerenter', ['$event'])
  protected onEnter(e: PointerEvent): void {
    if (e.pointerType === 'touch') return;
    if (this.dsTooltipDelay > 0) {
      this.clearShowTimer();
      this.showTimer = setTimeout(() => { this.showTimer = null; this.show(); }, this.dsTooltipDelay);
    } else {
      this.show();
    }
  }

  /* A tap ends with pointerup + pointerleave straight away, which used to
   * take the touch tooltip down the instant it appeared. While the touch
   * timer runs, that timer owns hiding. */
  @HostListener('pointerleave', ['$event'])
  protected onPointerLeave(e: PointerEvent): void {
    if (e.pointerType === 'touch' && this.touchTimer) return;
    this.hide();
  }

  @HostListener('focusout')
  protected onLeave(): void { this.hide(); }

  /* Focus shows the label for keyboard users. A tap that focuses a field
   * (field help on an input) is not that: the label stayed up for as long
   * as the phone keyboard did, covering the fields above. The tap's own
   * brief show (onDown) is all touch gets. */
  @HostListener('focusin')
  protected onFocus(): void {
    if (quietFocus || Date.now() - this.lastTouchAt < 1000) return;
    this.show();
  }

  /* Touch has no hover: a tap on the (disabled) control shows the reason
   * briefly instead. */
  @HostListener('pointerdown', ['$event'])
  protected onDown(e: PointerEvent): void {
    if (e.pointerType !== 'touch') return;
    this.lastTouchAt = Date.now();
    if (!this._text) return;
    this.show();
    if (this.touchTimer) clearTimeout(this.touchTimer);
    this.touchTimer = setTimeout(() => this.hide(), 2500);
  }

  ngOnDestroy(): void { this.hide(); }

  /* A fixed-position label left behind by a scroll points at nothing, and
   * Escape is the universal "get this out of my way". Neither stops the
   * event — a dialog's own Esc handling still runs. */
  private readonly onScroll = (): void => this.hide();
  private readonly onKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape') this.hide();
  };

  private clearShowTimer(): void {
    if (this.showTimer) { clearTimeout(this.showTimer); this.showTimer = null; }
  }

  private show(): void {
    if (!this._text || this.suppressed() || typeof document === 'undefined') return;
    if (active && active !== this) active.hide();
    active = this;
    if (!this.tip) {
      const tip = document.createElement('div');
      tip.className = 'ds-tooltip';
      tip.id = this.id;
      tip.setAttribute('role', 'tooltip');
      document.body.appendChild(tip);
      this.tip = tip;
      document.addEventListener('scroll', this.onScroll, true);
      document.addEventListener('keydown', this.onKeydown, true);
    }
    this.tip.textContent = this._text;
    this.host.nativeElement.setAttribute('aria-describedby', this.id);
    this.place();
  }

  private hide(): void {
    this.clearShowTimer();
    if (this.touchTimer) { clearTimeout(this.touchTimer); this.touchTimer = null; }
    if (active === this) active = null;
    if (!this.tip) return;
    document.removeEventListener('scroll', this.onScroll, true);
    document.removeEventListener('keydown', this.onKeydown, true);
    this.tip.remove();
    this.tip = null;
    this.host.nativeElement.removeAttribute('aria-describedby');
  }

  private place(): void {
    const tip = this.tip;
    if (!tip) return;
    const gap = 8;
    const margin = 8;
    const r = this.host.nativeElement.getBoundingClientRect();
    const t = tip.getBoundingClientRect();
    const vw = document.documentElement.clientWidth;

    if (this.dsTooltipPlacement === 'end') {
      const vh = document.documentElement.clientHeight;
      const top = Math.max(margin, Math.min(r.top + r.height / 2 - t.height / 2, vh - t.height - margin));
      tip.style.top = `${Math.round(top)}px`;
      tip.style.left = `${Math.round(r.right + gap)}px`;
      tip.classList.add('ds-tooltip--end');
      return;
    }

    // Prefer above; flip below when there is no room.
    let top = r.top - t.height - gap;
    let below = false;
    if (top < margin) { top = r.bottom + gap; below = true; }

    let left = r.left + r.width / 2 - t.width / 2;
    left = Math.max(margin, Math.min(left, vw - t.width - margin));

    tip.style.top = `${Math.round(top)}px`;
    tip.style.left = `${Math.round(left)}px`;
    tip.classList.toggle('ds-tooltip--below', below);
  }
}
