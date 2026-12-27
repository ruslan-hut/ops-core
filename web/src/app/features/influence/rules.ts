export type Glossary = [string, [string, string[][]][]][];

export function filterGlossary(glossary: Glossary, query: string) {
  const term = query.trim().toLowerCase();
  return glossary.map(([title, tables]) => ({
    title,
    tables: tables.map(([name, rows]) => ({
      name, count: rows.length,
      rows: !term || (`${name} · ${rows.length}`).toLowerCase().includes(term) ? rows :
        rows.filter(row => row.join(' ').toLowerCase().includes(term)),
    })).filter(table => table.rows.length),
  })).filter(group => group.tables.length);
}

export function styleLinkLabel(url: string): string {
  const match = url.match(/instagram\.com\/(?:reel|p)\/([\w-]+)/) || url.match(/tiktok\.com\/@([\w.]+)/);
  if (match) return url.includes('tiktok') ? 'TikTok @' + match[1] : 'Instagram ' + match[1];
  return url.replace(/^https?:\/\//, '').slice(0, 40);
}

// The dashboard's conv accepts a number or a numeric form value. A missing
// amount or exchange rate is distinct from a legitimate zero.
export function convertCurrency(
  amount: string | number | null | undefined, from: string,
  config: { base: string; rates: Record<string, number> }, to = config.base,
): number | null {
  if (amount == null || amount === '' || Number.isNaN(Number(amount))) return null;
  if (!from || from === to) return Number(amount);
  const rate = (code: string) => config.rates[code] || (code === 'UAH' ? 1 : null);
  const source = rate(from), target = rate(to);
  return source && target ? Number(amount) * source / target : null;
}
