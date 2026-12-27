import { MoodCount, moodKeyFor } from './today.component';

const at = (y: number, m: number, d: number, h = 12) => new Date(y, m - 1, d, h).getTime();

describe('moodKeyFor', () => {
  it('holds all day and changes with the calendar day', () => {
    const morning = moodKeyFor(at(2026, 11, 14, 1));
    expect(moodKeyFor(at(2026, 11, 14, 23))).toBe(morning);
    expect(moodKeyFor(at(2026, 11, 15, 1))).not.toBe(morning);
  });

  it('walks the whole pool before repeating', () => {
    const seen = new Set<string>();
    for (let i = 0; i < MoodCount; i++) seen.add(moodKeyFor(at(2026, 1, 1) + i * 86_400_000));
    expect(seen.size).toBe(MoodCount);
    expect(moodKeyFor(at(2026, 1, 1) + MoodCount * 86_400_000)).toBe(moodKeyFor(at(2026, 1, 1)));
  });

  it('stays inside the pool for dates before the epoch', () => {
    const key = moodKeyFor(at(1969, 5, 3));
    expect(key).toMatch(/^today\.mood\.\d+$/);
    expect(Number(key.split('.')[2])).toBeGreaterThanOrEqual(0);
    expect(Number(key.split('.')[2])).toBeLessThan(MoodCount);
  });
});
