/** The clock 1C runs on: a request's history reads the same as in 1C, whatever the browser's zone. */
export const ONEC_TIME_ZONE = 'Europe/Kyiv';

/**
 * Not one of 1C's statuses: the mark a request gets when 1C marks it for
 * deletion. Red, like a refusal.
 */
export const DELETED_STATUS = 'deleted';

/**
 * The status names 1C sends, mapped to the shared chip colours. These are wire
 * codes rather than text for people, whose labels live in the dictionaries.
 */
const STATUS_TOKENS: Record<string, string> = {
  'Подготовка': 'draft',
  'Доработка': 'review',
  'Утверждено': 'ready',
  'ПринятоКОплате': 'done',
  'Отказано': 'blocked',
  [DELETED_STATUS]: 'blocked',
};

/** A status 1C adds later has no colour here and still shows, by its own name. */
export function paymentStatusToken(status: string): string | undefined {
  return STATUS_TOKENS[status];
}

/** A status's label; one 1C adds later goes by its own name. `translate` answers an unknown key with the key. */
export function paymentStatusLabel(status: string, translate: (key: string) => string): string {
  const key = 'paymentRequests.status.' + status;
  const text = translate(key);
  return text === key ? status : text;
}

/** Statuses in the order a request goes through them, unknown ones last. */
export function sortPaymentStatuses(statuses: readonly string[]): string[] {
  const known = Object.keys(STATUS_TOKENS);
  const at = (s: string) => (known.includes(s) ? known.indexOf(s) : known.length);
  return [...statuses].sort((a, b) => at(a) - at(b) || a.localeCompare(b));
}

/** Whether 1C marked the request for deletion. A row without the field is live. */
export function isDeletedRequest(q: { active?: boolean }): boolean {
  return q.active === false;
}

/** The status a request shows: the deletion mark wins over 1C's last status. */
export function paymentDisplayStatus(q: { status: string; active?: boolean }): string {
  return isDeletedRequest(q) ? DELETED_STATUS : q.status;
}

/**
 * Groups 1C's decimal text for the reader's locale without passing it through a
 * number, because money must not pick up float rounding on its way to the screen.
 * Kopecks always show as two digits; more digits than that are kept, not rounded.
 * Text that is not a plain decimal is shown as it came.
 */
export function formatAmount(amount: string | undefined, locale: string): string {
  if (!amount) return '';
  const m = /^(-?)(\d+)(?:\.(\d+))?$/.exec(amount.trim());
  if (!m) return amount;
  const parts = new Intl.NumberFormat(locale).formatToParts(1234567.5);
  const group = parts.find((p) => p.type === 'group')?.value ?? ' ';
  const decimal = parts.find((p) => p.type === 'decimal')?.value ?? '.';
  const whole = m[2].replace(/\B(?=(\d{3})+(?!\d))/g, group);
  return m[1] + whole + decimal + (m[3] ?? '').padEnd(2, '0');
}

/**
 * The catalogs 1C allows in the request's recipient field, other than a
 * counterparty. A counterparty, an empty kind or a catalog added later read as a
 * plain recipient.
 */
const RECIPIENT_KINDS: Record<string, string> = {
  'СтатьиЗатрат': 'costArticle',
  'РасчетныеСчета': 'account',
  'Склады': 'warehouse',
  'Сотрудники': 'employee',
  'Кассы': 'cash',
  'Налоги': 'tax',
};

/** The i18n key naming what the recipient field holds, when it is not a payee. */
export function recipientKindKey(kind: string | undefined): string | undefined {
  const name = kind ? RECIPIENT_KINDS[kind] : undefined;
  return name ? 'paymentRequests.recipientKind.' + name : undefined;
}
