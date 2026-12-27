export type List = 'contentNew' | 'contentOrders' | 'contentTiktok';
export type Channel = Exclude<List, 'contentNew'>;
export const statuses = ['todo', 'ordered', 'received'] as const;
export type Status = typeof statuses[number];
export interface ContentRow {
  id: string;
  name: string;
  createdAt?: string;
  types?: string[];
  nuances?: string;
  sample?: 'ready' | 'planned';
  sampleAt?: string;
  pos?: string;
  newId?: string;
  isNew?: boolean;
  status?: Status;
  date?: string;
  sum?: number | null;
  paidAt?: string;
  comment?: string;
  tgShared?: boolean;
  driveShared?: boolean;
  tgSharedAt?: string;
  driveSharedAt?: string;
  file?: string;
}

export const standardTypes = ['Фото на сайт', 'Палітра', 'Фото на нігтях', 'Відео (майстер-клас)', 'Фото в банці'];
export function today(d = new Date()): string {
  return [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-');
}
export const orderMonth = (r: ContentRow, day: string) => (r.date || r.createdAt || day).slice(0, 7);
export const spendMonth = (r: ContentRow, day: string) => r.paidAt?.slice(0, 7) || orderMonth(r, day);
export const overdue = (r: ContentRow, day: string) => !!r.date && r.date < day && r.status !== 'received';
export function amount(value: string) {
  const clean = value.replace(/\s/g, '').replace(',', '.');
  return clean === '' ? null : Math.round(Number(clean) * 100) / 100 || 0;
}
export function orderView(rows: ContentRow[], months: string[], selected: Status[], day: string) {
  const sorted = [...rows].sort((a, b) => statuses.indexOf(a.status || 'todo') - statuses.indexOf(b.status || 'todo')
    || (a.date || '9999').localeCompare(b.date || '9999') || (a.createdAt || '').localeCompare(b.createdAt || ''));
  const ord = sorted.filter(r => months.includes(orderMonth(r, day)));
  const byMonth: Record<string, number> = {};
  let spent = 0;
  for (const r of sorted) {
    const m = spendMonth(r, day);
    if (r.sum && months.includes(m)) {
      spent += r.sum;
      byMonth[m] = (byMonth[m] || 0) + r.sum;
    }
  }
  return {
    counts: statuses.map(s => ord.filter(r => (r.status || 'todo') === s).length),
    shown: ord.filter(r => !selected.length || selected.includes(r.status || 'todo')),
    late: sorted.filter(r => overdue(r, day) && !months.includes(orderMonth(r, day))),
    spent: Math.round(spent * 100) / 100,
    byMonth: Object.entries(byMonth).sort(([a], [b]) => a.localeCompare(b)),
  };
}

export interface Choice { ref: string; name: string; article?: string; code?: string; retired?: boolean; status?: string }
const CT_TR: Record<string, string> = { а: 'a', б: 'b', в: 'v', г: 'g', ґ: 'g', д: 'd', е: 'e', є: 'e', ж: 'zh', з: 'z', и: 'i', і: 'i', ї: 'i', й: 'i', к: 'k', л: 'l', м: 'm', н: 'n', о: 'o', п: 'p', р: 'r', с: 's', т: 't', у: 'u', ф: 'f', х: 'h', ц: 'ts', ч: 'ch', ш: 'sh', щ: 'sh', ь: '', ю: 'u', я: 'a', ы: 'i', э: 'e', ё: 'e', ъ: '' };
const CT_QSYN: Record<string, string> = { 'лак': 'polish', 'гельлак': 'gel polish', 'гель-лак': 'gel polish', 'база': 'base', 'бази': 'base', 'топ': 'top', 'топи': 'top', 'кет': 'cat', 'кэт': 'cat', 'ай': 'eye', 'смарт': 'smart', 'білдер': 'builder', 'билдер': 'builder', 'медіум': 'medium', 'медиум': 'medium', 'айрон': 'iron', 'полігель': 'polygel', 'полигель': 'polygel', 'потал': 'potal', 'опал': 'opal', 'шайн': 'shine', 'флеш': 'flash', 'вітраж': 'vitrage', 'витраж': 'vitrage', 'свічка': 'candle', 'свеча': 'candle' };
const ctPh = (s: string) => String(s || '').toLowerCase().split(/\s+/).map(w => CT_QSYN[w] || w).join(' ').replace(/[а-яіїєґёъыэ]/g, ch => CT_TR[ch] != null ? CT_TR[ch] : ch)
  .replace(/[^a-z0-9]+/g, '').replace(/z/g, 's').replace(/[aeiouy]/g, '').replace(/(.)\1+/g, '$1');
export function findProducts(input: string, choices: Choice[]): Choice[] {
  const q = input.trim().toLowerCase();
  if (!q) return [];
  const words = q.split(/\s+/), ph = ctPh(q), parts = words.map(ctPh).filter(Boolean);
  function rank(p: Choice) {
    if (words.every(w => p.name.toLowerCase().includes(w)) ||
      [p.code, p.article].some(c => c?.toLowerCase().includes(q))) return 2;
    const name = ctPh(p.name);
    return (ph.length >= 2 && name.includes(ph)) || (parts.length > 1 && parts.every(w => name.includes(w))) ? 1 : 0;
  }
  return choices.map(p => ({ p, rank: rank(p) })).filter(x => x.rank)
    .sort((a, b) => b.rank - a.rank || Number(!!a.p.retired) - Number(!!b.p.retired)
      || a.p.name.localeCompare(b.p.name, 'uk', { numeric: true })).slice(0, 30).map(x => x.p);
}
