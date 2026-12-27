import { Component, inject } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { WorkFilters, rememberWorkFilters } from './work-filters';

/** A stand-in for a Work view: applies the arrival params, as the list does. */
@Component({ standalone: true, template: '' })
class ViewStub {
  readonly wf = rememberWorkFilters(new WorkFilters());
  constructor() {
    this.wf.applyParams(inject(ActivatedRoute).snapshot.queryParamMap);
  }
}

describe('rememberWorkFilters', () => {
  beforeEach(() => {
    localStorage.removeItem('work.filters');
    TestBed.configureTestingModule({
      providers: [provideRouter([{ path: 'work/board', component: ViewStub }])],
    });
  });
  afterEach(() => localStorage.removeItem('work.filters'));

  async function settle(h: RouterTestingHarness): Promise<void> {
    h.detectChanges();
    await h.fixture.whenStable();
  }

  it('remembers picks, writes them to the URL and restores them on a fresh visit', async () => {
    const h = await RouterTestingHarness.create();
    const first = await h.navigateByUrl('/work/board?open=T1', ViewStub);
    first.wf.units.set(['u1']);
    await settle(h);

    const router = TestBed.inject(Router);
    expect(router.url).toContain('role=u1');
    expect(router.url).toContain('open=T1');
    expect(JSON.parse(localStorage.getItem('work.filters') ?? '{}')).toEqual({ role: 'u1' });

    // Leave and come back with no filter in the URL — the pick returns.
    await h.navigateByUrl('/');
    const again = await h.navigateByUrl('/work/board', ViewStub);
    await settle(h);
    expect(again.wf.units()).toEqual(['u1']);
    expect(router.url).toContain('role=u1');
  });

  it('remembers the search across leaving Work, and keeps it when the view re-applies', async () => {
    const h = await RouterTestingHarness.create();
    const first = await h.navigateByUrl('/work/board?role=u1', ViewStub);
    first.wf.query.set('invoice');
    await settle(h);
    expect(JSON.parse(localStorage.getItem('work.filters') ?? '{}')).toEqual({ role: 'u1', q: 'invoice' });
    expect(TestBed.inject(Router).url).not.toContain('q=');

    // The URL echo of the picks re-applies them; the search typed stays.
    first.wf.applyParams(TestBed.inject(ActivatedRoute).snapshot.queryParamMap);
    expect(first.wf.query()).toBe('invoice');

    await h.navigateByUrl('/');
    const again = await h.navigateByUrl('/work/board', ViewStub);
    await settle(h);
    expect(again.wf.query()).toBe('invoice');
    expect(again.wf.units()).toEqual(['u1']);
  });

  it('takes a search from the URL over the remembered one, and an empty q clears it', async () => {
    localStorage.setItem('work.filters', JSON.stringify({ q: 'old' }));
    const h = await RouterTestingHarness.create();
    const v = await h.navigateByUrl('/work/board?q=fresh', ViewStub);
    await settle(h);
    expect(v.wf.query()).toBe('fresh');
    expect(JSON.parse(localStorage.getItem('work.filters') ?? '{}')).toEqual({ q: 'fresh' });

    await h.navigateByUrl('/');
    const cleared = await h.navigateByUrl('/work/board?q=&role=u1', ViewStub);
    await settle(h);
    expect(cleared.wf.query()).toBe('');
  });

  it('keeps the search when the filters are reset', async () => {
    const h = await RouterTestingHarness.create();
    const v = await h.navigateByUrl('/work/board?role=u1', ViewStub);
    v.wf.query.set('invoice');
    v.wf.reset();
    await settle(h);
    expect(JSON.parse(localStorage.getItem('work.filters') ?? '{}')).toEqual({ q: 'invoice' });
  });

  it('clears the memory on reset', async () => {
    const h = await RouterTestingHarness.create();
    const v = await h.navigateByUrl('/work/board?role=u1', ViewStub);
    await settle(h);
    v.wf.reset();
    await settle(h);
    expect(JSON.parse(localStorage.getItem('work.filters') ?? '{}')).toEqual({});
    expect(TestBed.inject(Router).url).not.toContain('role=');
  });
});
