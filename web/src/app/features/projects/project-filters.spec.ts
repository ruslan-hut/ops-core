import { Component, inject, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { TranslateModule } from '@ngx-translate/core';
import { of } from 'rxjs';
import { DsFilterChange, manyParam } from '../../../ui/toolbar-filters';
import { bindQueryParams } from '../../core/list-query';
import { TranslationService } from '../../core/i18n/translation.service';
import { Project, ProjectMap } from '../../shared/models';
import { DocumentsStore } from '../../state/documents.store';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { PermissionService } from '../../core/permissions.service';
import { MaterialsComponent } from './materials.component';
import { ProjectFilters, projectFilterBindings } from './project-filters';
import { ProjectToolbar } from './project-toolbar';

const me = 'me@example.com';
function project(id: string, fields: Partial<Project> = {}): Project {
  return { id, name: id, kind: 'product', status: 'active', createdBy: me, createdAt: '', updatedAt: '', ...fields };
}

@Component({ template: '<op-project-toolbar />', imports: [ProjectToolbar] })
class View {
  constructor() { bindQueryParams(projectFilterBindings(inject(ProjectFilters))); }
}
@Component({ selector: 'op-other-view', template: '<op-project-toolbar />', imports: [ProjectToolbar] })
class OtherView {
  constructor() { bindQueryParams(projectFilterBindings(inject(ProjectFilters))); }
}

describe('Project filters', () => {
  const docs = [
    { id: 'd1', title: 'Brief', projectIds: ['shop'], updatedAt: '3', category: '' },
    { id: 'd2', title: 'Plan', projectIds: ['stock'], updatedAt: '2', category: 'spec' },
    { id: 'd3', title: 'Old notes', projectIds: ['done'], updatedAt: '1', category: '' },
    { id: 'd4', title: 'Elsewhere', projectIds: ['unseen'], updatedAt: '0', category: '' },
  ];
  beforeEach(() => {
    for (const key of ['projects.scope', 'projects.kind', 'projects.showInactive']) localStorage.removeItem(key);
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter([{ path: 'a', component: View }, { path: 'b', component: OtherView }]),
        { provide: ProjectsStore, useValue: { map: signal<ProjectMap | null>(null), load: () => of([]),
          byId: () => undefined, projects: signal([
            project('shop', { direction: 'Sales', ownerUnitId: 'U1', responsible: [{ email: me.toUpperCase(), name: 'Me' }] }),
            project('checkout', { kind: 'initiative', parentId: 'shop', mode: 'focus' }),
            project('stock', { department: 'Store, main', tags: ['cells'] }),
            project('done', { status: 'completed' }),
          ]) } },
        { provide: SessionStore, useValue: { user: () => ({ email: me }) } },
        { provide: OrgStore, useValue: { units: () => [], nameOf: (id: string) => 'Unit ' + id, ensureLoaded: () => of([]) } },
        { provide: TranslationService, useValue: { lang: () => 'en', t: (key: string) => key } },
        { provide: PermissionService, useValue: { isSystemAdmin: () => false, canEditProject: () => false } },
        { provide: DocumentsStore, useValue: { list: signal(docs), load: () => of([]), loading: () => false, error: () => false } },
      ],
    });
  });

  it('starts from the caller\'s own active projects and applies every axis', () => {
    const f = TestBed.inject(ProjectFilters);
    const ids = () => f.visible().map(p => p.id);
    expect(ids()).toEqual(['shop']);
    f.scope.set('all');
    expect(ids()).toEqual(['shop', 'checkout', 'stock']);
    expect(f.narrowed()).toBeFalse();
    f.direction.set('Sales');
    expect(ids()).toEqual(['shop', 'checkout']);
    f.mode.set('normal');
    expect(ids()).toEqual(['shop']);
    f.reset();
    f.units.set(['t:Store, main']);
    expect(ids()).toEqual(['stock']);
    f.reset();
    f.query.set('shop');
    expect(ids()).toEqual(['shop', 'checkout']);
    f.clear();
    f.setInactive(true);
    expect(ids()).toContain('done');
  });

  it('stays through a switch of views, in the panel and in the address', async () => {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl('/a?q=check', View);
    const toolbar = () => harness.fixture.nativeElement.querySelector('op-project-toolbar') as HTMLElement;
    const f = TestBed.inject(ProjectFilters);
    f.scope.set('all');
    f.mode.set('focus');
    await harness.fixture.whenStable();
    await harness.navigateByUrl('/b', OtherView);
    await harness.fixture.whenStable();
    expect(f.visible().map(p => p.id)).toEqual(['checkout']);
    expect(toolbar().querySelector<HTMLInputElement>('input')!.value).toBe('check');
    expect(toolbar().querySelectorAll('.ds-tb__chip').length).toBe(1);
    const query = TestBed.inject(Router).parseUrl(TestBed.inject(Router).url).queryParams;
    expect(query).toEqual({ q: 'check', scope: 'all', mode: 'focus' });
  });

  it('keeps a department with a comma in its name whole in the address', () => {
    const f = TestBed.inject(ProjectFilters);
    const unit = projectFilterBindings(f).find(b => b.key === 'unit')!;
    f.units.set(['u:U1', 't:Store, main']);
    const address = unit.get();
    f.units.set([]);
    unit.set(address);
    expect(f.units()).toEqual(['u:U1', 't:Store, main']);
  });

  it('passes a view its own filters and resets both', () => {
    const fixture = TestBed.createComponent(ProjectToolbar);
    const seen: DsFilterChange[] = [];
    let resets = 0;
    fixture.componentInstance.extraChange.subscribe(c => seen.push(c));
    fixture.componentInstance.extraReset.subscribe(() => resets++);
    fixture.componentRef.setInput('extra', [{ key: 'tag', kind: 'one', group: 'what', label: 'Tag', options: [], value: '' }]);
    fixture.detectChanges();
    const f = TestBed.inject(ProjectFilters);
    fixture.componentInstance['apply']({ unit: manyParam(['u:U1']) });
    fixture.componentInstance['apply']({ tag: 'x' });
    expect(f.units()).toEqual(['u:U1']);
    expect(seen).toEqual([{ tag: 'x' }]);
    fixture.componentInstance['reset']();
    expect([f.units().length, resets]).toEqual([0, 1]);
  });

  it('narrows the materials by their projects, unless one is picked by name', () => {
    const f = TestBed.inject(ProjectFilters);
    const fixture = TestBed.createComponent(MaterialsComponent);
    const rows = () => fixture.componentInstance['rows']().map(d => d.id);
    expect(rows()).toEqual(['d1']);
    f.scope.set('all');
    // A project the reader does not see can't be judged: shown while nothing is narrowed.
    expect(rows()).toEqual(['d1', 'd2', 'd4']);
    f.query.set('cells');
    expect(rows()).toEqual(['d2']);
    f.query.set('brief');
    expect(rows()).toEqual(['d1']);
    f.query.set('');
    f.scope.set('mine');
    f.materialProject.set('done');
    expect(rows()).toEqual(['d3']);
  });
});
