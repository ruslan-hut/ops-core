import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { AccessBlockComponent, DsAccessOption } from './access-block.component';

describe('AccessBlockComponent', () => {
  const options: DsAccessOption[] = [
    { value: '', icon: 'lock_open', labelKey: 'a', hintKey: 'a.h' },
    { value: 'restricted', icon: 'lock', labelKey: 'b', hintKey: 'b.h', closed: true },
  ];
  let fixture: ComponentFixture<AccessBlockComponent>;
  const el = () => fixture.nativeElement as HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [AccessBlockComponent, TranslateModule.forRoot()] });
    fixture = TestBed.createComponent(AccessBlockComponent);
    fixture.componentRef.setInput('options', options);
    fixture.detectChanges();
  });

  it('offers every option as a radio and reports the choice', () => {
    const radios = el().querySelectorAll<HTMLInputElement>('input[type=radio]');
    expect(radios.length).toBe(2);
    expect(radios[0].checked).toBeTrue();
    radios[1].click();
    fixture.detectChanges();
    expect(fixture.componentInstance.value()).toBe('restricted');
    expect(el().querySelector('.ds-ab__opt--closed')).not.toBeNull();
  });

  it('read-only shows the current choice alone, with nothing to press', () => {
    fixture.componentRef.setInput('readonly', true);
    fixture.componentRef.setInput('value', 'restricted');
    fixture.detectChanges();
    expect(el().querySelectorAll('input').length).toBe(0);
    expect(el().querySelectorAll('.ds-ab__opt').length).toBe(1);
    expect(el().querySelector('.ds-ab__label')?.textContent).toContain('b');
  });

  it('explains only the current choice', () => {
    fixture.componentRef.setInput('value', 'restricted');
    fixture.detectChanges();
    const meaning = el().querySelectorAll('.ds-ab__meaning');
    expect(meaning.length).toBe(1);
    expect(meaning[0].textContent).toContain('b.h');
  });
});
