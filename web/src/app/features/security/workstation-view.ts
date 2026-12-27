import { CleanupRun, WorkstationFlag, WorkstationStatus } from '../../state/workstations.store';

/** How a flag reads: an i18n key and its parameters. */
export interface FlagText {
  key: string;
  params: Record<string, string | number>;
}

/** The flag in words. Missed days read as dd.MM. */
export function flagText(f: WorkstationFlag): FlagText {
  switch (f.code) {
    case 'silent':
      return { key: 'security.flags.silent', params: { n: f.workdays ?? 0 } };
    case 'missed_scheduled':
      return { key: 'security.flags.missed', params: { days: (f.days ?? []).map(shortDay).join(', ') } };
    case 'dry_run':
      return { key: 'security.flags.dryRun', params: {} };
    case 'errors':
      return { key: 'security.flags.errors', params: { n: f.errors ?? 0 } };
  }
}

/** 2026-12-07 → 07.12. */
export function shortDay(day: string): string {
  const [, m, d] = day.split('-');
  return d && m ? `${d}.${m}` : day;
}

/** A byte count in the largest unit that keeps it at or above 1, one
 *  decimal from MB up; the unit is an i18n key under security.units. */
export function bytesParts(n: number): { value: string; unit: string } {
  const units = ['b', 'kb', 'mb', 'gb', 'tb'];
  let v = Math.max(0, n);
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return { value: i >= 2 ? v.toFixed(1) : String(Math.round(v)), unit: units[i] };
}

/** How long a run took, in whole seconds. */
export function runSeconds(r: Pick<CleanupRun, 'startedAt' | 'finishedAt'>): number {
  const s = (Date.parse(r.finishedAt) - Date.parse(r.startedAt)) / 1000;
  return Number.isFinite(s) && s > 0 ? Math.round(s) : 0;
}

/** Retired PCs last, then the ones with flags, then by name. */
export function sortStatuses(list: readonly WorkstationStatus[]): WorkstationStatus[] {
  return [...list].sort((a, b) =>
    Number(!a.active) - Number(!b.active) ||
    Number(b.flags.length > 0) - Number(a.flags.length > 0) ||
    a.computer.localeCompare(b.computer));
}
