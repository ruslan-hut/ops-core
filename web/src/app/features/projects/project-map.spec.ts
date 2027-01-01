import { signal } from '@angular/core';
import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';
import { TranslationService } from '../../core/i18n/translation.service';
import { Project, ProjectMap } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { MapConflictsComponent } from './map-conflicts';
import { calendarDays, groupProjects, relatedProjects } from './map-rows';
import { ProjectMapComponent } from './project-map';

const email = 'reader@example.com';
function project(id: string, fields: Partial<Project> = {}): ProjectMap['projects'][number] {
  return {
    id, name: id, kind: 'product', status: 'active', createdBy: email, createdAt: '', updatedAt: '',
    summary: { total: 0, done: 0, archived: 0, overdue: 0, blocked: 0, completionPct: 0 }, ...fields,
  };
}

describe('Project map', () => {
  const product = project('root', { direction: 'Design' });
  const child = project('child', { kind: 'initiative', parentId: 'root', mode: 'focus',
    participants: [{ email: email.toUpperCase(), name: 'Reader' }] });

  it('inherits before filtering and puts quiet projects and unnamed groups last', () => {
    const rows = [project('other'), product, project('end', { direction: 'Design', mode: 'retiring' }),
      child, project('break', { direction: 'Design', mode: 'paused' })];
    const groups = groupProjects(rows, '', '', false, email);
    expect(groups.map(g => g.name)).toEqual(['Design', '']);
    expect(groups[0].rows.map(p => p.id)).toEqual(['child', 'root', 'break', 'end']);
    expect(groupProjects(rows, 'Design', 'focus', true, email)[0].rows).toEqual([child]);
    expect(groupProjects(rows, '', 'normal', true, email)).toEqual([]);
  });

  it('keeps both directions of a relation with the reason', () => {
    const relation = { id: 'r', from: 'a', to: 'b', note: 'Shared launch', type: 'affects' as const,
      createdBy: email, createdAt: '', updatedAt: '' };
    expect(relatedProjects([relation], 'a')).toEqual([{ ...relation, other: 'b' }]);
    expect(relatedProjects([relation], 'b')[0].other).toBe('a');
    expect(relatedProjects([relation], 'c')).toEqual([]);
  });

  it('starts on Monday and crosses the year boundary', () => {
    const days = calendarDays(new Date(2027, 0, 3), 0);
    expect(days[0]).toBe('2026-12-28');
    expect(days[27]).toBe('2027-01-24');
  });

  function setup(params = {}, fail = false) {
    const map = signal<ProjectMap>({ projects: [], decisions: [], relations: [] });
    const loadMap = jasmine.createSpy().and.callFake(() => {
      if (!fail) return of(map());
      fail = false;
      return throwError(() => new Error('offline'));
    });
    const loadConflicts = jasmine.createSpy().and.returnValue(of({ generatedAt: '', items: [
      { severity: 'high', kind: 'milestone_late_task', projectIds: ['child'] },
      { severity: 'low', kind: 'plan_gap', projectIds: ['root'], missing: ['milestone'] },
    ] }));
    TestBed.configureTestingModule({
      imports: [ProjectMapComponent, TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        { provide: ProjectsStore, useValue: { map, loadMap, loadConflicts } },
        { provide: TasksStore, useValue: { byId: () => undefined, tasks: () => [{}], loading: () => false } },
        { provide: SessionStore, useValue: { user: () => ({ email }) } },
        { provide: TranslationService, useValue: { lang: () => 'en', t: (key: string) => key } },
      ],
    });
    const navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
    spyOnProperty(TestBed.inject(ActivatedRoute).snapshot, 'queryParamMap').and.returnValue(convertToParamMap(params));
    const fixture = TestBed.createComponent(ProjectMapComponent);
    fixture.detectChanges();
    return { fixture, map, navigate, loadConflicts, el: fixture.nativeElement as HTMLElement };
  }

  it('reads the URL, filters inherited directions and clears the URL on reset', () => {
    const { fixture, map, navigate, el } = setup({ direction: 'Design', mode: 'focus', mine: '1' });
    map.update(m => ({ ...m, projects: [product, child] }));
    fixture.detectChanges();
    expect(el.querySelectorAll('.project').length).toBe(1);
    expect(el.querySelector('.project')?.textContent).toContain('child');
    fixture.componentInstance['reset']();
    fixture.detectChanges();
    expect(navigate).toHaveBeenCalledWith([], jasmine.objectContaining({
      queryParams: { direction: null, mode: null, mine: null },
    }));
  });

  it('retries a failure, distinguishes empty data from an empty filter result', () => {
    const { fixture, map, el } = setup({}, true);
    expect(el.querySelector('[role=alert]')?.textContent).toContain('projects.map.error');
    el.querySelector<HTMLButtonElement>('[role=alert] button')!.click();
    fixture.detectChanges();
    expect(el.textContent).toContain('projects.map.empty');
    map.update(m => ({ ...m, projects: [product] }));
    fixture.componentInstance['apply']({ mode: 'paused' });
    fixture.detectChanges();
    expect(el.textContent).toContain('projects.map.noMatch');
  });

  it('renders 50 projects and 150 keyboard links, including coincident dates', () => {
    const { fixture, map, el } = setup();
    const date = calendarDays(new Date(), 0)[3];
    map.update(m => ({ ...m, projects: Array.from({ length: 50 }, (_, i) => project('p' + i, {
      direction: 'Group ' + i % 5,
      milestones: Array.from({ length: 3 }, (_, j) => ({ id: i + '-' + j, date, title: 'Release ' + j })),
    })) }));
    fixture.detectChanges();
    expect(el.querySelectorAll('.project').length).toBe(50);
    expect(el.querySelectorAll('a.point[aria-label]').length).toBe(150);
    expect(el.querySelectorAll('.agenda a').length).toBe(150);
  });

  it('reads conflicts after the map, narrows them by the filters and survives a failure', fakeAsync(() => {
    const { fixture, map, loadConflicts, el } = setup();
    map.update(m => ({ ...m, projects: [product, child] }));
    fixture.detectChanges();
    tick(300);
    fixture.detectChanges();
    expect(el.querySelectorAll('op-map-conflicts li').length).toBe(2);
    fixture.componentInstance['apply']({ mode: 'focus' });
    fixture.detectChanges();
    expect(el.querySelectorAll('op-map-conflicts li').length).toBe(1);
    loadConflicts.and.returnValue(throwError(() => new Error('offline')));
    map.update(m => ({ ...m }));
    fixture.detectChanges();
    tick(300);
    fixture.detectChanges();
    expect(el.querySelector('[role=alert]')?.textContent).toContain('projects.map.conflictsError');
    expect(el.querySelectorAll('.project').length).toBe(1);
    fixture.destroy();
  }));

  it('orders conflicts by severity and names a task it has no title for by its short reference', () => {
    TestBed.configureTestingModule({ imports: [MapConflictsComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), { provide: TasksStore, useValue: { byId: () => undefined, tasks: () => [{}], loading: () => false } }] });
    const fixture = TestBed.createComponent(MapConflictsComponent);
    fixture.componentRef.setInput('map', { projects: [], decisions: [], relations: [] });
    fixture.componentRef.setInput('response', { generatedAt: '', items: [
      { severity: 'low', kind: 'plan_gap', projectIds: [] },
      { severity: 'high', kind: 'milestone_late_task', projectIds: [], taskIds: ['T1234abcd-0000-0000-0000-000000000000'] },
    ] });
    fixture.detectChanges();
    const first = (fixture.nativeElement as HTMLElement).querySelector('li')!;
    expect(first.textContent).toContain('projects.map.high');
    expect(first.querySelector('a')?.textContent).toBe('T1234abcd');
  });
});
