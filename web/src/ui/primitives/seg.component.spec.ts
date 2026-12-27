import { Component, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { DsSegOption, SegComponent } from './seg.component';

@Component({
  standalone: true,
  imports: [SegComponent],
  template: `<ds-seg [options]="options" [value]="value()" [manual]="manual()" (change)="value.set($event)" />`,
})
class HostComponent {
  readonly options: DsSegOption[] = [
    { value: 'a', label: 'A' }, { value: 'b', label: 'B' }, { value: 'c', label: 'C' },
  ];
  readonly value = signal('a');
  readonly manual = signal(false);
}

describe('SegComponent keyboard', () => {
  let fixture: ComponentFixture<HostComponent>;
  const radios = () => Array.from(
    (fixture.nativeElement as HTMLElement).querySelectorAll<HTMLElement>('[role="radio"]'));
  const press = (key: string, init: KeyboardEventInit = {}) => {
    document.activeElement!.dispatchEvent(
      new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...init }));
    fixture.detectChanges();
  };

  beforeEach(() => {
    fixture = TestBed.createComponent(HostComponent);
    document.body.appendChild(fixture.nativeElement);
    fixture.detectChanges();
    radios()[0].focus();
  });

  it('is one tab stop, on the chosen option', () => {
    expect(radios().map((r) => r.tabIndex)).toEqual([0, -1, -1]);
    press('ArrowRight');
    expect(radios().map((r) => r.tabIndex)).toEqual([-1, 0, -1]);
  });

  it('falls back to the first option when the value names none', () => {
    fixture.componentInstance.value.set('zzz');
    fixture.detectChanges();
    expect(radios().map((r) => r.tabIndex)).toEqual([0, -1, -1]);
  });

  it('moves and chooses with arrows, wrapping, and with Home / End', () => {
    const at = () => [fixture.componentInstance.value(), document.activeElement?.textContent?.trim()];
    press('ArrowLeft'); expect(at()).toEqual(['c', 'C']);
    press('ArrowDown'); expect(at()).toEqual(['a', 'A']);
    press('End'); expect(at()).toEqual(['c', 'C']);
    press('Home'); expect(at()).toEqual(['a', 'A']);
  });

  it('only moves the focus when manual', () => {
    fixture.componentInstance.manual.set(true);
    fixture.detectChanges();
    press('ArrowRight');
    expect(document.activeElement).toBe(radios()[1]);
    expect(fixture.componentInstance.value()).toBe('a');
    radios()[1].click();
    expect(fixture.componentInstance.value()).toBe('b');
  });

  it('leaves browser shortcuts alone', () => {
    press('ArrowRight', { altKey: true });
    expect(fixture.componentInstance.value()).toBe('a');
  });
});
