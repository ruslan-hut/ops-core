import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { PersonDetailComponent } from './person-detail.component';

describe('Person detail', () => {
  let fixture: ComponentFixture<PersonDetailComponent>;
  let http: HttpTestingController;
  const root = () => fixture.nativeElement as HTMLElement;
  const path = '/api/v1/analytics/person/';
  const approved = '/api/v1/vacation-requests?status=approved';
  const failure = { status: 503, statusText: 'Unavailable' };
  const profile = {
    name: 'Alex', email: 'alex@example.com', windowDays: 30, workload: {}, performance: {},
    recentClosures: [], activeEscalations: [],
  };
  const tasks = (state: string) => http.expectOne(r => r.params.get('state') === state && !r.params.has('dueFrom'));

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [PersonDetailComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(PersonDetailComponent);
    fixture.componentRef.setInput('email', profile.email);
    fixture.detectChanges();
    http.expectOne(path + 'alex%40example.com?window=30').flush(profile);
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  it('clears the previous identity and cancels outstanding reads on route reuse', () => {
    const active = tasks('active');
    const vacations = http.expectOne(approved);
    fixture.componentRef.setInput('email', 'taylor@example.com');
    fixture.componentRef.setInput('from', 'team');
    fixture.detectChanges();
    expect(active.cancelled && vacations.cancelled).toBeTrue();
    expect(root().textContent).not.toContain('Alex');
    expect(root().querySelector('ds-page a')?.getAttribute('href')).toBe('/team');
    http.expectOne(path + 'taylor%40example.com?window=30').flush({}, { status: 404, statusText: 'Not Found' });
    fixture.detectChanges();
    expect(root().textContent).toContain('people.notFound');
  });

  it('retries closed tasks when there are no active rows', () => {
    tasks('active').flush({ items: [], total: 0 });
    http.expectOne(approved).flush([]);
    fixture.detectChanges();
    root().querySelector<HTMLButtonElement>('ds-toggle-chip button')!.click();
    tasks('closed').flush({}, failure);
    fixture.detectChanges();
    expect(root().textContent).not.toContain('people.openTasksEmpty');
    expect(root().textContent).toContain('people.closedFailed');
    root().querySelector<HTMLButtonElement>('.ppl__more button')!.click();
    tasks('closed').flush({ items: [], total: 0 });
    fixture.detectChanges();
    expect(root().textContent).not.toContain('people.closedFailed');
  });

  it('retries a failed conflict check and includes deadlines beyond the first 100', () => {
    tasks('active').flush({ items: [], total: 0 });
    http.expectOne(approved).flush({}, failure);
    fixture.detectChanges();
    expect(root().textContent).toContain('people.conflictsFailed');
    root().querySelector<HTMLButtonElement>('[role=alert] + ds-button button')!.click();
    http.expectOne(approved).flush([{
      id: 'v', userEmail: profile.email, status: 'approved', startDate: '2099-01-01', endDate: '2099-01-05',
    }]);
    const page = (offset: number) => http.expectOne(r => r.params.has('dueFrom') && r.params.get('offset') === String(offset));
    const deadline = '2099-01-02T10:00:00Z';
    page(0).flush({ total: 101, items: Array.from({ length: 100 }, (_, id) => ({ id: String(id), deadline })) });
    page(100).flush({ total: 101, items: [{ id: 'last', title: 'Final review', deadline }] });
    fixture.detectChanges();
    expect(root().textContent).toContain('Final review');
    expect(root().querySelectorAll('.ppl__conflict li').length).toBe(101);
  });

  it('keeps focus and drops an older period request during keyboard navigation', () => {
    tasks('active').flush({ items: [], total: 0 });
    http.expectOne(approved).flush([]);
    const radios = root().querySelectorAll<HTMLButtonElement>('.ppl__perf-head [role=radio]');
    const right = () => document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    radios[1].focus();
    right();
    fixture.detectChanges();
    const pending = http.expectOne(path + 'alex%40example.com?window=90');
    expect(document.activeElement).toBe(radios[2]);
    right();
    expect(pending.cancelled).toBeTrue();
    http.expectOne(path + 'alex%40example.com?window=7').flush({ ...profile, windowDays: 7 });
    fixture.detectChanges();
    expect(document.activeElement).toBe(radios[0]);
  });
});
