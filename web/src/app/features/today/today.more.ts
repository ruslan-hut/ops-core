import { WritableSignal, linkedSignal } from '@angular/core';

import { TodayLens } from './today.lens';

/** Rows a bucket shows before its "…and N more" toggle, per lens. */
export const MORE_LIMIT: Readonly<Record<TodayLens, number>> = { mine: 5, team: 8 };

/** The rows a bucket renders: all of them once it is open, else the first `limit`. */
export function visibleRows<T>(rows: readonly T[], limit: number, open: boolean): readonly T[] {
  return open ? rows : rows.slice(0, limit);
}

/** Opens a closed block and closes an open one. */
export function toggleBlock(open: ReadonlySet<string>, block: string): ReadonlySet<string> {
  const next = new Set(open);
  if (!next.delete(block)) next.add(block);
  return next;
}

/** The set of open blocks, emptied whenever `context` (lens + day) changes. */
export function blockExpansion(context: () => string): WritableSignal<ReadonlySet<string>> {
  return linkedSignal<string, ReadonlySet<string>>({
    source: context,
    computation: () => new Set<string>(),
  });
}
