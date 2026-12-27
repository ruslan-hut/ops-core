import { hm, periodLabel, presetOf, presetPeriod, validPeriod } from './time-period';

describe('time-period', () => {
  // Wednesday, 24 November 2026.
  const today = new Date(2026, 10, 24);

  it('defaults to this month through today', () => {
    expect(presetPeriod('month', today)).toEqual({ from: '2026-11-01', to: '2026-11-24' });
  });

  it('takes the whole last month', () => {
    expect(presetPeriod('lastMonth', today)).toEqual({ from: '2026-10-01', to: '2026-10-31' });
    expect(presetPeriod('lastMonth', new Date(2026, 0, 15))).toEqual({ from: '2025-12-01', to: '2025-12-31' });
  });

  it('starts the week on Monday', () => {
    expect(presetPeriod('week', today)).toEqual({ from: '2026-11-23', to: '2026-11-24' });
    // A Sunday reaches back to the Monday before it.
    expect(presetPeriod('week', new Date(2026, 10, 29))).toEqual({ from: '2026-11-23', to: '2026-11-29' });
    // A week across a month edge.
    expect(presetPeriod('week', new Date(2026, 11, 2))).toEqual({ from: '2026-11-30', to: '2026-12-02' });
  });

  it('recognises a preset and calls anything else custom', () => {
    expect(presetOf({ from: '2026-10-01', to: '2026-10-31' }, today)).toBe('lastMonth');
    expect(presetOf({ from: '2026-11-01', to: '2026-11-24' }, today)).toBe('month');
    expect(presetOf({ from: '2026-11-02', to: '2026-11-24' }, today)).toBe('custom');
  });

  it('validates a typed period', () => {
    expect(validPeriod({ from: '2026-11-01', to: '2026-11-01' })).toBeTrue();
    expect(validPeriod({ from: '2026-11-02', to: '2026-11-01' })).toBeFalse();
    expect(validPeriod({ from: '', to: '2026-11-01' })).toBeFalse();
  });

  it('formats minutes as h:mm', () => {
    expect(hm(0)).toBe('0:00');
    expect(hm(5)).toBe('0:05');
    expect(hm(125)).toBe('2:05');
    expect(hm(6000)).toBe('100:00');
  });

  it('labels a period by its days', () => {
    expect(periodLabel({ from: '2026-11-01', to: '2026-11-24' })).toBe('01.11.2026 – 24.11.2026');
    expect(periodLabel({ from: '2026-11-05', to: '2026-11-05' })).toBe('05.11.2026');
  });
});
