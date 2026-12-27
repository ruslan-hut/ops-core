import { Injectable, signal } from '@angular/core';

/** A yes/no question. `message` may contain newlines — the host renders it
 *  pre-wrapped, which is what the vacation-overlap list relies on. */
export interface DsConfirmOptions {
  /** Optional headline. Omit when the message is already a full question. */
  title?: string;
  message: string;
  /** Defaults to `common.confirm`. */
  confirmLabel?: string;
  /** Defaults to `common.cancel`. */
  cancelLabel?: string;
  /** Renders the accept button as `danger`. Use for anything destructive. */
  danger?: boolean;
}

/** A single free-text answer. */
export interface DsPromptOptions {
  title?: string;
  /** Explanatory text above the field. */
  message?: string;
  /** Field label. Falls back to `message`, then to the title. */
  label?: string;
  /** Pre-filled value — the second argument of the native `prompt()`. */
  value?: string;
  placeholder?: string;
  /** Renders a textarea instead of an input. */
  multiline?: boolean;
  /** When true (the default) the accept button stays disabled until the
   *  field is non-blank, which is what every `if (!answer) return;` caller
   *  was expressing. Pass false where an empty answer is meaningful. */
  required?: boolean;
  maxlength?: number;
  confirmLabel?: string;
  cancelLabel?: string;
}

interface PendingConfirm {
  kind: 'confirm';
  opts: DsConfirmOptions;
  resolve: (ok: boolean) => void;
}

interface PendingPrompt {
  kind: 'prompt';
  opts: DsPromptOptions;
  resolve: (value: string | null) => void;
}

export type DsPendingDialog = PendingConfirm | PendingPrompt;

/**
 * The app's confirm/prompt dialogs.
 *
 * Replaces the native `confirm()` / `prompt()`, which ignored the theme,
 * ignored the type scale, could not be translated beyond their message,
 * rendered a browser-chrome URL in the title bar, and — on a phone — took
 * over the whole screen with an OS sheet. They were also the one part of the
 * UI that could not be screenshotted or driven by the browser automation,
 * because a native dialog blocks the renderer.
 *
 * The API is promise-based on purpose: `if (!confirm(msg)) return;` becomes
 * `if (!await this.confirm.ask({ ... })) return;` — the same shape, one
 * keyword longer, so the call sites keep reading the way they did.
 *
 * **Cancel semantics match the native calls exactly.** `ask` resolves false;
 * `prompt` resolves `null`, so an existing `(answer ?? '')` still collapses
 * cancel and empty the way that caller always did. This was a presentation
 * change, not a behaviour change.
 *
 * Requests queue. Nothing in the app opens two at once — a dialog is always
 * user-initiated and the scrim blocks the trigger — but dropping a request
 * on the floor would be a silent no-op, and that is the failure mode this
 * whole pass exists to remove.
 */
@Injectable({ providedIn: 'root' })
export class ConfirmService {
  private readonly queue = signal<DsPendingDialog[]>([]);

  /** The dialog the host should be showing, or null. */
  readonly current = signal<DsPendingDialog | null>(null);

  ask(opts: DsConfirmOptions): Promise<boolean> {
    return new Promise<boolean>((resolve) => {
      this.enqueue({ kind: 'confirm', opts, resolve });
    });
  }

  prompt(opts: DsPromptOptions): Promise<string | null> {
    return new Promise<string | null>((resolve) => {
      this.enqueue({ kind: 'prompt', opts, resolve });
    });
  }

  /** Host callback: the user accepted. `value` is ignored for a confirm. */
  accept(value?: string): void {
    const cur = this.current();
    if (!cur) return;
    if (cur.kind === 'confirm') cur.resolve(true);
    else cur.resolve(value ?? '');
    this.advance();
  }

  /** Host callback: the user dismissed (button, Esc or scrim). */
  dismiss(): void {
    const cur = this.current();
    if (!cur) return;
    if (cur.kind === 'confirm') cur.resolve(false);
    else cur.resolve(null);
    this.advance();
  }

  private enqueue(req: DsPendingDialog): void {
    if (this.current()) {
      this.queue.update((q) => [...q, req]);
      return;
    }
    this.current.set(req);
  }

  private advance(): void {
    const [next, ...rest] = this.queue();
    this.queue.set(rest);
    this.current.set(next ?? null);
  }
}
