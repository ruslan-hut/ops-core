import { DsFilter, activeFilters, filterSections, manyParam, manyValues } from './toolbar-filters';

const one = (key: string, value = '', group: DsFilter['group'] = 'what'): DsFilter =>
  ({ key, kind: 'one', label: key.toUpperCase(), group, value, options: [{ value: 'a', label: 'Option A' }] });
const period = (from: string, to: string): DsFilter =>
  ({ key: 'period', kind: 'period', label: 'Period', group: 'when', fromKey: 'from', toKey: 'to', from, to });
const day = (iso: string) => `<${iso}>`;

describe('activeFilters', () => {
  it('is empty when nothing narrows', () => {
    expect(activeFilters([one('cash'), period('', ''), { key: 'x', kind: 'flag', label: 'X', group: 'state', value: false }], day)).toEqual([]);
  });

  it('names the picked option, and the raw value of one no longer offered', () => {
    expect(activeFilters([one('cash', 'a'), one('status', 'gone')], day)).toEqual([
      { key: 'cash', label: 'CASH', text: 'Option A', clear: { cash: '' } },
      { key: 'status', label: 'STATUS', text: 'gone', clear: { status: '' } },
    ]);
  });

  it('calls a flag by its label', () => {
    const [f] = activeFilters([{ key: 'deleted', kind: 'flag', label: 'Deleted', group: 'state', value: true }], day);
    expect(f).toEqual({ key: 'deleted', label: 'Deleted', text: 'Deleted', clear: { deleted: '' } });
  });

  it('makes one chip of several values, and carries them in its change', () => {
    const many = (value: string[]): DsFilter =>
      ({ key: 'unit', kind: 'many', label: 'Unit', group: 'who', value, options: [{ value: 'a', label: 'Option A' }] });
    expect(activeFilters([many([])], day)).toEqual([]);
    expect(activeFilters([many(['a'])], day)[0].text).toBe('Option A');
    expect(activeFilters([many(['a', 'b'])], day)[0]).toEqual({ key: 'unit', label: 'Unit', text: 'Option A +1', clear: { unit: '' } });
    expect(manyValues(manyParam(['Sales, EU', 'b']))).toEqual(['Sales, EU', 'b']);
    expect(manyValues('')).toEqual([]);
  });

  it('makes one chip of a period and clears both ends', () => {
    const [f] = activeFilters([period('2026-01-01', '')], day);
    expect(f.text).toBe('<2026-01-01> – …');
    expect(f.clear).toEqual({ from: '', to: '' });
    expect(activeFilters([period('2026-01-01', '2026-01-01')], day)[0].text).toBe('<2026-01-01>');
  });
});

describe('filterSections', () => {
  it('keeps up to six fields in one section', () => {
    const six = Array.from({ length: 6 }, (_, i) => one('f' + i));
    expect(filterSections(six)).toEqual([{ group: null, filters: six }]);
  });

  it('groups a longer list in a fixed order, without empty groups', () => {
    const seven = [one('s', '', 'state'), ...Array.from({ length: 5 }, (_, i) => one('f' + i)), one('w', '', 'who')];
    expect(filterSections(seven).map((s) => [s.group, s.filters.length])).toEqual([['who', 1], ['what', 5], ['state', 1]]);
  });
});
