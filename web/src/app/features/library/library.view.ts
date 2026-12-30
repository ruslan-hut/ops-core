import type { Signal } from '@angular/core';

import { lastSegmentView, segmentView, storeSegmentView } from '../../core/segment-view';

/** A view's create button. The header it stands in is the Library screen's,
 *  so a view that has one hands it over instead of drawing it. */
export interface LibraryAction {
  labelKey: string;
  icon: string;
  run(): void;
}
export interface LibraryViewHost {
  readonly headerAction?: Signal<LibraryAction | null>;
}

/**
 * The Library screen's two views.
 *
 * A template and a routine are the same thing — a task spec: name, process,
 * owner, priority, description, steps. The only difference is when it becomes
 * a task: on demand, or on a schedule. `recurring.Recurring` is
 * `templates.Template` plus `Schedule` / `Weekday` / `Time`, which is a field,
 * not a screen, so they are two views of one place now.
 *
 * Playbooks and business processes were named in the same phase of the
 * simplification plan and deliberately left alone: a playbook is a sequence
 * that spawns runs with their own detail route, and a BP is a scored process
 * document with its own status machine. They sound like the same idea and are
 * not built like it.
 */
export type LibraryView = 'templates' | 'recurring';

/** Render order of the switcher. On-demand first: it is the simpler idea. */
export const LIBRARY_VIEWS: readonly LibraryView[] = ['templates', 'recurring'];

/** The view a caller lands on when none is named. */
export const DEFAULT_LIBRARY_VIEW: LibraryView = 'templates';

/** The active view, read from the router URL. See `segmentView` for why a bad
 *  segment resolves to something renderable rather than to nothing. */
export function libraryViewFromUrl(url: string): LibraryView {
  return segmentView(url, 'library', LIBRARY_VIEWS, DEFAULT_LIBRARY_VIEW);
}

const LIBRARY_VIEW_KEY = 'library.view';

/** The view a bare `/library` redirects to: the one last used. */
export function lastLibraryView(): LibraryView {
  return lastSegmentView(LIBRARY_VIEW_KEY, LIBRARY_VIEWS, DEFAULT_LIBRARY_VIEW);
}

/** Remembers the view `url` shows, for `lastLibraryView`. */
export function rememberLibraryView(url: string): void {
  storeSegmentView(LIBRARY_VIEW_KEY, url, 'library', LIBRARY_VIEWS);
}

/** The "Only mine" filter both views share: specs whose author is `email`.
 *  Case-insensitive, like the server's own author check. No caller email
 *  means nothing is "mine" — never fall back to showing everything. */
export function ownedBy<T extends { createdBy: string }>(items: readonly T[], email: string | undefined): T[] {
  const me = (email ?? '').trim().toLowerCase();
  if (!me) return [];
  return items.filter((i) => (i.createdBy ?? '').trim().toLowerCase() === me);
}
