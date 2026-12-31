import { TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';
import { Subject, of, throwError } from 'rxjs';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ApiService } from '../../core/api.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { ProcessCatalogStore } from '../../state/process-catalog.store';
import { RespMatrixStore } from '../../state/resp-matrix.store';
import { OrgStore } from '../../state/org.store';
import { RespImportComponent } from './resp-import.component';
import { CatalogPreviewNode, SKIP_MATCH } from './resp-import.logic';

describe('Responsibility import', () => {
  let page: RespImportComponent;
  let api: jasmine.SpyObj<ApiService>;
  let ask: jasmine.Spy;
  const node = (key: number, raw = 'Owner'): CatalogPreviewNode => ({
    key, name: String(key), kind: 'macro', parentKey: -1, owner: { raw, confidence: 'none' },
  });
  const choose = (name: string) => page['onFile']({ target: { files: [new File([], name)] } } as unknown as Event);

  beforeEach(async () => {
    api = jasmine.createSpyObj('api', ['postForm', 'post']);
    api.postForm.and.returnValue(of({ nodes: [node(1), node(2), node(3, '')] }));
    ask = jasmine.createSpy().and.resolveTo(true);
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        { provide: ApiService, useValue: api },
        { provide: TranslationService, useValue: { lang: () => 'en' } },
        { provide: OrgStore, useValue: {} },
        { provide: ProcessCatalogStore, useValue: { reload: jasmine.createSpy() } },
        { provide: RespMatrixStore, useValue: { reload: jasmine.createSpy() } },
        { provide: ConfirmService, useValue: { ask } },
        { provide: ToastService, useValue: { success: jasmine.createSpy(), danger: jasmine.createSpy() } },
      ],
    });
    page = TestBed.createComponent(RespImportComponent).componentInstance;
    await choose('catalog.csv');
  });

  it('cancels the previous preview when changing entity', async () => {
    const reply = new Subject<unknown>();
    api.postForm.and.returnValue(reply);
    await page['runPreview']();
    await page['setEntity']('matrix');
    reply.next({ nodes: [node(1)] });
    expect(page['catalogPreview']()).toBeNull();
    expect(page['loading']()).toBeFalse();
    expect(reply.observed).toBeFalse();
  });

  it('never sends a preview under a new filename', async () => {
    await page['runPreview']();
    await choose('new.xlsx');
    await page['commit']();
    expect(api.post).not.toHaveBeenCalled();
    expect(page['selected']().size).toBe(0);
  });

  it('keeps edits on cancelled, failed and empty rechecks', async () => {
    await page['runPreview']();
    await page['correct'](1, 'owner', 0, SKIP_MATCH);
    ask.and.resolveTo(false);
    await page['runPreview']();
    expect(api.postForm).toHaveBeenCalledTimes(1);
    ask.and.resolveTo(true);
    api.postForm.and.returnValues(throwError(() => new Error()), of({ nodes: null }));
    await page['runPreview']();
    await page['runPreview']();
    expect(page['corrections']()['1:owner:0']).toBe(SKIP_MATCH);
    expect(page['selected']().size).toBe(3);
  });

  it('undoes propagation without losing direct edits', async () => {
    await page['runPreview']();
    await page['correct'](1, 'owner', 0, 'position');
    expect(page['attentionCount']()).toBe(0);
    page['undoBulk']();
    expect(page['corrections']()).toEqual({ '1:owner:0': 'position' });
    expect(page['attentionCount']()).toBe(1);
  });

  it('keeps unfiltered records selected and checks hidden dependencies', async () => {
    api.postForm.and.returnValue(of({ nodes: [node(1), { ...node(2, ''), parentKey: 1 }, node(3, '')] }));
    await page['runPreview']();
    page['setFilter']('attention');
    const input = document.createElement('input');
    const event = { target: input } as unknown as Event;
    ask.and.resolveTo(false);
    await page['toggleFiltered'](event);
    expect(input.checked).toBeTrue();
    expect(page['selected']().size).toBe(3);
    ask.and.resolveTo(true);
    await page['toggleFiltered'](event);
    expect([...page['selected']()]).toEqual([3]);
  });

  it('reaches records after 1500 without changing the commit scope', async () => {
    api.postForm.and.returnValue(of({ nodes: Array.from({ length: 1501 }, (_, i) => node(i)) }));
    await page['runPreview']();
    page['go'](page['pages']() - 1);
    expect(page['renderedCatalogNodes']()[0].key).toBe(1500);
    expect(page['selected']().size).toBe(1501);
  });

  it('locks the source until the final response and restores merge', async () => {
    const reply = new Subject<unknown>();
    api.post.and.returnValue(reply);
    await page['runPreview']();
    page['mode'].set('replace');
    await page['commit']();
    await page['runPreview']();
    await choose('other.csv');
    await page['setEntity']('matrix');
    await page['commit']();
    expect(api.post).toHaveBeenCalledTimes(1);
    expect(api.postForm).toHaveBeenCalledTimes(1);
    expect(page['file']()?.name).toBe('catalog.csv');
    expect(page['entity']()).toBe('catalog');
    reply.next({ inserted: 2, updated: 1, deleted: 0, keptGraphBacked: 1 });
    reply.complete();
    expect(page['mode']()).toBe('merge');
    expect(page['summary']()?.keptGraphBacked).toBe(1);
  });
});
