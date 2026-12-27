import { parseNaturalDate } from './parse-natural-date';

/**
 * The parser is pure and the screen's whole value sits on top of it,
 * so this spec is unusually thorough — it pins the multilingual word
 * lists, the Todoist weekday rule, the past-date rejection, and the
 * default-time-equals-chip-preset invariant.
 */
describe('parseNaturalDate', () => {
  // Sunday 14 June 2026, 10:00 local. Deliberately not a Monday so the
  // weekday math has something to do.
  const NOW = new Date(2026, 5, 14, 10, 0, 0, 0);

  const ok = (text: string) => {
    const r = parseNaturalDate(text, NOW);
    if (!r.ok) throw new Error(`expected ok for ${JSON.stringify(text)}, got ${r.reason}`);
    return r.date;
  };
  const fail = (text: string) => {
    const r = parseNaturalDate(text, NOW);
    if (r.ok) throw new Error(`expected error for ${JSON.stringify(text)}, got ${r.date}`);
    return r.reason;
  };

  it('empty/whitespace → empty', () => {
    expect(fail('')).toBe('empty');
    expect(fail('   ')).toBe('empty');
  });

  it('garbage → unrecognized', () => {
    expect(fail('purple monkey dishwasher')).toBe('unrecognized');
    expect(fail('25:00')).toBe('unrecognized'); // hour out of range
  });

  it('tomorrow defaults to 18:00 (matches the preset chip)', () => {
    const d = ok('завтра');
    expect(d.getDate()).toBe(15);
    expect(d.getHours()).toBe(18);
    expect(d.getMinutes()).toBe(0);
  });

  it('today / today-with-time / today already past → tomorrow', () => {
    const today = ok('сьогодні'); // 14th @ 18:00 — still future at 10:00
    expect(today.getDate()).toBe(14);
    expect(today.getHours()).toBe(18);

    // Bare time still in the future today.
    const at15 = ok('15:00');
    expect(at15.getDate()).toBe(14);
    expect(at15.getHours()).toBe(15);

    // Bare time already passed today → tomorrow at that time.
    const at9 = ok('9:00');
    expect(at9.getDate()).toBe(15);
    expect(at9.getHours()).toBe(9);
  });

  it('"tomorrow 10:00" / "10:00 tomorrow" / "завтра о 10:00" parse alike', () => {
    const a = ok('tomorrow 10:00');
    const b = ok('10:00 tomorrow');
    const c = ok('завтра о 10:00');
    expect(a.getTime()).toBe(b.getTime());
    expect(b.getTime()).toBe(c.getTime());
    expect(a.getDate()).toBe(15);
    expect(a.getHours()).toBe(10);
  });

  it('day-after-tomorrow handles UK + RU spellings', () => {
    expect(ok('післязавтра').getDate()).toBe(16);
    expect(ok('послезавтра').getDate()).toBe(16);
  });

  it('weekday name = nearest future occurrence; today qualifies only if its default time is still ahead', () => {
    // NOW is Sunday at 10:00. Default time is 18:00 — still future
    // today, so "sunday" / "нд" resolves to TODAY, not next week.
    expect(ok('sunday').getDate()).toBe(14);
    expect(ok('нд').getDate()).toBe(14);

    // Bare "monday" → +1 day.
    expect(ok('monday').getDate()).toBe(15);
    expect(ok('пн').getDate()).toBe(15);

    // "friday" wraps over the rest of the week.
    expect(ok('friday').getDate()).toBe(19);
    expect(ok('пт').getDate()).toBe(19);
    expect(ok("п'ятниця").getDate()).toBe(19);

    // Weekday + time pulls the same week.
    const monMorning = ok('monday 9:00');
    expect(monMorning.getDate()).toBe(15);
    expect(monMorning.getHours()).toBe(9);
  });

  it('weekday with a time already past today → next week', () => {
    // NOW Sun 10:00. "sunday 9:00" is past today → push to next Sunday.
    const sunPast = ok('sunday 9:00');
    expect(sunPast.getDate()).toBe(21);
    expect(sunPast.getHours()).toBe(9);
  });

  it('"next monday" is the same as "monday"', () => {
    expect(ok('next monday').getDate()).toBe(15);
    expect(ok('наступний пн').getDate()).toBe(15);
  });

  it('through N units: days / weeks / months', () => {
    expect(ok('через 3 дні').getDate()).toBe(17);
    expect(ok('через 3 дня').getDate()).toBe(17);
    expect(ok('in 3 days').getDate()).toBe(17);

    const week = ok('через 1 тиждень');
    expect(week.getDate()).toBe(21);

    const twoWeeks = ok('через 2 недели');
    expect(twoWeeks.getDate()).toBe(28);
  });

  it('shortcut phrases: "через тиждень" / "next month" with implicit n=1', () => {
    expect(ok('через тиждень').getDate()).toBe(21);
    expect(ok('next week').getDate()).toBe(21);
    expect(ok('через місяць').getMonth()).toBe(6); // June → July (+30d)
  });

  it('DD.MM with no year → current year; if past, roll to next year', () => {
    // 20.06 → 20 June this year (still future).
    const next = ok('20.06');
    expect(next.getDate()).toBe(20);
    expect(next.getMonth()).toBe(5);
    expect(next.getFullYear()).toBe(2026);

    // 01.05 is past on June 14 → bumps to 2027.
    const rolled = ok('01.05');
    expect(rolled.getFullYear()).toBe(2027);
    expect(rolled.getMonth()).toBe(4);
  });

  it('DD.MM.YY accepts 2-digit and 4-digit years', () => {
    expect(ok('20.06.26').getFullYear()).toBe(2026);
    expect(ok('20.06.2027').getFullYear()).toBe(2027);
  });

  it('reads back what the quick-create calendar writes (DD.MM.YYYY HH:mm)', () => {
    const d = ok('15.06.2026 15:30');
    expect(d.getFullYear()).toBe(2026);
    expect(d.getMonth()).toBe(5);
    expect(d.getDate()).toBe(15);
    expect(d.getHours()).toBe(15);
    expect(d.getMinutes()).toBe(30);
  });

  it('invalid calendar dates rejected (not silently rolled into next month)', () => {
    expect(fail('31.02')).toBe('unrecognized');
    expect(fail('32.06')).toBe('unrecognized');
    expect(fail('15.13')).toBe('unrecognized');
  });

  it('ISO / datetime-local escape hatch (raw picker output)', () => {
    const d = ok('2026-12-31T08:30');
    expect(d.getFullYear()).toBe(2026);
    expect(d.getMonth()).toBe(11);
    expect(d.getDate()).toBe(31);
    expect(d.getHours()).toBe(8);
    expect(d.getMinutes()).toBe(30);
  });

  it('reject explicit past dates', () => {
    expect(fail('10.06.2025')).toBe('past');
    expect(fail('2024-01-01T08:00')).toBe('past');
  });
});
