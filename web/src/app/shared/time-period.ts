/**
 * The time report's period: whole days, YYYY-MM-DD, both inclusive — what
 * GET /time-report takes as `from` / `to`. Pure, so the presets are spec'd.
 */
export interface TimePeriod {
  from: string;
  to: string;
}

export type PeriodPreset = 'month' | 'lastMonth' | 'week' | 'custom';

export const PERIOD_PRESETS: readonly PeriodPreset[] = ['month', 'lastMonth', 'week', 'custom'];

/** A local calendar day as YYYY-MM-DD. */
export function isoDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** The days a preset covers on `today`: this month to today, the whole last
 *  month, this week from Monday to today. Custom keeps nothing of its own and
 *  reads as this month. */
export function presetPeriod(preset: PeriodPreset, today: Date): TimePeriod {
  const y = today.getFullYear();
  const m = today.getMonth();
  switch (preset) {
    case 'lastMonth':
      return { from: isoDay(new Date(y, m - 1, 1)), to: isoDay(new Date(y, m, 0)) };
    case 'week': {
      const back = (today.getDay() + 6) % 7; // Monday = 0
      return { from: isoDay(new Date(y, m, today.getDate() - back)), to: isoDay(today) };
    }
    default:
      return { from: isoDay(new Date(y, m, 1)), to: isoDay(today) };
  }
}

/** Which preset a period is, `custom` when none. */
export function presetOf(p: TimePeriod, today: Date): PeriodPreset {
  for (const k of ['month', 'lastMonth', 'week'] as const) {
    const q = presetPeriod(k, today);
    if (q.from === p.from && q.to === p.to) return k;
  }
  return 'custom';
}

/** Whether a hand-typed period is one the server takes. */
export function validPeriod(p: TimePeriod): boolean {
  const re = /^\d{4}-\d{2}-\d{2}$/;
  return re.test(p.from) && re.test(p.to) && p.from <= p.to;
}

/** Minutes as h:mm — figures in a column line up and need no unit word. */
export function hm(minutes: number): string {
  const sign = minutes < 0 ? '-' : '';
  const abs = Math.abs(Math.round(minutes));
  return `${sign}${Math.floor(abs / 60)}:${String(abs % 60).padStart(2, '0')}`;
}

/** A YYYY-MM-DD day as a Date at local midnight, for the date pipe. */
export function dayDate(day: string): Date {
  const [y, m, d] = day.split('-').map(Number);
  return new Date(y, m - 1, d);
}

/** The period as a heading shows it: 01.11.2026 – 24.11.2026. */
export function periodLabel(p: TimePeriod): string {
  const d = (s: string) => s.split('-').reverse().join('.');
  return p.from === p.to ? d(p.from) : `${d(p.from)} – ${d(p.to)}`;
}
