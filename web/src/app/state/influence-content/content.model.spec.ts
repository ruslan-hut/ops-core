import { amount, ContentRow, findProducts, orderMonth, orderView, overdue, spendMonth } from './content.model';

describe('pult content orders', () => {
  const day = '2026-03-15';
  for (const [date, createdAt, paidAt, month, spend] of [
    ['2026-02-20', '2026-01-01', '2026-03-01', '2026-02', '2026-03'],
    ['', '2026-01-01', '', '2026-01', '2026-01'],
    ['', '', '', '2026-03', '2026-03'],
  ]) {
    it('assigns the receipt and spend months for ' + JSON.stringify([date, createdAt, paidAt]), () => {
      const row = { id: '1', name: 'Test', date, createdAt, paidAt };
      expect(orderMonth(row, day)).toBe(month);
      expect(spendMonth(row, day)).toBe(spend);
    });
  }
  it('keeps spend and counts independent of status selection and warns across months', () => {
    const rows: ContentRow[] = [
      { id: 'outside', name: 'A', date: '2026-02-01', paidAt: day, sum: 100.25 },
      { id: 'today', name: 'B', date: day, status: 'ordered', sum: 1.75 },
      { id: 'received', name: 'C', date: '2026-03-01', status: 'received', paidAt: '2026-04-04', sum: 200 },
    ];
    const v = orderView(rows, ['2026-03'], ['received'], day);
    expect(v.shown.map(o => o.id)).toEqual(['received']);
    expect(v.counts).toEqual([0, 1, 1]);
    expect(v.late.map(o => o.id)).toEqual(['outside']);
    expect(v.spent).toBe(102);
    expect(v.byMonth).toEqual([['2026-03', 102]]);
    expect(overdue(rows[1], day)).toBeFalse();
    expect(overdue(rows[2], day)).toBeFalse();
  });
  it('parses sums and ranks product names and article codes', () => {
    expect(amount(' 1 200,256 ')).toBe(1200.26);
    expect(amount('')).toBeNull();
    expect(amount('abc')).toBe(0);
    const p = { ref: 'p', name: 'Pro Base', article: 'AB123' };
    for (const q of ['пробаза', 'AB12', 'pro base']) expect(findProducts(q, [p])).toEqual([p]);
  });
});
