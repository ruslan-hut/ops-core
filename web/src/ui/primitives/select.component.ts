import {
  ChangeDetectorRef, Component, ElementRef, EventEmitter, Input, OnDestroy, Output,
  ViewChild, ViewEncapsulation, forwardRef, inject
} from '@angular/core';
import { CommonModule } from '@angular/common';
import { ControlValueAccessor, NG_VALUE_ACCESSOR } from '@angular/forms';
import { TranslateService } from '@ngx-translate/core';
import { IconComponent } from './icon.component';
import { FieldHelpDirective } from './field-help.directive';
import { HelpTipComponent } from './help-tip.component';
import { matchesQuery } from '../search';

let nextSelectId = 0;

export interface DsSelectOption {
  value: string;
  label: string;
  /** Secondary line under the label — a path, an email, a hint. */
  hint?: string;
  /** Rendered muted — e.g. a soft-deleted 1C position. Still selectable. */
  inactive?: boolean;
  /** Shown, and reachable by the arrows so a screen reader can say what is
   *  off, but not picked. Say why in the label or hint. */
  disabled?: boolean;
  /** A group title over the options after it ("Рік 2026" over its months):
   *  not an option — cannot be picked, the arrows step over it, and it is
   *  hidden while the user types, when the list is no longer in groups. */
  heading?: boolean;
  /** A choice that also titles the options after it ("Рік 2026", the sum
   *  of the months below it): picked like any option, shown bold in the
   *  list and in the control once picked. */
  strong?: boolean;
}

/**
 * Searchable single-select combobox. Built for long option lists (hundreds
 * of positions / people) where a native <select> stops being usable.
 * ControlValueAccessor — works with [(ngModel)] and reactive forms.
 *
 * The panel is fixed-positioned from the control's viewport rect and, while
 * open, lives in `document.body` rather than under the control. Fixed alone
 * is not enough: an ancestor with a `transform` (the quick-create sheet, any
 * animated drawer) becomes the containing block for `position: fixed`, so the
 * viewport coordinates land off to the side, and that ancestor's `overflow`
 * clips the list and scrolls the form. Moved to the body, the panel answers
 * to the viewport only. It flips upward when the viewport has no room below.
 * No CDK Overlay dependency.
 */
@Component({
  selector: 'ds-select',
  standalone: true,
  imports: [CommonModule, IconComponent, FieldHelpDirective, HelpTipComponent],
  encapsulation: ViewEncapsulation.None,
  providers: [{ provide: NG_VALUE_ACCESSOR, useExisting: forwardRef(() => SelectComponent), multi: true }],
  template: `
    <div class="ds-select" [class.ds-select--toolbar]="size === 'toolbar'" [class.ds-select--invalid]="invalid" [class.ds-select--disabled]="disabled"
         [dsFieldHelp]="open ? null : (help ?? null)">
      @if (label) {
        <span class="ds-select__label ds-body-sm">{{ label }}@if (help) {<ds-help-tip />}</span>
      }
      <div #control class="ds-select__control" (click)="onControlClick()">
        <input
          #searchInput
          class="ds-select__input"
          type="text"
          role="combobox"
          aria-autocomplete="list"
          [attr.aria-expanded]="open"
          [attr.aria-controls]="open ? panelId : null"
          [attr.aria-activedescendant]="open && filtered[activeIndex] && !filtered[activeIndex].heading ? optionId(activeIndex) : null"
          [attr.aria-label]="ariaLabel || label || placeholder"
          [value]="open ? query : selectedLabel()"
          [class.ds-select__input--strong]="!open && selectedStrong()"
          [placeholder]="placeholder"
          [disabled]="disabled"
          (input)="onQuery($any($event.target).value)"
          (focus)="openPanel()"
          (keydown)="onKeydown($event)"
        />
        @if (clearable && value && !disabled) {
          <button type="button" class="ds-select__clear" (click)="clear($event)" [attr.aria-label]="t('ds.select.clear')">
            <ds-icon name="close" [size]="16" />
          </button>
        }
        <ds-icon class="ds-select__chevron" [name]="open ? 'expand_less' : 'expand_more'" [size]="18" />
      </div>
      @if (open) {
        <!-- mousedown is cancelled so focus stays in the input: the panel
             lives in the body, and a focused option there would sit outside
             any dialog's focus trap. -->
        <div #panel class="ds-select__panel" role="listbox" [id]="panelId"
             (mousedown)="$event.preventDefault()"
             [style.top.px]="panelTop"
             [style.translate]="panelUp ? '0 -100%' : null"
             [style.left.px]="panelLeft"
             [style.width.px]="panelWidth"
             [style.maxHeight.px]="panelMaxHeight">
          @for (opt of filtered; track opt.value; let i = $index) {
            @if (opt.heading) {
              <div class="ds-select__heading" role="presentation">{{ opt.label }}</div>
            } @else {
            <button
              type="button"
              class="ds-select__option"
              role="option"
              tabindex="-1"
              [id]="optionId(i)"
              [class.ds-select__option--active]="i === activeIndex"
              [class.ds-select__option--selected]="opt.value === value"
              [class.ds-select__option--inactive]="opt.inactive"
              [class.ds-select__option--disabled]="opt.disabled"
              [attr.aria-disabled]="opt.disabled || null"
              [class.ds-select__option--strong]="opt.strong"
              [attr.aria-selected]="opt.value === value"
              (mouseenter)="activeIndex = i"
              (click)="pick(opt)"
            >
              <span class="ds-select__option-label">{{ opt.label }}</span>
              @if (opt.hint) { <span class="ds-select__option-hint">{{ opt.hint }}</span> }
            </button>
            }
          } @empty {
            <div class="ds-select__empty">{{ emptyText || t('ds.select.noResults') }}</div>
          }
        </div>
      }
    </div>
  `,
  styles: [`
    ds-select { display: block; min-width: 0; }
    .ds-select { position: relative; display: flex; flex-direction: column; gap: 0.25rem; }
    .ds-select__label { color: var(--text-secondary); font-weight: 500; }
    .ds-select__control {
      display: flex;
      align-items: center;
      gap: 0.25rem;
      height: 38px;
      padding: 0 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      cursor: text;
      transition: border-color var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
    }
    @media (min-width: 768px) {
      .ds-select--toolbar .ds-select__control { height: 32px; }
      .ds-select--toolbar .ds-select__input { font-size: 0.8125rem; }
    }
    .ds-select__control:focus-within {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .ds-select--invalid .ds-select__control { border-color: var(--status-blocked-fg); }
    .ds-select--invalid .ds-select__control:focus-within { box-shadow: 0 0 0 3px var(--status-blocked-bg); }
    .ds-select--disabled .ds-select__control { cursor: not-allowed; opacity: 0.6; }
    .ds-select__input {
      flex: 1;
      min-width: 0;
      background: transparent;
      border: none;
      outline: none;
      color: var(--text-primary);
      font: inherit;
      font-size: 0.875rem;
      text-overflow: ellipsis;
    }
    /* iOS zooms the page when a field under 16px takes focus, and the
       fixed list is then no longer where the zoomed view shows the field. */
    @media (pointer: coarse) { .ds-select__input { font-size: 16px; } }
    .ds-select__input::placeholder { color: var(--text-muted); }
    .ds-select__clear {
      display: inline-flex;
      border: none;
      background: transparent;
      color: var(--text-muted);
      cursor: pointer;
      padding: 0.125rem;
      border-radius: var(--radius-sm);
    }
    .ds-select__clear:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .ds-select__chevron { color: var(--text-muted); flex: none; }
    .ds-select__panel {
      /* Fixed so the panel escapes any overflow container (ds-modal scrolls
         its whole panel); the popover layer clears the modal. */
      position: fixed;
      z-index: var(--z-popover);
      overflow-y: auto;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-2);
      padding: 0.25rem;
    }
    .ds-select__option {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 0.125rem;
      width: 100%;
      padding: 0.375rem 0.5rem;
      border: none;
      background: transparent;
      border-radius: var(--radius-sm);
      color: var(--text-primary);
      font: inherit;
      font-size: 0.875rem;
      text-align: left;
      cursor: pointer;
    }
    .ds-select__option--active { background: var(--surface-sunken); }
    .ds-select__option--selected { color: var(--accent); }
    .ds-select__option--strong .ds-select__option-label, .ds-select__input--strong { font-weight: 700; }
    .ds-select__option--inactive .ds-select__option-label { color: var(--text-muted); text-decoration: line-through; }
    .ds-select__option--disabled { cursor: default; }
    .ds-select__option--disabled .ds-select__option-label { color: var(--text-muted); }
    .ds-select__option-hint { color: var(--text-muted); font-size: 0.75rem; }
    .ds-select__heading { padding: 0.5rem 0.5rem 0.25rem; font-weight: 700; font-size: 0.875rem; color: var(--text-primary); }
    .ds-select__empty { padding: 0.5rem; color: var(--text-muted); font-size: 0.875rem; }
  `]
})
export class SelectComponent implements ControlValueAccessor, OnDestroy {
  @Input() options: DsSelectOption[] = [];
  @Input() label?: string;
  /** What the field means — see `help` on `<ds-input>`. Hidden while the
   *  option panel is open so it never sits over the choices. */
  @Input() help?: string | null;
  @Input() placeholder = '';
  @Input() ariaLabel?: string;
  /** `toolbar`: 32px from 768px, the height of the toolbar's buttons. */
  @Input() size: 'md' | 'toolbar' = 'md';
  @Input() clearable = false;
  @Input() invalid = false;
  @Input() disabled = false;
  /** Action-picker mode: picking an option emits valueChange but the control
   *  itself keeps no selection and returns to the placeholder — for "add X"
   *  pickers whose pick is consumed by the parent rather than held. */
  @Input() autoReset = false;
  /** Remote mode: the host searches on `queryChange` and passes back what
   *  matched, so the options are shown as given rather than filtered here.
   *  The host keeps the current pick among the options so its label shows. */
  @Input() remote = false;
  /** Replaces "Nothing matches" in the panel, e.g. a remote list's "type two
   *  letters" or "searching". */
  @Input() emptyText?: string;

  @Output() readonly valueChange = new EventEmitter<string>();
  /** The typed text, for a remote list. */
  @Output() readonly queryChange = new EventEmitter<string>();

  @ViewChild('searchInput') searchInput?: ElementRef<HTMLInputElement>;
  @ViewChild('control') controlEl?: ElementRef<HTMLElement>;
  /** Re-parented to `document.body` the moment it renders — see the class
   *  doc. Angular does not take a moved node back out of the body when the
   *  `@if` closes, so the setter removes the previous one itself (and
   *  ngOnDestroy covers a select destroyed while open). */
  @ViewChild('panel') set panelRef(el: ElementRef<HTMLElement> | undefined) {
    const prev = this.panelEl?.nativeElement;
    if (prev && prev !== el?.nativeElement) prev.remove();
    this.panelEl = el;
    if (el && el.nativeElement.parentNode !== document.body) {
      document.body.appendChild(el.nativeElement);
    }
  }
  private panelEl?: ElementRef<HTMLElement>;

  private readonly host = inject(ElementRef<HTMLElement>);
  private readonly translate = inject(TranslateService);
  private readonly cdr = inject(ChangeDetectorRef);

  /** Ids for aria-controls / aria-activedescendant — focus stays in the
   *  input, so the active option is announced through these. */
  private readonly uid = `ds-select-${++nextSelectId}`;
  protected readonly panelId = `${this.uid}-panel`;
  protected optionId(i: number): string { return `${this.uid}-opt-${i}`; }

  protected value = '';
  protected open = false;
  protected query = '';
  protected activeIndex = 0;

  /* Panel geometry — computed from the control's viewport rect on open and
     kept fresh while any ancestor scrolls or the window resizes. */
  protected panelTop = 0;
  protected panelUp = false;
  protected panelLeft = 0;
  protected panelWidth = 0;
  protected panelMaxHeight = 320;

  private onChange: (v: string) => void = () => {};
  private onTouched: () => void = () => {};

  private readonly reposition = (ev?: Event): void => {
    // The panel's own scrolling must not retrigger layout.
    // visualViewport events carry the viewport itself, not a Node.
    if (ev?.target instanceof Node && this.panelEl?.nativeElement.contains(ev.target)) return;
    this.updatePanelPosition();
    // These listeners mark nothing dirty. Under an OnPush host the new
    // geometry would wait for the next keystroke, and the list would jump.
    this.cdr.detectChanges();
  };

  /* Outside interactions close the panel. Capture-phase pointerdown, not a
     bubbled click: containers routinely stop click propagation (ds-modal's
     panel does), which used to leave dropdowns inside dialogs stuck open. */
  private readonly outsidePointerDown = (ev: Event): void => {
    const target = ev.target as Node;
    // The panel sits in the body, outside the host — a press on an option
    // is inside, not a click-away.
    if (this.host.nativeElement.contains(target) || this.panelEl?.nativeElement.contains(target)) return;
    this.close();
  };

  ngOnDestroy(): void {
    this.detachViewportListeners();
    this.panelEl?.nativeElement.remove();
  }

  protected t(key: string): string { return this.translate.instant(key); }

  /** Every word of the query, anywhere in label or hint, in any order — the
   *  shared rule in `ui/search.ts`. */
  protected get filtered(): DsSelectOption[] {
    if (this.remote || !this.query.trim()) return this.options;
    return this.options.filter((o) => !o.heading && matchesQuery(this.query, o.label, o.hint));
  }

  protected selectedLabel(): string {
    return this.options.find((o) => o.value === this.value)?.label ?? '';
  }

  protected selectedStrong(): boolean {
    return !!this.options.find((o) => o.value === this.value)?.strong;
  }

  writeValue(value: unknown): void { this.value = (value as string) ?? ''; }
  registerOnChange(fn: (v: string) => void): void { this.onChange = fn; }
  registerOnTouched(fn: () => void): void { this.onTouched = fn; }
  setDisabledState(isDisabled: boolean): void { this.disabled = isDisabled; }

  protected onControlClick(): void {
    if (this.disabled) return;
    this.searchInput?.nativeElement.focus();
    this.openPanel();
  }

  protected openPanel(): void {
    if (this.disabled || this.open) return;
    this.open = true;
    this.query = '';
    const at = this.filtered.findIndex((o) => o.value === this.value && !o.heading);
    this.activeIndex = at >= 0 ? at : this.step(-1, 1);
    this.updatePanelPosition();
    this.attachViewportListeners();
    // Bring the current selection into view once the panel has rendered.
    setTimeout(() => this.scrollActiveIntoView());
  }

  /** Anchor the fixed panel to the control, flipping upward when the space
   *  below the control can't fit a useful list. */
  private updatePanelPosition(): void {
    const control = this.controlEl?.nativeElement;
    if (!control) return;
    const raw = control.getBoundingClientRect();
    const origin = this.fixedOrigin();
    const rect = {
      top: raw.top - origin.top,
      bottom: raw.bottom - origin.top,
      left: raw.left - origin.left,
      width: raw.width,
    };
    const gap = 4;
    const margin = 8;
    // The visual viewport is what the user can see: with a phone keyboard
    // up it is far shorter than innerHeight, and measuring against the
    // layout viewport opened the list downward, under the keyboard.
    // `rect` and `top` are in the coordinates of a fixed box.
    const viewportH = document.documentElement.clientHeight || window.innerHeight;
    const vv = window.visualViewport;
    const visibleTop = vv ? vv.offsetTop : 0;
    const visibleBottom = vv ? vv.offsetTop + vv.height : viewportH;
    const desired = Math.min(320, (visibleBottom - visibleTop) * 0.4);
    const spaceBelow = visibleBottom - rect.bottom - gap - margin;
    const spaceAbove = rect.top - visibleTop - gap - margin;
    const openUp = spaceBelow < Math.min(desired, 160) && spaceAbove > spaceBelow;

    this.panelLeft = rect.left;
    this.panelWidth = rect.width;
    // Opened upward, the list hangs from `top` and is shifted up by its own height.
    this.panelUp = openUp;
    this.panelTop = openUp ? rect.top - gap : rect.bottom + gap;
    this.panelMaxHeight = Math.max(80, Math.min(desired, openUp ? spaceAbove : spaceBelow));
  }

  /** Where a fixed box at 0,0 lands in getBoundingClientRect coordinates.
   *  WebKit measures rects from the visual viewport and places fixed boxes
   *  from the layout viewport. With the iOS keyboard up the two differ by
   *  visualViewport.offsetTop, and a list placed from the raw rect sat that
   *  far above the field. Elsewhere this is 0,0. */
  private fixedOrigin(): { top: number; left: number } {
    const probe = document.createElement('div');
    probe.style.cssText = 'position:fixed;top:0;left:0;width:0;height:0;visibility:hidden';
    document.body.appendChild(probe);
    const { top, left } = probe.getBoundingClientRect();
    probe.remove();
    return { top, left };
  }

  private attachViewportListeners(): void {
    // Capture phase so scrolls inside any container (modal body, page) are seen.
    document.addEventListener('scroll', this.reposition, true);
    window.addEventListener('resize', this.reposition);
    window.visualViewport?.addEventListener('resize', this.reposition);
    // iOS scrolls the visual viewport to the focused field after the
    // keyboard is up — no resize, but the room above and below changes.
    window.visualViewport?.addEventListener('scroll', this.reposition);
    document.addEventListener('pointerdown', this.outsidePointerDown, true);
  }

  private detachViewportListeners(): void {
    document.removeEventListener('scroll', this.reposition, true);
    window.removeEventListener('resize', this.reposition);
    window.visualViewport?.removeEventListener('resize', this.reposition);
    window.visualViewport?.removeEventListener('scroll', this.reposition);
    document.removeEventListener('pointerdown', this.outsidePointerDown, true);
  }

  private scrollActiveIntoView(): void {
    const panel = this.panelEl?.nativeElement;
    if (!panel) return;
    // By id, not by position: headings sit between the options.
    panel.querySelector<HTMLElement>('#' + this.optionId(this.activeIndex))?.scrollIntoView({ block: 'nearest' });
  }

  /** The next pickable index from `from` in direction `dir`, skipping
   *  headings; `from` itself when there is none that way. */
  private step(from: number, dir: 1 | -1): number {
    const list = this.filtered;
    for (let i = from + dir; i >= 0 && i < list.length; i += dir) {
      if (!list[i].heading) return i;
    }
    return Math.max(0, from);
  }

  protected onQuery(q: string): void {
    this.query = q;
    // An emptied query brings the headings back; the first row may be one.
    this.activeIndex = this.step(-1, 1);
    this.queryChange.emit(q);
    if (!this.open) {
      this.open = true;
      this.updatePanelPosition();
      this.attachViewportListeners();
    }
  }

  protected pick(opt: DsSelectOption): void {
    if (opt.disabled) return;
    this.value = this.autoReset ? '' : opt.value;
    this.onChange(this.value);
    this.valueChange.emit(opt.value);
    this.close();
  }

  protected clear(ev: Event): void {
    ev.stopPropagation();
    this.value = '';
    this.onChange('');
    this.valueChange.emit('');
    this.close();
  }

  protected onKeydown(ev: KeyboardEvent): void {
    if (!this.open && (ev.key === 'ArrowDown' || ev.key === 'Enter')) {
      ev.preventDefault();
      this.openPanel();
      return;
    }
    if (!this.open) return;
    switch (ev.key) {
      case 'ArrowDown':
        ev.preventDefault();
        this.activeIndex = this.step(this.activeIndex, 1);
        this.scrollActiveIntoView();
        break;
      case 'ArrowUp':
        ev.preventDefault();
        this.activeIndex = this.step(this.activeIndex, -1);
        this.scrollActiveIntoView();
        break;
      case 'Enter': {
        ev.preventDefault();
        const opt = this.filtered[this.activeIndex];
        if (opt && !opt.heading) this.pick(opt);
        break;
      }
      case 'Escape':
        ev.preventDefault();
        // Contain the escape: with the panel open it must close only the
        // panel, not bubble to ds-modal's document listener and close the
        // whole dialog (dropping the user's edits).
        ev.stopPropagation();
        this.close();
        break;
      case 'Tab':
        this.close();
        break;
    }
  }

  private close(): void {
    this.open = false;
    // A remote host drops the results of the text that is now gone.
    if (this.remote && this.query) this.queryChange.emit('');
    this.query = '';
    this.detachViewportListeners();
    this.onTouched();
  }
}
