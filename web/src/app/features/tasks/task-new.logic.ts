/**
 * Pure rules behind the create form, kept out of the component so they can be
 * spec'd (the same split as `quick-create.logic.ts`).
 */

/**
 * Whether the doer list is still what the form opened with: nobody, or the
 * author alone — `ngOnInit` pre-fills self so the form is valid without a
 * choice being made.
 *
 * Picking a project takes the project's responsible as the task's, which is
 * right on a fresh form and wrong once someone has named a doer themselves:
 * the project sits below the assignment block, so replacing the choice there
 * happens off-screen. Mirrors nothing server-side — the server takes whoever
 * the form sends.
 */
export function responsibleUntouched(
  responsible: readonly { email: string }[],
  me: string | undefined,
): boolean {
  if (responsible.length === 0) return true;
  if (!me || responsible.length > 1) return false;
  return responsible[0].email.trim().toLowerCase() === me.trim().toLowerCase();
}
