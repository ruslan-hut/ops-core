/** How long a running stopwatch may go before the pill looks different:
 *  past 2 hours a warning, past 8 an alarm — a working day is about the
 *  longest anyone runs one clock on purpose. */
export const TIMER_WARN_MS = 2 * 60 * 60 * 1000;
export const TIMER_ALARM_MS = 8 * 60 * 60 * 1000;

export type TimerLevel = 'normal' | 'warn' | 'alarm';

/** The look a clock started at `startedAt` has at `nowMs`. */
export function timerLevel(startedAt: string, nowMs: number): TimerLevel {
  const started = Date.parse(startedAt);
  if (!Number.isFinite(started)) return 'normal';
  const ms = nowMs - started;
  if (ms >= TIMER_ALARM_MS) return 'alarm';
  if (ms >= TIMER_WARN_MS) return 'warn';
  return 'normal';
}

/** The running time as the browser tab shows it, "h:mm" — minutes only, so
 *  the title changes once a minute rather than every second. */
export function timerTabText(startedAt: string, nowMs: number): string {
  const started = Date.parse(startedAt);
  if (!Number.isFinite(started)) return '0:00';
  const mins = Math.max(0, Math.floor((nowMs - started) / 60000));
  return `${Math.floor(mins / 60)}:${String(mins % 60).padStart(2, '0')}`;
}
