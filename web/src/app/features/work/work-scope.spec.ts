import { TranslateService } from '@ngx-translate/core';

import { Task } from '../../shared/models';
import {
  NO_WORK_TEAM, WorkTeam, effectiveWorkScope, parseWorkScope, taskInWorkScope, workScopeOptions,
} from './work-scope';

describe('parseWorkScope', () => {
  it('reads the shared names', () => {
    expect(parseWorkScope('mine')).toBe('mine');
    expect(parseWorkScope('team')).toBe('team');
    expect(parseWorkScope('all')).toBe('all');
  });

  it('keeps the names the views used before they shared one lens', () => {
    // Saved board views carry ?scope=reports; old calendar links ?scope=me.
    expect(parseWorkScope('reports')).toBe('team');
    expect(parseWorkScope('me')).toBe('mine');
  });

  it('treats anything else as not specified', () => {
    expect(parseWorkScope(null)).toBeNull();
    expect(parseWorkScope('')).toBeNull();
    expect(parseWorkScope('everyone')).toBeNull();
  });
});

describe('effectiveWorkScope', () => {
  it('reads team as mine when there is no team to show', () => {
    expect(effectiveWorkScope('team', false)).toBe('mine');
    expect(effectiveWorkScope('team', true)).toBe('team');
    expect(effectiveWorkScope('all', false)).toBe('all');
  });
});

describe('taskInWorkScope', () => {
  const task = (over: Partial<Task>): Task => ({ responsible: [], ...over } as Task);
  const team: WorkTeam = { units: new Set(['U-smm']), emails: new Set(['ann@x.com']) };
  const noTeam: WorkTeam = { units: new Set<string>(), emails: new Set<string>() };

  it('mine: the shared rule — owner, responsible, participant; not the author', () => {
    expect(taskInWorkScope(task({ ownerEmail: 'Me@x.com' }), 'mine', 'me@x.com', team)).toBeTrue();
    expect(taskInWorkScope(task({ responsible: [{ email: 'ME@x.com', name: 'Me' }] }), 'mine', 'me@x.com', team)).toBeTrue();
    expect(taskInWorkScope(task({ participants: [{ email: 'me@x.com', name: 'Me' }] }), 'mine', 'me@x.com', team)).toBeTrue();
    expect(taskInWorkScope(task({ createdBy: 'me@x.com' }), 'mine', 'me@x.com', team)).toBeFalse();
    expect(taskInWorkScope(task({ ownerEmail: '' }), 'mine', '', team)).toBeFalse();
  });

  it('team: owner or responsible is someone of the caller\'s units', () => {
    expect(taskInWorkScope(task({ responsible: [{ email: 'Ann@x.com', name: 'Ann' }] }), 'team', 'me@x.com', team)).toBeTrue();
    expect(taskInWorkScope(task({ createdBy: 'ann@x.com' }), 'team', 'me@x.com', team)).toBeFalse();
    expect(taskInWorkScope(task({ ownerEmail: 'ann@x.com' }), 'team', 'me@x.com', noTeam)).toBeFalse();
  });

  it('team: work filed under one of the caller\'s units, whoever is on it', () => {
    expect(taskInWorkScope(task({ unitId: 'U-smm', responsible: [{ email: 'zed@x.com', name: 'Zed' }] }), 'team', 'me@x.com', team)).toBeTrue();
    // The department around it is what "All" is for.
    expect(taskInWorkScope(task({ unitId: 'U-pr', responsible: [{ email: 'zed@x.com', name: 'Zed' }] }), 'team', 'me@x.com', team)).toBeFalse();
  });

  it('all: everything', () => {
    expect(taskInWorkScope(task({}), 'all', 'me@x.com', team)).toBeTrue();
  });
});

describe('work scope "Doing"', () => {
  const task = (over: Partial<Task>): Task => ({
    id: 'T1', title: 't', why: '', successCriteria: '', status: 'in_progress',
    priority: 'medium', responsible: [], participants: [], watchers: [],
    steps: [], checkins: [], escalations: [], comments: [], history: [],
    createdBy: 'boss@x', createdAt: '', updatedAt: '',
    ...over,
  } as Task);
  const me = 'me@x';

  it('reads from the URL', () => {
    expect(parseWorkScope('doing')).toBe('doing');
    expect(parseWorkScope('mine')).toBe('mine');
  });

  it('keeps only the work I do; "Mine" adds what I take part in, watch or review', () => {
    const cases: [string, Task, boolean, boolean][] = [
      ['responsible', task({ responsible: [{ email: 'ME@x', name: 'M' }] }), true, true],
      ['owner', task({ ownerEmail: 'me@x' }), true, true],
      ['participant', task({ participants: [{ email: me, name: 'M' }] }), false, true],
      ['watcher', task({ watchers: [{ email: me, name: 'M' }] }), false, true],
      ['reviewer', task({ reviewer: { email: me, name: 'M' } }), false, true],
      ['author only', task({ createdBy: me }), false, false],
    ];
    for (const [name, t, doing, mine] of cases) {
      expect(taskInWorkScope(t, 'doing', me, NO_WORK_TEAM)).withContext(name + ' / doing').toBe(doing);
      expect(taskInWorkScope(t, 'mine', me, NO_WORK_TEAM)).withContext(name + ' / mine').toBe(mine);
    }
  });

  it('is offered first, narrowest to widest', () => {
    const tr = { instant: (k: string, p?: { count: number }) => (p ? `${k}:${p.count}` : k) } as unknown as TranslateService;
    expect(workScopeOptions(tr, true).map((o) => o.value)).toEqual(['doing', 'mine', 'team', 'all']);
    expect(workScopeOptions(tr, false).map((o) => o.value)).toEqual(['doing', 'mine', 'all']);
    expect(workScopeOptions(tr, true, { doing: 2, mine: 5, team: 9 })[0].label).toBe('work.scope.doingCount:2');
  });
});
