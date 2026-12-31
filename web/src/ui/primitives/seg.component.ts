import {
  ChangeDetectionStrategy, Component, ViewEncapsulation,
  computed, input, output
} from '@angular/core';
import { IconComponent } from './icon.component';

export interface DsSegOption<T = string> {
  value: T;
  label: string;
  icon?: string;
  ariaLabel?: string;
}

/**
 * Segmented radio-group control. Single source for the
 * theme / language / filter pickers used across the shell and
 * feature pages. Pre-styled with the surface-sunken track and a
 * raised pill for the active option — matches the original
 * shell__seg pattern.
 */
@Component({
  selector: 'ds-seg',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IconComponent],
  template: `
    <div class="ds-seg" [class.ds-seg--inline]="inline()"
         [class.ds-seg--icon-mobile]="iconOnly() === 'mobile'"
         [class.ds-seg--icon-tablet]="iconOnly() === 'tablet'"
         [class.ds-seg--icon-rest]="iconOnly() === 'mobile-rest'"
         role="radiogroup" [attr.aria-label]="ariaLabel() || null" (keydown)="onKeydown($event)">
      @for (o of options(); track o.value) {
        <button
          type="button"
          role="radio"
          [attr.aria-checked]="value() === o.value"
          [attr.tabindex]="$index === tabStop() ? 0 : -1"
          [attr.aria-label]="o.ariaLabel || (iconOnly() && o.icon ? o.label : null)"
          [attr.title]="iconOnly() === true && o.icon ? o.label : null"
          class="ds-seg__btn"
          [class.ds-seg__btn--active]="value() === o.value"
          (click)="value() === o.value ? null : change.emit(o.value)"
        >
          @if (o.icon) {
            <ds-icon [name]="o.icon" [size]="iconSize()" />
          }
          @if (iconOnly() !== true || !o.icon) {
            <span class="ds-seg__label">{{ o.label }}</span>
          }
        </button>
      }
    </div>
  `,
  styles: [`
    .ds-seg {
      display: grid;
      grid-template-columns: var(--seg-columns, repeat(auto-fit, minmax(0, 1fr)));
      gap: 0.25rem;
      padding: 0.1875rem;
      /* --seg-track lets a consumer sit the control on a page that is not the
         canvas (Marketing's warm page), the same way --seg-accent tints the
         active pill. Default keeps the sunken track everywhere else. */
      background: var(--seg-track, var(--surface-sunken));
      border-radius: var(--radius-md);
    }
    /* Content-sized track — buttons sit side by side instead of stretching
       to fill the row. Used by scope switchers (kanban / calendar). */
    .ds-seg--inline {
      display: inline-grid;
      grid-auto-flow: column;
      grid-template-columns: none;
      width: max-content;
      max-width: 100%;
    }
    /* min-width: 0 on the button and ellipsis on the label: in a narrow
       track (the 248px sidebar's settings panel) a long label used to push
       past its 1fr column and paint over its neighbour. */
    .ds-seg__btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 0.25rem;
      min-width: var(--seg-min-width, 0); min-height: var(--seg-height, auto);
      padding: 0.3125rem 0.5rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-sm);
      font: inherit;
      font-size: 0.75rem;
      color: var(--text-secondary);
      cursor: pointer;
      transition:
        background var(--motion-fast) var(--motion-ease),
        color var(--motion-fast) var(--motion-ease);
    }
    .ds-seg__btn:hover { color: var(--text-primary); }
    /* iconOnly="mobile": words where there is room, icons on a phone. The
       label stays in the DOM and in aria-label, so only its paint changes. */
    @media (max-width: 767.98px) {
      .ds-seg--icon-mobile .ds-seg__btn:has(> ds-icon) .ds-seg__label { display: none; }
      .ds-seg--icon-mobile .ds-seg__btn:has(> ds-icon) { padding: 0.375rem 0.75rem; }
    }
    @media (max-width: 1023.98px) {
      .ds-seg--icon-tablet .ds-seg__btn:has(> ds-icon) .ds-seg__label { display: none; }
      .ds-seg--icon-tablet .ds-seg__btn:has(> ds-icon) { padding: 0.375rem 0.75rem; }
    }
    @media (max-width: 767.98px) {
      .ds-seg--icon-rest .ds-seg__btn:not(.ds-seg__btn--active):has(> ds-icon) .ds-seg__label { display: none; }
      .ds-seg--icon-rest .ds-seg__btn { padding: 0.375rem 0.5rem; }
    }
    /* A finger needs 32px; the 26px desktop density stays for a mouse. */
    @media (pointer: coarse) {
      .ds-seg__btn { min-height: var(--seg-height, 32px); }
    }
    .ds-seg__btn > ds-icon { flex-shrink: 0; }
    .ds-seg__label {
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    /* Active pill. Neutral by default; consumers tint it by setting
       --seg-accent / --seg-accent-soft on the host (e.g. a scope switcher
       adopting the page's domain hue). Fallbacks preserve the original look. */
    .ds-seg__btn--active {
      background: var(--seg-accent-soft, var(--surface-raised));
      color: var(--seg-accent, var(--text-primary));
      box-shadow: var(--shadow-1);
    }
  `]
})
export class SegComponent<T = string> {
  readonly options = input.required<readonly DsSegOption<T>[]>();
  readonly value = input.required<T>();
  readonly ariaLabel = input<string | undefined>(undefined);
  readonly iconSize = input<number>(16);
  /** Content-sized track (buttons side by side) instead of equal-width fill. */
  readonly inline = input(false);
  /** Render options that carry an icon as icon-only, with the label moved to
   *  aria-label + title — for tracks too narrow for words. `'mobile'` does
   *  that only below 768px and keeps the words on wider screens, `'tablet'`
   *  below 1024px, where the open sidebar leaves a full toolbar no room;
   *  `'mobile-rest'` also keeps the chosen option's words on a phone. */
  readonly iconOnly = input<boolean | 'mobile' | 'mobile-rest' | 'tablet'>(false);
  /** Arrows only move the focus; Enter or Space chooses. For a choice that
   *  saves, discards what was entered or leaves the screen. */
  readonly manual = input(false);
  readonly change = output<T>();

  /** A radio group is one tab stop: the chosen option, or the first when the
   *  value names none. Arrows move and choose within it. */
  protected readonly tabStop = computed(() =>
    Math.max(0, this.options().findIndex((o) => o.value === this.value())));

  protected onKeydown(e: KeyboardEvent): void {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const radios = Array.from((e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role="radio"]'));
    const at = radios.indexOf(e.target as HTMLElement);
    if (at < 0) return;
    const last = radios.length - 1;
    let to: number;
    switch (e.key) {
      case 'ArrowRight': case 'ArrowDown': to = at === last ? 0 : at + 1; break;
      case 'ArrowLeft': case 'ArrowUp': to = at === 0 ? last : at - 1; break;
      case 'Home': to = 0; break;
      case 'End': to = last; break;
      default: return;
    }
    e.preventDefault();
    e.stopPropagation();
    radios[to].focus();
    if (this.manual()) return;
    const next = this.options()[to];
    if (next.value !== this.value()) this.change.emit(next.value);
  }
}
