import { DOCUMENT } from '@angular/common';
import { DestroyRef, Signal, inject, signal } from '@angular/core';

const TICK_MS = 60_000;

/**
 * The current time, moved every minute and as soon as the app is looked at
 * again: an installed app stays open overnight, and a time read once would
 * keep showing yesterday. Call in an injection context.
 */
export function liveNow(): Signal<number> {
  const doc = inject(DOCUMENT);
  const now = signal(Date.now());
  const tick = () => { if (doc.visibilityState !== 'hidden') now.set(Date.now()); };
  const timer = setInterval(tick, TICK_MS);
  doc.addEventListener('visibilitychange', tick);
  inject(DestroyRef).onDestroy(() => {
    clearInterval(timer);
    doc.removeEventListener('visibilitychange', tick);
  });
  return now.asReadonly();
}
