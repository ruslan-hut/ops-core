import { registerLocaleData } from '@angular/common';
import localeUk from '@angular/common/locales/uk';

import { TranslationService } from './translation.service';

// `en` ships with @angular/common; `uk` has to be registered, or every
// DatePipe with MMM / EEEE prints English month and day names to a team
// working in Ukrainian.
registerLocaleData(localeUk);

/**
 * LOCALE_ID that follows the active language.
 *
 * Angular reads LOCALE_ID once, as a string, and DatePipe normalises it
 * through String methods — which call toString() on a String object. So a
 * String subclass answering the live language gives every pipe created after
 * a switch the new locale without rebuilding the injector. A pipe that has
 * already rendered keeps its memoised output until its input changes or the
 * view is recreated. Screens that stay up through a switch take LiveDatePipe
 * (date.pipe.ts) in its place; elsewhere the stale name is the accepted cost
 * of not reloading.
 */
export class ActiveLocaleId extends String {
  constructor(private readonly i18n: TranslationService) { super(); }
  override toString(): string { return this.i18n.lang(); }
  override valueOf(): string { return this.toString(); }
}
