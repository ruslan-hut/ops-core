import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { PaymentRequestFormComponent } from './payment-request-form.component';

describe('Payment request form recovery', () => {
  let fixture: ComponentFixture<PaymentRequestFormComponent>;
  let http: HttpTestingController;
  const draft = { id: 'D1', status: 'draft' };
  const url = '/api/v1/payment-request-drafts/D1';
  const context = '/api/v1/payment-request-form/context';
  const failure = { status: 503, statusText: 'Unavailable' };
  const root = () => fixture.nativeElement as HTMLElement;
  const files = () => http.expectOne(r => r.url === '/api/v1/files' && r.params.get('scopeRef') === draft.id);
  const retry = () => Array.from(root().querySelectorAll('button')).find(b => b.textContent?.includes('common.retry'))!;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [PaymentRequestFormComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  function start(): void {
    fixture = TestBed.createComponent(PaymentRequestFormComponent);
    fixture.componentRef.setInput('id', draft.id);
    fixture.detectChanges();
  }
  afterEach(() => http.verify());

  function open(): void {
    start();
    load();
  }

  function load(): void {
    http.expectOne(url).flush(draft);
    http.expectOne(context).flush({ can_submit: true, cash: [{ ref: 'desk' }] });
    files().flush({}, failure);
    fixture.detectChanges();
  }

  function edit(value: string): void {
    const comment = root().querySelector('textarea')!;
    comment.value = value;
    comment.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  it('retries the original draft before loading context', () => {
    start();
    http.expectOne(url).flush({}, failure);
    fixture.detectChanges();
    retry().click();
    load();
    expect(root().textContent).toContain('paymentRequests.form.titleDraft');
  });

  it('does not save the default desk on open', fakeAsync(() => {
    open();
    tick(1000);
    expect(http.match(url)).toEqual([]);
    fixture.destroy();
  }));

  it('keeps the last edit made during a save when navigating away', fakeAsync(() => {
    open();
    edit('first');
    tick(800);
    const first = http.expectOne(url);
    edit('last');
    fixture.destroy();
    first.flush(draft);
    const last = http.expectOne(url);
    expect(last.request.body.comment).toBe('last');
    last.flush(draft);
  }));

  it('allows the same snapshot to be saved again without a retry loop', fakeAsync(() => {
    open();
    edit('updated');
    tick(800);
    http.expectOne(url).flush({}, failure);
    tick(1000);
    http.expectNone(url);
    fixture.detectChanges();
    root().querySelector<HTMLButtonElement>('.prf__retry button')!.click();
    http.expectOne(url).flush(draft);
    fixture.detectChanges();
    expect(root().querySelector('.prf__retry')).toBeNull();
    fixture.destroy();
    tick(10000);
  }));

  it('keeps uploads and sending unavailable until files are known', () => {
    open();
    expect(root().querySelector('ds-file-drop')).toBeNull();
    expect(root().querySelector<HTMLButtonElement>('.ds-form__bar ds-button:last-child button')!.disabled).toBeTrue();
    retry().click();
    files().flush([]);
    fixture.detectChanges();
    expect(root().querySelector('ds-file-drop')).not.toBeNull();
  });

  it('retries methods for the original payee', () => {
    start();
    http.expectOne(url).flush({ ...draft, operation: 'supplier', analytics: { ref: 'vendor' } });
    http.expectOne(context).flush({ can_submit: true });
    files().flush([]);
    const methods = () => http.expectOne(r => r.url.endsWith('/choices/pay_method') && r.params.get('owner') === 'vendor');
    methods().flush({}, failure);
    fixture.detectChanges();
    retry().click();
    methods().flush({ items: [] });
    fixture.detectChanges();
    expect(retry()).toBeUndefined();
  });
});
