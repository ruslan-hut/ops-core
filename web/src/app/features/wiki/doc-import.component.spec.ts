import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap } from '@angular/router';
import { TranslateService } from '@ngx-translate/core';
import { of, Subject, throwError } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { DocumentsStore } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DocImportComponent } from './doc-import.component';
import { DocPreview, InventoryLink } from './doc-import.logic';

describe('Document import', () => {
  const preview: DocPreview = { title: 'A', kind: 'document', sections: [], warnings: [] };
  const link: InventoryLink = {
    title: 'A', normKey: 'a', url: 'https://example.org/a', fetchable: true, provider: 'other', references: [],
  };

  function setup(project = '') {
    const get = jasmine.createSpy().and.returnValue(of({ links: [link] }));
    const post = jasmine.createSpy().and.returnValue(new Subject());
    const postForm = jasmine.createSpy().and.returnValue(of(preview));
    const create = jasmine.createSpy().and.returnValue(new Subject());
    const ask = jasmine.createSpy().and.resolveTo(false);
    const navigate = jasmine.createSpy();
    TestBed.configureTestingModule({
      imports: [DocImportComponent],
      providers: [
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap({ project }) } } },
        { provide: Router, useValue: { navigate } },
        { provide: ApiService, useValue: { get, post, postForm } },
        { provide: TranslateService, useValue: { instant: (k: string) => k, currentLang: 'uk' } },
        { provide: DocumentsStore, useValue: { load: () => of([]), create } },
        { provide: ProjectsStore, useValue: { load: () => of([]) } },
        { provide: WikiRubricsStore, useValue: { byId: (id: string) => id ? { access: 'chiefs' } : undefined } },
        { provide: ToastService, useValue: jasmine.createSpyObj('toast', ['danger', 'success']) },
        { provide: ConfirmService, useValue: { ask } },
      ],
    }).overrideComponent(DocImportComponent, { set: { template: '', imports: [] } });
    const page = TestBed.createComponent(DocImportComponent).componentInstance;
    function paste() {
      page['startPaste'](link);
      page['pasteText'].set('text');
      page['runPaste']();
    }
    return { page, get, post, postForm, create, ask, navigate, paste };
  }

  it('shows inherited rubric access and lets the server apply it', () => {
    const { page, paste, post } = setup();
    paste();
    page['updateDraft']({ ...page['draft']()!, rubricId: 'private' });
    expect(page['draft']()?.access).toBe('chiefs');
    page['commit']();
    const body = post.calls.mostRecent().args[1];
    expect(body.rubricId).toBe('private');
    expect(body.access).toBeUndefined();
    expect(body.readers).toBeUndefined();
  });

  it('preserves an intentional access override', () => {
    const { page, paste, post } = setup();
    paste();
    page['updateDraft']({ ...page['draft']()!, rubricId: 'private' });
    page['updateDraft']({ ...page['draft']()!, access: '' });
    page['commit']();
    expect(post.calls.mostRecent().args[1].access).toBe('company');
  });

  it('binds both import paths to the project and allows concurrent distinct links', () => {
    const { page, paste, create, post } = setup('project');
    page['linkOnly'](link);
    page['linkOnly'](link);
    page['linkOnly']({ ...link, normKey: 'b', url: 'https://example.org/b' });
    expect(create).toHaveBeenCalledTimes(2);
    expect(create.calls.first().args[0].projectIds).toEqual(['project']);
    paste();
    expect(page['draft']()?.access).toBe('project');
    page['commit']();
    const body = post.calls.mostRecent().args[1];
    expect(body.projectIds).toEqual(['project']);
    expect(body.access).toBeUndefined();
  });

  it('cancels the parser on return and never assigns old content to a new source', async () => {
    const { page, paste, postForm, ask } = setup();
    const delayed = new Subject<DocPreview>();
    postForm.and.returnValue(delayed);
    paste();
    ask.and.resolveTo(true);
    await page['backToList']();
    expect(delayed.observed).toBeFalse();
    page['startUpload']({ ...link, normKey: 'b', url: 'https://example.org/b' });
    delayed.next(preview);
    expect(page['step']()).toBe('upload');
    expect(page['draft']()).toBeNull();
  });

  it('keeps unsaved input on declined navigation and locks a pending save', async () => {
    const { page, paste, post } = setup();
    page['startPaste'](null);
    page['pasteText'].set('keep');
    await page['backToList']();
    expect(page['pasteText']()).toBe('keep');
    paste();
    const event = new Event('beforeunload', { cancelable: true });
    page.beforeUnload(event as BeforeUnloadEvent);
    expect(event.defaultPrevented).toBeTrue();
    page['commit']();
    page['commit']();
    expect(post).toHaveBeenCalledTimes(1);
    expect(await page.canLeave()).toBeFalse();
  });

  it('keeps the editor on a duplicate and exposes the existing document', () => {
    const { page, paste, post, navigate } = setup();
    paste();
    post.and.returnValue(throwError(() => ({ error: { code: 'duplicate_source', details: { id: 'existing' } } })));
    page['commit']();
    expect(page['duplicateId']()).toBe('existing');
    expect(page['draft']()?.title).toBe('A');
    expect(page['saving']()).toBeFalse();
    expect(navigate).not.toHaveBeenCalled();
  });

  it('distinguishes a failed inventory request from an empty result and retries', () => {
    const { page, get } = setup();
    get.and.returnValues(throwError(() => new Error()), of({ links: [] }));
    page['loadInventory']();
    expect(page['inventoryFailed']()).toBeTrue();
    page['loadInventory']();
    expect(page['inventoryFailed']()).toBeFalse();
    expect(page['inventory']()).toEqual([]);
    expect([1, 2, 5, 11, 21].map(n => page['refsKey'](n).split('.').pop()))
      .toEqual(['one', 'few', 'many', 'many', 'one']);
  });
});
