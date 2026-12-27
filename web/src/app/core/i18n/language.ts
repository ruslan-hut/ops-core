export type Language = 'en' | 'uk';

export const SUPPORTED_LANGUAGES: readonly Language[] = ['uk', 'en'] as const;
export const DEFAULT_LANGUAGE: Language = 'uk';
export const LANG_STORAGE_KEY = 'opscore.lang';

export const LANGUAGE_LABELS: Record<Language, string> = {
  en: 'English',
  uk: 'Українська'
};

export const LANGUAGE_SHORT: Record<Language, string> = {
  en: 'EN',
  uk: 'УК'
};
