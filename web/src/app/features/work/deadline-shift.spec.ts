import { onDate, shiftDeadline } from './deadline-shift';

describe('shiftDeadline', () => {
  // Thursday 05.11.2026, 10:00 local.
  const now = new Date(2026, 10, 5, 10, 0);
  const at = (d: Date) => [d.getFullYear(), d.getMonth() + 1, d.getDate(), d.getHours(), d.getMinutes()];

  it('moves a future deadline by days, keeping its time', () => {
    const cur = new Date(2026, 10, 7, 16, 30).toISOString();
    expect(at(shiftDeadline(cur, 'plus1', now))).toEqual([2026, 11, 8, 16, 30]);
    expect(at(shiftDeadline(cur, 'plus7', now))).toEqual([2026, 11, 14, 16, 30]);
    expect(at(shiftDeadline(cur, 'plus2', now))).toEqual([2026, 11, 9, 16, 30]);
  });

  it('counts from today once the deadline has passed', () => {
    const cur = new Date(2026, 10, 2, 18, 0).toISOString();
    expect(at(shiftDeadline(cur, 'plus3', now))).toEqual([2026, 11, 8, 18, 0]);
  });

  it('uses 18:00 for a task without a deadline', () => {
    expect(at(shiftDeadline(undefined, 'plus1', now))).toEqual([2026, 11, 6, 18, 0]);
  });

  it('by Friday is this Friday, or the next one once it has gone', () => {
    expect(at(shiftDeadline(undefined, 'friday', now))).toEqual([2026, 11, 6, 18, 0]);
    const fridayEvening = new Date(2026, 10, 6, 19, 0);
    expect(at(shiftDeadline(undefined, 'friday', fridayEvening))).toEqual([2026, 11, 13, 18, 0]);
  });
});

describe('onDate', () => {
  it('puts the chosen day at the deadline time, or 18:00', () => {
    const cur = new Date(2026, 10, 7, 9, 15).toISOString();
    const d = onDate(cur, '2026-11-20');
    expect([d.getDate(), d.getHours(), d.getMinutes()]).toEqual([20, 9, 15]);
    expect(onDate(null, '2026-11-20').getHours()).toBe(18);
  });
});
