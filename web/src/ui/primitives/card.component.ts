import { Component, Input, ViewEncapsulation } from '@angular/core';

export type DsCardPadding = 'none' | 'sm' | 'md' | 'lg';

/** Vertical rhythm between the card's own children. See `stack` below. */
export type DsCardStack = 'none' | 'sm' | 'md' | 'lg';

/**
 * A card.
 *
 * **Use `stack` for the internal layout — not a `display: flex` on the host.**
 * `<ds-card>` renders a wrapper div and projects into it, so a
 * `display: flex; gap: …` written against the host class lays out that single
 * wrapper and the gap between the projected children silently resolves to
 * zero. It looks like it works (the card still stacks, because block flow
 * does that anyway) and only the spacing goes missing, which is why it
 * survived review in four components at once. `stack` sets the layout on the
 * wrapper, where the children actually live.
 *
 * Properties that genuinely apply to the host — `height`, `transform`,
 * `transition`, `grid-area` — stay on the host class as before.
 */
@Component({
  selector: 'ds-card',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `<div [class]="classes"><ng-content></ng-content></div>`,
  styles: [`
    /* The host is a plain block; the wrapper below is the card. The wrapper
       fills the host so a card stretched by a grid/flex row draws to the full
       cell height instead of stopping at its own content — which is what made
       equal-height card rows come out ragged. Against an auto-height host the
       percentage resolves to auto, so a card in normal flow is unaffected.

       No border: the card is told apart from the page by its surface, and a
       border plus --shadow-1 drew that edge twice in dark, where the shadow
       scale is an inset hairline. --shadow-card is the lift that leaves the
       edge alone, and puts a hairline back at prefers-contrast: more. */
    ds-card { display: block; }
    .ds-card {
      height: 100%;
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-card);
      transition: box-shadow var(--motion-base) var(--motion-ease),
                  transform var(--motion-fast) var(--motion-ease),
                  background var(--motion-fast) var(--motion-ease);
    }
    .ds-card--interactive { cursor: pointer; }
    /* Out-of-play items shown among live ones (a completed project): the
       surface recedes, the text keeps its contrast. */
    .ds-card--muted { background: var(--surface-sunken); box-shadow: none; }
    .ds-card--interactive:hover {
      background: var(--surface-raised-hover);
      box-shadow: var(--shadow-card-hover);
      transform: translateY(-1px);
    }
    .ds-card--p-sm { padding: 0.75rem; }
    .ds-card--p-md { padding: 1rem; }
    .ds-card--p-lg { padding: 1.25rem; }

    /* Internal stack. The gap scale matches the padding scale so a
       card padded "lg" and stacked "lg" reads as one rhythm. */
    .ds-card--stack-sm,
    .ds-card--stack-md,
    .ds-card--stack-lg { display: flex; flex-direction: column; }
    .ds-card--stack-sm { gap: 0.5rem; }
    .ds-card--stack-md { gap: 0.75rem; }
    .ds-card--stack-lg { gap: 1.25rem; }

    .ds-card__header {
      padding: 0.875rem 1rem;
      border-bottom: 1px solid var(--border-subtle);
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 0.75rem;
    }
    .ds-card__body { padding: 1rem; }
    /* The footer changes surface, which is the separation — a rule on top
       of it said the same thing a second time. */
    .ds-card__footer {
      padding: 0.75rem 1rem;
      background: var(--surface-sunken);
    }
  `]
})
export class CardComponent {
  // Default 'sm' so a bare <ds-card> is padded; set padding="none" for
  // full-bleed content (tables, edge-to-edge lists) that pads its own rows.
  @Input() padding: DsCardPadding = 'sm';
  @Input() interactive = false;
  // Column layout + gap for the card's own children. Default 'none' keeps
  // plain block flow, so existing cards are untouched.
  @Input() stack: DsCardStack = 'none';
  @Input() muted = false;

  protected get classes(): string {
    return [
      'ds-card',
      this.padding !== 'none' ? `ds-card--p-${this.padding}` : '',
      this.stack !== 'none' ? `ds-card--stack-${this.stack}` : '',
      this.interactive ? 'ds-card--interactive' : '',
      this.muted ? 'ds-card--muted' : ''
    ].filter(Boolean).join(' ');
  }
}

@Component({
  selector: 'ds-card-header',
  standalone: true,
  template: `<div class="ds-card__header"><ng-content></ng-content></div>`
})
export class CardHeaderComponent {}

@Component({
  selector: 'ds-card-body',
  standalone: true,
  template: `<div class="ds-card__body"><ng-content></ng-content></div>`
})
export class CardBodyComponent {}

@Component({
  selector: 'ds-card-footer',
  standalone: true,
  template: `<div class="ds-card__footer"><ng-content></ng-content></div>`
})
export class CardFooterComponent {}
