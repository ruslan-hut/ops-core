import { Component, Input, ViewEncapsulation } from '@angular/core';

export type DsChipVariant = 'neutral' | 'status' | 'priority' | 'access' | 'accent';
export type DsChipSize = 'sm' | 'md';

/**
 * Status / priority / neutral chips. Variant + token together resolve the colour:
 *   <ds-chip variant="status"   token="in_progress">…</ds-chip>
 *   <ds-chip variant="priority" token="critical">…</ds-chip>
 *   <ds-chip variant="access"   token="restricted">…</ds-chip>
 *   <ds-chip variant="neutral">…</ds-chip>
 *
 * Token must match a key from --status-*, --priority-* or --access-* in tokens.css.
 * Underscores are normalised to hyphens (in_progress → in-progress) for CSS-var lookup.
 */
@Component({
  selector: 'ds-chip',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `<span [class]="classes" [style]="styleVars"><ng-content></ng-content></span>`,
  styles: [`
    .ds-chip {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      font-family: var(--font-compact);
      font-weight: 500;
      letter-spacing: 0.02em;
      border-radius: var(--radius-pill);
      border: 1px solid transparent;
      white-space: nowrap;
      background: var(--chip-bg, var(--surface-sunken));
      color: var(--chip-fg, var(--text-secondary));
      border-color: var(--chip-border, transparent);
    }
    .ds-chip--sm { font-size: 0.6875rem; padding: 0.0625rem 0.5rem; height: 18px; }
    .ds-chip--md { font-size: 0.75rem;   padding: 0.125rem 0.625rem; height: 22px; }
  `]
})
export class ChipComponent {
  @Input() variant: DsChipVariant = 'neutral';
  @Input() size: DsChipSize = 'sm';
  @Input() token?: string;

  protected get classes(): string {
    return ['ds-chip', `ds-chip--${this.size}`].join(' ');
  }

  protected get styleVars(): Record<string, string> {
    if (!this.token) return {};
    const t = this.token.replace(/_/g, '-');
    const family = this.variant === 'priority' || this.variant === 'access' ? this.variant : 'status';
    return {
      '--chip-bg': `var(--${family}-${t}-bg)`,
      '--chip-fg': `var(--${family}-${t}-fg)`,
      '--chip-border': family === 'priority' ? 'transparent' : `var(--${family}-${t}-border)`
    };
  }
}
