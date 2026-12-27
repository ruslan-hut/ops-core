import { Injectable, signal } from '@angular/core';

import { Task } from '../shared/models';

/**
 * The one way to ask for the quick-create overlay.
 *
 * The overlay lives in the shell, so a routed screen cannot reach it through
 * the template — which is why the "new task" buttons used to navigate to
 * `/tasks/new` instead: the heavy form was simply the only create surface a
 * feature component could get to. This service removes that accident.
 *
 * A counter rather than a boolean, and the component owns its own open state.
 * Two reasons: asking twice in a row must open it twice (a boolean already
 * `true` would swallow the second ask), and the overlay's form state has no
 * business living in a root-provided singleton that outlives it.
 */
@Injectable({ providedIn: 'root' })
export class QuickCreateService {
  private readonly _asks = signal(0);
  private prefill: QuickCreatePrefill | null = null;
  private readonly _created = signal<CreatedTask | null>(null);

  /** Read by the shell's overlay. Every increment is one request to open. */
  readonly asks = this._asks.asReadonly();

  /** The last task the overlay created, numbered so each create is a new
   *  value — a screen that opened it with a prefill shows the result without a
   *  reload, and skips what was created before it was there. */
  readonly created = this._created.asReadonly();
  private seq = 0;

  /** Pop the quick-create overlay, wherever the caller is, optionally with
   *  fields filled in (the review screen: a finding's title and its link). */
  open(prefill?: QuickCreatePrefill): void {
    this.prefill = prefill ?? null;
    this._asks.update((n) => n + 1);
  }

  /** The overlay takes the prefill once, as it opens. */
  takePrefill(): QuickCreatePrefill | null {
    const p = this.prefill;
    this.prefill = null;
    return p;
  }

  /** Called by the overlay after a create succeeds. */
  markCreated(task: Task): void {
    this._created.set({ seq: ++this.seq, task });
  }
}

export interface CreatedTask {
  seq: number;
  task: Task;
}

/** Fields the overlay opens with; the person can change every one. */
export interface QuickCreatePrefill {
  title?: string;
  linkedProjectId?: string;
  /** Sent with the task as it is created; not shown in the overlay. */
  wikiLinks?: string[];
}
