import { Injectable, signal } from '@angular/core';

/** A named kanban filter preset. `params` is a /kanban query-param
 *  snapshot (scope / q / tag / role / dept / zone / sort), so a view is
 *  nothing more than a bookmarked deep-link — the board already knows
 *  how to apply every key. */
export interface SavedView {
  id: string;
  name: string;
  params: Record<string, string>;
}

const STORAGE_KEY = 'kanban.savedViews';

/**
 * Saved views — user-named filter presets, pinned into the sidebar's
 * Work section and surfaced in the command palette.
 *
 * Persisted per-device in localStorage (same tier as tasksTable.prefs:
 * a UI preference, not data — the source of truth for tasks stays on
 * the server).
 */
@Injectable({ providedIn: 'root' })
export class ViewsStore {
  private readonly _views = signal<SavedView[]>(load());
  readonly views = this._views.asReadonly();

  add(name: string, params: Record<string, string>): SavedView {
    const view: SavedView = {
      id: 'v' + Math.random().toString(36).slice(2, 10),
      name: name.trim(),
      params,
    };
    this._views.update((cur) => [...cur, view]);
    this.persist();
    return view;
  }

  remove(id: string): void {
    this._views.update((cur) => cur.filter((v) => v.id !== id));
    this.persist();
  }

  private persist(): void {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(this._views()));
    } catch {
      // Quota / private mode — views just won't survive the session.
    }
  }
}

function load(): SavedView[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (v): v is SavedView =>
        !!v && typeof v.id === 'string' && typeof v.name === 'string'
        && !!v.params && typeof v.params === 'object'
    );
  } catch {
    return [];
  }
}
