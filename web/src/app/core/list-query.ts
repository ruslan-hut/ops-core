import { effect, inject, untracked } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';

/** One filter of a list, as a string in the URL. */
export interface QueryBinding {
  key: string;
  get(): string;
  set(value: string): void;
  /** The value that stays out of the URL, where it is not the one held at
   *  binding: a filter kept in memory between screens goes into the URL. */
  initial?: string;
}

/**
 * Keeps a list's filters in the query string, so a filtered list can be shared
 * and survives a reload, in the vocabulary the Work screen uses (`q`, `scope`, …).
 * Call from a constructor. The value a filter holds at that moment is its default
 * (what it read from memory, say) and stays out of the URL; a value already in
 * the URL wins over it.
 */
export function bindQueryParams(bindings: QueryBinding[]): void {
  const router = inject(Router);
  const route = inject(ActivatedRoute);
  const defaults = new Map(bindings.map((b) => [b.key, b.initial ?? b.get()]));
  const initial = route.snapshot.queryParamMap;
  for (const b of bindings) {
    const value = initial.get(b.key);
    if (value !== null) b.set(value);
  }
  effect(() => {
    const params: Record<string, string | null> = {};
    for (const b of bindings) {
      const value = b.get();
      params[b.key] = value === defaults.get(b.key) ? null : value;
    }
    untracked(() => {
      const current = route.snapshot.queryParamMap;
      if (bindings.every((b) => current.get(b.key) === params[b.key])) return;
      void router.navigate([], { relativeTo: route, queryParams: params, queryParamsHandling: 'merge', replaceUrl: true });
    });
  });
}
