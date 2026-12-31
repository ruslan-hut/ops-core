import { TestBed } from '@angular/core/testing';
import { Subject } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Dashboard } from '../shared/models';
import { DashboardStore } from './dashboard.store';

describe('DashboardStore scope changes', () => {
  let store: DashboardStore;
  let requests: { path: string; response: Subject<Dashboard> }[];
  const mine = { upcomingDeadlines: [{ title: 'Personal' }] } as Dashboard;
  const team = { upcomingDeadlines: [{ title: 'Team' }] } as Dashboard;

  beforeEach(() => {
    requests = [];
    const api = {
      get(path: string) {
        const response = new Subject<Dashboard>();
        requests.push({ path, response });
        return response;
      },
    };
    TestBed.configureTestingModule({ providers: [{ provide: ApiService, useValue: api }] });
    store = TestBed.inject(DashboardStore);
  });

  it('hides the old summary while loading and retries the failed scope', () => {
    store.load('mine').subscribe();
    requests[0].response.next(mine);
    store.load('team').subscribe({ error: () => {} });
    expect(store.loading()).toBeTrue();
    expect(store.data()).toBeNull();
    requests[1].response.error(new Error('offline'));
    expect(store.error()).toBeTrue();
    expect(store.data()).toBeNull();
    store.load().subscribe();
    expect(requests[2].path).toBe('/dashboard?scope=team');
    requests[2].response.next(team);
    expect(store.data()).toBe(team);
    expect(store.loading()).toBeFalse();
    expect(store.error()).toBeFalse();
  });

  it('ignores a late response and a late error from older scopes', () => {
    store.load('mine').subscribe();
    store.load('doing').subscribe({ error: () => {} });
    store.load('team').subscribe();
    requests[2].response.next(team);
    requests[0].response.next(mine);
    requests[1].response.error(new Error('offline'));
    expect(store.data()).toBe(team);
    expect(store.error()).toBeFalse();
  });
});
