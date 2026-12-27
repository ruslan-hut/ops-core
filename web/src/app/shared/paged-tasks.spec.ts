import { Observable, Subject, of, throwError } from 'rxjs';
import { PagedTasks, TaskPage } from './paged-tasks';

interface Row { id: string }

const rows = (from: number, n: number): Row[] =>
  Array.from({ length: n }, (_, i) => ({ id: `T${from + i}` }));

/** A server of `total` rows, answering whatever window is asked. */
function server(total: number) {
  const asked: { offset: number; limit: number }[] = [];
  const fetch = (offset: number, limit: number): Observable<TaskPage<Row>> => {
    asked.push({ offset, limit });
    return of({ items: rows(offset, Math.max(0, Math.min(limit, total - offset))), total });
  };
  return { fetch, asked };
}

describe('PagedTasks', () => {
  it('asks nothing until loaded', () => {
    const s = server(5);
    const p = new PagedTasks<Row>(s.fetch, 2);
    expect(s.asked.length).toBe(0);
    expect(p.loaded()).toBeFalse();
    expect(p.hasMore()).toBeFalse();
  });

  it('loads the first page and appends the next ones until the total', () => {
    const s = server(5);
    const p = new PagedTasks<Row>(s.fetch, 2);
    p.load();
    expect(p.items().map((r) => r.id)).toEqual(['T0', 'T1']);
    expect(p.total()).toBe(5);
    expect(p.hasMore()).toBeTrue();
    p.more();
    p.more();
    expect(p.items().map((r) => r.id)).toEqual(['T0', 'T1', 'T2', 'T3', 'T4']);
    expect(p.hasMore()).toBeFalse();
    expect(s.asked).toEqual([{ offset: 0, limit: 2 }, { offset: 2, limit: 2 }, { offset: 4, limit: 2 }]);
  });

  it('drops a row that a later page repeats', () => {
    const p = new PagedTasks<Row>((offset) => of({ items: offset === 0 ? rows(0, 2) : rows(1, 2), total: 4 }), 2);
    p.load();
    p.more();
    expect(p.items().map((r) => r.id)).toEqual(['T0', 'T1', 'T2']);
  });

  it('refreshes as many rows as are shown, keeping them until the answer', () => {
    const s = server(10);
    const p = new PagedTasks<Row>(s.fetch, 3);
    p.load();
    p.more();
    const reply = new Subject<TaskPage<Row>>();
    const q = new PagedTasks<Row>(() => reply, 3);
    expect(p.items().length).toBe(6);
    p.refresh();
    expect(s.asked[s.asked.length - 1]).toEqual({ offset: 0, limit: 6 });
    expect(p.items().length).toBe(6);

    q.refresh();
    expect(q.loading()).toBeTrue();
    reply.next({ items: rows(0, 1), total: 1 });
    expect(q.items().length).toBe(1);
    expect(q.loading()).toBeFalse();
  });

  it('keeps what it has when a page fails, and tries again', () => {
    let fail = false;
    const s = server(4);
    const p = new PagedTasks<Row>((o, l) => (fail ? throwError(() => new Error('x')) : s.fetch(o, l)), 2);
    p.load();
    fail = true;
    p.more();
    expect(p.failed()).toBeTrue();
    expect(p.items().length).toBe(2);
    fail = false;
    p.retry();
    expect(p.failed()).toBeFalse();
    expect(p.items().length).toBe(4);
  });

  it('retries the request that failed, not the next page', () => {
    let fail = false;
    const s = server(6);
    const p = new PagedTasks<Row>((o, l) => (fail ? throwError(() => new Error('x')) : s.fetch(o, l)), 2);
    p.load();
    p.more();
    fail = true;
    p.refresh();
    expect(p.failed()).toBeTrue();
    fail = false;
    p.retry();
    expect(s.asked[s.asked.length - 1]).toEqual({ offset: 0, limit: 4 });
    expect(p.items().map((r) => r.id)).toEqual(['T0', 'T1', 'T2', 'T3']);
  });

  it('a new load drops the answer still in flight', () => {
    const first = new Subject<TaskPage<Row>>();
    let calls = 0;
    const p = new PagedTasks<Row>(() => (calls++ === 0 ? first : of({ items: rows(7, 1), total: 1 })), 2);
    p.load();
    p.load();
    first.next({ items: rows(0, 2), total: 2 });
    expect(p.items().map((r) => r.id)).toEqual(['T7']);
  });

  it('clear forgets everything', () => {
    const p = new PagedTasks<Row>(server(3).fetch, 2);
    p.load();
    p.clear();
    expect(p.items()).toEqual([]);
    expect(p.total()).toBe(0);
    expect(p.loaded()).toBeFalse();
  });
});
