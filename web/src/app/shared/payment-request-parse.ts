import { DraftFields, ValueCheck, normalizeAmount } from './payment-request-draft';

/** How a value was read off the document. */
export type ParseSource = 'qr' | 'pdf_text' | 'model';

export interface ParsedField {
  value: string;
  source: ParseSource;
  check?: ValueCheck;
}

/** What POST /payment-request-drafts/{id}/parse answers. Nothing is saved by it. */
export interface ParseResult {
  method: ParseSource | 'none';
  methods: ParseSource[];
  documentNumber?: ParsedField;
  documentDate?: ParsedField;
  recipientName?: ParsedField;
  recipientCode?: ParsedField;
  iban?: ParsedField;
  amount?: ParsedField;
  currency?: ParsedField;
  purpose?: ParsedField;
  files: number;
  pages: number;
  signed?: boolean;
  multipleInvoices?: boolean;
  notInvoice?: boolean;
  modelSkipped?: string;
}

/** The form's fields a parse fills straight in; the payee goes through 1C's matching. */
export type FillKey = 'docNumber' | 'docDate' | 'docCode' | 'amount' | 'purpose';

export type FormText = Record<FillKey, string>;

/**
 * How one read value stands against the form: the field is empty (a value
 * is filled only into an empty field), holds the same, or holds another —
 * which is shown, never overwritten (case 3).
 */
export type FillState = 'empty' | 'same' | 'differs';

export interface FillRow {
  key: FillKey;
  value: string;
  source: ParseSource;
  check?: ValueCheck;
  state: FillState;
  /** The form's value when it differs. */
  current?: string;
}

const PARSED: Record<FillKey, keyof ParseResult> = {
  docNumber: 'documentNumber',
  docDate: 'documentDate',
  docCode: 'recipientCode',
  amount: 'amount',
  purpose: 'purpose',
};

/** Values as compared: no whitespace or case; an amount by its value. */
export function sameValue(key: FillKey | 'iban', a: string, b: string): boolean {
  if (key === 'amount') {
    const x = normalizeAmount(a);
    return x !== null && x === normalizeAmount(b);
  }
  const norm = (s: string) => s.replace(/\s+/g, '').toLowerCase();
  return norm(a) === norm(b);
}

/**
 * The plan for the fields a parse fills directly: what goes into an empty
 * field and how each read value stands against the form. A value whose check
 * failed is shown but not filled in — the author types the right one.
 */
export function fillPlan(res: ParseResult, form: FormText, maxPurpose: number): { fill: Partial<FormText>; rows: FillRow[] } {
  const fill: Partial<FormText> = {};
  const rows: FillRow[] = [];
  for (const key of Object.keys(PARSED) as FillKey[]) {
    const f = res[PARSED[key]] as ParsedField | undefined;
    if (!f?.value) continue;
    const value = key === 'purpose' ? f.value.slice(0, maxPurpose) : f.value;
    const current = form[key].trim();
    let state: FillState;
    if (!current) {
      state = 'empty';
      if (f.check !== 'failed') fill[key] = key === 'amount' ? normalizeAmount(value) ?? value : value;
    } else {
      state = sameValue(key, current, value) ? 'same' : 'differs';
    }
    rows.push({ key, value, source: f.source, check: f.check, state, current: state === 'differs' ? current : undefined });
  }
  return { fill, rows };
}

/** Whether the document carries a payee to look for in 1C. */
export function hasPayee(res: ParseResult): boolean {
  return !!(res.recipientCode?.value || res.iban?.value || res.recipientName?.value);
}

/** The values a document-filled request is confirmed by (the server's `critical`). */
export interface Critical {
  amount: string;
  iban: string;
  code: string;
}

/** Mirrors DraftFields.critical in internal/paymentreq/confirm.go. */
export function criticalOf(f: DraftFields): Critical {
  let iban = '';
  if (f.payMethod === 'account') {
    // As the server's Normalize: a typed account belongs to a counterparty only.
    const typed = f.analyticsType === 'counterparty' ? f.newAccount : '';
    iban = f.newSupplier ? f.newSupplier.iban ?? '' : typed || f.account?.name || '';
  }
  let code = '';
  if (f.document?.recipientCode) code = f.document.recipientCode;
  else if (f.newSupplier) code = f.newSupplier.code ?? '';
  else if (f.analyticsType === 'counterparty') code = f.analytics?.code ?? '';
  return {
    amount: normalizeAmount(f.amount) ?? '',
    iban: iban.replace(/\s+/g, '').toUpperCase(),
    code: code.replace(/\s+/g, ''),
  };
}

/** Which critical values are still to be confirmed. */
export function unconfirmedOf(c: Critical, confirmed: Partial<Critical> | undefined): (keyof Critical)[] {
  const out: (keyof Critical)[] = [];
  if (!c.amount || normalizeAmount(confirmed?.amount) !== c.amount) out.push('amount');
  if (c.iban && (confirmed?.iban ?? '').replace(/\s+/g, '').toUpperCase() !== c.iban) out.push('iban');
  if (c.code && (confirmed?.code ?? '').replace(/\s+/g, '') !== c.code) out.push('code');
  return out;
}
