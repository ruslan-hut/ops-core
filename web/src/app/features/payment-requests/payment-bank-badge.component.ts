import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { PaymentBankAccess } from '../../shared/models';

const VIEWS: Record<PaymentBankAccess, { icon: string; token?: string }> = {
  connected: { icon: 'check_circle', token: 'done' },
  not_connected: { icon: 'link_off' },
};

/**
 * Whether payments from the request's cash desk account can go to the bank by
 * themselves. Shows nothing without an answer: a cash desk with no account,
 * or the bank not reachable now.
 */
@Component({
  selector: 'op-payment-bank-badge',
  imports: [TranslateModule, ChipComponent, IconComponent, TooltipDirective],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (view(); as v) {
      <span class="pbb" tabindex="0" role="note"
        [attr.aria-label]="v.key + '.label' | translate" [dsTooltip]="v.key + '.hint' | translate">
        <ds-chip [variant]="v.token ? 'status' : 'neutral'" [token]="v.token" size="sm">
          <ds-icon [name]="v.icon" [size]="12" />{{ v.key + '.label' | translate }}
        </ds-chip>
      </span>
    }
  `,
  styles: [`
    :host { display: inline-flex; }
    .pbb { display: inline-flex; padding: 0.4375rem; margin: -0.4375rem; border-radius: var(--radius-pill); cursor: help; }
    .pbb:focus-visible { outline: 2px solid var(--accent); outline-offset: -4px; }
  `],
})
export class PaymentBankBadgeComponent {
  readonly access = input<PaymentBankAccess | undefined>(undefined);

  protected readonly view = computed(() => {
    const access = this.access();
    const view = access && VIEWS[access];
    return view ? { ...view, key: `paymentRequests.bankAccess.${access}` } : null;
  });
}
