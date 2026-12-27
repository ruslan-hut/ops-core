import { Component, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';
import { EMPTY, Observable, of } from 'rxjs';

import { ApiService } from '../../core/api.service';
import { GoalBudgetHintComponent, GoalNoteComponent } from './goal-note.component';
import { GoalToolsComponent } from './goal-tools.component';
import { PeriodBudgetComponent } from './period-budget.component';

const quarter = {
  id: '2026-10-2026-12-PL', country: 'PL', months: ['2026-10', '2026-11', '2026-12'],
  total: 32000, currency: 'UAH', perMonth: 32000 / 3,
};

@Component({
  imports: [GoalNoteComponent, GoalBudgetHintComponent, GoalToolsComponent],
  template: `
    <div style="position: relative">
      <op-goal-budget-hint [month]="month()" country="PL" />
      <op-goal-note [month]="month()" country="PL" (pressed)="gt.openNote($event)" />
      <p>outside</p>
      <op-goal-tools #gt [month]="month()" />
    </div>
  `,
})
class HostComponent {
  readonly month = signal('2026-11');
}

describe('goal tools', () => {
  let api: jasmine.SpyObj<ApiService>;
  let f: ComponentFixture<HostComponent>;
  const q = <T extends HTMLElement>(css: string): T | null => f.nativeElement.querySelector(css);
  const settle = async (): Promise<void> => { f.detectChanges(); await f.whenStable(); f.detectChanges(); };

  beforeEach(async () => {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['get', 'put', 'post']);
    api.get.and.callFake(<T>(path: string, params?: Record<string, string | undefined>): Observable<T> => {
      if (path.endsWith('/quarters')) return of({ quarters: [quarter] } as T);
      const all = [{ month: '2026-10', country: 'PL', text: 'first' }, { month: '2026-11', country: 'PL', text: 'second' }];
      return of({ notes: all.filter((n) => n.month.startsWith(params?.['month'] ?? '')) } as T);
    });
    await TestBed.configureTestingModule({
      imports: [HostComponent, TranslateModule.forRoot()],
      providers: [{ provide: ApiService, useValue: api }],
    }).compileComponents();
    f = TestBed.createComponent(HostComponent);
    await settle();
  });

  it('marks a month that came from a period budget', () => {
    expect(q('.gbh')?.textContent).toBe('÷3');
  });

  it('opens the comment under its cell, and the same cell closes it', async () => {
    const cell = q('.gnote')!;
    expect(cell.textContent).toBe('second');
    cell.click();
    await settle();
    expect(q<HTMLTextAreaElement>('textarea')!.value).toBe('second');
    expect(q('.gt__pop')!.getBoundingClientRect().top).toBeCloseTo(cell.getBoundingClientRect().bottom + 6, 0);
    cell.click();
    await settle();
    expect(q('.gt__pop')).toBeNull();
  });

  it('closes on a click past it and not on one inside', async () => {
    q('.gnote')!.click();
    await settle();
    q('textarea')!.click();
    await settle();
    expect(q('.gt__pop')).not.toBeNull();
    q('p')!.click();
    await settle();
    expect(q('.gt__pop')).toBeNull();
  });

  it('saves the comment and shows it in the cell', async () => {
    api.put.and.returnValue(of({ month: '2026-11', country: 'PL', text: 'changed' }));
    q('.gnote')!.click();
    await settle();
    const area = q<HTMLTextAreaElement>('textarea')!;
    area.value = ' changed ';
    area.dispatchEvent(new Event('input'));
    q('.gt__foot button')!.click();
    await settle();
    expect(api.put).toHaveBeenCalledWith('/influence/country-notes/2026-11/PL', { text: 'changed' });
    expect(q('.gt__pop')).toBeNull();
    expect(q('.gnote')!.textContent).toBe('changed');
  });

  it('a year reads all its comments and offers no editing', async () => {
    f.componentInstance.month.set('2026');
    await settle();
    expect(q('.gbh')).toBeNull();
    q('.gnote')!.click();
    await settle();
    expect(q('textarea')).toBeNull();
    expect(q('.gt__pop')!.textContent).toContain('first');
    expect(q('.gt__pop')!.textContent).toContain('second');
  });
});

describe('period budget form', () => {
  let api: jasmine.SpyObj<ApiService>;
  let f: ComponentFixture<PeriodBudgetComponent>;

  beforeEach(async () => {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['get', 'post']);
    api.get.and.returnValue(EMPTY);
    await TestBed.configureTestingModule({
      imports: [PeriodBudgetComponent, TranslateModule.forRoot()],
      providers: [{ provide: ApiService, useValue: api }],
    }).compileComponents();
    f = TestBed.createComponent(PeriodBudgetComponent);
    f.componentRef.setInput('month', '2026-11');
    f.componentRef.setInput('country', 'PL');
    f.detectChanges();
    await f.whenStable();
  });

  const type = (index: number, value: string): void => {
    const el = f.nativeElement.querySelectorAll('input')[index] as HTMLInputElement;
    el.value = value;
    el.dispatchEvent(new Event('input'));
  };

  it('asks for the sum before sending anything', () => {
    f.componentInstance.submit();
    f.detectChanges();
    expect(api.post).not.toHaveBeenCalled();
    expect(f.nativeElement.querySelector('[role=alert]').textContent).toContain('errors.need');
  });

  it('sends the quarter of the month on screen, as typed', () => {
    api.post.and.returnValue(of(quarter));
    let saved = 0;
    f.componentInstance.saved.subscribe(() => saved++);
    type(0, '32 000');
    type(1, '0,14');
    f.componentInstance.submit();
    expect(api.post).toHaveBeenCalledWith('/influence/quarters', {
      country: 'PL', from: '2026-10', to: '2026-12', total: 32000, cpv: 0.14, views: undefined, note: '',
    });
    expect(saved).toBe(1);
  });
});
