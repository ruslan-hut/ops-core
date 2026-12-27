import { Directive, ElementRef, inject } from '@angular/core';
import { TooltipDirective } from './tooltip.directive';
import { FieldHelpService } from './field-help.service';

/**
 * `[dsFieldHelp]` — explains what a form field is for. Put it on the element
 * that wraps a field's label *and* its control (a `.x__field` div, or a
 * `<label>` that wraps its input), so hovering either the name or the input
 * shows the text, and so does focusing the control from the keyboard.
 *
 * Pair it with a `<ds-help-tip />` inside the label so people can see that
 * help exists before they hover. `<ds-input>` / `<ds-select>` do both for you
 * through their `help` input.
 *
 * It is `[dsTooltip]` with a short hover delay — sweeping the pointer across
 * a form must not flash a label on every row. Shows nothing while the user
 * has hints switched off (`FieldHelpService`), or inside a region marked
 * `data-field-help="off"` — a screen in a reading mode (the task panel's
 * view mode) where the fields are not being filled in.
 */
@Directive({
  selector: '[dsFieldHelp]',
  standalone: true,
  hostDirectives: [{ directive: TooltipDirective, inputs: ['dsTooltip: dsFieldHelp'] }],
  host: { class: 'ds-has-help' },
})
export class FieldHelpDirective {
  constructor() {
    const tooltip = inject(TooltipDirective, { self: true });
    const prefs = inject(FieldHelpService);
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    tooltip.dsTooltipDelay = 350;
    tooltip.suppressed = () => !prefs.enabled() || !!host.closest('[data-field-help="off"]');
  }
}
