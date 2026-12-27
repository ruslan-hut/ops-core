import { CountryNote, PeriodBudget } from '../../state/influence-goals.store';
import { countryName, fmt1, fmtN, numOnly } from './ad-table';
import { isSumPeriod, monthKey } from './month-options';

/** The countries the pult offers, in its order (its COUNTRIES). */
export const PULT_COUNTRIES = [
  'UA', 'PL', 'DE', 'CZ', 'SK', 'RO', 'MD', 'LT', 'LV', 'EE', 'HU', 'BG', 'GR', 'HR', 'RS',
  'SI', 'AT', 'CH', 'IT', 'ES', 'PT', 'FR', 'BE', 'NL', 'IE', 'GB', 'SE', 'NO', 'DK', 'FI',
  'US', 'CA', 'KZ', 'GE', 'AZ', 'AM', 'TR', 'IL', 'AE', 'CY', 'MT', 'LU', 'UZ', 'SA', 'QA',
  'KW', 'AU', 'NZ', 'MX', 'BR', 'AR', 'JP', 'KR', 'IN', 'ZA',
] as const;

/** The month n months away from a YYYY-MM key. */
export function shiftMonth(month: string, n: number): string {
  const [y, m] = month.split('-').map(Number);
  return monthKey(new Date(Date.UTC(y, m - 1 + n, 1)));
}

/** The first month of the quarter a month falls in. */
export function quarterStart(month: string): string {
  return shiftMonth(month, -((+month.slice(5, 7) - 1) % 3));
}

/** The months the form offers: the quarter before this one and a year on. */
export function periodMonths(month: string): string[] {
  const start = quarterStart(month);
  return Array.from({ length: 15 }, (_, k) => shiftMonth(start, k - 3));
}

/** The period budget a country's month came from, the pult's qOf. */
export function budgetOf(list: readonly PeriodBudget[], month: string, country: string): PeriodBudget | null {
  return list.find((q) => q.country === country && q.months.includes(month)) ?? null;
}

/** The period budgets within three months of this one, by country name. */
export function budgetsNear(list: readonly PeriodBudget[], month: string): PeriodBudget[] {
  const from = shiftMonth(month, -3), to = shiftMonth(month, 3);
  return list.filter((q) => q.months.some((m) => m >= from && m <= to))
    .sort((a, b) => countryName(a.country).localeCompare(countryName(b.country), 'uk'));
}

/** A country's written comments, month by month. */
export function notesOf(list: readonly CountryNote[], country: string): CountryNote[] {
  return list.filter((n) => n.country === country && n.text.trim())
    .sort((a, b) => a.month.localeCompare(b.month));
}

/** The comment cell's line; a year names the month of each. */
export function noteLine(list: readonly CountryNote[], period: string, label: (month: string) => string): string {
  const year = isSumPeriod(period);
  return list.map((n) => (year ? label(n.month) + ': ' : '') + n.text.trim()).join(' · ');
}

/** A sum with its currency, the pult's fmtMoney. */
export function fmtMoney(v: number, currency: string): string {
  return `${numOnly(v)} ${currency}`;
}

/** Whole up to ten thousand, then thousands and millions: the pult's fmtK. */
export function fmtK(v: number, words: { thousand: string; mln: string }): string {
  const a = Math.abs(v);
  if (a >= 1e6) return `${fmt1(v / 1e6)} ${words.mln}`;
  if (a >= 1e4) return `${fmt1(v / 1e3)} ${words.thousand}`;
  return fmtN(v);
}

/** A moment as the pult writes it, local time: 25.10.2026 12:10. */
export function fmtDT(iso: string | undefined): string {
  const d = new Date(iso ?? '');
  if (Number.isNaN(d.getTime())) return '—';
  const p = (n: number): string => String(n).padStart(2, '0');
  return `${p(d.getDate())}.${p(d.getMonth() + 1)}.${d.getFullYear()} ${p(d.getHours())}:${p(d.getMinutes())}`;
}
