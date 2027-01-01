import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { ConfirmService } from '../../../ui';
import { GraphStore } from '../../state/graph.store';
import { GraphComponent } from './graph.component';
import { GraphDrawerComponent } from './graph-drawer.component';

describe('Knowledge graph explorer', () => {
  let http: HttpTestingController;
  let store: GraphStore;
  const ask = jasmine.createSpy().and.resolveTo(false);
  const request = (path: string, method = 'GET') =>
    http.expectOne(r => r.method === method && r.url.endsWith('/graph/' + path));
  const node = (key: string, status = 'initial') => ({
    kind: 'document',
    card: { key, name: key, meta: { status }, completeness: { shown: 0, total: 0 } },
    neighborhood: { center: key, nodes: [{ key, kind: 'document', name: key, depth: 0 }], edges: [] },
  });
  const failure = { status: 503, statusText: 'Unavailable' };

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting(),
        { provide: ConfirmService, useValue: { ask } }],
    });
    http = TestBed.inject(HttpTestingController);
    store = TestBed.inject(GraphStore);
  });
  afterEach(() => http.verify());

  function drawer() {
    store.loadNode('A').subscribe();
    request('node/A').flush(node('A'));
    const fixture = TestBed.createComponent(GraphDrawerComponent);
    const setNode = (key: string, status = 'initial') => {
      const current = node(key, status);
      fixture.componentRef.setInput('nodeKey', key);
      fixture.componentRef.setInput('card', current.card);
      fixture.componentRef.setInput('kind', current.kind);
      fixture.componentRef.setInput('editor', true);
      fixture.detectChanges();
    };
    setNode('A');
    return { fixture, view: fixture.componentInstance, setNode };
  }

  function tabs(): void {
    request('edges').flush({ edges: [] });
    request('defects').flush({ defects: [] });
    request('history').flush({ history: [] });
  }

  it('cancels the previous node and rejects a mismatched document card', () => {
    store.loadNode('A').subscribe();
    const first = request('node/A');
    store.loadNode('B').subscribe({ error: () => {} });
    expect(first.cancelled).toBeTrue();
    request('node/B').flush({ ...node('B'), card: node('A').card });
    expect(store.card()).toBeNull();
    expect(store.error()).toBe('load_failed');
    store.reloadNode();
    request('node/B').flush(node('B'));
    expect(store.card()?.key).toBe('B');
  });

  it('keeps the previous draft read-only if the same alias starts resolving to another node', () => {
    store.loadNode('alias').subscribe();
    request('node/alias').flush(node('A'));
    store.reloadNode();
    request('node/alias').flush(node('B'));
    expect(store.card()?.key).toBe('A');
    expect(store.error()).toBe('load_failed');
  });

  it('settles cached groupings and cancels reads before invalidation', () => {
    store.loadMap('process');
    request('map').flush({ by: 'process' });
    store.loadMap('org');
    const obsolete = request('map');
    store.loadMap('process');
    expect(obsolete.cancelled).toBeTrue();
    expect(store.mapLoading()).toBeFalse();
    store.loadMap('direction');
    const stale = request('map');
    store.invalidate();
    expect(stale.cancelled).toBeTrue();
    request('map').flush({ by: 'direction', version: '2' });
    expect(store.map()?.version).toBe('2');
  });

  it('repeats a typed search for a new kind and cancels dismissed results', fakeAsync(() => {
    const view = TestBed.createComponent(GraphComponent).componentInstance;
    view['onQuery']('inventory');
    tick(260);
    request('search').flush({ list: [] });
    view['setType']('document');
    tick(260);
    const result = request('search');
    expect(result.request.params.get('type')).toBe('document');
    view['clearSearch']();
    expect(result.cancelled).toBeTrue();
    view['search']();
    tick(260);
    request('search').flush({ error: 'E-UNAVAILABLE', list: [] });
    expect(view['searchState']()).toBe('failed');
  }));

  it('cancels a map card when a different node is selected', () => {
    const view = TestBed.createComponent(GraphComponent).componentInstance;
    view['onMapPick']('A');
    view['openCard']('A');
    const card = request('node/A');
    view['onMapPick']('B');
    expect(card.cancelled).toBeTrue();
    expect(view['drawerOpen']()).toBeFalse();
  });

  it('clears paths when hiding links and distinguishes no classes from all', () => {
    const view = TestBed.createComponent(GraphComponent).componentInstance;
    view['path'].set({ nodes: [0, 1], rels: ['reg'], classes: ['describes'] });
    for (const cls of [...view['classes']()]) view['toggleClass'](cls);
    expect(view['path']()).toBeNull();
    expect(view['classParam']()).toBe('none');
  });

  it('clears rows and pending reads on node change, retrying just the failed tab', () => {
    const { view, setNode } = drawer();
    request('edges').flush({ edges: [{ id: 'one', from: { key: 'A' }, to: { key: 'B' } }] });
    const old = request('defects');
    request('history').flush({ history: [] });
    setNode('B');
    expect(view['edges']()).toEqual([]);
    expect(old.cancelled).toBeTrue();
    request('edges').flush({}, failure);
    request('defects').flush({});
    request('history').flush({});
    expect(view['edgesRead'].state()).toBe('failed');
    view['edgesRead'].retry();
    request('edges').flush({ edges: [] });
    expect(view['edgesRead'].state()).toBe('ready');
  });

  it('clears obsolete picks and ignores superseded lookup responses', () => {
    const { view } = drawer();
    tabs();
    view['searchTarget']('draft');
    const first = request('search');
    view['searchTarget']('current');
    expect(first.cancelled).toBeTrue();
    request('search').flush({ list: [{ key: 'T1', type: 'task', name: 'Current' }] });
    view['edgeForm'].target = 'T1';
    view['setRelation']('req');
    expect(view['edgeForm'].target).toBe('');
    expect(view['targetOptions']()).toEqual([]);
    view['addEdge']();
    view['ownerPick'].set('PS:1');
    view['searchOwner']('');
    expect(view['ownerPick']()).toBe('');
    view['saveOwner']();
  });

  it('retries owner lookups and never saves an owner left over from an older search', () => {
    const { view } = drawer();
    tabs();
    view['searchOwner']('lead');
    request('search').flush({ error: 'E-UNAVAILABLE' });
    expect(view['ownerRead'].state()).toBe('failed');
    view['ownerRead'].retry();
    request('search').flush({ list: [{ key: 'PS:1', name: 'Lead', type: 'position' }] });
    expect(view['ownerOptions']().length).toBe(1);
    view['ownerPick'].set('PS:1');
    view['searchOwner']('ops');
    expect(view['ownerPick']()).toBe('');
    view['saveOwner']();
    request('search').flush({ error: 'E-NOT-FOUND' });
    expect(view['ownerRead'].state()).toBe('ready');
  });

  it('preserves independent edits after a conflicting refresh and asks before leaving', async () => {
    const { view, setNode } = drawer();
    tabs();
    view['editField']('docStatus', 'mine');
    view['editField']('docType', 'instr');
    setNode('A', 'remote');
    expect(view['docForm'].docStatus).toBe('mine');
    expect(view['conflict']()).toBeTrue();
    expect(await view.canLeave()).toBeFalse();
    view['resetConflict']();
    expect(view['docForm'].docStatus).toBe('remote');
    expect(view['docForm'].docType).toBe('instr');
  });

  it('serializes saves, sends only edits, and reloads without a socket event', () => {
    const { view, fixture } = drawer();
    tabs();
    view['editField']('docStatus', 'new');
    view['saveDocFields']();
    view['saveDocFields']();
    expect(view.canLeave()).toBeFalse();
    const write = request('node/A', 'PATCH');
    expect(write.request.body).toEqual({ docStatus: 'new' });
    write.flush({});
    request('node/A').flush(node('A', 'new'));
    fixture.detectChanges();
    tabs();
    expect(view.canLeave()).toBeTrue();
  });
});
