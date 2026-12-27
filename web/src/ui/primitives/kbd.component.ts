import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * <ds-kbd> — a keyboard-key cap. Used wherever a shortcut is taught:
 * command-palette rows, tooltips, the "?" cheatsheet. One canonical
 * style so every hint reads the same (replaces the ad-hoc <kbd> styles
 * that grew in the shell and the palette).
 *
 *   <ds-kbd>⌘K</ds-kbd>  <ds-kbd>C</ds-kbd>  <ds-kbd>Esc</ds-kbd>
 */
@Component({
  selector: 'ds-kbd',
  standalone: true,
  template: `<kbd class="ds-kbd"><ng-content /></kbd>`,
  styles: [`
    .ds-kbd {
      display: inline-flex; align-items: center; justify-content: center;
      min-width: 1.25rem;
      padding: 0.0625rem 0.3125rem;
      font-family: var(--font-compact);
      font-size: 0.6875rem;
      color: var(--text-muted);
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-bottom-width: 2px;
      border-radius: var(--radius-sm);
      white-space: nowrap;
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class KbdComponent {}
