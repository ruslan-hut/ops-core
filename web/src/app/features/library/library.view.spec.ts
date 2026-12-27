import { DEFAULT_LIBRARY_VIEW, LIBRARY_VIEWS, libraryViewFromUrl, ownedBy } from './library.view';

describe('libraryViewFromUrl', () => {
  it('reads each view out of its own path', () => {
    expect(libraryViewFromUrl('/library/templates')).toBe('templates');
    expect(libraryViewFromUrl('/library/recurring')).toBe('recurring');
  });

  it('lands on templates when no view is named', () => {
    expect(libraryViewFromUrl('/library')).toBe(DEFAULT_LIBRARY_VIEW);
    expect(DEFAULT_LIBRARY_VIEW).toBe('templates');
  });

  it('is not fooled by a view name under another root', () => {
    // Asserted with `recurring`, not `templates`: the latter is also the
    // fallback, so that assertion would pass whether the root check worked
    // or not.
    expect(libraryViewFromUrl('/work/recurring')).toBe('templates');
    expect(libraryViewFromUrl('/projects/recurring')).toBe('templates');
  });

  it('covers every declared view', () => {
    for (const v of LIBRARY_VIEWS) {
      expect(libraryViewFromUrl(`/library/${v}`)).toBe(v);
    }
  });
});

describe('ownedBy', () => {
  const rows = [
    { id: 'a', createdBy: 'me@x.com' },
    { id: 'b', createdBy: 'Other@x.com' },
    { id: 'c', createdBy: 'ME@X.com' },
  ];

  it('keeps only the caller specs, ignoring case', () => {
    expect(ownedBy(rows, 'me@x.com').map((r) => r.id)).toEqual(['a', 'c']);
  });

  it('shows nothing rather than everything when the caller is unknown', () => {
    expect(ownedBy(rows, undefined)).toEqual([]);
    expect(ownedBy(rows, '')).toEqual([]);
  });
});
