import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { ToggleChipComponent } from '../../../ui/primitives/toggle-chip.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { PaymentRequestFilter, PaymentRequestFilterOptions, PaymentRequestRow } from '../../shared/models';
import { PaymentRequestsStore } from '../../state/payment-requests.store';
import {
  formatAmount, isDeletedRequest, paymentDisplayStatus, paymentStatusLabel, recipientKindKey, sortPaymentStatuses,
} from '../../shared/payment-request-format';
import { PaymentStatusChipComponent } from './payment-status-chip.component';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { FILTER_KEYS, filterParam, filterQuery, isFiltered, withFilterParam } from '../../shared/payment-request-filter';
import { PaymentRequestDraftsComponent } from './payment-request-drafts.component';
import { PaymentRequestDraftsStore } from '../../state/payment-request-drafts.store';
import { Draft } from '../../shared/payment-request-draft';
import { ToastService } from '../../../ui/primitives/toast.service';
import { SessionStore } from '../../state/session.store';

/** How far back the admin's re-check reaches when no period is set. */
const RECHECK_DAYS = 14;

/** A local calendar day as YYYY-MM-DD. */
function isoDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/**
 * Payment requests the caller may see, newest first. The server decides which:
 * their own, their departments', and those that name them as approver.
 */
@Component({
  selector: 'op-payment-requests',
  standalone: true,
  imports: [
    DatePipe, FormsModule, RouterLink, TranslateModule, ButtonComponent, CardComponent,
    EyebrowComponent, IconComponent, FilterSheetComponent, FilterToggleComponent, SearchBoxComponent, SelectComponent,
    ToggleChipComponent, PaymentStatusChipComponent, PaymentRequestDraftsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="pr">
      <header class="pr__head">
        <div class="pr__head-text">
          <ds-eyebrow class="ds-hide-phone" domain="budget" />
          <h1 class="ds-h1 pr__title">{{ 'paymentRequests.title' | translate }}</h1>
          <p class="ds-hint ds-hide-phone pr__hint">{{ (canWrite() ? 'paymentRequests.hintWrite' : 'paymentRequests.hint') | translate }}</p>
        </div>
        @if (isAdmin()) {
          <ds-button variant="ghost" size="sm" [loading]="rechecking()" (click)="recheckRecent()"
                     [ariaLabel]="'paymentRequests.remarks.recheckRecent' | translate: { days: recheckDays }">
            <ds-icon ds-button-leading name="sync" [size]="18" />
            <span class="ds-label-wide">{{ 'paymentRequests.remarks.recheckRecent' | translate: { days: recheckDays } }}</span>
          </ds-button>
        }
        @if (canWrite()) {
          <ds-button variant="primary" size="sm" routerLink="/payment-requests/new"
                     [ariaLabel]="'paymentRequests.newRequest' | translate">
            <ds-icon ds-button-leading name="add" [size]="18" />
            <span class="ds-label-wide">{{ 'paymentRequests.newRequest' | translate }}</span>
          </ds-button>
        }
      </header>

      @if (draftAccess() === 'noEmployee') {
        <p class="ds-hint pr__note">{{ 'paymentRequests.drafts.noEmployee' | translate }}</p>
      }
      @if (drafts().length > 0) {
        <op-payment-request-drafts [drafts]="drafts()" />
      }

      <div class="pr__filters">
        <ds-search-box class="pr__search" [value]="filter().q ?? ''" (valueChange)="setQuery($event)"
                       [placeholder]="'paymentRequests.filter.search' | translate" />
        <ds-filter-toggle class="pr__toggle" [sheet]="sheet" />
        <ds-filter-sheet #sheet="dsFilterSheet" [pinned]="true" [heading]="'ds.filterSheet.heading' | translate"
                         [count]="sheetCount()" (reset)="reset()">
          @if (applicantOptions().length > 1 && !filter().mine) {
            <ds-select class="pr__pick" [options]="applicantOptions()" [clearable]="true"
                       [placeholder]="'paymentRequests.filter.applicant' | translate"
                       [ngModel]="filter().applicant ?? ''" (ngModelChange)="patch({ applicant: $event || undefined })" />
          }
          @if (cashOptions().length > 1 || filter().cash) {
            <ds-select class="pr__pick" [options]="cashOptions()" [clearable]="true"
                       [placeholder]="'paymentRequests.field.cash' | translate"
                       [ngModel]="filter().cash ?? ''" (ngModelChange)="patch({ cash: $event || undefined })" />
          }
          @if (statusOptions().length > 1 || filter().status) {
            <ds-select class="pr__pick" [options]="statusOptions()" [clearable]="true"
                       [placeholder]="'paymentRequests.field.status' | translate"
                       [ngModel]="filter().status ?? ''" (ngModelChange)="patch({ status: $event || undefined })" />
          }
          <div class="pr__switches">
            @if (hasOthers()) {
              <ds-toggle-chip [pressed]="!!filter().mine" (pressedChange)="patch({ mine: $event || undefined, applicant: undefined })">
                {{ 'paymentRequests.filter.mine' | translate }}
              </ds-toggle-chip>
            }
            <ds-toggle-chip [pressed]="!!filter().remarks" (pressedChange)="patch({ remarks: $event || undefined })">
              {{ 'paymentRequests.filter.remarks' | translate }}
            </ds-toggle-chip>
            <ds-toggle-chip [pressed]="!!filter().deleted" (pressedChange)="patch({ deleted: $event || undefined })">
              {{ 'paymentRequests.filter.deleted' | translate }}
            </ds-toggle-chip>
            <!-- The native date input prints in the browser's locale and on iOS is an
                 empty box until set, so it sits invisible over a face of ours. -->
            <div class="pr__period" role="group" [attr.aria-label]="'paymentRequests.filter.period' | translate">
              <label class="pr__day" [class.pr__day--set]="!!filter().from">
                <ds-icon name="calendar_today" [size]="16" />
                <span class="pr__day-text ds-tabular">{{ filter().from ? (filter().from | date: 'd MMM y') : ('paymentRequests.filter.from' | translate) }}</span>
                <input type="date" class="pr__day-native" [value]="filter().from ?? ''" [max]="filter().to ?? ''"
                       [attr.aria-label]="'paymentRequests.filter.from' | translate"
                       (click)="openPicker($event)" (change)="patch({ from: $any($event.target).value || undefined })" />
              </label>
              <span class="pr__dash" aria-hidden="true">—</span>
              <label class="pr__day" [class.pr__day--set]="!!filter().to">
                <ds-icon name="calendar_today" [size]="16" />
                <span class="pr__day-text ds-tabular">{{ filter().to ? (filter().to | date: 'd MMM y') : ('paymentRequests.filter.to' | translate) }}</span>
                <input type="date" class="pr__day-native" [value]="filter().to ?? ''" [min]="filter().from ?? ''"
                       [attr.aria-label]="'paymentRequests.filter.to' | translate"
                       (click)="openPicker($event)" (change)="patch({ to: $any($event.target).value || undefined })" />
              </label>
            </div>
            @if (filtered()) {
              <ds-button class="pr__reset" variant="ghost" size="sm" (click)="reset()">{{ 'paymentRequests.filter.reset' | translate }}</ds-button>
            }
          </div>
        </ds-filter-sheet>
      </div>

      @if (loading() && rows().length === 0) {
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
        <ds-card class="pr__desktop" padding="none">
          <table class="pr__table">
            <thead>
              <tr>
                <th>{{ 'paymentRequests.field.number' | translate }}</th>
                <th class="pr__mark" [attr.aria-label]="'paymentRequests.remarks.has' | translate"></th>
                <th>{{ 'paymentRequests.field.applicant' | translate }}</th>
                <th>{{ 'paymentRequests.field.recipient' | translate }}</th>
                <th class="pr__num">{{ 'paymentRequests.field.amount' | translate }}</th>
                <th>{{ 'paymentRequests.field.status' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (r of rows(); track r.ref) {
                <tr [class.pr__row--deleted]="deleted(r)">
                  <td>
                    <a class="pr__link ds-tabular" [routerLink]="['/payment-requests', r.ref]">{{ r.number }}</a>
                    <div class="pr__sub ds-tabular">{{ r.date | date: 'd MMM y' }}</div>
                  </td>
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
                    <div>{{ r.applicantName || '—' }}</div>
                    @if (r.unitName) { <div class="pr__sub">{{ r.unitName }}</div> }
                  </td>
                  <td>
                    <div>{{ r.recipient || '—' }}</div>
                    @if (kindKey(r); as key) { <div class="pr__sub">{{ key | translate }}</div> }
                  </td>
                  <td class="pr__num ds-tabular"><span class="pr__amount">{{ amount(r) }} {{ r.currency }}</span></td>
                  <td><op-payment-status-chip [status]="status(r)" /></td>
                </tr>
              }
            </tbody>
          </table>
        </ds-card>

        <ul class="pr__mobile">
          @for (r of rows(); track r.ref) {
            <li>
              <a class="pr__card" [class.pr__row--deleted]="deleted(r)" [routerLink]="['/payment-requests', r.ref]">
                <span class="pr__card-top">
                  <span class="pr__card-number ds-tabular">
                    {{ r.number }}
                    @if (r.remarks) {
                      <ds-icon class="pr__remark" name="error" [size]="16"
                               [ariaLabel]="'paymentRequests.remarks.has' | translate" />
                    } @else if (r.manualControl) {
                      <ds-icon class="pr__remark pr__remark--manual" name="back_hand" [size]="16"
                               [ariaLabel]="'paymentRequests.check.manual' | translate" />
                    }
                  </span>
                  <op-payment-status-chip [status]="status(r)" />
                </span>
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

        @if (hasMore()) {
          <div class="pr__more">
            <ds-button variant="secondary" size="sm" [loading]="loading()" (click)="load()">
              {{ 'paymentRequests.more' | translate: { shown: rows().length, total: total() } }}
            </ds-button>
          </div>
        }
      }
    </div>
  `,
  styles: [`
    .pr { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.25rem; max-width: 1100px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .pr { padding: 2rem; } }
    .pr__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 0.75rem; }
    .pr__head-text { min-width: 0; flex: 1 1 auto; }
    .pr__note { margin: 0; }
    .pr__title { margin: 0.125rem 0 0; }
    .pr__hint { margin: 0.25rem 0 0; }
    .pr__filters { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .pr__search { flex: 1 1 0; }
    .pr__switches { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem 0.5rem; }
    .pr__period { display: flex; align-items: center; gap: 0.375rem; flex: 1 1 100%; min-width: 0; }
    .pr__reset { display: none; }
    .pr__day {
      position: relative; flex: 1 1 0; min-width: 0; height: 40px;
      display: flex; align-items: center; gap: 0.375rem; padding: 0 0.625rem;
      background: var(--surface-raised); border: 1px solid var(--border-strong); border-radius: var(--radius-md);
      color: var(--text-muted); font-size: 0.875rem; cursor: pointer;
      transition: border-color var(--motion-fast) var(--motion-ease), box-shadow var(--motion-fast) var(--motion-ease);
    }
    .pr__day:focus-within { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .pr__day--set { color: var(--text-primary); }
    .pr__day-text { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .pr__day-native {
      position: absolute; inset: 0; width: 100%; height: 100%; min-width: 0;
      margin: 0; padding: 0; border: 0; opacity: 0; cursor: pointer;
      -webkit-appearance: none; appearance: none; font-size: 16px;
    }
    .pr__dash { flex: none; color: var(--text-muted); }
    @media (min-width: 768px) {
      .pr__toggle { display: none; }
      .pr__search, .pr__pick { flex: 1 1 180px; }
      .pr__switches { flex: 1 0 100%; min-width: 0; gap: 0.5rem; }
      .pr__reset { display: block; }
      .pr__period { flex: 0 1 auto; }
      .pr__day { flex: 0 1 auto; height: 36px; }
    }
    /* Two rows, whatever is picked: the fields share the first, the period gives way in the second. */
    @media (min-width: 1024px) {
      .pr__search, .pr__pick { flex: 1 1 0; }
      .pr__switches { flex-wrap: nowrap; }
      .pr__switches > ds-toggle-chip, .pr__reset { flex: none; }
    }
    /* The icon gives its room to the date where both would not fit. */
    @media (min-width: 1024px) and (max-width: 1151.98px) {
      .pr__day--set ds-icon { display: none; }
    }
    .pr__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .pr__table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
    .pr__table thead th {
      padding: 0.625rem 1rem; text-align: left; font-weight: 500; font-size: 0.75rem;
      color: var(--text-secondary); border-bottom: 1px solid var(--border-default);
    }
    .pr__table tbody td { padding: 0.75rem 1rem; vertical-align: top; border-bottom: 1px solid var(--border-subtle); }
    .pr__table tbody tr:last-child td { border-bottom: none; }
    .pr__table thead th.pr__num, .pr__table tbody td.pr__num { text-align: right; white-space: nowrap; }
    .pr__link { color: var(--accent); font-weight: 500; text-decoration: none; }
    .pr__remark { color: var(--status-blocked-fg); vertical-align: -0.1875rem; }
    .pr__remark--manual { color: var(--text-secondary); }
    .pr__card-number .pr__remark { margin-left: 0.25rem; }
    .pr__table th.pr__mark, .pr__table td.pr__mark { width: 1.5rem; padding-inline: 0; text-align: center; }
    .pr__head > ds-button { flex: none; }
    .pr__link:hover { text-decoration: underline; }
    .pr__sub { font-size: 0.75rem; color: var(--text-secondary); }
    .pr__desktop { display: none; }
    .pr__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .pr__card {
      display: flex; flex-direction: column; gap: 0.25rem; padding: 0.875rem 1rem; font-size: 0.875rem;
      color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere;
      background: var(--surface-raised); border: 1px solid var(--border-default); border-radius: var(--radius-md);
    }
    .pr__card-top { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; }
    .pr__card-number { font-weight: 500; color: var(--accent); }
    .pr__card-amount { font-weight: 500; }
    .pr__more { display: flex; justify-content: center; }
    .pr__row--deleted { color: var(--text-secondary); }
    .pr__row--deleted .pr__amount { color: var(--status-blocked-fg); }
    @media (min-width: 768px) {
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

  protected readonly isAdmin = inject(SessionStore).isSystemAdmin;
  protected readonly rechecking = signal(false);
  protected readonly recheckDays = RECHECK_DAYS;

  protected readonly filter = signal<PaymentRequestFilter>({});
  // A new filter field has to be listed here too, or Reset will not show for it.
  protected readonly filtered = computed(() => isFiltered(this.filter()));
  protected readonly applicantOptions = signal<DsSelectOption[]>([]);
  private readonly options = signal<PaymentRequestFilterOptions | undefined>(undefined);
  /** Both lists hold the picked value too: a link may name one no request has any more. */
  protected readonly cashOptions = computed<DsSelectOption[]>(() => {
    const options = this.options();
    if (!options) return [];
    const picked = this.filter().cash;
    const all = options.cash.map((c) => ({ value: c.ref, label: c.name || c.ref }));
    return picked && !all.some((o) => o.value === picked) ? [...all, { value: picked, label: picked }] : all;
  });
  protected readonly statusOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const picked = this.filter().status;
    const all = new Set([...(this.options()?.statuses ?? []), ...(picked ? [picked] : [])]);
    return sortPaymentStatuses([...all])
      .map((value) => ({ value, label: paymentStatusLabel(value, (key) => this.translate.instant(key)) }));
  });
  /** What the phone's filter button counts: everything but the search, which is on screen. */
  protected readonly sheetCount = computed(() => {
    const { q: _q, from, to, ...rest } = filterQuery(this.filter());
    return Object.keys(rest).length + (from || to ? 1 : 0);
  });
  /** "Mine" narrows something only when the caller sees other people's requests too. */
  protected readonly hasOthers = signal(false);

  protected readonly rows = signal<PaymentRequestRow[]>([]);
  protected readonly total = signal(0);
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);
  protected readonly hasMore = computed(() => this.rows().length < this.total());

  protected readonly drafts = signal<Draft[]>([]);
  protected readonly draftAccess = this.draftsStore.access;
  protected readonly canWrite = computed(() => this.draftAccess() === 'write');

  /** Answers to an older filter are dropped, so a slow page cannot land under a new one. */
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
  }

  ngOnInit(): void {
    this.destroyRef.onDestroy(() => clearTimeout(this.queryTimer));
    this.load();
    this.draftsStore.list().subscribe({
      next: (drafts) => this.drafts.set(drafts),
      error: () => this.drafts.set([]),
    });
    this.store.filterOptions().subscribe({
      next: (options) => this.options.set(options),
      error: () => this.options.set({ cash: [], statuses: [] }),
    });
    this.store.applicants().subscribe({
      next: (people) => {
        this.applicantOptions.set(people.map((p) => ({ value: p.ref, label: p.name || p.ref })));
        this.hasOthers.set(people.some((p) => !p.self));
      },
      error: () => {
        this.applicantOptions.set([]);
        this.hasOthers.set(false);
      },
    });
  }

  protected patch(change: PaymentRequestFilter): void {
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
    this.generation++;
    this.rows.set([]);
    this.total.set(0);
    this.load();
  }

  /** Appends the next page; the first call and a retry start from what is shown. */
  protected load(): void {
    const generation = this.generation;
    this.loading.set(true);
    this.failed.set(false);
    this.store.list(this.rows().length, this.filter()).subscribe({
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

  /**
   * Admin: the check again, observing only, on every request of the last
   * RECHECK_DAYS days — it runs in the background.
   */
  protected recheckRecent(): void {
    const since = isoDay(new Date(Date.now() - RECHECK_DAYS * 86_400_000));
    this.rechecking.set(true);
    this.store.recheckSince(since).subscribe({
      next: ({ requests }) => {
        this.rechecking.set(false);
        this.toast.success(this.translate.instant('paymentRequests.remarks.recheckStarted', { count: requests }));
      },
      error: (err: HttpErrorResponse) => {
        this.rechecking.set(false);
        this.toast.danger(this.translate.instant(err.status === 409
          ? 'paymentRequests.remarks.recheckRunning' : 'paymentRequests.remarks.recheckFailed'));
      },
    });
  }

  /** Desktop browsers open the calendar only from their own icon, which is hidden here. */
  protected openPicker(ev: Event): void {
    const el = ev.target as HTMLInputElement & { showPicker?: () => void };
    try { el.showPicker?.(); } catch { /* not supported / not allowed */ }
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
