import { Location } from '@angular/common';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { BehaviorSubject, EMPTY, Subject, of, throwError } from 'rxjs';

import { ApiService } from '../../core/api.service';
import { PermissionService } from '../../core/permissions.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { DocumentsStore, PortalDocument } from '../../state/documents.store';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DocumentViewComponent } from './document-view.component';
import { WikiSectionsComponent } from './wiki-sections.component';

describe('Document version changes', () => {
  const uk = { id: 'uk', lang: 'uk', title: 'Document (UK)' } as PortalDocument;
  const en = { id: 'en', lang: 'en', title: 'Document' } as PortalDocument;
  let params: BehaviorSubject<ReturnType<typeof convertToParamMap>>;
  let store: jasmine.SpyObj<DocumentsStore>;
  let get: jasmine.Spy;
  let fixture: ComponentFixture<DocumentViewComponent>;
  let reader: DocumentViewComponent;

  beforeEach(() => {
    params = new BehaviorSubject(convertToParamMap({ id: uk.id }));
    store = jasmine.createSpyObj('DocumentsStore', ['doc', 'load', 'loadDoc', 'markdown', 'byId']);
    store.load.and.returnValue(of([]));
    store.byId.and.returnValue(new Map());
    store.doc.and.callFake(id => id === uk.id ? uk : en);
    get = jasmine.createSpy();
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        { provide: ActivatedRoute, useValue: { paramMap: params } },
        { provide: Router, useValue: { events: EMPTY, getCurrentNavigation: () => null } },
        { provide: ApiService, useValue: { get } },
        { provide: DocumentsStore, useValue: store },
        { provide: OrgStore, useValue: { ensureLoaded: () => of([]) } },
        { provide: ProjectsStore, useValue: { load: () => of([]), byId: () => ({ name: 'Shop' }) } },
        { provide: PermissionService, useValue: {} },
        { provide: TranslationService, useValue: {} },
        { provide: ConfirmService, useValue: {} },
        { provide: ToastService, useValue: {} },
      ],
    }).overrideComponent(DocumentViewComponent, { set: { template: '', imports: [] } });
    fixture = TestBed.createComponent(DocumentViewComponent);
    reader = fixture.componentInstance;
  });

  function changeLanguage(): void {
    params.next(convertToParamMap({ id: en.id }));
    fixture.detectChanges();
  }

  it('leads back to where it was opened from', () => {
    const back = () => TestBed.createComponent(DocumentViewComponent).componentInstance['back']();
    const from = (state: object) => spyOn(TestBed.inject(Location), 'getState').and.returnValue(state);
    store.doc.and.returnValue({ ...en, projectIds: ['P1'] });
    const state = from({ navigationId: 1 });
    expect(back().link).toBe('/projects/materials');
    state.and.returnValue({ docOrigin: { query: { doc: en.id, q: 'plan' } } });
    expect([back().link, back().query]).toEqual(['/projects/materials', { doc: en.id, q: 'plan' }]);
    state.and.returnValue({ docOrigin: { project: 'P1', query: {} } });
    expect([back().label, back().link]).toEqual(['Shop', ['/projects', 'P1']]);
    state.and.returnValue({ wikiQuery: { q: 'plan' } });
    expect([back().link, back().query]).toEqual(['/wiki', { q: 'plan' }]);
    store.doc.and.returnValue(en);
    state.and.returnValue(null);
    expect(back().link).toBe('/wiki');
  });

  it('prevents a late 404 from replacing the current retryable error', () => {
    const first = new Subject<PortalDocument>();
    store.doc.and.returnValue(undefined);
    store.loadDoc.and.returnValues(first, throwError(() => ({ status: 503 })), EMPTY);
    fixture.detectChanges();
    changeLanguage();
    first.error({ status: 404 });
    expect(reader['loadState']()).toBe('error');
    reader['retryLoad']();
    fixture.detectChanges();
    expect(store.loadDoc.calls.allArgs().map(args => args[0])).toEqual(['uk', 'en', 'en']);
  });

  it('keeps only the read history of the current language', () => {
    const first = new Subject<unknown>();
    get.and.returnValues(first, of([{ by: 'second' }]));
    fixture.detectChanges();
    reader['showReads'](uk);
    changeLanguage();
    expect(reader['readsOpen']()).toBeFalse();
    reader['showReads'](en);
    first.next([{ by: 'first' }]);
    expect(reader['reads']()?.[0].by).toBe('second');
  });

  it('keeps the journal open for retry after a failed request', () => {
    get.and.returnValues(throwError(() => new Error('offline')), of([]));
    fixture.detectChanges();
    reader['showReads'](uk);
    expect(reader['readsOpen']()).toBeTrue();
    expect(reader['readsFailed']()).toBeTrue();
    reader['showReads'](uk);
    expect(reader['readsFailed']()).toBeFalse();
    expect(reader['reads']()).toEqual([]);
  });

  it('cancels the pending Markdown request before showing another language', () => {
    const markdown = new Subject<string>();
    store.markdown.and.returnValue(markdown);
    fixture.detectChanges();
    reader['copyMarkdown'](uk);
    expect(markdown.observed).toBeTrue();
    changeLanguage();
    expect(markdown.observed).toBeFalse();
    expect(reader['copyingMd']()).toBeFalse();
  });
});

describe('Wiki reader sections', () => {
  it('renders searchable text, headings and checklist states, then restores folded groups', () => {
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [provideRouter([]), { provide: DocumentsStore, useValue: {} }],
    });
    const fixture = TestBed.createComponent(WikiSectionsComponent);
    fixture.componentRef.setInput('sections', [
      { type: 'h2', text: 'Checklist' },
      { type: 'list', items: ['Review', 'Send'], checked: [true, false] },
      { type: 'h2', text: 'Next' },
      { type: 'p', text: 'Searchable' },
    ]);
    fixture.componentRef.setInput('collapsible', true);
    fixture.componentRef.setInput('initialGroups', 'all');
    fixture.detectChanges();
    const el: HTMLElement = fixture.nativeElement;
    expect(el.querySelectorAll('h2 button[aria-expanded=true]').length).toBe(2);
    expect(el.textContent).toContain('Searchable');
    expect(el.textContent).toContain('wiki.reader.checked');
    expect(el.textContent).toContain('wiki.reader.unchecked');
    fixture.componentRef.setInput('initialGroups', new Set([0]));
    fixture.detectChanges();
    expect(el.textContent).not.toContain('Searchable');
    expect(el.querySelectorAll('h2 button[aria-expanded=true]').length).toBe(1);
  });
});
