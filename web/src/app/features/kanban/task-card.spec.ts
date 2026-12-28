import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideHttpClient } from '@angular/common/http';
import { TranslateModule } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { TaskCardComponent } from './task-card.component';

describe('TaskCardComponent', () => {
  const now = new Date(2026, 5, 10, 22, 0).getTime();
  const at = (day: number, h: number) => new Date(2026, 5, day, h, 0).toISOString();

  const render = (t: Partial<TaskSummary>, inputs: Record<string, unknown> = {}): HTMLElement => {
    TestBed.configureTestingModule({
      imports: [TaskCardComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient()],
    });
    const f = TestBed.createComponent(TaskCardComponent);
    f.componentRef.setInput('task', { id: 'T1', title: 'T1', status: 'in_progress', priority: 'low', tags: [], steps: [], ...t });
    f.componentRef.setInput('now', now);
    for (const [k, v] of Object.entries(inputs)) f.componentRef.setInput(k, v);
    f.detectChanges();
    return f.nativeElement as HTMLElement;
  };

  const cases: [string, Partial<TaskSummary>, string | null, boolean][] = [
    ['due later today', { deadline: at(10, 23) }, 'dueToday', true],
    ['due tomorrow within a day', { deadline: at(11, 9) }, 'dueTomorrow', true],
    ['due tomorrow, over a day away', { deadline: at(11, 23) }, 'dueTomorrow', false],
    ['due in three days', { deadline: at(13, 9) }, null, false],
    ['due today, handed in', { deadline: at(10, 23), status: 'awaiting_review' }, 'dueToday', false],
    ['due today, closed', { deadline: at(10, 23), status: 'closed' }, null, false],
  ];
  for (const [name, t, word, soon] of cases) {
    it(`deadline: ${name}`, () => {
      const el = render(t).querySelector('.tcard__meta--deadline')!;
      if (word) expect(el.textContent).toContain('kanban.card.' + word);
      else expect(el.textContent).not.toContain('kanban.card.');
      expect(el.classList.contains('tcard__meta--soon')).toBe(soon);
    });
  }

  it('marks a review the reviewer has kept past its time', () => {
    const el = render({ status: 'awaiting_review', deadline: at(5, 9), reviewRequestedAt: at(1, 9), reviewer: { name: 'R', email: 'r@example.com' } } as Partial<TaskSummary>);
    expect(el.textContent).toContain('kanban.card.reviewOverdue');
  });

  it('offers the answer only to whoever the task waits for', () => {
    expect(render({ status: 'awaiting_acceptance' }).querySelector('.tcard__answer')).toBeNull();
    TestBed.resetTestingModule();
    expect(render({ status: 'awaiting_acceptance' }, { decision: 'accept' }).querySelector('.tcard__answer')!.textContent).toContain('myTasks.accept.take');
    TestBed.resetTestingModule();
    expect(render({ status: 'awaiting_review' }, { decision: 'review' }).querySelector('.tcard__answer')!.textContent).toContain('myTasks.review.accept');
  });

  it('names the icon-only send-back button', () => {
    const back = (decision: string) => render({}, { decision }).querySelector('.tcard__answer .ds-btn--icon')!.getAttribute('aria-label');
    expect(back('accept')).toBe('myTasks.accept.return');
    TestBed.resetTestingModule();
    expect(back('review')).toBe('myTasks.review.return');
  });

  it('never shows a raw run id', () => {
    expect(render({ linkedRunId: 'RUN-abc123' }).querySelector('.tcard__run')!.textContent).toContain('kanban.card.run');
  });
});
