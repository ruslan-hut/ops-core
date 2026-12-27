import { Injectable, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { TaskSummary, TaskStatus, returnsToPrep } from '../../shared/models';
import { returnToPrepPrompt } from '../../shared/return-to-prep';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { movedMeanwhileTo, openPartsRefused } from '../../shared/task-parts';

/**
 * One status move from a list row, with the questions the move needs asked
 * first: a reason for "blocked", a comment for sending reviewed work back.
 * Shared by the inline status pick and the review buttons on My Tasks, so a
 * send-back reads the same wherever it starts. The server still decides.
 */
@Injectable({ providedIn: 'root' })
export class TaskMovesService {
  private readonly tasks = inject(TasksStore);
  private readonly perms = inject(PermissionService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  /** Resolves true once the move is done, false when it was cancelled,
   *  refused, or failed (a toast already said why). One request, whatever the
   *  distance: a status several moves away is walked by the server, which
   *  makes the moves between in order and records each one. */
  async move(t: TaskSummary, to: TaskStatus): Promise<boolean> {
    if ('block' in this.perms.statusRoute(t, to)) return false;
    let reason = '';
    if (to === 'blocked') {
      reason = (await this.dialogs.prompt({
        label: this.translate.instant('kanban.blockedReasonPrompt'),
        multiline: true,
        confirmLabel: this.translate.instant('task.status.blocked'),
      }) ?? '').trim();
      if (!reason) return false;
    }
    if (returnsToPrep(t.status, to)) {
      reason = (await this.dialogs.prompt(returnToPrepPrompt(this.translate, to)) ?? '').trim();
      if (!reason) return false;
    }
    let sendBack = '';
    if (t.status === 'awaiting_review' && to === 'awaiting_start') {
      sendBack = (await this.dialogs.prompt({
        label: this.translate.instant('taskPanel.review.sendBackPrompt'),
        multiline: true,
        confirmLabel: this.translate.instant('taskPanel.review.sendBack'),
      }) ?? '').trim();
      if (!sendBack) return false;
    }
    return new Promise<boolean>((resolve) => {
      const doMove = (withOpenParts = false) => this.tasks.move(t.id, to, reason, undefined, { withOpenParts }).subscribe({
        next: () => {
          this.toasts.success(this.translate.instant('taskInline.statusChanged', {
            status: this.translate.instant('task.status.' + to),
          }));
          resolve(true);
        },
        error: async (e) => {
          // A job whose parts are still open: the server refuses, and the
          // count it sends is of every part, not only the ones this row's
          // reader can see.
          const open = openPartsRefused(e);
          if (open !== null) {
            if (await this.dialogs.ask({
              message: this.translate.instant('taskParts.openWarn', { count: open }),
              confirmLabel: this.translate.instant('taskParts.finishAnyway'),
            })) { doMove(true); return; }
            resolve(false);
            return;
          }
          const now = movedMeanwhileTo(e);
          if (now !== null) {
            this.toasts.warning(this.translate.instant('statusRoute.movedMeanwhile', {
              status: this.translate.instant('task.status.' + now),
            }));
            resolve(false);
            return;
          }
          this.toasts.danger(e?.error?.error ?? this.translate.instant('kanban.moveError'));
          resolve(false);
        },
      });
      if (!sendBack) { doMove(); return; }
      // The comment lands first, so the doer's notification already carries it.
      this.tasks.addComment(t.id, sendBack).subscribe({
        next: () => doMove(),
        error: () => {
          this.toasts.danger(this.translate.instant('taskInline.comment.failed'));
          resolve(false);
        },
      });
    });
  }
}
