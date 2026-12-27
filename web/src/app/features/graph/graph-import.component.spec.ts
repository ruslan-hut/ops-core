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
  it('lists duplicates and empty subprocesses and commits the checks and a forgotten match', async () => {
    await TestBed.configureTestingModule({
      imports: [GraphImportComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    }).compileComponents();
    const http = TestBed.inject(HttpTestingController);
    spyOn(TestBed.inject(ConfirmService), 'ask').and.resolveTo(true);
    const fixture = TestBed.createComponent(GraphImportComponent);
    fixture.detectChanges();
    http.match(() => true).forEach((r) => r.flush(null, { status: 404, statusText: 'nf' }));

    const cmp = fixture.componentInstance as unknown as {
      previewDrive(): void;
      dropAll(on: boolean): void;
      detachAll(on: boolean): void;
      setCorrection(kind: 'positions' | 'employees', raw: string, value: string, remembered?: boolean): void;
      commit(): Promise<void>;
    };
    cmp.previewDrive();
    http.expectOne((r) => r.url.endsWith('/graph/import/preview')).flush(plan);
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

    const req = http.match((r) => r.url.endsWith('/graph/import/commit'));
    expect(req.length).toBe(1);
    expect(req[0].request.body.dropRows).toEqual(['RR1', 'RR2']);
    expect(req[0].request.body.detach).toEqual([{ process: 'PC1', subprocess: 'PS1' }]);
    expect(req[0].request.body.corrections.positions).toEqual({ CPO: '' });
  });
});
