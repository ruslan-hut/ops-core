import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { catchError, map, of } from 'rxjs';
import { PaymentRequestsStore } from '../state/payment-requests.store';
import { SectionKey, SectionsStore } from '../state/sections.store';
import { SessionStore } from '../state/session.store';

export const authGuard: CanActivateFn = (_route, state) => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (!session.isAuthed()) {
    // Carry the requested URL so a shared deep link (e.g. a task's
    // `?open=` link) lands where it pointed once the user signs in.
    router.navigate(['/login'], { queryParams: { returnUrl: state.url } });
    return false;
  }
  if (session.mustChangePassword()) {
    router.navigate(['/change-password']);
    return false;
  }
  return true;
};

/**
 * Guard for the change-password screen itself: only meaningful while signed in.
 * Sends already-rotated users back to the app so they don't get a dead-end form.
 */
export const changePasswordGuard: CanActivateFn = () => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (!session.isAuthed()) {
    router.navigate(['/login']);
    return false;
  }
  if (!session.mustChangePassword()) {
    router.navigate(['/dashboard']);
    return false;
  }
  return true;
};

/**
 * systemAdminGuard gates routes whose backend uses RequireSystemAdmin —
 * user CRUD, integrations, role migration.
 */
export const systemAdminGuard: CanActivateFn = () => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (session.isSystemAdmin()) return true;
  router.navigate(['/work']);
  return false;
};

/**
 * chiefOrAdminGuard gates routes whose backend uses
 * RequireSystemAdminOrChief — /team, /analytics, /users (read), reports,
 * the responsibility import.
 */
export const chiefOrAdminGuard: CanActivateFn = () => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (session.isSystemAdmin() || session.isChief()) return true;
  router.navigate(['/work']);
  return false;
};

/**
 * teamGuard gates the team screens — /team, /analytics, /people, the
 * dashboard: the management tier plus team leads, whose team is their whole
 * department. The server's RequireSystemAdminOrChief admits the same people.
 */
export const teamGuard: CanActivateFn = () => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (session.isSystemAdmin() || session.leadsPeople()) return true;
  router.navigate(['/work']);
  return false;
};

/**
 * paymentRequestsGuard asks the server, because the section depends on things the
 * session does not hold: an admin's grant, the 1C role, being named on a request.
 * If the question itself fails the page opens and shows its own error, rather than
 * sending someone with access away as if they had none.
 */
export const paymentRequestsGuard: CanActivateFn = () => {
  const store = inject(PaymentRequestsStore);
  const router = inject(Router);
  return store.loadAccess().pipe(
    map((canOpen) => canOpen || router.createUrlTree(['/work'])),
    catchError(() => of(true)),
  );
};

/** Knowledge-graph editors: system admins or holders of the graph_editor grant. */
export const graphEditorGuard: CanActivateFn = () => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (!session.isAuthed()) {
    router.navigate(['/login']);
    return false;
  }
  if (!session.isGraphEditor()) {
    router.navigate(['/graph']);
    return false;
  }
  return true;
};

/** Responsibility-matrix editors: system admins or holders of the
 *  matrix_editor grant (the server's RequireMatrixEditor). */
export const matrixEditorGuard: CanActivateFn = () => {
  const session = inject(SessionStore);
  const router = inject(Router);
  if (!session.isAuthed()) {
    router.navigate(['/login']);
    return false;
  }
  if (!session.isMatrixEditor()) {
    router.navigate(['/responsibility']);
    return false;
  }
  return true;
};

/**
 * sectionGuard opens a restricted section's routes to the people its rule
 * names (api/internal/sections) — asked of the server, because the rule is the
 * admin's and changes without a new sign-in. If the question itself fails the
 * page opens and shows the server's own 403, rather than sending someone with
 * access away.
 */
export function sectionGuard(key: SectionKey): CanActivateFn {
  return () => {
    const store = inject(SectionsStore);
    const router = inject(Router);
    return store.loadMine().pipe(
      map((mine) => mine.includes(key) || router.createUrlTree(['/work'])),
      catchError(() => of(true)),
    );
  };
}
