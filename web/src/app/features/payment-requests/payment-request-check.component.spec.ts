import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { PaymentRequestFlow } from '../../shared/models';
import { PaymentRequestCheckComponent } from './payment-request-check.component';

const at = '2026-12-09T10:00:00Z';

async function render(flow: PaymentRequestFlow | undefined) {
  await TestBed.configureTestingModule({
    imports: [PaymentRequestCheckComponent, TranslateModule.forRoot()],
    providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
  }).compileComponents();
  const fixture = TestBed.createComponent(PaymentRequestCheckComponent);
  fixture.componentRef.setInput('ref', 'r1');
  fixture.componentRef.setInput('flow', flow);
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

const states = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('.prc__row ds-status-dot')).map((d) => d.getAttribute('data-state'));

describe('PaymentRequestCheckComponent', () => {
  it('marks a matching item green and a discrepancy or an unchecked one red, with both values', async () => {
    const el = await render({
      stage: 'idle', outcome: 'observed', version: 1, updatedAt: at, checkedAt: at,
      items: [
        { field: 'amount', state: 'ok', request: '1234.50', document: '1234.50' },
        { field: 'purpose_reference', state: 'differ', request: 'No 18 of 2026-12-01', document: 'No 17 of 2026-12-01' },
        { field: 'purpose_subject', state: 'differ', request: 'Stationery', document: 'Freight delivery',
          comment: 'Stationery, while the invoice is for delivery' },
        { field: 'invoice_date', state: 'not_checked', request: '2026-12-01', note: 'not_read' },
      ],
    });
    expect(states(el)).toEqual(['ok', 'fail', 'fail', 'fail']);
    const rows = Array.from(el.querySelectorAll('.prc__row'));
    expect(rows[1].textContent).toContain('No 18 of 2026-12-01');
    expect(rows[1].textContent).toContain('No 17 of 2026-12-01');
    expect(rows[2].textContent).toContain('Stationery, while the invoice is for delivery');
    expect(rows[3].textContent).toContain('paymentRequests.check.note.not_read');
    expect(el.querySelector('.prc__summary--bad')).not.toBeNull();
    expect(el.querySelector('.prc__summary')!.textContent).toContain('paymentRequests.check.summary.found');
  });

  it('puts the kind of the basis document before its number', async () => {
    const el = await render({
      stage: 'idle', outcome: 'observed', version: 1, updatedAt: at, checkedAt: at,
      items: [{ field: 'invoice_number', state: 'ok', request: '1609', document: '1609', basis: 'SupplierOrder' }],
    });
    const row = el.querySelector('.prc__row')!;
    expect(row.textContent).toContain('paymentRequests.history.field.invoice_number');
    expect(row.querySelector('.prc__value')!.textContent!.replace(/\s+/g, ' ').trim()).toBe('SupplierOrder № 1609');
  });

  it('sums a full match up as green', async () => {
    const el = await render({
      stage: 'idle', outcome: 'observed', version: 1, updatedAt: at, checkedAt: at,
      items: [{ field: 'amount', state: 'ok', request: '1', document: '1' }, { field: 'currency', state: 'ok', request: 'UAH', document: 'UAH' }],
    });
    expect(states(el)).toEqual(['ok', 'ok']);
    expect(el.querySelector('.prc__summary--bad')).toBeNull();
    expect(el.querySelector('.prc__summary')!.textContent).toContain('paymentRequests.check.summary.passed');
  });

  it('shows a request without an invoice left to finance as neutral', async () => {
    const el = await render({
      stage: 'idle', outcome: 'observed', version: 1, updatedAt: at, checkedAt: at,
      items: [{ field: 'document', state: 'manual', code: 'missing' }],
    });
    expect(states(el)).toEqual(['off']);
    expect(el.querySelector('.prc__summary--bad')).toBeNull();
    expect(el.querySelector('.prc__summary--manual')!.textContent).toContain('paymentRequests.check.manual');
  });

  it('says when the request was not checked yet', async () => {
    const el = await render(undefined);
    expect(el.querySelector('.prc__row')).toBeNull();
    expect(el.textContent).toContain('paymentRequests.check.notYet');
  });

  it('shows an old flow by its remarks, all red, and says why', async () => {
    const el = await render({ stage: 'idle', outcome: 'observed', version: 1, updatedAt: at, checkedAt: at,
      remarks: [{ field: 'document', code: 'missing' }] });
    expect(states(el)).toEqual(['fail']);
    expect(el.textContent).toContain('paymentRequests.history.document.missing');
    expect(el.textContent).toContain('paymentRequests.check.legacy');
  });
});
