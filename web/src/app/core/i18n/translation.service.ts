import { Injectable, effect, inject, signal } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import {
  DEFAULT_LANGUAGE, LANG_STORAGE_KEY, Language, SUPPORTED_LANGUAGES
} from './language';

/**
 * Thin signal-friendly wrapper over @ngx-translate/core.
 * Owns the active language signal, persists user choice, and keeps <html lang> in sync.
 */
@Injectable({ providedIn: 'root' })
export class TranslationService {
  private readonly translate = inject(TranslateService);

  readonly lang = signal<Language>(this.detectInitial());
  private wanted: Language = this.lang();

  constructor() {
    this.translate.addLangs([...SUPPORTED_LANGUAGES]);
    this.translate.setDefaultLang(DEFAULT_LANGUAGE);

    effect(() => {
      const l = this.lang();
      this.translate.use(l);
      document.documentElement.setAttribute('lang', l);
      try { localStorage.setItem(LANG_STORAGE_KEY, l); } catch { /* private mode */ }
    });
  }

  /** The signal moves once the dictionary is there: a computed that reads
   *  `lang()` and then `t()` would otherwise keep the old language's words. */
  setLang(l: Language): void {
    this.wanted = l;
    this.translate.use(l).subscribe({ next: () => { if (this.wanted === l) this.lang.set(l); } });
  }

  /** Synchronous lookup — prefer the `t` pipe in templates. */
  t(key: string, params?: Record<string, unknown>): string {
    return this.translate.instant(key, params);
  }

  private detectInitial(): Language {
    try {
      const stored = localStorage.getItem(LANG_STORAGE_KEY);
      if (stored && (SUPPORTED_LANGUAGES as readonly string[]).includes(stored)) {
        return stored as Language;
      }
    } catch { /* private mode */ }
    const nav = (typeof navigator !== 'undefined' ? navigator.language : '') || '';
    if (nav.toLowerCase().startsWith('uk')) return 'uk';
    if (nav.toLowerCase().startsWith('en')) return 'en';
    return DEFAULT_LANGUAGE;
  }
}
