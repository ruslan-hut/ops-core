import { lastSegmentView, segmentView, storeSegmentView } from './segment-view';

describe('segmentView', () => {
  const views = ['board', 'list'] as const;
  const read = (url: string) => segmentView(url, 'work', views, 'board');

  it('reads the view from the second segment', () => {
    expect(read('/work/board')).toBe('board');
    expect(read('/work/list')).toBe('list');
  });

  it('ignores the query string and the fragment', () => {
    // Filters and an open panel live in the query; neither may cost the
    // switcher its highlight.
    expect(read('/work/list?scope=mine&open=t1')).toBe('list');
    expect(read('/work/list#top')).toBe('list');
  });

  it('falls back rather than lighting nothing', () => {
    expect(read('/work')).toBe('board');
    expect(read('/work/')).toBe('board');
    expect(read('/work/nonsense')).toBe('board');
    expect(read('')).toBe('board');
  });

  it('is case sensitive — a segment is a route, not a label', () => {
    expect(read('/work/LIST')).toBe('board');
  });

  it('refuses a view name that appears under another root', () => {
    // The root check is the whole reason this takes a root: without it
    // `/library/list` would light a `list` segment on the Work screen.
    expect(read('/library/list')).toBe('board');
    expect(read('/projects/board')).toBe('board');
  });

  it('ignores anything past the view segment', () => {
    expect(read('/work/list/extra')).toBe('list');
  });

  it('serves a different screen with its own root and default', () => {
    const lib = ['templates', 'recurring'] as const;
    expect(segmentView('/library/recurring', 'library', lib, 'templates')).toBe('recurring');
    expect(segmentView('/library', 'library', lib, 'templates')).toBe('templates');
    expect(segmentView('/work/board', 'library', lib, 'templates')).toBe('templates');
  });
});

describe('lastSegmentView / storeSegmentView', () => {
  const VIEWS = ['board', 'list', 'calendar'] as const;
  const KEY = 'spec.view';
  afterEach(() => localStorage.removeItem(KEY));

  it('falls back when nothing is stored', () => {
    expect(lastSegmentView(KEY, VIEWS, 'board')).toBe('board');
  });

  it('round-trips the view a URL names', () => {
    storeSegmentView(KEY, '/work/list?tag=x', 'work', VIEWS);
    expect(lastSegmentView(KEY, VIEWS, 'board')).toBe('list');
  });

  it('ignores a URL under another root or with an unknown view', () => {
    storeSegmentView(KEY, '/work/calendar', 'work', VIEWS);
    storeSegmentView(KEY, '/today', 'work', VIEWS);
    storeSegmentView(KEY, '/work/nope', 'work', VIEWS);
    expect(lastSegmentView(KEY, VIEWS, 'board')).toBe('calendar');
  });

  it('falls back on a stale stored value', () => {
    localStorage.setItem(KEY, 'gantt');
    expect(lastSegmentView(KEY, VIEWS, 'board')).toBe('board');
  });
});
