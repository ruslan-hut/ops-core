import { AdminRead, AdminReadComponent } from '../admin/admin-read';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { bindQueryParams } from '../../core/list-query';
import { TranslationService } from '../../core/i18n/translation.service';
import { AuthUser } from '../../shared/models';
import { AccessCell, AdminStore } from '../../state/admin.store';
import { UsersStore } from '../../state/users.store';
import {
  ButtonComponent, PageComponent, IconComponent, SearchBoxComponent, SelectComponent, StatusDotComponent,
} from '../../../ui';
import { DsHealth } from '../../../ui/primitives/status-dot.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import {
  STALE_DAYS, USER_FILTERS, UserFilter, UserSort, accountState, cardGrants, daysSinceSeen, filterCounts, filterUsers, sortUsers,
} from './user-rows';

/** Material Symbols for the grants switched on a person's card. */
const GRANT_ICON: Record<string, string> = {
  graph_editor: 'hub',
  wiki_editor: 'menu_book',
  matrix_editor: 'assignment_ind',
  payment_requests: 'request_quote',
};

const SORTS: readonly UserSort[] = ['name', 'department', 'role', 'seen'];

/**
 * Users — the account table of the administration console. One dense row per
 * person: who and where, the platform role, the account's state, the 1C link,
 * Telegram, the rights switched on the card, and when they last used the
 * portal. The filter asks the questions an admin comes with (who has no 1C
 * link, who must still change the password, who has not been seen in a
 * month); everything is changed on the person's card.
 */
@Component({
  selector: 'op-users',
  imports: [
    AdminReadComponent, DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, SearchBoxComponent, SelectComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'users.title' | translate">
      <ds-button ds-page-actions class="ds-hide-phone" (click)="openNew()" variant="primary" size="sm">
        <ds-icon ds-button-leading name="person_add" [size]="18" />
        {{ 'users.actions.add' | translate }}
      </ds-button>

      <op-admin-read [read]="listRead" source="users.title" />
      <op-admin-read [read]="accessRead" source="users.col.grants" />
      <div class="us__toolbar">
        <ds-search-box class="us__search" [value]="query()" (valueChange)="query.set($event)"
                       [placeholder]="'users.search.placeholder' | translate" />
        <ds-select class="us__filter" [options]="filterOptions()" [ngModel]="filter()"
                   (valueChange)="filter.set($any($event))" [ariaLabel]="'users.filter.label' | translate" />
        @if (listRead.state() === 'ready') {
          <span class="us__total ds-tabular">{{ 'adminAccess.total' | translate: { n: rows().length } }}</span>
        }
      </div>

      <div class="ds-table-wrap us__table">
        <table class="ds-table">
          <thead>
            <tr>
              <th class="ds-table__sticky" [attr.aria-sort]="ariaSort('name')">
                <button type="button" class="us__sort" (click)="toggleSort('name')">
                  {{ 'users.col.person' | translate }}<ds-icon [name]="sortIcon('name')" [size]="14" />
                </button>
              </th>
              <th [attr.aria-sort]="ariaSort('department')">
                <button type="button" class="us__sort" (click)="toggleSort('department')">
                  {{ 'users.col.post' | translate }}<ds-icon [name]="sortIcon('department')" [size]="14" />
                </button>
              </th>
              <th [attr.aria-sort]="ariaSort('role')">
                <button type="button" class="us__sort" (click)="toggleSort('role')">
                  {{ 'users.col.role' | translate }}<ds-icon [name]="sortIcon('role')" [size]="14" />
                </button>
              </th>
              <th>{{ 'users.col.account' | translate }}</th>
              <th class="ds-table__mark">{{ 'users.col.onec' | translate }}</th>
              <th class="ds-table__mark">{{ 'adminOverview.tiles.telegram' | translate }}</th>
              <th>{{ 'users.col.grants' | translate }}</th>
              <th [attr.aria-sort]="ariaSort('seen')">
                <button type="button" class="us__sort" (click)="toggleSort('seen')">
                  {{ 'users.col.seen' | translate }}<ds-icon [name]="sortIcon('seen')" [size]="14" />
                </button>
              </th>
            </tr>
          </thead>
          <tbody>
            @for (u of rows(); track u.id) {
              <tr class="us__row" (click)="openDetail(u.id)">
                <td class="ds-table__sticky">
                  <a class="us__name" [routerLink]="['/admin/users', u.id]" [queryParams]="listQuery()" (click)="$event.stopPropagation()">{{ u.name || u.email }}</a>
                  <span class="ds-table__sub">{{ u.email }}</span>
                </td>
                <td class="us__post">
                  {{ u.positionName || '—' }}
                  @if (secondary(u); as n) { <span class="us__more" [title]="secondaryTitle(u)">+{{ n }}</span> }
                  <span class="ds-table__sub">{{ u.departmentName || ('users.noOrgValue' | translate) }}</span>
                </td>
                <td>
                  <span class="us__role" [attr.data-role]="u.systemRole">{{ 'role.system.' + u.systemRole | translate }}</span>
                </td>
                <td>
                  <span class="us__state">
                    <ds-status-dot [state]="stateDot(u)" />
                    {{ 'users.state.' + accountState(u) | translate }}
                  </span>
                  @if (u.mustChangePassword) {
                    <span class="ds-table__sub us__warn">{{ 'users.state.mustChange' | translate }}</span>
                  }
                </td>
                <td class="ds-table__mark">
                  @if (u.onecRef) {
                    <ds-icon class="us__on" name="link" [size]="16" [title]="'users.onecLinked' | translate" />
                  } @else if (u.systemRole !== 'agent') {
                    <ds-icon class="us__warn" name="link_off" [size]="16" [title]="'users.onecMissing' | translate" />
                  }
                </td>
                <td class="ds-table__mark">
                  @if (u.telegramChatId) {
                    <ds-icon [class]="u.telegramPaused ? 'us__dim' : 'us__on'" [name]="u.telegramPaused ? 'pause_circle' : 'send'" [size]="16"
                             [title]="(u.telegramPaused ? 'adminTelegram.people.states.paused' : 'adminTelegram.people.states.active') | translate" />
                  }
                </td>
                <td>
                  @if (accessRead.state() === 'ready') {
                    <span class="us__grants">
                      @for (g of grants(u); track g) {
                        <ds-icon [name]="grantIcon(g)" [size]="16" [title]="'adminAccess.names.' + g | translate" />
                      }
                    </span>
                  } @else { {{ 'adminOverview.state.unknown' | translate }} }
                </td>
                <td class="us__seen" [class.us__warn]="isStale(u)" [title]="u.lastSeenAt ? (u.lastSeenAt | date: 'dd.MM.yyyy HH:mm') : ''">
                  {{ seenLabel(u) }}
                </td>
              </tr>
            } @empty {
              @if (listRead.state() === 'ready') {
                <tr><td colspan="8" class="us__dim">{{ 'users.search.noMatch' | translate }}</td></tr>
              }
            }
          </tbody>
        </table>
      </div>
    </ds-page>
  `,
  styles: [`
    .us__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .us__search { flex: 1 1 14rem; max-width: 24rem; }
    .us__filter { flex: 0 1 18rem; min-width: 13rem; }
    .us__total { margin-left: auto; color: var(--text-muted); font-size: 0.75rem; }
    .us__table { max-height: calc(100dvh - 13rem); }

    .us__sort {
      display: inline-flex; align-items: center; gap: 0.25rem;
      border: 0; padding: 0; background: none; cursor: pointer;
      font: inherit; letter-spacing: inherit; text-transform: inherit; color: inherit;
    }
    .us__sort:hover { color: var(--text-primary); }
    .us__sort:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .us__row { cursor: pointer; }
    .us__name { color: var(--text-primary); text-decoration: none; font-weight: 600; }
    .us__name:hover { color: var(--accent); }
    .us__post { min-width: 12rem; }
    .us__more { margin-left: 0.25rem; color: var(--text-muted); font-size: 0.75rem; }
    .us__role { white-space: nowrap; color: var(--text-secondary); }
    .us__role[data-role="admin"] { color: var(--domain-admin); font-weight: 600; }
    .us__role[data-role="agent"] { color: var(--accent); }
    .us__state { display: inline-flex; align-items: center; gap: 0.375rem; white-space: nowrap; }
    .us__grants { display: inline-flex; gap: 0.25rem; color: var(--domain-admin); }
    .us__seen { white-space: nowrap; font-variant-numeric: tabular-nums; }
    .us__on { color: var(--status-done-fg); }
    .us__dim { color: var(--text-muted); }
    .us__warn { color: var(--status-review-fg); }
  `]
})
export class UsersComponent implements OnInit {
  readonly users = inject(UsersStore);
  private readonly admin = inject(AdminStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly query = signal('');
  protected readonly filter = signal<UserFilter>('all');
  protected readonly sortKey = signal<UserSort>('name');
  protected readonly sortDir = signal<1 | -1>(1);
  protected readonly listRead = new AdminRead();
  protected readonly accessRead = new AdminRead();
  protected readonly listQuery = computed(() => ({
    q: this.query() || null, show: this.filter() === 'all' ? null : this.filter(),
    sort: this.sortKey() === 'name' ? null : this.sortKey(), dir: this.sortDir() === -1 ? 'desc' : null,
  }));
  private readonly access = signal<Map<string, Record<string, AccessCell>>>(new Map());
  private readonly now = signal(new Date());

  protected readonly rows = computed(() =>
    sortUsers(filterUsers(this.users.users(), this.query(), this.filter(), this.now()), this.sortKey(), this.sortDir()));

  protected readonly filterOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const counts = filterCounts(this.users.users(), this.query(), this.now());
    return USER_FILTERS.map((f) => ({
      value: f,
      label: this.translate.instant('users.filter.' + f, { days: STALE_DAYS }),
      hint: this.listRead.state() === 'ready' ? String(counts[f]) : undefined,
    }));
  });

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
      { key: 'show', get: () => this.filter(), set: (v) => this.filter.set((USER_FILTERS as readonly string[]).includes(v) ? v as UserFilter : 'all') },
      { key: 'dir', get: () => this.sortDir() === -1 ? 'desc' : '', set: (v) => this.sortDir.set(v === 'desc' ? -1 : 1) },
      { key: 'sort', get: () => this.sortKey(), set: (v) => this.sortKey.set((SORTS as readonly string[]).includes(v) ? v as UserSort : 'name') },
    ]);
  }

  ngOnInit(): void {
    this.listRead.load(() => this.users.load(), () => this.now.set(new Date()));
    this.accessRead.load(() => this.admin.loadAccess(), (access) => {
      this.access.set(new Map(access.people.map((p) => [p.id, p.access])));
    });
  }

  protected readonly accountState = accountState;

  protected stateDot(u: AuthUser): DsHealth {
    const s = accountState(u);
    if (s === 'inactive') return 'off';
    if (s === 'no_login') return 'unknown';
    return u.mustChangePassword ? 'warn' : 'ok';
  }

  protected grants(u: AuthUser): string[] {
    return cardGrants(this.access().get(u.id));
  }

  protected grantIcon(g: string): string { return GRANT_ICON[g] ?? 'key'; }

  protected isStale(u: AuthUser): boolean {
    if (accountState(u) !== 'active' || u.systemRole === 'agent') return false;
    const d = daysSinceSeen(u, this.now());
    return d === null || d >= STALE_DAYS;
  }

  protected seenLabel(u: AuthUser): string {
    this.i18n.lang();
    const d = daysSinceSeen(u, this.now());
    if (d === null) return this.translate.instant('users.seen.never');
    if (d === 0) return this.translate.instant('users.seen.today');
    return this.translate.instant('users.seen.days', { n: d });
  }

  protected secondary(u: AuthUser): number {
    return (u.posts ?? []).filter((p) => p.secondary).length;
  }

  protected secondaryTitle(u: AuthUser): string {
    return (u.posts ?? []).filter((p) => p.secondary).map((p) => p.positionName ?? '').filter(Boolean).join(', ');
  }

  protected toggleSort(key: UserSort): void {
    if (this.sortKey() === key) {
      this.sortDir.update((d) => (d === 1 ? -1 : 1));
      return;
    }
    this.sortKey.set(key);
    this.sortDir.set(1);
  }

  protected sortIcon(key: UserSort): string {
    if (this.sortKey() !== key) return 'unfold_more';
    return this.sortDir() === 1 ? 'arrow_upward' : 'arrow_downward';
  }

  protected ariaSort(key: UserSort): 'ascending' | 'descending' | 'none' {
    if (this.sortKey() !== key) return 'none';
    return this.sortDir() === 1 ? 'ascending' : 'descending';
  }

  openNew(): void { this.router.navigate(['/admin/users/new'], { queryParams: this.listQuery() }); }

  openDetail(id: string): void { this.router.navigate(['/admin/users', id], { queryParams: this.listQuery() }); }
}
