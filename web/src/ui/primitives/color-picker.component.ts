import { ChangeDetectionStrategy, Component, ViewEncapsulation, input, output } from '@angular/core';

import { IconComponent } from './icon.component';
import { TPipe } from '../pipes/t.pipe';
import { LABEL_COLORS, markClass } from '../colors';

/**
 * The colour mark picker — the swatch row a project (or a task outside any
 * project) sets its colour from. The palette is fixed (`LABEL_COLORS`): no
 * free colour input, so a mark is always readable in both themes and the
 * board keeps a vocabulary a reader can learn.
 *
 *   <ds-color-picker [value]="form.color" (valueChange)="form.color = $event" />
 *
 * `''` is unmarked and is always offered first, as a crossed-out swatch.
 */
@Component({
  selector: 'ds-color-picker',
  imports: [IconComponent, TPipe],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ds-colorpick" role="radiogroup" [attr.aria-label]="'color.label' | t">
      <button type="button" class="ds-colorpick__sw ds-colorpick__sw--none"
              role="radio" [attr.aria-checked]="!value()"
              [class.ds-colorpick__sw--on]="!value()"
              [attr.title]="'color.none' | t" [attr.aria-label]="'color.none' | t"
              (click)="valueChange.emit('')">
        <ds-icon name="block" [size]="14" />
      </button>
      @for (c of colors; track c) {
        <button type="button" class="ds-colorpick__sw"
                role="radio" [attr.aria-checked]="value() === c"
                [class.ds-colorpick__sw--on]="value() === c"
                [class]="markClass(c)"
                [attr.title]="'color.' + c | t" [attr.aria-label]="'color.' + c | t"
                (click)="valueChange.emit(c)">
          @if (value() === c) { <ds-icon name="check" [size]="14" /> }
        </button>
      }
    </div>
  `,
  styles: [`
    .ds-colorpick { display: flex; flex-wrap: wrap; gap: 0.375rem; }
    .ds-colorpick__sw {
      width: 32px; height: 32px; padding: 0;
      display: inline-flex; align-items: center; justify-content: center;
      border: 1px solid transparent;
      border-radius: var(--radius-pill);
      background: var(--mark, var(--surface-sunken));
      color: var(--avatar-text);
      cursor: pointer;
      transition: box-shadow var(--motion-fast) var(--motion-ease),
                  transform var(--motion-fast) var(--motion-ease);
    }
    .ds-colorpick__sw:hover { transform: scale(1.08); }
    .ds-colorpick__sw:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
    /* The chosen swatch gets a ring in the surface colour plus a hairline,
       so the mark reads as selected on a raised card and inside a drawer. */
    .ds-colorpick__sw--on {
      box-shadow: 0 0 0 2px var(--surface-raised), 0 0 0 3px var(--border-strong);
    }
    .ds-colorpick__sw--none {
      background: var(--surface-sunken);
      border-color: var(--border-default);
      color: var(--text-muted);
    }
  `]
})
export class ColorPickerComponent {
  /** The chosen colour name, or '' for unmarked. */
  readonly value = input<string>('');
  readonly valueChange = output<string>();

  protected readonly colors = LABEL_COLORS;
  protected readonly markClass = markClass;
}
