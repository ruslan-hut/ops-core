import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { ONEC_TIME_ZONE, formatAmount } from '../../shared/payment-request-format';
import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { StatusDotComponent } from '../../../ui/primitives/status-dot.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { PaymentRequestFlow } from '../../shared/models';
import { checkSummary, fieldKey } from '../../shared/payment-check';
import { PaymentRequestsStore } from '../../state/payment-requests.store';
import { SessionStore } from '../../state/session.store';

/** The block's element id, for the history's link to it. */
export const PAYMENT_CHECK_ID = 'payment-check';

/**
 * The automatic check block: every field the last check compared, each with a
 * green mark (checked, matches) or a red one (differs, or could not be
 * checked), and its value in the request and on the invoice; neutral when there
 * is no invoice and finance looks at the request instead. This is the only
 * place the check's remarks are listed; the history keeps one line per check.
 */
@Component({
  selector: 'op-payment-request-check',
  imports: [LiveDatePipe, TranslateModule, ButtonComponent, CardComponent, IconComponent, StatusDotComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[id]': 'id', tabindex: '-1', role: 'region', '[attr.aria-labelledby]': "id + '-title'" },
  template: `
    <ds-card padding="md">
      <div class="prc__head">
        <h2 class="ds-h3 prc__title" [id]="id + '-title'">{{ 'paymentRequests.check.title' | translate }}</h2>
        @if (isAdmin() && loaded() && !failed()) {
          <ds-button variant="ghost" size="sm" [loading]="rechecking()" (click)="recheck()">
            <ds-icon ds-button-leading name="refresh" [size]="16" />
            {{ 'paymentRequests.remarks.recheck' | translate }}
          </ds-button>
        }
      </div>

      @if (failed()) {
        <p class="prc__muted" role="alert">{{ 'paymentRequests.card.checkFailed' | translate }}</p>
        <ds-button variant="secondary" size="sm" (click)="retry.emit()">{{ 'paymentRequests.card.retryRead' | translate }}</ds-button>
      } @else if (!loaded()) {
        <p class="prc__muted" role="status">{{ 'common.loading' | translate }}</p>
      } @else {
        @if (summary(); as s) {
          <p class="prc__summary" [class.prc__summary--manual]="s.manual" [class.prc__summary--bad]="!s.manual && s.differ + s.unchecked > 0">
            <ds-status-dot [state]="s.manual ? 'off' : s.differ + s.unchecked > 0 ? 'fail' : s.legacy ? 'off' : 'ok'" />
            <span class="prc__total">
              @if (s.manual) {
                {{ 'paymentRequests.check.manual' | translate }}
              } @else if (s.differ + s.unchecked > 0) {
                {{ 'paymentRequests.check.summary.found' | translate: { differ: s.differ, unchecked: s.unchecked } }}
              } @else if (s.legacy) {
                {{ 'paymentRequests.remarks.none' | translate }}
              } @else {
                {{ 'paymentRequests.check.summary.passed' | translate }}
              }
            </span>
            @if (flow()?.checkedAt; as at) {
              <span class="prc__at ds-tabular">{{ 'paymentRequests.check.checkedAt' | translate: { at: (at | date: 'd MMM y, HH:mm' : zone) } }}</span>
            }
          </p>

          @if (s.rows.length) {
            <div class="prc__cols" aria-hidden="true">
              <span></span>
              <span>{{ 'paymentRequests.check.col.field' | translate }}</span>
              <span>{{ 'paymentRequests.check.col.request' | translate }}</span>
              <span>{{ 'paymentRequests.check.col.document' | translate }}</span>
            </div>
            <ul class="prc__list">
              @for (r of s.rows; track $index) {
                <li class="prc__row" [attr.data-state]="r.state">
                  <ds-status-dot class="prc__dot" [state]="r.state === 'ok' ? 'ok' : r.state === 'manual' ? 'off' : 'fail'"
                    [label]="'paymentRequests.check.state.' + r.state | translate" />
                  <span class="prc__field">{{ r.field | translate }}</span>
                  @if (r.reasonKey) {
                    <span class="prc__reason">
                      {{ r.reasonKey | translate }}
                      @if (r.request) { <span class="prc__value ds-tabular">{{ r.request }}</span> }
                    </span>
                  } @else {
                    <span class="prc__cell">
                      <span class="prc__label">{{ 'paymentRequests.check.col.request' | translate }}</span>
                      <span class="prc__value ds-tabular">@if (r.basisKey) {{{ r.basisKey | translate }} № } @else if (r.basis) {{{ r.basis }} № }{{ display(r.field, r.request, 'request') }}</span>
                    </span>
                    <span class="prc__cell">
                      <span class="prc__label">{{ 'paymentRequests.check.col.document' | translate }}</span>
                      <span class="prc__value ds-tabular">{{ display(r.field, r.document, 'document') }}</span>
                    </span>
                  }
                  @if (r.noteKey || r.comment) {
                    <span class="prc__note">
                      @if (r.noteKey) { <span>{{ r.noteKey | translate }}</span> }
                      @if (r.comment) { <span>{{ r.comment }}</span> }
                    </span>
                  }
                </li>
              }
            </ul>
          }
          @if (s.legacy) {
            <p class="prc__muted prc__hint">{{ 'paymentRequests.check.legacy' | translate }}</p>
          }
        } @else if (flow()?.stage === 'check') {
          <p class="prc__muted">{{ 'paymentRequests.remarks.pending' | translate }}</p>
        } @else {
          <p class="prc__muted">{{ 'paymentRequests.check.notYet' | translate }}</p>
        }
      }

      @if (flow()?.handover; as h) {
        <p class="prc__handover">
          <ds-icon name="account_balance" [size]="16" />
          <span>{{ 'paymentRequests.remarks.handedOver' | translate: { by: h.by, at: (h.at | date: 'd MMM y, HH:mm' : zone) } }}</span>
        </p>
      }
      @if (flow()?.outcome === 'observed') {
        <p class="prc__muted prc__hint">{{ 'paymentRequests.remarks.observeHint' | translate }}</p>
      }
    </ds-card>
  `,
  styles: [`
    :host { display: block; container-type: inline-size; scroll-margin-top: 1rem; border-radius: var(--radius-lg); outline: none; }
    :host(:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
    .prc__head { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 0.5rem; }
    .prc__title { margin: 0 0 0.5rem; }
    .prc__summary {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem;
      margin: 0 0 0.75rem; padding: 0.5rem 0.75rem; border-radius: var(--radius-md);
      background: var(--status-done-bg); font-size: 0.875rem;
    }
    .prc__summary--bad { background: var(--status-blocked-bg); }
    .prc__summary--manual { background: var(--surface-sunken); }
    .prc__total { font-weight: 600; }
    .prc__at { margin-left: auto; font-size: 0.8125rem; color: var(--text-secondary); }
    .prc__muted { margin: 0; font-size: 0.875rem; color: var(--text-secondary); }
    .prc__hint { margin-top: 0.75rem; font-size: 0.8125rem; }
    .prc__cols { display: none; }
    .prc__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
    .prc__row {
      display: grid; grid-template-columns: 1rem minmax(0, 1fr); gap: 0.25rem 0.5rem; align-items: start;
      padding: 0.625rem 0; font-size: 0.875rem;
    }
    .prc__dot { margin-top: 0.1875rem; }
    .prc__field { font-weight: 600; }
    .prc__cell, .prc__reason, .prc__note { grid-column: 2; min-width: 0; }
    .prc__cell { display: grid; grid-template-columns: 6.5rem minmax(0, 1fr); gap: 0.5rem; }
    .prc__label { font-size: 0.75rem; color: var(--text-secondary); padding-top: 0.0625rem; }
    .prc__value { overflow-wrap: anywhere; white-space: pre-line; }
    .prc__reason { display: flex; flex-wrap: wrap; gap: 0.25rem 0.5rem; }
    .prc__note { display: flex; flex-direction: column; gap: 0.125rem; font-size: 0.8125rem; color: var(--text-secondary); }
    .prc__row[data-state="differ"] .prc__value { color: var(--status-blocked-fg); }
    .prc__handover { display: flex; align-items: center; gap: 0.375rem; margin: 0.75rem 0 0; font-size: 0.875rem; color: var(--status-done-fg); }
    @container (max-width: 20rem) {
      .prc__cell { grid-template-columns: minmax(0, 1fr); gap: .125rem; }
    }
    @container (min-width: 36rem) {
      .prc__cols, .prc__row { grid-template-columns: 1rem 11rem minmax(0, 1fr) minmax(0, 1fr); gap: 0.25rem 0.75rem; }
      .prc__cols {
        display: grid; padding-bottom: 0.375rem;
        font-family: var(--font-compact-narrow); font-size: 0.75rem; color: var(--text-secondary);
      }
      .prc__cell { grid-column: auto; display: block; }
      .prc__label { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
      .prc__reason { grid-column: 3 / span 2; }
      .prc__note { grid-column: 3 / span 2; }
    }
  `],
})
export class PaymentRequestCheckComponent {
  private readonly store = inject(PaymentRequestsStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);

  readonly ref = input.required<string>();
  /** The request's flow; undefined before the request was first checked. */
  readonly flow = input<PaymentRequestFlow | undefined>(undefined);
  /** False while the history that carries the flow loads. */
  readonly loaded = input(true);
  /** The history that carries the flow could not be read. */
  readonly failed = input(false);
  /** A re-check finished: the page reloads the flow and the history. */
  readonly checked = output<void>();

  readonly retry = output<void>();
  readonly currency = input('');
  protected readonly zone = ONEC_TIME_ZONE;
  protected readonly id = PAYMENT_CHECK_ID;
  protected readonly isAdmin = inject(SessionStore).isSystemAdmin;
  protected readonly rechecking = signal(false);
  protected readonly summary = computed(() => checkSummary(this.flow()));

  private readonly currencies = computed(() => this.summary()?.rows.find(row => row.field === fieldKey('currency')));

  protected display(field: string, value: string, side: 'request' | 'document'): string {
    if (!value) return '—';
    if (field !== fieldKey('amount') || !/^-?\d+(?:\.\d+)?$/.test(value.trim())) return value;
    const currency = this.currencies()?.[side] || (side === 'request' ? this.currency() : '');
    return [formatAmount(value, this.translate.currentLang || 'uk'), currency].filter(Boolean).join(' ');
  }

  /** Admin: the check again, observing only. */
  protected recheck(): void {
    this.rechecking.set(true);
    this.store.recheck(this.ref()).subscribe({
      next: () => {
        this.rechecking.set(false);
        this.toast.success(this.translate.instant('paymentRequests.remarks.recheckDone'));
        this.checked.emit();
      },
      error: () => {
        this.rechecking.set(false);
        this.toast.danger(this.translate.instant('paymentRequests.remarks.recheckFailed'));
      },
    });
  }
}
