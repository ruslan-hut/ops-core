import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { PageComponent, paneWidth } from './page.component';

@Component({
  imports: [PageComponent],
  template: `<ds-page heading="x"><input /></ds-page>`,
})
class HostComponent {}

describe('PageComponent', () => {
  it('lets keys and presses through to the fields on the page', () => {
    TestBed.configureTestingModule({ imports: [HostComponent, TranslateModule.forRoot()] });
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    const input = (fixture.nativeElement as HTMLElement).querySelector('input')!;
    for (const type of ['keydown', 'pointerdown', 'focusin']) {
      const e = new Event(type, { bubbles: true, cancelable: true });
      input.dispatchEvent(e);
      expect(e.defaultPrevented).withContext(type).toBeFalse();
    }
  });

  it('leads a record back to its list', () => {
    TestBed.configureTestingModule({ imports: [PageComponent, TranslateModule.forRoot()], providers: [provideRouter([])] });
    const fixture = TestBed.createComponent(PageComponent);
    fixture.componentRef.setInput('heading', 'Record');
    fixture.componentRef.setInput('back', { label: 'List', link: '/list', query: { q: 'a' } });
    fixture.detectChanges();
    const link = (fixture.nativeElement as HTMLElement).querySelector<HTMLAnchorElement>('.ds-page__back')!;
    expect(link.getAttribute('href')).toBe('/list?q=a');
    expect(link.textContent).toContain('List');
  });

  it('keeps the docked record between 480 and 640px', () => {
    expect(paneWidth(1400)).toBe(504);
    expect(paneWidth(1200)).toBe(480);
    expect(paneWidth(2400)).toBe(640);
  });
});
