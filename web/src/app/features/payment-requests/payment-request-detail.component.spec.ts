import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { PaymentRequestDetailComponent } from './payment-request-detail.component';

describe('Payment request detail', () => {
  let fixture: ComponentFixture<PaymentRequestDetailComponent>;
  let http: HttpTestingController;
  const base = '/api/v1/payment-requests/';
  const root = () => fixture.nativeElement as HTMLElement;
  const toggle = () => root().querySelector<HTMLButtonElement>('.prd__toggle')!;
  const unavailable = { status: 503, statusText: 'Unavailable' };
  const absent = { status: 404, statusText: 'Not Found' };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [PaymentRequestDetailComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(PaymentRequestDetailComponent);
    fixture.componentRef.setInput('docked', true);
  });
  afterEach(() => http.verify());

  function open(ref: string, fail = false): void {
    fixture.componentRef.setInput('ref', ref);
    fixture.detectChanges();
    http.expectOne(base + ref).flush({ ref, number: ref, active: true, paymentMask: { account: '***' } });
    const history = http.expectOne(base + ref + '/history');
    if (fail) history.flush({}, unavailable);
    else history.flush({ events: [] });
    http.expectOne(base + ref + '/archive').flush({}, fail ? unavailable : absent);
    fixture.detectChanges();
  }

  it('cancels the reveal even when the same request is reopened', () => {
    open('a');
    toggle().click();
    const pending = http.expectOne(base + 'a/payment-details');
    open('b');
    expect(pending.cancelled).toBeTrue();
    open('a');
    expect(toggle().getAttribute('aria-expanded')).toBe('false');
    expect(root().textContent).toContain('***');
  });

  it('masks details again with the same focused control', () => {
    open('a');
    const button = toggle();
    button.focus();
    button.click();
    http.expectOne(base + 'a/payment-details').flush({ account: 'EXAMPLE' });
    fixture.detectChanges();
    expect(root().textContent).toContain('EXAMPLE');
    expect(document.activeElement).toBe(button);
    button.click();
    fixture.detectChanges();
    expect(root().textContent).not.toContain('EXAMPLE');
    expect(root().textContent).toContain('***');
    expect(document.activeElement).toBe(button);
  });

  it('retries the card together with its history and archive', () => {
    fixture.componentRef.setInput('ref', 'a');
    fixture.detectChanges();
    for (const suffix of ['', '/archive', '/history']) http.expectOne(base + 'a' + suffix).flush({}, absent);
    fixture.detectChanges();
    root().querySelector<HTMLButtonElement>('.prd__state button')!.click();
    open('a');
    expect(root().textContent).not.toContain('paymentRequests.card.archiveFailed');
  });

  it('retries archive and history independently without launching a new check', () => {
    open('a', true);
    root().querySelector<HTMLButtonElement>('.prd__chips[role=alert] button')!.click();
    http.expectOne(base + 'a/archive').flush({}, absent);
    root().querySelector<HTMLButtonElement>('op-payment-request-check button')!.click();
    http.expectOne(base + 'a/history').flush({ events: [], flow: { items: [{ field: 'amount', state: 'differ' }] } });
    fixture.detectChanges();
    expect(root().querySelector('.prd__check--warn')).not.toBeNull();
    expect(root().textContent).not.toContain('paymentRequests.card.archiveFailed');
  });
});
