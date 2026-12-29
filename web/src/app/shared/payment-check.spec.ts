import { checkSummary } from './payment-check';
import { PaymentRequestFlow } from './models';
import en from '../../../public/assets/i18n/en.json';
import uk from '../../../public/assets/i18n/uk.json';

const at = '2026-12-09T10:00:00Z';
const flow = (f: Partial<PaymentRequestFlow>): PaymentRequestFlow => ({ stage: 'idle', outcome: 'observed', version: 1, updatedAt: at, ...f });

describe('checkSummary', () => {
  it('is null before the request was checked', () => {
    expect(checkSummary(undefined)).toBeNull();
    expect(checkSummary(flow({ stage: 'check', outcome: undefined }))).toBeNull();
  });

  it('counts discrepancies and unchecked items, green only for a match', () => {
    const s = checkSummary(flow({
      checkedAt: at,
      items: [
        { field: 'amount', state: 'ok', request: '100.00', document: '100.00' },
        { field: 'purpose_reference', state: 'differ', request: '№ 18 від 01.12.2026', document: '№ 17 від 01.12.2026' },
        { field: 'purpose_subject', state: 'not_checked', request: 'Оплата за папір', note: 'not_read' },
        { field: 'bank', state: 'ok', request: '322313', document: '322313', note: 'bank_by_iban' },
        { field: 'sender_account', state: 'differ', request: 'UA05', code: 'no_iban' },
      ],
    }))!;
    expect(s.legacy).toBeFalse();
    expect(s.differ).toBe(2);
    expect(s.unchecked).toBe(1);
    expect(s.rows.map((r) => r.state)).toEqual(['ok', 'differ', 'not_checked', 'ok', 'differ']);
    expect(s.rows[1]).toEqual(jasmine.objectContaining({
      field: 'paymentRequests.history.field.purpose_reference', request: '№ 18 від 01.12.2026', document: '№ 17 від 01.12.2026',
    }));
    expect(s.rows[2].noteKey).toBe('paymentRequests.check.note.not_read');
    expect(s.rows[3].noteKey).toBe('paymentRequests.check.note.bank_by_iban');
    expect(s.rows[0].noteKey).toBeUndefined();
    expect(s.rows[4].reasonKey).toBe('paymentRequests.check.sender.no_iban');
    const ok = checkSummary(flow({ items: [{ field: 'sender_account', state: 'ok', request: 'UA05' },
      { field: 'sender_account', state: 'not_checked', note: 'not_in_request' },
      { field: 'sender_account', state: 'ok', request: 'Готівка ОФІС', code: 'cash' }] }))!;
    expect(ok.rows.map((r) => r.reasonKey)).toEqual(['paymentRequests.check.sender.ok', 'paymentRequests.check.note.not_in_request',
      'paymentRequests.check.sender.cash']);
    expect(ok.rows[1].noteKey).toBeUndefined();
  });

  it('skips the no_access of an old check, in items and in remarks', () => {
    const noAccess = { field: 'sender_account', request: 'UA05', code: 'no_access' };
    const s = checkSummary(flow({
      checkedAt: at, remarks: [noAccess],
      items: [{ field: 'amount', state: 'ok', request: '1', document: '1' }, { ...noAccess, state: 'differ' }],
    }))!;
    expect(s.rows.map((r) => r.field)).toEqual(['paymentRequests.history.field.amount']);
    expect(s.differ).toBe(0);
    const legacy = checkSummary(flow({ checkedAt: at, remarks: [noAccess, { field: 'amount', request: '1', document: '2' }] }))!;
    expect(legacy.rows.map((r) => r.field)).toEqual(['paymentRequests.history.field.amount']);
    expect(legacy.differ).toBe(1);
    expect(checkSummary(flow({ remarks: [noAccess] }))).toEqual({ rows: [], differ: 0, unchecked: 0, manual: false, legacy: true });
  });

  it('counts a missing invoice left to finance as neither a discrepancy nor unchecked', () => {
    const s = checkSummary(flow({ checkedAt: at, items: [{ field: 'document', state: 'manual', code: 'missing' },
      { field: 'sender_account', state: 'ok', request: 'UA05' }] }))!;
    expect(s.manual).toBeTrue();
    expect(s.differ + s.unchecked).toBe(0);
    expect(s.rows[0].reasonKey).toBe('paymentRequests.history.document.missing');
  });

  it('shows a flow checked before items existed by its remarks', () => {
    const s = checkSummary(flow({ checkedAt: at, remarks: [{ field: 'document', code: 'missing' }, { field: 'amount', request: '1', document: '2' }] }))!;
    expect(s.legacy).toBeTrue();
    expect(s.differ).toBe(2);
    expect(s.rows[0].reasonKey).toBe('paymentRequests.history.document.missing');
    expect(checkSummary(flow({ checkedAt: at }))!.rows).toEqual([]);
  });

  it('names the kind of the basis document beside its number', () => {
    const rows = checkSummary(flow({
      items: [
        { field: 'invoice_number', state: 'ok', request: '0000001609', document: '0000001609', basis: 'СчетНаОплату' },
        { field: 'invoice_date', state: 'ok', request: '2026-12-01', document: '2026-12-01', basis: 'СчетНаОплату' },
        { field: 'invoice_number', state: 'ok', request: '7', document: '7', basis: 'ЗаказПоставщику' },
        { field: 'invoice_number', state: 'not_checked', note: 'not_in_request', document: '7', basis: 'СчетНаОплату' },
      ],
    }))!.rows;
    expect(rows[0].field).toBe('paymentRequests.history.field.invoice_number');
    expect(rows[0].basisKey).toBe('paymentRequests.check.basis.СчетНаОплату');
    expect(rows[1].basisKey).toBeUndefined();
    expect(rows[2].basisKey).toBeUndefined();
    expect(rows[2].basis).toBe('ЗаказПоставщику');
    // No number in the request: nothing to name.
    expect(rows[3].basisKey).toBeUndefined();
  });

  it('keeps every key it produces in both dictionaries', () => {
    const fields = ['recipient_name', 'recipient_code', 'iban', 'bank', 'amount', 'currency', 'purpose_reference',
      'purpose_subject', 'invoice_number', 'invoice_date', 'sender_account'];
    const notes = ['not_read', 'not_in_request', 'no_reference', 'not_checked'];
    const s = checkSummary(flow({
      items: [
        ...fields.map((field, i) => ({ field, state: 'not_checked' as const, note: notes[i % notes.length] })),
        { field: 'bank', state: 'ok', note: 'bank_by_iban' },
        { field: 'sender_account', state: 'ok', request: 'UA05' },
        ...['no_iban', 'x'].map((code) => ({ field: 'sender_account', state: 'differ' as const, code })),
        ...['missing', 'unreadable', 'not_invoice', 'multiple', 'too_large'].map((code) => ({ field: 'document', state: 'differ' as const, code })),
        ...['СчетНаОплату', 'ПриобретениеУслуг'].map((basis) => ({ field: 'invoice_number', state: 'ok' as const, request: '1', basis })),
      ],
    }))!;
    const keys = new Set<string>(['paymentRequests.check.title', 'paymentRequests.check.summary.passed',
      'paymentRequests.check.summary.found', 'paymentRequests.check.checkedAt', 'paymentRequests.check.notYet',
      'paymentRequests.check.legacy', 'paymentRequests.check.col.field', 'paymentRequests.check.col.request',
      'paymentRequests.check.col.document', 'paymentRequests.doc.title',
      ...['files', 'fullscreen', 'download', 'basis', 'empty', 'notShown', 'onecDown', 'onecOff', 'tooLarge', 'failed'].map((k) => `paymentRequests.doc.${k}`),
      'paymentRequests.remarks.none', 'paymentRequests.remarks.pending', 'paymentRequests.remarks.recheck',
      'paymentRequests.check.manual',
      ...['ok', 'differ', 'not_checked', 'manual'].map((st) => `paymentRequests.check.state.${st}`)]);
    for (const r of s.rows) {
      keys.add(r.field);
      if (r.noteKey) keys.add(r.noteKey);
      if (r.reasonKey) keys.add(r.reasonKey);
      if (r.basisKey) keys.add(r.basisKey);
    }
    const lookup = (dict: object, key: string) =>
      key.split('.').reduce<unknown>((o, k) => (o as Record<string, unknown> | undefined)?.[k], dict);
    for (const dict of [uk, en]) {
      for (const key of keys) expect(typeof lookup(dict, key)).withContext(key).toBe('string');
    }
  });
});
