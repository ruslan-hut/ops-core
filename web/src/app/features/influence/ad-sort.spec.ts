import { Ad } from '../../state/influence.store';
import { AdSortKey, adSortKey, sortAds } from './ad-sort';

function ad(id: string, over: Partial<Ad> = {}): Ad {
  return {
    id, bloggerId: 'b' + id, month: '2026-11', stage: 'published', createdAt: '2026-11-01', ...over,
  } as Ad;
}

const ids = (rows: Ad[]) => rows.map((r) => r.id).join(',');

describe('sortAds', () => {
  it('puts the cheapest fact price first', () => {
    const rows = [ad('a', { factCpv: 0.5 }), ad('b', { factCpv: 0.1 }), ad('c', { factCpv: 0.3 })];
    expect(ids(sortAds(rows, 'cpv'))).toBe('b,c,a');
  });

  it('puts the most fact views first', () => {
    const rows = [ad('a', { fact: { views: 10 } }), ad('b', { fact: { views: 90 } })];
    expect(ids(sortAds(rows, 'views'))).toBe('b,a');
  });

  it('keeps one blogger together and ranks them by their best ad', () => {
    // One blogger, two ads: the cheap one speaks for both, so the pair goes
    // ahead of a blogger whose only ad is dearer than either.
    const rows = [
      ad('x', { bloggerId: 'solo', factCpv: 0.2 }),
      ad('p1', { bloggerId: 'pair', factCpv: 0.9 }),
      ad('p2', { bloggerId: 'pair', factCpv: 0.1 }),
    ];
    expect(ids(sortAds(rows, 'cpv'))).toBe('p1,p2,x');
  });

  it('splits the same blogger across countries', () => {
    const rows = [
      ad('ua', { bloggerId: 'same', country: 'UA', factCpv: 0.9 }),
      ad('pl', { bloggerId: 'same', country: 'PL', factCpv: 0.1 }),
    ];
    expect(ids(sortAds(rows, 'cpv'))).toBe('pl,ua');
  });

  it('sends rows with no figure to the end, oldest first', () => {
    const rows = [
      ad('none2', { createdAt: '2026-11-09' }),
      ad('has', { factCpv: 0.7 }),
      ad('none1', { createdAt: '2026-11-02' }),
    ];
    expect(ids(sortAds(rows, 'cpv'))).toBe('has,none1,none2');
  });

  it('reads a zero price as nothing yet and a zero score as a verdict', () => {
    const byPrice = [ad('zero', { factCpv: 0 }), ad('priced', { factCpv: 0.4 })];
    expect(ids(sortAds(byPrice, 'cpv'))).toBe('priced,zero');

    const byScore = [ad('blank'), ad('zero', { score: { value: 0 } })];
    expect(ids(sortAds(byScore, 'score'))).toBe('zero,blank');
  });

  it('orders by entry date alone when asked, figures or not', () => {
    const rows = [
      ad('late', { createdAt: '2026-11-20', factCpv: 0.1 }),
      ad('early', { createdAt: '2026-11-03', factCpv: 0.9 }),
    ];
    expect(ids(sortAds(rows, 'added'))).toBe('early,late');
  });

  it('falls back to the planned date, then the month, when nothing was stored', () => {
    const rows = [
      ad('b', { createdAt: '', plannedDate: '2026-11-18' }),
      ad('a', { createdAt: '', plannedDate: '2026-11-04' }),
    ];
    expect(ids(sortAds(rows, 'added'))).toBe('a,b');
  });

  it('leaves an empty table empty', () => {
    expect(sortAds([], 'cpv')).toEqual([]);
  });
});

describe('adSortKey', () => {
  it('takes the four it knows', () => {
    (['cpv', 'views', 'score', 'added'] as AdSortKey[]).forEach((k) => expect(adSortKey(k)).toBe(k));
  });

  it('falls back to the cheapest price for anything else', () => {
    expect(adSortKey('whatever')).toBe('cpv');
    expect(adSortKey(null)).toBe('cpv');
  });

  it('breaks a tie of the added time by handle, as the pult does', () => {
    const rows = sortAds([
      ad('z', { bloggerId: 'BL-1', bloggerHandle: 'zoe.nails', createdAt: '2026-10-25T13:11:44Z' }),
      ad('a', { bloggerId: 'BL-2', bloggerHandle: 'anna.nails', createdAt: '2026-10-25T13:11:44Z' }),
    ], 'cpv');
    expect(rows.map((r) => r.id)).toEqual(['a', 'z']);
  });
});
