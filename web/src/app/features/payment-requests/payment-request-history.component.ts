import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { PaymentRequestHistory } from '../../shared/models';
import { ONEC_TIME_ZONE } from '../../shared/payment-request-format';
import { flowStateKey, historyRows } from '../../shared/payment-request-history';
import { PaymentStatusChipComponent } from './payment-status-chip.component';

/** Params of a history line that are themselves dictionary keys. */
const KEY_PARAMS = ['reason', 'state'];

/**
 * A request's history: its creation, 1C's statuses, each run of the automatic
 * check as one line with its count, returns to the author, submissions, the
 * payment in monobank — each with its date, time and who did it. What the
 * latest check found is the check block's; its line points there.
 */
@Component({
  selector: 'op-payment-request-history',
  imports: [LiveDatePipe, TranslateModule, ButtonComponent, CardComponent, IconComponent, PaymentStatusChipComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-card padding="md">
      <h2 class="ds-h3 prh__title">{{ 'paymentRequests.history.title' | translate }}</h2>
      @if (stateKey(); as key) {
        <p class="prh__state">
          <ds-icon name="smart_toy" [size]="16" />
          <span>{{ 'paymentRequests.history.auto' | translate }}: {{ key | translate }}</span>
          @if (waitKey(); as w) { <span class="prh__wait">· {{ w | translate }}</span> }
        </p>
      }
      @if (failed()) {
        <div class="prh__failed" role="alert">
          <span>{{ 'paymentRequests.loadFailed' | translate }}</span>
          <ds-button variant="secondary" size="sm" (click)="retry.emit()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      } @else if (!history()) {
        <p class="prh__muted" role="status">{{ 'common.loading' | translate }}</p>
      } @else {
        <ol class="prh__list">
          @for (r of rows(); track $index) {
            <li [class]="'prh__row prh__row--' + r.tone">
              <ds-icon class="prh__icon" [name]="r.icon" [size]="18" />
              <div class="prh__body">
                <div class="prh__line">
                  <span>{{ r.text }}</span>
                  @if (r.from) { <op-payment-status-chip [status]="r.from" /> }
                  @if (r.to) {
                    @if (r.from) { <ds-icon name="arrow_forward" [size]="14" /> }
                    <op-payment-status-chip [status]="r.to" />
                  }
                  @if (r.observed) { <span class="prh__observed">{{ 'paymentRequests.history.observed' | translate }}</span> }
                  @if (r.latestCheck) {
                    <ds-button variant="link" size="sm" (click)="toCheck.emit()">
                      {{ 'paymentRequests.history.toCheck' | translate }}
                    </ds-button>
                  }
                </div>
                @if (r.comment) { <p class="prh__comment">{{ r.comment }}</p> }
                <div class="prh__meta ds-tabular">
                  <time [attr.datetime]="r.at">{{ r.at | date: 'd MMM y, HH:mm' : zone }}</time> ·
                  {{ r.actor }}
                </div>
              </div>
            </li>
          }
        </ol>
      }
    </ds-card>
  `,
  styles: [`
    :host { display: block; }
    .prh__title { margin: 0 0 0.5rem; }
    .prh__observed {
      font-family: var(--font-compact); font-size: 0.75rem; padding: 0 0.375rem; border-radius: var(--radius-sm);
      color: var(--text-secondary); background: var(--surface-sunken);
    }
    .prh__state { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem; margin: 0 0 0.75rem; font-size: 0.875rem; }
    .prh__wait, .prh__muted { color: var(--text-secondary); }
    .prh__muted { margin: 0; font-size: 0.875rem; }
    .prh__failed { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; font-size: 0.875rem; }
    .prh__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.875rem; }
    .prh__row { display: grid; grid-template-columns: 1.25rem 1fr; gap: 0.5rem; }
    .prh__icon { color: var(--text-secondary); margin-top: 0.0625rem; }
    .prh__row--ok .prh__icon { color: var(--status-done-fg); }
    .prh__row--warn .prh__icon { color: var(--status-review-fg); }
    .prh__row--bad .prh__icon { color: var(--status-blocked-fg); }
    .prh__body { min-width: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .prh__line { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem; font-size: 0.875rem; }
    .prh__comment { margin: 0; font-size: 0.8125rem; white-space: pre-line; overflow-wrap: anywhere; color: var(--text-secondary); }
    .prh__meta { font-size: 0.75rem; color: var(--text-secondary); }
  `],
})
export class PaymentRequestHistoryComponent {
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  /** The history as the page loaded it; null while it loads. */
  readonly history = input<PaymentRequestHistory | null>(null);
  readonly failed = input(false);
  readonly retry = output<void>();
  /** The latest check's line asks for the check block. */
  readonly toCheck = output<void>();

  protected readonly zone = ONEC_TIME_ZONE;

  protected readonly stateKey = computed(() => flowStateKey(this.history()?.flow));
  protected readonly waitKey = computed(() => {
    const f = this.history()?.flow;
    return f?.wait && f.stage !== 'idle' ? `paymentRequests.history.wait.${f.wait}` : null;
  });

  /**
   * Fires once a language's dictionary is in, which a language switch alone
   * does not wait for: the lines are resolved in code and must redraw then.
   */
  private readonly loadedLang = toSignal(this.translate.onLangChange);

  /** Lines with their text resolved, so a language switch redraws them. */
  protected readonly rows = computed(() => {
    this.i18n.lang();
    this.loadedLang();
    return historyRows(this.history()?.events ?? []).map((r) => {
      const params: Record<string, string | number> = { ...r.params };
      for (const k of KEY_PARAMS) {
        if (typeof params[k] === 'string') params[k] = this.orCode(params[k] as string);
      }
      return {
        ...r,
        text: this.translate.instant(r.key, params) as string,
        actor: r.actorName ?? this.translate.instant(r.actorKey ?? 'paymentRequests.history.actor.onec'),
      };
    });
  });

  /** A code the server added later shows as itself rather than as a dictionary key. */
  private orCode(key: string): string {
    const text = this.translate.instant(key);
    return text === key ? key.slice(key.lastIndexOf('.') + 1) : text;
  }
}
