import {
  AfterViewInit, Component, ElementRef, EventEmitter, Input, Output,
  ViewChild, ViewEncapsulation, forwardRef
} from '@angular/core';
import { CommonModule } from '@angular/common';
import { ControlValueAccessor, NG_VALUE_ACCESSOR } from '@angular/forms';
import { FieldHelpDirective } from './field-help.directive';
import { HelpTipComponent } from './help-tip.component';

export type DsInputType =
  | 'text' | 'email' | 'password' | 'number' | 'tel' | 'url' | 'search'
  | 'date' | 'datetime-local'
  // 'month' is a YYYY-MM picker — what a monthly plan is keyed by.
  | 'month';
export type DsInputSize = 'sm' | 'md' | 'lg';

let nextInputId = 0;

/**
 * Form field with optional label, hint, error, leading/trailing slots.
 * Implements ControlValueAccessor — works with both [(ngModel)] and reactive forms.
 */
@Component({
  selector: 'ds-input',
  standalone: true,
  imports: [CommonModule, FieldHelpDirective, HelpTipComponent],
  encapsulation: ViewEncapsulation.None,
  providers: [{ provide: NG_VALUE_ACCESSOR, useExisting: forwardRef(() => InputComponent), multi: true }],
  template: `
    <label class="ds-field" [class.ds-field--invalid]="invalid" [dsFieldHelp]="help ?? null">
      @if (label) {
        <span class="ds-field__label ds-body-sm">{{ label }}@if (help) {<ds-help-tip />}</span>
      }
      <span class="ds-field__control" [class]="'ds-field__control--' + size" [class.ds-field__control--multi]="multiline">
        <ng-content select="[ds-input-leading]"></ng-content>
        @if (multiline) {
          <textarea
            #field
            [rows]="rows"
            [value]="value ?? ''"
            [placeholder]="placeholder"
            [disabled]="disabled"
            [readonly]="readonly"
            [attr.maxlength]="maxlength ?? null"
            [attr.aria-label]="ariaLabel || null"
            [attr.aria-invalid]="invalid || !!error || null"
            [attr.aria-describedby]="error ? errorId : (hint ? hintId : null)"
            (input)="onInput($any($event.target).value)"
            (blur)="onBlur()"
            class="ds-field__input ds-field__textarea"
          ></textarea>
        } @else {
          <input
            #field
            [type]="type"
            [value]="value ?? ''"
            [placeholder]="placeholder"
            [disabled]="disabled"
            [readonly]="readonly"
            [attr.autocomplete]="suggestions.length ? 'off' : (autocomplete || null)"
            [attr.inputmode]="inputmode || null"
            [attr.maxlength]="maxlength ?? null"
            [attr.aria-label]="ariaLabel || null"
            [attr.aria-invalid]="invalid || !!error || null"
            [attr.aria-describedby]="error ? errorId : (hint ? hintId : null)"
            [attr.role]="suggestions.length ? 'combobox' : null"
            [attr.aria-autocomplete]="suggestions.length ? 'list' : null"
            [attr.aria-expanded]="suggestions.length ? listOpen() : null"
            [attr.aria-controls]="suggestions.length ? listId : null"
            [attr.aria-activedescendant]="listOpen() && active >= 0 ? optionId(active) : null"
            (input)="onInput($any($event.target).value)"
            (focus)="openList()"
            (click)="openList()"
            (keydown)="onKeydown($event)"
            (blur)="onBlur()"
            class="ds-field__input"
          />
        }
        <ng-content select="[ds-input-trailing]"></ng-content>
        @if (listOpen()) {
          <ul class="ds-field__list" role="listbox" [id]="listId">
            @for (s of matches(); track s; let i = $index) {
              <li
                role="option"
                class="ds-field__option"
                [id]="optionId(i)"
                [class.ds-field__option--active]="i === active"
                [attr.aria-selected]="i === active"
                (mousedown)="$event.preventDefault()"
                (click)="pick(s)"
                (mouseenter)="active = i"
              >{{ s }}</li>
            }
          </ul>
        }
      </span>
      @if (hint && !error) { <span class="ds-field__hint ds-body-sm" [id]="hintId">{{ hint }}</span> }
      @if (error)         { <span class="ds-field__error ds-body-sm" [id]="errorId">{{ error }}</span> }
    </label>
  `,
  styles: [`
    ds-input { display: block; min-width: 0; }
    .ds-field { display: flex; flex-direction: column; gap: 0.25rem; }
    .ds-field__label { color: var(--text-secondary); font-weight: 500; }
    .ds-field__control {
      display: inline-flex;
      align-items: center;
      gap: 0.5rem;
      padding: 0 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      transition: border-color var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
    }
    .ds-field__control--sm { height: 32px; }
    .ds-field__control--md { height: 38px; }
    .ds-field__control--lg { height: 44px; }
    .ds-field__control { position: relative; }
    .ds-field__control--multi { height: auto; align-items: stretch; padding: 0.5rem 0.625rem; }
    .ds-field__textarea { resize: vertical; line-height: 1.45; min-height: 3.5rem; }
    .ds-field__list {
      position: absolute;
      top: calc(100% + 4px);
      left: 0;
      right: 0;
      z-index: var(--z-dropdown);
      margin: 0;
      padding: 0.25rem;
      list-style: none;
      max-height: 15rem;
      overflow-y: auto;
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-2);
    }
    .ds-field__option {
      padding: 0.5rem 0.625rem;
      min-height: 32px;
      border-radius: var(--radius-sm);
      color: var(--text-primary);
      font-size: 0.875rem;
      cursor: pointer;
    }
    .ds-field__option--active { background: var(--surface-sunken); }
    .ds-field__control:focus-within {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .ds-field--invalid .ds-field__control {
      border-color: var(--status-blocked-fg);
    }
    .ds-field--invalid .ds-field__control:focus-within {
      box-shadow: 0 0 0 3px var(--status-blocked-bg);
    }
    .ds-field__input {
      flex: 1;
      min-width: 0;
      background: transparent;
      border: none;
      outline: none;
      color: var(--text-primary);
      font: inherit;
      font-size: 0.875rem;
    }
    .ds-field__input::placeholder { color: var(--text-muted); }
    .ds-field__input:disabled { cursor: not-allowed; opacity: 0.6; }
    .ds-field__hint  { color: var(--text-muted); }
    .ds-field__error { color: var(--status-blocked-fg); }
  `]
})
export class InputComponent implements ControlValueAccessor, AfterViewInit {
  @Input() label?: string;
  /** Accessible name when there is no visible `label` (icon-led search
   *  fields, inline editors). A placeholder is not a label. */
  @Input() ariaLabel?: string;
  @Input() placeholder = '';
  @Input() type: DsInputType = 'text';
  @Input() size: DsInputSize = 'md';
  @Input() autocomplete?: string;
  /** Which on-screen keyboard a phone shows, e.g. 'decimal' for an amount. */
  @Input() inputmode?: string;
  @Input() maxlength?: number;
  @Input() readonly = false;
  @Input() invalid = false;
  @Input() hint?: string;
  /** What the field means and what to put in it — shown on hovering the
   *  label or the input, with an info mark next to the label. Unlike `hint`
   *  it takes no room in the layout, so it can afford a full sentence. */
  @Input() help?: string | null;
  @Input() error?: string;
  /** Values offered while typing — free text stays allowed. For a closed
   *  list use `<ds-select>`. Ignored with `multiline`. */
  @Input() suggestions: readonly string[] = [];
  /** A textarea instead of a single line — same label, help, error and
   *  value binding. */
  @Input() multiline = false;
  @Input() rows = 4;
  /** Focus the field when it enters the DOM — for the first input of a
   *  freshly opened dialog. Use on at most one field per view. */
  @Input() autofocus = false;

  @ViewChild('field') private readonly field?: ElementRef<HTMLInputElement | HTMLTextAreaElement>;

  /** Ids tying the hint / error line to the input via aria-describedby. */
  private readonly uid = `ds-input-${++nextInputId}`;
  protected readonly hintId = `${this.uid}-hint`;
  protected readonly errorId = `${this.uid}-error`;
  protected readonly listId = `${this.uid}-list`;

  ngAfterViewInit(): void {
    // Deferred a tick so focus lands after the modal's rise animation starts.
    if (this.autofocus) setTimeout(() => this.field?.nativeElement.focus());
  }

  protected value: string | number | null = null;
  protected disabled = false;
  private onChange: (v: unknown) => void = () => {};
  private onTouched: () => void = () => {};

  @Output() readonly valueChange = new EventEmitter<string>();

  writeValue(value: unknown): void { this.value = (value as any) ?? null; }
  registerOnChange(fn: (v: unknown) => void): void { this.onChange = fn; }
  registerOnTouched(fn: () => void): void { this.onTouched = fn; }
  setDisabledState(isDisabled: boolean): void { this.disabled = isDisabled; }

  protected open = false;
  protected active = -1;

  protected onInput(v: string): void {
    this.value = v;
    this.onChange(v);
    this.valueChange.emit(v);
    this.open = true;
    this.active = -1;
  }
  protected onBlur(): void {
    this.open = false;
    this.onTouched();
  }

  protected matches(): readonly string[] {
    const q = String(this.value ?? '').trim().toLowerCase();
    const out = q ? this.suggestions.filter((s) => s.toLowerCase().includes(q) && s.toLowerCase() !== q) : this.suggestions;
    return out.slice(0, 50);
  }
  protected listOpen(): boolean {
    return this.open && !this.multiline && !this.disabled && !this.readonly && this.matches().length > 0;
  }
  protected optionId(i: number): string { return `${this.listId}-${i}`; }
  protected openList(): void { if (this.suggestions.length) this.open = true; }

  protected pick(s: string): void {
    this.onInput(s);
    this.open = false;
  }

  protected onKeydown(ev: KeyboardEvent): void {
    if (!this.suggestions.length) return;
    const n = this.matches().length;
    switch (ev.key) {
      case 'ArrowDown':
        ev.preventDefault();
        if (!this.open) { this.open = true; this.active = 0; return; }
        if (n) this.active = (this.active + 1) % n;
        return;
      case 'ArrowUp':
        ev.preventDefault();
        if (n) this.active = this.active <= 0 ? n - 1 : this.active - 1;
        return;
      case 'Enter':
        if (this.listOpen() && this.active >= 0) {
          ev.preventDefault();
          this.pick(this.matches()[this.active]);
        }
        return;
      case 'Escape':
        // Only swallow Esc while the list is open, so a dialog still closes on the next one.
        if (this.listOpen()) {
          ev.stopPropagation();
          this.open = false;
          this.active = -1;
        }
        return;
    }
  }
}
