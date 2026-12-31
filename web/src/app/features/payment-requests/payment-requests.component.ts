import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { exhaustMap, filter, finalize, forkJoin, catchError, of, take, timer } from 'rxjs';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, effect, inject, signal, untracked, viewChild,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { dialogOpen } from '../../../ui/overlay';
import { PaymentRequestFilter, PaymentRequestFilterOptions, PaymentRequestRow } from '../../shared/models';
import { PaymentRequestsStore } from '../../state/payment-requests.store';
import {
  formatAmount, isDeletedRequest, paymentDisplayStatus, paymentStatusLabel, recipientKindKey, sortPaymentStatuses,
} from '../../shared/payment-request-format';
import { PaymentStatusChipComponent } from './payment-status-chip.component';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { FILTER_KEYS, FilterKey, filterParam, filterQuery, isFiltered, RECHECK_DAYS, recheckPeriod, validPeriod, withFilterParam } from '../../shared/payment-request-filter';
import { PaymentRequestDetailComponent } from './payment-request-detail.component';
import { PaymentRequestDraftsComponent } from './payment-request-drafts.component';
import { PaymentRequestDraftsStore } from '../../state/payment-request-drafts.store';
import { Draft } from '../../shared/payment-request-draft';
import { ToastService } from '../../../ui/primitives/toast.service';
import { SessionStore } from '../../state/session.store';

/**
 * Payment requests the caller may see, newest first. The server decides which:
 * their own, their departments', and those that name them as approver.
 *
 * Where the work area has room, a request opens beside the list (`?open=`);
 * narrower, a row leads to its own page.
 */
@Component({
  selector: 'op-payment-requests',
  imports: [
    LiveDatePipe, RouterLink, TranslateModule, ButtonComponent, CardComponent, IconComponent, PageComponent,
    SearchBoxComponent, SegComponent, ToolbarComponent, PaymentStatusChipComponent, PaymentRequestDraftsComponent,
    PaymentRequestDetailComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'onEscape($event)' },
  template: `
    <ds-page #page="dsPage" [heading]="'paymentRequests.title' | translate" [pane]="open()">
      <div ds-page-actions class="pr__actions">
        @if (isAdmin()) {
          <ds-button variant="ghost" size="toolbar" [loading]="rechecking() && !statusFailed()" [disabled]="statusFailed()" (click)="recheckRecent()"
                     [ariaLabel]="'paymentRequests.remarks.recheckRecent' | translate: { days: recheckDays }">
            <ds-icon ds-button-leading name="sync" [size]="18" />
            <span>{{ 'paymentRequests.remarks.recheckRecent' | translate: { days: recheckDays } }}</span>
          </ds-button>
        }
        @if (canWrite()) {
          <ds-button variant="primary" size="toolbar" routerLink="/payment-requests/new"
                     [ariaLabel]="'paymentRequests.newRequest' | translate">
            <ds-icon ds-button-leading name="add" [size]="18" />
            <span>{{ 'paymentRequests.newRequest' | translate }}</span>
          </ds-button>
        }
      </div>

      <ds-toolbar [filters]="filters()" [maxChips]="page.docked() ? 1 : 3"
                  (filterChange)="applyFilter($event)" (reset)="reset()">
        @if (hasOthers()) {
          <ds-seg ngProjectAs="[ds-toolbar-scope]" class="pr__scope" [inline]="true" iconOnly="mobile"
                  [options]="scopes()" [value]="filter().mine ? 'mine' : 'all'"
                  [ariaLabel]="'paymentRequests.title' | translate" (change)="setScope($event)" />
        }
        <ds-search-box size="toolbar" [value]="filter().q ?? ''" (valueChange)="setQuery($event)"
                       [placeholder]="(page.wide() ? 'paymentRequests.filter.search' : 'paymentRequests.searchShort') | translate" />
      </ds-toolbar>

      @if (!page.wide()) {
        <p class="ds-hint pr__note">{{ 'paymentRequests.filter.search' | translate }}</p>
      }
      @if (optionsFailed()) {
        <div class="pr__notice" role="alert">
          {{ 'paymentRequests.optionsFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="loadOptions()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (statusFailed()) {
        <div class="pr__notice" role="alert">
          {{ 'paymentRequests.statusFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="watchRecheck()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      } @else if (rechecking()) {
        <p class="ds-hint pr__note" role="status">{{ 'paymentRequests.remarks.pending' | translate }}</p>
      }
      @if (draftAccess() === 'noEmployee') {
        <p class="ds-hint pr__note">{{ 'paymentRequests.drafts.noEmployee' | translate }}</p>
      }
      @if (drafts().length > 0) {
        @if (filtered()) {
          <div>
            <ds-button variant="link" size="sm" [ariaExpanded]="showDrafts()" (click)="showDrafts.set(!showDrafts())">
              {{ (showDrafts() ? 'paymentRequests.hideDrafts' : 'paymentRequests.expandDrafts') | translate: { count: drafts().length + (moreDrafts() ? '+' : '') } }}
            </ds-button>
          </div>
        }
        @if (!filtered() || showDrafts()) {
          <op-payment-request-drafts [drafts]="drafts()" [hasMore]="moreDrafts() && !draftsFailed()"
                                     [loading]="draftsLoading()" (more)="loadDrafts()" />
        }
      }
      @if (draftsFailed()) {
        <div class="pr__notice" role="alert">
          {{ 'paymentRequests.draftsFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="loadDrafts()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (page.docked() && open() && validDates() && !failed() && !loading() && !refs().includes(open()!)) {
        <div class="pr__notice" role="status">
          {{ 'paymentRequests.outside' | translate }}
          <ds-button size="sm" variant="secondary" (click)="panel.close()">{{ 'common.close' | translate }}</ds-button>
        </div>
      }

      @if (!validDates()) {
        <div class="pr__notice" role="alert">
          {{ 'paymentRequests.invalidPeriod' | translate }}
          <ds-button size="sm" variant="secondary" (click)="applyFilter({ from: '', to: '' })">{{ 'paymentRequests.clearPeriod' | translate }}</ds-button>
        </div>
      } @else if (loading() && rows().length === 0) {
        <p class="pr__state">{{ 'common.loading' | translate }}</p>
      } @else if (failed() && rows().length === 0) {
        <ds-card padding="lg">
          <div class="pr__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'paymentRequests.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else if (rows().length === 0) {
        <ds-card padding="lg">
          <div class="pr__state">
            <ds-icon name="request_quote" [size]="32" />
            <span>{{ (filtered() ? 'paymentRequests.emptyFiltered' : 'paymentRequests.empty') | translate }}</span>
          </div>
        </ds-card>
      } @else {
        <div class="pr__results">
          <div class="ds-table-wrap ds-table-wrap--fit pr__desktop">
            <table class="ds-table pr__table">
              <thead>
                <tr>
                  <th>{{ 'paymentRequests.field.number' | translate }}</th>
                  <th>{{ 'paymentRequests.field.date' | translate }}</th>
                  <th class="pr__mark"><span class="pr__sr">{{ 'paymentRequests.checks' | translate }}</span></th>
                  <th>{{ 'paymentRequests.field.recipient' | translate }}</th>
                  <th class="ds-table__p3">{{ 'paymentRequests.field.purpose' | translate }}</th>
                  <th class="ds-table__p2">{{ 'paymentRequests.field.applicant' | translate }}</th>
                  <th class="ds-table__p3">{{ 'paymentRequests.field.unit' | translate }}</th>
                  <th class="ds-table__p3">{{ 'paymentRequests.field.cash' | translate }}</th>
                  <th class="ds-table__num">{{ 'paymentRequests.field.amount' | translate }}</th>
                  <th>{{ 'paymentRequests.field.status' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (r of rows(); track r.ref) {
                  <tr class="ds-table__row--link" [class.pr__row--deleted]="deleted(r)" [attr.data-record]="r.ref"
                      [class.ds-table__row--current]="page.docked() && r.ref === open()" (click)="onRow($event, r.ref)">
                    <td>
                      <a class="pr__link ds-tabular" [routerLink]="page.canDock() ? [] : ['/payment-requests', r.ref]"
                         [queryParams]="page.canDock() ? { open: r.ref } : undefined"
                         [queryParamsHandling]="page.canDock() ? 'merge' : null"
                         [attr.aria-current]="page.docked() && r.ref === open() ? 'true' : null">{{ r.number }}</a>
                    </td>
                    <td class="pr__nowrap ds-tabular">{{ r.date | date: 'd MMM y' }}</td>
                    <td class="pr__mark">
                      @if (r.remarks) {
                        <ds-icon class="pr__remark" name="error" [size]="18"
                                 [attr.title]="'paymentRequests.remarks.has' | translate"
                                 [ariaLabel]="'paymentRequests.remarks.has' | translate" />
                      } @else if (r.manualControl) {
                        <ds-icon class="pr__remark pr__remark--manual" name="back_hand" [size]="18"
                                 [attr.title]="'paymentRequests.check.manual' | translate"
                                 [ariaLabel]="'paymentRequests.check.manual' | translate" />
                      }
                    </td>
                    <td>
                      {{ r.recipient || '—' }}
                      @if (kindKey(r); as key) { <span class="ds-table__sub">{{ key | translate }}</span> }
                    </td>
                    <td class="ds-table__p3"><span class="pr__purpose" [title]="r.purpose ?? ''">{{ r.purpose || '—' }}</span></td>
                    <td class="ds-table__p2">{{ r.applicantName || '—' }}</td>
                    <td class="ds-table__p3">{{ r.unitName || '—' }}</td>
                    <td class="ds-table__p3">{{ r.cash || '—' }}</td>
                    <td class="ds-table__num pr__nowrap"><span class="pr__amount">{{ amount(r) }} {{ r.currency }}</span></td>
                    <td><op-payment-status-chip [status]="status(r)" /></td>
                  </tr>
                }
              </tbody>
            </table>
          </div>

          <ul class="pr__mobile">
            @for (r of rows(); track r.ref) {
              <li>
                <a class="pr__card" [class.pr__row--deleted]="deleted(r)" [routerLink]="['/payment-requests', r.ref]">
                  <span class="pr__card-top">
                    <span class="pr__card-number ds-tabular">
                      {{ r.number }}
                    </span>
                    <op-payment-status-chip [status]="status(r)" />
                  </span>
                  @if (r.remarks || r.manualControl) {
                    <span class="pr__flag" [class.pr__remark]="r.remarks">
                      <ds-icon [name]="r.remarks ? 'error' : 'back_hand'" [size]="16" />
                      {{ (r.remarks ? 'paymentRequests.filter.remarks' : 'paymentRequests.check.manual') | translate }}
                    </span>
                  }
                  <span class="pr__card-amount pr__amount ds-tabular">{{ amount(r) }} {{ r.currency }}</span>
                  @if (r.recipient) { <span>{{ r.recipient }}</span> }
                  @if (kindKey(r); as key) { <span class="pr__sub">{{ key | translate }}</span> }
                  <span class="pr__sub">
                    {{ r.date | date: 'd MMM y' }}@if (r.applicantName) { · {{ r.applicantName }} }
                  </span>
                </a>
              </li>
            }
          </ul>

        </div>
        @if (failed()) {
          <div class="pr__notice" role="alert">
            {{ 'paymentRequests.moreFailed' | translate }}
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        } @else if (hasMore()) {
          <div class="pr__more">
            <ds-button variant="secondary" size="sm" [loading]="loading()" (click)="load()">
              {{ 'paymentRequests.more' | translate: { shown: rows().length, total: total() } }}
            </ds-button>
          </div>
        }
      }
      <p class="ds-hint ds-hide-phone pr__note">{{ (canWrite() ? 'paymentRequests.hintWrite' : 'paymentRequests.hint') | translate }}</p>

      @if (page.docked() && open(); as ref) {
        <op-payment-request-detail ngProjectAs="[ds-page-pane]" [ref]="ref" [docked]="true" [siblings]="refs()"
                                   (pick)="panel.open($event)" (closed)="panel.close()" />
      }
    </ds-page>
  `,
  styles: [`
    .pr__actions { display: flex; flex-wrap: wrap; align-items: center; gap: .25rem; }
    .pr__actions:empty { display: none; }
    .pr__note { margin: 0; }
    .pr__scope { --seg-accent: var(--text-primary); }
    .pr__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .pr__link { color: var(--accent-soft-fg); font-weight: 600; text-decoration: none; white-space: nowrap; }
    .pr__link:hover { text-decoration: underline; }
    .pr__nowrap { white-space: nowrap; }
    .pr__purpose {
      display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden;
      max-width: 28rem; overflow-wrap: anywhere;
    }
    .pr__remark { color: var(--status-blocked-fg); vertical-align: -0.1875rem; }
    .pr__remark--manual { color: var(--text-secondary); }
    .pr__flag { display: flex; align-items: center; gap: .25rem; font-size: .8125rem; }
    .pr__notice { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; font-size: .875rem; }
    .pr__sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .pr__results { container-type: inline-size; min-width: 0; }
    .pr__table .pr__mark { width: 1.5rem; padding-inline: 0; text-align: center; }
    .pr__sub { font-size: 0.75rem; color: var(--text-secondary); }
    .pr__desktop { display: none; }
    .pr__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .pr__card {
      display: flex; flex-direction: column; gap: 0.25rem; padding: 0.875rem 1rem; font-size: 0.875rem;
      color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card);
    }
    .pr__card-top { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.25rem 0.5rem; }
    .pr__card-number { white-space: nowrap; font-weight: 500; color: var(--accent-soft-fg); }
    .pr__card-amount { font-weight: 500; }
    .pr__more { display: flex; justify-content: center; }
    .pr__row--deleted { color: var(--text-secondary); }
    .pr__row--deleted .pr__amount { color: var(--status-blocked-fg); }
    @container (min-width: 44rem) {
      .pr__desktop { display: block; }
      .pr__mobile { display: none; }
    }
  `],
})
export class PaymentRequestsComponent implements OnInit {
  private readonly store = inject(PaymentRequestsStore);
  private readonly draftsStore = inject(PaymentRequestDraftsStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly toast = inject(ToastService);
  private readonly router = inject(Router);

  private readonly dialogs = inject(ConfirmService);
  protected readonly optionsFailed = signal(false);
  protected readonly statusFailed = signal(false);
  protected readonly draftsLoading = signal(false);
  protected readonly draftsFailed = signal(false);
  protected readonly moreDrafts = signal(false);
  protected readonly showDrafts = signal(false);
  protected readonly validDates = computed(() => validPeriod(this.filter()));

  protected readonly isAdmin = inject(SessionStore).isSystemAdmin;
  protected readonly rechecking = this.store.rechecking;
  protected readonly recheckDays = RECHECK_DAYS;

  /** The request beside the list, in `?open=`. */
  protected readonly panel = taskPanelUrlState();
  protected readonly open = this.panel.openTaskId;
  private readonly page = viewChild.required(PageComponent);

  protected readonly filter = signal<PaymentRequestFilter>({});
  // A new filter field has to be listed in FILTER_KEYS too, or Reset will not show for it.
  protected readonly filtered = computed(() => isFiltered(this.filter()));
  private readonly applicantOptions = signal<DsSelectOption[]>([]);
  private readonly options = signal<PaymentRequestFilterOptions | undefined>(undefined);
  /** Both lists hold the picked value too: a link may name one no request has any more. */
  private readonly cashOptions = computed<DsSelectOption[]>(() => {
    const options = this.options();
    const picked = this.filter().cash;
    const all = (options?.cash ?? []).map((c) => ({ value: c.ref, label: c.name || c.ref }));
    return picked && !all.some((o) => o.value === picked) ? [...all, { value: picked, label: picked }] : all;
  });
  private readonly statusOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const picked = this.filter().status;
    const all = new Set([...(this.options()?.statuses ?? []), ...(picked ? [picked] : [])]);
    return sortPaymentStatuses([...all])
      .map((value) => ({ value, label: paymentStatusLabel(value, (key) => this.translate.instant(key)) }));
  });
  /** What the toolbar draws; search and scope stand in the row itself. */
  protected readonly filters = computed<DsFilter[]>(() => {
    this.i18n.lang();
    const f = this.filter();
    const t = (key: string) => this.translate.instant('paymentRequests.' + key) as string;
    const out: DsFilter[] = [];
    if ((this.applicantOptions().length > 1 || f.applicant) && !f.mine) {
      out.push({ key: 'applicant', kind: 'one', group: 'who', label: t('filter.applicant'), options: this.applicantOptions(), value: f.applicant ?? '' });
    }
    if (this.statusOptions().length > 1 || f.status) {
      out.push({ key: 'status', kind: 'one', group: 'state', label: t('field.status'), options: this.statusOptions(), value: f.status ?? '' });
    }
    if (this.cashOptions().length > 1 || f.cash) {
      out.push({ key: 'cash', kind: 'one', group: 'what', label: t('field.cash'), options: this.cashOptions(), value: f.cash ?? '' });
    }
    out.push({ key: 'period', kind: 'period', group: 'when', label: t('filter.period'), fromKey: 'from', toKey: 'to', from: f.from ?? '', to: f.to ?? '' });
    out.push({ key: 'remarks', kind: 'flag', group: 'state', label: t('filter.remarks'), value: !!f.remarks });
    out.push({ key: 'deleted', kind: 'flag', group: 'state', label: t('filter.deleted'), value: !!f.deleted });
    // A link may bring "mine" to someone who sees only their own and has no switch for it.
    if (f.mine && !this.hasOthers()) out.push({ key: 'mine', kind: 'flag', group: 'who', label: t('filter.mine'), value: true });
    return out;
  });
  protected readonly scopes = computed<DsSegOption<'all' | 'mine'>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'all', label: this.translate.instant('common.all'), icon: 'groups' },
      { value: 'mine', label: this.translate.instant('paymentRequests.filter.mine'), icon: 'person' },
    ];
  });
  /** "Mine" narrows something only when the caller sees other people's requests too. */
  protected readonly hasOthers = signal(false);

  protected readonly rows = signal<PaymentRequestRow[]>([]);
  protected readonly refs = computed(() => this.rows().map((r) => r.ref));
  protected readonly total = signal(0);
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);
  protected readonly hasMore = computed(() => this.rows().length < this.total());

  protected readonly drafts = signal<Draft[]>([]);
  private readonly draftsLoaded = signal(false);
  protected readonly draftAccess = computed(() => this.draftsLoaded() ? this.draftsStore.access() : 'none');
  protected readonly canWrite = computed(() => this.draftAccess() === 'write');

  /** Answers to an older filter are dropped, so a slow page cannot land under a new one. */
  private destroyed = false;
  private generation = 0;
  private queryTimer?: ReturnType<typeof setTimeout>;

  constructor() {
    // The filter lives in the query string, so a reload or a link keeps it, and
    // the store keeps it for the request card's way back.
    bindQueryParams(FILTER_KEYS.map((key) => ({
      key,
      get: () => filterParam(this.filter(), key),
      set: (v: string) => this.filter.update((f) => withFilterParam(f, key, v)),
    })));
    effect(() => this.store.listQuery.set(filterQuery(this.filter())));
    // A link to an open request, or a window made narrower: with no room
    // beside the list the request has its own page.
    effect(() => {
      const ref = this.open();
      const page = this.page();
      if (!ref || !page.measured() || page.canDock()) return;
      untracked(() => void this.router.navigate(['/payment-requests', ref], { replaceUrl: true }));
    });
  }

  ngOnInit(): void {
    this.destroyRef.onDestroy(() => {
      this.destroyed = true;
      clearTimeout(this.queryTimer);
    });
    this.load();
    this.loadDrafts();
    this.loadOptions();
    if (this.isAdmin() && this.rechecking()) this.watchRecheck();
  }

  protected loadDrafts(): void {
    if (this.draftsLoading()) return;
    this.draftsLoading.set(true);
    this.draftsFailed.set(false);
    this.draftsStore.list(this.drafts().at(-1)).pipe(
      takeUntilDestroyed(this.destroyRef), finalize(() => this.draftsLoading.set(false)),
    ).subscribe({
      next: ({ items, hasMore }) => {
        this.draftsLoaded.set(true);
        this.drafts.update(previous => this.canWrite() ? [...previous, ...items] : []);
        this.moreDrafts.set(hasMore);
      },
      error: () => this.draftsFailed.set(true),
    });
  }

  protected loadOptions(): void {
    this.optionsFailed.set(false);
    forkJoin({
      options: this.store.filterOptions().pipe(catchError(() => of(null))),
      people: this.store.applicants().pipe(catchError(() => of(null))),
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe(({ options, people }) => {
      this.optionsFailed.set(!options || !people);
      if (options) this.options.set(options);
      if (people) {
        this.applicantOptions.set(people.map((p) => ({ value: p.ref, label: p.name || p.ref })));
        this.hasOthers.set(people.some((p) => !p.self));
      }
    });
  }

  /** Anywhere on the row opens it; its link does the same and takes the keyboard. */
  protected onRow(ev: MouseEvent, ref: string): void {
    if ((ev.target as HTMLElement).closest('a, button') || getSelection()?.toString()) return;
    if (this.page().canDock()) this.panel.open(ref);
    else void this.router.navigate(['/payment-requests', ref]);
  }

  protected onEscape(ev: Event): void {
    if (!this.page().docked() || ev.defaultPrevented || dialogOpen()) return;
    if ((ev.target as HTMLElement).matches?.('input, textarea, select')) return;
    this.panel.close();
  }

  protected applyFilter(change: DsFilterChange): void {
    this.filter.update((f) => Object.entries(change)
      .reduce((next, [key, value]) => withFilterParam(next, key as FilterKey, value), f));
    this.reload();
  }

  protected setScope(scope: string): void {
    this.patch({ mine: scope === 'mine' || undefined, applicant: undefined });
  }

  private patch(change: PaymentRequestFilter): void {
    this.filter.update((f) => ({ ...f, ...change }));
    this.reload();
  }

  /** Typing waits for a pause, so each keystroke is not a request. */
  protected setQuery(text: string): void {
    clearTimeout(this.queryTimer);
    this.queryTimer = setTimeout(() => this.patch({ q: text.trim() || undefined }), 300);
  }

  protected reset(): void {
    clearTimeout(this.queryTimer);
    this.filter.set({});
    this.reload();
  }

  private reload(): void {
    this.showDrafts.set(false);
    this.loading.set(false);
    this.generation++;
    this.rows.set([]);
    this.total.set(0);
    this.load();
  }

  /** Appends the next page; the first call and a retry start from what is shown. */
  protected load(): void {
    if (!this.validDates() || this.loading()) return;
    const generation = this.generation;
    this.loading.set(true);
    this.failed.set(false);
    this.store.list(this.rows().length, this.filter()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (page) => {
        if (generation !== this.generation) return;
        this.rows.update((rows) => [...rows, ...page.rows]);
        this.total.set(page.total);
        this.loading.set(false);
      },
      error: () => {
        if (generation !== this.generation) return;
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  protected async recheckRecent(): Promise<void> {
    if (this.rechecking()) return;
    const period = recheckPeriod(new Date());
    const confirmed = await this.dialogs.ask({
      title: this.translate.instant('paymentRequests.remarks.recheckRecent', { days: RECHECK_DAYS }),
      message: this.translate.instant('paymentRequests.confirmPeriod', period),
      confirmLabel: this.translate.instant('paymentRequests.remarks.recheck'),
    });
    if (!confirmed || this.destroyed) return;
    this.rechecking.set(true);
    this.store.recheckSince(period.since, period.through).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: ({ requests }) => {
        this.toast.success(this.translate.instant('paymentRequests.remarks.recheckStarted', { count: requests }));
        this.watchRecheck();
      },
      error: (err: HttpErrorResponse) => {
        if (err.status === 409) {
          this.watchRecheck();
          return;
        }
        this.rechecking.set(false);
        this.toast.danger(this.translate.instant('paymentRequests.remarks.recheckFailed'));
      },
    });
  }

  protected watchRecheck(): void {
    this.statusFailed.set(false);
    timer(1000, 5000).pipe(
      exhaustMap(() => this.store.recheckStatus()),
      filter(status => !status.running), take(1), takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: () => {
        this.rechecking.set(false);
        this.reload();
        this.toast.success(this.translate.instant('paymentRequests.batchFinished'));
      },
      error: () => this.statusFailed.set(true),
    });
  }

  protected deleted(r: PaymentRequestRow): boolean {
    return isDeletedRequest(r);
  }

  protected status(r: PaymentRequestRow): string {
    return paymentDisplayStatus(r);
  }

  protected kindKey(r: PaymentRequestRow): string | undefined {
    return recipientKindKey(r.recipientKind);
  }

  protected amount(r: PaymentRequestRow): string {
    return formatAmount(r.amount, this.translate.currentLang || 'uk');
  }
}
