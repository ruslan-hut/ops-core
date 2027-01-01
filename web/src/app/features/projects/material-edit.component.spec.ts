import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap } from '@angular/router';
import { of, Subject } from 'rxjs';
import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { DocumentsStore } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import { OrgStore } from '../../state/org.store';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { MaterialEditComponent } from './material-edit.component';

describe('Wiki Markdown editor', () => {
  function setup(project = '') {
    const rubric = signal<{ access: string } | null>(null);
    const loading = new Subject<void>();
    const retry = new Subject<void>();
    const created = new Subject<{ document: { id: string } }>();
    const create = jasmine.createSpy().and.returnValue(created);
    const patch = jasmine.createSpy().and.returnValue(of({ document: { id: 'saved' } }));
    const previewMarkdown = jasmine.createSpy();
    const navigate = jasmine.createSpy();
    const ask = jasmine.createSpy().and.resolveTo(false);
    TestBed.configureTestingModule({
      imports: [MaterialEditComponent],
      providers: [
        { provide: ActivatedRoute, useValue: { snapshot: {
          paramMap: convertToParamMap({}), queryParamMap: convertToParamMap({ rubric: 'r', project }), data: { wiki: !project },
        } } },
        { provide: Router, useValue: { navigate } },
        { provide: DocumentsStore, useValue: { create, patch, previewMarkdown } },
        { provide: ProjectsStore, useValue: { load: () => of([]), projects: () => [{ id: 'p1', name: 'One' }, { id: 'p2', name: 'Two' }] } },
        { provide: OrgStore, useValue: { ensureLoaded: () => of([]) } },
        { provide: WikiRubricsStore, useValue: { byId: rubric, load: (force: boolean) => force ? retry : loading } },
        { provide: PermissionService, useValue: { canEditProject: (p: { id: string }) => p.id === 'p1' } },
        { provide: TranslationService, useValue: { t: (key: string) => key } },
        { provide: ToastService, useValue: jasmine.createSpyObj('toast', ['warning', 'danger', 'success']) },
        { provide: ConfirmService, useValue: { ask } },
      ],
    }).overrideComponent(MaterialEditComponent, { set: { template: '', imports: [] } });
    const fixture = TestBed.createComponent(MaterialEditComponent);
    const page = fixture.componentInstance;
    fixture.detectChanges();
    page['patch']({ title: 'A' });
    function ready(response = loading) {
      rubric.set({ access: 'chiefs' });
      response.next();
      fixture.detectChanges();
    }
    return { page, ready, loading, retry, create, created, patch, navigate, ask, previewMarkdown };
  }

  it('only submits a project the user can edit', () => {
    const { page, create } = setup('missing');
    page['save']();
    page['projectId'].set('p2');
    page['save']();
    expect(create).not.toHaveBeenCalled();
    page['projectId'].set('p1');
    page['save']();
    expect(create.calls.mostRecent().args[0].projectIds).toEqual(['p1']);
  });

  it('keeps a changed project selection behind the discard guard', async () => {
    const { page, ask } = setup('p1');
    page['patch']({ title: '' });
    expect(await page.canLeave()).toBeTrue();
    page['projectId'].set('');
    expect(await page.canLeave()).toBeFalse();
    expect(ask).toHaveBeenCalledTimes(1);
  });

  it('blocks creation until retry succeeds and leaves inherited access to the server', async () => {
    const { page, loading, retry, ready, create, ask } = setup();
    page['save']();
    loading.error(new Error());
    page['save']();
    expect(create).not.toHaveBeenCalled();
    page['loadRubrics']();
    ready(retry);
    expect(page['draft']()?.access).toBe('chiefs');
    expect(await page.canLeave()).toBeFalse();
    expect(ask).toHaveBeenCalled();
    page['save']();
    expect(create.calls.mostRecent().args[0].access).toBeUndefined();
  });

  it('sends an explicit company audience', () => {
    const { page, ready, create } = setup();
    ready();
    page['setAccess']('');
    page['save']();
    expect(create).toHaveBeenCalledWith(jasmine.objectContaining({ access: 'company' }));
  });

  it('keeps edits during creation and updates the same document on the next save', async () => {
    const { page, ready, create, created, patch, navigate } = setup();
    ready();
    page['save']();
    expect(await page.canLeave()).toBeFalse();
    page['patch']({ title: 'B' });
    created.next({ document: { id: 'saved' } });
    expect(navigate).not.toHaveBeenCalled();
    page['save']();
    expect(create).toHaveBeenCalledTimes(1);
    expect(patch).toHaveBeenCalledWith('saved', jasmine.objectContaining({ title: 'B' }));
    expect(navigate).toHaveBeenCalled();
  });

  it('cancels stale previews, clears errors on retry and shows conversion warnings', () => {
    const { page, previewMarkdown } = setup();
    const old = new Subject();
    const failed = new Subject();
    previewMarkdown.and.returnValues(old, failed, of({ sections: [], warnings: ['warning'] }));
    page['setMode']('preview');
    page['setMode']('edit');
    expect(old.observed).toBeFalse();
    page['setMode']('preview');
    failed.error(new Error());
    expect(page['previewFailed']()).toBeTrue();
    expect(page['preview']()).toEqual([]);
    page['setMode']('preview');
    expect(page['previewFailed']()).toBeFalse();
    expect(page['warnings']()).toEqual(['warning']);
  });
});
