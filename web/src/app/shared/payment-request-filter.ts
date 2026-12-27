import { PaymentRequestFilter } from './models';

/** The list's filter fields, each as it is spelled in the query string. */
export const FILTER_KEYS = ['q', 'applicant', 'cash', 'status', 'from', 'to', 'mine', 'remarks', 'deleted'] as const;
export type FilterKey = (typeof FILTER_KEYS)[number];

const FLAGS: ReadonlySet<FilterKey> = new Set(['mine', 'remarks', 'deleted']);

/** One field of the filter as query-string text; '' when it filters nothing. */
export function filterParam(f: PaymentRequestFilter, key: FilterKey): string {
  const v = f[key];
  if (FLAGS.has(key)) return v ? '1' : '';
  return typeof v === 'string' ? v.trim() : '';
}

/** The filter with one field read from query-string text. */
export function withFilterParam(f: PaymentRequestFilter, key: FilterKey, value: string): PaymentRequestFilter {
  const v = value.trim();
  if (FLAGS.has(key)) return { ...f, [key]: v === '1' || undefined };
  return { ...f, [key]: v || undefined };
}

/** The filter as query params, empty fields left out: what a link back to the list carries. */
export function filterQuery(f: PaymentRequestFilter): Record<string, string> {
  const out: Record<string, string> = {};
  for (const key of FILTER_KEYS) {
    const v = filterParam(f, key);
    if (v) out[key] = v;
  }
  return out;
}

/** Whether anything narrows the list. */
export function isFiltered(f: PaymentRequestFilter): boolean {
  return FILTER_KEYS.some((key) => filterParam(f, key) !== '');
}
