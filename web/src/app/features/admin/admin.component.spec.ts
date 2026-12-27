import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { ADMIN_PAGES } from '../../core/nav.model';
import { AdminComponent } from './admin.component';

describe('AdminComponent sub-menu', () => {
  it('links every page by its full path, nested ones included', async () => {
    await TestBed.configureTestingModule({
      imports: [AdminComponent, TranslateModule.forRoot()],
      providers: [provideRouter([])],
    }).compileComponents();
    const fixture = TestBed.createComponent(AdminComponent);
    fixture.detectChanges();

    const hrefs = Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('a.adm__link'))
      .map((a) => a.getAttribute('href'));
    // A segment with a slash in a command array is escaped to %2F, which
    // matches no route — the integrations pages once opened Today this way.
    expect(hrefs).toEqual(ADMIN_PAGES.map((p) => '/admin/' + p.path));
  });
});
