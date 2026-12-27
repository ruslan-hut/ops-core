import {
  ChangeDetectionStrategy, Component, EventEmitter, Input, Output, ViewEncapsulation, inject
} from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { IconComponent } from './icon.component';
import { SelectComponent, DsSelectOption } from './select.component';

/**
 * Pick several values from a long list: type, pick, the value becomes a chip;
 * type again for the next one. The field after the chips is a `ds-select` in
 * add mode, so search is the design system's single rule (`ui/search.ts`) and
 * the list stays usable at hundreds of options — the reason it exists, where a
 * chip per option would take over the screen.
 *
 * Controlled: the feature owns `value` (option values, in pick order) and gets
 * every change through `valueChange`. A value with no matching option still
 * shows as a chip under its raw text, so a filter set from a link is visible
 * and removable before the options load. `ds-person-picker` is the people-
 * specific sibling of this.
 */
@Component({
  selector: 'ds-multi-select',
  standalone: true,
  imports: [IconComponent, SelectComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ds-ms">
      @for (v of value; track v) {
        <span class="ds-ms__chip">
          <span class="ds-ms__chip-label" [title]="labelOf(v)">{{ labelOf(v) }}</span>
          <button type="button" class="ds-ms__chip-x" (click)="remove(v)" [disabled]="disabled"
                  [attr.aria-label]="t('common.remove') + ' ' + labelOf(v)">
            <ds-icon name="close" [size]="12" />
          </button>
        </span>
      }
      <ds-select class="ds-ms__field"
        [options]="remaining()"
        [autoReset]="true"
        [label]="label"
        [help]="help"
        [ariaLabel]="ariaLabel || label || placeholder"
        [placeholder]="placeholder"
        [disabled]="disabled"
        (valueChange)="pick($event)" />
    </div>
  `,
  styles: [`
    ds-multi-select { display: block; min-width: 0; }
    .ds-ms { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem; }
    .ds-ms__field { flex: 1 1 10rem; min-width: 10rem; }
    .ds-ms__chip {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      min-height: 28px;
      max-width: 100%;
      padding: 0.125rem 0.25rem 0.125rem 0.625rem;
      background: var(--accent-soft);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-pill);
      color: var(--text-primary);
      font-size: 0.8125rem;
    }
    .ds-ms__chip-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 16rem; }
    .ds-ms__chip-x {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 20px;
      height: 20px;
      border: none;
      border-radius: var(--radius-pill);
      background: transparent;
      color: var(--text-muted);
      cursor: pointer;
    }
    .ds-ms__chip-x:hover { color: var(--text-primary); background: var(--surface-raised); }
  `],
})
export class MultiSelectComponent {
  @Input() options: DsSelectOption[] = [];
  @Input() value: string[] = [];
  @Input() label?: string;
  @Input() help?: string | null;
  @Input() placeholder = '';
  @Input() ariaLabel?: string;
  @Input() disabled = false;

  @Output() readonly valueChange = new EventEmitter<string[]>();

  private readonly translate = inject(TranslateService);

  protected t(key: string): string { return this.translate.instant(key); }

  /** The options not picked yet. */
  protected remaining(): DsSelectOption[] {
    const picked = new Set(this.value);
    return this.options.filter((o) => !picked.has(o.value));
  }

  protected labelOf(v: string): string {
    return this.options.find((o) => o.value === v)?.label ?? v;
  }

  protected pick(v: string): void {
    if (!v || this.value.includes(v)) return;
    this.valueChange.emit([...this.value, v]);
  }

  protected remove(v: string): void {
    if (this.disabled) return;
    this.valueChange.emit(this.value.filter((x) => x !== v));
  }
}
