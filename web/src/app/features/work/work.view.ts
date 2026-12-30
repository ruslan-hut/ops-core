/**
 * The Work screen's view vocabulary.
 *
 * Board / list / calendar / timeline used to be four sidebar entries over one
 * dataset, which made "which screen do I use?" a decision every person had to
 * make before doing anything. They are now four renderings of one screen, and
 * the choice is a control inside it.
 *
 * The active view is a path segment (`/work/board`), not a query param, for
 * two reasons: each view stays independently lazy-loaded behind its own
 * `loadComponent`, and the query string stays free for the filter vocabulary
 * the views share (`scope`, `q`, `tag`, `responsible`, `open`) — which is what
 * a saved view is made of.
 */
import type { Signal } from '@angular/core';

import { lastSegmentView, segmentView, storeSegmentView } from '../../core/segment-view';

/** What a view tells the Work screen, which owns the open task. */
export interface WorkViewHost {
  /** Its tasks in the order shown, for previous / next in a docked task. */
  readonly rows?: Signal<readonly string[]>;
  /** The task that should open on its send-back form. */
  readonly returning?: Signal<string | null>;
}

export type WorkView = 'board' | 'list' | 'calendar' | 'timeline';

/** Render order of the switcher, and the fallback order for a bad URL. */
export const WORK_VIEWS: readonly WorkView[] = ['board', 'list', 'calendar', 'timeline'];

/** The view a caller lands on when none is named. */
export const DEFAULT_WORK_VIEW: WorkView = 'board';

/**
 * Reads the active view out of a router URL.
 *
 * Tolerant on purpose: query strings, fragments, trailing slashes and an
 * unknown segment all resolve to something renderable rather than leaving the
 * switcher with nothing lit. A URL that isn't under /work still answers with
 * the default — the caller only asks while the Work screen is mounted.
 */
export function viewFromUrl(url: string): WorkView {
  return segmentView(url, 'work', WORK_VIEWS, DEFAULT_WORK_VIEW);
}

/** Where the last-used view is kept, so a bare `/work` reopens it. */
const WORK_VIEW_KEY = 'work.view';

/** The view a bare `/work` redirects to: the one last used, else the board. */
export function lastWorkView(): WorkView {
  return lastSegmentView(WORK_VIEW_KEY, WORK_VIEWS, DEFAULT_WORK_VIEW);
}

/** Remembers the view `url` shows, for `lastWorkView`. */
export function rememberWorkView(url: string): void {
  storeSegmentView(WORK_VIEW_KEY, url, 'work', WORK_VIEWS);
}
