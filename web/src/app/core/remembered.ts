import { WritableSignal, effect, signal } from '@angular/core';

/**
 * A signal whose value survives a reload and a trip to another screen: read
 * from localStorage `key` once, written back on every change.
 *
 * For per-device display preferences only (a sort order, a collapsed panel) —
 * never for anything another person or device must see. `allowed` lists every
 * legal value; whatever else is stored (an older build's option, a hand-edit)
 * falls back to `initial`. Call in an injection context.
 */
export function rememberedSignal<T extends string>(
  key: string,
  initial: T,
  allowed: readonly T[],
): WritableSignal<T> {
  let start = initial;
  try {
    const v = localStorage.getItem(key);
    if (v && (allowed as readonly string[]).includes(v)) start = v as T;
  } catch { /* private mode — start from the default */ }
  const s = signal<T>(start);
  effect(() => {
    const v = s();
    try {
      localStorage.setItem(key, v);
    } catch { /* private mode — the choice just won't survive a reload */ }
  });
  return s;
}
