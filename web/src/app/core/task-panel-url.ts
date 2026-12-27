import { DestroyRef, Signal, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';

export interface TaskPanelUrlState {
  /** Mirrors the `open` query param — null when no panel is open. */
  openTaskId: Signal<string | null>;
  open(id: string): void;
  close(): void;
}

/**
 * URL-synced task-panel state for any screen that hosts <op-task-panel>.
 *
 * The open panel lives in the `open` query param (`/work/board?open=<id>`), so
 * a task is shareable as a link, survives reload, and the browser back
 * button closes the panel. Hosts call `open(id)` from row/card clicks and
 * wire `(close)="panel.close()"` — the signal itself only ever follows the
 * URL, which keeps a single source of truth for in-app deep-links (command
 * palette, /today rows, notifications) that navigate with `?open=`.
 *
 * Must be called from an injection context (field initializer).
 */
export function taskPanelUrlState(): TaskPanelUrlState {
  const route = inject(ActivatedRoute);
  const router = inject(Router);
  const destroyRef = inject(DestroyRef);

  const openTaskId = signal<string | null>(null);
  route.queryParamMap
    .pipe(takeUntilDestroyed(destroyRef))
    .subscribe((params) => openTaskId.set(params.get('open')));

  const navigate = (open: string | null, replaceUrl: boolean) =>
    void router.navigate([], {
      relativeTo: route,
      queryParams: { open },
      queryParamsHandling: 'merge',
      replaceUrl,
    });

  return {
    openTaskId: openTaskId.asReadonly(),
    // Opening pushes a history entry; closing replaces it, so back from
    // a closed state lands on the pre-open URL instead of re-opening.
    open: (id) => navigate(id, false),
    close: () => navigate(null, true),
  };
}
