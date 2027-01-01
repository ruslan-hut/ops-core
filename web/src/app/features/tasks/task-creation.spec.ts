import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { AuthUser, Task } from '../../shared/models';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { TemplatesStore } from '../../state/templates.store';
import { QuickCreateComponent } from '../shell/quick-create.component';
import { TaskNewComponent } from './task-new.component';

describe('Task creation', () => {
  const me = { email: 'owner@example.com', name: 'Owner' };
  const other = { email: 'other@example.com', name: 'Other' };
  const reviewer = { email: 'review@example.com', name: 'Reviewer' };
  const unavailable = { status: 503, statusText: 'Unavailable' };
  const taskUrl = '/api/v1/tasks';
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [TaskNewComponent, QuickCreateComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    spyOn(TestBed.inject(SessionStore), 'user').and.returnValue(me as AuthUser);
  });
  afterEach(() => http.verify());

  function full() {
    const form = TestBed.createComponent(TaskNewComponent).componentInstance;
    form.title = 'Prepare';
    form.responsible = [me];
    form.tags = ['ops'];
    return form;
  }

  function quick() {
    const form = TestBed.createComponent(QuickCreateComponent).componentInstance;
    form['title'] = 'Prepare';
    form['reviewer'] = [reviewer];
    form['setResponsible']([me]);
    return form;
  }

  it('rejects whitespace and sends one create even on repeated submit', () => {
    const form = full();
    form.title = '   ';
    form.submit(new Event('submit'));
    http.expectNone(taskUrl);
    form.title = 'Prepare';
    form.submit(new Event('submit'));
    form.submit(new Event('submit'));
    http.expectOne(taskUrl).flush({}, unavailable);
    expect(form.busy()).toBeFalse();
    expect(form.err()).not.toContain('503');
  });

  it('retries failed files against the saved task without duplicating successful files', () => {
    const form = full();
    spyOn(form, 'back');
    form.addFiles(['ok.txt', 'retry.txt'].map((name) => new File(['test'], name)));
    form.submit(new Event('submit'));
    http.expectOne(taskUrl).flush({ id: 'T1', status: 'draft' });
    const [ok, failed] = http.match('/api/v1/files');
    ok.flush({});
    failed.flush({}, unavailable);
    expect(form.back).not.toHaveBeenCalled();
    expect(form.pendingFiles.map((p) => p.file.name)).toEqual(['retry.txt']);
    form.submit(new Event('submit'));
    http.expectNone(taskUrl);
    const retry = http.expectOne('/api/v1/files');
    expect(retry.request.body.get('scopeRef')).toBe('T1');
    expect(retry.request.body.get('file').name).toBe('retry.txt');
    retry.flush({});
    expect(form.back).toHaveBeenCalledTimes(1);
    expect(form.canLeave()).toBeTrue();
  });

  it('drops old project dependencies and previews the selected reviewer', () => {
    const form = full();
    for (const id of ['A', 'B']) {
      TestBed.inject(TasksStore).applyCreated({ id, title: id, linkedProjectId: id } as Task);
    }
    form.pickProject('A');
    form.toggleDep('A');
    expect(form.projectSiblings()[0].id).toBe('A');
    form.pickProject('B');
    expect(form.projectDeps).toEqual([]);
    expect(form.projectSiblings()[0].id).toBe('B');
    form.reviewer = [reviewer];
    expect(JSON.parse(form.audience()).body.reviewer).toEqual({ email: reviewer.email });
  });

  it('carries edited values in navigation info only', async () => {
    const form = quick();
    const navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
    form['description'] = 'Notes';
    form['priority'] = 'high';
    form['participants'] = [other];
    await form['openFullForm']();
    const [path, extras] = navigate.calls.mostRecent().args;
    expect(path).toEqual(['/tasks/new']);
    expect(extras?.state).toBeUndefined();
    expect(extras?.queryParams).toBeUndefined();
    expect(extras?.info).toEqual({ taskDraft: jasmine.objectContaining({
      title: 'Prepare', priority: 'high', description: 'Notes', reviewer: [reviewer],
      responsible: [me], participants: [other], deadline: jasmine.any(String),
    }) });
  });

  it('keeps edits on a cancelled close and when a split cannot transfer', async () => {
    const form = quick();
    form['open'].set(true);
    spyOn(TestBed.inject(ConfirmService), 'ask').and.resolveTo(false);
    expect(await form['close']()).toBeFalse();
    form['setResponsible']([me, other]);
    form['split'].set(true);
    await form['openFullForm']();
    expect(form['open']()).toBeTrue();
    expect(form['title']).toBe('Prepare');
  });

  it('uses the edited description instead of the original template on submit', () => {
    const form = quick();
    TestBed.inject(TemplatesStore).load().subscribe();
    http.expectOne('/api/v1/templates').flush([{ id: 'A', name: 'Plan', description: 'Original', steps: ['Check'] }]);
    form['pickTemplate']('A');
    form['description'] = 'Edited';
    form['submit'](false);
    const req = http.expectOne(taskUrl);
    expect(req.request.body.description).toBe('Edited');
    expect(req.request.body.steps).toEqual(['Check']);
    req.flush({ id: 'T1', status: 'draft' });
  });

  it('keeps parts in draft when parent release fails and does not report successful dispatch', () => {
    const form = quick();
    const toast = TestBed.inject(ToastService);
    spyOn(toast, 'success');
    spyOn(toast, 'warning');
    form['setResponsible']([me, other]);
    form['split'].set(true);
    form['setPartTitle'](me.email, 'Prepare');
    form['setPartTitle'](other.email, 'Check');
    form['submit']();
    const parent = http.expectOne(taskUrl);
    expect(parent.request.body.reviewer).toEqual(reviewer);
    parent.flush({ ...parent.request.body, id: 'T1', status: 'draft' });
    http.expectOne(taskUrl + '/T1/move').flush({}, unavailable);
    for (const id of ['T2', 'T3']) {
      const part = http.expectOne(taskUrl);
      expect(part.request.body.parentId).toBe('T1');
      part.flush({ id, status: 'draft' });
    }
    expect(toast.warning).toHaveBeenCalled();
    expect(toast.success).not.toHaveBeenCalled();
  });
});
