import { HttpContext } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { AuthUser, PaymentRequestAccess, SystemRole, WikiEditorAccess } from '../shared/models';

export interface CreateUserResult extends AuthUser {
  generatedPassword?: string;
}

/** One selectable department/position from the 1C tree, flattened for a
 *  picker. `path` disambiguates same-named posts across departments. */
export interface OrgUnitOption {
  id: string;
  name: string;
  kind: 'department' | 'position';
  depth: number;
  path: string;
}

export interface ResetPasswordResult {
  generatedPassword?: string;
}

/** Payload for create-user. systemRole / orgRole / processRoles is the live
 *  shape expected by the backend after PR2. */
export interface CreateUserInput {
  email: string;
  name: string;
  systemRole: SystemRole;
  password?: string;
  /** Free-text org-unit label (Marketing / Sales / Production / ...).
   *  Distinct from processRoles. Drives the dept filter on kanban. */
  department?: string;
}

/** Patch shape for editing an existing user. Optional means "leave alone"
 *  — only provided keys are sent to the backend, matching the Patch handler.
 *  Date fields use "YYYY-MM-DD"; empty string clears. */
export interface PatchUserInput {
  extraUnits?: string[];
  /** Knowledge-graph write grant; false revokes. */
  graphEditor?: boolean;
  matrixEditor?: boolean;
  name?: string;
  systemRole?: SystemRole;
  // HR (Phase H1)
  birthDate?: string;
  hireDate?: string;
  position?: string;
  department?: string;
  managerEmail?: string;
  phone?: string;
  // HR (Phase H2)
  contractType?: string;
  address?: string;
  emergencyName?: string;
  emergencyPhone?: string;
  emergencyRelation?: string;
}

/**
 * What `users.Merge` leaves behind: the absorbed 1C duplicate, deactivated and
 * unlinked. A tombstone rather than a person — it can't log in and nothing
 * routes to it — so no list of people shows it.
 *
 * `inactive` + no `onecRef` identifies it exactly, with no marker field: Merge
 * is the only writer of that combination. `DELETE /users/:id` hard-deletes,
 * `account_state` isn't patchable, and a departed employee
 * (`onecsync.DeleteEmployee`) keeps their `onecRef` — so they stay listed,
 * which is right, since their tasks and comments still reference them.
 */
export function isMergeLeftover(u: Pick<AuthUser, 'accountState' | 'onecRef'>): boolean {
  return u.accountState === 'inactive' && !u.onecRef;
}

@Injectable({ providedIn: 'root' })
export class UsersStore {
  private readonly api = inject(ApiService);
  private readonly _users = signal<AuthUser[]>([]);
  readonly users = this._users.asReadonly();

  load(): Observable<AuthUser[]> {
    return this.api.get<AuthUser[]>('/users')
      .pipe(tap((u) => this._users.set(Array.isArray(u) ? u : [])));
  }

  byId(id: string): AuthUser | undefined {
    return this._users().find((u) => u.id === id);
  }

  private readonly _myTeam = signal<AuthUser[]>([]);
  readonly myTeam = this._myTeam.asReadonly();

  /** The people the caller heads, derived server-side from the 1C tree. Kept
   *  separate from `users` because it is scoped to the caller, not the whole
   *  directory, and every chief can read it — not only admins. */
  loadMyTeam(context?: HttpContext): Observable<AuthUser[]> {
    return this.api.get<AuthUser[]>('/team/my', undefined, context)
      .pipe(tap((u) => this._myTeam.set(Array.isArray(u) ? u : [])));
  }

  private readonly _orgUnits = signal<OrgUnitOption[]>([]);
  readonly orgUnits = this._orgUnits.asReadonly();

  /** Loads the org tree, flattened in render order, for the extra-units
   *  picker. Departments come first at depth 0 with their positions nested. */
  loadOrgUnits(): Observable<{ units: OrgUnitOption[] }> {
    return this.api.get<{ units: OrgUnitOption[] }>('/org/tree').pipe(
      tap((r) => this._orgUnits.set(Array.isArray(r?.units) ? r.units : []))
    );
  }

  /** Folds a 1C-created duplicate into an existing account, keeping the
   *  target's admin rights and credentials. */
  merge(targetId: string, fromUserId: string): Observable<AuthUser> {
    return this.api.post<AuthUser>(`/users/${targetId}/merge`, { fromUserId }).pipe(
      tap((u) => this._users.update((cur) => cur.map((x) => (x.id === u.id ? u : x))))
    );
  }

  create(input: CreateUserInput): Observable<CreateUserResult> {
    const body: Record<string, unknown> = {
      email: input.email,
      name: input.name,
      systemRole: input.systemRole,
    };
    if (input.password) body['password'] = input.password;
    if (input.department !== undefined) body['department'] = input.department;
    return this.api.post<CreateUserResult>('/users', body)
      .pipe(tap((u) => this._users.update((cur) => [...cur, stripGenerated(u)])));
  }

  patch(id: string, patch: PatchUserInput): Observable<AuthUser> {
    return this.api.patch<AuthUser>(`/users/${id}`, patch)
      .pipe(tap((u) => this._users.update((cur) => cur.map((x) => (x.id === id ? u : x)))));
  }

  paymentRequestAccess(id: string): Observable<PaymentRequestAccess> {
    return this.api.get<PaymentRequestAccess>(`/users/${id}/payment-request-access`);
  }

  setPaymentRequestGrant(id: string, granted: boolean): Observable<PaymentRequestAccess> {
    return this.api.put<PaymentRequestAccess>(`/users/${id}/payment-request-access`, { granted });
  }

  setPaymentRequestViewAll(id: string, viewAll: boolean): Observable<PaymentRequestAccess> {
    return this.api.put<PaymentRequestAccess>(`/users/${id}/payment-request-access`, { viewAll });
  }

  wikiEditor(id: string): Observable<WikiEditorAccess> {
    return this.api.get<WikiEditorAccess>(`/users/${id}/wiki-editor`);
  }

  setWikiEditor(id: string, granted: boolean): Observable<WikiEditorAccess> {
    return this.api.put<WikiEditorAccess>(`/users/${id}/wiki-editor`, { granted });
  }

  resetPassword(id: string): Observable<ResetPasswordResult> {
    return this.api.post<ResetPasswordResult>(`/users/${id}/reset-password`, {});
  }

  revokeSessions(id: string): Observable<void> {
    return this.api.post<void>(`/users/${id}/revoke-sessions`, {});
  }

  setTelegramPaused(id: string, paused: boolean): Observable<AuthUser> {
    return this.api.post<AuthUser>(`/users/${id}/telegram/pause`, { paused })
      .pipe(tap((u) => this._users.update((cur) => cur.map((x) => (x.id === id ? u : x)))));
  }

  unlinkTelegram(id: string): Observable<AuthUser> {
    return this.api.delete<AuthUser>(`/users/${id}/telegram`)
      .pipe(tap((u) => this._users.update((cur) => cur.map((x) => (x.id === id ? u : x)))));
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/users/${id}`)
      .pipe(tap(() => this._users.update((cur) => cur.filter((x) => x.id !== id))));
  }
}

function stripGenerated(u: CreateUserResult): AuthUser {
  return {
    id: u.id, email: u.email, name: u.name,
    systemRole: u.systemRole,
    // unitId / scope are 1C-derived and arrive on the next /auth/me or
    // token refresh — the create response doesn't carry them.
    telegramChatId: u.telegramChatId, telegramPaused: u.telegramPaused,
    telegramUsername: u.telegramUsername,
    mustChangePassword: u.mustChangePassword,
    createdAt: u.createdAt,
  };
}
