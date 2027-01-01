import { TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';
import { ModalComponent } from '../../../ui';
import { ApiService } from '../../core/api.service';
import { PermissionService } from '../../core/permissions.service';
import { Project, ProjectDecision, ProjectMap, ProjectRelation } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';
import { TasksStore } from '../../state/tasks.store';
import { ProjectPlan } from './project-plan';
import { planFields, planPayload } from './project-plan-fields';

describe('Project plan on a project card', () => {
  const point = { id: 'm', date: '2027-03-04', title: 'Release', taskIds: ['T1'], hiddenTasks: 2 };
  const a = { id: 'A', name: 'Atlas', status: 'active', milestones: [point] } as Project;
  const b = { id: 'B', name: 'Beacon', status: 'active' } as Project;
  const relation = { id: 'r', from: 'A', to: 'B', type: 'depends_on', note: 'Shared launch' } as ProjectRelation;
  const decision = { id: 'd', title: 'Launch', date: '2027-02-01', status: 'active', projectIds: ['A', 'B'] } as ProjectDecision;
  const data = { projects: [a, b], relations: [relation], decisions: [decision] } as ProjectMap;

  function setup(project = a, editable = true, failed = false) {
    const api = jasmine.createSpyObj<ApiService>('ApiService', ['get', 'patch', 'post', 'delete']);
    api.get.and.returnValue(failed ? throwError(() => new Error()) : of(data));
    api.patch.and.returnValue(throwError(() => new Error()));
    TestBed.configureTestingModule({
      imports: [ProjectPlan, TranslateModule.forRoot()],
      providers: [provideRouter([]), { provide: ApiService, useValue: api },
        { provide: TasksStore, useValue: { byId: () => undefined, tasks: () => [{}], loading: () => false } },
        { provide: PermissionService, useValue: { canEditProject: () => false } }],
    });
    const fixture = TestBed.createComponent(ProjectPlan);
    fixture.componentRef.setInput('project', project);
    fixture.componentRef.setInput('editable', editable);
    fixture.detectChanges();
    const plan = fixture.componentInstance;
    return { fixture, plan, api, store: TestBed.inject(ProjectsStore),
      milestones: plan.milestones(), relations: plan.relations(), decisions: plan.decisions() };
  }

  it('hides all changes from a reader', () => {
    const { fixture } = setup(a, false);
    expect(fixture.nativeElement.textContent).toContain('Shared launch');
    expect(fixture.nativeElement.querySelector('ds-button')).toBeNull();
  });

  it('describes the outgoing side', () => {
    const { relations } = setup();
    expect(relations.wording(relation)).toBe('projects.plan.out.depends_on');
    expect(relations.canChange('A')).toBeTrue();
  });

  it('describes the incoming side and requires edit rights on the source', () => {
    const { relations } = setup(b);
    expect(relations.wording(relation)).toBe('projects.plan.in.depends_on');
    expect(relations.canChange('A')).toBeFalse();
  });

  it('preserves milestone changes across map events and failed writes', () => {
    const { plan, milestones, store, api, fixture } = setup();
    milestones.edit(point);
    milestones.draft()!.title = 'Trial';
    store.refreshMap();
    fixture.detectChanges();
    expect(plan.dirty()).toBeTrue();
    milestones.save();
    expect(api.patch).toHaveBeenCalledWith('/projects/A/milestones/m', jasmine.objectContaining({ title: 'Trial', taskIds: ['T1'] }));
    expect(milestones.error()).toBeTruthy();
    expect(milestones.draft()?.title).toBe('Trial');
    expect(point.title).toBe('Release');
  });

  it('guards a valid edit against accidental closure', async () => {
    const { fixture, milestones } = setup();
    milestones.edit(point);
    fixture.detectChanges();
    await fixture.whenStable();
    const field = fixture.nativeElement.querySelector('op-project-milestones ds-input input') as HTMLInputElement;
    field.value = 'Changed';
    field.dispatchEvent(new Event('input', { bubbles: true }));
    fixture.detectChanges();
    const modal = fixture.debugElement.query(By.directive(ModalComponent)).componentInstance as ModalComponent;
    expect(modal.confirmClose).toBeTrue();
    modal.requestClose();
    expect(milestones.draft()?.title).toBe('Changed');
  });

  it('keeps the fixed pair out of the patch and retains the reason on conflict', () => {
    const { relations, api } = setup();
    relations.edit(relation);
    relations.draft()!.note = 'Needs release';
    api.patch.and.returnValue(throwError(() => ({ error: { code: 'relation_cycle' } })));
    relations.save();
    expect(api.patch.calls.mostRecent().args[1]).toEqual({
      note: 'Needs release', type: 'depends_on', fromMilestoneId: '', toMilestoneId: '',
    });
    expect(relations.error()).toBe('projects.plan.relation_cycle');
    expect(relations.draft()?.note).toBe('Needs release');
  });

  it('keeps decision edits on failure and closes after a successful retry', () => {
    const { decisions, api, plan } = setup();
    decisions.edit(decision);
    decisions.draft()!.text = 'New scope';
    decisions.save();
    expect(decisions.error()).toBeTruthy();
    expect(decisions.draft()?.text).toBe('New scope');
    api.patch.and.returnValue(of({ ...decision, text: 'New scope' }));
    decisions.save();
    expect(decisions.active()[0].text).toBe('New scope');
    expect(plan.dirty()).toBeFalse();
  });

  it('keeps milestones available when the map fails and retries the shared read', () => {
    const { fixture, plan, api } = setup(a, true, true);
    expect(fixture.nativeElement.textContent).toContain('Release');
    expect(fixture.nativeElement.querySelectorAll('[role=alert]').length).toBe(2);
    api.get.and.returnValue(of(data));
    plan.load();
    expect(plan.state()).toBe('ready');
  });

  it('only submits a retirement date while retiring', () => {
    const fields = planFields({ ...a, mode: 'retiring', retireOn: '2027-01-03T00:00:00Z' });
    expect(planPayload(fields).retireOn).toBe('2027-01-03');
    fields.mode = 'paused';
    expect(planPayload(fields).retireOn).toBeUndefined();
  });

  it('withdraws an open decision and link when access to the other project is lost', () => {
    const { decisions, relations, store, api } = setup();
    decisions.edit(decision);
    relations.edit(relation);
    api.get.and.returnValue(throwError(() => new Error()));
    store.applyDeleted('B');
    expect(decisions.draft()).toBeNull();
    expect(relations.draft()).toBeNull();
    expect(decisions.active()).toEqual([]);
    expect(relations.rows()).toEqual([]);
  });

  it('only sends the review flag and the completion stamp for quick actions', () => {
    const { decisions, milestones, api } = setup();
    decisions.review(decision);
    expect(api.patch).toHaveBeenCalledWith('/projects/decisions/d', { reviewed: true });
    milestones.toggle({ ...point, doneAt: point.date });
    expect(api.patch).toHaveBeenCalledWith('/projects/A/milestones/m', { doneAt: '' });
  });
});
