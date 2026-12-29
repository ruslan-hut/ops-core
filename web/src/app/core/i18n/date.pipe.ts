import { formatDate } from '@angular/common';
import { LOCALE_ID, Pipe, PipeTransform, inject } from '@angular/core';

/**
 * The offset of an IANA zone at a moment, as `+0200`: formatDate takes offsets
 * only, and a zone's own changes with the season.
 */
export function zoneOffset(at: Date, timeZone: string): string {
  const parts = new Intl.DateTimeFormat('en-US', { timeZone, timeZoneName: 'longOffset' }).formatToParts(at);
  const name = parts.find((p) => p.type === 'timeZoneName')?.value ?? '';
  return name.replace('GMT', '').replace(':', '') || '+0000';
}

/**
 * Angular's `date`, for screens whose rows stay up through a language switch:
 * a pure pipe keeps its first answer, so month and day names stayed in the
 * old language (see ActiveLocaleId). Impure, but it formats only when the
 * value, the format or the language is new. `timeZone` is an IANA name; without
 * it the time is the browser's.
 */
@Pipe({ name: 'date', pure: false })
export class LiveDatePipe implements PipeTransform {
  private readonly locale = inject(LOCALE_ID);
  private last: { value: unknown; format: string; locale: string; timeZone?: string; out: string | null } | null = null;

  transform(value: string | number | Date | null | undefined, format = 'mediumDate', timeZone?: string): string | null {
    // Reads the language signal, so a switch refreshes the view that asks.
    const locale = this.locale.toString();
    const l = this.last;
    if (l && l.value === value && l.format === format && l.locale === locale && l.timeZone === timeZone) return l.out;
    const out = value === null || value === undefined || value === '' ? null : formatDate(value, format, locale, timeZone && zoneOffset(new Date(value), timeZone));
    this.last = { value, format, locale, timeZone, out };
    return out;
  }
}
