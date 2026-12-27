import { ChangeDetectionStrategy, Component, ViewEncapsulation, input, output } from '@angular/core';

import { IconComponent } from './icon.component';

/**
 * A pressable chip for "show what is hidden by default" — inactive
 * projects, closed tasks. One control for one idea across screens: the
 * eye icon follows the state, the count says how much is behind it.
 *
 *   <ds-toggle-chip [pressed]="showClosed()" [count]="closedCount()"
 *                   (pressedChange)="showClosed.set($event)">
 *     {{ 'projects.detail.showClosed' | translate }}
 *   </ds-toggle-chip>
 */
@Component({
  selector: 'ds-toggle-chip',
  imports: [IconComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button type="button" class="ds-toggle-chip"
            [class.ds-toggle-chip--on]="pressed()"
            [attr.aria-pressed]="pressed()"
            (click)="pressedChange.emit(!pressed())">
      <ds-icon [name]="pressed() ? 'visibility' : 'visibility_off'" [size]="14" />
      <ng-content></ng-content>
      @if (count() !== null) {
        <span class="ds-toggle-chip__count ds-tabular">{{ count() }}</span>
      }
    </button>
  `,
  styles: [`
    .ds-toggle-chip {
      display: inline-flex; align-items: center; gap: 0.375rem;
      min-height: 32px; padding: 0 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-pill);
      color: var(--text-secondary); font: inherit; font-size: 0.75rem;
      cursor: pointer; white-space: nowrap;
      text-transform: none; letter-spacing: normal;
      transition: background var(--motion-fast) var(--motion-ease),
                  border-color var(--motion-fast) var(--motion-ease);
    }
    .ds-toggle-chip:hover { background: var(--surface-sunken); }
    .ds-toggle-chip:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
    .ds-toggle-chip--on {
      background: var(--accent-soft); border-color: var(--accent); color: var(--accent);
    }
    .ds-toggle-chip__count { color: var(--text-muted); }
    .ds-toggle-chip--on .ds-toggle-chip__count { color: inherit; }
  `]
})
export class ToggleChipComponent {
  readonly pressed = input(false);
  readonly count = input<number | null>(null);
  readonly pressedChange = output<boolean>();
}
