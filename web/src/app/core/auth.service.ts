import { Injectable, inject } from '@angular/core';
import { Observable, finalize, share, tap } from 'rxjs';
import { AuthUser, Session } from '../shared/models';
import { SessionStore } from '../state/session.store';
import { TimerStore } from '../state/timer.store';
import { ApiService } from './api.service';
import { RealtimeService } from './realtime.service';

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly api = inject(ApiService);
  private readonly session = inject(SessionStore);
  private readonly rt = inject(RealtimeService);
  private readonly timers = inject(TimerStore);

  login(email: string, password: string): Observable<Session> {
    return this.api.post<Session>('/auth/login', { email, password }).pipe(
      tap((s) => {
        this.session.set(s);
        this.rt.connect();
      })
    );
  }

  /** In-flight refresh, shared so parallel 401s coalesce into ONE request.
   *  Without this, a page reload with an expired access token fires a refresh
   *  per failed call and the /auth/refresh rate limit (1 rps, burst 5) 429s
   *  the surplus — which used to log the user out. */
  private inflightRefresh: Observable<{ token: string; expiresIn: number; user: AuthUser }> | null = null;

  refresh(): Observable<{ token: string; expiresIn: number; user: AuthUser }> {
    if (this.inflightRefresh) return this.inflightRefresh;
    const refreshToken = this.session.session()?.refreshToken;
    this.inflightRefresh = this.api
      .post<{ token: string; expiresIn: number; user: AuthUser }>('/auth/refresh', { refreshToken })
      .pipe(
        tap((r) => {
          this.session.updateToken(r.token, r.expiresIn);
          // Propagate any role/profile changes the admin made since last
          // login — refresh re-fetches the user from the DB on the server.
          this.session.updateUser(r.user);
        }),
        finalize(() => (this.inflightRefresh = null)),
        share()
      );
    return this.inflightRefresh;
  }

  /**
   * Replace the current password. The server returns a fresh token pair so the
   * cleared `mustChangePassword` claim takes effect immediately — we drop it
   * straight into the session store, which also re-routes guards.
   */
  changePassword(currentPassword: string, newPassword: string): Observable<Session> {
    return this.api
      .post<Session>('/auth/change-password', { currentPassword, newPassword })
      .pipe(tap((s) => {
        this.session.set(s);
        this.rt.connect();
      }));
  }

  /**
   * Kick off the self-service password reset flow. The server replies with 204
   * regardless of whether the email maps to a real user, so the UI cannot
   * distinguish "sent" from "not sent" — and neither can an attacker.
   */
  forgotPassword(email: string): Observable<void> {
    return this.api.post<void>('/auth/forgot-password', { email });
  }

  /**
   * Complete the reset flow with the token from the email link.
   * Returns 204 on success; 401 invalid_token if the link was wrong/expired/used.
   */
  resetPassword(token: string, newPassword: string): Observable<void> {
    return this.api.post<void>('/auth/reset-password', { token, newPassword });
  }

  logout(): void {
    this.rt.disconnect();
    // The timer snapshot is a root singleton and the shell remounts on the
    // next login, so a stale clock would otherwise greet the next user.
    this.timers.clear();
    // Sent so the server can end this session; the others go on.
    const refreshToken = this.session.session()?.refreshToken;
    this.api.post<void>('/auth/logout', { refreshToken }).subscribe({
      complete: () => this.leave(),
      error: () => this.leave()
    });
  }

  /** Ends the session and reloads, so no root store keeps the previous
   *  user's tasks in memory for the next sign-in in this tab. Also drops
   *  any service-worker API cache a previous app version kept (it was not
   *  keyed by user). */
  private leave(): void {
    this.session.clear();
    const purge = typeof caches === 'undefined'
      ? Promise.resolve()
      : caches.keys()
        .then((keys) => Promise.all(keys.filter((k) => k.includes('api-freshness')).map((k) => caches.delete(k))))
        .then(() => undefined);
    purge.catch(() => undefined).finally(() => location.assign('/login'));
  }

  /** Called from app bootstrap to resume realtime if a persisted session exists. */
  bootstrap(): void {
    if (this.session.isAuthed()) this.rt.connect();
  }
}
