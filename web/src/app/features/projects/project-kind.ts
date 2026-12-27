import { Project, ProjectKind, ProjectLink } from '../../shared/models';

/** One editable row of the links editor (create + edit forms). */
export interface LinkRow { label: string; url: string; }

/** Kind marker icons — shared by the list card and the detail badge. */
export const KIND_ICON: Record<ProjectKind, string> = {
  product: 'deployed_code',
  initiative: 'rocket_launch',
};

/** True when a project carries something a product has no place for —
 *  switching it to product would clear these server-side, so the edit
 *  form asks first. Mirrors the server's `initiativeOnly` list. */
export function hasInitiativeOnlyData(p: Project): boolean {
  return !!(p.startDate || p.endDate || p.successCriteria?.trim() || p.kpiBonus
    || (p.targetMetrics?.length ?? 0) > 0 || p.parentId);
}

/** Trims rows and drops blank ones; the server validates the URLs and
 *  fills an empty label with the host. */
export function cleanLinkRows(rows: LinkRow[]): ProjectLink[] {
  return rows
    .map((r) => ({ label: (r.label ?? '').trim(), url: (r.url ?? '').trim() }))
    .filter((r) => r.label || r.url);
}

/** Error codes of the kind split → i18n keys under `projects.errors`. */
const KIND_ERRORS: Record<string, string> = {
  not_for_product: 'projects.errors.notForProduct',
  product_has_initiatives: 'projects.errors.productHasInitiatives',
  invalid_parent: 'projects.errors.invalidParent',
  invalid_link: 'projects.errors.invalidLink',
  missing_slug: 'projects.errors.missingSlug',
  invalid_slug: 'projects.errors.invalidSlug',
  slug_taken: 'projects.errors.slugTaken',
  assign_forbidden: 'errors.assignForbidden',
  route_forbidden: 'projects.errors.routeForbidden',
};

/** i18n key for a kind-split error code, or null for anything else (the
 *  caller then falls back to the server message as before). */
export function projectErrorKey(code: string | undefined): string | null {
  return (code && KIND_ERRORS[code]) || null;
}
