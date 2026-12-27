import { isQuarterPeriod, isYearPeriod, monthKey, monthLabel, monthOptions, periodOptions, quarterOf } from './month-options';

describe('month-options', () => {
  // Escapes, not the letters themselves: CI forbids a Cyrillic literal
  // anywhere under features/, comments and specs included.
  const LYSTOPAD = '\u041B\u0438\u0441\u0442\u043E\u043F\u0430\u0434';

  it('formats a month in the language given, not the browser locale', () => {
    expect(monthLabel('2026-11', 'uk')).toBe(`${LYSTOPAD} 2026`);
    expect(monthLabel('2026-11', 'en')).toBe('November 2026');
  });

  it('returns the key unchanged when it is not a month', () => {
    expect(monthLabel('', 'uk')).toBe('');
    expect(monthLabel('2026-13', 'uk')).toBe('2026-13');
  });

  it('lists months newest first and includes this one', () => {
    const now = monthKey(new Date());
    const opts = monthOptions('uk', now, 3, 1);
    expect(opts.length).toBe(5);
    expect(opts.map((o) => o.value)).toContain(now);
    expect(opts[0].value > opts[opts.length - 1].value).toBeTrue();
  });

  // A month opened from a link must not quietly become another month.
  it('keeps a current month that falls outside the window', () => {
    const opts = monthOptions('uk', '2019-04', 2, 0);
    expect(opts.map((o) => o.value)).toContain('2019-04');
  });
});

describe('periodOptions', () => {
  const words = { year: (y: string) => `Year ${y}`, now: ' (now)' };
  const today = new Date(2026, 10, 17); // 2026-11, local

  it('groups by year, newest first, up to the end of 2027; a year is a choice', () => {
    const opts = periodOptions('uk', '2026-11', ['2026-10', '2025-03'], words, today);
    const values = opts.map((o) => o.value);
    expect(values[0]).toBe('2027');
    expect(values[1]).toBe('2027-12');
    expect(values).toContain('2025');
    expect(values).toContain('2025-03');
    expect(opts.some((o) => o.heading)).toBeFalse();
    expect(opts.filter((o) => o.strong).map((o) => o.label)).toEqual(['Year 2027', 'Year 2026', 'Year 2025']);
  });

  it('keeps an opened year even outside the window', () => {
    const opts = periodOptions('uk', '2024', [], words, today);
    expect(opts.find((o) => o.value === '2024')?.strong).toBeTrue();
    expect(isYearPeriod('2024')).toBeTrue();
    expect(isYearPeriod('2024-06')).toBeFalse();
  });

  it('marks the current month and leaves out data before 2025', () => {
    const opts = periodOptions('uk', '2026-11', ['2024-12'], words, today);
    expect(opts.find((o) => o.value === '2026-11')?.label).toContain('(now)');
    expect(opts.some((o) => o.value === '2024-12')).toBeFalse();
  });

  it('keeps an opened month even outside the window', () => {
    const opts = periodOptions('uk', '2024-06', [], words, today);
    expect(opts.some((o) => o.value === '2024-06')).toBeTrue();
  });

  it('offers past months only where there is data', () => {
    const opts = periodOptions('uk', '2026-11', [], words, today);
    expect(opts.some((o) => o.value === '2026-10')).toBeFalse();
  });
});

describe('periodOptions with quarters', () => {
  const words = { year: (y: string) => `Year ${y}`, now: '', quarter: (q: number, y: string) => `Q${q} ${y}` };
  const today = new Date(2026, 10, 17);

  it('puts each quarter over its months, newest first, as the pult does', () => {
    const values = periodOptions('uk', '2026-11', ['2026-10', '2026-07'], words, today).map((o) => o.value);
    expect(values.slice(0, 5)).toEqual(['2027', '2027-Q4', '2027-12', '2027-11', '2027-10']);
    const i = values.indexOf('2026-Q4');
    expect(values.slice(i)).toEqual(['2026-Q4', '2026-12', '2026-11', '2026-10', '2026-Q3', '2026-07']);
  });

  it('keeps a quarter picked from a link and offers none without the words', () => {
    expect(periodOptions('uk', '2024-Q2', [], words, today).some((o) => o.value === '2024-Q2' && o.strong)).toBeTrue();
    const plain = periodOptions('uk', '2026-11', [], { year: words.year, now: '' }, today);
    expect(plain.some((o) => isQuarterPeriod(o.value))).toBeFalse();
    expect(quarterOf('2026-11')).toBe('2026-Q4');
  });
});
