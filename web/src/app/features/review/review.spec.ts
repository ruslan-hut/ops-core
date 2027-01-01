import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { TranslateModule } from '@ngx-translate/core';
import { ReviewsStore } from '../../state/reviews.store';
import { ReviewListComponent } from './review-list.component';
import { ReviewViewComponent } from './review-view.component';

describe('Review reports', () => {
  let http: HttpTestingController;
  const api = '/api/v1';
  const counts = { bug: 1, risk: 0, quality: 0, other: 0 };
  const report = { id: 'DC1', title: 'Report', projectIds: ['p1'], counts };
  const page = (offset: number) => http.expectOne(r => r.url === api + '/tasks'
    && r.params.get('wiki_doc') === report.id && r.params.get('offset') === String(offset));

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([
        { path: 'review', component: ReviewListComponent },
        { path: 'review/:id', component: ReviewViewComponent },
      ])],
    });
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  it('publishes the whole set once, including tasks past the first 500', () => {
    const result = jasmine.createSpy();
    TestBed.inject(ReviewsStore).tasksOf(report.id).subscribe(result);
    const headers = { 'X-Total-Count': '501' };
    page(0).flush(Array.from({ length: 500 }, (_, id) => ({ id: String(id) })), { headers });
    expect(result).not.toHaveBeenCalled();
    page(500).flush([{ id: '500' }], { headers });
    expect(result).toHaveBeenCalledTimes(1);
    expect(result.calls.first().args[0].length).toBe(501);
  });

  it('rejects a partial result when pages overlap', () => {
    const error = jasmine.createSpy();
    TestBed.inject(ReviewsStore).tasksOf(report.id).subscribe({ error });
    const headers = { 'X-Total-Count': '2' };
    page(0).flush([{ id: 'T1' }], { headers });
    page(1).flush([{ id: 'T1' }], { headers });
    expect(error).toHaveBeenCalled();
  });

  it('keeps the project picker on a filtered entry and preserves filters on both links', async () => {
    const harness = await RouterTestingHarness.create('/review?q=test&project=p1');
    http.expectOne(api + '/projects').flush([{ id: 'p1', name: 'One' }, { id: 'p2', name: 'Two' }]);
    http.expectOne(api + '/reviews').flush([report, { projectIds: ['p2'] }]);
    http.expectOne(api + '/reviews?projectId=p1&search=test').flush([report]);
    harness.detectChanges();
    const root = harness.routeNativeElement!;
    expect(root.querySelector('ds-filter-toggle')).toBeTruthy();
    for (const selector of ['.rv__card', '.rv__link']) {
      expect(root.querySelector(selector)?.getAttribute('href')).toBe('/review/DC1?q=test&project=p1');
    }
    const input = root.querySelector('input')!;
    input.value = 'new';
    input.dispatchEvent(new Event('input'));
    harness.detectChanges();
    expect(root.querySelector('.rv__link')).toBeNull();
  });

  it('blocks creation until a successful retry and keeps the filters on anchor and back links', async () => {
    const harness = await RouterTestingHarness.create('/review/DC1?q=test');
    http.expectOne(api + '/projects').flush([]);
    http.expectOne(api + '/reviews/DC1').flush({
      document: { ...report, sections: [{ type: 'p', text: 'Issue' }] },
      outline: { counts, items: [{ index: 0, kind: 'finding', anchor: 'f-1', text: 'Issue' }] },
    });
    harness.detectChanges();
    const root = harness.routeNativeElement!;
    const create = () => root.querySelector<HTMLButtonElement>('.rr__finding button')!;
    expect(create().disabled).toBeTrue();
    page(0).flush({}, { status: 503, statusText: 'Unavailable' });
    harness.detectChanges();
    expect(create().disabled).toBeTrue();
    root.querySelector<HTMLButtonElement>('.rr__state button')!.click();
    page(0).flush([{ id: 'T1', title: 'Linked', status: 'draft', wikiLinks: ['doc:DC1#f-1'] }]);
    harness.detectChanges();
    expect(create().disabled).toBeFalse();
    expect(root.querySelector('.rr__task')?.textContent).toContain('Linked');
    expect(root.querySelector('.rr__toc-link')?.getAttribute('href')).toBe('/review/DC1?q=test#f-1');
    expect(root.querySelector('.ds-page__back')?.getAttribute('href')).toBe('/review?q=test');
  });
});
