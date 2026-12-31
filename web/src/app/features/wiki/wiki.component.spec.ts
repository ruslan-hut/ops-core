import { BreakpointObserver } from '@angular/cdk/layout';
import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap } from '@angular/router';
import { TranslateService } from '@ngx-translate/core';
import { EMPTY, Subject, of, throwError } from 'rxjs';

import { PermissionService } from '../../core/permissions.service';
import { WikiRubric } from '../../shared/wiki-rubrics';
import { DocumentsStore } from '../../state/documents.store';
import { OrgStore } from '../../state/org.store';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { WikiStore } from '../../state/wiki.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { WikiComponent } from './wiki.component';

describe('Wiki catalog', () => {
  const section: WikiRubric = {
    id: 'ops', title: 'Operations', order: 1, createdAt: '', updatedAt: '', createdBy: 'admin',
  };
  let rubrics: jasmine.SpyObj<WikiRubricsStore>;
  let documents: jasmine.SpyObj<DocumentsStore>;

  beforeEach(() => {
    rubrics = jasmine.createSpyObj('WikiRubricsStore', ['load', 'patch', 'list']);
    rubrics.load.and.returnValue(of([]));
    rubrics.list.and.returnValue([]);
    documents = jasmine.createSpyObj('DocumentsStore', ['load', 'search', 'list', 'error', 'loading']);
    documents.list.and.returnValue([]);
    documents.load.and.returnValue(of([]));
    documents.search.and.returnValue(of([]));
    TestBed.configureTestingModule({ providers: [
      { provide: WikiRubricsStore, useValue: rubrics },
      { provide: DocumentsStore, useValue: documents },
      { provide: WikiStore, useValue: {
        error: () => false,
        loading: () => false,
        index: () => [{ slug: 'test', title: 'Testing', summary: '', subtitle: '', icon: '', order: 1 }],
      } },
      { provide: OrgStore, useValue: { ensureLoaded: () => of([]) } },
      { provide: PermissionService, useValue: { canEditRubric: () => true } },
      { provide: ConfirmService, useValue: {} },
      { provide: ToastService, useValue: { success: jasmine.createSpy() } },
      { provide: TranslateService, useValue: { onLangChange: EMPTY, instant: (s: string) => s } },
      { provide: BreakpointObserver, useValue: { observe: () => of({ matches: true }) } },
      { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap({}) } } },
      { provide: Router, useValue: { navigate: jasmine.createSpy() } },
    ] }).overrideComponent(WikiComponent, { set: { template: '', imports: [] } });
  });

  function create() {
    return TestBed.createComponent(WikiComponent).componentInstance;
  }

  it('keeps edits after a slow patch, then closes after the next save', () => {
    const reply = new Subject<WikiRubric>();
    rubrics.patch.and.returnValues(reply, of({ ...section, title: 'B' }));
    const page = create();
    page['openSettings'](section);
    page['patchSettings']({ title: 'A' });
    page['saveSettings']();
    page['patchSettings']({ title: 'B' });
    reply.next({ ...section, title: 'A' });
    expect(page['settings']()?.title).toBe('B');
    expect(page['settingsDirty']()).toBeTrue();
    expect(page['newerEdits']()).toBeTrue();
    page['saveSettings']();
    expect(rubrics.patch.calls.mostRecent().args[1].title).toBe('B');
    expect(page['settings']()).toBeNull();
  });

  it('retains title matches and retries the same failed full-text query', fakeAsync(() => {
    documents.search.and.returnValues(throwError(() => new Error('offline')), of([]));
    const fixture = TestBed.createComponent(WikiComponent);
    const page = fixture.componentInstance;
    page['query'].set('test');
    fixture.detectChanges();
    tick(300);
    expect(page['searchFailed']()).toBeTrue();
    expect(page['rowCount']()).toBe(1);
    page['retrySearch']();
    fixture.detectChanges();
    tick(300);
    expect(documents.search).toHaveBeenCalledTimes(2);
    expect(page['incomplete']()).toBeFalse();
  }));

  it('recovers the section tree after a failed load', () => {
    rubrics.load.and.returnValues(throwError(() => new Error('offline')), of([section]));
    const page = create();
    expect(page['rubricsFailed']()).toBeTrue();
    page['loadRubrics']();
    expect(rubrics.load.calls.mostRecent().args[0]).toBeTrue();
    expect(page['rubricsFailed']()).toBeFalse();
  });

  it('shows a single shelf immediately without narrowing the search', () => {
    const page = create();
    expect(page['narrow']()).toBeTrue();
    expect(page['showIndex']()).toBeFalse();
    expect(page['shelf']()).toBe('');
    expect(page['rowCount']()).toBe(1);
  });

  it('clears the query and filters when returning to the mobile index', () => {
    rubrics.list.and.returnValue([section]);
    const page = create();
    page['shelf'].set('handbook');
    page['query'].set('test');
    page['contentOnly'].set(true);
    page['backToIndex']();
    expect(page['showIndex']()).toBeTrue();
    expect(page['filterCount']()).toBe(0);
    expect(page['query']()).toBe('');
  });
});
