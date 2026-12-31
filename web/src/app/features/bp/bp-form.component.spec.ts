import { ElementRef } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { TranslateService } from '@ngx-translate/core';
import { of, Subject, throwError } from 'rxjs';

import { BusinessProcess } from '../../shared/models';
import { BpStore } from '../../state/bp.store';
import { OrgStore } from '../../state/org.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { BpFormComponent } from './bp-form.component';

describe('BpFormComponent', () => {
  let form: BpFormComponent;
  let store: jasmine.SpyObj<BpStore>;
  let ask: jasmine.Spy;

  beforeEach(() => {
    store = jasmine.createSpyObj('BpStore', ['patch', 'move']);
    ask = jasmine.createSpy().and.resolveTo(false);
    TestBed.configureTestingModule({ providers: [
      { provide: BpStore, useValue: store },
      { provide: OrgStore, useValue: { ensureLoaded: () => of([]) } },
      { provide: ElementRef, useValue: new ElementRef(document.createElement('div')) },
      { provide: ConfirmService, useValue: { ask } },
      { provide: TranslateService, useValue: { instant: (key: string) => key } },
    ] });
    form = TestBed.runInInjectionContext(() => new BpFormComponent());
    form.bp = {
      id: 'bp1', title: 'Order', status: 'in_progress', score: 6,
      description: 'Order supplies', trigger: 'Request', steps: 'Approve',
      ownerUnitIds: ['purchasing'], controlMethod: 'Review', consequences: 'Delay',
      artifactUrl: '', createdBy: 'chief', createdAt: '', updatedAt: '',
    };
    form.ngOnInit();
  });

  it('keeps edits made during a save dirty and cancels the pending move', async () => {
    const response = new Subject<BusinessProcess>();
    store.patch.and.returnValue(response);
    form.form.artifactUrl = 'https://example.org/a';
    const pending = form.save('done');
    form.form.title = 'New order';
    response.next({ ...form.bp, artifactUrl: 'https://example.org/a', score: 7 });
    await pending;
    expect(store.move).not.toHaveBeenCalled();
    expect(form.form.title).toBe('New order');
    expect(form.err()).toBe('bp.newerEdits');
    expect(await form.canLeave()).toBeFalse();
    expect(ask).toHaveBeenCalled();
  });

  it('saves the seventh item before moving to done', async () => {
    form.form.artifactUrl = 'https://example.org/a';
    const saved = { ...form.bp, ...form.form, score: 7 };
    store.patch.and.returnValue(of(saved));
    store.move.and.returnValue(of({ ...saved, status: 'done' }));
    await form.save('done');
    expect(store.patch).toHaveBeenCalledBefore(store.move);
    expect(form.bp.status).toBe('done');
    expect(await form.canLeave()).toBeTrue();
  });

  it('stops on a failed patch and allows retry', async () => {
    form.form.artifactUrl = 'https://example.org/a';
    store.patch.and.returnValue(throwError(() => new Error('offline')));
    await form.save('done');
    expect(store.move).not.toHaveBeenCalled();
    expect(form.busy()).toBeFalse();
    expect(form.err()).toBe('bp.saveFailed');
    expect(await form.canLeave()).toBeFalse();
  });

  it('asks before discarding review notes alone', async () => {
    form.bp.status = 'done';
    form.reviewNotes = 'Check next month';
    spyOn(form.close, 'emit');
    await form.requestClose();
    expect(ask).toHaveBeenCalled();
    expect(form.close.emit).not.toHaveBeenCalled();
    expect(form.canMoveTo('in_progress')).toBeFalse();
  });

  it('rejects whitespace in the title and ignores it in the checklist', async () => {
    form.form.title = '  ';
    form.form.description = '  ';
    await form.save();
    expect(store.patch).not.toHaveBeenCalled();
    expect(form.score()).toBe(5);
  });
});
