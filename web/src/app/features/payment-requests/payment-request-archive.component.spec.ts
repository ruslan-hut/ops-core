import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ArchiveView } from '../../shared/payment-request-archive';
import { PaymentRequestArchiveComponent } from './payment-request-archive.component';

describe('PaymentRequestArchiveComponent', () => {
  let fixture: ComponentFixture<PaymentRequestArchiveComponent>;
  let got: string[];
  const el = () => fixture.nativeElement as HTMLElement;
  const view: ArchiveView = {
    zips: [], skipped: [], totals: [], sellers: 1, busy: false,
    progress: { total: 1, done: 1, failed: 0, pending: 0 },
    files: [{ sha256: 's1', name: 'one.pdf', mimeType: 'application/pdf', sizeBytes: 1, state: 'done', doc: { isDocument: true } }],
    items: [
      { name: 'Water', amount: '1.00', currency: 'UAH', files: ['s1', 's2'] },
      { name: 'Tea', amount: '2.00', currency: 'UAH', files: [] },
    ],
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [PaymentRequestArchiveComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    fixture = TestBed.createComponent(PaymentRequestArchiveComponent);
    fixture.componentRef.setInput('view', view);
    fixture.componentRef.setInput('fileUrl', (sha: string) => `/f/${sha}`);
    got = [];
    fixture.componentInstance.itemSelected.subscribe((s) => got.push(s));
  });

  it('hands the first file of a pressed line to the page and marks the line', () => {
    fixture.componentRef.setInput('external', true);
    fixture.detectChanges();
    const rows = el().querySelectorAll<HTMLElement>('tbody tr');
    rows[0].click();
    fixture.detectChanges();
    expect(got).toEqual(['s1']);
    expect(rows[0].classList).toContain('pra__on');
    expect(rows[1].classList).not.toContain('pra__on');

    // The button is what the keyboard presses: one press, one selection.
    rows[0].querySelector('button')!.click();
    expect(got).toEqual(['s1', 's1']);
    el().querySelector<HTMLElement>('.pra__card')!.click();
    expect(got).toEqual(['s1', 's1', 's1']);
  });

  it('does nothing for a line without files', () => {
    fixture.componentRef.setInput('external', true);
    fixture.detectChanges();
    const row = el().querySelectorAll<HTMLElement>('tbody tr')[1];
    row.click();
    expect(got).toEqual([]);
    expect(row.querySelector('button')).toBeNull();
  });

  it('opens the file itself where the page has no viewer', () => {
    fixture.detectChanges();
    el().querySelector<HTMLElement>('tbody tr')!.click();
    expect(got).toEqual([]);
    expect((fixture.componentInstance as any).viewing()?.id).toBe('s1');
  });

  it('hands an attached file to the page, and opens a laid-out one itself', () => {
    fixture.componentRef.setInput('external', true);
    fixture.componentRef.setInput('view', { ...view, files: [{ ...view.files[0], origin: 'manual' }, { ...view.files[0], sha256: 's2', name: 'two.pdf' }] });
    fixture.detectChanges();
    const names = el().querySelectorAll<HTMLButtonElement>('.pra__name');
    names[0].click();
    expect(got).toEqual(['s1']);
    expect((fixture.componentInstance as any).viewing()).toBeNull();
    names[1].click();
    expect(got).toEqual(['s1']);
    expect((fixture.componentInstance as any).viewing()?.id).toBe('s2');
  });

  it('names the block by what is in it and marks only laid-out files as auto', () => {
    fixture.componentRef.setInput('view', { ...view, files: [{ ...view.files[0], origin: 'manual' }] });
    fixture.detectChanges();
    expect(el().querySelector('.pra__title')!.textContent).toContain('archive.titleFiles');
    expect(el().querySelector('.pra__meta ds-chip')).toBeNull();
    fixture.componentRef.setInput('view', { ...view, zips: [{ sha256: 'z', name: 'a.zip', state: 'done', laid: 1 }] });
    fixture.detectChanges();
    expect(el().querySelector('.pra__title')!.textContent).not.toContain('titleFiles');
    expect(el().querySelector('.pra__meta ds-chip')).not.toBeNull();
  });

  describe('head', () => {
    const files = (n: number) => Array.from({ length: n }, (_, i) => ({ ...view.files[0], sha256: `s${i}`, name: `${i}.pdf` }));
    const show = (patch: Partial<ArchiveView>) => {
      fixture.componentRef.setInput('view', { ...view, ...patch });
      fixture.detectChanges();
    };
    const filesToggle = () => el().querySelector<HTMLButtonElement>('.pra__toggle:not(.pra__toggle--skipped)')!;
    const skippedToggle = () => el().querySelector<HTMLButtonElement>('.pra__toggle--skipped');
    const list = (name: 'files' | 'skipped') => el().querySelector(`.pra__list--${name}`);
    const press = (b: HTMLButtonElement) => {
      b.click();
      fixture.detectChanges();
    };

    beforeEach(() => {
      const i18n = TestBed.inject(TranslateService);
      i18n.setTranslation('en', { paymentRequests: { archive: {
        files: 'Files {{n}}', skipped: 'Skipped {{n}}', failedCount: 'Not read {{n}}',
      } } });
      i18n.use('en');
    });

    it('opens a list of up to six files and folds it on a press', () => {
      show({ files: files(6) });
      expect(filesToggle().textContent).toContain('Files 6');
      expect(filesToggle().getAttribute('aria-expanded')).toBe('true');
      expect(list('files')!.querySelectorAll('li').length).toBe(6);

      press(filesToggle());
      expect(filesToggle().getAttribute('aria-expanded')).toBe('false');
      expect(list('files')).toBeNull();
    });

    it('keeps a longer list folded until pressed, and the choice over a reload', () => {
      show({ files: files(7) });
      expect(filesToggle().getAttribute('aria-expanded')).toBe('false');
      expect(list('files')).toBeNull();

      press(filesToggle());
      expect(list('files')).not.toBeNull();
      show({ files: files(8) });
      expect(list('files')).not.toBeNull();
    });

    it('warns of skipped files and lists them on a press, apart from the files', () => {
      show({ skipped: [
        { zip: 'z', name: 'a.exe', reason: 'bad_type' },
        { zip: 'z', name: 'b.zip', reason: 'nested_archive' },
      ] });
      const toggle = skippedToggle()!;
      expect(toggle.textContent).toContain('Skipped 2');
      expect(toggle.querySelector('.ds-chip')!.getAttribute('style')).toContain('--priority-high-bg');
      expect(toggle.getAttribute('aria-expanded')).toBe('false');
      expect(list('skipped')).toBeNull();

      press(toggle);
      expect(toggle.getAttribute('aria-expanded')).toBe('true');
      expect(list('skipped')!.querySelectorAll('li').length).toBe(2);
      expect(list('files')).not.toBeNull();

      press(toggle);
      expect(list('skipped')).toBeNull();
    });

    it('shows no badge where nothing was skipped or failed', () => {
      show({});
      expect(skippedToggle()).toBeNull();
      expect(el().querySelector('.pra__failed')).toBeNull();
    });

    it('counts the files that were not read', () => {
      show({ progress: { total: 3, done: 1, failed: 2, pending: 0 } });
      const badge = el().querySelector('.pra__failed')!;
      expect(badge.textContent).toContain('Not read 2');
      expect(badge.querySelector('.ds-chip')!.getAttribute('style')).toContain('--status-blocked-bg');
    });
  });
});
