import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { NEVER, Subject, of, throwError } from 'rxjs';
import { ToastService } from '../../../ui/primitives/toast.service';
import { AuditCard, AuditCheck, AuditReport, OneCAuditStore } from '../../state/onec-audit.store';
import { SessionStore } from '../../state/session.store';
import { AuditObjectComponent } from './audit-object.component';
import { tooLong } from './audit-view';

describe('1C audit decisions', () => {
  const report = (version: number) => ({ stage: 6, version, markdown: 'Report' } as AuditReport);
  const card = (version: number, taskIds: string[] = []): AuditCard => ({
    object: {
      id: 'a', status: 'conclusions_review', taskIds, key: 'Document.Test', metaType: 'Document',
      metaName: 'Test', origin: { kind: 'owner' }, priority: 49, stagesDone: [6],
      createdBy: 'owner', createdAt: '', updatedAt: '',
    },
    reports: [report(version)], versions: [report(1), report(2)], checks: [], runs: [],
  });
  const check = { id: 'check', agentPriority: 1 } as AuditCheck;
  let page: AuditObjectComponent;
  let store: jasmine.SpyObj<OneCAuditStore>;

  beforeEach(() => {
    store = jasmine.createSpyObj('store', ['card', 'stageVersions', 'resolve', 'accept', 'comment', 'patch', 'findTasks'], {
      changed: signal(null),
    });
    store.card.and.returnValue(of(card(2)));
    store.accept.and.returnValue(NEVER);
    store.patch.and.returnValue(NEVER);
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'a' })), queryParams: of({}) } },
        { provide: OneCAuditStore, useValue: store },
        { provide: SessionStore, useValue: { systemRole: () => 'admin' } },
        { provide: ToastService, useValue: { danger: jasmine.createSpy() } },
      ],
    });
    page = TestBed.createComponent(AuditObjectComponent).componentInstance;
    page.load();
  });

  it('cancels a superseded version and sends only the displayed latest version', () => {
    const archive = new Subject<AuditReport[]>();
    store.stageVersions.and.returnValue(archive);
    page['pickVersion'](6, 1);
    page['accept'](true);
    expect(store.accept).not.toHaveBeenCalled();
    page['pickVersion'](6, 2);
    archive.next([report(1)]);
    expect(page['report'](6)?.version).toBe(2);
    page['accept'](true);
    expect(store.accept).toHaveBeenCalledOnceWith('a', true, '', 2);
  });

  it('keeps a report open across refreshes and requires reading the replacement', () => {
    store.card.and.returnValue(of(card(3)));
    page.load();
    expect(page['report'](6)?.version).toBe(2);
    page['accept'](true);
    expect(store.accept).not.toHaveBeenCalled();
    page['pickVersion'](6, 3);
    page['acceptComment'].set('Review');
    page['accept'](false);
    expect(store.accept).toHaveBeenCalledOnceWith('a', false, 'Review', 3);
  });

  it('locks stale decisions through a failed reload and a pending retry', () => {
    const retry = new Subject<AuditCard>();
    store.card.and.returnValues(throwError(() => ({ status: 0 })), retry);
    page.load();
    page['accept'](true);
    page.load();
    page['accept'](true);
    expect(store.accept).not.toHaveBeenCalled();
    retry.next(card(2));
    expect(page['locked']()).toBeFalse();
  });

  it('keeps new text and does not unlock a decision on comment failure', () => {
    const reply = new Subject<AuditCheck>();
    store.comment.and.returnValues(reply, throwError(() => ({ status: 0 })));
    page['setDraft']('check', 'first');
    page['comment'](check);
    page['setDraft']('check', 'next');
    reply.next(check);
    expect(page['drafts']()['check']).toBe('next');
    page['busyKey'].set('accept');
    page['comment'](check);
    expect(page['busyKey']()).toBe('accept');
    expect(page['commenting']()).toBeNull();
  });

  it('uses the owner default, supports every queue priority and counts UTF-8 bytes', () => {
    expect(page['prio'](check)).toBe(2);
    expect(page['prio']({ ...check, ownerPriority: 3 })).toBe(3);
    expect(page['objectPriorities'].map(o => Number(o.value))).toEqual(Array.from({ length: 99 }, (_, i) => i + 1));
    expect(tooLong('\u0430'.repeat(2500))).toBeFalse();
    expect(tooLong('\u0430'.repeat(2501))).toBeTrue();
  });

  it('saves only selected tasks, preserving concurrent additions', () => {
    page['startTasks']();
    page['taskOptions'].set([{ value: 'known', label: 'Task' }]);
    page['addTask']('unknown');
    page['addTask']('known');
    store.card.and.returnValue(of(card(2, ['other'])));
    page.load();
    page['saveTasks']();
    expect(store.patch).toHaveBeenCalledOnceWith('a', { taskIds: ['other', 'known'] });
  });
});
