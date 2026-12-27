import { Injectable, signal } from '@angular/core';

export type ToastVariant = 'info' | 'success' | 'warning' | 'danger';

export interface Toast {
  id: number;
  message: string;
  variant: ToastVariant;
  actionLabel?: string;
  onAction?: () => void;
  /** ms; 0 = sticky until dismissed */
  duration: number;
}

let counter = 0;

/** Auto-dismiss clock for one toast: what is left of its duration, and the
 *  running timeout while it counts down. */
interface Countdown {
  remaining: number;
  startedAt: number;
  handle: ReturnType<typeof setTimeout> | null;
}

export type ToastHold = 'hover' | 'focus';

@Injectable({ providedIn: 'root' })
export class ToastService {
  readonly toasts = signal<Toast[]>([]);

  private readonly clocks = new Map<number, Countdown>();
  /** Reasons the clocks are stopped. A toast being read (pointer over it) or
   *  acted on (focus in it) must not vanish under the user. */
  private readonly holds = new Set<ToastHold>();

  show(message: string, opts: Partial<Omit<Toast, 'id' | 'message'>> = {}): number {
    const t: Toast = {
      id: ++counter,
      message,
      variant: opts.variant ?? 'info',
      actionLabel: opts.actionLabel,
      onAction: opts.onAction,
      duration: opts.duration ?? 4000
    };
    this.toasts.update((arr) => [...arr, t]);
    if (t.duration > 0) {
      this.clocks.set(t.id, { remaining: t.duration, startedAt: 0, handle: null });
      if (this.holds.size === 0) this.run(t.id);
    }
    return t.id;
  }

  dismiss(id: number): void {
    const c = this.clocks.get(id);
    if (c?.handle) clearTimeout(c.handle);
    this.clocks.delete(id);
    this.toasts.update((arr) => arr.filter((t) => t.id !== id));
    // The element that held focus or the pointer may be the one that just
    // went away, and no leave event follows a removed node — an empty stack
    // has nothing left to hold.
    if (this.toasts().length === 0) this.holds.clear();
  }

  /** Stop (on = true) or restart every auto-dismiss clock. Called by the
   *  host on pointer enter/leave and focus in/out. */
  hold(reason: ToastHold, on: boolean): void {
    const before = this.holds.size;
    if (on) this.holds.add(reason); else this.holds.delete(reason);
    if (before === 0 && this.holds.size > 0) this.pauseAll();
    else if (before > 0 && this.holds.size === 0) this.resumeAll();
  }

  private run(id: number): void {
    const c = this.clocks.get(id);
    if (!c) return;
    c.startedAt = Date.now();
    c.handle = setTimeout(() => this.dismiss(id), c.remaining);
  }

  private pauseAll(): void {
    const now = Date.now();
    for (const c of this.clocks.values()) {
      if (!c.handle) continue;
      clearTimeout(c.handle);
      c.handle = null;
      c.remaining = Math.max(0, c.remaining - (now - c.startedAt));
    }
  }

  private resumeAll(): void {
    // A floor, so a toast paused a few ms before expiry doesn't blink out
    // the instant the pointer leaves it.
    for (const [id, c] of this.clocks) {
      c.remaining = Math.max(c.remaining, 1500);
      this.run(id);
    }
  }

  success(message: string, opts: Partial<Omit<Toast, 'id' | 'message' | 'variant'>> = {}) {
    return this.show(message, { ...opts, variant: 'success' });
  }
  danger(message: string, opts: Partial<Omit<Toast, 'id' | 'message' | 'variant'>> = {}) {
    return this.show(message, { ...opts, variant: 'danger' });
  }
  warning(message: string, opts: Partial<Omit<Toast, 'id' | 'message' | 'variant'>> = {}) {
    return this.show(message, { ...opts, variant: 'warning' });
  }
}
