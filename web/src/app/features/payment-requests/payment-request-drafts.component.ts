import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { Draft, draftStatusToken } from '../../shared/payment-request-draft';
import { formatAmount } from '../../shared/payment-request-format';

const OPEN_SHOWN = 5;

/**
 * The caller's drafts not yet in 1C, above the list. A sent one is a request
 * like any other and lives in the list.
 */
@Component({
  selector: 'op-payment-request-drafts',
  imports: [DatePipe, RouterLink, TranslateModule, ButtonComponent, ChipComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (open().length > 0) {
      <section class="prdr" [attr.aria-label]="'paymentRequests.drafts.title' | translate">
        <h2 class="ds-h3 prdr__title">{{ 'paymentRequests.drafts.title' | translate }}</h2>
        <ul class="prdr__list">
          @for (d of openShown(); track d.id) {
            <li>
              <a class="prdr__row" [routerLink]="['/payment-requests/drafts', d.id]">
                <span class="prdr__main">
                  <span class="prdr__name">{{ d.analytics?.name || ('paymentRequests.drafts.untitled' | translate) }}</span>
                  <span class="prdr__sub ds-tabular">{{ d.updatedAt | date: 'd MMM, HH:mm' }}</span>
                </span>
                @if (d.amount) { <span class="prdr__amount ds-tabular">{{ amount(d) }}</span> }
                <ds-chip variant="status" size="sm" [token]="token(d)">
                  {{ 'paymentRequests.draftStatus.' + d.status | translate }}
                </ds-chip>
              </a>
            </li>
          }
        </ul>
        @if (open().length > openLimit) {
          <ds-button class="prdr__more" variant="link" size="sm" (click)="toggleOpen()">
            {{ openAll() ? ('common.showLess' | translate) : ('common.showAll' | translate: { count: open().length }) }}
          </ds-button>
        }
      </section>
    }
  `,
  styles: [`
    .prdr { display: flex; flex-direction: column; gap: 0.5rem; }
    .prdr__title { margin: 0; }
    .prdr__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.375rem; }
    .prdr__row {
      display: flex; align-items: center; gap: 0.75rem; padding: 0.75rem 1rem; min-height: 40px;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card);
      color: var(--text-primary); text-decoration: none; font-size: 0.875rem;
      transition: box-shadow var(--motion-fast) var(--motion-ease);
    }
    .prdr__row:hover { box-shadow: var(--shadow-card-hover); }
    .prdr__row:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .prdr__more { align-self: flex-start; }
    .prdr__main { display: flex; flex-direction: column; gap: 0.125rem; flex: 1; min-width: 0; }
    .prdr__name { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .prdr__sub { font-size: 0.75rem; color: var(--text-secondary); }
    .prdr__amount { font-weight: 500; white-space: nowrap; }
  `],
})
export class PaymentRequestDraftsComponent {
  private readonly translate = inject(TranslateService);

  readonly drafts = input.required<Draft[]>();

  protected readonly open = computed(() => this.drafts().filter((d) => d.status !== 'sent'));
  protected readonly openLimit = OPEN_SHOWN;
  protected readonly openAll = signal(false);
  protected readonly openShown = computed(() => (this.openAll() ? this.open() : this.open().slice(0, OPEN_SHOWN)));

  protected toggleOpen(): void {
    this.openAll.update((v) => !v);
  }

  protected token(d: Draft): string {
    return draftStatusToken(d.status);
  }

  protected amount(d: Draft): string {
    return formatAmount(d.amount, this.translate.currentLang || 'uk');
  }
}
