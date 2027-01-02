import { Component, input, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';
import { PermissionService } from '../../core/permissions.service';
import { ProjectMap } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';
import { ProjectPanel } from './project-panel';
import { OPENS_IN_PANEL, ProjectLink } from './project-link';
import { ProjectPlan } from './project-plan';

@Component({ selector: 'op-project-plan', template: '' })
class PlanStub {
  readonly project = input<unknown>();
  readonly editable = input(false);
}

describe('Project panel', () => {
  const summary = { total: 4, done: 1, archived: 0, overdue: 2, blocked: 0, completionPct: 0 };
  const detail = { id: 'A', name: 'Atlas', kind: 'product', status: 'active', why: 'One place for orders', summary };

  function setup(inputs: Record<string, unknown> = {}) {
    const get = jasmine.createSpy().and.returnValue(of(detail));
    const tasksPage = jasmine.createSpy().and.returnValue(of({ items: [{ id: 'T1', title: 'Check the exchange', status: 'in_progress' }], total: 1 }));
    TestBed.configureTestingModule({
      imports: [ProjectPanel, TranslateModule.forRoot()],
      providers: [provideRouter([]), { provide: OPENS_IN_PANEL, useValue: 'project' },
        { provide: ProjectsStore, useValue: { map: signal<ProjectMap | null>(null), byId: () => undefined, get, tasksPage } },
        { provide: PermissionService, useValue: { canEditProject: () => false } }],
    });
    // The plan has tests of its own.
    TestBed.overrideComponent(ProjectPanel, { remove: { imports: [ProjectPlan] }, add: { imports: [PlanStub] } });
    const fixture = TestBed.createComponent(ProjectPanel);
    fixture.componentRef.setInput('projectId', 'A');
    for (const [name, value] of Object.entries(inputs)) fixture.componentRef.setInput(name, value);
    const closed = jasmine.createSpy();
    fixture.componentInstance.closed.subscribe(closed);
    fixture.detectChanges();
    return { fixture, get, tasksPage, closed, el: fixture.nativeElement as HTMLElement };
  }
  const escape = () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));

  it('shows the project with its open tasks as links that stay on the screen', () => {
    const { el } = setup();
    expect(el.querySelector('h2')?.textContent).toContain('Atlas');
    expect(el.textContent).toContain('One place for orders');
    expect(el.querySelector('.task a')?.getAttribute('href')).toBe('/?open=T1');
  });

  it('closes on Esc and on the scrim, not while a task covers it', () => {
    const { fixture, closed, el, get } = setup();
    escape();
    el.querySelector<HTMLElement>('.scrim')!.click();
    expect(closed).toHaveBeenCalledTimes(2);
    fixture.componentRef.setInput('covered', true);
    fixture.detectChanges();
    escape();
    expect(closed).toHaveBeenCalledTimes(2);
    fixture.componentRef.setInput('covered', false);
    fixture.detectChanges();
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('is part of the page when docked', () => {
    const { el } = setup({ docked: true });
    expect(el.querySelector('.scrim')).toBeNull();
    expect(el.querySelector('aside')?.getAttribute('role')).toBeNull();
  });

  it('offers to read again after a failure', () => {
    const { fixture, get, el } = setup();
    get.and.returnValue(throwError(() => new Error('offline')));
    fixture.componentInstance['load']();
    fixture.detectChanges();
    expect(el.querySelector('[role=alert]')?.textContent).toContain('projects.errors.detailFailed');
  });

  it('links to the pages from a screen without panels', () => {
    TestBed.configureTestingModule({ imports: [ProjectLink], providers: [provideRouter([])] });
    const fixture = TestBed.createComponent(ProjectLink);
    fixture.componentRef.setInput('project', 'A');
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('a').getAttribute('href')).toBe('/projects/A');
    fixture.componentRef.setInput('project', undefined);
    fixture.componentRef.setInput('task', 'T1');
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('a').getAttribute('href')).toBe('/work/list?open=T1');
  });
});
