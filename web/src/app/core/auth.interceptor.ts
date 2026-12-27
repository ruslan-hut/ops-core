import { HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, switchMap, throwError } from 'rxjs';
import { SessionStore } from '../state/session.store';
import { AuthService } from './auth.service';

export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const session = inject(SessionStore);
  const router = inject(Router);
  const auth = inject(AuthService);

  const attach = () => {
    const t = session.token();
    return t ? req.clone({ setHeaders: { Authorization: `Bearer ${t}` } }) : req;
  };

  return next(attach()).pipe(
    catchError((err) => {
      // Public auth endpoints surface their own 401s (bad credentials, invalid
      // reset/refresh token). Don't blow away the (non-existent) session or
      // redirect — let the caller render the error inline.
      const isPublicAuth =
        req.url.includes('/auth/login') ||
        req.url.includes('/auth/refresh') ||
        req.url.includes('/auth/forgot-password') ||
        req.url.includes('/auth/reset-password');

      if (err.status !== 401 || isPublicAuth) {
        return throwError(() => err);
      }

      // Access token expired (15-min TTL). Try the refresh token once —
      // if it succeeds, retry the original request with the fresh token;
      // otherwise clear the session and bounce to /login. Forms that
      // sit open longer than 15 minutes used to lose their work here.
      const refreshToken = session.session()?.refreshToken;
      if (!refreshToken) {
        session.clear();
        router.navigate(['/login']);
        return throwError(() => err);
      }

      return auth.refresh().pipe(
        switchMap(() => next(attach())),
        catchError((refreshErr) => {
          // Only a definitive verdict on the refresh token itself ends the
          // session (invalid/expired/user gone/account disabled). A 429 from
          // the auth rate limiter, a network blip or a 5xx is transient —
          // keep the session so the user can simply retry.
          const status = (refreshErr as { status?: number })?.status;
          if (status === 401 || status === 403) {
            session.clear();
            router.navigate(['/login']);
          }
          return throwError(() => refreshErr);
        })
      );
    })
  );
};
