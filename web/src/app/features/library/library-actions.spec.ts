import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { Subject, of, throwError } from 'rxjs';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ApiService } from '../../core/api.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { SessionStore } from '../../state/session.store';
import { PeopleStore } from '../../state/people.store';
import { Recurring, Template } from '../../shared/models';
import { RecurringComponent } from '../recurring/recurring.component';
import { TemplatesComponent } from '../templates/templates.component';

describe('Library actions', () => {
  const template: Template = {
    id: 'one', name: 'Report', priority: 'medium', steps: [], createdBy: 'me', createdAt: '2026-01-01',
  };
  const routine: Recurring = {
    ...template, title: 'Review', schedule: 'daily', time: '09:00', weekday: 0, active: true,
    responsible: [{ name: 'Ana', email: 'person@example.com' }],
  };
  let api: jasmine.SpyObj<ApiService>;

  beforeEach(() => {
    api = jasmine.createSpyObj('api', ['get', 'post', 'patch']);
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        { provide: ApiService, useValue: api },
        { provide: PeopleStore, useValue: {} },
        { provide: ConfirmService, useValue: {} },
        { provide: SessionStore, useValue: { user: () => ({ email: 'me' }) } },
        { provide: TranslationService, useValue: { lang: () => 'en' } },
        { provide: ToastService, useValue: { success: jasmine.createSpy(), danger: jasmine.createSpy() } },
      ],
    });
  });

  it('creates once, keeps the pending editor open and reveals the created template', () => {
    const page = TestBed.createComponent(TemplatesComponent).componentInstance;
    const created = new Subject<Template>();
    api.post.and.returnValue(created);
    page.query.set('other');
    page.headerAction().run();
    expect(page.dirty()).toBeFalse();
    page.form.name = ' Report ';
    page.form.stepsText = ' one\n\ntwo ';
    expect(page.dirty()).toBeTrue();
    page.submitEdit();
    page.submitEdit();
    page.closeEdit();
    page.openEdit(template);
    expect(page.editing()).toBe('new');
    expect(api.post).toHaveBeenCalledOnceWith('/templates', jasmine.objectContaining({ name: 'Report', steps: ['one', 'two'] }));
    created.next(template);
    expect(page.editing()).toBeNull();
    expect(page.visible()).toEqual([template]);
  });

  it('keeps unsaved changes after a failed edit', () => {
    const page = TestBed.createComponent(TemplatesComponent).componentInstance;
    api.patch.and.returnValue(throwError(() => new Error()));
    page.openEdit(template);
    page.form.name = 'Changed';
    page.submitEdit();
    expect(page.editing()).toBe(template);
    expect(page.form.name).toBe('Changed');
    expect(page.saving()).toBeFalse();
  });

  it('marks cached lists stale until a successful retry', () => {
    const templates = TestBed.createComponent(TemplatesComponent).componentInstance;
    const routines = TestBed.createComponent(RecurringComponent).componentInstance;
    templates.templates.applyCreated(template);
    routines.store.applyCreated(routine);
    for (const page of [templates, routines]) {
      api.get.and.returnValue(throwError(() => new Error()));
      page.reload();
      expect(page.loadFailed()).toBeTrue();
      expect(page.visible().length).toBe(1);
      api.get.and.returnValue(of([]));
      page.reload();
      expect(page.loadFailed()).toBeFalse();
      expect(page.visible().length).toBe(0);
    }
  });

  it('sends only active and separates pending pause from deletion', () => {
    const page = TestBed.createComponent(RecurringComponent).componentInstance;
    const updated = new Subject<Recurring>();
    api.patch.and.returnValue(updated);
    page.toggleActive(routine);
    page.toggleActive(routine);
    expect(api.patch).toHaveBeenCalledOnceWith('/recurring/one/active', { active: false });
    expect(page.pending().get('one')).toBe('toggle');
    updated.next({ ...routine, active: false, time: '11:00' });
    expect(page.isPending('one')).toBeFalse();
    expect(page.visible()[0].time).toBe('11:00');
  });

  it('matches assignee names and email without changing authorship', () => {
    const page = TestBed.createComponent(RecurringComponent).componentInstance;
    page.store.applyCreated({ ...routine, createdBy: 'someone else' });
    page.query.set('ana person@ review');
    expect(page.visible().length).toBe(0);
    page.onlyMine.set(false);
    expect(page.visible().length).toBe(1);
  });
});
