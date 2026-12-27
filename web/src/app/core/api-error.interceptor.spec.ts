import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { environment } from '../../environments/environment';
import { ToastService } from '../../ui/primitives/toast.service';
import { apiErrorInterceptor, ownFailure, ownOneCState, resetApiErrorDedupe } from './api-error.interceptor';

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

  const move = environment.apiBase + '/tasks/T1/move';
  const failMove = () => ctl.expectOne(move).flush({}, { status: 503, statusText: 'x' });

  it('says every task change that was not saved, with no reload to press', () => {
    for (let i = 0; i < 2; i++) {
      http.post(move, {}).subscribe({ error: () => undefined });
      failMove();
    }
    expect(danger).toHaveBeenCalledTimes(2);
    expect(danger.calls.mostRecent().args[0]).toBe('errors.notSaved.server');
    expect(danger.calls.mostRecent().args[1].onAction).toBeUndefined();
  });

  it('leaves the failure to a caller that reports it itself', () => {
    http.post(move, {}, { context: ownFailure() }).subscribe({ error: () => undefined });
    failMove();
    expect(danger).not.toHaveBeenCalled();
  });

  it('keeps the reload toast for a failed read of tasks', () => {
    const list = environment.apiBase + '/tasks?open=1';
    http.get(list).subscribe({ error: () => undefined });
    ctl.expectOne(list).flush({}, { status: 503, statusText: 'x' });
    expect(danger.calls.mostRecent().args[0]).toBe('errors.server');
  });

  it('toasts an onec_ outage for an unflagged request', () => {
    http.get(url).subscribe({ error: () => undefined });
    fail(503, 'onec_disabled');
    expect(danger).toHaveBeenCalledTimes(1);
  });
});
