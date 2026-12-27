/**
 * Where the responsibility hub is looking: which view, which processes tab,
 * and whether the matrix is narrowed to the caller's own rows.
 *
 * All three live in the query string so a reload or a shared link keeps the
 * place. Query params rather than path segments (unlike Work / Library): this
 * is one component with no child routes, the same shape as the Today lens.
 *
 * The defaults depend on who is looking. An editor lands on the process tree
 * they maintain; everyone else can't change anything here, and the question
 * they bring is "what am I responsible for" — so they land on the matrix
 * filtered to their own rows. Defaults are expressed by the absence of the
 * param, keeping `/responsibility` the canonical address for both.
 */
export type RespView = 'processes' | 'matrix';
export type RespProcTab = 'tree' | 'table';

export interface RespViewState {
  view: RespView;
  tab: RespProcTab;
  mine: boolean;
}

export interface RespViewParams {
  view?: string | null;
  tab?: string | null;
  mine?: string | null;
}

export function defaultRespView(canEdit: boolean): RespViewState {
  return canEdit
    ? { view: 'processes', tab: 'tree', mine: false }
    : { view: 'matrix', tab: 'tree', mine: true };
}

/** Unknown values fall back to the caller's default rather than erroring. */
export function respViewFromParams(p: RespViewParams, canEdit: boolean): RespViewState {
  const d = defaultRespView(canEdit);
  return {
    view: p.view === 'processes' || p.view === 'matrix' ? p.view : d.view,
    tab: p.tab === 'tree' || p.tab === 'table' ? p.tab : d.tab,
    mine: p.mine === '1' ? true : p.mine === '0' ? false : d.mine,
  };
}

/** The query params for a state — null (drop the param) wherever it equals the default. */
export function respViewQueryParams(
  s: RespViewState,
  canEdit: boolean,
): { view: string | null; tab: string | null; mine: string | null } {
  const d = defaultRespView(canEdit);
  return {
    view: s.view === d.view ? null : s.view,
    tab: s.tab === d.tab ? null : s.tab,
    mine: s.mine === d.mine ? null : s.mine ? '1' : '0',
  };
}
