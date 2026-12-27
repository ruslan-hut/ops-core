import { CountryNote, PeriodBudget } from '../../state/influence-goals.store';
import {
  budgetOf, budgetsNear, fmtDT, fmtK, fmtMoney, noteLine, notesOf, periodMonths, quarterStart, shiftMonth,
} from './goal-extras';

const budget = (country: string, months: string[]): PeriodBudget => ({
  id: `${months[0]}-${months[months.length - 1]}-${country}`, country, months, total: 30000, currency: 'UAH', perMonth: 10000,
});
const note = (month: string, country: string, text: string): CountryNote => ({ month, country, text });
const nbsp = (s: string): string => s.replace(/[  ]/g, ' ');

describe('goal extras: months', () => {
  it('shifts over a year', () => {
    expect(shiftMonth('2026-11', 3)).toBe('2027-02');
    expect(shiftMonth('2026-01', -1)).toBe('2025-12');
  });

  it('starts the quarter', () => {
    expect(quarterStart('2026-12')).toBe('2026-10');
    expect(quarterStart('2026-10')).toBe('2026-10');
    expect(quarterStart('2026-01')).toBe('2026-01');
  });

  it('offers fifteen months from the quarter before', () => {
    const m = periodMonths('2026-11');
    expect(m.length).toBe(15);
    expect(m[0]).toBe('2026-07');
    expect(m[14]).toBe('2027-09');
  });
});

describe('goal extras: period budgets', () => {
  const pl = budget('PL', ['2026-10', '2026-11', '2026-12']);
  const ua = budget('UA', ['2027-03', '2027-04']);
  const de = budget('DE', ['2026-05']);

  it('finds the one a month came from, and none for a year', () => {
    expect(budgetOf([ua, pl], '2026-11', 'PL')).toBe(pl);
    expect(budgetOf([ua, pl], '2026-11', 'UA')).toBeNull();
    expect(budgetOf([ua, pl], '2026', 'PL')).toBeNull();
  });

  it('lists those within three months, by country name', () => {
    expect(budgetsNear([ua, pl, de], '2026-12').map((q) => q.country)).toEqual(['PL', 'UA']);
  });
});

describe('goal extras: comments', () => {
  const list = [note('2026-11', 'PL', ' later '), note('2026-10', 'PL', 'first'), note('2026-12', 'PL', '  '), note('2026-10', 'UA', 'x')];

  it('keeps the written ones in month order', () => {
    expect(notesOf(list, 'PL').map((n) => n.month)).toEqual(['2026-10', '2026-11']);
  });

  it('names the months only in a year', () => {
    const pl = notesOf(list, 'PL');
    expect(noteLine(pl, '2026', (m) => `<${m}>`)).toBe('<2026-10>: first · <2026-11>: later');
    expect(noteLine(pl.slice(0, 1), '2026-10', (m) => m)).toBe('first');
    expect(noteLine([], '2026-10', (m) => m)).toBe('');
  });
});

describe('goal extras: figures', () => {
  it('writes them as the pult does', () => {
    const words = { thousand: 'K', mln: 'M' };
    expect(nbsp(fmtMoney(10666.67, 'UAH'))).toBe('10 667 UAH');
    expect(nbsp(fmtK(9999, words))).toBe('9 999');
    expect(nbsp(fmtK(76190, words))).toBe('76,2 K');
    expect(nbsp(fmtK(1500000, words))).toBe('1,5 M');
  });

  it('writes a moment in local time', () => {
    expect(fmtDT(new Date(2026, 9, 5, 9, 7).toISOString())).toBe('05.10.2026 09:07');
    expect(fmtDT(undefined)).toBe('—');
  });
});
