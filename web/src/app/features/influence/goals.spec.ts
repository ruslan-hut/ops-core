import { fmtCpv2, moveCountry, orderRows, parseNum, pctCell } from './goals';

describe('goals', () => {
  it('reads numbers as people type them', () => {
    const cases: [string, number | null | undefined][] = [
      ['100 000', 100000], ['166 667', 166667], ['1.500', 1500], ['12,5', 12.5], ['20k', 20000],
      ['20 \u0442\u0438\u0441.', 20000], ['1,5 \u043C\u043B\u043D', 1500000], ['', null], ['  ', null],
      ['abc', undefined], ['-5', undefined], ['1-2', undefined],
    ];
    for (const [raw, want] of cases) expect(parseNum(raw)).withContext(raw).toBe(want);
  });

  it('keeps two decimals in a goal price', () => {
    expect(fmtCpv2(0.2)).toBe('0,20');
    expect(fmtCpv2(1.521)).toBe('1,52');
  });

  it('puts the plan table in the plan\'s order, the rest by name', () => {
    const rows = [{ country: 'PL' }, { country: 'DE' }, { country: 'GB' }, { country: 'ES' }];
    const names: Record<string, string> = { PL: 'Polshcha', DE: 'Nimechchyna', GB: 'Brytaniia', ES: 'Ispaniia' };
    expect(orderRows(rows, ['GB', 'PL'], (c) => names[c]).map((r) => r.country)).toEqual(['GB', 'PL', 'ES', 'DE']);
    expect(orderRows(rows, undefined, (c) => names[c]).map((r) => r.country)).toEqual(['GB', 'ES', 'DE', 'PL']);
  });

  it('moves a country one place, not past the ends', () => {
    expect(moveCountry(['GB', 'ES', 'DE'], 'DE', -1)).toEqual(['GB', 'DE', 'ES']);
    expect(moveCountry(['GB', 'ES', 'DE'], 'GB', -1)).toBeNull();
    expect(moveCountry(['GB', 'ES', 'DE'], 'DE', 1)).toBeNull();
  });

  it('colours "% done" as the pult does', () => {
    expect(pctCell(0.4, false)).toEqual({ text: '40 %', tone: '' });
    expect(pctCell(1, false)).toEqual({ text: '100 %', tone: 'up' });
    expect(pctCell(0, false)).toEqual({ text: '0 %', tone: '' });
    expect(pctCell(0.8, true)).toEqual({ text: '80 %', tone: 'up' });
    expect(pctCell(1.2, true)).toEqual({ text: '120 %', tone: 'dn' });
    expect(pctCell(undefined, false)).toEqual({ text: '', tone: '' });
  });
});
