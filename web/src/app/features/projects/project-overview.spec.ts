import { Component, input, output, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { BehaviorSubject, of, throwError } from 'rxjs';
import { TranslationService } from '../../core/i18n/translation.service';
import { Project, ProjectMap, TaskSummary } from '../../shared/models';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { dayKey } from './map-rows';
import { byPerson, heatLevel, heatOf, heatRanges, movePeriod, overviewGrid, planOf, tasksAt } from './overview-grid';
import { ProjectOverviewComponent } from './project-overview';
import { ProjectFilters } from './project-filters';
import { ProjectPanel } from './project-panel';

const A = 'a@example.com';
const B = 'b@example.com';
const NOW = new Date(2027, 1, 10, 12).getTime();

function task(id: string, fields: Partial<TaskSummary> = {}): TaskSummary {
  return { id, title: id, status: 'in_progress', priority: 'medium', responsible: [{ email: A, name: 'Ann' }], ...fields } as TaskSummary;
}
const due = (y: number, m: number, d: number) => new Date(y, m - 1, d, 18).toISOString();
function project(id: string, fields: Partial<Project> = {}): ProjectMap['projects'][number] {
  return {
    id, name: id, kind: 'product', status: 'active', createdBy: A, createdAt: '2026-11-01T00:00:00Z', updatedAt: '',
    summary: { total: 0, done: 0, archived: 0, overdue: 0, blocked: 0, completionPct: 0 }, ...fields,
  };
}

describe('Overview grid', () => {
  it('cuts each period into days or whole weeks', () => {
    const week = overviewGrid('week', '2027-01-02');
    expect([week.cells.length, week.from, week.to]).toEqual([7, '2026-12-28', '2027-01-03']);
    const month = overviewGrid('month', '2027-02-10');
    expect([month.cells.length, month.from, month.to]).toEqual([28, '2027-02-01', '2027-02-28']);
    const quarter = overviewGrid('quarter', '2027-02-10');
    expect([quarter.from, quarter.to, quarter.cells[0], quarter.days.at(-1)])
      .toEqual(['2027-01-01', '2027-03-31', '2026-12-28', '2027-04-04']);
    expect(quarter.cells.length).toBe(14);
    const year = overviewGrid('year', '2027-06-01');
    expect([year.cells.length, year.cells[0], year.days.at(-1)]).toEqual([53, '2026-12-28', '2028-01-02']);
  });

  it('moves by a whole period across the year and the clock change', () => {
    expect(movePeriod('week', '2027-01-02', 1)).toBe('2027-01-04');
    expect(movePeriod('week', '2027-03-24', 1)).toBe('2027-03-29');
    expect(movePeriod('month', '2027-01-31', 1)).toBe('2027-02-01');
    expect(movePeriod('quarter', '2027-01-02', -1)).toBe('2026-10-01');
    expect(movePeriod('year', '2027-12-31', 1)).toBe('2028-01-01');
  });

  it('counts a task in the cell of its deadline, and late and undated ones beside', () => {
    const grid = overviewGrid('quarter', '2027-02-10');
    const heat = heatOf([
      task('monday', { deadline: due(2027, 2, 15) }), task('sunday', { deadline: due(2027, 2, 21) }),
      task('late', { deadline: due(2027, 2, 9) }), task('older', { deadline: due(2026, 10, 1) }),
      task('review', { deadline: due(2027, 2, 8), status: 'awaiting_review' }), task('undated'),
      task('next', { deadline: due(2027, 6, 1) }),
    ], grid, NOW);
    const ids = (column: string) => tasksAt(heat, column).map(t => t.id);
    expect(ids('2027-02-15')).toEqual(['monday', 'sunday']);
    expect(ids('2027-02-08')).toEqual(['late', 'review']);
    expect(ids('late')).toEqual(['late', 'older']);
    expect(ids('undated')).toEqual(['undated']);
    expect(ids('period')).toEqual(['monday', 'sunday', 'late', 'review']);
    expect(ids('2027-02-22')).toEqual([]);
  });

  it('keeps the top level of a week for an overload', () => {
    expect([0, 1, 2, 3, 6, 10, 15, 16].map(n => heatLevel(n, 7))).toEqual([0, 1, 1, 2, 3, 4, 4, 5]);
    expect([1, 2, 5, 9].map(n => heatLevel(n, 1))).toEqual([1, 2, 5, 5]);
    expect([1, 10, 11, 75, 76].map(n => heatLevel(n, 7, 5))).toEqual([1, 1, 2, 4, 5]);
    expect(heatRanges(7)).toEqual(['1–2', '3–5', '6–9', '10–15', '16+']);
    expect(heatRanges(1)).toEqual(['1', '2', '3', '4', '5+']);
  });

  it('counts a person once per task, as responsible or owner', () => {
    const people = byPerson([task('x', { ownerEmail: A.toUpperCase() }), task('y', { ownerEmail: B })]);
    expect(people.get(A)?.map(t => t.id)).toEqual(['x', 'y']);
    expect(people.get(B)?.map(t => t.id)).toEqual(['y']);
  });

  it('draws the line from the start to the last milestone, cut at the edges', () => {
    const grid = overviewGrid('month', '2027-02-10');
    const at = (date: string) => ({ id: date, title: date, date });
    const inside = planOf(project('p', { startDate: '2027-02-01', milestones: [at('2027-02-28')] }), grid);
    expect(inside.line!.left).toBeCloseTo(100 / 56);
    expect(inside.line!.width).toBeCloseTo(100 - 100 / 28);
    expect(planOf(project('p', { milestones: [at('2027-05-01')] }), grid)).toEqual({ points: [], line: { left: 0, width: 100 } });
    expect(planOf(project('p', { milestones: [at('2027-01-01')] }), grid).line).toBeNull();
    expect(planOf(project('p'), grid).line).toBeNull();
  });
});

@Component({ selector: 'op-project-panel', template: '' })
class PanelStub {
  readonly projectId = input.required<string>();
  readonly docked = input(false);
  readonly covered = input(false);
  readonly closed = output<void>();
}

describe('Project overview', () => {
  const today = dayKey(new Date());
  // The end of today: due, and not late at any hour the tests run.
  const deadline = new Date(today + 'T23:59:59').toISOString();

  function setup(params: Record<string, string> = {}, opts: { mapFails?: boolean } = {}) {
    for (const key of ['work.filters', 'projects.scope', 'projects.kind', 'projects.showInactive']) localStorage.removeItem(key);
    params = { scope: 'all', ...params };
    const rows = signal<TaskSummary[]>([
      task('one', { deadline, linkedProjectId: 'p1', tags: ['web'] }),
      task('two', { deadline, linkedProjectId: 'p1', ownerEmail: B }),
      task('three', { deadline, responsible: [{ email: B, name: 'Ben' }] }),
      task('gone', { deadline, linkedProjectId: 'finished' }),
      task('undated', { linkedProjectId: 'p2' }),
      task('closed', { deadline, linkedProjectId: 'p1', status: 'closed' }),
    ]);
    const map = signal<ProjectMap | null>(null);
    let fail = !!opts.mapFails;
    const loadMap = jasmine.createSpy().and.callFake(() => {
      if (fail) { fail = false; return throwError(() => new Error('offline')); }
      map.set({ decisions: [], relations: [], projects: [
        project('p1', { direction: 'Design', mode: 'focus', milestones: [{ id: 'm', title: 'Release', date: today }] }),
        project('p2', { direction: 'Design' }), project('p3'),
      ] });
      return of(map());
    });
    const query = jasmine.createSpy();
    TestBed.configureTestingModule({
      imports: [ProjectOverviewComponent, TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        { provide: ProjectsStore, useValue: { map, loadMap, projects: () => map()?.projects ?? [], load: () => of([]), byId: () => undefined } },
        { provide: TasksStore, useValue: { tasks: rows, filtered: () => null, loading: () => false, loadFailed: () => false,
          queryFailed: () => false, queryPending: () => false, querying: () => false, capped: () => false, query, release: () => undefined } },
        { provide: OrgStore, useValue: { units: () => [], nameOf: (id: string) => id, ensureLoaded: () => of([]) } },
        { provide: SessionStore, useValue: { user: () => ({ email: A }), scope: () => [] } },
        { provide: TranslationService, useValue: { lang: () => 'en', t: (key: string) => key } },
      ],
    });
    TestBed.overrideComponent(ProjectOverviewComponent, { remove: { imports: [ProjectPanel] }, add: { imports: [PanelStub] } });
    const navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
    const snapshot = TestBed.inject(ActivatedRoute).snapshot;
    spyOnProperty(snapshot, 'queryParamMap').and.returnValue(convertToParamMap(params));
    snapshot.queryParams = params;
    const address = new BehaviorSubject(convertToParamMap(params));
    spyOnProperty(TestBed.inject(ActivatedRoute), 'queryParamMap').and.returnValue(address);
    const fixture = TestBed.createComponent(ProjectOverviewComponent);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    return { fixture, address, navigate, rows, query, el,
      records: () => Array.from(el.querySelectorAll('.line[data-record]')).map(l => l.getAttribute('data-record')),
      row: (key: string) => el.querySelector<HTMLElement>(`[data-record="${key}"]`)! };
  }

  it('shows every project, with what belongs to none of them under its own name', () => {
    const { records, row, query } = setup();
    expect(records()).toEqual(['all', 'p:p1', 'p:p2', 'p:p3', 'none', 'other']);
    expect(row('all').querySelector('.total')?.textContent).toBe('4');
    expect(row('p:p1').querySelector('.total')?.textContent).toBe('2');
    expect(row('p:p1').querySelectorAll('.cell').length).toBe(1);
    expect(row('p:p1').querySelector('.point')?.getAttribute('aria-label')).toContain('Release');
    expect(row('p:p2').querySelector('.undated')?.textContent).toBe('1');
    expect(row('p:p3').querySelectorAll('.cell, .count').length).toBe(0);
    // A capped list is completed by the server, open tasks only.
    expect(query).toHaveBeenCalledWith(jasmine.anything(), { open: '1' }, jasmine.any(Function));
  });

  it('unfolds the total into people', () => {
    const { fixture, records, row } = setup();
    row('all').querySelector<HTMLButtonElement>('.name')!.click();
    fixture.detectChanges();
    expect(records().slice(0, 3)).toEqual(['all', 'u:' + A, 'u:' + B]);
    expect(row('u:' + A).querySelector('.total')?.textContent).toBe('3');
    expect(row('u:' + B).querySelector('.total')?.textContent).toBe('2');
  });

  it('narrows by the Work filters, and a project filter does not open a project', () => {
    const { fixture, records, row, el } = setup({ project: 'p1' });
    expect(records()).toEqual(['all', 'p:p1']);
    expect(el.querySelector('op-project-panel')).toBeNull();
    fixture.componentInstance['applyFilter']({ project: '', tag: 'web' });
    fixture.detectChanges();
    expect(records()).toEqual(['all', 'p:p1']);
    expect(row('p:p1').querySelector('.total')?.textContent).toBe('1');
  });

  it('narrows the tasks with the projects, and searches projects, not tasks', () => {
    const { fixture, records, row } = setup({ q: 'p1' });
    const filters = TestBed.inject(ProjectFilters);
    expect(records()).toEqual(['all', 'p:p1']);
    expect(row('all').querySelector('.total')?.textContent).toBe('2');
    expect(fixture.componentInstance['wf'].query()).toBe('');
    expect(JSON.parse(localStorage.getItem('work.filters') ?? '{}')).toEqual({});
    filters.query.set('');
    filters.scope.set('mine');
    fixture.detectChanges();
    expect(records()).toEqual(['all']);
    // Picked by name, a project is shown though it is not the caller's.
    fixture.componentInstance['applyFilter']({ project: 'p2' });
    fixture.detectChanges();
    expect(records()).toEqual(['all', 'p:p2']);
    fixture.componentInstance['clearFilters']();
    fixture.detectChanges();
    expect(records().length).toBe(6);
  });

  it('writes the project and the task filters to the address in one go', () => {
    const { fixture, navigate } = setup({ tag: 'web' });
    TestBed.inject(ProjectFilters).mode.set('focus');
    fixture.detectChanges();
    expect(navigate).toHaveBeenCalledWith([], jasmine.objectContaining({
      queryParams: jasmine.objectContaining({ scope: 'all', mode: 'focus', tag: 'web', q: null, project: null }) }));
  });

  it('opens a cell in the address, lists its tasks and keeps the list current', () => {
    const { fixture, address, navigate, rows, row } = setup({ period: 'week' });
    const key = 'p:p1~' + today;
    row('p:p1').querySelector<HTMLButtonElement>('.cell')!.click();
    expect(navigate).toHaveBeenCalledWith([], jasmine.objectContaining({ queryParams: { card: null, cell: key, open: null }, replaceUrl: false }));
    address.next(convertToParamMap({ cell: key }));
    fixture.detectChanges();
    const cell = () => fixture.componentInstance['cell']();
    expect(cell()?.name).toBe('p1');
    expect(cell()?.tasks.map(t => t.id)).toEqual(['one', 'two']);
    rows.update(all => all.filter(t => t.id !== 'one'));
    expect(cell()?.tasks.map(t => t.id)).toEqual(['two']);
    row('p:p1').querySelector<HTMLButtonElement>('.cell')!.click();
    expect(navigate).toHaveBeenCalledWith([], jasmine.objectContaining({ queryParams: { card: null, cell: null, open: null }, replaceUrl: true }));
    // Another week has no such day.
    fixture.componentInstance['move'](1);
    expect(cell()).toBeNull();
  });

  it('opens a project from its name and from a milestone', () => {
    const { navigate, row } = setup();
    for (const selector of ['.name', '.point']) {
      navigate.calls.reset();
      row('p:p1').querySelector<HTMLButtonElement>(selector)!.click();
      expect(navigate).toHaveBeenCalledWith([], jasmine.objectContaining({ queryParams: { card: 'p1', cell: null, open: null } }));
    }
  });

  it('keeps today on screen when the period changes, and another date otherwise', () => {
    const { fixture } = setup();
    const c = fixture.componentInstance;
    c['setPeriod']('week');
    expect(c['from']()).toBe('');
    c['from'].set('2025-05-05');
    c['setPeriod']('month');
    expect(c['from']()).toBe('2025-05-01');
    c['setPeriod']('year');
    expect(c['grid']().from).toBe('2025-01-01');
  });

  it('says when the map did not come, and retries', () => {
    const { fixture, el, records } = setup({}, { mapFails: true });
    expect(el.querySelector('[role=alert]')?.textContent).toContain('projects.overview.error');
    el.querySelector<HTMLButtonElement>('[role=alert] button')!.click();
    fixture.detectChanges();
    expect(records().length).toBe(6);
  });
});
