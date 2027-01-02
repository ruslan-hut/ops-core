import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { Observable, Subject, of, throwError } from 'rxjs';
import { DocumentsStore, PortalDocument } from '../../state/documents.store';
import { MaterialPanel } from './material-panel';

describe('Material panel', () => {
  const brief = { id: 'D1', title: 'Brief', summary: 'In short', status: 'published', contentRestricted: true } as unknown as PortalDocument;

  function setup(answer: Observable<unknown> = of(brief), docked = false) {
    const cache = signal<PortalDocument | undefined>(undefined);
    const loadDoc = jasmine.createSpy().and.returnValue(answer);
    TestBed.configureTestingModule({
      imports: [MaterialPanel, TranslateModule.forRoot()],
      providers: [provideRouter([]), { provide: DocumentsStore, useValue: {
        doc: () => cache(), byId: () => new Map([['D1', { id: 'D1', title: 'Brief', category: 'spec' }]]), loadDoc } }],
    });
    const fixture = TestBed.createComponent(MaterialPanel);
    fixture.componentRef.setInput('docId', 'D1');
    fixture.componentRef.setInput('docked', docked);
    const closed = jasmine.createSpy();
    fixture.componentInstance.closed.subscribe(closed);
    fixture.detectChanges();
    return { fixture, cache, loadDoc, closed, el: fixture.nativeElement as HTMLElement };
  }

  it('shows the title at once, then the content, and links to the page', () => {
    const { fixture, cache, el } = setup(new Subject());
    expect(el.querySelector('h2')?.textContent).toContain('Brief');
    expect(el.querySelector('[role=status]')).not.toBeNull();
    cache.set(brief);
    fixture.detectChanges();
    expect(el.textContent).toContain('In short');
    expect(el.textContent).toContain('wiki.docs.contentRestricted.note');
    expect(el.querySelector('a.page')?.getAttribute('href')).toBe('/wiki/doc/D1');
  });

  it('reads the material again when a change drops its text', () => {
    const { fixture, cache, loadDoc } = setup();
    cache.set(brief);
    fixture.detectChanges();
    cache.set(undefined);
    fixture.detectChanges();
    expect(loadDoc).toHaveBeenCalledTimes(2);
  });

  it('offers to read again after a failure, not when the material is gone', () => {
    const { fixture, loadDoc, el } = setup(throwError(() => ({ status: 500 })));
    fixture.detectChanges();
    loadDoc.and.returnValue(throwError(() => ({ status: 404 })));
    el.querySelector<HTMLElement>('[role=alert] button')!.click();
    fixture.detectChanges();
    fixture.detectChanges();
    expect(el.querySelector('[role=alert]')?.textContent).toContain('wiki.errors.not_found');
    expect(el.querySelector('[role=alert] button')).toBeNull();
  });

  it('closes on Esc and on the scrim; docked, it has no scrim', () => {
    const { fixture, closed, el } = setup();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    el.querySelector<HTMLElement>('.scrim')!.click();
    expect(closed).toHaveBeenCalledTimes(2);
    fixture.componentRef.setInput('docked', true);
    fixture.detectChanges();
    expect(el.querySelector('.scrim')).toBeNull();
  });
});
