/**
 * The languages a document may be in (api documents.docLangs), in the order a
 * material's main version is chosen by: Ukrainian, else the first one there.
 * `label` is the button's short mark; the full name is `docLangs.<code>`.
 */
export const DOC_LANGS = [
  { code: 'uk', label: 'UA' },
  { code: 'en', label: 'EN' },
  { code: 'pl', label: 'PL' },
  { code: 'cs', label: 'CZ' },
  { code: 'de', label: 'DE' },
  { code: 'ru', label: 'RU' },
] as const;

/** A language's place in that order; an unknown one goes last. */
export function langOrder(code: string): number {
  const i = DOC_LANGS.findIndex((l) => l.code === code);
  return i < 0 ? DOC_LANGS.length : i;
}

export function langLabel(code: string): string {
  return DOC_LANGS.find((l) => l.code === code)?.label ?? code.toUpperCase();
}

/** The language versions of a document that the reader has (`versionIds`,
 *  which the server fills with what they read), itself included, main version
 *  first. Empty when it is the only one. */
export function versionsOf<T extends { id: string; lang: string; versionIds?: string[] }>(
  d: T, byId: ReadonlyMap<string, T>,
): T[] {
  const others = (d.versionIds ?? []).map((id) => byId.get(id)).filter((x): x is T => !!x && x.id !== d.id);
  if (!others.length) return [];
  return [d, ...others].sort((a, b) => langOrder(a.lang) - langOrder(b.lang) || a.id.localeCompare(b.id));
}
