import { TestBed } from '@angular/core/testing';
import { TranslateService } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';

import { PermissionService } from '../../core/permissions.service';
import { statusRoute } from '../../shared/status-route';
import { Task, TaskStatus, TaskSummary } from '../../shared/models';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { TaskMovesService } from './task-moves.service';

describe('TaskMovesService', () => {
  let moves: TaskMovesService;
  let store: jasmine.SpyObj<TasksStore>;
  let toasts: jasmine.SpyObj<ToastService>;
  let prompt: jasmine.Spy;
  let allowed: (from: TaskStatus, to: TaskStatus) => boolean;

  const row = (status: TaskStatus, extra: Partial<TaskSummary> = {}): TaskSummary =>
    ({ id: 'T1', title: 'T1', status, tags: [], ...extra }) as TaskSummary;

  beforeEach(() => {
    allowed = () => true;
    prompt = jasmine.createSpy('prompt').and.resolveTo('why');
    store = jasmine.createSpyObj<TasksStore>('TasksStore', ['move', 'byId', 'addComment', 'fetchOne', 'respondAcceptance']);
    store.move.and.returnValue(of({} as Task));
    store.fetchOne.and.returnValue(of({} as Task));
    toasts = jasmine.createSpyObj<ToastService>('ToastService', ['success', 'danger', 'warning', 'show']);
    const canMoveTask = (t: TaskSummary, to: TaskStatus) => allowed(t.status, to);
    TestBed.configureTestingModule({
      providers: [
        TaskMovesService,
        { provide: TasksStore, useValue: store },
        { provide: ToastService, useValue: toasts },
        { provide: SessionStore, useValue: { user: () => ({ email: 'me@example.com' }) } },
        { provide: ConfirmService, useValue: { ask: async () => false, prompt } },
        { provide: TranslateService, useValue: { instant: (k: string) => k } },
        {
          provide: PermissionService,
          useValue: {
            canMoveTask,
            canAcceptTask: (t: TaskSummary) => t.status === 'awaiting_acceptance',
            statusRoute: (t: TaskSummary, to: TaskStatus) =>
              statusRoute(t, to, (from, next) => canMoveTask({ ...t, status: from }, next)),
          },
        },
      ],
    });
    moves = TestBed.inject(TaskMovesService);
  });

  const undoOf = () => toasts.success.calls.mostRecent().args[1]?.onAction;

  it('offers undo when one move takes the task back', async () => {
    store.byId.and.returnValue(row('blocked'));
    expect(await moves.move(row('in_progress'), 'blocked')).toBeTrue();
    expect(undoOf()).toBeDefined();
    undoOf()!();
    expect(store.move.calls.mostRecent().args.slice(0, 2)).toEqual(['T1', 'in_progress']);
  });

  it('undoes nothing once the task has moved on', async () => {
    await moves.move(row('in_progress'), 'blocked');
    store.byId.and.returnValue(row('closed'));
    undoOf()!();
    expect(store.move).toHaveBeenCalledTimes(1);
    expect(toasts.warning).toHaveBeenCalledOnceWith('statusRoute.movedMeanwhile');
  });

  it('takes a hand-in back, and does not offer to hand it in again', async () => {
    store.byId.and.returnValue(row('awaiting_review'));
    await moves.move(row('in_progress'), 'awaiting_review');
    undoOf()!();
    expect(prompt).not.toHaveBeenCalled();
    expect(store.move.calls.mostRecent().args.slice(0, 2)).toEqual(['T1', 'in_progress']);
    await moves.move(row('awaiting_review'), 'in_progress');
    expect(undoOf()).toBeUndefined();
  });

  it('offers no undo back into acceptance', async () => {
    await moves.move(row('awaiting_acceptance'), 'draft');
    expect(undoOf()).toBeUndefined();
  });

  it('offers no undo when the way back is a decision with a comment', async () => {
    await moves.move(row('awaiting_start'), 'awaiting_review');
    expect(undoOf()).toBeUndefined();
  });

  it('says why a move is refused and sends nothing', async () => {
    allowed = () => false;
    expect(await moves.move(row('in_progress'), 'closed')).toBeFalse();
    expect(toasts.warning).toHaveBeenCalledOnceWith('statusRoute.block.noRights');
    expect(store.move).not.toHaveBeenCalled();
  });

  it('names a refusal by its code, never by the server text', async () => {
    store.move.and.returnValue(throwError(() => ({ status: 422, error: { code: 'deps_not_satisfied', error: 'raw' } })));
    await moves.move(row('awaiting_start'), 'in_progress');
    expect(toasts.danger).toHaveBeenCalledOnceWith('errors.move.deps');
  });

  describe('when the change does not get through', () => {
    const lost = () => throwError(() => ({ status: 0 }));
    /** Presses "Try again" with the task as the server has it by then. */
    const retry = async (now: TaskSummary, extra: Partial<Task> = {}) => {
      store.fetchOne.and.returnValue(of({ ...now, ...extra } as Task));
      toasts.danger.calls.mostRecent().args[1]!.onAction!();
      await Promise.resolve();
    };

    it('names the task and sends the same move again', async () => {
      store.move.and.returnValue(lost());
      expect(await moves.move(row('in_progress'), 'blocked')).toBeFalse();
      expect(toasts.danger.calls.mostRecent().args[0]).toBe('errors.notSaved.unreachableOf');
      store.move.and.returnValue(of({} as Task));
      prompt.calls.reset();
      await retry(row('in_progress'));
      expect(prompt).not.toHaveBeenCalled();
      expect(store.move.calls.mostRecent().args.slice(0, 3)).toEqual(['T1', 'blocked', 'why']);
    });

    it('sends nothing again when the move had gone through after all', async () => {
      store.move.and.returnValue(lost());
      await moves.move(row('in_progress'), 'blocked');
      await retry(row('blocked'));
      expect(store.move).toHaveBeenCalledTimes(1);
      expect(toasts.success).toHaveBeenCalledTimes(1);
      expect(toasts.warning).not.toHaveBeenCalled();
    });

    it('offers the typed text at the next attempt, until it is used', async () => {
      store.move.and.returnValue(lost());
      await moves.move(row('in_progress'), 'blocked');
      store.move.and.returnValue(of({} as Task));
      await moves.move(row('in_progress'), 'blocked');
      expect(prompt.calls.mostRecent().args[0].value).toBe('why');
      await moves.move(row('in_progress'), 'blocked');
      expect(prompt.calls.mostRecent().args[0].value).toBeUndefined();
    });

    it('posts the send-back comment once', async () => {
      const review = row('awaiting_review');
      store.addComment.and.returnValue(of({} as Task));
      store.move.and.returnValue(lost());
      await moves.move(review, 'awaiting_start');
      store.move.and.returnValue(of({} as Task));
      await retry(review);
      expect(store.addComment).toHaveBeenCalledTimes(1);
      expect(store.move).toHaveBeenCalledTimes(2);
    });

    it('does not post again a comment whose answer was lost', async () => {
      const review = row('awaiting_review', { reviewRequestedAt: '2026-12-20T10:00:00Z' });
      store.addComment.and.returnValue(lost());
      await moves.move(review, 'awaiting_start');
      const comment = { id: 'c', author: 'Me@example.com', name: '', text: 'why', at: '2026-12-20T11:00:00Z' };
      await retry(review, { comments: [comment] });
      expect(store.addComment).toHaveBeenCalledTimes(1);
      expect(store.move).toHaveBeenCalledTimes(1);
    });

    it('posts it when it is not there, an earlier round’s aside', async () => {
      const review = row('awaiting_review', { reviewRequestedAt: '2026-12-20T10:00:00Z' });
      store.addComment.and.returnValue(lost());
      await moves.move(review, 'awaiting_start');
      store.addComment.and.returnValue(of({} as Task));
      const comment = { id: 'c', author: 'me@example.com', name: '', text: 'why', at: '2026-12-19T11:00:00Z' };
      await retry(review, { comments: [comment] });
      expect(store.addComment).toHaveBeenCalledTimes(2);
    });

    it('starts the next review with an empty comment', async () => {
      store.addComment.and.returnValue(of({} as Task));
      store.move.and.returnValue(lost());
      await moves.move(row('awaiting_review', { reviewRequestedAt: '2026-12-20T10:00:00Z' }), 'awaiting_start');
      await moves.move(row('awaiting_review', { reviewRequestedAt: '2026-12-22T10:00:00Z' }), 'awaiting_start');
      expect(prompt.calls.mostRecent().args[0].value).toBeUndefined();
      expect(store.addComment).toHaveBeenCalledTimes(2);
    });

    it('takes a task on once when the first answer was lost', async () => {
      store.respondAcceptance.and.returnValue(lost());
      expect(await moves.accept(row('awaiting_acceptance'))).toBeFalse();
      await retry(row('awaiting_start'));
      expect(store.respondAcceptance).toHaveBeenCalledTimes(1);
      expect(toasts.success).toHaveBeenCalledOnceWith('myTasks.accept.done');
    });
  });

  it('has no refusal to name for a server failure', () => {
    expect(moves.errorText({ status: 0 })).toBeNull();
    expect(moves.errorText({ status: 503 })).toBeNull();
    expect(moves.errorText({ status: 422, error: { code: 'other' } })).toBe('kanban.moveError');
  });

  it('lists every other status, and archiving only from a closed task', () => {
    allowed = (from, to) => to !== 'archived' || from === 'closed';
    expect(moves.options(row('in_progress')).map((o) => o.to)).not.toContain('in_progress');
    expect(moves.options(row('in_progress')).map((o) => o.to)).not.toContain('archived');
    expect(moves.options(row('closed')).at(-1)).toEqual({ to: 'archived', via: [] });
  });
});
