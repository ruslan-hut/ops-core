import type { Blogger } from '../../state/influence.store';

/** Who «+ add to plan» offers, as the pult does: everyone but the stopped
 *  ones — the active first, then by views, then by handle. */
export function planCandidates(rows: readonly Blogger[]): Blogger[] {
  const active = (b: Blogger) => Number(b.status === 'active');
  const views = (b: Blogger) => b.claudeViews?.avg || b.avgViews || 0;
  return rows
    .filter((b) => b.status !== 'stop')
    .sort((a, b) => active(b) - active(a) || views(b) - views(a) || a.handle.localeCompare(b.handle));
}
