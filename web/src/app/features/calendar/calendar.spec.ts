import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { CalendarComponent } from './calendar.component';

describe('Calendar', () => {
  let fixture: ComponentFixture<CalendarComponent>;
  let http: HttpTestingController;
  const root = () => fixture.nativeElement as HTMLElement;
  const request = () => http.expectOne(r => r.url.includes('/calendar/events?'));
  const click = (selector: string) => {
    root().querySelector<HTMLButtonElement>(selector)!.click();
    fixture.detectChanges();
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [CalendarComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(CalendarComponent);
    fixture.componentInstance['monthCursor'].set(new Date(2027, 0, 1));
    fixture.componentInstance['selectedDay'].set('2027-01-31');
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  it('uses the entire grid and the same long ranges in the cells and day panel', () => {
    const first = request();
    click('.cal__nav ds-button:last-child button');
    expect(first.cancelled).toBeTrue();
    const feb = request();
    expect(feb.request.url).toContain('from=2027-02-01&to=2027-03-14');
    feb.flush({ events: [
      { type: 'deadline', date: '2026-03-10', endDate: '2027-03-14', refType: 'task', refId: 'T1', title: 'Long' },
    ] });
    fixture.detectChanges();
    expect(root().querySelectorAll('.cal__cell--has-events').length).toBe(42);
    expect(root().querySelector('[aria-pressed="true"].cal__cell')?.textContent?.trim()).toBe('28');
    expect(root().querySelector('button.cal__event')?.textContent).toContain('Long');
    click('.cal__cell:last-child');
    expect(root().querySelector('.cal__panel-day')?.textContent).toContain('14');
    expect(root().querySelector('.cal__event')?.textContent).toContain('Long');
  });

  it('does not present a failed day as empty or a birthday as a link', () => {
    request().flush(null, { status: 503, statusText: 'Unavailable' });
    fixture.detectChanges();
    expect(root().textContent).not.toContain('calendar.empty');
    click('.cal__failed button');
    expect(root().textContent).not.toContain('calendar.empty');
    fixture.componentInstance['showAllTypes'].set(true);
    request().flush({ events: [
      { date: '2027-01-31', type: 'birthday', title: 'Birthday', refType: 'user', refId: 'U1' },
    ] });
    fixture.detectChanges();
    expect(root().querySelector('.cal__event')?.textContent).toContain('Birthday');
    expect(root().querySelector('button.cal__event')).toBeNull();
  });
});
