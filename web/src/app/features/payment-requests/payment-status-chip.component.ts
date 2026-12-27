import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { ChipComponent } from '../../../ui/primitives/chip.component';
import { TranslationService } from '../../core/i18n/translation.service';
import { paymentStatusLabel, paymentStatusToken } from '../../shared/payment-request-format';

/** A request's status. A status 1C adds later shows under its own name. */
@Component({
  selector: 'op-payment-status-chip',
  standalone: true,
  imports: [ChipComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (token(); as t) {
      <ds-chip variant="status" [token]="t" size="sm">{{ label() }}</ds-chip>
    } @else {
      <ds-chip variant="neutral" size="sm">{{ label() }}</ds-chip>
    }
  `,
})
export class PaymentStatusChipComponent {
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  readonly status = input.required<string>();

  protected readonly token = computed(() => paymentStatusToken(this.status()));
  protected readonly label = computed(() => {
    this.i18n.lang();
    return paymentStatusLabel(this.status(), (key) => this.translate.instant(key));
  });
}
