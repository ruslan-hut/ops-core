import { Component, Input, ViewEncapsulation } from '@angular/core';

/**
 * Small numeric/dot indicator. Use for unread counts, notification dots,
 * inline status markers. For text+colour combinations, prefer <ds-chip>.
 */
@Component({
  selector: 'ds-badge',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `<span [class]="classes"><ng-content></ng-content></span>`,
  styles: [`
    .ds-badge {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 18px;
      height: 18px;
      padding: 0 0.375rem;
      font-size: 0.6875rem;
      font-weight: 600;
      line-height: 1;
      border-radius: var(--radius-pill);
      background: var(--accent);
      color: var(--accent-fg);
    }
    .ds-badge--dot {
      width: 8px; min-width: 8px; height: 8px; padding: 0;
    }
    .ds-badge--neutral { background: var(--surface-sunken); color: var(--text-secondary); border: 1px solid var(--border-strong); }
    .ds-badge--danger  { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .ds-badge--success { background: var(--status-done-bg);    color: var(--status-done-fg); }
  `]
})
export class BadgeComponent {
  @Input() variant: 'accent' | 'neutral' | 'danger' | 'success' = 'accent';
  @Input() dot = false;

  protected get classes(): string {
    return ['ds-badge', `ds-badge--${this.variant}`, this.dot ? 'ds-badge--dot' : '']
      .filter(Boolean).join(' ');
  }
}
