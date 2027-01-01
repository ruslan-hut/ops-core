import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { MeStore } from '../../state/me.store';
import { VacationsStore } from '../../state/vacations.store';
import { MeComponent } from './me.component';

describe('Personal dashboard', () => {
  let fixture: ComponentFixture<MeComponent>;
  let http: HttpTestingController;
  const root = () => fixture.nativeElement as HTMLElement;
  const dashboard = '/api/v1/me/dashboard';
  const vacations = '/api/v1/vacation-requests';
  const sicks = '/api/v1/sick-records';
  const failure = { status: 503, statusText: 'Unavailable' };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [MeComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(MeComponent);
    fixture.detectChanges();
    http.expectOne('/api/v1/telegram').flush({ enabled: false });
  });
  afterEach(() => http.verify({ ignoreCancelled: true }));

  function showDashboard(): void {
    http.expectOne(dashboard).flush({
      profile: { name: 'Alex', email: 'alex@example.com', hireDate: '2024-01-05' },
      metrics: {}, vacation: {}, sick: {}, achievements: [], upcomingDeadlines: [],
      birthdaysThisWeek: [], recentKudos: [], myRuns: [], myLearnings: [], escalations: { iInitiated: [], onMe: [] },
    });
    fixture.detectChanges();
  }

  it('drops stale data on failed refresh and retries', () => {
    showDashboard();
    const store = fixture.debugElement.injector.get(MeStore);
    store.load();
    const older = http.expectOne(dashboard);
    store.load();
    expect(older.cancelled).toBeTrue();
    http.expectOne(dashboard).flush({}, failure);
    fixture.detectChanges();
    expect(root().textContent).not.toContain('Alex');
    root().querySelector<HTMLButtonElement>('.me__error button')!.click();
    showDashboard();
    expect(root().querySelector('h1')?.textContent).toContain('Alex');
    fixture.destroy();
  });

  it('isolates and retries vacation and sick histories independently', () => {
    showDashboard();
    expect(fixture.debugElement.injector.get(VacationsStore)).not.toBe(TestBed.inject(VacationsStore));
    http.expectOne(vacations).flush({}, failure);
    http.expectOne(sicks).flush({}, failure);
    fixture.detectChanges();
    const retries = root().querySelectorAll<HTMLButtonElement>('op-me-leave [role=alert] + ds-button button');
    expect(retries.length).toBe(2);
    retries[0].click();
    http.expectOne(vacations).flush([]);
    fixture.detectChanges();
    expect(root().textContent).not.toContain('me.vacationLoadFailed');
    expect(root().textContent).toContain('me.sickLoadFailed');
    retries[1].click();
    http.expectOne(sicks).flush([]);
    fixture.detectChanges();
    expect(root().textContent).not.toContain('me.sickLoadFailed');
    fixture.destroy();
  });
});
