import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';
import { PersonPickerComponent, DsPerson, DsPersonRef } from './person-picker.component';

const PEOPLE: DsPerson[] = [
  { email: 'managerofproduct@x.com', name: 'Артеменко Ксенія Андріївна', hint: 'Product' },
  { email: 'manager.proc@x.com', name: 'Поліщук Олександр Віталійович' },
  { email: 'roman@x.com', name: 'Роман Хоменко' },
];

describe('PersonPickerComponent', () => {
  let fixture: ComponentFixture<PersonPickerComponent>;
  let component: PersonPickerComponent;
  let emitted: DsPersonRef[][];

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [PersonPickerComponent, TranslateModule.forRoot()],
    }).compileComponents();
    fixture = TestBed.createComponent(PersonPickerComponent);
    component = fixture.componentInstance;
    component.people = PEOPLE;
    emitted = [];
    component.valueChange.subscribe((v) => emitted.push(v));
    fixture.detectChanges();
  });

  function setValue(v: DsPersonRef[]): void {
    fixture.componentRef.setInput('value', v);
    fixture.detectChanges();
  }
  function input(): HTMLInputElement {
    return fixture.nativeElement.querySelector('.ds-select__input');
  }
  function type(q: string): void {
    input().dispatchEvent(new Event('focus'));
    input().value = q;
    input().dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }
  function optionLabels(): string[] {
    return Array.from(document.body.querySelectorAll('.ds-select__option-label'))
      .map((el) => (el as HTMLElement).textContent!.trim());
  }

  it('finds a person by a word inside the name, in any order, or by email', () => {
    type('ксен');
    expect(optionLabels()).toEqual(['Артеменко Ксенія Андріївна']);
    type('ксенія артеменко');
    expect(optionLabels()).toEqual(['Артеменко Ксенія Андріївна']);
    type('manager.pr');
    expect(optionLabels()).toEqual(['Поліщук Олександр Віталійович']);
  });

  it('keeps the typed text visible', () => {
    type('олекс');
    expect(input().value).toBe('олекс');
  });

  it('leaves picked people out of the list and appends a pick', () => {
    setValue([{ email: 'roman@x.com', name: 'Роман Хоменко' }]);
    type('');
    expect(optionLabels()).not.toContain('Роман Хоменко');
    (document.body.querySelector('.ds-select__option') as HTMLElement).click();
    expect(emitted.at(-1)!.map((p) => p.email)).toEqual(['roman@x.com', 'managerofproduct@x.com']);
  });

  it('is controlled: the chips follow the input, not the last emit', () => {
    setValue([{ email: 'roman@x.com', name: 'Роман Хоменко' }]);
    type('');
    (document.body.querySelector('.ds-select__option') as HTMLElement).click();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelectorAll('.ds-pp__chip').length).toBe(1);
  });

  it('does not let removals go below minItems', () => {
    fixture.componentRef.setInput('minItems', 1);
    setValue([{ email: 'roman@x.com', name: 'Роман Хоменко' }]);
    expect(fixture.nativeElement.querySelector('.ds-pp__chip-x')).toBeNull();
    setValue([
      { email: 'roman@x.com', name: 'Роман Хоменко' },
      { email: 'manager.proc@x.com', name: 'Поліщук Олександр Віталійович' },
    ]);
    (fixture.nativeElement.querySelector('.ds-pp__chip-x') as HTMLElement).click();
    expect(emitted.at(-1)!.map((p) => p.email)).toEqual(['manager.proc@x.com']);
  });

  it('single mode replaces the person', () => {
    fixture.componentRef.setInput('multiple', false);
    fixture.componentRef.setInput('replaceable', true);
    setValue([{ email: 'roman@x.com', name: 'Роман Хоменко' }]);
    type('поліщук');
    (document.body.querySelector('.ds-select__option') as HTMLElement).click();
    expect(emitted.at(-1)!.map((p) => p.email)).toEqual(['manager.proc@x.com']);
  });
});
