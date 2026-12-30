import type { DsSelectOption } from './primitives/select.component';

/** Panel sections of a long filter list, in the order they are shown. */
export const FILTER_GROUPS = ['who', 'what', 'when', 'state'] as const;
export type DsFilterGroup = (typeof FILTER_GROUPS)[number];

interface FilterBase {
  /** The field's name in the change it emits — the query parameter, too. */
  key: string;
  label: string;
  group: DsFilterGroup;
  /** Field help, where the label does not say it all. */
  help?: string;
}

/** One filter of a list, described once: `<ds-toolbar>` builds its field, its
 *  chip and the count from this. */
export type DsFilter =
  | (FilterBase & { kind: 'one'; options: readonly DsSelectOption[]; value: string })
  /** Several of a long list; its change is read with `manyValues`. */
  | (FilterBase & { kind: 'many'; options: readonly DsSelectOption[]; value: readonly string[] })
  | (FilterBase & { kind: 'flag'; value: boolean })
  /** Two calendar days, YYYY-MM-DD; '' is an open end. */
  | (FilterBase & { kind: 'period'; fromKey: string; toKey: string; from: string; to: string });

/** Filter values by key; '' clears one. A flag is '1' or ''. */
export type DsFilterChange = Record<string, string>;

export interface ActiveFilter {
  key: string;
  /** What the filter is ("Status"); same as `text` for a flag. */
  label: string;
  text: string;
  /** The change that takes it off. */
  clear: DsFilterChange;
}

/** Not a comma: a value may be a name with one in it. */
const MANY_SEP = '\u001f';

/** The values of a `many` filter as its change carries them, and back. */
export function manyParam(values: readonly string[]): string { return values.join(MANY_SEP); }
export function manyValues(param: string): string[] { return param ? param.split(MANY_SEP) : []; }

/** More fields than this and the panel shows them under group captions. */
export const UNGROUPED_MAX = 6;

/** The filters that narrow the list now, in the order they are described. */
export function activeFilters(filters: readonly DsFilter[], day: (iso: string) => string): ActiveFilter[] {
  const out: ActiveFilter[] = [];
  for (const f of filters) {
    if (f.kind === 'period') {
      if (!f.from && !f.to) continue;
      const text = f.from === f.to ? day(f.from) : `${f.from ? day(f.from) : '…'} – ${f.to ? day(f.to) : '…'}`;
      out.push({ key: f.key, label: f.label, text, clear: { [f.fromKey]: '', [f.toKey]: '' } });
    } else if (f.kind === 'many') {
      if (!f.value.length) continue;
      const first = f.options.find((o) => o.value === f.value[0])?.label ?? f.value[0];
      const text = f.value.length > 1 ? `${first} +${f.value.length - 1}` : first;
      out.push({ key: f.key, label: f.label, text, clear: { [f.key]: '' } });
    } else if (f.value) {
      const text = f.kind === 'flag' ? f.label : f.options.find((o) => o.value === f.value)?.label ?? f.value;
      out.push({ key: f.key, label: f.label, text, clear: { [f.key]: '' } });
    }
  }
  return out;
}

/** The panel's sections: one without a caption, or one per group in use. */
export function filterSections(filters: readonly DsFilter[]): { group: DsFilterGroup | null; filters: DsFilter[] }[] {
  if (filters.length <= UNGROUPED_MAX) return [{ group: null, filters: [...filters] }];
  return FILTER_GROUPS
    .map((group) => ({ group, filters: filters.filter((f) => f.group === group) }))
    .filter((s) => s.filters.length > 0);
}
