import { Ad } from '../../state/influence.store';
import { AdSortKey, sortAds } from './ad-sort';

/**
 * Marketing · the «who does the ad / report» table, shaped the way the pult draws it.
 *
 * The table is the pult's: countries one after another in the order of their
 * Ukrainian names, a blogger's ads together, the blogger numbered once within
 * the country (the last number is the country's «planned bloggers»), and a
 * cancelled ad not shown at all — the pult's planLines leave it out. The
 * numbers are written with the pult's own formatters, always in Ukrainian
 * digits: the screen is a copy of the pult, not a translation of it.
 */

/** One row of the table. */
export interface AdTableRow {
  ad: Ad;
  /** The blogger's number within the country; null for their next ads. */
  n: number | null;
  /** The first row of a country that is not the first of the table. */
  groupStart: boolean;
  /** An ad moved out of the month into another: a grey row at the bottom
   *  of its country, not numbered and counted nowhere here. */
  moved?: boolean;
}

const countryNames = (() => {
  try {
    return new Intl.DisplayNames(['uk'], { type: 'region' });
  } catch {
    return null;
  }
})();

/** A country's Ukrainian name, the key the pult orders countries by. */
export function countryName(code: string): string {
  if (!code) return '';
  try {
    return countryNames?.of(code) ?? code;
  } catch {
    return code;
  }
}

/** The month's live ads as the table reads them. */
export function tableRows(ads: readonly Ad[], key: AdSortKey): AdTableRow[] {
  const byCountry = new Map<string, Ad[]>();
  const movedBy = new Map<string, Ad[]>();
  for (const ad of ads) {
    if (ad.stage === 'cancelled') continue;
    const c = ad.country || '';
    const into = ad.movedOut ? movedBy : byCountry;
    const list = into.get(c);
    if (list) list.push(ad); else into.set(c, [ad]);
    if (!byCountry.has(c)) byCountry.set(c, []);
  }
  const countries = [...byCountry.keys()].sort(
    (a, b) => countryName(a).localeCompare(countryName(b), 'uk') || a.localeCompare(b));

  const out: AdTableRow[] = [];
  for (const c of countries) {
    let n = 0;
    let prev = '';
    // Within a blogger the pult reads rows by the plan date, and rows with
    // the same date in the order it stored them — its ids are that order.
    const inOrder = [...byCountry.get(c)!].sort(
      (x, y) => (x.plannedDate || '').localeCompare(y.plannedDate || '')
        || (x.sourceId || x.id).localeCompare(y.sourceId || y.id, undefined, { numeric: true }));
    sortAds(inOrder, key).forEach((ad, k) => {
      const same = ad.bloggerId === prev;
      if (!same) n++;
      prev = ad.bloggerId;
      out.push({ ad, n: same ? null : n, groupStart: k === 0 && out.length > 0 });
    });
    (movedBy.get(c) ?? []).forEach((ad, k) => {
      out.push({ ad, n: null, groupStart: k === 0 && inOrder.length === 0 && out.length > 0, moved: true });
    });
  }
  return out;
}

const NF0 = new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 0 });
const NF1 = new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 1 });
const NF2 = new Intl.NumberFormat('uk-UA', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const NFM = new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 2 });
const NFS = new Intl.NumberFormat('uk-UA', { maximumSignificantDigits: 2 });
const DASH = '—';

/** Whole numbers: views, counts. */
export function fmtN(n: number | null | undefined): string {
  return n == null || Number.isNaN(n) ? DASH : NF0.format(n);
}

/** One decimal: ER, marks, the score. */
export function fmt1(n: number | null | undefined): string {
  return n == null || Number.isNaN(n) ? DASH : NF1.format(n);
}

/** Sums of money: up to two decimals, no trailing zeros (1 170 · 8,5). */
export function fmtSum(n: number | null | undefined): string {
  return n == null || Number.isNaN(n) ? DASH : NFM.format(n);
}

/** A price, the pult's numOnly: whole from a thousand, two decimals from
 *  one, two significant digits below it. */
export function numOnly(n: number | null | undefined): string {
  if (n == null || Number.isNaN(n)) return DASH;
  const a = Math.abs(n);
  if (a >= 1000) return NF0.format(n);
  if (a >= 1) return NF2.format(n);
  return a === 0 ? '0' : NFS.format(n);
}

/** A share as a whole percent: 0.5 → «50 %». */
export function fmtPct(n: number | null | undefined): string {
  return n == null || !Number.isFinite(n) ? DASH : NF0.format(n * 100) + ' %';
}

/** A day as the table writes it: dd.mm. */
export function fmtDs(iso: string | null | undefined): string {
  return iso && iso.length >= 10 ? `${iso.slice(8, 10)}.${iso.slice(5, 7)}` : DASH;
}

/** The window an ad is planned to come out in, «01–30.11», the pult's
 *  winTxt: from the plan's first day (else the first of its month) to the
 *  planned date (else the month's end). */
export function planWindow(month: string, plannedDate?: string | null, planFrom?: string | null): string {
  if (!/^\d{4}-\d{2}$/.test(month || '')) return plannedDate ? `${DASH}${fmtDs(plannedDate)}` : DASH;
  const from = planFrom && planFrom.length >= 10 ? planFrom.slice(0, 10) : month + '-01';
  const to = plannedDate && plannedDate.length >= 10 ? plannedDate.slice(0, 10) : monthEnd(month);
  return from.slice(0, 7) === to.slice(0, 7) ? `${from.slice(8, 10)}–${fmtDs(to)}` : `${fmtDs(from)}–${fmtDs(to)}`;
}

function monthEnd(month: string): string {
  const [y, m] = month.split('-').map(Number);
  const last = new Date(Date.UTC(y, m, 0)).getUTCDate();
  return `${month}-${String(last).padStart(2, '0')}`;
}

/** The score pill's tone: 7 and up good, 5 and up middling, below bad. */
export function scoreTone(v: number): 'ok' | 'warn' | 'bad' {
  return v >= 7 ? 'ok' : v >= 5 ? 'warn' : 'bad';
}

/** The stage select's tone, the pult's STAGE_CLS. */
export function stageTone(stage: string): string {
  switch (stage) {
    case 'agreed': case 'brief': case 'shipped': return 'acc';
    case 'published': return 'ok';
    case 'evaluated': return 'dark';
    case 'planned': return 'none';
    default: return '';
  }
}

/** Ukrainian plural form: one (1, 21), few (2–4, 22–24), many. */
export function pluralUk(n: number): 'one' | 'few' | 'many' {
  const d = n % 10, h = n % 100;
  if (d === 1 && h !== 11) return 'one';
  if (d >= 2 && d <= 4 && (h < 10 || h >= 20)) return 'few';
  return 'many';
}
