import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { DocumentReadsComponent } from './document-reads.component';
import { JournalComponent } from './journal.component';
import { LogsComponent } from './logs.component';

describe('Administration journals', () => {
  let http: HttpTestingController;
  const get = (path: string) => http.expectOne(r => r.url.endsWith('/' + path));
  const logs = () => get('admin/logs');
  const failure = { status: 503, statusText: 'Unavailable' };
  const page = (lastSeq: number, count = 1, ringId = 'a') => ({
    ringId, lastSeq, capacity: 5000,
    entries: Array.from({ length: count }, (_, i) => ({ seq: lastSeq - i, msg: 'entry', level: 'warn' })),
  });

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  function logView() {
    const view = TestBed.createComponent(LogsComponent).componentInstance;
    view['reload']();
    logs().flush(page(10));
    return view;
  }

  it('cancels history and superseded requests when the filter changes', () => {
    const view = logView();
    view['loadOlder']();
    const older = logs();
    view['setLevel']('info');
    const info = logs();
    view['setLevel']('error');
    expect(older.cancelled).toBeTrue();
    expect(info.cancelled).toBeTrue();
    const latest = logs();
    expect(latest.request.params.get('level')).toBe('error');
    latest.flush(page(12));
    expect(view['store'].entries().map(e => e.seq)).toEqual([12]);
    expect(view['loadingOlder']()).toBeFalse();
  });

  it('never advances a live cursor from history', () => {
    const store = logView()['store'];
    store.loadOlder()!.subscribe();
    logs().flush({ ...page(9), lastSeq: 15 });
    store.poll().subscribe();
    const poll = logs();
    expect(poll.request.params.get('after')).toBe('10');
    poll.flush(page(15, 5));
    expect(store.entries().map(e => e.seq)).toEqual([15, 14, 13, 12, 11, 10, 9]);
  });

  it('fills a burst past the API limit without skipping arrivals during backfill', () => {
    const store = logView()['store'];
    store.poll().subscribe();
    logs().flush(page(1012, 1000));
    const extra = logs();
    expect(extra.request.params.get('before')).toBe('13');
    expect(extra.request.params.get('after')).toBe('10');
    extra.flush({ ...page(12, 2), lastSeq: 1015 });
    expect(store.lastSeq()).toBe(1012);
    expect(store.entries().slice(-3).map(e => e.seq)).toEqual([12, 11, 10]);
  });

  it('warns when the live cursor has fallen outside the ring', () => {
    const store = logView()['store'];
    store.poll().subscribe();
    logs().flush(page(6000));
    expect(store.gap()).toBeTrue();
    expect(store.entries().map(e => e.seq)).toEqual([6000]);
  });

  it('discards expanded rows and pending counts after restart even if the new sequence is higher', () => {
    const view = logView();
    view['toggleOpen'](10);
    view['pending'].set(3);
    view['loadOlder']();
    logs().flush(page(12, 0, 'b'));
    const fresh = logs();
    expect(fresh.request.params.has('before')).toBeFalse();
    fresh.flush(page(12, 3, 'b'));
    expect(view['pending']()).toBe(0);
    expect(view['isOpen'](10)).toBeFalse();
    expect(view['store'].entries().length).toBe(3);
  });

  it('retries a failed refresh without a cursor and retains stale status until success', () => {
    const view = logView();
    view['reload']();
    logs().flush({}, failure);
    const store = view['store'];
    expect(store.error()).toBeTrue();
    expect(store.entries().length).toBe(1);
    store.poll().subscribe();
    const fresh = logs();
    expect(fresh.request.params.has('after')).toBeFalse();
    fresh.flush(page(20));
    expect(store.error()).toBeFalse();
  });

  it('keeps audit records on directory failure and cancels earlier pages on refresh', () => {
    const view = TestBed.createComponent(JournalComponent).componentInstance;
    view.load();
    get('admin/audit').flush({ entries: [{ id: 'one', method: 'PATCH', route: '/admin/settings' }], more: true });
    get('users').flush([]);
    get('org/tree').flush({}, failure);
    expect(view['visible']().length).toBe(1);
    view.loadMore();
    const more = get('admin/audit');
    view.load();
    expect(more.cancelled).toBeTrue();
    get('admin/audit').flush({ entries: [], more: false });
    get('users').flush([]);
    get('org/tree').flush({ units: [] });
    expect(view['visible']()).toEqual([]);
  });

  it('renders reads without names and retries only the directory', () => {
    const view = TestBed.createComponent(DocumentReadsComponent).componentInstance;
    view.load();
    get('admin/document-reads').flush([{ id: 'one', by: 'a@example.com', title: 'Plan' }]);
    get('users').flush({}, failure);
    expect(view['visible']().length).toBe(1);
    view['peopleRead'].retry();
    get('users').flush([{ email: 'a@example.com', name: 'Reader' }]);
    view['q'].set('reader');
    expect(view['visible']().length).toBe(1);
  });
});
