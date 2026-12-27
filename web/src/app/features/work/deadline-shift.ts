/**
 * Where a deadline lands for each quick choice in <op-deadline-pick>. Pure, so
 * the date arithmetic is spec'd without a component.
 *
 * Shifts count from the current deadline while it is still ahead, and from
 * today once it has passed — "+1 day" on a task overdue since Monday means
 * tomorrow, not Tuesday. The time of day is the deadline's own, or 18:00 for a
 * task that had none (the quick-create default).
 */
export type DeadlinePreset = 'plus1' | 'plus2' | 'plus3' | 'plus7' | 'friday';
export const DEADLINE_PRESETS: readonly DeadlinePreset[] = ['plus1', 'plus2', 'plus3', 'plus7', 'friday'];

const SHIFT_DAYS: Record<Exclude<DeadlinePreset, 'friday'>, number> = { plus1: 1, plus2: 2, plus3: 3, plus7: 7 };

const DEFAULT_HOUR = 18;

export function shiftDeadline(current: string | undefined | null, preset: DeadlinePreset, now: Date): Date {
  const cur = current ? new Date(current) : null;
  const hasTime = cur && !Number.isNaN(cur.getTime());
  const h = hasTime ? cur!.getHours() : DEFAULT_HOUR;
  const m = hasTime ? cur!.getMinutes() : 0;
  if (preset === 'friday') {
    const d = atTime(now, h, m);
    // This Friday; next week's once this one's moment has gone.
    let add = (5 - d.getDay() + 7) % 7;
    if (add === 0 && d.getTime() <= now.getTime()) add = 7;
    d.setDate(d.getDate() + add);
    return d;
  }
  const base = hasTime && cur!.getTime() > now.getTime() ? new Date(cur!) : atTime(now, h, m);
  base.setDate(base.getDate() + SHIFT_DAYS[preset]);
  return base;
}

/** A calendar day (YYYY-MM-DD) at the deadline's time of day. */
export function onDate(current: string | undefined | null, day: string): Date {
  const [y, mo, d] = day.split('-').map(Number);
  const cur = current ? new Date(current) : null;
  const ok = cur && !Number.isNaN(cur.getTime());
  return new Date(y, mo - 1, d, ok ? cur!.getHours() : DEFAULT_HOUR, ok ? cur!.getMinutes() : 0);
}

function atTime(day: Date, h: number, m: number): Date {
  const d = new Date(day);
  d.setHours(h, m, 0, 0);
  return d;
}
