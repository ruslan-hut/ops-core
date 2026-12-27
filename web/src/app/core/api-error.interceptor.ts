import { HttpContext, HttpContextToken, HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { Injector, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { catchError, throwError } from 'rxjs';

import { environment } from '../../environments/environment';
import { ToastService } from '../../ui/primitives/toast.service';

/**
 * Makes a dead backend visible.
 *
 * Almost every list screen loads with `store.load().subscribe()` and no error
 * arm, so a failing request used to do nothing at all: the store kept its
 * empty array, the component rendered its "nothing here yet" state, and the
 * only trace was an uncaught `HttpErrorResponse` in the console. A reader had
 * no way to tell an empty library from an unreachable one — the screens that
 * look most broken are exactly the ones with a good empty state.
 *
 * Fixing that per-store would mean an error signal and an error template in
 * ~25 components. This catches the same class in one place: the failures that
 * are *about the connection* (offline, 5xx) get a toast with a retry, once,
 * however many parallel loads tripped over them.
 *
 * What it deliberately does NOT touch:
 *  - 4xx other than the zombie-session case. A 422 or a 409 is a specific
 *    answer to a specific action, and its handler renders it inline where the
 *    user is looking.
 *  - the public auth endpoints. Login, refresh-on-the-login-page and the
 *    password-reset flow all show their errors in the form.
 *
 * Registered *before* `authInterceptor`, so what reaches it is the outcome
 * after the refresh-and-retry has had its turn, not the 401 that triggered it.
 */

/** Suppression window for repeats of the same message, in ms. A screen that
 *  fans out six loads at once must not stack six identical toasts. */
const DEDUPE_MS = 6000;

/**
 * Set on a request whose caller shows 1C being off or unreachable itself (the
 * payment request form): its `onec_*` 5xx answers get no reload toast.
 */
export const OWN_ONEC_STATE = new HttpContextToken<boolean>(() => false);

/** A context carrying OWN_ONEC_STATE, for ApiService calls. */
export function ownOneCState(): HttpContext {
  return new HttpContext().set(OWN_ONEC_STATE, true);
}

/**
 * Set on a write whose caller reports the failure itself, naming what wasn't
 * saved and offering to send it again (TaskMovesService.failed).
 */
export const OWN_FAILURE = new HttpContextToken<boolean>(() => false);

/** A context carrying OWN_FAILURE, for ApiService calls. */
export function ownFailure(): HttpContext {
  return new HttpContext().set(OWN_FAILURE, true);
}

/** A change to a task, as opposed to a read or an AI draft asked for by POST. */
function isTaskWrite(method: string, url: string): boolean {
  return method !== 'GET' && method !== 'HEAD'
    && /^\/tasks(\/|$)/.test(url.slice(environment.apiBase.length)) && !url.endsWith('/suggest');
}

let lastMessage = '';
let lastAt = 0;

/** Exported for tests — the module-level dedupe is otherwise sticky. */
export function resetApiErrorDedupe(): void {
  lastMessage = '';
  lastAt = 0;
}

export const apiErrorInterceptor: HttpInterceptorFn = (req, next) => {
  // Only the backend is in scope. Assets — the i18n dictionaries, the wiki
  // JSON, stages.json — go through HttpClient too, and a missing one is a
  // build problem, not something to tell the reader about mid-task.
  if (!req.url.startsWith(environment.apiBase)) return next(req);

  const toasts = inject(ToastService);
  // Resolved lazily, not as `inject(TranslateService)` here: the translate
  // loader fetches its dictionaries over this same HttpClient, so asking for
  // the service while it is still being constructed is a DI cycle, and the
  // symptom is the whole UI rendering raw `nav.today`-style keys. By the time
  // an API call can fail, the service exists.
  const injector = inject(Injector);

  return next(req).pipe(
    catchError((err: unknown) => {
      if (!(err instanceof HttpErrorResponse)) return throwError(() => err);

      const translate = injector.get(TranslateService);
      const isPublicAuth =
        req.url.includes('/auth/login') ||
        req.url.includes('/auth/forgot-password') ||
        req.url.includes('/auth/reset-password');

      // status 0 is the browser's "the request never got an answer" —
      // offline, DNS, a dev API that isn't running, a blocked CORS preflight.
      const key =
        err.status === 0 ? 'errors.unreachable'
          : err.status >= 500 ? 'errors.server'
            : null;

      const ownOneC = req.context.get(OWN_ONEC_STATE) && String(err.error?.code ?? '').startsWith('onec_');

      if (key && req.context.get(OWN_FAILURE)) return throwError(() => err);

      if (key && isTaskWrite(req.method, req.url)) {
        // Said every time: a second change that wasn't saved is news, not a repeat.
        toasts.danger(translate.instant(err.status === 0 ? 'errors.notSaved.unreachable' : 'errors.notSaved.server'), { duration: 10000 });
      } else if (key && !isPublicAuth && !ownOneC) {
        const message = translate.instant(key);
        const now = Date.now();
        if (message !== lastMessage || now - lastAt > DEDUPE_MS) {
          lastMessage = message;
          lastAt = now;
          toasts.danger(message, {
            duration: 0,
            actionLabel: translate.instant('errors.retry'),
            onAction: () => location.reload(),
          });
        }
      }

      return throwError(() => err);
    }),
  );
};
