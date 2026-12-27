import { Injectable, inject, signal } from '@angular/core';
import { Observable, map, tap } from 'rxjs';

import { ApiService } from '../core/api.service';

/** Keys of the restricted sections (api/internal/sections.Registry). */
export type SectionKey = 'review' | 'influence' | 'payment_requests' | 'knowledge_graph' | 'onec_audit' | 'security';

export interface SectionUnitRef {
  id: string;
  name: string;
  /** The org tree no longer holds the unit: it grants nothing. */
  missing?: boolean;
}

export interface SectionUserRef {
  id: string;
  email?: string;
  name?: string;
  missing?: boolean;
}

/** One section on the admin's screen: the registry entry and its rule. */
export interface SectionView {
  key: SectionKey;
  path: string;
  /** Access is still decided inside the module (payment requests). */
  managedByModule?: boolean;
  /** System admins enter by role (the knowledge graph while in testing). */
  adminsIn?: boolean;
  units: SectionUnitRef[];
  users: SectionUserRef[];
  updatedAt?: string;
  updatedBy?: string;
}

export interface SectionChange {
  at: string;
  actor: string;
  section: string;
  addedUnits?: string[];
  removedUnits?: string[];
  addedUsers?: string[];
  removedUsers?: string[];
}

/**
 * Restricted sections: which ones the signed-in person may open (for the menu
 * and the route guards) and, for an admin, who each one is open to.
 *
 * The menu is convenience; the server answers every request of a section by
 * the same rule.
 */
@Injectable({ providedIn: 'root' })
export class SectionsStore {
  private readonly api = inject(ApiService);

  private readonly _mine = signal<readonly string[]>([]);
  readonly mine = this._mine.asReadonly();

  has(key: SectionKey): boolean {
    return this._mine().includes(key);
  }

  loadMine(): Observable<readonly string[]> {
    return this.api.get<{ sections: string[] }>('/me/sections').pipe(
      map((r) => (Array.isArray(r?.sections) ? r.sections : [])),
      tap((s) => this._mine.set(s)),
    );
  }

  /** For the shell: a failure leaves the entries out, the API still decides. */
  refreshMine(): void {
    this.loadMine().subscribe({ error: () => this._mine.set([]) });
  }

  list(): Observable<SectionView[]> {
    return this.api.get<{ sections: SectionView[] }>('/admin/sections').pipe(
      map((r) => (Array.isArray(r?.sections) ? r.sections : [])),
    );
  }

  save(key: SectionKey, unitIds: string[], userIds: string[]): Observable<SectionView> {
    return this.api.put<SectionView>(`/admin/sections/${encodeURIComponent(key)}`, { unitIds, userIds });
  }

  /** Names one person in the rule (`on`) or takes them out, the rest of the
   *  rule untouched. Answers the section as it now stands. */
  setPerson(key: SectionKey, userId: string, on: boolean): Observable<SectionView> {
    return this.api.put<SectionView>(
      `/admin/sections/${encodeURIComponent(key)}/people/${encodeURIComponent(userId)}`, { on },
    );
  }

  log(key: SectionKey): Observable<SectionChange[]> {
    return this.api.get<{ changes: SectionChange[] }>(`/admin/sections/${encodeURIComponent(key)}/log`).pipe(
      map((r) => (Array.isArray(r?.changes) ? r.changes : [])),
    );
  }
}
