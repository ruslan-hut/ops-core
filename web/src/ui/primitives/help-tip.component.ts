import { Component, Input, ViewEncapsulation, inject } from '@angular/core';
import { IconComponent } from './icon.component';
import { TooltipDirective } from './tooltip.directive';
import { FieldHelpService } from './field-help.service';

/**
 * `<ds-help-tip />` — the small "info" mark next to a field name that tells
 * people an explanation is one hover away.
 *
 * Inside a `[dsFieldHelp]` wrapper leave `text` unset: the wrapper owns the
 * tooltip and the mark is only the visual cue. Standalone (a column header,
 * a filter caption) pass `text` and the mark carries the tooltip itself.
 */
@Component({
  selector: 'ds-help-tip',
  standalone: true,
  imports: [IconComponent, TooltipDirective],
  encapsulation: ViewEncapsulation.None,
  template: `@if (prefs.enabled()) {<span class="ds-help-tip" [dsTooltip]="text ?? null" [dsTooltipDelay]="text ? 150 : 0"
      [attr.tabindex]="text && focusable ? 0 : null" [attr.aria-label]="text || null"
      [attr.role]="text ? 'note' : null"><ds-icon name="info" [size]="size" /></span>}`,
  styles: [`
    ds-help-tip { display: inline-flex; vertical-align: middle; }
    .ds-help-tip {
      display: inline-flex;
      align-items: center;
      margin-inline-start: 0.25rem;
      color: var(--text-muted);
      cursor: help;
      border-radius: 999px;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .ds-has-help:hover .ds-help-tip,
    .ds-has-help:focus-within .ds-help-tip,
    .ds-help-tip:hover,
    .ds-help-tip:focus-visible { color: var(--accent); }
    .ds-help-tip:focus-visible { outline: 2px solid var(--accent-soft); outline-offset: 1px; }
  `]
})
export class HelpTipComponent {
  protected readonly prefs = inject(FieldHelpService);
  /** Only for standalone use — see the class comment. */
  @Input() text?: string | null;
  @Input() size = 14;
  /** Off for a mark inside an `aria-hidden` block (a visual column header
   *  that duplicates per-cell labels) — a focus stop there would announce
   *  nothing. Hover still works; the cells carry the keyboard path. */
  @Input() focusable = true;
}
