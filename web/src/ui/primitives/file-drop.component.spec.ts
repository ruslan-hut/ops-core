import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TranslateModule } from '@ngx-translate/core';

import { DsFileMeta, FileDropComponent } from './file-drop.component';
import { StoredFileService } from '../stored-file';

const meta = (name: string, mimeType: string): DsFileMeta => ({
  id: 'id-' + name, name, mimeType, sizeBytes: 100, uploadedBy: 'a@b', uploadedAt: '', scope: 'project', scopeRef: 'p1',
});

describe('FileDropComponent opening a file', () => {
  let fixture: ComponentFixture<FileDropComponent>;
  let http: HttpTestingController;

  const row = (name: string) => Array.from(fixture.nativeElement.querySelectorAll('.ds-fd__name') as NodeListOf<HTMLButtonElement>)
    .find((b) => b.textContent?.trim() === name)!;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [FileDropComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    // handOff clicks a real <a download>; in ChromeHeadless that saves the
    // file to ~/Downloads on every run.
    spyOn<any>(TestBed.inject(StoredFileService), 'handOff');
    fixture = TestBed.createComponent(FileDropComponent);
    fixture.componentRef.setInput('scope', 'project');
    fixture.componentRef.setInput('scopeRef', 'p1');
    fixture.componentRef.setInput('files', [
      meta('brief.md', 'text/plain'),
      meta('clip.mp4', 'video/mp4'),
      meta('photo.png', 'image/png'),
    ]);
    fixture.detectChanges();
    // Thumbnails load their pictures on their own; not what is tested here.
    http.match('/api/v1/files/id-photo.png').forEach((r) => r.flush(new Blob()));
  });
  afterEach(() => http.verify());

  it('reads a text file in the viewer instead of saving it', () => {
    row('brief.md').click();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('ds-file-viewer')).not.toBeNull();
    http.expectOne('/api/v1/files/id-brief.md').flush(new Blob(['# hi']));
  });

  it('still saves what has no view', () => {
    row('clip.mp4').click();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('ds-file-viewer')).toBeNull();
    http.expectOne('/api/v1/files/id-clip.mp4').flush(new Blob(['x']));
  });

  it('opens a picture in the picture viewer', () => {
    row('photo.png').click();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('ds-image-viewer')).not.toBeNull();
    expect(fixture.nativeElement.querySelector('ds-file-viewer')).toBeNull();
    http.match('/api/v1/files/id-photo.png').forEach((r) => r.flush(new Blob()));
  });
});

describe('FileDropComponent with a parent made on the first file', () => {
  let fixture: ComponentFixture<FileDropComponent>;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [FileDropComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(FileDropComponent);
    fixture.componentRef.setInput('scope', 'payment_request_draft');
    fixture.componentRef.setInput('scopeRef', '');
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  const pick = (file: File) => {
    const input: HTMLInputElement = fixture.nativeElement.querySelector('.ds-fd__input');
    const dt = new DataTransfer();
    dt.items.add(file);
    input.files = dt.files;
    input.dispatchEvent(new Event('change'));
  };

  it('tags the upload with the ref prepare resolves', async () => {
    fixture.componentRef.setInput('prepare', () => Promise.resolve('d1'));
    fixture.detectChanges();
    pick(new File(['x'], 'bill.pdf', { type: 'application/pdf' }));
    await fixture.whenStable();
    const req = http.expectOne('/api/v1/files');
    expect((req.request.body as FormData).get('scopeRef')).toBe('d1');
    req.flush({ id: 'f1', name: 'bill.pdf' });
  });

  it('drops the upload when prepare gives no ref', async () => {
    fixture.componentRef.setInput('prepare', () => Promise.resolve(null));
    fixture.detectChanges();
    pick(new File(['x'], 'bill.pdf', { type: 'application/pdf' }));
    await fixture.whenStable();
    http.expectNone('/api/v1/files');
  });

  it('says a refused format in words, not in the server text', async () => {
    fixture.componentRef.setInput('prepare', () => Promise.resolve('d1'));
    fixture.detectChanges();
    pick(new File(['x'], 'bill.xls', { type: 'application/vnd.ms-excel' }));
    await fixture.whenStable();
    http.expectOne('/api/v1/files').flush({ code: 'bad_type', error: 'a payment request takes PDF' },
      { status: 415, statusText: 'Unsupported Media Type' });
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('.ds-fd__error')?.textContent).toContain('ds.fileDrop.badType');
  });

  it('counts a file as pending from prepare until it is stored', async () => {
    const counts: number[] = [];
    fixture.componentInstance.pendingChange.subscribe((n) => counts.push(n));
    fixture.componentRef.setInput('prepare', () => Promise.resolve('d1'));
    fixture.detectChanges();
    pick(new File(['x'], 'bill.pdf', { type: 'application/pdf' }));
    await fixture.whenStable();
    http.expectOne('/api/v1/files').flush({ id: 'f1', name: 'bill.pdf' });
    expect(counts[0]).toBe(1);
    expect(counts[counts.length - 1]).toBe(0);
  });
});
