import { HttpErrorResponse } from '@angular/common/http';
import type { ParseResult } from './payment-request-parse';

/**
 * A payment request an employee prepares in OpsCore and sends to 1C, which
 * writes and posts it. Shapes mirror api/internal/paymentreq/draft.go; the
 * form context and choice lists are 1C's own JSON, passed through.
 */

/** A value picked from a 1C list: its ref, and the name it had when picked. */
export interface Pick {
  ref: string;
  name?: string;
  /** A counterparty's ЄДРПОУ or РНОКПП as 1C listed it: the duplicate check names the payee by it. */
  code?: string;
}

/** The supplier's document a request pays; date is YYYY-MM-DD. */
export interface DocumentRef {
  number?: string;
  date?: string;
  recipientCode?: string;
}

export type DraftOperation = 'supplier' | 'expense';
export type AnalyticsType = 'counterparty' | 'cost_article';
export type PayMethod = 'account' | 'card' | 'cash' | 'link';
export type DraftStatus = 'draft' | 'queued' | 'sending' | 'sent' | 'dispute';

export interface DraftFields {
  cash?: Pick;
  firm?: Pick;
  operation?: DraftOperation;
  analyticsType?: AnalyticsType;
  analytics?: Pick;
  warehouse?: Pick;
  payMethod?: PayMethod;
  account?: Pick;
  card?: Pick;
  /** The page the money is paid on; only with payMethod link. */
  paymentUrl?: string;
  purpose?: string;
  /** Decimal text with a dot, "1234.50" — never a number. */
  amount?: string;
  comment?: string;
  /** A recipient not in 1C yet, in place of analytics: 1C creates it on send. */
  newSupplier?: NewSupplier;
  /** An IBAN typed for a counterparty from 1C, in place of account. */
  newAccount?: string;
  /** The document this request pays: what the duplicate check compares. */
  document?: DocumentRef;
  /** The parsed document filled this draft: it is sent only with amount, IBAN and code confirmed. */
  fromDocument?: boolean;
  /** The critical values as the author confirmed them against the document. */
  confirmed?: { amount?: string; iban?: string; code?: string };
  /** What the form made of the parsed payee in 1C; dropped with the reading. */
  parseNote?: string;
}

/** A supplier the author typed; which codes a type needs is 1C's rule. */
export interface NewSupplier {
  type?: Pick;
  kind?: Pick;
  name?: string;
  fullName?: string;
  code?: string;
  inn?: string;
  phone?: string;
  iban?: string;
}

/** A code-side check of one typed value. */
export type ValueCheck = 'passed' | 'failed' | 'skipped';

/** Finance's cases for a typed supplier (existing, add_account, conflict, candidates, new). */
export type SupplierOutcome = 'existing' | 'add_account' | 'conflict' | 'candidates' | 'new';

export interface SupplierCheck {
  code: ValueCheck;
  iban: ValueCheck;
  /** Absent when a checksum failed and 1C was not asked. */
  outcome?: SupplierOutcome;
  /** The counterparty to pick instead, when the author may use it. */
  counterparty?: Pick;
  candidates?: Pick[];
}

/** An IBAN typed for a counterparty from 1C: new, already its own, or another's. */
export interface IbanCheck {
  checksum: ValueCheck;
  owner?: 'new' | 'same' | 'other';
}

export interface DraftFieldError {
  /** A form field name, "pay_method" from 1C, or "" for the whole request. */
  field: string;
  /** A local code (required / invalid / too_long) or 1C's own text. */
  message: string;
}

export interface Draft extends DraftFields {
  id: string;
  status: DraftStatus;
  /** The last reading of the draft's document; gone once a file is taken off. */
  parse?: ParseResult;
  errors?: DraftFieldError[];
  lastError?: string;
  attempts?: number;
  nextAttemptAt?: string;
  onecRef?: string;
  onecNumber?: string;
  /** 1C answered with a request an earlier, unanswered send had made: the later edits may not be in it. */
  editsUnconfirmed?: boolean;
  /** The appeal to finance: open while the draft waits (status dispute), then resolved with the decision. */
  dispute?: DraftDispute;
  /** What 1C did with the counterparty's card on Send (analytics.fill). */
  fill?: FillResult;
  sentAt?: string;
  createdAt: string;
  updatedAt: string;
}

/** Live requests to the same recipient for the same amount: a warning, not a duplicate. */
export interface SimilarRequests {
  /** Those the caller may open. */
  matches: { ref: string; number: string; date: string; status: string }[];
  /** Those the caller may not see, as a count only. */
  hidden: number;
  /** How many days back were searched. */
  days: number;
}

/** Earlier requests that carried the same document (payee code + number + date). */
export interface DuplicateRequests {
  /** Those the caller may open: their own draft, or a request in the mirror. */
  matches: { kind: 'draft' | 'request'; id: string; number?: string; date?: string; status: string }[];
  /** Those the caller may not see, as a count only. */
  hidden: number;
}

/** What the duplicate check asks with. */
export interface DuplicateQuery {
  number: string;
  date: string;
  code?: string;
  counterparty?: string;
  name?: string;
  draft?: string;
}

/**
 * The code a counterparty is known by: ЄДРПОУ, else a person's РНОКПП (10
 * digits — a 12-digit ІПН is a VAT number, not a payee's code).
 */
export function counterpartyCode(item: { edrpou?: string; inn?: string } | undefined): string | undefined {
  const edrpou = item?.edrpou?.replace(/\s+/g, '');
  if (edrpou) return edrpou;
  const inn = item?.inn?.replace(/\s+/g, '');
  return inn && /^\d{10}$/.test(inn) ? inn : undefined;
}

export interface FormCash {
  ref: string;
  name: string;
  firm?: Pick;
  currency?: Pick;
  default?: boolean;
}

export interface FormOperation {
  code: DraftOperation;
  name: string;
  analytics: AnalyticsType;
}

export interface FormReason {
  code: string;
  message: string;
}

export interface FormContext {
  employee?: Pick;
  user?: Pick | null;
  unit?: Pick | null;
  cash?: FormCash[];
  firms?: Pick[];
  operations?: FormOperation[];
  base_currency?: Pick;
  can_submit?: boolean;
  reasons?: FormReason[];
}

export type ChoiceKind =
  | 'counterparty' | 'account' | 'card' | 'cost_article' | 'warehouse' | 'pay_method'
  | 'enterprise_type' | 'supplier_kind' | 'supplier_fields';

/** One row of a 1C choice list; which fields are set depends on the kind. */
export interface ChoiceItem {
  ref?: string;
  code?: string;
  name: string;
  full_name?: string;
  edrpou?: string;
  inn?: string;
  kind?: string;
  iban?: string;
  bank?: string;
  mfo?: string;
  owner?: Pick;
  main?: boolean;
  last4?: string;
  group?: Pick | null;
  /** supplier_fields: which field (code, inn, iban) a type shows and whether it is required. */
  field?: 'code' | 'inn' | 'iban';
  required?: boolean;
  title?: string;
  hint?: string;
  placeholder?: string;
}

/** Statuses after Send: the draft belongs to the sender (and then 1C). */
export function draftLocked(status: DraftStatus | undefined): boolean {
  return !!status && status !== 'draft';
}

/** Waiting for 1C: either in the queue or being sent right now. */
export function draftPending(status: DraftStatus | undefined): boolean {
  return status === 'queued' || status === 'sending';
}

const AMOUNT_RE = /^(\d{1,10})(?:\.(\d{0,2}))?$/;

/**
 * The amount as the API takes it: digits, a dot, at most two decimals, padded
 * to two ("1 234,5" → "1234.50"). Spaces are dropped and a comma reads as the
 * dot. null when the text is not such an amount or is zero; never goes
 * through a number, so nothing is rounded.
 */
export function normalizeAmount(text: string | null | undefined): string | null {
  const s = (text ?? '').replace(/[\s  ]/g, '').replace(',', '.');
  const m = AMOUNT_RE.exec(s);
  if (!m) return null;
  const whole = m[1].replace(/^0+(?=\d)/, '');
  const cents = (m[2] ?? '').padEnd(2, '0');
  if (/^0+$/.test(whole) && cents === '00') return null;
  return `${whole}.${cents}`;
}

/**
 * What goes to the server for the amount field on save: the normalised amount
 * when the text is one, otherwise the text itself with a dot (so the draft
 * keeps what was typed and Send reports it as invalid). Empty stays empty.
 */
export function amountForSave(text: string | null | undefined): string {
  const s = (text ?? '').trim();
  if (!s) return '';
  return normalizeAmount(s) ?? s.replace(',', '.');
}

/** A payment link as a clickable address, or '' — only http(s), so a typed javascript: never becomes one. */
export function paymentHref(url: string | null | undefined): string {
  const u = (url ?? '').trim();
  return /^https?:\/\/\S+$/i.test(u) ? u : '';
}

/** A draft's appeal to finance (case 4): the recipient points at another counterparty in 1C. */
export interface DraftDispute {
  reason?: 'supplier_conflict' | 'iban_other';
  status: 'open' | 'resolved';
  number?: string;
  comment?: string;
  openedAt?: string;
  resolvedAt?: string;
}

/** 1C's answer to analytics.fill: written into the card, kept as the card had it, refused. */
export interface FillResult {
  filled?: string[];
  mismatches?: { field: string; card: string; sent: string }[];
  errors?: DraftFieldError[];
}

/** The i18n key naming a card field of analytics.fill (edrpou, inn, full_name). */
export function fillFieldKey(field: string): string {
  const name = field.replace(/^analytics\.fill\./, '');
  const key = ({ edrpou: 'edrpou', inn: 'inn', full_name: 'fullName' } as Record<string, string>)[name];
  return key ? 'paymentRequests.form.fill.field.' + key : '';
}

/** 1C's field names that differ from the form's. */
const ONEC_FIELDS: Record<string, string> = { pay_method: 'payMethod', payment_url: 'paymentUrl' };

/** The form field an error belongs to: 1C writes pay_method / payment_url, the local check payMethod / paymentUrl. */
export function errorField(field: string): string {
  return ONEC_FIELDS[field] ?? field;
}

/** The fields the form shows an error next to; anything else is general. */
export const FORM_FIELDS = [
  'cash', 'firm', 'operation', 'analytics', 'warehouse', 'payMethod',
  'account', 'card', 'paymentUrl', 'purpose', 'amount', 'comment', 'files',
  'supplier', 'supplier.type', 'supplier.kind', 'supplier.name', 'supplier.full_name',
  'supplier.code', 'supplier.inn', 'supplier.phone', 'supplier.iban',
] as const;

/** Errors grouped by form field; "" holds the ones about the whole request. */
export function groupErrors(errors: readonly DraftFieldError[] | undefined): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  for (const e of errors ?? []) {
    const f = errorField(e.field ?? '');
    const key = (FORM_FIELDS as readonly string[]).includes(f) ? f : '';
    (out[key] ??= []).push(e.message);
  }
  return out;
}

/**
 * What shows under the files field: the archive block, when it is there, says
 * itself that the documents are several suppliers', with their number.
 */
export function filesFieldErrors(messages: readonly string[], archiveShown: boolean): string[] {
  return messages.filter((m) => !(archiveShown && m === 'several_suppliers'));
}

/**
 * The errors still about what is on screen. `at` holds each field's value as
 * it was when the errors came, `now` as it is: an error on a field whose value
 * changed since is gone until the next save or send. Errors on fields the
 * form does not track (and general ones) stay.
 */
export function liveErrors(
  errors: readonly DraftFieldError[],
  at: Readonly<Record<string, string>>,
  now: Readonly<Record<string, string>>,
): DraftFieldError[] {
  return errors.filter((e) => {
    const f = errorField(e.field ?? '');
    return !Object.prototype.hasOwnProperty.call(now, f) || now[f] === at[f];
  });
}

const LOCAL_CODES: Record<string, string> = {
  required: 'required', invalid: 'invalid', too_long: 'tooLong', gave_up: 'gaveUp',
  checksum: 'checksum', new_supplier_card: 'newSupplierCard', unconfirmed: 'unconfirmed', bad_type: 'badType',
  several_suppliers: 'severalSuppliers', bad_url: 'badUrl',
};

/** The i18n key for a code the server sets (local check, gave_up); undefined for 1C's text, shown as is. */
export function errorMessageKey(message: string): string | undefined {
  const key = LOCAL_CODES[message];
  return key ? 'paymentRequests.form.error.' + key : undefined;
}

/**
 * The text to search a 1C list with, or null while it is too short to ask:
 * two letters of a name, three digits of a code or phone, or an IBAN. An
 * account is searched without an owner only by IBAN.
 */
export function choiceQuery(kind: ChoiceKind, raw: string): string | null {
  const q = raw.trim();
  const compact = q.replace(/[\s()+-]/g, '');
  const iban = /^[A-Za-z]{2}\d{2}[A-Za-z0-9]{11,}$/.test(compact);
  if (kind === 'account') return iban ? compact.toUpperCase() : null;
  if (iban) return compact.toUpperCase();
  if (/^\d+$/.test(compact)) return compact.length >= 3 ? compact : null;
  return q.length >= 2 ? q : null;
}

/** Accounts and cards with the main one first, the rest in 1C's order. */
export function mainFirst<T extends { main?: boolean }>(items: readonly T[]): T[] {
  return [...items.filter((i) => i.main), ...items.filter((i) => !i.main)];
}

export const FILE_LIMITS = { count: 10, fileBytes: 10 * 1024 * 1024, totalBytes: 25 * 1024 * 1024 };

/**
 * What a payment request's file may be, agreed with 1C: what the request's
 * page shows and the invoice parser reads (files.PaymentDocument on the
 * server), and a ZIP of them, which the server lays out into files of their own.
 */
export const PAYMENT_FILE_ACCEPT = '.pdf,.jpg,.jpeg,.png,.p7s,.zip';
const PAYMENT_FILE_MIMES = new Set(['application/pdf', 'image/jpeg', 'image/png', 'application/pkcs7-mime', 'application/zip']);

/** The first limit the attached files break (checked by the server at Send), or undefined. */
export function fileLimitProblem(
  files: readonly { sizeBytes: number; mimeType: string }[],
): 'type' | 'count' | 'size' | 'total' | undefined {
  if (files.some((f) => !PAYMENT_FILE_MIMES.has(f.mimeType))) return 'type';
  const sizes = files.map((f) => f.sizeBytes);
  if (sizes.length > FILE_LIMITS.count) return 'count';
  if (sizes.some((s) => s > FILE_LIMITS.fileBytes)) return 'size';
  if (sizes.reduce((a, b) => a + b, 0) > FILE_LIMITS.totalBytes) return 'total';
  return undefined;
}

/** Why the form cannot be used, from an error of the context call. */
export type FormUnavailable = 'disabled' | 'unavailable' | 'forbidden' | 'noEmployee' | 'onec' | 'failed';

export function formUnavailable(err: unknown): FormUnavailable {
  const e = err as HttpErrorResponse;
  const code: string = e?.error?.code ?? '';
  if (code === 'onec_disabled') return 'disabled';
  if (code === 'onec_unavailable') return 'unavailable';
  if (code === 'no_employee') return 'noEmployee';
  if (code === 'forbidden' || e?.status === 403) return 'forbidden';
  if (code.startsWith('onec_')) return 'onec';
  return 'failed';
}

/** The server's message for a 1C answer, shown as 1C wrote it. */
export function errorText(err: unknown): string {
  return (err as HttpErrorResponse)?.error?.error ?? '';
}

/** The chip colour of a draft's status. */
export function draftStatusToken(status: DraftStatus): string {
  switch (status) {
    case 'sent': return 'done';
    case 'queued':
    case 'sending':
    case 'dispute': return 'awaiting_review';
    default: return 'draft';
  }
}
