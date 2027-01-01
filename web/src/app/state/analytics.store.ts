import { HttpContext } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { ownFailure } from '../core/api-error.interceptor';
import { TaskPage, TaskPageState } from '../shared/paged-tasks';

export interface EscalationCounts { l1: number; l2: number; l3: number; }
export interface BPScoreBuckets { '0_3': number; '4_6': number; '7': number; }
export interface TopBlocker {
  taskId: string;
  title: string;
  unitId?: string;
  blockedSeconds: number;
}
/** One department's overdue count. An empty `unitId` is the "no owning
 *  department" bucket. */
export interface UnitOverdue { unitId: string; overdue: number; }

export interface SlipUnit { unitId: string; moves: number; tasks: number; }
export interface SlipPerson { email: string; name?: string; moves: number; tasks: number; }
export interface SlipTask {
  taskId: string;
  title: string;
  unitId?: string;
  moves: number;
  originalDeadline?: string;
  deadline?: string;
  slipDays: number;
}
/** How much deadlines move (api/internal/analytics/slips.go). Counted over
 *  the tasks the viewer can read. */
/** GET /analytics/task-changes — see analytics.TaskChanges on the server. */
export interface ChangeCount { key: string; changes: number; tasks: number }
export interface ChangePerson { email: string; name?: string; changes: number; tasks: number; roles: Record<string, number> }
export interface ChangeWeek { week: string; changes: number; tasks: number; deadlineMoves: number }
export interface ChangedTask {
  taskId: string; title: string; status: string; unitId?: string; projectId?: string;
  changes: number; deadlineMoves: number;
  fields: string[]; statuses: string[]; roles: string[]; editors: string[];
  originalDeadline?: string; deadline?: string; lastAt: string;
}
export interface TaskChanges {
  from: string; to: string;
  tasks: number; changedTasks: number; changedShare: number; changes: number;
  byField: ChangeCount[]; byStatus: ChangeCount[]; byRole: ChangeCount[]; byPerson: ChangePerson[];
  deadline: { moves: number; tasksMoved: number; movedShare: number; movedTwice: number; avgShiftDays: number; shiftMeasured: number };
  weeks: ChangeWeek[];
  list: ChangedTask[];
}
/** The period (YYYY-MM-DD, both days included) and what narrows it. */
export interface TaskChangesFilter { from: string; to: string; unit?: string; project?: string; person?: string }

export interface DeadlineSlips {
  moves: number;
  tasksMoved: number;
  byVia: { edit: number; request: number; escalation: number };
  avgShiftDays: number;
  onTimeOriginal: number;
  onTimeCurrent: number;
  closedWithOriginal: number;
  byUnit: SlipUnit[];
  byPerson: SlipPerson[];
  topTasks: SlipTask[];
}

export interface ExecDashboard {
  taskCompletionRate30d: number;
  avgTimeToCloseDays: number;
  activeEscalations: EscalationCounts;
  bpScoreDistribution: BPScoreBuckets;
  topBlockers: TopBlocker[];
  overdueByUnit: UnitOverdue[];
  deadlineSlips?: DeadlineSlips;
  windowDays: number;
}

export interface ManagerStats {
  email: string;
  name?: string;
  systemRole: string;
  orgRole: string;
  unpackRate: number;
  createdTaskCount: number;
  avgCheckinsPerWeek: number;
  overdueWithoutAction: number;
  overdueResponsible: number;
  selfCreated: number;
  received: number;
  bpsCreated90d: number;
}

export interface ManagementHealth {
  windowDays: number;
  bpCreatedWindowDays: number;
  bpCadenceTarget: number;
  managers: ManagerStats[];
}

// Bonus period summary — admin/manager view of cross-functional payouts
// for a given month. Mirrors api/internal/bonuses.PeriodSummary.
export interface BonusPerUser {
  userEmail: string;
  userName: string;
  total: number;
  records: number;
}

export interface BonusRecord {
  id: string;
  taskId: string;
  taskTitle: string;
  userEmail: string;
  userName: string;
  baseBonus: number;
  sharedAmong: number;
  multiplier: number;
  effective: number;
  zones: string[];
  period: string;
  earnedAt: string;
}

export interface BonusPeriodSummary {
  period: string;
  grandTotal: number;
  perUser: BonusPerUser[];
  recent: BonusRecord[];
}

// Kudos leaderboard — entry mirrors api/internal/me.KudosLeaderEntry.
export interface KudosLeader {
  userEmail: string;
  userName: string;
  received: number;
  givers: number;
}

export interface KudosLeaderboardData {
  period: string;
  total: number;
  entries: KudosLeader[];
}

// ── Cockpit (workload + performance per person) ────────────────────────

/** Per-person current load snapshot. Mirrors analytics.PersonWorkload. */
export interface PersonWorkload {
  email: string;
  name?: string;
  position?: string;
  openCount: number;
  overdueCount: number;
  criticalOpen: number;
  dueThisWeek: number;
  blockedOpen: number;
  onLeave?: boolean;
  loadScore: number;
}

export interface WorkloadResponse {
  rows: PersonWorkload[];
  /** True when the caller is admin / CEO / COO — UI uses this to mark
   *  "you're seeing everyone" vs "you're seeing your zone only". */
  isTopExec: boolean;
}

/** Per-person rolling-window scoreboard. Mirrors analytics.PersonPerformance. */
export interface PersonPerformance {
  email: string;
  name?: string;
  position?: string;
  completed: number;
  onTimeRate: number;
  avgTimeToCloseDays: number;
  escalationsRaised: number;
  reopenedCount: number;
  sampleSize: number;
}

export interface PerformanceResponse {
  rows: PersonPerformance[];
  windowDays: number;
  isTopExec: boolean;
}

/** TaskBrief — the slim shape used by drill-down lists. Mirrors
 *  analytics.TaskBrief; doesn't carry the full Task fields. */
export interface CockpitTaskBrief {
  id: string;
  title: string;
  status: string;
  priority?: string;
  deadline?: string;
  doneAt?: string;
}

export interface CockpitEscalationBrief {
  taskId: string;
  taskTitle: string;
  level: number;
  reason?: string;
  createdAt: string;
}

/** Monthly trends — parallel arrays, all the same length as `months`.
 *  Mirrors analytics.Trends. */
export interface TrendsResponse {
  months: string[];          // ["2025-12", "2026-01", ...]
  closures: number[];
  onTimeRate: number[];      // 0..1
  avgCloseDays: number[];
  escalations: number[];
  reopened: number[];
  windowMonths: number;
  isTopExec: boolean;
}

/** Drill-down profile for one person. Mirrors analytics.PersonProfile. */
/** How well a person hands work over, and how they take it — derived from
 *  the tasks' acceptance logs (api analytics/person.go). */
export interface PersonAcceptance {
  asAuthor: {
    /** Tasks of theirs the people named on them accepted. */
    accepted: number;
    /** Of those, accepted in the first round, with no return. */
    firstPass: number;
    /** Times their tasks were sent back. */
    returns: number;
    byReason: Record<string, number>;
  };
  asDoer: {
    accepted: number;
    returned: number;
    medianDecisionHours?: number;
    /** Tasks waiting for their decision right now. */
    pending: number;
  };
}

export interface PersonProfile {
  email: string;
  name?: string;
  position?: string;
  managerEmail?: string;
  managerName?: string;
  hireDate?: string;
  birthDate?: string;
  workload: PersonWorkload;
  performance: PersonPerformance;
  windowDays: number;
  recentClosures: CockpitTaskBrief[];
  activeEscalations: CockpitEscalationBrief[];
  acceptance?: PersonAcceptance;
}

@Injectable({ providedIn: 'root' })
export class AnalyticsStore {
  private readonly api = inject(ApiService);
  private readonly _exec = signal<ExecDashboard | null>(null);
  private readonly _mgmt = signal<ManagementHealth | null>(null);
  private readonly _bonuses = signal<BonusPeriodSummary | null>(null);
  private readonly _kudos = signal<KudosLeaderboardData | null>(null);
  private readonly _workload = signal<WorkloadResponse | null>(null);
  private readonly _performance = signal<PerformanceResponse | null>(null);
  private readonly _trends = signal<TrendsResponse | null>(null);
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);

  readonly exec = this._exec.asReadonly();
  readonly management = this._mgmt.asReadonly();
  readonly bonuses = this._bonuses.asReadonly();
  readonly kudosBoard = this._kudos.asReadonly();
  readonly workload = this._workload.asReadonly();
  readonly performance = this._performance.asReadonly();
  readonly trends = this._trends.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  loadExec(): Observable<ExecDashboard> {
    this._exec.set(null);
    this._loading.set(true);
    this._error.set(null);
    return this.api.get<ExecDashboard>('/analytics/exec-dashboard', undefined, ownFailure()).pipe(
      tap({
        next: (d) => { this._exec.set(d); this._loading.set(false); },
        error: (e) => { this._loading.set(false); this._error.set(String(e?.error?.code ?? 'load_failed')); }
      })
    );
  }

  /** How much tasks change over a period — its own call, the screen's
   *  section owns the data (it refetches on every filter change). */
  loadTaskChanges(f: TaskChangesFilter): Observable<TaskChanges> {
    return this.api.get<TaskChanges>('/analytics/task-changes', {
      from: f.from, to: f.to, unit: f.unit, project: f.project, person: f.person,
    }, ownFailure());
  }

  /** Admin-only — server returns 403 for managers; the page silently skips
   * the call in that case so we don't pollute the error state. */
  loadManagement(): Observable<ManagementHealth> {
    return this.api.get<ManagementHealth>('/analytics/management-health', undefined, ownFailure()).pipe(
      tap({ next: (d) => this._mgmt.set(d) })
    );
  }

  /** Admin/manager — period defaults server-side to current calendar
   *  month when omitted. Pass "YYYY-MM" to load a different month. */
  loadBonuses(period?: string): Observable<BonusPeriodSummary> {
    const q = period ? `?period=${encodeURIComponent(period)}` : '';
    return this.api.get<BonusPeriodSummary>(`/bonuses${q}`, undefined, ownFailure()).pipe(
      tap({ next: (d) => this._bonuses.set(d) })
    );
  }

  /** Admin/manager — current month's kudos leaderboard, ranked by
   *  received count desc. Pass "YYYY-MM" to look back. */
  loadKudosBoard(period?: string): Observable<KudosLeaderboardData> {
    const q = period ? `?period=${encodeURIComponent(period)}` : '';
    return this.api.get<KudosLeaderboardData>(`/kudos/leaderboard${q}`, undefined, ownFailure()).pipe(
      tap({ next: (d) => this._kudos.set(d) })
    );
  }

  /** Cockpit: per-person current workload, sorted by load score desc.
   *  Server filters rows by auth.CanViewPerson — managers see only
   *  their zone, top execs see everyone. */
  loadWorkload(context?: HttpContext): Observable<WorkloadResponse> {
    return this.api.get<WorkloadResponse>('/analytics/workload', undefined, context).pipe(
      tap({ next: (d) => this._workload.set(d) })
    );
  }

  /** Cockpit: per-person performance over the last `windowDays` days.
   *  Defaults to 30 server-side; max 365. */
  loadPerformance(windowDays?: number): Observable<PerformanceResponse> {
    const q = windowDays ? `?window=${windowDays}` : '';
    return this.api.get<PerformanceResponse>(`/analytics/performance${q}`, undefined, ownFailure()).pipe(
      tap({ next: (d) => this._performance.set(d) })
    );
  }

  /** Drill-down: full profile for one person. The result isn't cached
   *  on the store — drill-down is per-page state and the profile is
   *  too heavy to keep around. The caller wraps it in their own signal. */
  loadPersonProfile(email: string, windowDays?: number): Observable<PersonProfile> {
    const q = windowDays ? `?window=${windowDays}` : '';
    return this.api.get<PersonProfile>(`/analytics/person/${encodeURIComponent(email)}${q}`, undefined, ownFailure());
  }

  /** One page of the work the person does that the caller may open, active
   *  or closed. `due` keeps the deadlines in [from, before). */
  personTasks(email: string, state: TaskPageState, offset: number, limit: number,
              due?: { from: string; before: string }): Observable<TaskPage<CockpitTaskBrief>> {
    return this.api.get<TaskPage<CockpitTaskBrief>>(`/analytics/person/${encodeURIComponent(email)}/tasks`, {
      state, offset: String(offset), limit: String(limit), dueFrom: due?.from, dueBefore: due?.before,
    }, ownFailure());
  }

  /** Cockpit: monthly trends over the last `months` months (default 6,
   *  max 12). Filtered to the viewer's zone server-side. */
  loadTrends(months?: number): Observable<TrendsResponse> {
    const q = months ? `?months=${months}` : '';
    return this.api.get<TrendsResponse>(`/analytics/trends${q}`, undefined, ownFailure()).pipe(
      tap({ next: (d) => this._trends.set(d) })
    );
  }
}
