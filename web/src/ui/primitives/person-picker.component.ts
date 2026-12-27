import {
  ChangeDetectionStrategy, Component, EventEmitter, Input, Output, ViewEncapsulation, inject
} from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { IconComponent } from './icon.component';
import { SelectComponent, DsSelectOption } from './select.component';

/** A person as a picker lists them. `hint` is the secondary line — post,
 *  department — and is searched along with the name and email. */
export interface DsPerson {
  email: string;
  name: string;
  hint?: string;
}

/** A picked person, the `{email, name}` shape tasks and projects store. */
export interface DsPersonRef {
  email: string;
  name: string;
}

/**
 * Pick one or several people from a directory.
 *
 * Picked people sit as removable chips; the field after them is a `ds-select`
 * in add mode, so search is the design system's single rule (`ui/search.ts`):
 * every typed word, anywhere in name, email or hint, in any order — and the
 * typed text stays visible while the list narrows.
 *
 * Stateless about where people come from: the feature passes `people` (in
 * practice `PeopleStore.people()`, pre-filtered to who the caller may assign
 * when that matters) and owns `value`.
 */
@Component({
  selector: 'ds-person-picker',
  standalone: true,
  imports: [IconComponent, SelectComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ds-pp">
      @if (value.length > 0) {
        <ul class="ds-pp__chips">
          @for (p of value; track p.email) {
            <li class="ds-pp__chip">
              <span class="ds-pp__chip-name" [title]="p.email">{{ p.name || p.email }}</span>
              @if (canRemove()) {
                <button type="button" class="ds-pp__chip-x" (click)="remove(p.email)"
                        [attr.aria-label]="t('common.remove') + ' ' + (p.name || p.email)">
                  <ds-icon name="close" [size]="12" />
                </button>
              }
            </li>
          }
        </ul>
      }
      @if (multiple || value.length === 0 || replaceable) {
        <ds-select
          [options]="options()"
          [autoReset]="true"
          [label]="label"
          [help]="help"
          [ariaLabel]="ariaLabel || label || placeholder"
          [placeholder]="placeholder || t(multiple ? 'ds.personPicker.add' : 'ds.personPicker.pick')"
          [disabled]="disabled"
          (valueChange)="pick($event)" />
      }
    </div>
  `,
  styles: [`
    ds-person-picker { display: block; min-width: 0; }
    .ds-pp { display: flex; flex-direction: column; gap: 0.375rem; }
    .ds-pp__chips { display: flex; flex-wrap: wrap; gap: 0.375rem; list-style: none; margin: 0; padding: 0; }
    .ds-pp__chip {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      min-height: 28px;
      max-width: 100%;
      padding: 0.125rem 0.375rem 0.125rem 0.625rem;
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-pill);
      color: var(--text-primary);
      font-size: 0.8125rem;
    }
    .ds-pp__chip-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .ds-pp__chip-x {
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
    .ds-pp__chip-x:hover { color: var(--text-primary); background: var(--surface-raised); }
  `],
})
export class PersonPickerComponent {
  /** Everyone who may be picked. Already-picked people are left out of the list. */
  @Input() people: DsPerson[] = [];
  @Input() value: DsPersonRef[] = [];
  /** Several people (responsible, participants) or one (reviewer). */
  @Input() multiple = true;
  /** Single mode only: keep the field visible next to the chip, so picking
   *  someone else replaces the current person in one step. */
  @Input() replaceable = false;
  /** Fewest people the value may shrink to by removing chips — 1 for a task's
   *  responsible list, which the server refuses empty. */
  @Input() minItems = 0;
  @Input() label?: string;
  @Input() help?: string | null;
  @Input() placeholder = '';
  @Input() ariaLabel?: string;
  @Input() disabled = false;

  @Output() readonly valueChange = new EventEmitter<DsPersonRef[]>();

  private readonly translate = inject(TranslateService);

  protected t(key: string): string { return this.translate.instant(key); }

  protected options(): DsSelectOption[] {
    const picked = new Set(this.value.map((p) => p.email.toLowerCase()));
    return this.people
      .filter((p) => !picked.has(p.email.toLowerCase()))
      .map((p) => ({
        value: p.email,
        label: p.name || p.email,
        hint: p.hint ? `${p.hint} · ${p.email}` : p.email,
      }));
  }

  protected canRemove(): boolean {
    return !this.disabled && this.value.length > this.minItems;
  }

  protected pick(email: string): void {
    if (!email) return;
    const person = this.people.find((p) => p.email === email);
    const ref: DsPersonRef = { email, name: person?.name || email };
    this.emit(this.multiple ? [...this.value, ref] : [ref]);
  }

  protected remove(email: string): void {
    if (!this.canRemove()) return;
    this.emit(this.value.filter((p) => p.email !== email));
  }

  /** Controlled: the picker never keeps its own copy. The parent's `value`
   *  is the truth, so a save the server refuses leaves the chips showing
   *  what is actually stored rather than the rejected edit. */
  private emit(next: DsPersonRef[]): void {
    this.valueChange.emit(next);
  }
}
