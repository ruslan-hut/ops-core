import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TranslateModule } from '@ngx-translate/core';

import { FileFrameComponent, fileFrameKind } from './file-frame.component';
import { FileViewTarget } from '../file-view';

describe('FileFrameComponent', () => {
  let fixture: ComponentFixture<FileFrameComponent>;
  let http: HttpTestingController;
  const el = () => fixture.nativeElement as HTMLElement;

  const show = (file: Partial<FileViewTarget>) => {
    fixture = TestBed.createComponent(FileFrameComponent);
    fixture.componentRef.setInput('file', { id: 'f1', name: 'a.pdf', mimeType: 'application/pdf', sizeBytes: 10, ...file });
    fixture.detectChanges();
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [FileFrameComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  it('knows what it can show', () => {
    expect(fileFrameKind({ mimeType: 'application/pdf' })).toBe('pdf');
    expect(fileFrameKind({ mimeType: 'image/PNG' })).toBe('image');
    expect(fileFrameKind({ mimeType: 'image/heic' })).toBeNull();
    expect(fileFrameKind({ mimeType: 'application/octet-stream' })).toBeNull();
  });

  it('reads a file from its own address and frames it', () => {
    const revoke = spyOn(URL, 'revokeObjectURL').and.callThrough();
    show({ url: '/api/v1/payment-requests/r1/files/0' });
    http.expectOne('/api/v1/payment-requests/r1/files/0').flush(new Blob(['%PDF-1.7']));
    fixture.detectChanges();
    const src = el().querySelector('iframe')!.getAttribute('src')!;
    expect(src).toMatch(/^blob:/);
    fixture.destroy();
    expect(revoke).toHaveBeenCalledWith(src);
  });

  it('shows a picture as an image, from /files/{id} without an address', () => {
    show({ name: 'a.png', mimeType: 'image/png' });
    http.expectOne('/api/v1/files/f1').flush(new Blob(['png']));
    fixture.detectChanges();
    expect(el().querySelector('img')?.getAttribute('src')).toMatch(/^blob:/);
    expect(el().querySelector('iframe')).toBeNull();
  });

  it('offers a retry after a failed read', () => {
    show({});
    http.expectOne('/api/v1/files/f1').flush(new Blob(), { status: 502, statusText: 'Bad Gateway' });
    fixture.detectChanges();
    const retry = el().querySelector('ds-button button') as HTMLButtonElement;
    expect(retry).toBeTruthy();
    retry.click();
    fixture.detectChanges();
    http.expectOne('/api/v1/files/f1').flush(new Blob(['%PDF']));
    fixture.detectChanges();
    expect(el().querySelector('iframe')).toBeTruthy();
  });
});
