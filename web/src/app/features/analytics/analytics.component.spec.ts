import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { TranslationService } from '../../core/i18n/translation.service';
import { AnalyticsComponent } from './analytics.component';

describe('Analytics recovery', () => {
  let fixture: ComponentFixture<AnalyticsComponent>;
  let http: HttpTestingController;
  const root = () => fixture.nativeElement as HTMLElement;
  const url = '/api/v1/analytics/';
  const failure = { status: 503, statusText: 'Unavailable' };
  const summary = {
    windowDays: 30, taskCompletionRate30d: 0.04, avgTimeToCloseDays: 3,
    activeEscalations: { l1: 1, l2: 2, l3: 3 }, bpScoreDistribution: { '0_3': 0, '4_6': 0, '7': 0 },
    topBlockers: [], overdueByUnit: [],
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [AnalyticsComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(AnalyticsComponent);
    fixture.detectChanges();
    http.expectOne('/api/v1/org/units').flush({ units: [] });
  });
  afterEach(() => http.verify({ ignoreCancelled: true }));

  function open(): void {
    http.expectOne(url + 'exec-dashboard').flush(summary);
    http.expectOne('/api/v1/bonuses').flush({ recent: [] });
    http.expectOne('/api/v1/kudos/leaderboard').flush({ entries: [] });
    http.expectOne(url + 'performance').flush({ rows: [], windowDays: 30 });
    fixture.detectChanges();
    http.expectOne(r => r.url === '/api/v1/projects').flush([]);
    http.expectOne(r => r.url === '/api/v1/people').flush([]);
  }

  it('cancels old reads and retries a failed summary without showing the previous visit', () => {
    open();
    const pending = http.expectOne(url + 'workload');
    fixture.destroy();
    expect(pending.cancelled).toBeTrue();
    fixture = TestBed.createComponent(AnalyticsComponent);
    fixture.detectChanges();
    http.expectOne(url + 'exec-dashboard').flush({}, failure);
    fixture.detectChanges();
    expect(root().querySelector('.anl__metric')).toBeNull();
    root().querySelector<HTMLButtonElement>('.anl__error button')!.click();
    http.expectOne(url + 'exec-dashboard').flush({}, failure);
  });

  it('retries only the failed section and preserves the changes period', () => {
    open();
    http.expectOne(url + 'workload').flush({}, failure);
    const changes = http.expectOne(r => r.url === url + 'task-changes');
    changes.flush({}, failure);
    fixture.detectChanges();
    root().querySelector<HTMLButtonElement>('.anl__error button')!.click();
    http.expectOne(url + 'workload').flush({ rows: [] });
    root().querySelector<HTMLButtonElement>('.tc__error button')!.click();
    http.expectOne(changes.request.urlWithParams).flush({}, failure);
    fixture.detectChanges();
    expect(root().querySelector('.anl__error')).toBeNull();
    http.expectNone(url + 'exec-dashboard');
    fixture.destroy();
  });

  it('shows monthly values in the current language and draws no bar for zero', () => {
    open();
    const i18n = TestBed.inject(TranslationService);
    i18n.lang.set('en');
    http.expectOne(url + 'trends').flush({
      months: ['2026-01', '2026-02'], windowMonths: 2, closures: [0, 7], escalations: [0, 0],
      onTimeRate: [0, 0.2], avgCloseDays: [0, 2], reopened: [0, 0],
    });
    http.expectOne(url + 'workload').flush({ rows: [{ email: 'alex@example.com', loadScore: 0, openCount: 0 }] });
    fixture.detectChanges();
    expect(root().querySelector('rect')?.getAttribute('height')).toBe('0');
    expect(root().querySelector('.anl__load-fill')?.getAttribute('style')).toContain('0%');
    expect(root().querySelector('.anl__trend-axis')?.textContent).toContain('Jan');
    expect(root().querySelector('.anl__values dl')?.textContent).toContain('2026-027');
    i18n.lang.set('uk');
    fixture.detectChanges();
    expect(root().querySelector('.anl__trend-axis')?.textContent).toContain(new Intl.DateTimeFormat('uk', { month: 'short' }).format(new Date(2026, 0, 1)));
    fixture.destroy();
  });
});
