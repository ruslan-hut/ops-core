import { bottomNav, navAllowed, navEntryActive, visibleNav } from './nav.model';

describe('payment requests in the navigation', () => {
  const has = (entries: { path: string }[]) => entries.some((e) => e.path === 'payment-requests');

  it('follows the server answer, not the tier', () => {
    expect(has(visibleNav(false, false, true))).toBeTrue();
    expect(has(visibleNav(false, false, false))).toBeFalse();
  });

  it('gives a system admin or a chief nothing by itself', () => {
    expect(has(visibleNav(true, false, false))).toBeFalse();
    expect(has(visibleNav(false, true))).toBeFalse();
  });

  it('stays off the bottom bar', () => {
    expect(has(bottomNav(true, true))).toBeFalse();
  });
});

describe('nav: team lead tier', () => {
  const paths = (entries: { path: string }[]) => entries.map((e) => e.path);

  it('opens the team screens to a team lead, not the chief-only authoring ones', () => {
    const lead = paths(visibleNav(false, false, false, true));
    expect(lead).toContain('team');
    expect(lead).toContain('analytics');
    expect(lead).toContain('dashboard');
    expect(lead).not.toContain('bp');
    expect(lead).not.toContain('playbooks');
    expect(lead).not.toContain('payment-requests');
  });

  it('keeps the team screens from an employee', () => {
    expect(paths(visibleNav(false, false))).not.toContain('team');
  });
});

describe('navEntryActive', () => {
  const entries = [{ path: 'graph' }, { path: 'graph/import' }, { path: 'responsibility' }, { path: 'responsibility/import' }, { path: 'wiki' }];

  it('marks only the sub-page entry when the sub-page has its own entry', () => {
    expect(navEntryActive('graph', '/graph/import', entries)).toBeFalse();
    expect(navEntryActive('graph/import', '/graph/import', entries)).toBeTrue();
    expect(navEntryActive('responsibility', '/responsibility/import', entries)).toBeFalse();
    expect(navEntryActive('responsibility/import', '/responsibility/import', entries)).toBeTrue();
  });

  it('keeps the parent current on its own detail pages', () => {
    expect(navEntryActive('graph', '/graph', entries)).toBeTrue();
    expect(navEntryActive('graph', '/graph/PC123?hops=2', entries)).toBeTrue();
    expect(navEntryActive('responsibility', '/responsibility?view=matrix', entries)).toBeTrue();
  });

  it('never marks an unrelated entry', () => {
    expect(navEntryActive('graph', '/wiki', entries)).toBeFalse();
    expect(navEntryActive('wiki', '/graph', entries)).toBeFalse();
    expect(navEntryActive('graph', '/graphs', entries)).toBeFalse();
  });
});

describe('nav: restricted sections', () => {
  const entry = { section: 'review' };

  it('follows the section rule alone', () => {
    expect(navAllowed(entry, false, false, false, false, false, ['review'])).toBeTrue();
    expect(navAllowed(entry, false, false, false, false, false, ['influence'])).toBeFalse();
  });

  it('gives a system admin nothing by the role', () => {
    expect(navAllowed(entry, true, true, true, true, true, [])).toBeFalse();
  });

  it('narrows a section entry by its gate', () => {
    const imp = { section: 'knowledge_graph', gate: 'graphEditor' as const };
    expect(navAllowed(imp, false, false, false, false, true, ['knowledge_graph'])).toBeTrue();
    expect(navAllowed(imp, false, false, false, false, false, ['knowledge_graph'])).toBeFalse();
    expect(navAllowed(imp, true, false, false, false, false, [])).toBeFalse();
  });

  it('shows the responsibility import to admins and the matrix_editor grant, not to chiefs', () => {
    const has = (nav: { path: string }[]) => nav.some((e) => e.path === 'responsibility/import');
    expect(has(visibleNav(true, false))).toBeTrue();
    expect(has(visibleNav(false, false, false, false, false, [], true))).toBeTrue();
    expect(has(visibleNav(false, true, false, true, true))).toBeFalse();
  });

  it('shows the review screen to the review section only', () => {
    expect(visibleNav(false, false, false, false, false, ['review']).some((e) => e.path === 'review')).toBeTrue();
    expect(visibleNav(true, true).some((e) => e.path === 'review')).toBeFalse();
  });

  it('shows the bot-guide by the knowledge-graph section, not by the admin role', () => {
    expect(visibleNav(false, false, false, false, false, ['knowledge_graph']).some((e) => e.path === 'guide')).toBeTrue();
    expect(visibleNav(true, false).some((e) => e.path === 'guide')).toBeFalse();
  });
});

describe('nav: administration', () => {
  it('is one entry, for admins only', () => {
    const admin = visibleNav(true, false).filter((e) => e.domain === 'admin');
    expect(admin.map((e) => e.path)).toEqual(['admin']);
    expect(visibleNav(false, true, true, true, true, ['knowledge_graph']).some((e) => e.domain === 'admin')).toBeFalse();
  });

  it('keeps the entry current on every page under it', () => {
    expect(navEntryActive('admin', '/admin/users/U1')).toBeTrue();
    expect(navEntryActive('admin', '/admin/access')).toBeTrue();
  });
});
