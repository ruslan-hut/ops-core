import { Injectable, computed, signal } from '@angular/core';
import { AuthUser, Session } from '../shared/models';

// v2 — schema bump for the two-axis role refactor (G1 PR3). v1 sessions
// still carry the legacy `role` field; loading them as v2 produces
// undefined.systemRole, which crashes the app. Bumping forces a re-login,
// which is fine for an internal tool of 7 users.
const SESSION_KEY = 'opscore_session_v2';

@Injectable({ providedIn: 'root' })
export class SessionStore {
  private readonly _session = signal<Session | null>(load());

  readonly session = this._session.asReadonly();
  readonly user = computed<AuthUser | null>(() => this._session()?.user ?? null);
  readonly token = computed<string | null>(() => this._session()?.token ?? null);
  readonly isAuthed = computed(() => this._session() !== null);
  readonly mustChangePassword = computed(() => this._session()?.user.mustChangePassword === true);

  // Role accessors. SystemRole is the only stored one; org position comes
  // from the tree via scope/unitId. Prefer the boolean computeds — a raw
  // string comparison belongs only in the role-edit screen.
  readonly systemRole   = computed(() => this._session()?.user.systemRole ?? null);
  /** Units the caller heads, subtree flattened — empty for a non-chief. */
  readonly scope = computed<readonly string[]>(() => this._session()?.user.scope ?? []);
  /** The unit containing the caller's position; empty when unplaced. */
  readonly unitId = computed(() => this._session()?.user.unitId ?? '');
  readonly isSystemAdmin = computed(() => this.systemRole() === 'admin');
  /** Every unit of the caller's department — the top-level group of the
   *  staffing schedule — whose work they read. Their own unit always counts. */
  readonly dept = computed<readonly string[]>(() => {
    const u = this._session()?.user;
    const dept = u?.dept ?? [];
    return u?.unitId && !dept.includes(u.unitId) ? [...dept, u.unitId] : dept;
  });
  /** Units whose work the caller manages as a team lead (1C `Тимлид`). */
  readonly lead = computed<readonly string[]>(() => this._session()?.user.lead ?? []);
  /** Heads at least one unit — the tree-derived replacement for isManager. */
  readonly isChief = computed(() => this.scope().length > 0);
  /** Heads every root unit (auth.SeesEverything). */
  readonly seesEverything = computed(() => this._session()?.user.seesEverything === true);
  /** May edit the knowledge graph: admins, or the explicit graph_editor grant. */
  readonly isGraphEditor = computed(() => this.isSystemAdmin() || this._session()?.user.graphEditor === true);
  /** May import and edit the process catalog and the responsibility matrix:
   *  admins, or the explicit matrix_editor grant. Mirrors httpx.CanEditMatrix. */
  readonly isMatrixEditor = computed(() => this.isSystemAdmin() || this._session()?.user.matrixEditor === true);
  /** Leads a підрозділ: manages its work, no headship. Mirrors auth.IsTeamLead. */
  readonly isTeamLead = computed(() => this.lead().length > 0);
  /** Has a team to look at: a chief, or a team lead (their department).
   *  Mirrors auth.LeadsPeople. */
  readonly leadsPeople = computed(() => this.isChief() || this.isTeamLead());

  set(s: Session): void {
    localStorage.setItem(SESSION_KEY, JSON.stringify(s));
    this._session.set(s);
  }

  updateToken(token: string, expiresIn: number): void {
    const cur = this._session();
    if (!cur) return;
    const next = { ...cur, token, expiresIn };
    localStorage.setItem(SESSION_KEY, JSON.stringify(next));
    this._session.set(next);
  }

  /** Replace the in-session user (e.g. after editing your own profile). */
  updateUser(user: AuthUser): void {
    const cur = this._session();
    if (!cur) return;
    const next = { ...cur, user };
    localStorage.setItem(SESSION_KEY, JSON.stringify(next));
    this._session.set(next);
  }

  clear(): void {
    localStorage.removeItem(SESSION_KEY);
    this._session.set(null);
  }
}

function load(): Session | null {
  try {
    const raw = localStorage.getItem(SESSION_KEY);
    return raw ? JSON.parse(raw) as Session : null;
  } catch {
    return null;
  }
}
