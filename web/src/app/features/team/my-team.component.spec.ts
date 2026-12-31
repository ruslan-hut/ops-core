import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';
import { AnalyticsStore } from '../../state/analytics.store';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { MyTeamComponent } from './my-team.component';

function render(failure?: 'people' | 'workload') {
  const people = [{ name: 'Alex', email: 'alex@example.com' }];
  const offline = throwError(() => new Error('offline'));
  const loadMyTeam = jasmine.createSpy().and.returnValue(failure === 'people' ? offline : of(people));
  const loadWorkload = jasmine.createSpy().and.returnValue(failure === 'workload' ? offline : of({ rows: [] }));
  TestBed.configureTestingModule({
    imports: [MyTeamComponent, TranslateModule.forRoot()],
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { isChief: () => true } },
      { provide: OrgStore, useValue: { units: () => [], ensureLoaded: () => of([]) } },
      { provide: UsersStore, useValue: { myTeam: () => people, loadMyTeam } },
      { provide: AnalyticsStore, useValue: { workload: () => ({ rows: [] }), loadWorkload } },
    ],
  });
  const fixture = TestBed.createComponent(MyTeamComponent);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const retry = () => {
    el.querySelector<HTMLButtonElement>('.mt__notice button')!.click();
    fixture.detectChanges();
  };
  return { el, loadMyTeam, loadWorkload, retry };
}

describe('MyTeamComponent', () => {
  it('shows an error instead of stale people or an empty team and retries only the roster', () => {
    const { el, loadMyTeam, loadWorkload, retry } = render('people');
    expect(el.textContent).toContain('team.myTeam.peopleError');
    expect(el.textContent).not.toContain('team.myTeam.empty');
    expect(el.textContent).not.toContain('Alex');
    loadMyTeam.and.returnValue(of([]));
    retry();
    expect(el.textContent).toContain('Alex');
    expect(loadWorkload).toHaveBeenCalledTimes(1);
  });

  it('distinguishes unavailable workload from a successful report with no assignments', () => {
    const { el, loadMyTeam, loadWorkload, retry } = render('workload');
    const counts = () => Array.from(el.querySelectorAll('td.ds-table__num'), td => td.textContent?.trim());
    expect(el.textContent).toContain('Alex');
    expect(counts()).toEqual(['—', '—', '—']);
    loadWorkload.and.returnValue(of({ rows: [] }));
    retry();
    expect(counts()).toEqual(['0', '0', '0']);
    expect(loadMyTeam).toHaveBeenCalledTimes(1);
  });

  it('provides one named link per action in each layout', () => {
    const { el } = render();
    for (const selector of ['.mt__actions-in', '.mt__card-actions']) {
      const actions = el.querySelectorAll(selector + ' :is(a,button)');
      expect(actions.length).toBe(2);
      actions.forEach(a => expect(a.getAttribute('aria-label')).toContain('Alex'));
    }
  });
});
