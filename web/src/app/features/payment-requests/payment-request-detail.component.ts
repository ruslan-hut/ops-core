import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectionStrategy, Component, DestroyRef, booleanAttribute, computed, effect, inject, input, output, signal, untracked, viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Subject, takeUntil } from 'rxjs';
import { checkSummary } from '../../shared/payment-check';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { PaneNavComponent } from '../../../ui/primitives/pane-nav.component';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { PaymentRequestCard, PaymentRequestDetails, PaymentRequestHistory } from '../../shared/models';
import { PaymentRequestsStore } from '../../state/payment-requests.store';
import { ONEC_TIME_ZONE, formatAmount, isDeletedRequest, paymentDisplayStatus, recipientKindKey } from '../../shared/payment-request-format';
import { PAYMENT_CHECK_ID, PaymentRequestCheckComponent } from './payment-request-check.component';
import { PaymentRequestDocComponent } from './payment-request-doc.component';
import { PaymentRequestArchiveComponent } from './payment-request-archive.component';
import { ArchiveView, FilePick, hasArchive } from '../../shared/payment-request-archive';
import { paymentHref } from '../../shared/payment-request-draft';
import { PaymentRequestHistoryComponent } from './payment-request-history.component';
import { PaymentBankBadgeComponent } from './payment-bank-badge.component';
import { PaymentStatusChipComponent } from './payment-status-chip.component';

/**
 * One payment request, read-only: approval and payment stay in 1C. Its
 * fields, the automatic check field by field, its history; from 1024px the
 * invoice's file in a column beside them, below that behind a button.
 *
 * The account and card arrive masked, which is enough for a quick check against a
 * document. The full numbers come only when the person asks for them, and each
 * such request is logged on the server.
 */
@Component({
  selector: 'op-payment-request-detail',
  imports: [
    LiveDatePipe, RouterLink, TranslateModule, ButtonComponent, CardComponent,
    IconComponent, ModalComponent, NgTemplateOutlet, PageComponent, PaneNavComponent, PaymentRequestCheckComponent, PaymentRequestDocComponent, PaymentRequestHistoryComponent,
    PaymentRequestArchiveComponent,
    PaymentBankBadgeComponent, PaymentStatusChipComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.prd-host--docked]': 'docked()' },
  template: `
    @if (docked()) {
      <header class="prd__bar">
        <h2 class="ds-h3 prd__bar-title">
          @if (shown(); as q) { {{ 'paymentRequests.cardTitle' | translate: { number: q.number } }} }
        </h2>
        <ds-pane-nav [ids]="siblings()" [current]="ref()" (pick)="pick.emit($event)" />
        <a class="prd__bar-btn" [routerLink]="['/payment-requests', ref()]"
           [title]="'ds.pane.openPage' | translate" [attr.aria-label]="'ds.pane.openPage' | translate">
          <ds-icon name="open_in_full" [size]="18" />
        </a>
        <button type="button" class="prd__bar-btn" (click)="closed.emit()" [attr.aria-label]="'common.close' | translate">
          <ds-icon name="close" [size]="20" />
        </button>
      </header>
      <div class="prd"><ng-container [ngTemplateOutlet]="body" /></div>
    } @else {
      <ds-page [heading]="shown() ? ('paymentRequests.cardTitle' | translate: { number: shown()!.number }) : ''"
               [back]="{ label: 'paymentRequests.title' | translate, link: '/payment-requests', query: listQuery() }">
        @if (shown(); as q) {
          <span ngProjectAs="[ds-page-meta]" class="prd__date ds-tabular">{{ q.date | date: 'd MMM y' }}</span>
        }
        @if (shown(); as q) {
          <span ngProjectAs="[ds-page-actions]" class="prd__amount ds-tabular" [class.prd__amount--deleted]="deleted(q)">{{ amount(q) }} {{ q.currency }}</span>
        }
        <ng-container [ngTemplateOutlet]="body" />
      </ds-page>
    }
    <ng-template #body>
      @if (loading()) {
        <p class="prd__state">{{ 'common.loading' | translate }}</p>
      } @else if (missing()) {
        <ds-card padding="lg">
          <div class="prd__state">
            <ds-icon name="search_off" [size]="32" />
            <span>{{ 'paymentRequests.notFound' | translate }}</span>
            <span class="prd__hint">{{ 'paymentRequests.notFoundRecent' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else if (failed()) {
        <ds-card padding="lg">
          <div class="prd__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'paymentRequests.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      }

      @if (shown(); as q) {
        @if (docked()) {
          <div class="prd__head">
            <div class="prd__date ds-tabular">{{ q.date | date: 'd MMM y' }}</div>
            <div class="prd__amount ds-tabular" [class.prd__amount--deleted]="deleted(q)">{{ amount(q) }} {{ q.currency }}</div>
          </div>
        }

        <div class="prd__layout">
          <div class="prd__main">
            <ds-card padding="md">
              <div class="prd__status">
                <div class="prd__chips">
                  <span class="prd__date">{{ 'paymentRequests.card.status' | translate }}</span>
                  <op-payment-status-chip [status]="status(q)" />
                  <op-payment-bank-badge [access]="q.bankAccess" />
                </div>
                <button type="button" class="prd__check" [class.prd__check--warn]="hasRemarks()" (click)="showCheck()">
                  <ds-icon [name]="hasRemarks() ? 'error' : 'fact_check'" [size]="18" />
                  <span>{{ checkKey() | translate }}</span>
                  <ds-icon name="arrow_downward" [size]="16" />
                </button>
                @if (deleted(q)) {
                  <p class="prd__deleted">
                    <span>
                      @if (q.deletedAt) { {{ 'paymentRequests.deletedAt' | translate: { date: (q.deletedAt | date: 'd MMM y, HH:mm' : zone) } }} }
                      {{ 'paymentRequests.lastStatus' | translate }}
                    </span>
                    <op-payment-status-chip [status]="q.status" />
                  </p>
                }
                @if (q.statusComment) { <p class="prd__comment">{{ q.statusComment }}</p> }
                @if (!wide()) {
                  <ds-button variant="secondary" size="sm" (click)="docOpen.set(true)">
                    <ds-icon ds-button-leading name="description" [size]="18" />
                    {{ 'paymentRequests.doc.title' | translate }}
                  </ds-button>
                }
              </div>
            </ds-card>

            <ds-card padding="md">
              <h2 class="ds-h3 prd__section">{{ 'paymentRequests.card.payment' | translate }}</h2>
              <dl class="prd__fields">
                @if (q.recipient) { <div><dt>{{ recipientLabel(q) | translate }}</dt><dd>{{ q.recipient }}</dd></div> }
                @if (q.firm) { <div><dt>{{ 'paymentRequests.field.firm' | translate }}</dt><dd>{{ q.firm }}</dd></div> }
                @if (q.purpose) { <div class="prd__wide"><dt>{{ 'paymentRequests.field.purpose' | translate }}</dt><dd class="prd__purpose">{{ q.purpose }}</dd></div> }
              </dl>
              <h2 class="ds-h3 prd__section">{{ 'paymentRequests.card.people' | translate }}</h2>
              <dl class="prd__fields">
                <div><dt>{{ 'paymentRequests.field.applicant' | translate }}</dt><dd>{{ q.applicantName || '—' }}</dd></div>
                @if (q.unitName) { <div><dt>{{ 'paymentRequests.field.unit' | translate }}</dt><dd>{{ q.unitName }}</dd></div> }
                @if (q.approverName) { <div><dt>{{ 'paymentRequests.field.approver' | translate }}</dt><dd>{{ q.approverName }}</dd></div> }
              </dl>
              @if (q.operationKind || q.payMethod || q.paymentUrl || q.cash || q.cashIban) {
                <h2 class="ds-h3 prd__section">{{ 'paymentRequests.card.method' | translate }}</h2>
                <dl class="prd__fields">
                  @if (q.operationKind) { <div><dt>{{ 'paymentRequests.field.operationKind' | translate }}</dt><dd>{{ q.operationKind }}</dd></div> }
                  @if (q.payMethod) { <div><dt>{{ 'paymentRequests.field.payMethod' | translate }}</dt><dd>{{ q.payMethod }}</dd></div> }
                  @if (q.paymentUrl) {
                    <div class="prd__wide"><dt>{{ 'paymentRequests.field.paymentUrl' | translate }}</dt>
                      <dd>
                        @if (linkHref(q.paymentUrl); as href) {
                          <a class="prd__url" [href]="href" target="_blank" rel="noopener noreferrer">{{ href }}</a>
                        } @else {
                          {{ q.paymentUrl }}
                        }
                      </dd></div>
                  }
                  @if (q.cash) { <div><dt>{{ 'paymentRequests.field.cash' | translate }}</dt><dd>{{ q.cash }}</dd></div> }
                  @if (q.cashIban) { <div><dt>{{ 'paymentRequests.field.cashIban' | translate }}</dt><dd class="ds-tabular">{{ q.cashIban }}</dd></div> }
                </dl>
              }
            </ds-card>

            @if (q.paymentMask; as mask) {
              <ds-card padding="md">
                <h2 class="ds-h3 prd__section">{{ 'paymentRequests.details.title' | translate }}</h2>
                @if (details() ?? mask; as d) {
                  <dl class="prd__fields">
                    @if (d.account) { <div><dt>{{ 'paymentRequests.details.account' | translate }}</dt><dd class="ds-tabular">{{ d.account }}</dd></div> }
                    @if (d.bankName) { <div><dt>{{ 'paymentRequests.details.bank' | translate }}</dt><dd>{{ d.bankName }}</dd></div> }
                    @if (d.cardNumber) { <div><dt>{{ 'paymentRequests.details.card' | translate }}</dt><dd class="ds-tabular">{{ d.cardNumber }}</dd></div> }
                  </dl>
                  @if (d.cardUnreadable) { <p class="prd__warn">{{ 'paymentRequests.details.cardUnreadable' | translate }}</p> }
                }
                @if (mask.account || mask.cardNumber) {
                  <div class="prd__reveal">
                    <button class="prd__toggle" type="button" (click)="showDetails(q.ref)"
                            [attr.aria-expanded]="!!details()" [attr.aria-disabled]="detailsLoading()">
                      <ds-icon [name]="details() ? 'visibility_off' : 'visibility'" [size]="16" />
                      {{ (detailsLoading() ? 'common.loading' : details() ? 'paymentRequests.card.hide' : 'paymentRequests.details.show') | translate }}
                    </button>
                    <span class="ds-hint">{{ 'paymentRequests.details.notice' | translate }}</span>
                  </div>
                  <div role="status" class="ds-hint">
                    @if (detailsFailed()) { <span class="prd__warn">{{ 'paymentRequests.loadFailed' | translate }}</span> }
                    @else if (details()) { {{ 'paymentRequests.card.revealed' | translate }} }
                    @else if (maskedAgain()) { {{ 'paymentRequests.card.hidden' | translate }} }
                  </div>
                }
              </ds-card>
            }

            @if (archiveFailed()) {
              <div class="prd__chips" role="alert">
                {{ 'paymentRequests.card.archiveFailed' | translate }}
                <ds-button variant="secondary" size="sm" (click)="loadArchive()">{{ 'common.retry' | translate }}</ds-button>
              </div>
            }
            @if (archive(); as a) {
              <ds-card padding="md">
                <op-payment-request-archive [view]="a" [fileUrl]="archiveFileUrl" [external]="true"
                                            (itemSelected)="showFile($event)" />
              </ds-card>
            }

            <op-payment-request-check [ref]="q.ref" [flow]="history()?.flow" [loaded]="!!history() || historyFailed()" [failed]="historyFailed()"
              (checked)="loadHistory()" (retry)="loadHistory()" [currency]="q.currency ?? ''" />

            <op-payment-request-history [history]="history()" [failed]="historyFailed()"
              (retry)="loadHistory()" (toCheck)="showCheck()" />

            <p class="prd__synced ds-tabular">
              {{ 'paymentRequests.card.zone' | translate }} · {{ 'paymentRequests.syncedAt' | translate }} {{ q.syncedAt | date: 'd MMM y, HH:mm' : zone }}
              @if (hasChangedAt(q)) {
                · {{ 'paymentRequests.changedAt' | translate }} {{ q.changedAt | date: 'd MMM y, HH:mm' : zone }}
              }
            </p>
          </div>

          @if (wide()) {
            <aside class="prd__doc" [attr.aria-label]="'paymentRequests.doc.title' | translate">
              <ds-card padding="md">
                <op-payment-request-doc class="prd__docbox" [ref]="q.ref" [selected]="picked()" (switched)="clearPick()" />
              </ds-card>
            </aside>
          }
        </div>

        @if (!wide()) {
          <ds-modal [open]="docOpen()" size="full" [ariaLabel]="'paymentRequests.doc.title' | translate" (closed)="docOpen.set(false)">
            @if (docOpen()) {
              <op-payment-request-doc class="prd__docmodal" [ref]="q.ref" [selected]="picked()" (switched)="clearPick()" [closable]="true"
                                      [context]="('paymentRequests.cardTitle' | translate: { number: q.number }) + ' · ' + amount(q) + ' ' + (q.currency ?? '')" (closed)="docOpen.set(false)" />
            }
          </ds-modal>
        }
      }
    </ng-template>
  `,
  styles: [`
    :host { display: block; min-width: 0; }
    /* Docked: the bar stays, the request scrolls under it. The flat surface of
       the column carries the cards as plain sections. */
    :host(.prd-host--docked) { display: flex; flex-direction: column; flex: 1; min-height: 0; }
    .prd__bar { display: flex; align-items: center; gap: 0.25rem; min-height: 64px; padding: 0 1rem 0 1.25rem; flex: none; }
    .prd__bar-title { flex: 1; min-width: 0; margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .prd__bar-btn {
      display: inline-flex; align-items: center; justify-content: center; flex: none; width: 32px; height: 32px;
      background: none; border: none; border-radius: var(--radius-sm); color: var(--text-secondary); cursor: pointer;
    }
    .prd__bar-btn:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .prd__bar-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .prd { display: flex; flex-direction: column; gap: 1rem; flex: 1; min-height: 0; overflow-y: auto; padding: 0 1.25rem 1.5rem; }
    .prd__layout { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem; align-items: start; }
    .prd__main { min-width: 0; display: flex; flex-direction: column; gap: 1rem; }
    .prd__doc { display: none; }
    @media (min-width: 1024px) {
      .prd__layout { grid-template-columns: minmax(0, 1fr) minmax(16rem, 20rem); }
      .prd__doc { display: block; position: sticky; top: calc(var(--page-head, 0px) + 0.5rem); }
      /* Sticky makes the column a stacking context, which holds the viewer
         opened in it: the column takes the dialogs' layer while it is open. */
      .prd__doc:has(.ds-modal__scrim) { z-index: var(--z-modal); }
    }
    @media (min-width: 1280px) {
      .prd__layout { grid-template-columns: minmax(0, 1fr) minmax(18rem, 26rem); }
    }
    @media (min-width: 1440px) {
      .prd__layout { grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); }
    }
    .prd .prd__layout { grid-template-columns: minmax(0, 1fr); }
    .prd__layout:has(.prd__docbox.prdd--empty) { grid-template-columns: minmax(0, 1fr); }
    .prd__doc:has(.prdd--empty) { grid-row: 1; position: static; }
    .prd__docbox.prdd--empty { height: auto; }
    .prd__docbox { height: calc(100dvh - var(--page-head, 0px) - 4rem); }
    .prd__docmodal { height: calc(100dvh - 2rem - 2px); padding: 0.75rem; box-sizing: border-box; }
    .prd__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .prd__hint { font-size: 0.8125rem; color: var(--text-muted); max-width: 32rem; }
    .prd__head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 0.5rem 1.5rem; }
    .prd__date { font-size: 0.8125rem; color: var(--text-secondary); }
    .prd__amount { font-size: 1.25rem; font-weight: 600; }
    .prd__amount--deleted { color: var(--status-blocked-fg); }
    .prd__deleted { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem; margin: 0; font-size: 0.8125rem; color: var(--text-secondary); }
    .prd__status { display: flex; flex-direction: column; align-items: flex-start; gap: 0.5rem; }
    .prd__chips { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem; }
    .prd__comment { margin: 0; font-size: 0.875rem; white-space: pre-line; overflow-wrap: anywhere; }
    .prd__fields + .prd__section { border-top: 1px solid var(--border-subtle); padding-top: 1rem; margin-top: 1rem; }
    .prd__toggle, .prd__check {
      display: inline-flex; gap: .375rem; align-items: center; min-height: 2rem; background: transparent;
      padding: 0; border: 0; font: inherit; font-size: .875rem; color: var(--text-secondary); text-align: start; cursor: pointer;
    }
    .prd__toggle { padding: .375rem .75rem; border: 1px solid var(--border-strong); border-radius: var(--radius-sm); color: var(--text-primary); }
    .prd__check--warn { color: var(--status-blocked-fg); font-weight: 600; }
    .prd__check:hover span { text-decoration: underline; }
    .prd__toggle:hover { background: var(--surface-sunken); }
    .prd__toggle:focus-visible, .prd__check:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .prd__section { margin: 0 0 0.625rem; }
    .prd__fields {
      display: grid; grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr)); gap: 0.75rem 1.5rem;
      margin: 0; font-size: 0.875rem;
    }
    .prd__fields dt { font-size: 0.75rem; color: var(--text-secondary); }
    .prd__fields dd { margin: 0.125rem 0 0; overflow-wrap: anywhere; }
    .prd__url { color: var(--accent); }
    .prd__wide { grid-column: 1 / -1; }
    .prd__purpose { white-space: pre-line; }
    .prd__reveal { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; margin-top: 0.75rem; }
    .prd__warn { margin: 0.625rem 0 0; font-size: 0.8125rem; color: var(--status-blocked-fg); }
    .prd__synced { margin: 0; font-size: 0.75rem; color: var(--text-secondary); }
  `],
})
export class PaymentRequestDetailComponent {
  private readonly store = inject(PaymentRequestsStore);
  /** The list as it was left, so going back keeps its filters. */
  protected readonly listQuery = this.store.listQuery;
  private readonly translate = inject(TranslateService);
  private readonly document = inject(DOCUMENT);
  private readonly destroyRef = inject(DestroyRef);
  /** Numbers the history reads: only the latest one's answer lands. */
  private historyRead = 0;
  private readonly cancelRead = new Subject<void>();
  private readonly archiveBlock = viewChild(PaymentRequestArchiveComponent);
  protected readonly archiveFailed = signal(false);
  protected readonly maskedAgain = signal(false);
  protected readonly summary = computed(() => checkSummary(this.history()?.flow));
  protected readonly hasRemarks = computed(() => {
    const s = this.summary();
    return s ? !!(s.differ || s.unchecked) : !!this.request()?.remarks;
  });
  protected readonly checkKey = computed(() => {
    if (this.historyFailed()) return 'paymentRequests.card.checkFailed';
    const s = this.summary();
    if (this.hasRemarks()) return 'paymentRequests.remarks.has';
    if (s?.manual || (!s && this.request()?.manualControl)) return 'paymentRequests.check.manual';
    if (s) return s.legacy ? 'paymentRequests.remarks.none' : 'paymentRequests.check.summary.passed';
    if (!this.history()) return 'common.loading';
    return this.history()?.flow?.stage === 'check' ? 'paymentRequests.remarks.pending' : 'paymentRequests.card.notChecked';
  });

  /** Bound from the route, or by the list it is docked beside. */
  readonly ref = input.required<string>();
  /** Beside the list: a bar instead of the page title, one column, the
   *  invoice behind its button. */
  readonly docked = input(false, { transform: booleanAttribute });
  /** The list's rows, for previous / next. */
  readonly siblings = input<readonly string[]>([]);
  readonly pick = output<string>();
  readonly closed = output<void>();

  protected readonly request = signal<PaymentRequestCard | null>(null);
  protected readonly loading = signal(true);
  protected readonly missing = signal(false);
  protected readonly failed = signal(false);

  /** The request, once nothing else is taking its place on the page. */
  protected readonly shown = computed(() =>
    this.loading() || this.missing() || this.failed() ? null : this.request());

  protected readonly history = signal<PaymentRequestHistory | null>(null);
  /** What OpsCore read off the request's files; null when it read none. */
  protected readonly archive = signal<ArchiveView | null>(null);
  protected readonly archiveFileUrl = (sha: string): string => this.store.archiveFileUrl(this.ref(), sha);
  private archiveRead = 0;
  protected readonly historyFailed = signal(false);

  /** From 1024px the invoice has a column; below, a button opens it. */
  protected readonly wide = computed(() => this.wideWindow() && !this.docked());
  private readonly wideWindow = (() => {
    const mq = typeof matchMedia === 'function' ? matchMedia('(min-width: 1024px)') : null;
    const sig = signal(!!mq?.matches);
    if (mq) {
      const on = (e: MediaQueryListEvent) => sig.set(e.matches);
      mq.addEventListener('change', on);
      inject(DestroyRef).onDestroy(() => mq.removeEventListener('change', on));
    }
    return sig.asReadonly();
  })();
  protected readonly docOpen = signal(false);
  /** The file of the goods line pressed last. */
  protected readonly picked = signal<FilePick | null>(null);

  protected readonly details = signal<PaymentRequestDetails | null>(null);
  protected readonly detailsLoading = signal(false);
  protected readonly detailsFailed = signal(false);

  constructor() {
    // The route may reuse the page for another request: everything is read again.
    effect(() => {
      this.ref();
      untracked(() => this.load());
    });
  }

  /** The history and the flow the check block reads. */
  protected loadHistory(): void {
    const read = ++this.historyRead;
    this.history.set(null);
    this.historyFailed.set(false);
    this.store.history(this.ref()).pipe(takeUntil(this.cancelRead), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (h) => {
        if (read === this.historyRead) this.history.set(h);
      },
      error: () => {
        if (read === this.historyRead) this.historyFailed.set(true);
      },
    });
  }

  protected loadArchive(): void {
    this.archiveFailed.set(false);
    const read = ++this.archiveRead;
    this.store.archive(this.ref()).pipe(takeUntil(this.cancelRead), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (a) => {
        if (read === this.archiveRead) this.archive.set(hasArchive(a) ? a : null);
      },
      error: (err: HttpErrorResponse) => {
        if (read === this.archiveRead) this.archiveFailed.set(err.status !== 404);
      },
    });
  }

  /** From a line of goods to its file: in the column, or in the modal where there is none. */
  protected showFile(sha256: string): void {
    const f = this.archive()?.files.find((x) => x.sha256 === sha256);
    this.picked.set({ sha256, name: f?.name ?? '', origin: f?.origin });
    if (!this.wide()) this.docOpen.set(true);
  }

  protected clearPick(): void {
    this.picked.set(null);
    this.archiveBlock()?.clearSelection();
  }

  /** From the history's check line to the check block. */
  protected showCheck(): void {
    const el = this.document.getElementById(PAYMENT_CHECK_ID);
    const reduced = this.document.defaultView?.matchMedia('(prefers-reduced-motion: reduce)').matches;
    el?.scrollIntoView({ behavior: reduced ? 'auto' : 'smooth', block: 'start' });
    el?.focus({ preventScroll: true });
  }

  protected load(): void {
    this.cancelRead.next();
    this.details.set(null);
    this.detailsLoading.set(false);
    this.detailsFailed.set(false);
    this.maskedAgain.set(false);
    this.docOpen.set(false);
    this.archive.set(null);
    this.picked.set(null);
    this.loadHistory();
    this.loadArchive();
    this.loading.set(true);
    this.failed.set(false);
    this.missing.set(false);
    const ref = this.ref();
    // An answer for a request that is no longer the open one is dropped.
    this.store.get(ref).pipe(takeUntil(this.cancelRead), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (q) => {
        if (ref !== this.ref()) return;
        this.request.set(q);
        this.loading.set(false);
      },
      error: (err: HttpErrorResponse) => {
        if (ref !== this.ref()) return;
        if (this.request()?.ref !== ref) this.request.set(null);
        this.missing.set(err.status === 404);
        this.failed.set(err.status !== 404);
        this.loading.set(false);
      },
    });
  }

  protected showDetails(ref: string): void {
    // The previous request is still on screen while the next one loads.
    if (ref !== this.ref() || this.detailsLoading()) return;
    if (this.details()) {
      this.details.set(null);
      this.maskedAgain.set(true);
      return;
    }
    this.maskedAgain.set(false);
    this.detailsLoading.set(true);
    this.detailsFailed.set(false);
    this.store.paymentDetails(ref).pipe(takeUntil(this.cancelRead), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (d) => {
        if (ref !== this.ref()) return;
        this.details.set(d);
        this.detailsLoading.set(false);
      },
      error: () => {
        if (ref !== this.ref()) return;
        this.detailsFailed.set(true);
        this.detailsLoading.set(false);
      },
    });
  }

  protected deleted(q: PaymentRequestCard): boolean {
    return isDeletedRequest(q);
  }

  protected status(q: PaymentRequestCard): string {
    return paymentDisplayStatus(q);
  }

  protected linkHref(url: string | undefined): string {
    return paymentHref(url);
  }

  protected recipientLabel(q: PaymentRequestCard): string {
    return recipientKindKey(q.recipientKind) ?? 'paymentRequests.field.recipient';
  }

  protected readonly zone = ONEC_TIME_ZONE;

  protected amount(q: PaymentRequestCard): string {
    return formatAmount(q.amount, this.translate.currentLang || 'uk');
  }

  /** The API sends Go's zero time when 1C did not say when it changed. */
  protected hasChangedAt(q: PaymentRequestCard): boolean {
    return !!q.changedAt && !q.changedAt.startsWith('0001-');
  }
}
