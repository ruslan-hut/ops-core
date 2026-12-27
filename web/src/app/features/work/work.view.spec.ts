import { DEFAULT_WORK_VIEW, WORK_VIEWS, viewFromUrl } from './work.view';

describe('viewFromUrl', () => {
  it('reads each view out of its own path', () => {
    expect(viewFromUrl('/work/board')).toBe('board');
    expect(viewFromUrl('/work/list')).toBe('list');
    expect(viewFromUrl('/work/calendar')).toBe('calendar');
    expect(viewFromUrl('/work/timeline')).toBe('timeline');
  });

  it('ignores the query string', () => {
    // Filters and the open task panel ride in the query, and the switcher
    // must not lose its highlight because one is set.
    expect(viewFromUrl('/work/calendar?scope=mine')).toBe('calendar');
    expect(viewFromUrl('/work/board?open=t1&tag=urgent&q=landing')).toBe('board');
  });

  it('ignores a fragment', () => {
    expect(viewFromUrl('/work/timeline#top')).toBe('timeline');
  });

  it('falls back to the default rather than lighting nothing', () => {
    // A bad segment should still render a view. Leaving the switcher with no
    // active option is the one outcome that looks broken.
    expect(viewFromUrl('/work')).toBe(DEFAULT_WORK_VIEW);
    expect(viewFromUrl('/work/')).toBe(DEFAULT_WORK_VIEW);
    expect(viewFromUrl('/work/nonsense')).toBe(DEFAULT_WORK_VIEW);
    expect(viewFromUrl('/')).toBe(DEFAULT_WORK_VIEW);
    expect(viewFromUrl('')).toBe(DEFAULT_WORK_VIEW);
  });

  it('is not fooled by a view name appearing under another route', () => {
    // Only a path under /work names a view. Without the root check,
    // `/projects/calendar` would light the calendar segment.
    expect(viewFromUrl('/projects/calendar')).toBe(DEFAULT_WORK_VIEW);
    expect(viewFromUrl('/wiki/timeline')).toBe(DEFAULT_WORK_VIEW);
    expect(viewFromUrl('/work/board/extra')).toBe('board');
  });

  it('covers every declared view', () => {
    for (const v of WORK_VIEWS) {
      expect(viewFromUrl(`/work/${v}`)).toBe(v);
    }
  });
});
