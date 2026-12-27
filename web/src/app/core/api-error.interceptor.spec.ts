import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { environment } from '../../environments/environment';
import { ToastService } from '../../ui/primitives/toast.service';
import { apiErrorInterceptor, ownOneCState, resetApiErrorDedupe } from './api-error.interceptor';

describe('apiErrorInterceptor and a caller that shows 1C itself', () => {
  let http: HttpClient;
  let ctl: HttpTestingController;
  let danger: jasmine.Spy;

  beforeEach(() => {
    resetApiErrorDedupe();
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [provideHttpClient(withInterceptors([apiErrorInterceptor])), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpClient);
    ctl = TestBed.inject(HttpTestingController);
    danger = spyOn(TestBed.inject(ToastService), 'danger');
  });
  afterEach(() => ctl.verify());

  const url = environment.apiBase + '/payment-request-form/context';
  const fail = (status: number, code: string) =>
    ctl.expectOne(url).flush({ code, error: 'x' }, { status, statusText: 'x' });

  it('stays quiet on an onec_ outage for a flagged request', () => {
    http.get(url, { context: ownOneCState() }).subscribe({ error: () => undefined });
    fail(502, 'onec_unavailable');
    expect(danger).not.toHaveBeenCalled();
  });

  it('still toasts other server errors of a flagged request', () => {
    http.get(url, { context: ownOneCState() }).subscribe({ error: () => undefined });
    fail(500, 'db_error');
    expect(danger).toHaveBeenCalledTimes(1);
  });

  it('toasts an onec_ outage for an unflagged request', () => {
    http.get(url).subscribe({ error: () => undefined });
    fail(503, 'onec_disabled');
    expect(danger).toHaveBeenCalledTimes(1);
  });
});
