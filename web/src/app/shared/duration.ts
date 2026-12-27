/**
 * Duration formatting for the task time tracker.
 *
 * This module used to export a parser as well, because manual entry took free
 * text — "1h 30m", "90", "2.5h" — on the argument that a parser is one place
 * to be careful instead of two spinners everyone has to tab between. It read
 * both languages and it was thoroughly tested, and it was still the wrong
 * trade: it asked a person to compose a string before they could record an
 * hour, and an input that can be typed wrong is an input that gets typed
 * wrong. Manual entry is now quick-pick chips over two number fields, which
 * cannot be misread, so there is nothing left to parse. `git log` has it if
 * free-text entry ever comes back.
 *
 * Minutes are the unit everywhere: the wire format, the stored value, and the
 * server's total. Only the display layer converts.
 */

/**
 * Renders minutes the way the log reads them back: "45m", "2h", "2h 15m".
 *
 * Hours are never shown as a decimal — "1.75h" makes a reader do arithmetic
 * that "1h 45m" does for them.
 */
export function formatMinutes(total: number | undefined): string {
  const n = Math.max(0, Math.round(total ?? 0));
  const h = Math.floor(n / 60);
  const m = n % 60;
  if (h === 0) return `${m}m`;
  if (m === 0) return `${h}h`;
  return `${h}h ${m}m`;
}

/**
 * Renders a running stopwatch as hh:mm:ss (mm:ss under an hour).
 *
 * Seconds are shown only here, for the live clock: a ticking display with no
 * seconds looks frozen, while a stored entry with second precision would imply
 * an accuracy that "I started it when I sat down" does not have.
 */
export function formatElapsed(fromISO: string, nowMs: number): string {
  const started = Date.parse(fromISO);
  if (!Number.isFinite(started)) return '00:00';
  const secs = Math.max(0, Math.floor((nowMs - started) / 1000));
  const h = Math.floor(secs / 3600);
  const m = Math.floor((secs % 3600) / 60);
  const s = secs % 60;
  const pad = (v: number) => String(v).padStart(2, '0');
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}
