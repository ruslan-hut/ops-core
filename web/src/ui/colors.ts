/**
 * The label palette — the colour mark a project (and a task outside any
 * project) can wear. A bounded set on purpose: every name here has a
 * theme-tuned token pair in `tokens.css` (`--label-<name>` solid and
 * `--label-<name>-soft`), which is what lets a mark be readable in both
 * themes and keeps a board of thirty projects to a vocabulary a reader can
 * learn. There is no free-colour input anywhere in the UI.
 *
 * The names are the wire values: mirrors `tasks.Colors` in the API
 * (`api/internal/tasks/color.go`), which rejects anything else.
 */
export const LABEL_COLORS = [
  'slate', 'blue', 'teal', 'green', 'amber', 'red', 'violet', 'pink',
] as const;

/** One palette colour, or `''` / undefined for unmarked. */
export type DsLabelColor = typeof LABEL_COLORS[number];

/** True when `c` is a palette colour — guards a value off the wire. */
export function isLabelColor(c: string | undefined | null): c is DsLabelColor {
  return !!c && (LABEL_COLORS as readonly string[]).includes(c);
}

/** The utility class that carries a colour's `--mark` / `--mark-soft`
 *  variables (see "Colour marks" in tokens.css), or '' when unmarked — then
 *  a component's `var(--mark, …)` fallback keeps its neutral look. */
export function markClass(c: string | undefined | null): string {
  return isLabelColor(c) ? `ds-mark-${c}` : '';
}
