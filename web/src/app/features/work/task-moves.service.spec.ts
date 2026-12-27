import { TestBed } from '@angular/core/testing';
import { TranslateService } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';

import { PermissionService } from '../../core/permissions.service';
import { statusRoute } from '../../shared/status-route';
import { Task, TaskStatus, TaskSummary } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { TaskMovesService } from './task-moves.service';

describe('TaskMovesService', () => {
  let moves: TaskMovesService;
  let store: jasmine.SpyObj<TasksStore>;
  let toasts: jasmine.SpyObj<ToastService>;
  let allowed: (from: TaskStatus, to: TaskStatus) => boolean;

  const row = (status: TaskStatus, extra: Partial<TaskSummary> = {}): TaskSummary =>
    ({ id: 'T1', title: 'T1', status, tags: [], ...extra }) as TaskSummary;

  beforeEach(() => {
    allowed = () => true;
    store = jasmine.createSpyObj<TasksStore>('TasksStore', ['move', 'byId', 'addComment', 'fetchOne']);
    store.move.and.returnValue(of({} as Task));
    store.fetchOne.and.returnValue(of({} as Task));
    toasts = jasmine.createSpyObj<ToastService>('ToastService', ['success', 'danger', 'warning', 'show']);
    const canMoveTask = (t: TaskSummary, to: TaskStatus) => allowed(t.status, to);
    TestBed.configureTestingModule({
      providers: [
        TaskMovesService,
        { provide: TasksStore, useValue: store },
        { provide: ToastService, useValue: toasts },
        { provide: ConfirmService, useValue: { ask: async () => false, prompt: async () => 'why' } },
        { provide: TranslateService, useValue: { instant: (k: string) => k } },
        {
          provide: PermissionService,
          useValue: {
            canMoveTask,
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

  it('leaves a server failure to the interceptor', () => {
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
