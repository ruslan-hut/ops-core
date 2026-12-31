import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TranslateModule } from '@ngx-translate/core';

import { PaymentRequestDocComponent } from './payment-request-doc.component';
import { PaymentRequestFile } from '../../shared/models';

describe('PaymentRequestDocComponent', () => {
  let fixture: ComponentFixture<PaymentRequestDocComponent>;
  let http: HttpTestingController;
  const el = () => fixture.nativeElement as HTMLElement;
  const list = '/api/v1/payment-requests/r1/files';

  const file = (n: number, over: Partial<PaymentRequestFile> = {}): PaymentRequestFile =>
    ({ n, name: `f${n}.png`, mimeType: 'image/png', sizeBytes: 3, source: 'file', viewable: true, ...over });

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [PaymentRequestDocComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(PaymentRequestDocComponent);
    fixture.componentRef.setInput('ref', 'r1');
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  it('shows the first file and switches between several', () => {
    http.expectOne(list).flush({ files: [file(0), file(1, { source: 'basis' })] });
    fixture.detectChanges();
    http.expectOne(`${list}/0`).flush(new Blob(['png']));
    fixture.detectChanges();
    expect(el().querySelector('ds-seg')).toBeTruthy();
    expect(el().textContent).not.toContain('paymentRequests.doc.basis');

    (fixture.componentInstance as any).at.set(1);
    fixture.detectChanges();
    http.expectOne(`${list}/1`).flush(new Blob(['png']));
    fixture.detectChanges();
    expect(el().textContent).toContain('paymentRequests.doc.basis');
  });

  it('shows the selected file, also one selected before the list came', () => {
    const at = () => (fixture.componentInstance as any).at();
    const select = (sha256: string) => {
      fixture.componentRef.setInput('selected', { sha256, name: 'x' });
      fixture.detectChanges();
    };
    select('s2');
    http.expectOne(list).flush({ files: [file(0, { sha256: 's0' }), file(1, { sha256: 's1' }), file(2, { sha256: 's2' })] });
    fixture.detectChanges();
    http.expectOne(`${list}/2`).flush(new Blob(['png']));
    expect(at()).toBe(2);

    select('s1');
    http.expectOne(`${list}/1`).flush(new Blob(['png']));
    expect(at()).toBe(1);

    select('none');
    expect(at()).toBe(-1);
    expect(el().querySelector('ds-file-frame')).toBeNull();
    expect(el().textContent).toContain('paymentRequests.card.fileMissing');

    // Switched by hand, then the same line pressed again.
    select('s1');
    fixture.detectChanges();
    http.expectOne(`${list}/1`).flush(new Blob(['png']));
    (fixture.componentInstance as any).at.set(0);
    expect(at()).toBe(0);
    select('s1');
    expect(at()).toBe(1);
  });

  it('requires an explicit choice even when only one other file is available', () => {
    fixture.componentRef.setInput('selected', { sha256: 'gone', name: 'missing.pdf' });
    http.expectOne(list).flush({ files: [file(0)] });
    fixture.detectChanges();
    expect(el().textContent).toContain('missing.pdf');
    http.expectNone(`${list}/0`);
    const switched = jasmine.createSpy();
    fixture.componentInstance.switched.subscribe(switched);
    el().querySelector<HTMLButtonElement>('ds-seg button')!.click();
    fixture.detectChanges();
    expect(switched).toHaveBeenCalled();
    http.expectOne(`${list}/0`).flush(new Blob(['png']));
  });

  it('names each file by its kind, and says nothing for a file without one', () => {
    http.expectOne(list).flush({ files: [file(0, { kind: 'payment' }), file(1)] });
    fixture.detectChanges();
    http.expectOne(`${list}/0`).flush(new Blob(['png']));
    fixture.detectChanges();
    expect(el().querySelector('.prdd__kind')?.textContent).toContain('paymentRequests.doc.kind.payment');
    const opts = (fixture.componentInstance as any).options();
    expect(opts[0].icon).toBe('payments');
    expect(opts[0].ariaLabel).toContain('f0.png');

    (fixture.componentInstance as any).at.set(1);
    fixture.detectChanges();
    http.expectOne(`${list}/1`).flush(new Blob(['png']));
    fixture.detectChanges();
    expect(el().querySelector('.prdd__kind')).toBeNull();
    expect(el().querySelector('.prdd__source')).toBeNull();
  });

  it('says when 1C is out and reads again on retry', () => {
    http.expectOne(list).flush({ code: 'onec_unavailable' }, { status: 502, statusText: 'Bad Gateway' });
    fixture.detectChanges();
    expect(el().textContent).toContain('paymentRequests.doc.onecDown');
    (el().querySelector('.prdd__state ds-button button') as HTMLButtonElement).click();
    fixture.detectChanges();
    http.expectOne(list).flush({ files: [] });
    fixture.detectChanges();
    expect(el().textContent).toContain('paymentRequests.doc.empty');
  });

  it('says the files are too large for 1C to hand over, with no retry', () => {
    http.expectOne(list).flush({ code: 'onec_too_large' }, { status: 502, statusText: 'Bad Gateway' });
    fixture.detectChanges();
    expect(el().textContent).toContain('paymentRequests.doc.tooLarge');
    expect(el().querySelector('.prdd__state ds-button')).toBeNull();
  });

  it('offers only the download for a file it cannot show', () => {
    http.expectOne(list).flush({ files: [file(0, { name: 'a.bin', mimeType: 'application/octet-stream', viewable: false })] });
    fixture.detectChanges();
    expect(el().textContent).toContain('paymentRequests.doc.notShown');
    expect(el().querySelector('ds-file-frame')).toBeNull();
    expect(el().querySelector('ds-seg')).toBeNull();
  });
});
