import { Ad } from '../../state/influence.store';
import { fmtDs, fmtPct, numOnly, planWindow, pluralUk, scoreTone, stageTone, tableRows } from './ad-table';

function ad(id: string, blogger: string, country: string, extra: Partial<Ad> = {}): Ad {
  return { id, bloggerId: blogger, country, month: '2026-11', stage: 'planned', ...extra } as Ad;
}

describe('ad-table', () => {
  it('orders countries by their Ukrainian names and numbers bloggers within each', () => {
    const rows = tableRows([
      ad('1', 'ua1', 'UA'),
      ad('2', 'gb1', 'GB', { factCpv: 0.2 }),
      ad('3', 'es1', 'ES'),
      ad('4', 'gb2', 'GB', { factCpv: 0.1 }),
      ad('5', 'gb1', 'GB'),
    ], 'cpv');
    // By the Ukrainian names (Great Britain, Spain, Ukraine) — not GB, ES, UA by code.
    expect(rows.map((r) => r.ad.id)).toEqual(['4', '2', '5', '3', '1']);
    expect(rows.map((r) => r.n)).toEqual([1, 2, null, 1, 1]);
    expect(rows.map((r) => r.groupStart)).toEqual([false, false, false, true, true]);
  });

  it('keeps a blogger\'s rows by plan date, then by the pult\'s id', () => {
    const rows = tableRows([
      ad('a', 'olena', 'GB', { sourceId: 'gs-418' }),
      ad('b', 'olena', 'GB', { sourceId: 'gs-417' }),
      ad('c', 'olena', 'GB', { sourceId: 'gs-9', plannedDate: '2026-11-20' }),
    ], 'added');
    expect(rows.map((r) => r.ad.id)).toEqual(['b', 'a', 'c']);
  });

  it('leaves cancelled ads out, as the pult does', () => {
    const rows = tableRows([ad('1', 'a', 'PL'), ad('2', 'b', 'PL', { stage: 'cancelled' })], 'added');
    expect(rows.map((r) => r.ad.id)).toEqual(['1']);
  });

  it('puts ads moved out of the month at the bottom of their country, unnumbered', () => {
    const rows = tableRows([
      ad('m', 'olena', 'PL', { movedOut: true }),
      ad('1', 'ivan', 'PL'),
      ad('2', 'petro', 'PL'),
      ad('x', 'anna', 'CZ', { movedOut: true }),
    ], 'added');
    // Czechia has only a moved row and still gets its place, by its name.
    expect(rows.map((r) => r.ad.id)).toEqual(['1', '2', 'm', 'x']);
    expect(rows.map((r) => r.n)).toEqual([1, 2, null, null]);
    expect(rows.map((r) => !!r.moved)).toEqual([false, false, true, true]);
  });

  it('formats prices the way the pult does', () => {
    expect(numOnly(1234.5)).toBe('1 235');
    expect(numOnly(12.5)).toBe('12,50');
    expect(numOnly(0.1234)).toBe('0,12');
    expect(numOnly(0)).toBe('0');
    expect(numOnly(null)).toBe('—');
    expect(fmtPct(9.79)).toBe('979 %');
    expect(fmtDs('2026-11-04T00:00:00Z')).toBe('04.11');
  });

  it('writes the plan window from the first of the month', () => {
    expect(planWindow('2026-11')).toBe('01–30.11');
    expect(planWindow('2026-02')).toBe('01–28.02');
    expect(planWindow('2026-11', '2026-11-15')).toBe('01–15.11');
    expect(planWindow('2026-11', '2026-12-05')).toBe('01.11–05.12');
    expect(planWindow('2026-12', '2026-12-20', '2026-12-05')).toBe('05–20.12');
  });

  it('tones the score and the stage', () => {
    expect([scoreTone(8.6), scoreTone(5), scoreTone(4.9)]).toEqual(['ok', 'warn', 'bad']);
    expect(['planned', 'agreed', 'brief', 'shipped', 'published', 'evaluated'].map(stageTone))
      .toEqual(['none', 'acc', 'acc', 'acc', 'ok', 'dark']);
  });

  it('picks the Ukrainian plural', () => {
    expect([1, 2, 5, 11, 21, 22, 25, 112].map(pluralUk))
      .toEqual(['one', 'few', 'many', 'many', 'one', 'few', 'many', 'many']);
  });
});
