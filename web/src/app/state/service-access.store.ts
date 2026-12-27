import { Injectable, inject } from '@angular/core';
import { Observable, map, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** One of a service's roles, named in both languages. */
export interface ServiceRole {
  code: string;
  nameEn: string;
  nameUk: string;
}

/** A service that signs people in through OpsCore (OpenID Connect). */
export interface ServiceClient {
  id: string;
  name: string;
  redirectUris: string[];
  roles: ServiceRole[];
  active: boolean;
  createdAt: string;
  createdBy: string;
  secretRotatedAt: string;
}

export interface ServiceRow extends ServiceClient {
  people: number;
}

/** Where the issuer is and whether OpsCore can sign for services at all. */
export interface ServiceSetup {
  issuer: string;
  ready: boolean;
}

/** A person's access to a service. */
export interface ServiceGrant {
  userId: string;
  clientId: string;
  role: string;
  grantedBy: string;
  grantedByName: string;
  grantedAt: string;
  updatedAt: string;
  name?: string;
  email?: string;
  active?: boolean;
}

/** A person's grant as their card lists it, with the service's name and roles. */
export interface UserServiceGrant extends ServiceGrant {
  serviceName: string;
  roles: ServiceRole[];
}

/** A row of the journal: grant, role change, revocation or sign-in. */
export interface ServiceEvent {
  id: string;
  at: string;
  kind: 'grant' | 'role_change' | 'revoke' | 'login';
  clientId: string;
  userId: string;
  userName?: string;
  actorName?: string;
  role?: string;
  prevRole?: string;
  result?: 'ok' | 'no_access' | 'inactive' | 'bad_password';
}

export interface ServiceDraft {
  id?: string;
  name: string;
  redirectUris: string[];
  roles: ServiceRole[];
  active: boolean;
}

/** Access to services (`api/internal/svcaccess`): the services, who holds
 *  which role in each, and the journal. Admin only; each screen reads what it
 *  shows, nothing is cached across screens. */
@Injectable({ providedIn: 'root' })
export class ServiceAccessStore {
  private readonly api = inject(ApiService);

  /** A secret just made, handed from the create form to the card once. Kept in
   *  memory only — never in history state, which survives a reload. */
  private pendingSecret: { id: string; secret: string } | null = null;

  /** Hands the secret made for `id` over once; a second call gets nothing. */
  takeSecret(id: string): string | null {
    const p = this.pendingSecret;
    this.pendingSecret = null;
    return p && p.id === id ? p.secret : null;
  }

  list(): Observable<{ services: ServiceRow[]; setup: ServiceSetup }> {
    return this.api.get('/admin/services');
  }

  get(id: string): Observable<{ service: ServiceClient; grants: ServiceGrant[]; setup: ServiceSetup }> {
    return this.api.get(`/admin/services/${encodeURIComponent(id)}`);
  }

  /** The secret comes back here and nowhere else. */
  create(draft: ServiceDraft): Observable<{ service: ServiceClient; secret: string }> {
    return this.api.post<{ service: ServiceClient; secret: string }>('/admin/services', draft).pipe(
      tap((r) => (this.pendingSecret = { id: r.service.id, secret: r.secret })),
    );
  }

  patch(id: string, draft: Partial<ServiceDraft>): Observable<ServiceClient> {
    return this.api.patch<{ service: ServiceClient }>(`/admin/services/${encodeURIComponent(id)}`, draft)
      .pipe(map((r) => r.service));
  }

  rotateSecret(id: string): Observable<{ secret: string; secretRotatedAt: string }> {
    return this.api.post(`/admin/services/${encodeURIComponent(id)}/secret`, {});
  }

  grant(id: string, userId: string, role: string): Observable<ServiceGrant> {
    return this.api.put(`/admin/services/${encodeURIComponent(id)}/grants/${encodeURIComponent(userId)}`, { role });
  }

  revoke(id: string, userId: string): Observable<unknown> {
    return this.api.delete(`/admin/services/${encodeURIComponent(id)}/grants/${encodeURIComponent(userId)}`);
  }

  userGrants(userId: string): Observable<UserServiceGrant[]> {
    return this.api.get<{ grants: UserServiceGrant[] }>('/admin/service-grants', { user: userId })
      .pipe(map((r) => r.grants));
  }

  log(filter: { client?: string; user?: string; limit?: number }): Observable<ServiceEvent[]> {
    return this.api.get<{ events: ServiceEvent[] }>('/admin/service-log', {
      client: filter.client, user: filter.user, limit: filter.limit ? String(filter.limit) : undefined,
    }).pipe(map((r) => r.events));
  }
}

/** A role's name in the current language, the code when it is unknown. */
export function roleName(roles: readonly ServiceRole[], code: string | undefined, lang: string): string {
  if (!code) return '';
  const r = roles.find((x) => x.code === code);
  if (!r) return code;
  return (lang === 'uk' ? r.nameUk : r.nameEn) || code;
}

/** Redirect URIs as an admin types them: one a line, blanks dropped. */
export function parseRedirects(text: string): string[] {
  return text.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
}
