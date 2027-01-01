import { TestBed } from '@angular/core/testing';
import { Subject, of, throwError } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Project, ProjectDecision, ProjectMap, ProjectMilestone, ProjectRelation } from '../shared/models';
import { ProjectsStore } from './projects.store';

describe('ProjectsStore map', () => {
  const milestone = (id: string, date: string, extra: Partial<ProjectMilestone> = {}) =>
    ({ id, title: id, date, ...extra }) as ProjectMilestone;
  const project = (id: string, milestones: ProjectMilestone[] = []) => ({ id, name: id, status: 'active', milestones }) as Project;
  const relation = (id: string, from: string, to: string, extra: Partial<ProjectRelation> = {}) =>
    ({ id, from, to, type: 'affects', note: 'n', ...extra }) as ProjectRelation;
  const decision = (id: string, date: string, projectIds: string[], extra: Partial<ProjectDecision> = {}) =>
    ({ id, date, projectIds, status: 'active', createdAt: date, ...extra }) as ProjectDecision;
  const mapOf = (over: Partial<ProjectMap> = {}): ProjectMap => ({
    projects: [project('A', [milestone('m2', '2027-03-01', { taskIds: ['T1'], hiddenTasks: 1 })]), project('B')]
      .map((p) => ({ ...p, summary: { total: 1 } })) as ProjectMap['projects'],
    relations: [relation('r1', 'A', 'B', { fromMilestoneId: 'm2' })],
    decisions: [decision('d1', '2027-01-02', ['A', 'B'], { status: 'superseded', supersededBy: 'd2' }), decision('d2', '2027-01-01', ['A'])],
    ...over
  });

  let api: jasmine.SpyObj<ApiService>;
  let store: ProjectsStore;

  beforeEach(() => {
    api = jasmine.createSpyObj<ApiService>('ApiService', ['get', 'post', 'patch', 'delete']);
    api.delete.and.returnValue(of(undefined));
    TestBed.configureTestingModule({ providers: [{ provide: ApiService, useValue: api }] });
    store = TestBed.inject(ProjectsStore);
  });

  const loaded = () => {
    api.get.and.returnValue(of(mapOf()));
    store.loadMap().subscribe();
    api.get.calls.reset();
  };

  it('fetches the map on events only once someone asked for it', () => {
    store.refreshMap();
    store.applyUpdated(project('A'));
    expect(api.get).not.toHaveBeenCalled();
    loaded();
    store.refreshMap();
    expect(api.get).toHaveBeenCalledOnceWith('/projects/map');
  });

  it('drops the answer of an overtaken request', () => {
    const slow = new Subject<ProjectMap>();
    const fresh = mapOf({ relations: [] });
    api.get.and.returnValues(slow, of(fresh));
    store.loadMap().subscribe();
    store.refreshMap();
    slow.next(mapOf());
    expect(store.map()).toEqual(fresh);
  });

  it('keeps an older answer when the newest request fails', () => {
    const slow = new Subject<ProjectMap>();
    api.get.and.returnValues(slow, throwError(() => new Error('down')));
    store.loadMap().subscribe();
    store.refreshMap();
    slow.next(mapOf());
    expect(store.map()).toEqual(mapOf());
  });

  it('gives the list the milestone tasks the map brings', () => {
    store.applyCreated(project('A', [milestone('m2', '2027-03-01', { taskIds: ['T9'] })]));
    loaded();
    expect(store.byId('A')!.milestones![0].taskIds).toEqual(['T1']);
  });

  it('does not bring a deleted project back with an answer already on its way', () => {
    const slow = new Subject<ProjectMap>();
    loaded();
    api.get.and.returnValues(slow, new Subject<ProjectMap>());
    store.refreshMap();
    store.delete('B').subscribe();
    slow.next(mapOf());
    expect(store.map()!.projects.map((p) => p.id)).toEqual(['A']);
  });

  it('takes a finished project off the map', () => {
    loaded();
    api.patch.and.returnValue(of({ ...project('A'), status: 'completed' } as Project));
    store.patch('A', { status: 'completed' }).subscribe();
    expect(store.map()!.projects.map((p) => p.id)).toEqual(['B']);
  });

  it('asks again when a change is saved while the map is on its way', () => {
    const slow = new Subject<ProjectMap>();
    const fresh = mapOf();
    api.get.and.returnValues(slow, of(fresh));
    api.post.and.returnValue(of(relation('r1', 'A', 'B')));
    store.loadMap().subscribe();
    store.addRelation({ from: 'A', to: 'B', type: 'affects', note: 'n' }).subscribe();
    slow.next(mapOf({ relations: [] }));
    expect(api.get).toHaveBeenCalledTimes(2);
    expect(store.map()).toEqual(fresh);
  });

  it('keeps known milestone tasks when an event comes without them', () => {
    store.applyCreated(project('A', [milestone('m2', '2027-03-01', { taskIds: ['T1'], hiddenTasks: 1 })]));
    store.applyUpdated(project('A', [milestone('m1', '2027-02-01'), milestone('m2', '2027-04-01')]));
    const [m1, m2] = store.byId('A')!.milestones!;
    expect(m1.taskIds).toBeUndefined();
    expect(m2).toEqual(milestone('m2', '2027-04-01', { taskIds: ['T1'], hiddenTasks: 1 }));
  });

  it('puts a saved milestone in place by date, in the list and on the map', () => {
    loaded();
    store.applyCreated(project('A', [milestone('m2', '2027-03-01')]));
    api.post.and.returnValue(of(milestone('m1', '2027-02-01')));
    store.addMilestone('A', { title: 'm1', date: '2027-02-01' }).subscribe();
    expect(api.post).toHaveBeenCalledWith('/projects/A/milestones', { title: 'm1', date: '2027-02-01' });
    expect(store.byId('A')!.milestones!.map((m) => m.id)).toEqual(['m1', 'm2']);
    expect(store.map()!.projects[0].milestones!.map((m) => m.id)).toEqual(['m1', 'm2']);
  });

  it('takes a deleted milestone off the relations', () => {
    loaded();
    store.deleteMilestone('A', 'm2').subscribe();
    expect(store.map()!.projects[0].milestones).toEqual([]);
    expect(store.map()!.relations[0].fromMilestoneId).toBeUndefined();
  });

  it('applies relation and decision changes to the map', () => {
    loaded();
    api.patch.and.returnValue(of(relation('r1', 'A', 'B', { note: 'new' })));
    store.patchRelation('r1', { note: 'new' }).subscribe();
    expect(store.map()!.relations.map((r) => r.note)).toEqual(['new']);
    store.deleteRelation('r1').subscribe();
    expect(store.map()!.relations).toEqual([]);

    api.post.and.returnValue(of(decision('d3', '2027-01-03', ['A'])));
    store.addDecision({ title: 'd3', date: '2027-01-03', projectIds: ['A'] }).subscribe();
    expect(store.map()!.decisions.map((d) => d.id)).toEqual(['d3', 'd1', 'd2']);
    store.deleteDecision('d2').subscribe();
    expect(store.map()!.decisions.map((d) => [d.id, d.status, d.supersededBy])).toEqual([['d3', 'active', undefined], ['d1', 'active', undefined]]);
  });

  it('keeps the summary when a project is patched', () => {
    loaded();
    api.patch.and.returnValue(of({ ...project('A'), mode: 'paused' } as Project));
    store.patch('A', { mode: 'paused' }).subscribe();
    const a = store.map()!.projects[0];
    expect([a.mode, a.summary.total]).toEqual(['paused', 1]);
  });

  it('drops a project closed to the reader before the new map arrives', () => {
    loaded();
    api.get.and.returnValue(new Subject<ProjectMap>());
    store.applyDeleted('B');
    expect(store.map()!.projects.map((p) => p.id)).toEqual(['A']);
    expect(store.map()!.relations).toEqual([]);
    expect(store.map()!.decisions.map((d) => d.id)).toEqual(['d2']);
    expect(api.get).toHaveBeenCalledOnceWith('/projects/map');
  });
});
