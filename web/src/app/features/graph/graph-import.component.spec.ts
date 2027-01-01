import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { GraphImportComponent } from './graph-import.component';
import { GraphPlan } from '../../shared/models';
import { ConfirmService } from '../../../ui/primitives/confirm.service';

const plan: GraphPlan = {
  sessionId: 's1',
  passport: { v: '1', built: 'b', srcSum: '', contract: 'c', builder: 'x', scope: 'all' } as GraphPlan['passport'],
  kinds: {},
  consistency: [],
  unmatched: [],
  remembered: [{ kind: 'position', raw: 'CPO', id: 'U-1', source: 'saved' }],
  sheetDuplicates: [
    { rowId: 'RR1', task: 't1', process: 'P', subprocess: 'old', graphId: 'T0001', graphSubprocess: 'new' },
    { rowId: 'RR2', task: 't2', process: 'P', subprocess: '', graphId: 'T0002', graphSubprocess: 'new' },
  ],
  emptySubprocesses: [
    { processId: 'PC1', processName: 'P', subprocessId: 'PS1', subprocessName: 'sheet', inFile: false },
    { processId: 'PC1', processName: 'P', subprocessId: 'PS2', subprocessName: 'build', inFile: true },
  ],
};

describe('GraphImportComponent', () => {
  async function setup() {
    await TestBed.configureTestingModule({
      imports: [GraphImportComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    }).compileComponents();
    const http = TestBed.inject(HttpTestingController);
    const confirm = spyOn(TestBed.inject(ConfirmService), 'ask').and.resolveTo(true);
    const fixture = TestBed.createComponent(GraphImportComponent);
    fixture.detectChanges();
    http.match(() => true).forEach((r) => r.flush(null, { status: 404, statusText: 'nf' }));

    const cmp = fixture.componentInstance as unknown as {
      preview(source: 'drive'): Promise<void>;
      replan(): void;
      mode: { set(mode: string): void; (): string };
      kindFilter: { set(kind: string): void; (): string };
      setDecision(key: string, value: string): void;
      overwrite(): Set<string>;
      dropRows(): Set<string>;
      detach(): Set<string>;
      corrections(): object;
      page: { set(n: number): void };
      items(): { key: string }[];
      plan(): GraphPlan | null;
      dropAll(on: boolean): void;
      detachAll(on: boolean): void;
      setCorrection(kind: 'positions' | 'employees', raw: string, value: string, remembered?: boolean): void;
      commit(): Promise<void>;
    };
    const preview = () => http.expectOne(r => r.url.endsWith('/graph/import/preview'));
    await cmp.preview('drive');
    return { http, fixture, cmp, preview, confirm };
  }

  it('reviews matches before committing cleanup and a forgotten match', async () => {
    const { cmp, fixture, http, preview, confirm } = await setup();
    preview().flush(plan);
    fixture.detectChanges();

    const el: HTMLElement = fixture.nativeElement;
    expect(el.textContent).toContain('t1');
    expect(el.textContent).toContain('build');
    // Only the subprocess the build does not place there gets a checkbox.
    expect(el.querySelectorAll('.gi__check input').length).toBe(3);

    cmp.dropAll(true);
    cmp.detachAll(true);
    cmp.setCorrection('positions', 'CPO', '', true);
    await cmp.commit();

    http.expectNone(r => r.url.endsWith('/graph/import/commit'));
    cmp.replan();
    preview().flush({ ...plan, remembered: [] });
    fixture.detectChanges();
    expect(el.textContent).toContain('CPO');
    await cmp.commit();
    expect(confirm).toHaveBeenCalled();
    const req = http.match((r) => r.url.endsWith('/graph/import/commit'));
    expect(req.length).toBe(1);
    expect(req[0].request.body.dropRows).toEqual(['RR1', 'RR2']);
    expect(req[0].request.body.detach).toEqual([{ process: 'PC1', subprocess: 'PS1' }]);
    expect(req[0].request.body.corrections.positions).toEqual({ CPO: '' });
  });
  it('clears destructive choices and invalidates a failed replacement preview', async () => {
    const { cmp, preview, confirm } = await setup();
    preview().flush(plan);
    cmp.mode.set('replace');
    cmp.dropAll(true);
    cmp.detachAll(true);
    cmp.setCorrection('positions', 'CPO', '', true);
    confirm.and.resolveTo(false);
    await cmp.preview('drive');
    expect(cmp.plan()?.sessionId).toBe('s1');
    confirm.and.resolveTo(true);
    await cmp.preview('drive');
    expect(cmp.plan()).toBeNull();
    preview().flush({}, { status: 503, statusText: 'Unavailable' });
    expect(cmp.plan()).toBeNull();
    await cmp.preview('drive');
    preview().flush({ ...plan, sessionId: 's2' });
    expect(cmp.mode()).toBe('merge');
    expect(cmp.dropRows().size + cmp.detach().size).toBe(0);
    expect(cmp.corrections()).toEqual({});
  });

  it('reaches late conflicts and retains only identical reviewed decisions', async () => {
    const { cmp, preview } = await setup();
    const items = Array.from({ length: 801 }, (_, i) => ({ state: 'conflict' as const, key: 'D' + i, name: 'Test ' + i }));
    const document = { items, conflicts: 801, linked: 0, missing: 0, new: 0, changed: 0, unchanged: 0 };
    preview().flush({ ...plan, kinds: { document } });
    cmp.page.set(16);
    expect(cmp.items()[0].key).toBe('D800');
    cmp.setDecision('D800', 'file');
    cmp.setDecision('D0', 'file');
    cmp.kindFilter.set('task');
    cmp.replan();
    preview().flush({ ...plan, kinds: { document: { ...document, items: [{ ...items[0], name: 'Changed' }, ...items.slice(1)] } } });
    expect([...cmp.overwrite()]).toEqual(['D800']);
    expect(cmp.kindFilter()).toBe('all');
    cmp.replan();
    preview().flush({ code: 'session_expired' }, { status: 404, statusText: 'Expired' });
    expect(cmp.plan()).toBeNull();
  });
});
