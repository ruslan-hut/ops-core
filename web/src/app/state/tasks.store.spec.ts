import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, fakeAsync, tick } from '@angular/core/testing';

import { TasksStore } from './tasks.store';
import { Task } from '../shared/models';

const task = (id: string, title = id): Task => ({
  id, title, status: 'in_progress', priority: 'medium',
} as Task);

/** A full page — what makes the store report `capped`. */
const fullPage = (): Task[] => Array.from({ length: 1000 }, (_, i) => task(`T${i}`));

describe('TasksStore.query', () => {
  let store: TasksStore;
  let http: HttpTestingController;
  const owner = {};

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    store = TestBed.inject(TasksStore);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const isWindow = (r: { url: string; params: { keys(): string[] } }) =>
    r.url.endsWith('/tasks') && r.params.keys().sort().join() === 'limit,view';
  const withSearch = (q: string) => (r: { params: { get(k: string): string | null } }) =>
    r.params.get('search') === q;

  /** The window, full, with the server's count of the whole set. */
  const loadCapped = (total = 5000): void => {
    store.load().subscribe();
    http.expectOne(isWindow).flush(fullPage(), { headers: { 'X-Total-Count': String(total) } });
  };

  it('reads capped from X-Total-Count, not from the page length', () => {
    store.load().subscribe();
    http.expectOne(isWindow).flush([task('T1')], { headers: { 'X-Total-Count': '1' } });
    expect(store.capped()).toBeFalse();

    store.load().subscribe();
    http.expectOne(isWindow).flush([task('T1')], { headers: { 'X-Total-Count': '7' } });
    expect(store.capped()).toBeTrue();
    expect(store.total()).toBe(7);
  });

  it('settles a bulk edit only after the filter has been answered again', fakeAsync(() => {
    loadCapped();
    store.query(owner, { search: 'GLS' });
    tick(300);
    http.expectOne(withSearch('GLS')).flush([task('T5000')], { headers: { 'X-Total-Count': '1' } });

    let done = false;
    store.bulkPriority(['T5000'], 'high').subscribe(() => { done = true; });
    http.expectOne((r) => r.url.endsWith('/tasks/bulk-priority')).flush({ updated: 1, skipped: 0 });
    http.expectOne(isWindow).flush(fullPage(), { headers: { 'X-Total-Count': '5000' } });
    expect(done).toBeFalse();
    tick(300);
    http.expectOne(withSearch('GLS')).flush([{ ...task('T5000'), priority: 'high' }], { headers: { 'X-Total-Count': '1' } });
    expect(done).toBeTrue();
    expect(store.byId('T5000')?.priority).toBe('high');
  }));

  it('asks nothing while the window is the whole set', fakeAsync(() => {
    store.load().subscribe();
    http.expectOne(isWindow).flush([task('T1')], { headers: { 'X-Total-Count': '1' } });
    store.query(owner, { search: 'GLS' });
    tick(300);
    http.expectNone(withSearch('GLS'));
    expect(store.filtered()).toBeNull();
  }));

  it('asks a search set before the load once the load turns out capped', fakeAsync(() => {
    store.query(owner, { search: 'GLS', lens: 'mine' });
    tick(300);
    http.expectNone(withSearch('GLS'));

    loadCapped();
    tick(300);
    const req = http.expectOne(withSearch('GLS'));
    expect(req.request.params.get('lens')).toBe('mine');
    expect(req.request.params.get('limit')).toBe('1000');
    req.flush([task('Told', 'comex PL: GLS tracking')], { headers: { 'X-Total-Count': '1' } });
    expect(store.filtered()?.map((t) => t.id)).toEqual(['Told']);
    expect(store.byId('Told')?.title).toBe('comex PL: GLS tracking');
    // The window itself is not touched.
    expect(store.tasks().length).toBe(1000);
  }));

  it('debounces a typed search into one request, and asks the same state once', fakeAsync(() => {
    loadCapped();
    store.query(owner, { search: 'GL' });
    store.query(owner, { search: 'GLS' });
    tick(300);
    http.expectNone(withSearch('GL'));
    http.expectOne(withSearch('GLS')).flush([]);

    store.query(owner, { search: 'GLS' });
    tick(300);
    http.expectNone(withSearch('GLS'));
  }));

  it('cancels the request of a state that was replaced', fakeAsync(() => {
    loadCapped();
    store.query(owner, { tag: 'ads' });
    tick(300);
    const first = http.expectOne((r) => r.params.get('tag') === 'ads');
    store.query(owner, { tag: 'q4' });
    tick(300);
    expect(first.cancelled).toBeTrue();
    http.expectOne((r) => r.params.get('tag') === 'q4').flush([task('Q')]);
    expect(store.filtered()?.map((t) => t.id)).toEqual(['Q']);
  }));

  it('replaces the answer rather than adding to it', fakeAsync(() => {
    loadCapped();
    store.query(owner, { tag: 'ads' });
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'ads').flush([task('A1'), task('A2')]);
    store.query(owner, { tag: 'q4' });
    expect(store.filtered()).toBeNull();
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'q4').flush([task('Q')]);
    expect(store.filtered()?.map((t) => t.id)).toEqual(['Q']);
  }));

  it('says when the answer is itself a prefix', fakeAsync(() => {
    loadCapped();
    store.query(owner, { lens: 'team' });
    tick(300);
    http.expectOne((r) => r.params.get('lens') === 'team')
      .flush([task('A'), task('B')], { headers: { 'X-Total-Count': '1500' } });
    expect(store.filteredCapped()).toBeTrue();
    expect(store.filteredTotal()).toBe(1500);
  }));

  it('asks again after every load, keeping the answer meanwhile', fakeAsync(() => {
    loadCapped();
    store.query(owner, { tag: 'ads' });
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'ads').flush([task('Told')]);

    loadCapped();
    expect(store.filtered()?.map((t) => t.id)).toEqual(['Told']);
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'ads').flush([task('Told'), task('Tnew')]);
    expect(store.filtered()?.length).toBe(2);
  }));

  it('drops the answer once the filters are cleared, and asks nothing', fakeAsync(() => {
    loadCapped();
    store.query(owner, { tag: 'ads' });
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'ads').flush([task('Told')]);

    store.query(owner, {});
    tick(300);
    expect(store.filtered()).toBeNull();
    expect(store.querying()).toBeFalse();
    expect(store.byId('Told')).toBeUndefined();
    http.expectNone((r) => r.params.has('tag'));
  }));

  it('lets a screen release only its own query', fakeAsync(() => {
    const other = {};
    loadCapped();
    store.query(owner, { tag: 'ads' });
    store.query(other, { tag: 'q4' });
    store.release(owner);
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'q4').flush([]);
    expect(store.querying()).toBeTrue();
  }));

  it('keeps the answer current with tasks that change on the server', fakeAsync(() => {
    loadCapped();
    store.query(owner, { tag: 'ads' }, (t) => (t.tags ?? []).includes('ads'));
    tick(300);
    http.expectOne((r) => r.params.get('tag') === 'ads')
      .flush([{ ...task('Told'), tags: ['ads'] }]);

    store.applyUpdated({ ...task('Told'), tags: ['q4'] });
    expect(store.filtered()?.map((t) => t.id)).toEqual([]);

    store.applyCreated({ ...task('Tnew'), tags: ['ads'] });
    store.applyCreated({ ...task('Tother'), tags: ['q4'] });
    expect(store.filtered()?.map((t) => t.id)).toEqual(['Tnew']);
  }));

  it('asks the union of several sets and counts each once', fakeAsync(() => {
    loadCapped();
    store.query(owner, [{ lens: 'mine', open: '1' }, { created_by: 'a@x', open: '1' }]);
    tick(300);
    http.expectOne((r) => r.params.get('lens') === 'mine').flush([task('A'), task('B')]);
    http.expectOne((r) => r.params.get('created_by') === 'a@x').flush([task('B'), task('C')]);
    expect(store.filtered()?.map((t) => t.id)).toEqual(['A', 'B', 'C']);
  }));

  it('distinguishes a failed capped search from an empty answer and retries the same filter', fakeAsync(() => {
    loadCapped();
    store.query(owner, { search: 'unseen' });
    expect(store.queryPending()).toBeTrue();
    tick(300);
    http.expectOne(withSearch('unseen')).flush(null, { status: 503, statusText: 'Unavailable' });
    expect(store.queryFailed()).toBeTrue();
    expect(store.queryPending()).toBeFalse();
    store.retryQuery();
    expect(store.queryPending()).toBeTrue();
    expect(store.queryFailed()).toBeFalse();
    tick(300);
    http.expectOne(withSearch('unseen')).flush([]);
    expect(store.filtered()).toEqual([]);
    expect(store.queryPending()).toBeFalse();
    expect(store.queryFailed()).toBeFalse();
  }));

  it('asks again on the next change after a failure', fakeAsync(() => {
    loadCapped();
    store.query(owner, { search: 'GLS' });
    tick(300);
    http.expectOne(withSearch('GLS')).flush(null, { status: 500, statusText: 'err' });
    expect(store.filtered()).toBeNull();

    loadCapped();
    tick(300);
    http.expectOne(withSearch('GLS')).flush([]);
    expect(store.filtered()).toEqual([]);
  }));
});

describe('TasksStore.load with tasks read one by one', () => {
  let store: TasksStore;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    store = TestBed.inject(TasksStore);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const isWindow = (r: { url: string; params: { keys(): string[] } }) =>
    r.url.endsWith('/tasks') && r.params.keys().sort().join() === 'limit,view';
  const one = (id: string) => (r: { url: string }) => r.url.endsWith(`/tasks/${id}`);

  const load = (items: Task[]): void => {
    store.load().subscribe();
    http.expectOne(isWindow).flush(items, { headers: { 'X-Total-Count': String(items.length) } });
  };

  /** The panel's case: a closed or restricted task opened by link, outside
   *  the window, then the list reloads after a socket reconnect. */
  const openOutside = (): void => {
    load([task('T1')]);
    store.fetchOne('Tout').subscribe();
    http.expectOne(one('Tout')).flush({ ...task('Tout'), status: 'closed' });
  };

  it('keeps a task read on its own when the reloaded list does not hold it', () => {
    openOutside();
    load([task('T1'), task('T2')]);
    expect(store.byId('Tout')?.status).toBe('closed');
    expect(store.tasks().map((t) => t.id)).toEqual(['Tout', 'T1', 'T2']);
    // Counted from the window, not from what was kept beside it.
    expect(store.total()).toBe(2);
    expect(store.capped()).toBeFalse();

    http.expectOne(one('Tout')).flush({ ...task('Tout', 'renamed'), status: 'closed' });
    expect(store.byId('Tout')?.title).toBe('renamed');
  });

  it('drops it once the server no longer lets the caller read it', () => {
    openOutside();
    load([task('T1')]);
    http.expectOne(one('Tout')).flush(null, { status: 404, statusText: 'Not Found' });
    expect(store.byId('Tout')).toBeUndefined();

    load([task('T1')]);
    http.expectNone(one('Tout'));
  });

  it('keeps the copy through a failure other than 404', () => {
    openOutside();
    load([task('T1')]);
    http.expectOne(one('Tout')).flush(null, { status: 502, statusText: 'Bad Gateway' });
    expect(store.byId('Tout')).toBeDefined();
  });

  it('asks nothing extra when the reloaded list holds it again', () => {
    openOutside();
    load([task('T1'), { ...task('Tout', 'fresh'), status: 'closed' }]);
    http.expectNone(one('Tout'));
    expect(store.byId('Tout')?.title).toBe('fresh');
    expect(store.tasks().length).toBe(2);
  });

  it('does not hold on to tasks only the old window had', () => {
    load([task('T1'), task('T2')]);
    load([task('T2')]);
    expect(store.byId('T1')).toBeUndefined();
  });
});

describe('TasksStore bodies', () => {
  let store: TasksStore;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    store = TestBed.inject(TasksStore);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const full = (id: string, status: Task['status']): Task => ({
    ...task(id), status,
    comments: [{ id: 'c1', text: 'x' }], history: [], checkins: [], escalations: [],
  } as unknown as Task);

  it('asks the list as rows', () => {
    store.load().subscribe();
    const req = http.expectOne((r) => r.url.endsWith('/tasks'));
    expect(req.request.params.get('view')).toBe('summary');
    req.flush([]);
  });

  it('keeps the whole task read for the card, and only a row in the list', () => {
    store.fetchOne('T1').subscribe();
    http.expectOne((r) => r.url.endsWith('/tasks/T1')).flush(full('T1', 'awaiting_review'));
    expect(store.body('T1')?.comments.length).toBe(1);
    const row = store.byId('T1');
    expect(row?.commentCount).toBe(1);
    expect((row as unknown as Task).comments).toBeUndefined();
  });

  it('brings an open card up to date from a realtime event, and leaves unread bodies unread', () => {
    store.fetchOne('T1').subscribe();
    http.expectOne((r) => r.url.endsWith('/tasks/T1')).flush(full('T1', 'awaiting_review'));
    store.applyUpdated(full('T1', 'closed'));
    store.applyUpdated(full('T2', 'closed'));
    expect(store.body('T1')?.status).toBe('closed');
    expect(store.body('T2')).toBeUndefined();
    expect(store.byId('T2')?.status).toBe('closed');
  });
});
