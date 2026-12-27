import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TranslateModule } from '@ngx-translate/core';

import { FileViewerComponent } from './file-viewer.component';
import { FileViewTarget } from '../file-view';

const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';

describe('FileViewerComponent', () => {
  let fixture: ComponentFixture<FileViewerComponent>;
  let http: HttpTestingController;

  const open = (file: Partial<FileViewTarget>) => {
    fixture = TestBed.createComponent(FileViewerComponent);
    fixture.componentRef.setInput('file', { id: 'f1', name: 'a.txt', mimeType: 'text/plain', sizeBytes: 10, ...file });
    fixture.detectChanges();
  };
  /** The modal keeps its content in place, so the fixture's element holds it. */
  const el = () => fixture.nativeElement as HTMLElement;
  const settle = async (check: () => boolean) => {
    for (let i = 0; i < 200 && !check(); i++) {
      await new Promise((r) => setTimeout(r, 5));
      fixture.detectChanges();
    }
    fixture.detectChanges();
  };
  const blob = (body: BlobPart) => new Blob([body]);

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [FileViewerComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  it('shows text as text, never as markup', async () => {
    open({ name: 'a.txt' });
    http.expectOne('/api/v1/files/f1').flush(blob('<b>hi</b>'));
    await settle(() => !!el().querySelector('pre'));
    const pre = el().querySelector('pre')!;
    expect(pre.textContent).toBe('<b>hi</b>');
    expect(pre.querySelector('b')).toBeNull();
  });

  it('decodes a Windows-1251 CSV into a table with a sheet-like frame', async () => {
    open({ name: 'a.csv' });
    // "Назва;Ціна\nЛак;12" in Windows-1251.
    const bytes = new Uint8Array([0xcd, 0xe0, 0xe7, 0xe2, 0xe0, 0x3b, 0xd6, 0xb3, 0xed, 0xe0, 0x0a, 0xcb, 0xe0, 0xea, 0x3b, 0x31, 0x32]);
    http.expectOne('/api/v1/files/f1').flush(blob(bytes));
    await settle(() => !!el().querySelector('table'));
    const heads = Array.from(el().querySelectorAll('thead th')).map((h) => h.textContent);
    expect(heads).toEqual(['', 'A', 'B']);
    const cells = Array.from(el().querySelectorAll('tbody td')).map((c) => c.textContent);
    expect(cells).toEqual(['Назва', 'Ціна', 'Лак', '12']);
    expect(el().querySelector('tbody td.ds-fv__num')?.textContent).toBe('12');
  });

  it('asks the server for a workbook and switches between its sheets', async () => {
    open({ name: 'a.xlsx', mimeType: XLSX });
    http.expectOne('/api/v1/files/f1/sheets').flush({
      sheets: [
        { name: 'One', rows: [['a']], truncated: false },
        { name: 'Two', rows: [['b'], [], ['c']], truncated: true },
        { name: 'Empty', rows: [], truncated: false },
      ],
      truncated: false,
    });
    await settle(() => !!el().querySelector('table'));
    const tabs = el().querySelectorAll<HTMLButtonElement>('[role=tab]');
    expect(Array.from(tabs).map((t) => t.textContent)).toEqual(['One', 'Two', 'Empty']);
    expect(el().querySelector('.ds-fv__note')).toBeNull();

    tabs[1].click();
    fixture.detectChanges();
    expect(el().querySelectorAll('tbody tr').length).toBe(3);
    expect(el().querySelector('.ds-fv__note')).not.toBeNull();

    tabs[2].click();
    fixture.detectChanges();
    expect(el().querySelector('table')).toBeNull();
    expect(el().querySelector('.ds-fv__status')?.textContent).toContain('ds.fileViewer.emptySheet');
  });

  it('draws a long sheet in steps', async () => {
    open({ name: 'a.xlsx', mimeType: XLSX });
    const rows = Array.from({ length: 700 }, (_, i) => [String(i)]);
    http.expectOne('/api/v1/files/f1/sheets').flush({ sheets: [{ name: 'S', rows, truncated: false }], truncated: false });
    await settle(() => !!el().querySelector('table'));
    expect(el().querySelectorAll('tbody tr').length).toBe(500);
    el().querySelector<HTMLElement>('.ds-fv__more ds-button button')!.click();
    fixture.detectChanges();
    expect(el().querySelectorAll('tbody tr').length).toBe(700);
    expect(el().querySelector('.ds-fv__more')).toBeNull();
  });

  it('renders Markdown through the sanitiser, with the source one press away', async () => {
    open({ name: 'a.md' });
    http.expectOne('/api/v1/files/f1').flush(blob('# Title\n\n[bad](javascript:alert(1))\n'));
    await settle(() => !!el().querySelector('.ds-md'));
    expect(el().querySelector('.ds-md h1')?.textContent).toBe('Title');
    expect(el().querySelector('.ds-md a')?.getAttribute('href') ?? '').not.toMatch(/^javascript:/);

    el().querySelectorAll<HTMLButtonElement>('.ds-seg__btn')[1].click();
    fixture.detectChanges();
    expect(el().querySelector('.ds-md')).toBeNull();
    expect(el().querySelector('pre')?.textContent).toContain('# Title');
  });

  it('keeps links in a rendered file from navigating the app', async () => {
    const opened = spyOn(window, 'open');
    open({ name: 'a.md' });
    http.expectOne('/api/v1/files/f1').flush(blob('[in](/tasks/1) [out](https://x.dev)\n'));
    await settle(() => !!el().querySelector('.ds-md a'));
    const [inner, outer] = Array.from(el().querySelectorAll<HTMLAnchorElement>('.ds-md a'));
    const stayed = !inner.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
    expect(stayed).toBe(true);
    expect(opened).not.toHaveBeenCalled();
    outer.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
    expect(opened).toHaveBeenCalledWith('https://x.dev', '_blank', 'noopener,noreferrer');
  });

  it('frames a PDF from a blob it cleans up afterwards', async () => {
    const revoke = spyOn(URL, 'revokeObjectURL').and.callThrough();
    open({ name: 'a.pdf', mimeType: 'application/pdf' });
    http.expectOne('/api/v1/files/f1').flush(blob('%PDF-1.7'));
    await settle(() => !!el().querySelector('iframe'));
    const src = el().querySelector('iframe')!.getAttribute('src')!;
    expect(src).toMatch(/^blob:/);
    fixture.destroy();
    expect(revoke).toHaveBeenCalledWith(src);
  });

  it('does not fetch a file past the size limit', () => {
    open({ name: 'a.txt', sizeBytes: 6 * 1024 * 1024 });
    http.expectNone('/api/v1/files/f1');
    expect(el().querySelector('.ds-fv__status')?.textContent).toContain('ds.fileViewer.tooLarge');
  });

  it('treats the server\'s size refusal the same way, and other errors as failure', async () => {
    open({ name: 'a.xlsx', mimeType: XLSX });
    http.expectOne('/api/v1/files/f1/sheets').flush(
      { code: 'too_large_to_preview', error: 'x' }, { status: 413, statusText: 'Too Large' });
    fixture.detectChanges();
    expect(el().querySelector('.ds-fv__status')?.textContent).toContain('ds.fileViewer.tooLarge');

    open({ name: 'b.xlsx', mimeType: XLSX });
    http.expectOne('/api/v1/files/f1/sheets').flush(
      { code: 'unreadable_workbook', error: 'x' }, { status: 422, statusText: 'Unprocessable' });
    fixture.detectChanges();
    expect(el().querySelector('.ds-fv__status')?.textContent).toContain('ds.fileViewer.failed');
  });

  it('closes from its button', () => {
    open({ name: 'a.txt', sizeBytes: 6 * 1024 * 1024 });
    let closed = 0;
    fixture.componentInstance.closed.subscribe(() => closed++);
    el().querySelectorAll<HTMLButtonElement>('.ds-fv__btn')[1].click();
    expect(closed).toBe(1);
  });
});
