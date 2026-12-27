import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { AnalyticsStore, PersonWorkload } from '../../state/analytics.store';
import { UsersStore } from '../../state/users.store';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';
import { AuthUser } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';

/** One worker row: who they are, plus what is currently on them. */
interface WorkerRow {
  email: string;
  name: string;
  position: string;
  /** The unit their post sits in — a department or a subdivision of one. */
  unitId: string;
  department: string;
  /** Absent when the workload endpoint has nothing for this person — which is
   *  the interesting case, not an error: it means zero open tasks. */
  load?: PersonWorkload;
  open: number;
  overdue: number;
  blocked: number;
}

/** One subdivision (or the department itself) and its people. */
interface TeamGroup {
  id: string;
  label: string;
  rows: WorkerRow[];
}

/**
 * My Team — the people the caller heads, with what each of them is carrying.
 *
 * This screen exists because the chief concept stopped at a boolean. The org
 * tree has always known who reports to whom, and `GET /team/my` has always
 * returned it, but the only thing rendering it was a card grid with no task
 * information and no way to get from a person to their work. A chief could
 * not answer "what is Marina sitting on" without knowing to type her address
 * into a search box on another screen.
 *
 * People come from the tree (`/team/my`), load from the cockpit endpoint
 * (`/analytics/workload`, already per-person and already scoped by
 * `auth.CanViewPerson`). The two are joined on email, and a worker the
 * workload call doesn't mention is shown with zeroes rather than dropped —
 * "nothing assigned" is exactly what a chief needs to see. People are grouped
 * by subdivision (`groups`). A team lead gets the unit they lead, not their
 * whole department — reading the department's work is wider than the people
 * they answer for.
 */
@Component({
  selector: 'op-my-team',
  standalone: true,
  imports: [RouterLink, TranslateModule, CardComponent, ChipComponent, IconComponent, ButtonComponent],
  template: `
    <section class="mt">
      <header class="mt__head">
        <div>
          <h2 class="ds-h2 mt__title">{{ titleKey() | translate }}</h2>
          <p class="ds-hint mt__hint">{{ hintKey() | translate }}</p>
        </div>
        @if (rows().length > 0) {
          <span class="ds-caption mt__count">
            {{ 'team.myTeam.count' | translate: { count: rows().length } }}
          </span>
        }
      </header>

      @if (loading()) {
        <p class="mt__empty">{{ 'common.loading' | translate }}</p>
      } @else if (rows().length === 0) {
        <ds-card padding="lg">
          <p class="mt__empty">
            <ds-icon name="group" [size]="32" />
            <span>{{ 'team.myTeam.empty' | translate }}</span>
          </p>
        </ds-card>
      } @else {
        <!-- Desktop: one table, scannable by load. -->
        <ds-card class="mt__desktop" padding="none">
          <div class="mt__scroll">
          <table class="mt__table">
            <thead>
              <tr>
                <th>{{ 'team.myTeam.col.person' | translate }}</th>
                <th class="mt__num">{{ 'team.myTeam.col.open' | translate }}</th>
                <th class="mt__num">{{ 'team.myTeam.col.overdue' | translate }}</th>
                <th class="mt__num">{{ 'team.myTeam.col.blocked' | translate }}</th>
                <th></th>
              </tr>
            </thead>
            @for (g of groups(); track g.id) {
            <tbody>
              @if (grouped()) {
                <tr class="mt__group">
                  <th colspan="5" scope="colgroup">
                    <span>{{ g.label }}</span>
                    <span class="mt__group-count ds-tabular">{{ g.rows.length }}</span>
                  </th>
                </tr>
              }
              @for (r of g.rows; track r.email) {
                <tr>
                  <td>
                    <div class="mt__person">
                      <span class="mt__avatar" aria-hidden="true">{{ initials(r.name) }}</span>
                      <div class="mt__person-text">
                        <div class="mt__name">{{ r.name }}</div>
                        <div class="mt__sub">
                          @if (r.position) { <span>{{ r.position }}</span> }
                          @if (!grouped() && r.department) { <span class="mt__dim"> · {{ r.department }}</span> }
                        </div>
                      </div>
                    </div>
                  </td>
                  <td class="mt__num ds-tabular">{{ r.open }}</td>
                  <td class="mt__num ds-tabular">
                    @if (r.overdue > 0) {
                      <ds-chip variant="status" token="blocked" size="sm">{{ r.overdue }}</ds-chip>
                    } @else { <span class="mt__dim">0</span> }
                  </td>
                  <td class="mt__num ds-tabular">
                    @if (r.blocked > 0) {
                      <span class="mt__warn">{{ r.blocked }}</span>
                    } @else { <span class="mt__dim">0</span> }
                  </td>
                  <td class="mt__actions">
                    <div class="mt__actions-in">
                    <ds-button variant="ghost" size="sm"
                               [routerLink]="['/work', 'board']" [queryParams]="{ responsible: r.email }">
                      <ds-icon ds-button-leading name="view_kanban" [size]="16" />
                      {{ 'team.myTeam.onBoard' | translate }}
                    </ds-button>
                    <ds-button variant="secondary" size="sm" [routerLink]="['/people', r.email]" [queryParams]="{ from: 'team' }">
                      {{ 'team.myTeam.openPerson' | translate }}
                    </ds-button>
                    </div>
                  </td>
                </tr>
              }
            </tbody>
            }
          </table>
          </div>
        </ds-card>

        <!-- Mobile: the same rows as cards. -->
        <div class="mt__mobile">
          @for (g of groups(); track g.id) {
          @if (grouped()) {
            <h3 class="mt__group-head ds-caption">
              <span>{{ g.label }}</span>
              <span class="mt__group-count ds-tabular">{{ g.rows.length }}</span>
            </h3>
          }
          @for (r of g.rows; track r.email) {
            <ds-card padding="md">
              <div class="mt__person">
                <span class="mt__avatar" aria-hidden="true">{{ initials(r.name) }}</span>
                <div class="mt__person-text">
                  <div class="mt__name">{{ r.name }}</div>
                  <div class="mt__sub">
                    @if (r.position) { <span>{{ r.position }}</span> }
                  </div>
                </div>
              </div>
              <dl class="mt__card-grid">
                <dt>{{ 'team.myTeam.col.open' | translate }}</dt>
                <dd class="ds-tabular">{{ r.open }}</dd>
                <dt>{{ 'team.myTeam.col.overdue' | translate }}</dt>
                <dd class="ds-tabular" [class.mt__warn]="r.overdue > 0">{{ r.overdue }}</dd>
                <dt>{{ 'team.myTeam.col.blocked' | translate }}</dt>
                <dd class="ds-tabular" [class.mt__warn]="r.blocked > 0">{{ r.blocked }}</dd>
              </dl>
              <div class="mt__card-actions">
                <ds-button variant="ghost" size="sm"
                           [routerLink]="['/work', 'board']" [queryParams]="{ responsible: r.email }">
                  {{ 'team.myTeam.onBoard' | translate }}
                </ds-button>
                <ds-button variant="secondary" size="sm" [routerLink]="['/people', r.email]" [queryParams]="{ from: 'team' }">
                  {{ 'team.myTeam.openPerson' | translate }}
                </ds-button>
              </div>
            </ds-card>
          }
          }
        </div>
      }
    </section>
  `,
  styles: [`
    .mt { display: flex; flex-direction: column; gap: 0.875rem; }
    .mt__head {
      display: flex; align-items: flex-end; justify-content: space-between;
      gap: 1rem; flex-wrap: wrap;
    }
    .mt__title { margin: 0; }
    .mt__hint { color: var(--text-muted); margin: 0.125rem 0 0; }
    .mt__count { color: var(--text-muted); }

    .mt__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 1rem; text-align: center; color: var(--text-muted); margin: 0;
    }

    .mt__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .mt__table thead th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.6875rem;
      letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
      border-bottom: 1px solid var(--border-subtle);
    }
    .mt__table tbody td {
      padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: middle;
    }
    .mt__table tbody:last-child tr:last-child td { border-bottom: none; }
    .mt__group th {
      text-align: left;
      padding: 0.75rem 0.875rem 0.375rem;
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.8125rem;
      color: var(--text-primary);
      border-bottom: 1px solid var(--border-subtle);
    }
    .mt__group th > span:first-child { margin-right: 0.5rem; }
    .mt__group-count { color: var(--text-muted); font-weight: 500; }
    .mt__group-head {
      display: flex; align-items: baseline; gap: 0.5rem;
      margin: 0.5rem 0 0; color: var(--text-primary);
    }
    .mt__group-head:first-child { margin-top: 0; }
    .mt__num { text-align: right; width: 1%; white-space: nowrap; }
    /* Tablet widths squeeze two labelled buttons against the counts — let
       them wrap, and let the table scroll rather than push the page wide. */
    .mt__scroll { overflow-x: auto; }
    .mt__actions-in {
      display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 0.375rem;
    }

    .mt__person { display: flex; align-items: center; gap: 0.625rem; min-width: 0; }
    .mt__avatar {
      width: 30px; height: 30px; flex-shrink: 0;
      display: flex; align-items: center; justify-content: center;
      border-radius: var(--radius-pill);
      background: var(--accent-soft); color: var(--accent);
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.75rem; text-transform: uppercase;
    }
    .mt__person-text { min-width: 0; }
    .mt__name { font-weight: 500; color: var(--text-primary); }
    .mt__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .mt__dim { color: var(--text-muted); }
    .mt__warn { color: var(--status-blocked-fg); font-weight: 600; }

    .mt__desktop { display: none; }
    .mt__mobile { display: flex; flex-direction: column; gap: 0.625rem; }
    @media (min-width: 768px) {
      .mt__desktop { display: block; }
      .mt__mobile { display: none; }
    }
    .mt__card-grid {
      display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem;
      margin: 0.625rem 0 0; font-size: 0.8125rem;
    }
    .mt__card-grid dt {
      color: var(--text-muted); font-size: 0.6875rem;
      text-transform: uppercase; letter-spacing: 0.06em; align-self: center;
      font-family: var(--font-compact-narrow);
    }
    .mt__card-grid dd { margin: 0; color: var(--text-primary); }
    .mt__card-actions {
      display: flex; flex-wrap: wrap; gap: 0.375rem; margin-top: 0.625rem;
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyTeamComponent implements OnInit {
  private readonly users = inject(UsersStore);
  private readonly analytics = inject(AnalyticsStore);
  private readonly org = inject(OrgStore);
  private readonly session = inject(SessionStore);

  protected readonly loading = signal(true);

  /** A chief heads these people; a team lead manages the work of their unit
   *  without heading anyone in it, so "my reports" would claim an authority
   *  they don't have. */
  private readonly leadOnly = computed(() => !this.session.isChief() && this.session.isTeamLead());
  protected readonly titleKey = computed(() => this.leadOnly() ? 'team.myTeam.titleLead' : 'team.myTeam.title');
  protected readonly hintKey = computed(() => this.leadOnly() ? 'team.myTeam.hintLead' : 'team.myTeam.hint');

  /** The tree's people joined with their current load, heaviest first. */
  protected readonly rows = computed<WorkerRow[]>(() => {
    const load = new Map<string, PersonWorkload>();
    for (const w of this.analytics.workload()?.rows ?? []) {
      load.set(w.email.toLowerCase(), w);
    }
    return this.users
      .myTeam()
      .map((u: AuthUser) => {
        const w = load.get(u.email.toLowerCase());
        return {
          email: u.email,
          name: u.name || u.email,
          position: u.positionName ?? '',
          unitId: u.departmentId ?? '',
          department: u.departmentName ?? '',
          load: w,
          open: w?.openCount ?? 0,
          overdue: w?.overdueCount ?? 0,
          blocked: w?.blockedOpen ?? 0,
        };
      })
      // Heaviest first so the person who needs attention is at the top;
      // ties fall back to name so the order is stable between refreshes.
      .sort((a, b) =>
        (b.load?.loadScore ?? 0) - (a.load?.loadScore ?? 0) ||
        a.name.localeCompare(b.name)
      );
  });

  /**
   * The rows split by the unit each person's post sits in — the department
   * itself, then its subdivisions — in the org tree's own order, so the screen
   * reads like the staffing schedule. Within a group the heaviest load stays
   * on top. A unit the label list doesn't know yet goes last, under the name
   * the person's row carries.
   */
  protected readonly groups = computed<TeamGroup[]>(() => {
    const units = this.org.units();
    const order = new Map(units.map((u, i) => [u.id, i] as const));
    const byUnit = new Map<string, TeamGroup>();
    for (const r of this.rows()) {
      let g = byUnit.get(r.unitId);
      if (!g) {
        const known = order.has(r.unitId);
        g = { id: r.unitId, label: known ? this.org.pathOf(r.unitId) : r.department, rows: [] };
        byUnit.set(r.unitId, g);
      }
      g.rows.push(r);
    }
    const rank = (id: string) => order.get(id) ?? Number.MAX_SAFE_INTEGER;
    return [...byUnit.values()].sort((a, b) => rank(a.id) - rank(b.id) || a.label.localeCompare(b.label));
  });

  /** Headings only when there is more than one group to tell apart. */
  protected readonly grouped = computed(() => this.groups().length > 1);

  ngOnInit(): void {
    // All best-effort: a chief with no workload data still gets their people,
    // without the unit labels they are still listed (one group per unit name),
    // and a failure on any side must not blank the screen.
    let pending = 2;
    const done = () => { if (--pending === 0) this.loading.set(false); };
    this.users.loadMyTeam().subscribe({ next: done, error: done });
    this.analytics.loadWorkload().subscribe({ next: done, error: done });
    this.org.ensureLoaded().subscribe({ error: () => {} });
  }

  protected initials(name: string): string {
    return name.trim().split(/\s+/).slice(0, 2).map((p) => p[0] ?? '').join('') || '?';
  }
}
