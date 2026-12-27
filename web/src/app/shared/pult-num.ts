/**
 * Marketing · the pult's parseNum: a number as the team types it — «32 000»,
 * «0,14», «1.200.000», «32 тис.», «1,5 млн», «32k». Empty or not a number is
 * null. It lives in shared/ because it matches Cyrillic, which the features/
 * guard keeps out of feature code.
 */
export function parsePultNum(v: string | null | undefined): number | null {
  let s = (v ?? '').trim().toLowerCase().replace(/\s/g, '');
  if (!s) return null;
  let mul = 1;
  if (/(млн|m)$/.test(s)) {
    mul = 1e6;
    s = s.replace(/(млн|m)$/, '');
  } else if (/(тис\.?|тыс\.?|k|к)$/.test(s)) {
    mul = 1e3;
    s = s.replace(/(тис\.?|тыс\.?|k|к)$/, '');
  }
  s = s.replace(/[^0-9.,-]/g, '');
  if (/^\d{1,3}(\.\d{3})+$/.test(s)) s = s.replace(/\./g, '');
  s = s.includes(',') && s.includes('.') ? s.replace(/,/g, '') : s.replace(',', '.');
  const n = parseFloat(s);
  return Number.isNaN(n) ? null : n * mul;
}
