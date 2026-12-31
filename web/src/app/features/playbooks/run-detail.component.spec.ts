import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { BehaviorSubject, Subject, of, throwError } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { ToastService } from '../../../ui/primitives/toast.service';
import { RunDetailComponent } from './run-detail.component';

describe('Run detail', () => {
  let page: RunDetailComponent;
  let get: jasmine.Spy;
  let patch: jasmine.Spy;
  let changes: Subject<string>;
  let route: BehaviorSubject<ReturnType<typeof convertToParamMap>>;
  const detail = (id: string) => ({
    run: {id, status: 'active', startDate: '2027-01-15T00:00:00Z'},
    steps: [
      {stepId: 'first', task: {mine: false, status: 'blocked'}},
      {stepId: 'review', task: {mine: true, responsibleEmail: 'other', status: 'draft'}}
    ]
  });

  beforeEach(() => {
    changes = new Subject();
    route = new BehaviorSubject(convertToParamMap({id: 'one'}));
    get = jasmine.createSpy().and.returnValue(of(detail('one')));
    patch = jasmine.createSpy();
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        {provide: ApiService, useValue: {get, patch}},
        {provide: ActivatedRoute, useValue: {paramMap: route, queryParamMap: of(convertToParamMap({}))}},
        {provide: OrgStore, useValue: {ensureLoaded: () => of([])}},
        {provide: SessionStore, useValue: {isSystemAdmin: () => true, user: () => ({email: 'me'})}},
        {provide: TasksStore, useValue: {linkedRunChanged: changes}},
        {provide: ToastService, useValue: {success: jasmine.createSpy()}},
        {provide: TranslationService, useValue: {lang: () => 'en'}}
      ]
    }).overrideComponent(RunDetailComponent, {set: {template: '', imports: []}});
    const fixture = TestBed.createComponent(RunDetailComponent);
    page = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('uses server membership and retains original numbering when filtered', () => {
    page.filter.set('mine');
    expect(page.visibleSteps().map(s => s.stepId)).toEqual(['review']);
    expect(page.index().get('review')?.number).toBe(2);
  });

  it('retains a stale warning after a transient failure and removes cached data on 404', () => {
    get.and.returnValues(throwError(() => ({status: 503})), throwError(() => ({status: 404})));
    page.reload();
    expect(page.loadError()).toBeTrue();
    expect(page.detail()?.run.id).toBe('one');
    page.reload();
    expect(page.notFound()).toBeTrue();
    expect(page.detail()).toBeNull();
  });

  it('coalesces updates to this run only', fakeAsync(() => {
    changes.next('two');
    tick(250);
    expect(get).toHaveBeenCalledTimes(1);
    changes.next('one');
    changes.next('one');
    tick(250);
    expect(get).toHaveBeenCalledTimes(2);
  }));

  it('ignores a previous route response and prevents duplicate writes', () => {
    const delayed = new Subject<{id: string}>();
    patch.and.returnValue(delayed);
    page.openReschedule();
    page.filter.set('blocked');
    page.submitReschedule(new Event('submit'));
    page.submitReschedule(new Event('submit'));
    expect(patch).toHaveBeenCalledTimes(1);
    get.and.returnValue(of(detail('two')));
    route.next(convertToParamMap({id: 'two'}));
    expect(page.showReschedule()).toBeFalse();
    expect(page.filter()).toBe('all');
    page.openReschedule();
    delayed.next({id: 'one'});
    expect(page.showReschedule()).toBeTrue();
    expect(page.detail()?.run.id).toBe('two');
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('keeps midnight run days in UTC and timed deadlines in local time', () => {
    expect(page.deadlineZone('2027-01-15T00:00:00Z')).toBe('UTC');
    expect(page.deadlineZone('2027-01-15T13:00:00Z')).toBeUndefined();
  });
});
