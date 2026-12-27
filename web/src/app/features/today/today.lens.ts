/**
 * The Today screen's two lenses.
 *
 * Today and Triage were one shape wearing two names: both bucketed the same
 * tasks by "what needs attention", differing only in which gap they looked
 * for. Today asked "what is mine and late"; Triage asked "what in my team has
 * nobody on it". So they are one screen now, and the difference is a lens.
 *
 * The lens is a query param rather than a path segment — the opposite of the
 * Work screen's views, and for the opposite reason. There, each view was a
 * separate lazily-loaded component and the query string was already spoken
 * for by filters. Here both lenses are the same component rendering a
 * different list, there is nothing else in the query string, and `/today` has
 * to stay the canonical URL because the Telegram digest links to it.
 */
export type TodayLens = 'mine' | 'team';

/** The lens a caller lands on when none is named. */
export const DEFAULT_TODAY_LENS: TodayLens = 'mine';

/**
 * Reads the lens from a query-param value.
 *
 * `canSeeTeam` is applied here rather than at the call site so a typed
 * `?lens=team` cannot strand an employee on a lens whose control they have no
 * way to leave — the chip only renders for chiefs, so without this they would
 * be looking at an empty list with nothing to click.
 */
export function lensFromParam(raw: string | null, canSeeTeam: boolean): TodayLens {
  if (raw === 'team' && canSeeTeam) return 'team';
  return DEFAULT_TODAY_LENS;
}

/**
 * The query params for a lens: `mine` is the default, so it is expressed by
 * the absence of the param rather than `?lens=mine`. Keeps the everyday URL
 * clean and keeps one canonical address for the landing screen.
 */
export function lensQueryParams(lens: TodayLens): { lens: string | null } {
  return { lens: lens === DEFAULT_TODAY_LENS ? null : lens };
}
