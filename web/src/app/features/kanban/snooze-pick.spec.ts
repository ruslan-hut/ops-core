import { snoozeOn } from './snooze-pick.component';

/** A preset lands at 09:00 of its day — the reminder is for when work
 *  resumes. "Until Monday" on a Monday is next Monday, never in five
 *  minutes. */
describe('snoozeOn', () => {
  const day = (d: Date) => d.toISOString().slice(0, 10) + ' ' + d.getHours() + 'h';

  // A Saturday, so "Monday" is two days off and "in a week" is next Saturday.
  const sat = new Date(2026, 10, 14, 15, 30);

  it('lands on 09:00 of the right day', () => {
    expect(day(snoozeOn('tomorrow', sat))).toBe('2026-11-15 9h');
    expect(day(snoozeOn('plus2', sat))).toBe('2026-11-16 9h');
    expect(day(snoozeOn('monday', sat))).toBe('2026-11-16 9h');
    expect(day(snoozeOn('week', sat))).toBe('2026-11-21 9h');
  });

  it('on a Monday, "Monday" is next week', () => {
    const mon = new Date(2026, 10, 16, 11, 0);
    expect(day(snoozeOn('monday', mon))).toBe('2026-11-23 9h');
  });

  it('never returns a moment in the past', () => {
    for (const p of ['tomorrow', 'plus2', 'monday', 'week'] as const) {
      expect(snoozeOn(p, sat).getTime()).toBeGreaterThan(sat.getTime());
    }
  });
});
