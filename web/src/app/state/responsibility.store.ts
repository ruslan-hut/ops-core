import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

export interface RespProcess {
  name: string;
  owner: string;
  ownerRaw?: string;
  secondary?: string;
  flags?: string[];
  /** Third tier of the cascade — labels for the Subprocess dropdown
   *  shown after Macro + Process are picked in the task form. Empty
   *  / missing → the dropdown stays empty for this branch. */
  subprocesses?: string[];
}

export interface RespMacro {
  owner: string;
  processes: RespProcess[];
}

export interface RespSituation { scenario: string; owner: string; process: string; }
export interface RespGreyZone { title: string; description: string; }

export interface RespMap {
  macros: Record<string, RespMacro>;
  roles: string[];
  glossary?: unknown;
  situations?: RespSituation[];
  greyZones?: RespGreyZone[];
  notionRoot?: string;
  driveRoot?: string;
  notionLinks?: Record<string, string>;
}

@Injectable({ providedIn: 'root' })
export class ResponsibilityStore {
  private readonly api = inject(ApiService);
  private readonly _data = signal<RespMap | null>(null);
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);

  readonly data = this._data.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  readonly macros = computed(() => {
    const d = this._data();
    if (!d) return [] as Array<{ name: string } & RespMacro>;
    return Object.entries(d.macros)
      .map(([name, m]) => ({ name, ...m }))
      .sort((a, b) => a.name.localeCompare(b.name, 'uk'));
  });

  load(force = false): Observable<RespMap> {
    if (!force && this._data()) {
      return new Observable((s) => { s.next(this._data() as RespMap); s.complete(); });
    }
    this._loading.set(true);
    this._error.set(null);
    return this.api.get<RespMap>('/responsibility-map').pipe(
      tap({
        next: (d) => { this._data.set(d); this._loading.set(false); },
        error: (e) => { this._loading.set(false); this._error.set(String(e?.error?.code ?? 'load_failed')); }
      })
    );
  }
}
