import { Injectable, inject } from '@angular/core';

import type { ReturnReason } from '../../shared/models';
import { SessionStore } from '../../state/session.store';

export interface ReturnDraft { reason: ReturnReason | ''; note: string }

/**
 * A "send back" form started and not sent, one per task and person, for as
 * long as the tab lives. In memory only, like the comment drafts: the note may
 * quote a closed task.
 */
@Injectable({ providedIn: 'root' })
export class ReturnDraftsService {
  private readonly session = inject(SessionStore);
  private readonly drafts = new Map<string, ReturnDraft>();

  get(taskId: string): ReturnDraft | undefined { return this.drafts.get(this.key(taskId)); }

  /** An empty form drops the draft. */
  set(taskId: string, draft: ReturnDraft): void {
    if (draft.reason || draft.note.trim()) this.drafts.set(this.key(taskId), draft);
    else this.clear(taskId);
  }

  clear(taskId: string): void { this.drafts.delete(this.key(taskId)); }

  private key(taskId: string): string {
    return `${(this.session.user()?.email ?? '').toLowerCase()}|${taskId}`;
  }
}
