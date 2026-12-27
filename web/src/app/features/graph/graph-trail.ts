import { GraphKind } from '../../shared/models';

/**
 * The explorer's trail: the nodes a reader focused, in order, as
 * breadcrumbs. The map is the implicit root — an empty trail means "on the
 * map" — and the last step is the node on screen. Pure, so the rules that
 * keep the trail from looping are spec'd rather than discovered.
 *
 * The router stays the URL of record: every step is a /graph/:key
 * navigation, and the host reconciles the trail with whatever key the
 * route lands on (a link click, browser Back, a deep link) via `visit`.
 */
export interface TrailStep {
  key: string;
  /** Empty until the node's card has loaded. */
  name: string;
  kind?: GraphKind;
}

/** Longest trail kept; older steps fall off the front. */
export const TRAIL_CAP = 12;

/**
 * The trail after landing on `key`.
 * - the node on screen again: unchanged (a name learnt late fills in);
 * - a node already in the trail: cut back to it, so going back and forth
 *   between two nodes doesn't grow the trail;
 * - anything else: appended, dropping the oldest past the cap.
 */
export function visit(trail: readonly TrailStep[], step: TrailStep, cap = TRAIL_CAP): TrailStep[] {
  const at = trail.findIndex((s) => s.key === step.key);
  if (at >= 0) {
    const cut = trail.slice(0, at + 1);
    const was = cut[at];
    cut[at] = { key: was.key, name: step.name || was.name, kind: step.kind ?? was.kind };
    return cut;
  }
  const next = [...trail, step];
  return next.length > cap ? next.slice(next.length - cap) : next;
}

/** Fills in a step's name and kind once its card has loaded. */
export function rename(trail: readonly TrailStep[], key: string, name: string, kind?: GraphKind): TrailStep[] {
  let changed = false;
  const out = trail.map((s) => {
    if (s.key !== key || (s.name === name && (kind === undefined || s.kind === kind))) return s;
    changed = true;
    return { key: s.key, name, kind: kind ?? s.kind };
  });
  return changed ? out : (trail as TrailStep[]);
}

/** Where "back" goes from the end of the trail: the previous node's key, or
 *  '' for the map. */
export function backTarget(trail: readonly TrailStep[]): string {
  return trail.length >= 2 ? trail[trail.length - 2].key : '';
}
