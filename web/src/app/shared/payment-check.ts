import { PaymentCheckItem, PaymentRemark, PaymentRequestFlow } from './models';

/** One field of the automatic check as the request's page lists it. */
export interface CheckRow {
  /** i18n key of the field's name. */
  field: string;
  /** Green only when checked and matching; red for a discrepancy or no check;
   *  neutral for `manual`. */
  state: PaymentCheckItem['state'];
  request: string;
  document: string;
  /** i18n key of a reason standing in for the values: no invoice, a cash desk that does not do. */
  reasonKey?: string;
  /** i18n key of why it was not checked, or how it was. */
  noteKey?: string;
  /** The model's word on the purpose's subject. */
  comment?: string;
  /** What the request's number is the number of: an i18n key for a kind 1C
   *  sends that we name, else 1C's own word (`basis`). Number row only. */
  basisKey?: string;
  basis?: string;
}

/** The block's content: the rows and what they add up to. */
export interface CheckSummary {
  rows: CheckRow[];
  differ: number;
  unchecked: number;
  /** No invoice to compare and none demanded: finance looks at the request. */
  manual: boolean;
  /** Checked before the check listed every field: only its remarks are known. */
  legacy: boolean;
}

const C = 'paymentRequests.check';

/** 1C's document kinds the block names (`paymentRequests.check.basis.*`). */
const BASIS_KINDS = ['СчетНаОплату', 'ПриобретениеУслуг'];

/** The i18n key of a field the check compares. */
export function fieldKey(field: string): string {
  return `paymentRequests.history.field.${field}`;
}

/** Why a cash desk does not do, as the server names it; another code reads as `other`. */
const SENDER_CODES = ['no_iban'];

function senderReason(code: string | undefined): string {
  return `${C}.sender.${SENDER_CODES.includes(code ?? '') ? code : 'other'}`;
}

/** Left by checks from when an account without payment access counted as a
 *  discrepancy; the badge by the request's status says it now. */
function isNoAccess(x: { field: string; code?: string }): boolean {
  return x.field === 'sender_account' && x.code === 'no_access';
}

function itemRow(it: PaymentCheckItem): CheckRow {
  const row: CheckRow = {
    field: fieldKey(it.field),
    state: it.state,
    request: it.request ?? '',
    document: it.document ?? '',
    comment: it.comment || undefined,
  };
  if (it.field === 'document') {
    row.reasonKey = `paymentRequests.history.document.${it.code ?? ''}`;
    return row;
  }
  if (it.field === 'sender_account') {
    // The cash desk is checked against the bank gateway, not the invoice: one value and what was found.
    if (it.state === 'differ') row.reasonKey = senderReason(it.code);
    else if (it.state === 'ok') row.reasonKey = it.code === 'cash' ? `${C}.sender.cash` : `${C}.sender.ok`;
    else row.reasonKey = `${C}.note.${it.note || 'not_checked'}`;
    return row;
  }
  if (it.field === 'invoice_number' && it.basis && row.request) {
    if (BASIS_KINDS.includes(it.basis)) row.basisKey = `${C}.basis.${it.basis}`;
    else row.basis = it.basis;
  }
  // An unchecked item always says why; a checked one only how, where that matters.
  if (it.state === 'not_checked') row.noteKey = `${C}.note.${it.note || 'not_checked'}`;
  else if (it.note === 'bank_by_iban') row.noteKey = `${C}.note.${it.note}`;
  return row;
}

function remarkRow(m: PaymentRemark): CheckRow {
  const row: CheckRow = { field: fieldKey(m.field), state: 'differ', request: m.request ?? '', document: m.document ?? '' };
  if (m.field === 'document') row.reasonKey = `paymentRequests.history.document.${m.code ?? ''}`;
  else if (m.field === 'sender_account') row.reasonKey = senderReason(m.code);
  return row;
}

/**
 * What the last check of a request found, field by field; null before the
 * request was first checked. A flow checked before the check listed its
 * fields shows its remarks alone.
 */
export function checkSummary(flow: PaymentRequestFlow | undefined): CheckSummary | null {
  if (!flow) return null;
  const legacy = !flow.items?.length;
  const rows = legacy
    ? (flow.remarks ?? []).filter((m) => !isNoAccess(m)).map(remarkRow)
    : flow.items!.filter((it) => !isNoAccess(it)).map(itemRow);
  if (legacy && !flow.remarks?.length && !flow.checkedAt) return null;
  return {
    rows,
    differ: rows.filter((r) => r.state === 'differ').length,
    unchecked: rows.filter((r) => r.state === 'not_checked').length,
    manual: rows.some((r) => r.state === 'manual'),
    legacy,
  };
}
