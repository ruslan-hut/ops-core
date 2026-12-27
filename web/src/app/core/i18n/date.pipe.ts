import { formatDate } from '@angular/common';
import { LOCALE_ID, Pipe, PipeTransform, inject } from '@angular/core';

/**
 * Angular's `date`, for screens whose rows stay up through a language switch:
 * a pure pipe keeps its first answer, so month and day names stayed in the
 * old language (see ActiveLocaleId). Impure, but it formats only when the
 * value, the format or the language is new.
 */
@Pipe({ name: 'date', pure: false })
export class LiveDatePipe implements PipeTransform {
  private readonly locale = inject(LOCALE_ID);
  private last: { value: unknown; format: string; locale: string; out: string | null } | null = null;

  transform(value: string | number | Date | null | undefined, format = 'mediumDate'): string | null {
    // Reads the language signal, so a switch refreshes the view that asks.
    const locale = this.locale.toString();
    const l = this.last;
    if (l && l.value === value && l.format === format && l.locale === locale) return l.out;
    const out = value === null || value === undefined || value === '' ? null : formatDate(value, format, locale);
    this.last = { value, format, locale, out };
    return out;
  }
}
