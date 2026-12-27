import { Injectable, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { TaskSummary, TaskStatus, allowedTransitions, returnsToPrep } from '../../shared/models';
import { MENU_STATUSES, RouteBlock } from '../../shared/status-route';
import { returnToPrepPrompt } from '../../shared/return-to-prep';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { movedMeanwhileTo, openPartsRefused } from '../../shared/task-parts';

/** A status in a move menu: the steps on the way to it, or why it is off. */
export interface MoveOption { to: TaskStatus; via: TaskStatus[]; block?: RouteBlock }

/** Refusals the server names that the reader can act on. */
const MOVE_ERRORS: Record<string, string> = {
  not_authorized: 'errors.move.notAuthorized',
  illegal_transition: 'errors.move.illegal',
  deps_not_satisfied: 'errors.move.deps',
  nobody_to_accept: 'errors.move.nobodyToAccept',
  not_found: 'errors.move.notFound',
};

/** Refusals of an edit (deadline, priority, acceptance) a list row can name. */
const EDIT_ERRORS: Record<string, string> = {
  forbidden: 'errors.edit.forbidden',
  not_found: 'errors.move.notFound',
  deadline_request_pending: 'errors.edit.deadlinePending',
  not_awaiting_acceptance: 'errors.edit.notAwaitingAcceptance',
};

/** A task's title as a toast quotes it. */
export function toastTitle(title: string): string {
  return title.length > 48 ? title.slice(0, 47).trimEnd() + '…' : title;
}

/**
 * One status move from a list row or a board card, with the questions the move needs asked
 * first: a reason for "blocked", a comment for sending reviewed work back.
 * Shared by the inline status pick, the board and the review buttons on My Tasks, so a
 * send-back reads the same wherever it starts. The server still decides.
 */
@Injectable({ providedIn: 'root' })
export class TaskMovesService {
  private readonly tasks = inject(TasksStore);
  private readonly perms = inject(PermissionService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  /** Every status but the current one, with its route or why not. */
  options(t: TaskSummary): MoveOption[] {
    const out: MoveOption[] = MENU_STATUSES.filter((to) => to !== t.status).map((to) => {
      const r = this.perms.statusRoute(t, to);
      return 'path' in r ? { to, via: r.path.slice(0, -1) } : { to, via: [], block: r.block };
    });
    // Archiving is not a status to route to: one move, from a closed task.
    if (this.perms.canMoveTask(t, 'archived')) out.push({ to: 'archived', via: [] });
    return out;
  }

  /** The route or the reason beside a status in a menu; "" for a plain move. */
  optionHint(t: TaskSummary, o: MoveOption): string {
    if (o.block) {
      return this.translate.instant('statusRoute.block.' + o.block, {
        name: t.reviewer?.name || t.reviewer?.email || '',
      });
    }
    if (!o.via.length) return '';
    return this.translate.instant('statusRoute.via', {
      steps: o.via.map((s) => this.translate.instant('task.status.' + s)).join(' → '),
    });
  }

  /** What a refused move tells the reader; null when the API interceptor has
   *  already said it (no connection, a server error). */
  errorText(e: unknown): string | null {
    const err = e as { status?: number; error?: { code?: string } };
    if (err?.status === 0 || (err?.status ?? 0) >= 500) return null;
    return this.translate.instant(MOVE_ERRORS[err?.error?.code ?? ''] ?? 'kanban.moveError');
  }

  /** The same for a refused edit of a task from a row. */
  editErrorText(e: unknown): string | null {
    const err = e as { status?: number; error?: { code?: string } };
    if (err?.status === 0 || (err?.status ?? 0) >= 500) return null;
    return this.translate.instant(EDIT_ERRORS[err?.error?.code ?? ''] ?? 'errors.edit.failed');
  }

  /** Whether the move back is one legal step that asks nothing. */
  private canUndo(t: TaskSummary, to: TaskStatus): boolean {
    const moved = { ...t, status: to };
    // Going back to acceptance would open a new round of it.
    return t.status !== 'blocked' && t.status !== 'awaiting_acceptance' && !returnsToPrep(to, t.status)
      && !(to === 'awaiting_review' && t.status === 'awaiting_start')
      && allowedTransitions(moved).includes(t.status) && this.perms.canMoveTask(moved, t.status);
  }

  private undo(before: TaskSummary, to: TaskStatus): void {
    const now = this.tasks.byId(before.id) ?? { ...before, status: to };
    if (now.status === to) { void this.move(now, before.status); return; }
    this.toasts.warning(this.translate.instant('statusRoute.movedMeanwhile', {
      status: this.translate.instant('task.status.' + now.status),
    }));
  }

  /** Resolves true once the move is done, false when it was cancelled,
   *  refused, or failed (a toast already said why). One request, whatever the
   *  distance: a status several moves away is walked by the server, which
   *  makes the moves between in order and records each one. */
  async move(t: TaskSummary, to: TaskStatus): Promise<boolean> {
    const route = this.perms.statusRoute(t, to);
    if ('block' in route) {
      this.toasts.warning(this.optionHint(t, { to, via: [], block: route.block }));
      return false;
    }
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
      const names = (t.responsible ?? []).map((p) => p.name || p.email).join(', ');
      sendBack = (await this.dialogs.prompt({
        message: names ? this.translate.instant('taskInline.sendBackOf', { title: t.title, names }) : t.title,
        label: this.translate.instant('taskPanel.review.sendBackPrompt'),
        multiline: true,
        confirmLabel: this.translate.instant('taskPanel.review.sendBack'),
      }) ?? '').trim();
      if (!sendBack) return false;
    }
    return new Promise<boolean>((resolve) => {
      const doMove = (withOpenParts = false) => this.tasks.move(t.id, to, reason, undefined, { withOpenParts }).subscribe({
        next: () => {
          const undo = this.canUndo(t, to);
          this.toasts.success(this.translate.instant('taskInline.statusChanged', {
            title: toastTitle(t.title),
            status: this.translate.instant('task.status.' + to),
          }), undo ? {
            duration: 8000,
            actionLabel: this.translate.instant('deadlinePick.undo'),
            onAction: () => this.undo(t, to),
          } : {});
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
            // The row still shows the status the move was planned from.
            this.tasks.fetchOne(t.id).subscribe({ error: () => { /* the next load corrects it */ } });
            resolve(false);
            return;
          }
          const text = this.errorText(e);
          if (text) this.toasts.danger(text);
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
