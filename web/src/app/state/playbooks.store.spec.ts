import { TestBed } from '@angular/core/testing';
import { Subject, of } from 'rxjs';
import { ApiService } from '../core/api.service';
import { PlaybookRun } from '../shared/models';
import { PlaybooksStore } from './playbooks.store';

describe('PlaybooksStore run refresh', () => {
  const run = { id: 'new', status: 'active' } as PlaybookRun;
  const older = { id: 'older', status: 'completed' } as PlaybookRun;
  let store: PlaybooksStore;
  let delayed: Subject<PlaybookRun[]>;
  let get: jasmine.Spy;

  beforeEach(() => {
    delayed = new Subject<PlaybookRun[]>();
    get = jasmine.createSpy('get').and.returnValues(delayed, of([run, older]));
    TestBed.configureTestingModule({
      providers: [{ provide: ApiService, useValue: { get, post: () => of(run) } }]
    });
    store = TestBed.inject(PlaybooksStore);
  });

  it('refetches the initial list when a launch overtakes it', () => {
    store.loadRuns().subscribe();
    store.instantiate('template', { name: 'new', startDate: '2027-01-15T00:00:00Z' }).subscribe();
    delayed.next([older]);
    expect(get).toHaveBeenCalledTimes(2);
    expect(store.runs()).toEqual([run, older]);
  });

  it('ignores a late response after a newer refresh completed', () => {
    store.loadRuns().subscribe();
    store.loadRuns().subscribe();
    delayed.next([]);
    expect(get).toHaveBeenCalledTimes(2);
    expect(store.runs()).toEqual([run, older]);
  });
});
