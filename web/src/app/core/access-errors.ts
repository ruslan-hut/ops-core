import { TranslateService } from '@ngx-translate/core';

/** Access refusals from the task and project endpoints → i18n keys. */
const ACCESS_ERRORS: Record<string, string> = {
  people_outside_project: 'errors.access.peopleOutside',
  visibility_exceeds_project: 'errors.access.visibilityExceedsProject',
  project_forbidden: 'errors.access.projectForbidden',
  invalid_project: 'errors.access.invalidProject',
  parent_project_mismatch: 'errors.access.parentProjectMismatch',
  parent_restricted: 'errors.access.parentRestricted',
};

/** The translated reason for an access refusal, or null for any other error.
 *  people_outside_project names who, from the response's details. */
export function accessErrorText(
  translate: TranslateService,
  e: { error?: { code?: string; details?: { people?: string[] } } } | null | undefined,
): string | null {
  const key = ACCESS_ERRORS[e?.error?.code ?? ''];
  return key ? translate.instant(key, { people: (e?.error?.details?.people ?? []).join(', ') }) : null;
}
