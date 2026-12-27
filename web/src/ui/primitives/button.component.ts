import { Component, Input, OnChanges, ViewEncapsulation, inject } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { TooltipDirective } from './tooltip.directive';

export type DsButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'link';
/** `icon` is a square icon-only button and `toolbar` its text neighbour:
 *  both 32px from 768px and 40px on a phone (R9), the height of the
 *  filter toggle they sit beside. */
export type DsButtonSize = 'sm' | 'md' | 'lg' | 'icon' | 'toolbar';
export type DsButtonType = 'button' | 'submit' | 'reset';

@Component({
  selector: 'ds-button',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  imports: [NgTemplateOutlet],
  hostDirectives: [TooltipDirective],
  host: {
    '[class.ds-btn-host--explain]': 'explaining',
    '[class.ds-btn-host--block]': 'explaining && block',
  },
  template: `
    <ng-template #inner>
      <ng-content select="[ds-button-leading]"></ng-content>
      <span class="ds-btn__label"><ng-content></ng-content></span>
      <ng-content select="[ds-button-trailing]"></ng-content>
    </ng-template>
    @if (href && !disabled) {
      <a
        [href]="href"
        target="_blank"
        rel="noopener noreferrer"
        [class]="classes"
        [attr.aria-label]="ariaLabel || null"
      ><ng-container *ngTemplateOutlet="inner" /></a>
    } @else {
      <button
        [type]="type"
        [disabled]="disabled || loading"
        [class]="classes"
        [attr.aria-busy]="loading || null"
        [attr.aria-label]="ariaLabel || null"
        [attr.aria-expanded]="ariaExpanded ?? null"
        [attr.tabindex]="tabStop ? null : -1"
      ><ng-container *ngTemplateOutlet="inner" /></button>
    }
  `,
  styles: [`
    .ds-btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 0.5rem;
      font-family: var(--font-compact);
      font-weight: 500;
      letter-spacing: 0;
      border-radius: var(--radius-md);
      border: 1px solid transparent;
      cursor: pointer;
      white-space: nowrap;
      transition:
        background var(--motion-fast) var(--motion-ease),
        border-color var(--motion-fast) var(--motion-ease),
        color var(--motion-fast) var(--motion-ease),
        transform var(--motion-fast) var(--motion-ease);
    }
    .ds-btn:active:not(:disabled) { transform: translateY(0.5px); }
    a.ds-btn:not(.ds-btn--link) { text-decoration: none; }
    .ds-btn:disabled { opacity: 0.5; cursor: not-allowed; }

    /* Loading reads differently from disabled: a spinner in front of the
     * label, in place of a leading icon. */
    .ds-btn--loading { cursor: progress; }
    .ds-btn--loading::before {
      content: '';
      flex: none;
      width: 0.875em; height: 0.875em;
      border: 2px solid currentColor;
      border-right-color: transparent;
      border-radius: 50%;
      animation: ds-btn-spin 700ms linear infinite;
    }
    @keyframes ds-btn-spin { to { transform: rotate(360deg); } }
    /* The spinner takes the leading icon's place rather than standing beside it. */
    .ds-btn--loading > [ds-button-leading] { display: none; }

    /* Disabled with a reason: the host takes the pointer so the tooltip
     * fires reliably (a disabled <button> is flaky about pointer events). */
    .ds-btn-host--explain { display: inline-flex; cursor: not-allowed; }
    .ds-btn-host--explain.ds-btn-host--block { display: flex; }
    .ds-btn-host--explain > .ds-btn { pointer-events: none; }

    .ds-btn--sm { height: 28px; padding: 0 0.625rem; font-size: 0.8125rem; }
    .ds-btn--md { height: 36px; padding: 0 0.875rem; font-size: 0.875rem; }
    .ds-btn--lg { height: 44px; padding: 0 1.125rem; font-size: 0.9375rem; }
    .ds-btn--toolbar { height: 40px; padding: 0 0.75rem; font-size: 0.8125rem; }
    .ds-btn--icon { width: 40px; height: 40px; padding: 0; }
    @media (min-width: 768px) {
      .ds-btn--toolbar { height: 32px; }
      .ds-btn--icon { width: 32px; height: 32px; }
    }
    .ds-btn--block { width: 100%; }

    /* Primary — solid accent */
    .ds-btn--primary {
      background: var(--accent);
      color: var(--accent-fg);
      border-color: var(--accent);
    }
    .ds-btn--primary:hover:not(:disabled) {
      background: var(--accent-hover);
      border-color: var(--accent-hover);
    }

    /* Secondary — outlined */
    .ds-btn--secondary {
      background: var(--surface-raised);
      color: var(--text-primary);
      border-color: var(--border-strong);
    }
    .ds-btn--secondary:hover:not(:disabled) {
      background: var(--surface-sunken);
      border-color: var(--text-secondary);
    }

    /* Ghost — flat, hover-only background */
    .ds-btn--ghost {
      background: transparent;
      color: var(--text-secondary);
    }
    .ds-btn--ghost:hover:not(:disabled) {
      background: var(--surface-sunken);
      color: var(--text-primary);
    }

    /* Danger */
    .ds-btn--danger {
      background: transparent;
      color: var(--status-blocked-fg);
      border-color: var(--status-blocked-border);
    }
    .ds-btn--danger:hover:not(:disabled) {
      background: var(--status-blocked-bg);
    }

    /* Link */
    .ds-btn--link {
      background: transparent;
      color: var(--accent);
      padding: 0;
      height: auto;
      border: none;
      text-decoration: underline;
      text-underline-offset: 2px;
    }
    .ds-btn--link:hover:not(:disabled) { color: var(--accent-hover); }
  `]
})
export class ButtonComponent implements OnChanges {
  private readonly tooltip = inject(TooltipDirective, { self: true });

  @Input() variant: DsButtonVariant = 'primary';
  @Input() size: DsButtonSize = 'md';
  @Input() type: DsButtonType = 'button';
  @Input() disabled = false;
  @Input() loading = false;
  @Input() block = false;
  /** Short explanation shown on hover/focus while the button is disabled
   *  (not while it is merely loading). Ignored when enabled. */
  @Input() disabledReason: string | null | undefined = null;
  /** Accessible name for the inner <button>. Required for icon-only
   *  buttons — `[attr.aria-label]` on <ds-button> lands on the host, which
   *  is not the focusable element, so a screen reader never hears it. */
  @Input() ariaLabel: string | null | undefined = null;
  /** aria-expanded for the inner <button> of a disclosure toggle; null
   *  leaves it off. Same reason as ariaLabel: the host isn't focusable. */
  @Input() ariaExpanded: boolean | null | undefined = null;
  /** False takes the inner <button> out of the Tab order, for a host that
   *  moves focus among many of its own rows or cards with the arrows. */
  @Input() tabStop = true;
  /** External URL. Renders an <a> that opens in a new tab instead of a
   *  <button>, styled identically — for "open in Telegram"-style actions
   *  that leave the app. In-app navigation keeps using routerLink. */
  @Input() href: string | null | undefined = null;

  protected get explaining(): boolean {
    return this.disabled && !this.loading && !!this.disabledReason?.trim();
  }

  ngOnChanges(): void {
    this.tooltip.text = this.explaining ? this.disabledReason : null;
  }

  protected get classes(): string {
    return ['ds-btn', `ds-btn--${this.variant}`, `ds-btn--${this.size}`, this.block ? 'ds-btn--block' : '', this.loading ? 'ds-btn--loading' : '']
      .filter(Boolean).join(' ');
  }
}
