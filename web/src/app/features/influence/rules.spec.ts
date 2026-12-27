import { Glossary, convertCurrency, filterGlossary, styleLinkLabel } from './rules';

describe('rules glossary', () => {
  const rows = [['Fee', 'Ad payment', 'Manager', ''], ['Views', 'Actual', 'Claude', 'Day 14']];
  const guide: Glossary = [['Ads', [['Report', rows]]]];
  it('matches any cell, ignoring case and surrounding whitespace', () => {
    const table = filterGlossary(guide, ' DAY 14 ')[0].tables[0];
    expect(table.rows).toEqual([rows[1]]);
    expect(table.count).toBe(2);
  });
  it('keeps all rows for a table-name match and omits empty groups', () => {
    expect(filterGlossary(guide, 'report')[0].tables[0].rows).toEqual(rows);
    expect(filterGlossary(guide, 'missing')).toEqual([]);
  });
  it('labels style examples like the dashboard', () => {
    expect(styleLinkLabel('https://instagram.com/reel/abc-2/')).toBe('Instagram abc-2');
    expect(styleLinkLabel('https://tiktok.com/@dark.brand')).toBe('TikTok @dark.brand');
    expect(styleLinkLabel('https://example.test/photo')).toBe('example.test/photo');
  });
});

describe('convertCurrency', () => {
  const config = { base: 'EUR', rates: { EUR: 50, USD: 40 } };
  it('converts via hryvnias and defaults to the report currency', () => {
    expect(convertCurrency('2.5', 'USD', config)).toBe(2);
    expect(convertCurrency(-2, 'EUR', config, 'UAH')).toBe(-100);
    expect(convertCurrency(0, 'USD', config)).toBe(0);
  });
  it('retains the dashboard’s handling of missing amounts and rates', () => {
    for (const value of [null, undefined, '', 'not a number', NaN]) {
      expect(convertCurrency(value, 'USD', config)).toBeNull();
    }
    expect(convertCurrency(5, 'XXX', config)).toBeNull();
    expect(convertCurrency(5, 'XXX', config, 'XXX')).toBe(5);
    expect(convertCurrency(5, '', config)).toBe(5);
  });
});
