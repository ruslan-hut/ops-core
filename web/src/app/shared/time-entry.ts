import { Task, TimeEntry } from './models';

/** A timer entry this long is one to look at twice: the server's cap on one
 *  entry (`time_report.timer_cap_hours`, 10 h by default). Older entries were
 *  written before the cap and can be far longer. */
export const LONG_ENTRY_MINUTES = 10 * 60;

/** The entry a stop just wrote: the caller's newest timer-sourced row in the
 *  returned task, or null when it can't be told apart. */
export function justLoggedEntry(t: Task, email: string): TimeEntry | null {
  const me = email.trim().toLowerCase();
  if (!me) return null;
  const mine = (t.timeEntries ?? [])
    .filter((e) => e.source === 'timer' && e.author.trim().toLowerCase() === me)
    .sort((a, b) => b.at.localeCompare(a.at));
  return mine[0] ?? null;
}

/** The icon a flagged entry is marked with. */
export function flagIcon(flag: string | null | undefined): string {
  return flag === 'autoStopped' ? 'schedule' : flag === 'truncated' ? 'content_cut' : 'warning';
}

/** Why an entry deserves a second look in a log or a report, or null when it
 *  doesn't: the server cut it to the cap, the end of the working day stopped
 *  it, or it is a timer entry longer than the cap (written before there was
 *  one). */
export function entryFlag(e: Pick<TimeEntry, 'minutes' | 'source' | 'truncated' | 'autoStopped'>): 'truncated' | 'autoStopped' | 'long' | null {
  if (e.truncated) return 'truncated';
  if (e.autoStopped) return 'autoStopped';
  if (e.source === 'timer' && e.minutes > LONG_ENTRY_MINUTES) return 'long';
  return null;
}
