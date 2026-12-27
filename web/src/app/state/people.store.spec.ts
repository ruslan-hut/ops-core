import { TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import { ApiService } from '../core/api.service';
import { DirectoryPerson, PeopleStore } from './people.store';

describe('PeopleStore.chiefsOf', () => {
  const rows: DirectoryPerson[] = [
    { email: 'lead@x', name: 'Lead', assignable: true, chiefEmail: 'boss@x' },
    { email: 'smm@x', name: 'Smm', assignable: true, chiefEmail: 'lead@x' },
    { email: 'smm2@x', name: 'Smm Two', assignable: true, chiefEmail: 'lead@x' },
    { email: 'boss@x', name: 'Boss', assignable: true },
    { email: 'orphan@x', name: 'Orphan', assignable: true, chiefEmail: 'gone@x' },
  ];
  let store: PeopleStore;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [{ provide: ApiService, useValue: { get: () => of(rows) } }],
    });
    store = TestBed.inject(PeopleStore);
    store.load().subscribe();
  });

  it('names the assignee chief, once for several assignees', () => {
    expect(store.chiefsOf(['SMM@x', 'smm2@x']).map((p) => p.email)).toEqual(['lead@x']);
  });

  it('skips a chief who is also doing the work', () => {
    expect(store.chiefsOf(['smm@x', 'lead@x']).map((p) => p.email)).toEqual(['boss@x']);
  });

  it('suggests nobody when the chief has no account or there is none', () => {
    expect(store.chiefsOf(['orphan@x'])).toEqual([]);
    expect(store.chiefsOf(['boss@x'])).toEqual([]);
  });
});

describe('PeopleStore.assignableIn', () => {
  const rows: DirectoryPerson[] = [
    { email: 'mate@x', name: 'Mate', assignable: true, taskAssignable: true },
    { email: 'dev@x', name: 'Dev', assignable: false, taskAssignable: false },
    { email: 'stranger@x', name: 'Stranger', assignable: false, taskAssignable: false },
  ];
  let store: PeopleStore;

  beforeEach(() => {
    // A fresh array per request, as the real HTTP call gives.
    TestBed.configureTestingModule({
      providers: [{ provide: ApiService, useValue: { get: () => of(rows.map((r) => ({ ...r }))) } }],
    });
    store = TestBed.inject(PeopleStore);
    store.load().subscribe();
  });

  it('adds the project circle to the people the caller may assign', () => {
    expect(store.assignableIn(['dev@x']).map((p) => p.email)).toEqual(['mate@x', 'dev@x']);
  });

  it('an empty circle is the department rule alone', () => {
    expect(store.assignableIn([])).toBe(store.taskAssignableOptions());
  });

  it('gives the same array back, so the picker input does not change on every pass', () => {
    expect(store.assignableIn(['dev@x'])).toBe(store.assignableIn(['dev@x']));
    expect(store.assignableIn(['dev@x'])).not.toBe(store.assignableIn(['stranger@x']));
  });

  it('rebuilds after the directory reloads', () => {
    const before = store.assignableIn(['dev@x']);
    store.load().subscribe();
    expect(store.assignableIn(['dev@x'])).not.toBe(before);
  });
});
