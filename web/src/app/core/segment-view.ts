/**
 * Reading a screen's active view out of the URL, for screens that express the
 * view as a path segment (`/work/board`, `/library/templates`).
 *
 * Shared because the rule is the same wherever the pattern is used, and two
 * copies of "which segment names the view" would be two chances to disagree
 * about what an unknown value means.
 *
 * The other shape — a *lens* held in the query string, as on Today — is
 * deliberately not folded in here. There the view is one component rendering
 * a different list and the param is optional by design; here each view is its
 * own lazily-loaded route. The two look alike and are not the same rule.
 */

/**
 * The view named by the second segment of `url`, or `fallback`.
 *
 * Tolerant on purpose: query strings, fragments, trailing slashes, an unknown
 * segment and a URL under a different root all resolve to something
 * renderable, because the one outcome that looks broken is a switcher with
 * nothing lit.
 *
 * The root check is what stops `/projects/calendar` lighting a `calendar`
 * segment on a screen it has nothing to do with.
 */
export function segmentView<T extends string>(
  url: string,
  root: string,
  views: readonly T[],
  fallback: T,
): T {
  const path = url.split(/[?#]/, 1)[0];
  const [head, segment] = path.split('/').filter(Boolean);
  if (head !== root) return fallback;
  return (views as readonly string[]).includes(segment) ? (segment as T) : fallback;
}

/**
 * The view last shown under `root`, from localStorage `key` — what a bare
 * `/work` or `/library` redirects to, so the screen reopens the way it was
 * left. An unknown or missing value (first visit, private mode, a view that
 * has since been removed) gives `fallback`.
 */
export function lastSegmentView<T extends string>(
  key: string,
  views: readonly T[],
  fallback: T,
): T {
  try {
    const v = localStorage.getItem(key);
    return v && (views as readonly string[]).includes(v) ? (v as T) : fallback;
  } catch {
    return fallback;
  }
}

/**
 * Records the view `url` names under `root`. Only a URL that really names one
 * of `views` is stored: while the first navigation is still settling the
 * router can report the page being left, and storing the fallback then would
 * overwrite the remembered choice with the default.
 */
export function storeSegmentView<T extends string>(
  key: string,
  url: string,
  root: string,
  views: readonly T[],
): void {
  const [head, segment] = url.split(/[?#]/, 1)[0].split('/').filter(Boolean);
  if (head !== root || !(views as readonly string[]).includes(segment)) return;
  try {
    localStorage.setItem(key, segment);
  } catch { /* private mode — the screen just reopens on its default view */ }
}
