import { Injectable, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { firstValueFrom } from 'rxjs';

import { Task, TaskSummary, TaskStatus, allowedTransitions, recallsReview, returnsToPrep, toSummary } from '../../shared/models';
import { MENU_STATUSES, RouteBlock } from '../../shared/status-route';
import { returnToPrepPrompt } from '../../shared/return-to-prep';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { ConfirmService, DsPromptOptions } from '../../../ui/primitives/confirm.service';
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

/** No answer, or the server's own failure: the change may be sent again as is. */
function isOutage(e: unknown): boolean {
  const status = (e as { status?: number } | null)?.status;
  return status === 0 || (status ?? 0) >= 500;
}

function codeOf(e: unknown): string {
  return (e as { error?: { code?: string } } | null)?.error?.code ?? '';
}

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
  private readonly session = inject(SessionStore);

  /** Text typed for a move that hasn't gone through, by task and move;
   *  `posted` once the comment itself is on the task. */
  private readonly unsent = new Map<string, { text: string; posted: boolean }>();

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

  /** What a refused move tells the reader; null when it wasn't a refusal (no
   *  connection, a server error): the API interceptor says that, or the caller
   *  through failed(). */
  errorText(e: unknown): string | null {
    return isOutage(e) ? null : this.translate.instant(MOVE_ERRORS[codeOf(e)] ?? 'kanban.moveError');
  }

  /** The same for a refused edit of a task from a row. */
  editErrorText(e: unknown): string | null {
    return isOutage(e) ? null : this.translate.instant(EDIT_ERRORS[codeOf(e)] ?? 'errors.edit.failed');
  }

  /** Reports a change sent with `ownFailure`. A refusal is said as it is;
   *  after a lost connection or a server error the toast names the task the
   *  change is missing from and offers to send it again. The answer may have
   *  been lost and not the change, or the task changed since: `retry` gets the
   *  task as the server has it now and decides from that. */
  failed(t: TaskSummary, e: unknown, refusal: string | null, retry: (now: Task) => void): void {
    if (!isOutage(e)) {
      if (refusal) this.toasts.danger(refusal);
      return;
    }
    const why = (e as { status?: number }).status === 0 ? 'unreachableOf' : 'serverOf';
    this.toasts.danger(this.translate.instant('errors.notSaved.' + why, { title: toastTitle(t.title) }), {
      duration: 15000,
      actionLabel: this.translate.instant('errors.again'),
      onAction: () => this.tasks.fetchOne(t.id, { ownFailure: true }).subscribe({
        next: retry,
        error: (again) => this.failed(t, again, this.editErrorText(again), retry),
      }),
    });
  }

  /** Says a retry was dropped: the field holds someone's newer value. */
  outdated(t: TaskSummary): void {
    this.toasts.warning(this.translate.instant('errors.notSaved.outdated', { title: toastTitle(t.title) }));
  }

  /** Whether the move back is one legal step that asks nothing. */
  private canUndo(t: TaskSummary, to: TaskStatus): boolean {
    const moved = { ...t, status: to };
    // Going back to acceptance would open a new round of it.
    return t.status !== 'blocked' && t.status !== 'awaiting_acceptance' && !returnsToPrep(to, t.status)
      && !(to === 'awaiting_review' && t.status === 'awaiting_start')
      // Handing in again is a new review, not an undo.
      && !recallsReview(t.status, to)
      && allowedTransitions(moved).includes(t.status) && this.perms.canMoveTask(moved, t.status);
  }

  private undo(before: TaskSummary, to: TaskStatus): void {
    const now = this.tasks.byId(before.id) ?? { ...before, status: to };
    if (now.status === to) void this.move(now, before.status);
    else this.movedMeanwhile(now.status);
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
    const question = this.question(t, to);
    if (!question) return this.send(t, to, '');
    const text = (await this.dialogs.prompt({ ...question, value: this.unsent.get(unsentKey(t, to))?.text }) ?? '').trim();
    return text ? this.send(t, to, text) : false;
  }

  /** What has to be said with the move, if anything. */
  private question(t: TaskSummary, to: TaskStatus): DsPromptOptions | null {
    if (to === 'blocked') {
      return {
        label: this.translate.instant('kanban.blockedReasonPrompt'),
        multiline: true,
        confirmLabel: this.translate.instant('task.status.blocked'),
      };
    }
    if (returnsToPrep(t.status, to)) return returnToPrepPrompt(this.translate, to);
    if (!sendsBack(t, to)) return null;
    const names = (t.responsible ?? []).map((p) => p.name || p.email).join(', ');
    return {
      message: names ? this.translate.instant('taskInline.sendBackOf', { title: t.title, names }) : t.title,
      label: this.translate.instant('taskPanel.review.sendBackPrompt'),
      multiline: true,
      confirmLabel: this.translate.instant('taskPanel.review.sendBack'),
    };
  }

  /** The move with its text already given: a reason, or for work sent back a
   *  comment. Until it goes through the text is kept, so neither a retry nor
   *  the next attempt asks for it again. */
  private async send(t: TaskSummary, to: TaskStatus, text: string, fresh?: Task): Promise<boolean> {
    const key = unsentKey(t, to);
    const kept = this.unsent.get(key);
    let posted = kept?.text === text && kept.posted;
    const again = (now: Task) => {
      if (now.status === t.status) { void this.send(toSummary(now), to, text, now); return; }
      this.unsent.delete(key);
      if (now.status === to) this.toasts.success(this.changedText(t, to));
      else this.movedMeanwhile(now.status);
    };
    if (sendsBack(t, to) && kept?.text === text && !posted) {
      // The comment was sent once with no answer: it may be on the task.
      try {
        const now = fresh ?? await firstValueFrom(this.tasks.fetchOne(t.id, { ownFailure: true }));
        if (now.status !== t.status) { again(now); return now.status === to; }
        posted = this.hasComment(now, text);
      } catch (e) {
        this.failed(t, e, this.editErrorText(e), again);
        return false;
      }
    }
    if (text) this.unsent.set(key, { text, posted });
    const comment = sendsBack(t, to) && !posted ? text : '';
    const reason = sendsBack(t, to) ? '' : text;
    return new Promise<boolean>((resolve) => {
      const doMove = (withOpenParts = false) => this.tasks.move(t.id, to, reason, undefined, { withOpenParts, ownFailure: true }).subscribe({
        next: () => {
          this.unsent.delete(key);
          const undo = this.canUndo(t, to);
          this.toasts.success(this.changedText(t, to), undo ? {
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
            this.unsent.delete(key);
            this.movedMeanwhile(now);
            // The row still shows the status the move was planned from.
            this.tasks.fetchOne(t.id).subscribe({ error: () => { /* the next load corrects it */ } });
            resolve(false);
            return;
          }
          this.failed(t, e, this.errorText(e), again);
          resolve(false);
        },
      });
      if (!comment) { doMove(); return; }
      // The comment lands first, so the doer's notification already carries it.
      this.tasks.addComment(t.id, comment, undefined, { ownFailure: true }).subscribe({
        next: () => {
          this.unsent.set(key, { text, posted: true });
          doMove();
        },
        error: (e) => {
          this.failed(t, e, this.translate.instant('taskInline.comment.failed'), again);
          resolve(false);
        },
      });
    });
  }

  /** Takes on a task handed to the caller. Resolves like move(). */
  accept(t: TaskSummary): Promise<boolean> {
    return new Promise<boolean>((resolve) => {
      this.tasks.respondAcceptance(t.id, { decision: 'accept' }, { ownFailure: true }).subscribe({
        next: () => {
          this.toasts.success(this.translate.instant('myTasks.accept.done', { title: toastTitle(t.title) }));
          resolve(true);
        },
        error: (e) => {
          this.failed(t, e, this.editErrorText(e), (now) => {
            if (this.perms.canAcceptTask(toSummary(now))) void this.accept(t);
            else this.answeredMeanwhile(t, now, 'accept');
          });
          resolve(false);
        },
      });
    });
  }

  /** A retried answer to a handed-over task that no longer waits for the
   *  caller: it had arrived, or the task has moved on. */
  answeredMeanwhile(t: TaskSummary, now: Task, answer: 'accept' | 'return'): void {
    const arrived = answer === 'return' ? now.status === 'draft'
      : now.status === 'awaiting_acceptance' || now.status === 'awaiting_start';
    if (!arrived) this.movedMeanwhile(now.status);
    else if (answer === 'accept') this.toasts.success(this.translate.instant('myTasks.accept.done', { title: toastTitle(t.title) }));
    else this.toasts.success(this.translate.instant('taskPanel.acceptance.returned'));
  }

  private changedText(t: TaskSummary, to: TaskStatus): string {
    return this.translate.instant('taskInline.statusChanged', {
      title: toastTitle(t.title), status: this.translate.instant('task.status.' + to),
    });
  }

  /** Whether the caller's comment is on the task since it was handed in. */
  private hasComment(t: Task, text: string): boolean {
    const me = this.session.user()?.email.toLowerCase();
    const since = Date.parse(t.reviewRequestedAt ?? '') || 0;
    return (t.comments ?? []).some((c) =>
      c.author.toLowerCase() === me && c.text === text && Date.parse(c.at) >= since);
  }

  private movedMeanwhile(status: string): void {
    this.toasts.warning(this.translate.instant('statusRoute.movedMeanwhile', {
      status: this.translate.instant('task.status.' + status),
    }));
  }
}

/** Reviewed work going back to its doer: said in a comment, not a reason. */
function sendsBack(t: TaskSummary, to: TaskStatus): boolean {
  return t.status === 'awaiting_review' && to === 'awaiting_start';
}

/** Work handed in again is another review: nothing typed for the last one. */
function unsentKey(t: TaskSummary, to: TaskStatus): string {
  return [t.id, t.status, to, t.status === 'awaiting_review' ? t.reviewRequestedAt : ''].join('|');
}
