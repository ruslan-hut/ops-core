import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { MultiSelectComponent } from './multi-select.component';

describe('MultiSelectComponent', () => {
  let fixture: ComponentFixture<MultiSelectComponent>;
  let cmp: MultiSelectComponent;
  let emitted: string[][];

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [MultiSelectComponent, TranslateModule.forRoot()] });
    fixture = TestBed.createComponent(MultiSelectComponent);
    cmp = fixture.componentInstance;
    cmp.options = [
      { value: 'a', label: 'Alpha' },
      { value: 'b', label: 'Beta' },
    ];
    cmp.value = ['a'];
    emitted = [];
    cmp.valueChange.subscribe((v) => emitted.push(v));
    fixture.detectChanges();
  });

  it('renders a chip per picked value, by its label', () => {
    const chips = fixture.nativeElement.querySelectorAll('.ds-ms__chip-label');
    expect([...chips].map((c: Element) => c.textContent?.trim())).toEqual(['Alpha']);
  });

  it('offers only what is not picked yet', () => {
    expect((cmp as any).remaining().map((o: { value: string }) => o.value)).toEqual(['b']);
  });

  it('appends a pick and ignores a repeat', () => {
    (cmp as any).pick('b');
    (cmp as any).pick('a');
    expect(emitted).toEqual([['a', 'b']]);
  });

  it('removes a chip', () => {
    fixture.nativeElement.querySelector('.ds-ms__chip-x').click();
    expect(emitted).toEqual([[]]);
  });

  it('shows a value without an option under its raw text', () => {
    cmp.value = ['zzz'];
    fixture.componentRef.setInput('value', ['zzz']);
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.ds-ms__chip-label').textContent.trim()).toBe('zzz');
  });
});
