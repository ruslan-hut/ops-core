import { DsSelectOption } from '../../../ui/primitives/select.component';

/** A Date's month as the YYYY-MM key the module stores and sends. */
export function monthKey(d: Date): string {
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`;
}

/**
 * A month name and year ("November 2026") for a YYYY-MM key, in the
 * language given.
 *
 * Intl's standalone month is the nominative in Ukrainian and Russian, which
 * is what a label wants; the genitive a date format would produce reads as a
 * sentence fragment on its own.
 */
export function monthLabel(key: string, lang: string): string {
  const [y, m] = key.split('-').map(Number);
  if (!y || !m || m < 1 || m > 12) return key;
  const name = new Intl.DateTimeFormat(lang, { month: 'long', timeZone: 'UTC' })
    .format(new Date(Date.UTC(y, m - 1, 1)));
  return `${name.charAt(0).toUpperCase()}${name.slice(1)} ${y}`;
}

/**
 * The months a period picker offers, newest first.
 *
 * Why not `<input type="month">`: the native control prints its text in the
 * BROWSER's locale, so the Ukrainian section read "noviembre de 2026" to
 * anyone whose Chrome runs in Spanish. This list is ours and follows the
 * app's own language.
 *
 * `current` is always in the list, even when it falls outside the window —
 * a month opened from a link must not quietly become another month.
 */
export function monthOptions(
  lang: string,
  current: string,
  back = 15,
  ahead = 3,
): DsSelectOption[] {
  const now = new Date();
  const keys: string[] = [];
  for (let i = ahead; i >= -back; i--) {
    keys.push(monthKey(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + i, 1))));
  }
  if (current && !keys.includes(current)) {
    keys.push(current);
    keys.sort().reverse();
  }
  return keys.map((value) => ({ value, label: monthLabel(value, lang) }));
}

/** The first month the period picker reaches back to (the pult owner, 25.10.2026). */
export const PERIOD_FROM = '2025-01';
/** And the last it reaches ahead to — the whole of 2027, data or not
 *  (the pult owner, 27.10.2026). */
export const PERIOD_TO = '2027-12';

/** What the period list needs said in the app's language. */
export interface PeriodWords {
  /** "Year 2026" in the app's language — a heading over the year's months. */
  year: (year: string) => string;
  /** The "now" mark after the current month. */
  now: string;
  /** "Q4 2026" in the app's language. Given, each year's months are grouped
   *  under their quarters, and a quarter is a choice too — the shipments screen only,
   *  as in the pult. */
  quarter?: (q: number, year: string) => string;
}

/** Whether a period is a whole year (YYYY) rather than a month. */
export function isYearPeriod(period: string): boolean {
  return /^\d{4}$/.test(period);
}

/** Whether a period adds months up — a year or a quarter — and is read
 *  only, as in the pult's isYear. */
export function isSumPeriod(period: string): boolean {
  return isYearPeriod(period) || isQuarterPeriod(period);
}

/** Whether a period is a quarter (YYYY-Qn). */
export function isQuarterPeriod(period: string): boolean {
  return /^\d{4}-Q[1-4]$/.test(period);
}

/** The quarter (YYYY-Qn) a month falls in. */
export function quarterOf(month: string): string {
  return `${month.slice(0, 4)}-Q${Math.floor((+month.slice(5, 7) - 1) / 3) + 1}`;
}

/**
 * The pult's period list: the months that have data from PERIOD_FROM on,
 * plus every month from now to PERIOD_TO for planning ahead, newest first
 * and grouped by year.
 *
 * The year over its months is a choice of its own (value YYYY): as in the
 * pult, it is the sum of those months, read only. `current` is always in the
 * list, as in monthOptions.
 */
export function periodOptions(
  lang: string,
  current: string,
  dataMonths: string[],
  words: PeriodWords,
  today = new Date(),
): DsSelectOption[] {
  // Local, not UTC: the screen's own "this month" is the local one, and the
  // two would disagree in the first and last hours of a month.
  const local = (y: number, mo: number) => monthKey(new Date(Date.UTC(y, mo, 1)));
  const now = local(today.getFullYear(), today.getMonth());
  const set = new Set<string>([now]);
  for (const m of dataMonths) if (/^\d{4}-\d{2}$/.test(m) && m >= PERIOD_FROM) set.add(m);
  for (let i = 0; ; i++) {
    const m = local(today.getFullYear(), today.getMonth() + i);
    if (m > PERIOD_TO) break;
    set.add(m);
  }
  if (/^\d{4}-\d{2}$/.test(current)) set.add(current);

  const out: DsSelectOption[] = [];
  let year = '';
  let quarter = '';
  const quarterLabel = (q: string) => words.quarter!(+q.slice(6), q.slice(0, 4));
  for (const m of [...set].sort().reverse()) {
    if (m.slice(0, 4) !== year) {
      year = m.slice(0, 4);
      out.push({ value: year, label: words.year(year), strong: true });
    }
    if (words.quarter && quarterOf(m) !== quarter) {
      quarter = quarterOf(m);
      out.push({ value: quarter, label: quarterLabel(quarter), strong: true });
    }
    out.push({ value: m, label: monthLabel(m, lang) + (m === now ? words.now : '') });
  }
  if (isYearPeriod(current) && !out.some((o) => o.value === current)) {
    out.push({ value: current, label: words.year(current), strong: true });
  }
  if (words.quarter && isQuarterPeriod(current) && !out.some((o) => o.value === current)) {
    out.push({ value: current, label: quarterLabel(current), strong: true });
  }
  return out;
}

/** A month as a narrow column heading: short name and two-digit year. */
export function monthShort(key: string, lang: string): string {
  const [y, m] = key.split('-').map(Number);
  if (!y || !m) return key;
  const name = new Intl.DateTimeFormat(lang, { month: 'short', timeZone: 'UTC' })
    .format(new Date(Date.UTC(y, m - 1, 1))).replace(/\.$/, '');
  return `${name} ${String(y).slice(2)}`;
}
