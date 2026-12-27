import { Component, Input, ViewEncapsulation } from '@angular/core';

/**
 * Single icon source for the entire app — Material Symbols Outlined.
 * Never paste an emoji into a template; use <ds-icon name="..."> instead.
 *
 * The font itself is registered globally in typography.css (font-family
 * "Material Symbols Outlined"), so no Angular Material wiring is needed —
 * the glyph name as text content + the font's ligature table renders it.
 */
@Component({
  selector: 'ds-icon',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `<span
      class="ds-icon material-symbols-outlined"
      [style.font-size.px]="size"
      [style.--icon-fill]="fill ? 1 : 0"
      [attr.aria-hidden]="ariaLabel ? null : 'true'"
      [attr.aria-label]="ariaLabel"
    >{{ name }}</span>`,
  styles: [`
    .ds-icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      line-height: 1;
      vertical-align: middle;
      color: currentColor;
      user-select: none;
      font-variation-settings:
        "FILL" var(--icon-fill, 0),
        "wght" 400,
        "GRAD" 0,
        "opsz" 24;
      transition: font-variation-settings var(--motion-base) var(--motion-ease);
    }
  `]
})
export class IconComponent {
  @Input({ required: true }) name!: string;
  @Input() size: number = 20;
  @Input() fill = false;
  @Input() ariaLabel?: string;
}
