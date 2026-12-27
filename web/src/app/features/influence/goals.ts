import { fmtN } from './ad-table';

const NF2 = new Intl.NumberFormat('uk-UA', { minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** A goal price, always with two decimals: 0,20. */
export function fmtCpv2(v: number): string {
  return NF2.format(v);
}

/** A typed number: spaces, a decimal comma, a thousand or million suffix in Ukrainian, Russian or Latin. Null is an
 *  empty cell, undefined what is not a non-negative number. */
export function parseNum(raw: string): number | null | undefined {
  let s = raw.trim().toLowerCase().replace(/[\s  ]/g, '');
  if (!s) return null;
  let mul = 1;
  const unit = /(\u043C\u043B\u043D|m|\u0442\u0438\u0441\.?|\u0442\u044B\u0441\.?|k|\u043A)$/.exec(s);
  if (unit) {
    mul = unit[1] === 'm' || unit[1].startsWith('\u043C') ? 1e6 : 1e3;
    s = s.slice(0, -unit[1].length);
  }
  if (/^\d{1,3}(\.\d{3})+$/.test(s)) s = s.replace(/\./g, '');
  s = s.includes(',') && s.includes('.') ? s.replace(/,/g, '') : s.replace(',', '.');
  return /^(\d+\.?\d*|\.\d+)$/.test(s) ? Number(s) * mul : undefined;
}

/** The plan table's rows in the plan's order (▲ ▼), the rest after it by
 *  name — the pult's cSort. */
export function orderRows<T extends { country?: string }>(rows: readonly T[], order: readonly string[] | undefined, nameOf: (c: string) => string): T[] {
  const at = (c: string) => { const k = (order ?? []).indexOf(c); return k < 0 ? 999 : k; };
  return [...rows].sort((a, b) => at(a.country!) - at(b.country!) || nameOf(a.country!).localeCompare(nameOf(b.country!), 'uk'));
}

/** The order after a country moves one place up (-1) or down (1) among the
 *  table's countries — the pult's planMove; null when it can't move. */
export function moveCountry(list: readonly string[], c: string, dir: -1 | 1): string[] | null {
  const i = list.indexOf(c), j = i + dir;
  if (i < 0 || j < 0 || j >= list.length) return null;
  const out = [...list];
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

export interface PctCell {
  /** '' for no figure: the cell shows a dash. */
  text: string;
  tone: 'up' | 'dn' | '';
}

/** A "% done" cell, the pult's pctTd: views and bloggers are green
 *  from 100 %; a price is green up to 100 % and red above it. */
export function pctCell(v: number | null | undefined, costLike: boolean): PctCell {
  if (v == null || !Number.isFinite(v)) return { text: '', tone: '' };
  const tone = costLike ? (v > 1.005 ? 'dn' : 'up') : (v >= 0.995 ? 'up' : '');
  return { text: `${fmtN(v * 100)} %`, tone };
}
