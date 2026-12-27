import { LOCALE_ID } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { LiveDatePipe } from './date.pipe';
import { ActiveLocaleId } from './locale';
import { TranslationService } from './translation.service';

describe('LiveDatePipe', () => {
  let lang = 'uk';
  let pipe: LiveDatePipe;

  beforeEach(() => {
    lang = 'uk';
    TestBed.configureTestingModule({
      providers: [
        LiveDatePipe,
        { provide: LOCALE_ID, useValue: new ActiveLocaleId({ lang: () => lang } as unknown as TranslationService) },
      ],
    });
    pipe = TestBed.inject(LiveDatePipe);
  });

  it('follows the language on a date that did not change', () => {
    const at = new Date(2026, 10, 6);
    const uk = pipe.transform(at, 'd MMMM');
    lang = 'en';
    expect(pipe.transform(at, 'd MMMM')).toBe('6 November');
    expect(uk).not.toBe('6 November');
  });

  it('has nothing to say about a missing date', () => {
    expect(pipe.transform(undefined, 'd MMM')).toBeNull();
    expect(pipe.transform('', 'd MMM')).toBeNull();
  });
});
