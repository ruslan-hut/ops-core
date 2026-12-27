import { BUNDLE_FORMAT, parseBundle, TRANSFER_LABEL, TRANSFER_ORDER } from './transfer-bundle';

const file = (over: object = {}) => JSON.stringify({
  format: BUNDLE_FORMAT, version: 1, exportedAt: '2026-12-12T10:00:00Z',
  sections: { settings: 's', ads: 'a', bloggers: 'b' }, ...over,
});

describe('transfer bundle', () => {
  it('puts the sections in the order they go in', () => {
    const b = parseBundle('﻿' + file());
    expect(typeof b === 'string' ? b : b.sections.map((s) => s.entity)).toEqual(['bloggers', 'ads', 'settings']);
  });

  it('hands the plans section on as the pult wrote it, its 15.12 columns included', () => {
    const plans = '\u041C\u0456\u0441\u044F\u0446\u044C,\u041A\u0440\u0430\u0457\u043D\u0430,\u041F\u0435\u0440\u0435\u0433\u043B\u044F\u0434\u0438,\u0411\u044E\u0434\u0436\u0435\u0442,\u0412\u0430\u043B\u044E\u0442\u0430,\u0411\u043B\u043E\u0433\u0435\u0440\u0456\u0432,\u0426\u0456\u043D\u0430 \u043F\u0435\u0440\u0435\u0433\u043B\u044F\u0434\u0443 (\u043F\u043B\u0430\u043D),\u041F\u043E\u0440\u044F\u0434\u043E\u043A,'
      + '\u041D\u0430\u0440\u0430\u0437\u0456: \u0431\u043B\u043E\u0433\u0435\u0440\u0456\u0432,\u041D\u0430\u0440\u0430\u0437\u0456: \u043F\u0435\u0440\u0435\u0433\u043B\u044F\u0434\u0438,\u041D\u0430\u0440\u0430\u0437\u0456: \u0444\u043E\u0440\u043C\u0430\u0442,\u041D\u0430\u0440\u0430\u0437\u0456: \u0432\u0438\u0442\u0440\u0430\u0442\u0438,\u0424\u0430\u043A\u0442: \u0431\u043B\u043E\u0433\u0435\u0440\u0456\u0432,\u0424\u0430\u043A\u0442: \u043F\u0435\u0440\u0435\u0433\u043B\u044F\u0434\u0438,\u0424\u0430\u043A\u0442: \u0432\u0438\u0442\u0440\u0430\u0447\u0435\u043D\u043E\n'
      + '2027-01,GB,400000,60000,UAH,20,0.145,1,15,300000,mixed,45000,,,\n';
    const b = parseBundle(file({ sections: { plans } }));
    expect(typeof b === 'string' ? b : b.sections).toEqual([{ entity: 'plans', csv: plans }]);
  });

  it('refuses what it cannot read whole', () => {
    expect(parseBundle('Instagram,Status\n')).toBe('not_bundle');
    expect(parseBundle('null')).toBe('not_bundle');
    expect(parseBundle(file({ format: 'other' }))).toBe('not_bundle');
    expect(parseBundle(file({ sections: { ads: 5 } }))).toBe('not_bundle');
    expect(parseBundle(file({ version: 2 }))).toBe('newer_bundle');
    expect(parseBundle(file({ sections: { ads: 'a', unheard: 'x' } }))).toBe('newer_bundle');
    expect(parseBundle(file({ sections: {} }))).toBe('empty_bundle');
  });

  it('has bloggers before ads, countries before partners and a name for each', () => {
    const at = (e: string) => TRANSFER_ORDER.findIndex((x) => x === e);
    expect(at('bloggers')).toBeLessThan(at('ads'));
    expect(at('countries')).toBeLessThan(at('countryPartners'));
    expect([...TRANSFER_ORDER].sort()).toEqual(Object.keys(TRANSFER_LABEL).sort() as typeof TRANSFER_ORDER[number][]);
  });
});
