import { Ad } from '../../state/influence.store';

/**
 * Marketing · the order of the ads table, as the MVP pult sorts it.
 *
 * Four orders, and the default is the cheapest fact price: the question the
 * table exists to answer is which blogger gave the cheapest reach.
 *
 * The rule that makes it the pult's and not a column sort: a blogger's ads
 * never come apart. Rows are grouped by blogger within a country, the group
 * takes its blogger's best figure (cheapest price, most views, highest
 * score), and the groups are what gets ordered. A blogger with three ads is
 * read as one line of work, which is how the month is planned.
 *
 * A group with no figure yet sorts last, by when it was added — it is not
 * «worst», it is «not known yet», and putting it among the bad ones would
 * say something the data does not.
 */
export type AdSortKey = 'cpv' | 'views' | 'score' | 'added';

export const AD_SORT_KEYS: readonly AdSortKey[] = ['cpv', 'views', 'score', 'added'];

export const DEFAULT_AD_SORT: AdSortKey = 'cpv';

/** The key, or the default when the stored one is from another version. */
export function adSortKey(value: unknown): AdSortKey {
  return AD_SORT_KEYS.includes(value as AdSortKey) ? (value as AdSortKey) : DEFAULT_AD_SORT;
}

/** The figure a row offers for this order; null when it has none yet. */
function figure(ad: Ad, key: AdSortKey): number | null {
  const v = key === 'cpv' ? ad.factCpv
    : key === 'views' ? (ad.measuredFact ?? ad.fact)?.views
      : key === 'score' ? ad.score?.value
        : null;
  if (v == null || !Number.isFinite(v)) return null;
  // A zero price or zero views is «nothing happened», not «free»; a zero
  // score is a real verdict.
  return key === 'score' || v > 0 ? v : null;
}

/** When the group entered the plan — the tie-break, and the whole of «added». */
function entered(ad: Ad): string {
  return ad.createdAt || ad.plannedDate || ad.month || '';
}

/**
 * The month's ads in the pult's order. Rows keep their incoming order inside
 * a blogger's group, so a re-sort never reshuffles one blogger's own ads.
 */
export function sortAds(ads: readonly Ad[], key: AdSortKey): Ad[] {
  const order: string[] = [];
  const groups = new Map<string, Ad[]>();
  for (const ad of ads) {
    // Keyed by handle, as the pult keys it: groups added in one sitting
    // share the time and fall back on this key, so it has to be the pult's.
    const k = (ad.country || '') + '|' + (ad.bloggerHandle || ad.bloggerId);
    const g = groups.get(k);
    if (g) { g.push(ad); } else { groups.set(k, [ad]); order.push(k); }
  }

  const best = new Map<string, { value: number | null; since: string }>();
  for (const [k, rows] of groups) {
    const values = rows.map((a) => figure(a, key)).filter((v): v is number => v != null);
    best.set(k, {
      value: values.length ? (key === 'cpv' ? Math.min(...values) : Math.max(...values)) : null,
      since: rows.map(entered).sort()[0] || '',
    });
  }

  const sorted = [...order].sort((x, y) => {
    const a = best.get(x)!, b = best.get(y)!;
    if (key !== 'added') {
      if (a.value == null && b.value != null) return 1;
      if (b.value == null && a.value != null) return -1;
      if (a.value != null && b.value != null && a.value !== b.value) {
        return key === 'cpv' ? a.value - b.value : b.value - a.value;
      }
    }
    return a.since.localeCompare(b.since) || x.localeCompare(y);
  });

  return sorted.flatMap((k) => groups.get(k)!);
}
