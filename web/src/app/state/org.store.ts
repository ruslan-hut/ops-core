import { Injectable, computed, inject, signal } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { Observable, map, of, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** One selectable org unit, labels only. Sourced from `GET /org/units`, which
 *  carries no people — the people-bearing `/org/tree` is management-gated. */
export interface OrgUnit {
  id: string;
  name: string;
  kind: 'department' | 'position';
  depth: number;
  active: boolean;
  /** "IT-відділ / Керівник IT-відділу" — disambiguates same-named posts. */
  path: string;
}

/**
 * The org unit label list.
 *
 * Cached for the session: the tree changes only when 1C pushes, and every
 * screen that names a unit (business processes, task detail) would otherwise
 * refetch the same few dozen rows on each open.
 */
@Injectable({ providedIn: 'root' })
export class OrgStore {
  private readonly api = inject(ApiService);
  private readonly translate = inject(TranslateService);

  private readonly _units = signal<OrgUnit[]>([]);
  private readonly _loaded = signal(false);

  readonly units = this._units.asReadonly();
  readonly departments = computed(() => this._units().filter((u) => u.kind === 'department'));

  /** Resolves a unit id to its full path ("IT / Head of IT").
   *
   *  A fallback matters: a unit deleted in 1C after a process was assigned to
   *  it still has to render as *something*, or the owner silently disappears
   *  from the screen and looks unset. It is a translated placeholder rather
   *  than the id, because the id is a 1C GUID — it names nothing to the
   *  person reading it, and it used to leak onto ordinary screens whenever
   *  the unit list hadn't loaded yet. */
  pathOf(unitId: string): string {
    return this._units().find((u) => u.id === unitId)?.path ?? this.unknownLabel(unitId);
  }

  /** The unit's own name, without its ancestors — for chips and other tight
   *  spots where a full path doesn't fit. Same fallback rule as pathOf. */
  nameOf(unitId: string): string {
    return this._units().find((u) => u.id === unitId)?.name ?? this.unknownLabel(unitId);
  }

  private unknownLabel(unitId: string): string {
    return unitId ? this.translate.instant('org.unknownUnit') : '';
  }

  /** Loads once per session. Subsequent calls are a no-op. */
  ensureLoaded(): Observable<OrgUnit[]> {
    if (this._loaded()) return of(this._units());
    return this.load();
  }

  load(): Observable<OrgUnit[]> {
    return this.api.get<{ units: OrgUnit[] }>('/org/units').pipe(
      map((r) => (Array.isArray(r?.units) ? r.units : [])),
      tap((units) => {
        this._units.set(units);
        this._loaded.set(true);
      })
    );
  }
}
