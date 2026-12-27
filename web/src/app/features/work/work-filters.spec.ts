import { convertToParamMap } from '@angular/router';

import { Task } from '../../shared/models';
import { MY_ZONE, NO_PROJECT, WorkFilters, idFragment, sameWorkFilters, scopeParams, taskMatchesSearch, taskSearchText, timelineParams } from './work-filters';

const task = (over: Partial<Task>): Task => ({
  id: 'T1', title: 't', status: 'draft', responsible: [], tags: [], ...over,
} as Task);

describe('WorkFilters', () => {
  it('reads old single-value links and writes comma lists back', () => {
    const f = new WorkFilters();
    f.applyParams(convertToParamMap({ tag: 'ops', responsible: 'A@x', role: 'u1,u2', zone: '1' }));
    expect(f.tags()).toEqual(['ops']);
    expect(f.people()).toEqual(['a@x']);
    expect(f.units()).toEqual([MY_ZONE, 'u1', 'u2']);
    expect(f.count()).toBe(5);

    f.tags.set(['ops', 'servers']);
    f.projects.set(['p1', NO_PROJECT]);
    const p: Record<string, string> = {};
    f.writeParams(p);
    expect(p).toEqual({
      responsible: 'a@x', tag: 'ops,servers', role: 'u1,u2', zone: '1', project: 'p1,@none',
    });
  });

  it('turns the picks into GET /tasks params, sorted, nothing when empty', () => {
    const f = new WorkFilters();
    expect(f.serverParams()).toEqual({});
    f.people.set(['b@x', 'a@x']);
    f.tags.set(['q4', 'ads']);
    f.units.set([MY_ZONE, 'u2', 'u1']);
    f.projects.set([NO_PROJECT, 'p1']);
    expect(f.serverParams()).toEqual({
      done_by: 'a@x,b@x', tag: 'ads,q4', unit: 'u1,u2', zone: '1', project: 'none,p1',
    });
  });

  it('sends the search with the picks, unless the view has no search box', () => {
    const f = new WorkFilters();
    f.query.set('  marina ');
    f.tags.set(['ads']);
    expect(f.serverParams()).toEqual({ search: 'marina', tag: 'ads' });
    expect(f.serverParams({ search: false })).toEqual({ tag: 'ads' });
    f.query.set('   ');
    expect(f.serverParams()).toEqual({ tag: 'ads' });
  });

  it('sends the narrower lenses to the server and "All" as nothing', () => {
    expect(scopeParams('doing')).toEqual({ lens: 'doing' });
    expect(scopeParams('mine')).toEqual({ lens: 'mine' });
    expect(scopeParams('team')).toEqual({ lens: 'team' });
    expect(scopeParams('all')).toEqual({});
  });

  it('searches the fields the server searches', () => {
    const hay = taskSearchText(task({
      id: 'Tc32d41b2', title: 'Launch', processName: 'Ads', unitId: 'u1', ownerEmail: 'Owner@x',
      responsible: [{ name: 'Marina', email: 'marina@x' }],
    }), (id) => (id === 'u1' ? 'Brand Design' : ''));
    for (const q of ['launch', 'ads', 'brand design', 'owner@x', 'marina']) {
      expect(hay).toContain(q);
    }
  });

  it('reads a search as part of an id from four hex digits, as the server does', () => {
    expect(idFragment('eb39')).toBe('eb39');
    expect(idFragment(' TEB39 ')).toBe('eb39');
    expect(idFragment('f825-4e')).toBe('f825-4e');
    expect(idFragment('eb3')).toBe('');
    expect(idFragment('t-eb3')).toBe('');
    expect(idFragment('eb39x')).toBe('');
    expect(idFragment('')).toBe('');
  });

  it('finds a task by a fragment anywhere in its id, not by three hex', () => {
    const t = task({ id: 'T50646a35-f825-4eea-975a-ff898220b9f9', title: 'Search' });
    const none = () => '';
    for (const q of ['4eea', 'f825-4e', 't50646a35', 'tff89', '975a-ff89']) {
      expect(taskMatchesSearch(t, q, none)).withContext(q).toBeTrue();
    }
    expect(taskMatchesSearch(t, '4ee', none)).toBeFalse();
    expect(taskMatchesSearch(task({ id: 'Tabc12', title: 'x' }), 'abc', none)).toBeFalse();
    expect(taskMatchesSearch(task({ id: 'T1', title: 'Roast beef' }), 'beef', none)).toBeTrue();
  });

  it('sends the timeline period through the end of its last day, and its toggles', () => {
    const start = new Date(2026, 10, 9);
    const end = new Date(2026, 11, 31);
    expect(timelineParams(start, end, false, false)).toEqual({
      deadline_from: start.toISOString(),
      deadline_to: new Date(2027, 0, 1).toISOString(),
    });
    const p = timelineParams(start, end, true, true);
    expect(p['open']).toBe('1');
    expect(p['project']).toBe('any');
  });

  it('ignores the retired dept param', () => {
    const f = new WorkFilters();
    f.applyParams(convertToParamMap({ dept: 'marketing' }));
    expect(f.count()).toBe(0);
  });

  it('matches any value within a field and every field', () => {
    const f = new WorkFilters();
    f.tags.set(['ops', 'servers']);
    f.projects.set(['p1']);
    const m = f.matcher(new Set());
    expect(m(task({ tags: ['servers'], linkedProjectId: 'p1' }))).toBeTrue();
    expect(m(task({ tags: ['servers'], linkedProjectId: 'p2' }))).toBeFalse();
    expect(m(task({ tags: ['web'], linkedProjectId: 'p1' }))).toBeFalse();
  });

  it('matches tasks outside any project', () => {
    const f = new WorkFilters();
    f.projects.set([NO_PROJECT]);
    const m = f.matcher(new Set());
    expect(m(task({}))).toBeTrue();
    expect(m(task({ linkedProjectId: 'p1' }))).toBeFalse();
  });

  it('treats my zone as one more unit choice', () => {
    const f = new WorkFilters();
    f.units.set([MY_ZONE, 'u9']);
    const m = f.matcher(new Set(['u1']));
    expect(m(task({ unitId: 'u1' }))).toBeTrue();
    expect(m(task({ unitId: 'u9' }))).toBeTrue();
    expect(m(task({ unitId: 'u2' }))).toBeFalse();
  });

  it('matches a person as owner or responsible', () => {
    const f = new WorkFilters();
    f.people.set(['a@x']);
    const m = f.matcher(new Set());
    expect(m(task({ ownerEmail: 'A@x' }))).toBeTrue();
    expect(m(task({ responsible: [{ email: 'a@x', name: 'A' }] }))).toBeTrue();
    expect(m(task({ responsible: [{ email: 'b@x', name: 'B' }] }))).toBeFalse();
  });

  it('restores the remembered picks when the URL names no filter', () => {
    const f = new WorkFilters();
    f.fallback = () => convertToParamMap({ role: 'u1', tag: 'ops' });
    f.applyParams(convertToParamMap({ open: 'T1', scope: 'all' }));
    expect(f.units()).toEqual(['u1']);
    expect(f.tags()).toEqual(['ops']);
    expect(f.applied()).toBeTrue();
  });

  it('lets an explicit URL win over the remembered picks', () => {
    const f = new WorkFilters();
    f.fallback = () => convertToParamMap({ role: 'u1' });
    f.applyParams(convertToParamMap({ project: 'p1' }));
    expect(f.units()).toEqual([]);
    expect(f.projects()).toEqual(['p1']);
  });

  it('recognises its own URL echo, case-insensitive on emails', () => {
    const f = new WorkFilters();
    f.applyParams(convertToParamMap({ responsible: 'a@x', role: 'u1', zone: '1' }));
    expect(sameWorkFilters(f, convertToParamMap({ responsible: 'A@x', zone: '1', role: 'u1', q: 'x' }))).toBeTrue();
    expect(sameWorkFilters(f, convertToParamMap({ responsible: 'a@x' }))).toBeFalse();
  });
});
