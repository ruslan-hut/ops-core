import { TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import { ApiService } from '../core/api.service';
import { MatrixRow, RespMatrixStore, parseLinkEntry, rowUnlinked, rowVacant } from './resp-matrix.store';

describe('parseLinkEntry', () => {
  it('splits markdown-style imported entries into label + url', () => {
    expect(parseLinkEntry('[Форма Заявки](https://docs.google.com/forms/d/x)')).toEqual({
      label: 'Форма Заявки',
      url: 'https://docs.google.com/forms/d/x',
    });
  });

  it('treats a bare URL as its own label', () => {
    expect(parseLinkEntry('https://a.example/x')).toEqual({
      label: 'https://a.example/x',
      url: 'https://a.example/x',
    });
  });

  it('keeps free-text names unlinked', () => {
    expect(parseLinkEntry('1С, Notion')).toEqual({ label: '1С, Notion' });
  });

  it('does not treat a partial markdown shape as a link', () => {
    expect(parseLinkEntry('[назва без лінка]')).toEqual({ label: '[назва без лінка]' });
    expect(parseLinkEntry('[x](notaurl)')).toEqual({ label: '[x](notaurl)' });
  });
});

function row(over: Partial<MatrixRow>): MatrixRow {
  return {
    id: 'RR0',
    processId: 'PC-P1',
    processName: 'Продажі',
    subprocessId: 'PC-S1',
    subprocessName: 'Ліди',
    task: 'Обробити заявку',
    position: { raw: '', unitId: 'U1' },
    autoEmployees: [{ name: 'A', email: 'a@x' }],
    order: 0,
    source: 'manual',
    createdAt: '',
    updatedAt: '',
    ...over,
  };
}

// Holder/links column filters live in the component (they need
// org/user/document lookups) — only the store-owned filters are tested here.
describe('RespMatrixStore filtered', () => {
  const FIXTURE: MatrixRow[] = [
    row({ id: 'RR1' }),
    row({ id: 'RR2', subprocessId: 'PC-S2', subprocessName: 'Угоди', task: 'Підписати договір' }),
    row({ id: 'RR3', processId: 'PC-P2', processName: 'Маркетинг', task: 'Запустити кампанію' }),
    row({ id: 'RR4', processId: '', task: 'Обробити заявку', position: { raw: 'Менеджер', unitId: '' } }),
    row({ id: 'RR5', processId: 'PC-P3', task: 'Звіт', position: { raw: 'Юрист', unitId: 'U9' }, autoEmployees: [],
      extraPositions: [{ raw: 'Дизайнер', unitId: 'U2' }] }),
  ];

  let store: RespMatrixStore;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [{ provide: ApiService, useValue: { get: () => of({ rows: FIXTURE }) } }],
    });
    store = TestBed.inject(RespMatrixStore);
    store.load().subscribe();
  });

  afterEach(() => {
    store.filterProcessId.set('');
    store.filterSubprocessId.set('');
    store.filterPositionUnit.set('');
    store.filterTask.set('');
    store.filterUnlinkedOnly.set(false);
    store.filterVacantOnly.set(false);
    store.filterDuplicatesOnly.set(false);
  });

  it('passes everything through when no filter is set', () => {
    expect(store.filtered().length).toBe(5);
  });

  it('finds a task under its extra role too', () => {
    store.filterPositionUnit.set('U2');
    expect(store.filtered().map((r) => r.id)).toEqual(['RR5']);
  });

  it('narrows to tasks whose matched roles nobody holds', () => {
    store.filterVacantOnly.set(true);
    expect(store.filtered().map((r) => r.id)).toEqual(['RR5']);
    expect(store.vacantCount()).toBe(1);
  });

  it('narrows by subprocess id', () => {
    store.filterSubprocessId.set('PC-S2');
    expect(store.filtered().map((r) => r.id)).toEqual(['RR2']);
  });

  it('narrows by position unit id', () => {
    store.filterPositionUnit.set('U1');
    expect(store.filtered().map((r) => r.id)).toEqual(['RR1', 'RR2', 'RR3']);
  });

  it('matches task as a case-insensitive substring', () => {
    store.filterTask.set('  підписати ');
    expect(store.filtered().map((r) => r.id)).toEqual(['RR2']);
  });

  it('composes with the process filter', () => {
    store.filterProcessId.set('PC-P1');
    store.filterSubprocessId.set('PC-S1');
    expect(store.filtered().map((r) => r.id)).toEqual(['RR1']);
    store.filterSubprocessId.set('PC-S2');
    expect(store.filtered().map((r) => r.id)).toEqual(['RR2']);
  });

  it('composes with the unlinked-only filter', () => {
    store.filterTask.set('заявку');
    store.filterUnlinkedOnly.set(true);
    expect(store.filtered().map((r) => r.id)).toEqual(['RR4']);
  });
});

describe('rowUnlinked / rowVacant', () => {
  const base = row({ processId: 'PC-P1', subprocessId: 'PC-S1' });

  it('a task without a role is plain text: neither unlinked nor vacant', () => {
    const r = { ...base, position: {}, autoEmployees: [] };
    expect(rowUnlinked(r)).toBeFalse();
    expect(rowVacant(r)).toBeFalse();
  });

  it('an unmatched extra role makes the row unlinked', () => {
    expect(rowUnlinked({ ...base, extraPositions: [{ raw: 'Юрист' }] })).toBeTrue();
  });

  it('an unmatched role alone is unlinked, not vacant', () => {
    const r = { ...base, position: { raw: 'Юрист' }, autoEmployees: [] };
    expect(rowVacant(r)).toBeFalse();
    expect(rowUnlinked(r)).toBeTrue();
  });
});

describe('RespMatrixStore duplicates', () => {
  const FIXTURE: MatrixRow[] = [
    row({ id: 'RD1', processName: 'Накопичувальна система', subprocessName: '[підпроцес не вказано]', task: 'Умови програми' }),
    row({ id: 'RD2', processName: 'Накопичувальна система', subprocessName: '', subprocessId: '', task: 'умови  програми' }),
    row({ id: 'RD3', processName: 'Накопичувальна система', subprocessName: 'Інший', task: 'Умови програми' }),
  ];

  let store: RespMatrixStore;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [{ provide: ApiService, useValue: { get: () => of({ rows: FIXTURE }) } }],
    });
    store = TestBed.inject(RespMatrixStore);
    store.load().subscribe();
  });

  it('counts the placeholder subprocess and no subprocess as one task', () => {
    store.filterDuplicatesOnly.set(true);
    expect(store.filtered().map((r) => r.id).sort()).toEqual(['RD1', 'RD2']);
    store.filterDuplicatesOnly.set(false);
  });
});
