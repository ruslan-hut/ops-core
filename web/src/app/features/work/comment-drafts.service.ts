import { Injectable, inject, signal } from '@angular/core';

import { SessionStore } from '../../state/session.store';

export interface CommentDraft { text: string; mentions: string[] }

/**
 * Comments started in a list row and not sent, one per task and person, for
 * as long as the tab lives: opening another row's box, Esc, or a trip to
 * another screen doesn't lose what was typed. In memory only, since a comment
 * may quote a closed task.
 */
@Injectable({ providedIn: 'root' })
export class CommentDraftsService {
  private readonly session = inject(SessionStore);
  private readonly drafts = signal<ReadonlyMap<string, CommentDraft>>(new Map());

  get(taskId: string): CommentDraft | undefined { return this.drafts().get(this.key(taskId)); }

  /** A blank text drops the draft. */
  set(taskId: string, draft: CommentDraft): void {
    this.drafts.update((cur) => {
      const next = new Map(cur);
      if (draft.text.trim()) next.set(this.key(taskId), draft); else next.delete(this.key(taskId));
      return next;
    });
  }

  clear(taskId: string): void { this.set(taskId, { text: '', mentions: [] }); }

  private key(taskId: string): string {
    return `${(this.session.user()?.email ?? '').toLowerCase()}|${taskId}`;
  }
}
