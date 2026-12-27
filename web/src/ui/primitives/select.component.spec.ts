import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';
import { SelectComponent, DsSelectOption } from './select.component';

const OPTIONS: DsSelectOption[] = [
  { value: 'u1', label: 'Маркетолог', hint: 'Маркетинг / Маркетолог' },
  { value: 'u2', label: 'CMO', hint: 'Маркетинг / CMO' },
  { value: 'u3', label: 'Керівник відділу закупок', inactive: true },
];

describe('SelectComponent', () => {
  let fixture: ComponentFixture<SelectComponent>;
  let component: SelectComponent;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SelectComponent, TranslateModule.forRoot()],
    }).compileComponents();
    fixture = TestBed.createComponent(SelectComponent);
    component = fixture.componentInstance;
    component.options = OPTIONS;
    fixture.detectChanges();
  });

  function input(): HTMLInputElement {
    return fixture.nativeElement.querySelector('.ds-select__input');
  }
  function optionEls(): HTMLElement[] {
    return Array.from(document.body.querySelectorAll('.ds-select__option'));
  }

  it('opens on focus and lists all options', () => {
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    expect(optionEls().length).toBe(3);
  });

  it('filters by label and hint, case-insensitively', () => {
    input().dispatchEvent(new Event('focus'));
    input().value = 'марке';
    input().dispatchEvent(new Event('input'));
    fixture.detectChanges();
    // "Маркетолог" by label, "CMO" by its hint "Маркетинг / CMO".
    expect(optionEls().length).toBe(2);
  });

  it('propagates the picked value through the CVA and closes', () => {
    let changed = '';
    component.registerOnChange((v: string) => (changed = v));
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    optionEls()[1].click();
    fixture.detectChanges();
    expect(changed).toBe('u2');
    expect(document.body.querySelector('.ds-select__panel')).toBeNull();
    expect(input().value).toBe('CMO');
  });

  it('shows a disabled option but does not pick it', () => {
    let changed = '';
    component.registerOnChange((v: string) => (changed = v));
    component.options = [{ value: 'a', label: 'A', disabled: true }, { value: 'b', label: 'B' }];
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    expect(optionEls()[0].getAttribute('aria-disabled')).toBe('true');
    optionEls()[0].click();
    expect(changed).toBe('');
    expect(document.body.querySelector('.ds-select__panel')).not.toBeNull();
  });

  it('navigates with arrows and selects with Enter', () => {
    let changed = '';
    component.registerOnChange((v: string) => (changed = v));
    const el = input();
    el.dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    el.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
    el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
    fixture.detectChanges();
    expect(changed).toBe('u2');
  });

  it('closes on Escape without changing the value', () => {
    component.writeValue('u1');
    const el = input();
    el.dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    fixture.detectChanges();
    expect(document.body.querySelector('.ds-select__panel')).toBeNull();
    expect(input().value).toBe('Маркетолог');
  });

  it('stops Escape from bubbling to document while the panel is open', () => {
    // ds-modal closes on document:keydown.escape — an open dropdown must
    // swallow the key so it closes only itself, not the dialog around it.
    let reachedDocument = false;
    const listener = () => (reachedDocument = true);
    document.addEventListener('keydown', listener);
    try {
      const el = input();
      el.dispatchEvent(new Event('focus'));
      fixture.detectChanges();
      el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      fixture.detectChanges();
      expect(document.body.querySelector('.ds-select__panel')).toBeNull();
      expect(reachedDocument).toBe(false);
    } finally {
      document.removeEventListener('keydown', listener);
    }
  });

  it('lets Escape bubble when the panel is closed', () => {
    let reachedDocument = false;
    const listener = () => (reachedDocument = true);
    document.addEventListener('keydown', listener);
    try {
      input().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      expect(reachedDocument).toBe(true);
    } finally {
      document.removeEventListener('keydown', listener);
    }
  });

  it('clears via the clear button when clearable', () => {
    component.clearable = true;
    component.writeValue('u1');
    let changed = 'sentinel';
    component.registerOnChange((v: string) => (changed = v));
    fixture.detectChanges();
    const clear: HTMLButtonElement = fixture.nativeElement.querySelector('.ds-select__clear');
    expect(clear).toBeTruthy();
    clear.click();
    fixture.detectChanges();
    expect(changed).toBe('');
  });

  it('autoReset: emits the pick but keeps no selection', () => {
    // Action-picker mode — the responsibility row dialog's "add process"
    // picker consumes each pick and the control returns to the placeholder,
    // so a consumed option re-entering the list can't resurface as a ghost
    // selection.
    component.autoReset = true;
    let picked = '';
    let modeled = 'sentinel';
    component.valueChange.subscribe((v: string) => (picked = v));
    component.registerOnChange((v: string) => (modeled = v));
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    optionEls()[0].click();
    fixture.detectChanges();
    expect(picked).toBe('u1');
    expect(modeled).toBe('');
    expect(input().value).toBe('');
  });

  it('shows the empty state when nothing matches', () => {
    input().dispatchEvent(new Event('focus'));
    input().value = 'zzzzz';
    input().dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(optionEls().length).toBe(0);
    expect(document.body.querySelector('.ds-select__empty')).toBeTruthy();
  });

  // A transformed ancestor (the quick-create sheet) makes itself the
  // containing block of a fixed panel and clips it with its overflow; the
  // panel escapes by living in the body while open.
  it('renders the open panel in the body, outside any container', () => {
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    const panel = document.body.querySelector('.ds-select__panel') as HTMLElement;
    expect(panel.parentNode).toBe(document.body);
    expect(fixture.nativeElement.contains(panel)).toBeFalse();
  });

  // `bottom` counts from a containing block whose height iOS changes with the
  // keyboard up, which floated the list away from the control.
  it('hangs a list opened upward from the control by top, not bottom', () => {
    const control = fixture.nativeElement.querySelector('.ds-select__control') as HTMLElement;
    const vv = window.visualViewport;
    const visibleBottom = vv ? vv.offsetTop + vv.height : window.innerHeight;
    const controlTop = visibleBottom - 40;
    spyOn(control, 'getBoundingClientRect').and.returnValue(new DOMRect(10, controlTop, 200, 36));
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    const panel = document.body.querySelector('.ds-select__panel') as HTMLElement;
    expect(panel.style.bottom).toBe('');
    expect(panel.style.top).toBe(`${controlTop - 4}px`);
    expect(panel.style.translate).toContain('-100%');
  });

  // WebKit measures rects from the visual viewport and places fixed boxes from
  // the layout viewport: with the iOS keyboard up a raw rect is off by offsetTop.
  it('places the list in fixed-box coordinates, not raw rect coordinates', () => {
    const control = fixture.nativeElement.querySelector('.ds-select__control') as HTMLElement;
    spyOn(Element.prototype, 'getBoundingClientRect').and.callFake(function (this: Element) {
      return this === control ? new DOMRect(10, -100, 200, 36) : new DOMRect(0, -150, 0, 0);
    });
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    const panel = document.body.querySelector('.ds-select__panel') as HTMLElement;
    expect(panel.style.top).toBe('90px');
  });

  // The picker around it is OnPush: a viewport event marks nothing dirty, so the
  // list must update itself rather than wait for the next keystroke.
  it('moves the open list on a viewport event, without a host change detection', () => {
    const control = fixture.nativeElement.querySelector('.ds-select__control') as HTMLElement;
    const rect = spyOn(control, 'getBoundingClientRect').and.returnValue(new DOMRect(10, 100, 200, 36));
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    rect.and.returnValue(new DOMRect(10, 50, 200, 36));
    window.dispatchEvent(new Event('resize'));
    const panel = document.body.querySelector('.ds-select__panel') as HTMLElement;
    expect(panel.style.top).toBe('90px');
  });

  it('treats a press on an option as inside, and leaves nothing behind on close', () => {
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    const opt = optionEls()[0];
    opt.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    fixture.detectChanges();
    expect(document.body.querySelector('.ds-select__panel')).toBeTruthy();
    opt.click();
    fixture.detectChanges();
    expect(document.body.querySelector('.ds-select__panel')).toBeNull();
  });
});

describe('SelectComponent with headings', () => {
  let fixture: ComponentFixture<SelectComponent>;
  let component: SelectComponent;
  const GROUPED: DsSelectOption[] = [
    { value: 'y2026', label: 'Рік 2026', heading: true },
    { value: '2026-11', label: 'Листопад 2026' },
    { value: '2026-10', label: 'Жовтень 2026' },
    { value: 'y2025', label: 'Рік 2025', heading: true },
    { value: '2025-12', label: 'Грудень 2025' },
  ];

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SelectComponent, TranslateModule.forRoot()],
    }).compileComponents();
    fixture = TestBed.createComponent(SelectComponent);
    component = fixture.componentInstance;
    component.options = GROUPED;
    fixture.detectChanges();
  });

  afterEach(() => fixture.destroy());

  function input(): HTMLInputElement {
    return fixture.nativeElement.querySelector('.ds-select__input');
  }
  function key(k: string): void {
    input().dispatchEvent(new KeyboardEvent('keydown', { key: k }));
    fixture.detectChanges();
  }

  it('renders headings as titles, not options', () => {
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    expect(document.body.querySelectorAll('.ds-select__heading').length).toBe(2);
    expect(document.body.querySelectorAll('.ds-select__option').length).toBe(3);
  });

  it('starts on the first option and steps over headings with the arrows', () => {
    let changed = '';
    component.registerOnChange((v: string) => (changed = v));
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    key('ArrowDown'); // Листопад -> Жовтень
    key('ArrowDown'); // over "Рік 2025" -> Грудень
    key('Enter');
    expect(changed).toBe('2025-12');
  });

  it('never lands on the heading above the first option', () => {
    let changed = '';
    component.registerOnChange((v: string) => (changed = v));
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    key('ArrowUp');
    key('Enter');
    expect(changed).toBe('2026-11');
  });

  it('hides headings while the user types', () => {
    input().dispatchEvent(new Event('focus'));
    input().value = '2025';
    input().dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(document.body.querySelectorAll('.ds-select__heading').length).toBe(0);
    expect(document.body.querySelectorAll('.ds-select__option').length).toBe(1);
  });
});

describe('SelectComponent in remote mode', () => {
  let fixture: ComponentFixture<SelectComponent>;
  let component: SelectComponent;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SelectComponent, TranslateModule.forRoot()],
    }).compileComponents();
    fixture = TestBed.createComponent(SelectComponent);
    component = fixture.componentInstance;
    component.remote = true;
    component.options = OPTIONS;
    component.emptyText = 'Type two letters';
    fixture.detectChanges();
  });
  afterEach(() => fixture.destroy());

  const input = (): HTMLInputElement => fixture.nativeElement.querySelector('.ds-select__input');

  it('emits the query and shows the host options unfiltered', () => {
    const queries: string[] = [];
    component.queryChange.subscribe((q) => queries.push(q));
    input().dispatchEvent(new Event('focus'));
    input().value = 'zzz';
    input().dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(queries).toEqual(['zzz']);
    expect(document.body.querySelectorAll('.ds-select__option').length).toBe(3);
  });

  it('shows the host empty text', () => {
    component.options = [];
    input().dispatchEvent(new Event('focus'));
    fixture.detectChanges();
    expect(document.body.querySelector('.ds-select__empty')?.textContent?.trim()).toBe('Type two letters');
  });

  it('tells the host the text is gone when it closes', () => {
    const queries: string[] = [];
    component.queryChange.subscribe((q) => queries.push(q));
    input().dispatchEvent(new Event('focus'));
    input().value = 'ab';
    input().dispatchEvent(new Event('input'));
    input().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(queries).toEqual(['ab', '']);
  });
});
