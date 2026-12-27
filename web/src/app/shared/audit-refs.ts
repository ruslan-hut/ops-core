/**
 * References in the «Аудит 1С» records: a 1C catalog item or document is
 * `Catalog.Контрагенты:UUID`, an infobase user `User:UUID`. The agent writes
 * only these; people see the name 1C has for them. The pattern is the
 * server's (api/internal/onecaudit/refs.go) — keep the two in step.
 */

export const REF_TYPES = [
  'Catalog', 'Document', 'ChartOfAccounts', 'ChartOfCharacteristicTypes',
  'ChartOfCalculationTypes', 'ExchangePlan', 'BusinessProcess', 'Task',
] as const;

const UUID = '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}';
const REF_SOURCE =
  `(?<![\\p{L}\\p{N}_.])((?:(?:${REF_TYPES.join('|')})\\.[\\p{L}_][\\p{L}\\p{N}_]*)|User):(${UUID})(?![0-9a-fA-F-])`;

function refPattern(): RegExp {
  return new RegExp(REF_SOURCE, 'gu');
}

/** A reference in its text form, the UUID lower-cased: the key names go by. */
export function refKey(type: string, id: string): string {
  return `${type}:${id.toLowerCase()}`;
}

/** The distinct references in a text, in order of appearance. */
export function findRefs(text: string | null | undefined): string[] {
  const out: string[] = [];
  if (!text) return out;
  for (const m of text.matchAll(refPattern())) {
    const k = refKey(m[1], m[2]);
    if (!out.includes(k)) out.push(k);
  }
  return out;
}

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/**
 * Puts the names into rendered HTML: each reference with a name becomes
 * `<span class="ds-ref" title="Type:UUID">name</span>`; one without stays as
 * written, so the UUID shows. Only text between tags is touched, never an
 * attribute.
 */
export function decorateRefs(html: string, names: ReadonlyMap<string, string>): string {
  if (names.size === 0) return html;
  return html
    .split(/(<[^>]*>)/)
    .map((part) =>
      part.startsWith('<')
        ? part
        : part.replace(refPattern(), (whole, type: string, id: string) => {
            const key = refKey(type, id);
            const name = names.get(key);
            return name ? `<span class="ds-ref" title="${escapeHtml(key)}">${escapeHtml(name)}</span>` : whole;
          }),
    )
    .join('');
}

/** A plain text with the names put in, for places that show no HTML. */
export function nameRefs(text: string, names: ReadonlyMap<string, string>): string {
  return text.replace(refPattern(), (whole, type: string, id: string) => names.get(refKey(type, id)) ?? whole);
}
