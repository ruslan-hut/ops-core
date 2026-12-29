import { flowStateKey, historyRows } from './payment-request-history';
import { PaymentRequestEvent } from './models';
import en from '../../../public/assets/i18n/en.json';
import uk from '../../../public/assets/i18n/uk.json';

describe('payment request history', () => {
  const at = '2026-12-06T10:00:00Z';

  it('names who did it', () => {
    const rows = historyRows([
      { at, kind: 'created', actor: '1c', actorName: 'Олена' },
      { at, kind: 'returned', actor: 'opscore', comment: 'list' },
      { at, kind: 'status', actor: '1c', from: 'Утверждено', to: 'ПринятоКОплате' },
    ]);
    expect(rows[0].actorName).toBe('Олена');
    expect(rows[0].actorKey).toBeUndefined();
    expect(rows[1].actorKey).toBe('paymentRequests.history.actor.opscore');
    expect(rows[1].comment).toBeUndefined();
    expect(rows[2].actorKey).toBe('paymentRequests.history.actor.onec');
    expect(rows[2].from).toBe('Утверждено');
    expect(rows[2].to).toBe('ПринятоКОплате');
  });

  it('tells the check outcomes apart, one line each with its count', () => {
    const ev = (e: Partial<PaymentRequestEvent>): PaymentRequestEvent => ({ at, kind: 'check', actor: 'opscore', ...e });
    const [passed, failed, noInvoice, error] = historyRows([
      ev({ passed: true, notes: [{ kind: 'not_read', field: 'purpose' }] }),
      ev({ discrepancies: [{ field: 'amount', request: '1', document: '2' }, { field: 'purpose_subject', request: 'a', document: 'b' }],
        remarks: [{ field: 'sender_account', code: 'no_access' }] }),
      ev({ discrepancies: [{ field: 'document', request: '', document: 'missing' }] }),
      ev({ code: 'not_found_in_1c' }),
    ]);
    expect(passed.key).toBe('paymentRequests.history.kind.checkPassed');
    expect(passed.tone).toBe('ok');
    expect(failed.key).toBe('paymentRequests.history.kind.checkFailed');
    expect(failed.params['count']).toBe(3);
    expect(noInvoice.key).toBe('paymentRequests.history.kind.checkNoInvoice');
    expect(noInvoice.params['reason']).toBe('paymentRequests.history.document.missing');
    expect(error.key).toBe('paymentRequests.history.kind.checkError');
    // Only the latest check that ran points to the block.
    expect([passed, failed, noInvoice, error].map((r) => !!r.latestCheck)).toEqual([false, false, true, false]);
  });

  it('shows a check left to finance as neutral, not as failed', () => {
    const [row] = historyRows([{ at, kind: 'check', actor: 'opscore', version: 1, observed: true, manual: 'missing' }]);
    expect(row.key).toBe('paymentRequests.check.manual');
    expect(row.tone).toBe('neutral');
    expect(row.latestCheck).toBeTrue();
  });

  it('lists no remark of a check: they are the check block\'s', () => {
    const [row] = historyRows([{ at, kind: 'check', actor: 'opscore', version: 2,
      discrepancies: [{ field: 'amount', request: '1', document: '2' }] }]);
    expect(Object.keys(row)).not.toContain('discrepancies');
    expect(Object.keys(row)).not.toContain('remarks');
    expect(Object.keys(row)).not.toContain('notes');
    expect(row.params['version']).toBe(2);
  });

  it('reads the bank', () => {
    const [sent, done, declined] = historyRows([
      { at, kind: 'bank_sent', actor: 'opscore', bankState: 'DRAFT', version: 2 },
      { at, kind: 'bank_state', actor: 'opscore', bankState: 'IN_STATEMENT', bankStatus: 'DONE' },
      { at, kind: 'bank_state', actor: 'opscore', bankState: 'DECLINED' },
    ]);
    expect(sent.params['state']).toBe('paymentRequests.history.bankState.DRAFT');
    expect(sent.params['version']).toBe(2);
    expect(done.tone).toBe('ok');
    expect(done.params['state']).toBe('paymentRequests.history.bankState.DONE');
    expect(declined.tone).toBe('bad');
  });

  it('names who handed a payment over from 1C', () => {
    const [row] = historyRows([
      { at, kind: 'bank_handed', actor: '1c', actorName: 'Іваненко І.', bankState: 'DRAFT', version: 1 },
    ]);
    expect(row.key).toBe('paymentRequests.history.kind.bank_handed');
    expect(row.actorName).toBe('Іваненко І.');
    expect(row.params['state']).toBe('paymentRequests.history.bankState.DRAFT');
    expect(row.tone).toBe('ok');
  });

  it('says where the processing stands', () => {
    expect(flowStateKey(undefined)).toBeNull();
    expect(flowStateKey({ stage: 'poll', version: 1, updatedAt: at })).toBe('paymentRequests.history.stage.poll');
    expect(flowStateKey({ stage: 'idle', outcome: 'returned', version: 1, updatedAt: at })).toBe('paymentRequests.history.outcome.returned');
    expect(flowStateKey({ stage: 'idle', version: 1, updatedAt: at })).toBeNull();
  });

  it('keeps every key it produces in both dictionaries', () => {
    const kinds = ['created', 'status', 'deleted', 'resubmitted', 'returned', 'return_stale', 'return_error', 'bank_error', 'bank_handed'];
    const events: PaymentRequestEvent[] = [
      ...kinds.map((kind) => ({ at, kind, actor: 'opscore' })),
      ...['document_unavailable', 'parser_busy', 'ai_unavailable', 'rework_unavailable', 'bank_unavailable',
        'changed_after_check', 'earlier_payment_live']
        .map((code) => ({ at, kind: 'wait', actor: 'opscore', code })),
      ...['currency', 'no_iban', 'amount', 'purpose', 'paid_before'].map((code) => ({ at, kind: 'bank_manual', actor: 'opscore', code })),
      ...['DRAFT', 'DECLINED', 'IN_STATEMENT', 'PENDING', 'DONE'].map((bankState) => ({ at, kind: 'bank_state', actor: 'opscore', bankState })),
      ...['missing', 'unreadable', 'not_invoice', 'multiple'].map((document) => (
        { at, kind: 'check', actor: 'opscore', discrepancies: [{ field: 'document', request: '', document }] })),
      { at, kind: 'check', actor: 'opscore', passed: true,
        notes: ['not_read', 'not_in_request', 'bank_by_iban', 'purpose_by_number'].map((kind) => ({ kind, field: 'amount' })) },
      { at, kind: 'check', actor: 'opscore', code: 'not_found_in_1c' },
      { at, kind: 'check', actor: 'opscore', observed: true, notes: [{ kind: 'not_checked', field: 'sender_account' }],
        remarks: [{ field: 'sender_account', code: 'no_iban' }] },
      { at, kind: 'bank_manual', actor: 'opscore', code: 'sender_account' },
      { at, kind: 'check', actor: '1c', discrepancies: ['recipient_name', 'recipient_code', 'iban', 'bank', 'amount', 'currency',
        'purpose', 'invoice_number', 'invoice_date'].map((field) => ({ field, request: '1', document: '2' })) },
    ];
    const keys = new Set<string>(['paymentRequests.history.observed', 'paymentRequests.history.outcome.observed',
      'paymentRequests.remarks.handedOver', 'paymentRequests.history.toCheck']);
    for (const r of historyRows(events)) {
      keys.add(r.key);
      if (r.actorKey) keys.add(r.actorKey);
      for (const p of ['reason', 'state']) if (typeof r.params[p] === 'string') keys.add(r.params[p] as string);
    }
    for (const s of ['check', 'rework', 'bank', 'poll']) keys.add(flowStateKey({ stage: s, version: 1, updatedAt: at })!);
    for (const o of ['returned', 'prepared', 'paid', 'declined', 'manual', 'stale', 'failed', 'cancelled']) {
      keys.add(flowStateKey({ stage: 'idle', outcome: o, version: 1, updatedAt: at })!);
    }
    const lookup = (dict: object, key: string) =>
      key.split('.').reduce<unknown>((o, k) => (o as Record<string, unknown> | undefined)?.[k], dict);
    for (const dict of [uk, en]) {
      for (const key of keys) expect(typeof lookup(dict, key)).withContext(key).toBe('string');
    }
  });
});

describe('historyRows of an observed check', () => {
  it('marks observation and counts a cash desk remark', () => {
    const [row] = historyRows([{
      at: '2026-12-07T10:00:00Z', kind: 'check', actor: 'opscore', version: 1, observed: true,
      remarks: [{ field: 'sender_account', request: 'UA05', code: 'no_access' }],
    }]);
    expect(row.observed).toBeTrue();
    expect(row.key).toBe('paymentRequests.history.kind.checkFailed');
    expect(row.params['count']).toBe(1);
  });
});
