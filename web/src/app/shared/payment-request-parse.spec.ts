import { DraftFields } from './payment-request-draft';
import { FormText, ParseResult, criticalOf, fillPlan, hasPayee, sameValue, unconfirmedOf } from './payment-request-parse';

const empty: FormText = { docNumber: '', docDate: '', docCode: '', amount: '', purpose: '' };

function result(over: Partial<ParseResult> = {}): ParseResult {
  return { method: 'qr', methods: ['qr'], files: 1, pages: 1, ...over };
}

describe('fillPlan', () => {
  it('fills only empty fields and shows a difference instead of overwriting', () => {
    const res = result({
      documentNumber: { value: 'СФ-17', source: 'pdf_text' },
      documentDate: { value: '2026-11-05', source: 'pdf_text', check: 'passed' },
      amount: { value: '1234.5', source: 'qr', check: 'passed' },
      purpose: { value: 'Оплата за товар', source: 'qr' },
      recipientCode: { value: '14360570', source: 'qr', check: 'passed' },
    });
    const { fill, rows } = fillPlan(res, { ...empty, amount: '1 000,00', purpose: 'Аванс' }, 200);
    expect(fill).toEqual({ docNumber: 'СФ-17', docDate: '2026-11-05', docCode: '14360570' });
    const byKey = Object.fromEntries(rows.map((r) => [r.key, r]));
    expect(byKey['amount'].state).toBe('differs');
    expect(byKey['amount'].current).toBe('1 000,00');
    expect(byKey['purpose'].state).toBe('differs');
    expect(byKey['docNumber'].state).toBe('empty');
  });

  it('counts the same value as same, whatever the spacing or form', () => {
    const res = result({ amount: { value: '1000', source: 'model', check: 'passed' }, documentNumber: { value: 'сф 17', source: 'model' } });
    const { fill, rows } = fillPlan(res, { ...empty, amount: '1000.00', docNumber: 'СФ17' }, 200);
    expect(fill).toEqual({});
    expect(rows.map((r) => r.state)).toEqual(['same', 'same']);
  });

  it('does not fill a value whose check failed', () => {
    const res = result({ recipientCode: { value: '14360571', source: 'model', check: 'failed' } });
    const { fill, rows } = fillPlan(res, empty, 200);
    expect(fill).toEqual({});
    expect(rows[0]).toEqual(jasmine.objectContaining({ key: 'docCode', state: 'empty', check: 'failed' }));
  });

  it('normalises the amount and cuts the purpose to its limit', () => {
    const res = result({ amount: { value: '12345.6', source: 'model', check: 'passed' }, purpose: { value: 'x'.repeat(250), source: 'model' } });
    const { fill } = fillPlan(res, empty, 200);
    expect(fill.amount).toBe('12345.60');
    expect(fill.purpose?.length).toBe(200);
  });
});

describe('sameValue', () => {
  it('compares amounts by value and the rest without spaces or case', () => {
    expect(sameValue('amount', '1000', '1000.00')).toBeTrue();
    expect(sameValue('amount', 'abc', 'abc')).toBeFalse();
    expect(sameValue('iban', 'ua21 3223', 'UA213223')).toBeTrue();
  });
});

describe('hasPayee', () => {
  it('needs a code, an IBAN or a name', () => {
    expect(hasPayee(result())).toBeFalse();
    expect(hasPayee(result({ iban: { value: 'UA21', source: 'qr' } }))).toBeTrue();
  });
});

describe('criticalOf / unconfirmedOf', () => {
  const counterparty: DraftFields = {
    operation: 'supplier', analyticsType: 'counterparty', analytics: { ref: 'a', code: '14360570' },
    payMethod: 'account', account: { ref: 'acc', name: 'UA21 3223' }, amount: '1000.5',
  };

  it('takes the IBAN and code from where the form holds them', () => {
    expect(criticalOf(counterparty)).toEqual({ amount: '1000.50', iban: 'UA213223', code: '14360570' });
    expect(criticalOf({ ...counterparty, document: { recipientCode: '31316718' } }).code).toBe('31316718');
    expect(criticalOf({ ...counterparty, newAccount: 'UA90' }).iban).toBe('UA90');
    expect(criticalOf({ ...counterparty, analyticsType: 'cost_article', newAccount: 'UA90' }).iban).toBe('UA213223');
    expect(criticalOf({ ...counterparty, payMethod: 'cash', account: undefined }).iban).toBe('');
    expect(criticalOf({ newSupplier: { code: '1', iban: 'ua9 0' }, payMethod: 'account', amount: '5' }))
      .toEqual({ amount: '5.00', iban: 'UA90', code: '1' });
    expect(criticalOf({ analyticsType: 'cost_article', analytics: { ref: 'art', code: 'x' }, amount: '5' }).code).toBe('');
  });

  it('asks again for a value changed after its confirmation', () => {
    const c = criticalOf(counterparty);
    expect(unconfirmedOf(c, undefined)).toEqual(['amount', 'iban', 'code']);
    expect(unconfirmedOf(c, { amount: '1000.5', iban: 'ua21 3223', code: '14360570' })).toEqual([]);
    expect(unconfirmedOf({ ...c, amount: '1000.60' }, { amount: '1000.5', iban: 'UA213223', code: '14360570' })).toEqual(['amount']);
    expect(unconfirmedOf({ amount: '', iban: '', code: '' }, {})).toEqual(['amount']);
  });
});
