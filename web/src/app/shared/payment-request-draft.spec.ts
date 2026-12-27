import { HttpErrorResponse } from '@angular/common/http';

import {
  amountForSave, counterpartyCode, choiceQuery, draftLocked, draftPending, draftStatusToken, errorField, errorMessageKey,
  fileLimitProblem, filesFieldErrors, formUnavailable, groupErrors, liveErrors, mainFirst, normalizeAmount, paymentHref, fillFieldKey,
} from './payment-request-draft';

describe('normalizeAmount', () => {
  const cases: [string, string | null][] = [
    ['1234.5', '1234.50'],
    ['1234,5', '1234.50'],
    ['1 234,56', '1234.56'],
    ['1 234.56', '1234.56'],
    ['  12 ', '12.00'],
    ['12.', '12.00'],
    ['0.01', '0.01'],
    ['007', '7.00'],
    ['0', null],
    ['0.00', null],
    ['', null],
    ['12.345', null],
    ['1.2.3', null],
    ['1,2,3', null],
    ['-5', null],
    ['1e3', null],
    ['abc', null],
    ['12345678901', null],
    ['9999999999.99', '9999999999.99'],
  ];
  for (const [input, want] of cases) {
    it(`${JSON.stringify(input)} -> ${want}`, () => expect(normalizeAmount(input)).toBe(want));
  }

  it('keeps cents exact where a float would not', () => {
    expect(normalizeAmount('0.1')).toBe('0.10');
    expect(normalizeAmount('1234567890.07')).toBe('1234567890.07');
  });
});

describe('amountForSave', () => {
  it('sends the normalised amount when it is one', () => expect(amountForSave('10,5')).toBe('10.50'));
  it('keeps what was typed otherwise, with a dot', () => expect(amountForSave('10,555')).toBe('10.555'));
  it('leaves empty empty', () => expect(amountForSave('  ')).toBe(''));
});

describe('choiceQuery', () => {
  it('asks for two letters of a name', () => {
    expect(choiceQuery('counterparty', 'a')).toBeNull();
    expect(choiceQuery('counterparty', ' ab ')).toBe('ab');
    expect(choiceQuery('cost_article', 'x')).toBeNull();
    expect(choiceQuery('warehouse', 'ma')).toBe('ma');
  });

  it('asks for three digits of a code or a phone', () => {
    expect(choiceQuery('counterparty', '12')).toBeNull();
    expect(choiceQuery('counterparty', '123')).toBe('123');
    expect(choiceQuery('counterparty', '+38 (067) 123')).toBe('38067123');
  });

  it('takes an IBAN without spaces, upper-cased', () => {
    expect(choiceQuery('counterparty', 'ua21 3223 1300 0002 6007 2335 6600 1')).toBe('UA213223130000026007233566001');
  });

  it('searches accounts only by IBAN', () => {
    expect(choiceQuery('account', 'Privat')).toBeNull();
    expect(choiceQuery('account', '12345')).toBeNull();
    expect(choiceQuery('account', 'UA213223130000026007233566001')).toBe('UA213223130000026007233566001');
  });
});

describe('errors', () => {
  it('reads 1C pay_method as the form payMethod', () => {
    expect(errorField('pay_method')).toBe('payMethod');
    expect(errorField('amount')).toBe('amount');
  });

  it('reads 1C payment_url as the form paymentUrl, beside the link field', () => {
    expect(errorField('payment_url')).toBe('paymentUrl');
    const g = groupErrors([{ field: 'payment_url', message: 'Bad link' }, { field: 'paymentUrl', message: 'bad_url' }]);
    expect(g['paymentUrl']).toEqual(['Bad link', 'bad_url']);
    expect(g['payMethod']).toBeUndefined();
    expect(errorMessageKey('bad_url')).toBe('paymentRequests.form.error.badUrl');
  });

  it('groups by field; unknown and empty fields are general', () => {
    const g = groupErrors([
      { field: 'amount', message: 'invalid' },
      { field: 'pay_method', message: 'Not allowed' },
      { field: 'payMethod', message: 'required' },
      { field: '', message: 'Closed period' },
      { field: 'employee', message: 'Fired' },
    ]);
    expect(g['amount']).toEqual(['invalid']);
    expect(g['payMethod']).toEqual(['Not allowed', 'required']);
    expect(g['']).toEqual(['Closed period', 'Fired']);
  });

  it('maps local codes to keys and leaves 1C text alone', () => {
    expect(errorMessageKey('required')).toBe('paymentRequests.form.error.required');
    expect(errorMessageKey('too_long')).toBe('paymentRequests.form.error.tooLong');
    expect(errorMessageKey('gave_up')).toBe('paymentRequests.form.error.gaveUp');
    expect(errorMessageKey('Some 1C text')).toBeUndefined();
  });
});

describe('filesFieldErrors', () => {
  it('leaves several suppliers to the archive block, and only that', () => {
    expect(filesFieldErrors(['several_suppliers', 'required'], true)).toEqual(['required']);
    expect(filesFieldErrors(['several_suppliers'], false)).toEqual(['several_suppliers']);
  });
});

describe('liveErrors', () => {
  const errs = [
    { field: 'supplier.iban', message: 'IBAN is not valid' },
    { field: 'pay_method', message: 'Not allowed' },
    { field: 'amount', message: 'invalid' },
    { field: '', message: 'Closed period' },
    { field: 'employee', message: 'Fired' },
  ];
  const at = { 'supplier.iban': '"UA1"', payMethod: '"card"', amount: '"1"' };

  it('keeps every error while nothing changed', () => {
    expect(liveErrors(errs, at, { ...at })).toEqual(errs);
  });

  it('drops the error of a field whose value changed', () => {
    const live = liveErrors(errs, at, { ...at, 'supplier.iban': '"UA2"' });
    expect(live.map((e) => e.field)).toEqual(['pay_method', 'amount', '', 'employee']);
  });

  it('matches 1C field names through errorField', () => {
    const live = liveErrors(errs, at, { ...at, payMethod: '"account"' });
    expect(live.some((e) => e.field === 'pay_method')).toBeFalse();
  });

  it('brings the error back when the value returns', () => {
    expect(liveErrors(errs, at, { ...at, amount: '"1"' })).toEqual(errs);
  });

  it('keeps general errors and fields the form does not track', () => {
    const live = liveErrors(errs, at, { 'supplier.iban': '"x"', payMethod: '"x"', amount: '"x"' });
    expect(live).toEqual([errs[3], errs[4]]);
  });
});

describe('formUnavailable', () => {
  const err = (status: number, code?: string) => new HttpErrorResponse({ status, error: code ? { code } : null });
  it('names each state', () => {
    expect(formUnavailable(err(503, 'onec_disabled'))).toBe('disabled');
    expect(formUnavailable(err(502, 'onec_unavailable'))).toBe('unavailable');
    expect(formUnavailable(err(403, 'no_employee'))).toBe('noEmployee');
    expect(formUnavailable(err(403, 'forbidden'))).toBe('forbidden');
    expect(formUnavailable(err(400, 'onec_bad_employee'))).toBe('onec');
    expect(formUnavailable(err(500))).toBe('failed');
  });
});

describe('draft helpers', () => {
  it('locks everything after Send', () => {
    expect(draftLocked('draft')).toBeFalse();
    expect(draftLocked('queued')).toBeTrue();
    expect(draftLocked('sent')).toBeTrue();
    expect(draftPending('sending')).toBeTrue();
    expect(draftPending('sent')).toBeFalse();
  });

  it('colours statuses', () => {
    expect(draftStatusToken('draft')).toBe('draft');
    expect(draftStatusToken('queued')).toBe('awaiting_review');
    expect(draftStatusToken('sent')).toBe('done');
  });

  it('puts the main account first, keeping the order', () => {
    const items = [{ name: 'a' }, { name: 'b', main: true }, { name: 'c' }];
    expect(mainFirst(items).map((i) => i.name)).toEqual(['b', 'a', 'c']);
  });

  it('checks file limits', () => {
    const mb = 1024 * 1024;
    const pdf = (sizeBytes: number) => ({ sizeBytes, mimeType: 'application/pdf' });
    expect(fileLimitProblem([pdf(mb), pdf(mb)])).toBeUndefined();
    expect(fileLimitProblem(new Array(11).fill(pdf(1)))).toBe('count');
    expect(fileLimitProblem([pdf(11 * mb)])).toBe('size');
    expect(fileLimitProblem([pdf(9 * mb), pdf(9 * mb), pdf(9 * mb)])).toBe('total');
  });

  it('takes only the formats agreed with 1C', () => {
    for (const mimeType of ['application/pdf', 'image/jpeg', 'image/png', 'application/pkcs7-mime']) {
      expect(fileLimitProblem([{ sizeBytes: 1, mimeType }])).withContext(mimeType).toBeUndefined();
    }
    for (const mimeType of ['image/heic', 'image/webp', 'image/gif', 'application/vnd.ms-excel', 'text/plain']) {
      expect(fileLimitProblem([{ sizeBytes: 1, mimeType }])).withContext(mimeType).toBe('type');
    }
    expect(errorMessageKey('bad_type')).toBe('paymentRequests.form.error.badType');
  });
});

describe('new supplier errors', () => {
  it('keeps supplier fields apart from the general errors', () => {
    const g = groupErrors([
      { field: 'supplier.code', message: 'checksum' },
      { field: 'supplier', message: 'from 1C' },
      { field: 'nonsense', message: 'x' },
    ]);
    expect(g['supplier.code']).toEqual(['checksum']);
    expect(g['supplier']).toEqual(['from 1C']);
    expect(g['']).toEqual(['x']);
  });

  it('names the new local codes', () => {
    expect(errorMessageKey('checksum')).toBe('paymentRequests.form.error.checksum');
    expect(errorMessageKey('new_supplier_card')).toBe('paymentRequests.form.error.newSupplierCard');
  });
});

describe('counterpartyCode', () => {
  it('takes ЄДРПОУ, else a 10-digit РНОКПП, never a VAT number', () => {
    expect(counterpartyCode({ edrpou: '1234 5678', inn: '1234567890' })).toBe('12345678');
    expect(counterpartyCode({ inn: '1234567890' })).toBe('1234567890');
    expect(counterpartyCode({ inn: '123456789012' })).toBeUndefined();
    expect(counterpartyCode({})).toBeUndefined();
    expect(counterpartyCode(undefined)).toBeUndefined();
  });
});

describe('paymentHref', () => {
  it('links only http and https addresses', () => {
    expect(paymentHref(' https://pay.example/x ')).toBe('https://pay.example/x');
    expect(paymentHref('http://pay.example')).toBe('http://pay.example');
    expect(paymentHref('javascript:alert(1)')).toBe('');
    expect(paymentHref('ftp://pay.example')).toBe('');
    expect(paymentHref('just text')).toBe('');
    expect(paymentHref(undefined)).toBe('');
  });
});

describe('fillFieldKey', () => {
  it('names the card fields 1C answers, bare or under analytics.fill', () => {
    expect(fillFieldKey('edrpou')).toBe('paymentRequests.form.fill.field.edrpou');
    expect(fillFieldKey('analytics.fill.full_name')).toBe('paymentRequests.form.fill.field.fullName');
    expect(fillFieldKey('analytics')).toBe('');
  });
});

describe('a draft with finance', () => {
  it('is locked, not pending, and wears the waiting colour', () => {
    expect(draftLocked('dispute')).toBeTrue();
    expect(draftPending('dispute')).toBeFalse();
    expect(draftStatusToken('dispute')).toBe('awaiting_review');
  });
});
