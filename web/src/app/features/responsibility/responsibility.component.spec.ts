import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { Subject, of, throwError } from 'rxjs';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ApiService } from '../../core/api.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { CatalogNode } from '../../state/process-catalog.store';
import { MatrixRow } from '../../state/resp-matrix.store';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';
import { DocumentsStore } from '../../state/documents.store';
import { ResponsibilityComponent } from './responsibility.component';

describe('Responsibility map', () => {
  const node = (id: string, kind: CatalogNode['kind'], name: string, parentId?: string): CatalogNode => ({
    id, kind, name, parentId, owner: { raw: 'Manager' }, order: 0, source: 'manual', createdAt: '', updatedAt: '',
  });
  const process = node('p', 'process', 'Payments', 'm');
  const nodes = [node('m', 'macro', 'Finance'), process, node('s', 'subprocess', 'Review', 'p'),
    node('u', 'process', 'Unassigned')];
  const row: MatrixRow = {
    id: 'a', processId: 'p', processName: 'Payments', subprocessId: 's', subprocessName: 'Review',
    task: 'Check invoice', position: { raw: 'Manager' }, order: 1, source: 'manual', createdAt: '', updatedAt: '',
  };
  const rows = [row, { ...row, id: 'b', task: 'Check  invoice', position: { unitId: 'other' } },
    { ...row, id: 'c', processName: 'Refunds' }, { ...row, id: 'd', processName: 'Refunds' }];
  let page: ResponsibilityComponent;
  let api: jasmine.SpyObj<ApiService>;

  beforeEach(() => {
    api = jasmine.createSpyObj('api', ['get', 'patch', 'post']);
    api.get.and.returnValues(of({ nodes }), of({ rows }), of({ rows }));
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        { provide: ApiService, useValue: api },
        { provide: TranslationService, useValue: { lang: () => 'en' } },
        { provide: OrgStore, useValue: { units: () => [] } },
        { provide: SessionStore, useValue: { isMatrixEditor: () => true } },
        { provide: DocumentsStore, useValue: {} },
        { provide: ToastService, useValue: { success: jasmine.createSpy() } },
      ],
    });
    page = TestBed.createComponent(ResponsibilityComponent).componentInstance;
    page.catalog.ensureLoaded();
    page.matrix.ensureLoaded();
  });

  it('renames without sending the stale owner and prevents a second save', () => {
    const saved = new Subject<CatalogNode>();
    api.patch.and.returnValue(saved);
    page.openTableRename(process);
    page.nodeName.set('Transfers');
    page.saveTableNode();
    page.saveTableNode();
    page.openTableRename(nodes[0]);
    expect(page.tableModal()?.node).toBe(process);
    expect(api.patch).toHaveBeenCalledOnceWith('/responsibility/catalog/p', { name: 'Transfers' });
    saved.next({ ...process, name: 'Transfers' });
    expect(page.tableModal()).toBeNull();
    expect(page.saving()).toBeFalse();
  });

  it('sends only changed links when detaching the last parent', () => {
    api.patch.and.returnValue(of({ ...process, parentId: undefined }));
    page.openEdit(process);
    page.toggleNodeParent('m');
    page.saveNode();
    expect(api.patch).toHaveBeenCalledOnceWith('/responsibility/catalog/p', { parentIds: [] });
  });

  it('does not replace links when changing a position', () => {
    api.patch.and.returnValue(of(process));
    page.openEdit(process);
    page.nodeOwnerUnit.set('finance');
    page.saveNode();
    expect(api.patch).toHaveBeenCalledOnceWith('/responsibility/catalog/p',
      { owner: { raw: 'Manager', unitId: 'finance' } });
  });

  it('finds subprocesses, filters unattached nodes and preserves normal expansion', () => {
    page.setQuery('review');
    expect(page.visibleCatalogMacros().map(m => m.id)).toEqual(['m']);
    expect(page.filterCatalogProcesses('m')).toEqual([process]);
    expect(page.unattachedNodes()).toEqual([]);
    expect(page.isOpen('m')).toBeTrue();
    page.toggle('m');
    expect(page.isOpen('m')).toBeFalse();
    page.setQuery('manager');
    expect(page.isOpen('m')).toBeTrue();
    expect(page.tableNodes().length).toBe(4);
    page.setQuery('');
    expect(page.isOpen('m')).toBeFalse();
  });

  it('compares the exact duplicate group and restores the filtered results', () => {
    page.matrix.filterPositionUnit.set('other');
    page.setQuery('invoice');
    expect(page.visibleRows().map(r => r.id)).toEqual(['b']);
    page.showDuplicatesOf(rows[1]);
    expect(page.visibleRows().map(r => r.id)).toEqual(['a', 'b']);
    page.duplicateGroup.set(null);
    expect(page.visibleRows().map(r => r.id)).toEqual(['b']);
    expect(page.query()).toBe('invoice');
  });

  it('rejects a missing subprocess before starting the save', () => {
    page.openRowModal(null);
    page.addCreateProcess('p');
    page.rowTask.set('Verify');
    page.saveRow();
    expect(page.rowSaveTried()).toBeTrue();
    expect(page.saving()).toBeFalse();
    expect(api.post).not.toHaveBeenCalled();
  });

  it('retries both failed refreshes without dropping cached rows', () => {
    api.get.and.returnValue(throwError(() => new Error()));
    page.catalog.reload();
    page.matrix.reload();
    expect(page.matrix.rows().length).toBe(4);
    expect(page.catalog.error()).toBeTruthy();
    api.get.and.returnValue(of({ nodes: [], rows: [] }));
    page.retryFailed();
    expect(page.catalog.error()).toBeNull();
    expect(page.matrix.error()).toBeNull();
    expect(page.matrix.rows()).toEqual([]);
  });
});
