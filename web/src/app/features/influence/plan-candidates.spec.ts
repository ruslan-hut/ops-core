import type { Blogger } from '../../state/influence.store';
import { planCandidates } from './plan-candidates';

describe('planCandidates', () => {
  const row = (handle: string, status: Blogger['status'], avgViews?: number): Blogger =>
    ({ id: handle, handle, status, avgViews } as Blogger);

  it('offers everyone but the stopped, the active first, then by views', () => {
    const rows = [row('zoe', undefined), row('stopped', 'stop', 900), row('talks', 'talks', 500),
      row('small', 'active', 10), row('anna', undefined), row('big', 'active', 100)];
    expect(planCandidates(rows).map((b) => b.handle)).toEqual(['big', 'small', 'talks', 'anna', 'zoe']);
    expect(rows[0].handle).toBe('zoe');
  });
});
