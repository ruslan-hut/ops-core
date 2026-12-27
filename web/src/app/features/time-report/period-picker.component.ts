import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TranslationService } from '../../core/i18n/translation.service';

import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import {
  PERIOD_PRESETS, PeriodPreset, TimePeriod, presetOf, presetPeriod, validPeriod,
} from '../../shared/time-period';

const PRESET_ICONS: Record<PeriodPreset, string> = {
  month: 'calendar_month',
  lastMonth: 'history',
  week: 'date_range',
  custom: 'edit_calendar',
};

/**
 * The time report's period: three presets and "custom", which opens two date
 * fields. Emits a period only once it is one the server takes.
 */
@Component({
  selector: 'op-time-period',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormsModule, TranslateModule, SegComponent, InputComponent, ButtonComponent],
  template: `
    <div class="tp">
      <ds-seg class="tp__seg" [options]="options()" [value]="preset()"
              iconOnly="mobile" [ariaLabel]="'timeReport.periodLabel' | translate" (change)="pick($event)" />
      @if (preset() === 'custom') {
        <form class="tp__custom" (ngSubmit)="apply()">
          <ds-input type="date" size="sm" name="from" [label]="'timeReport.from' | translate" [(ngModel)]="draftFrom" />
          <ds-input type="date" size="sm" name="to" [label]="'timeReport.to' | translate" [(ngModel)]="draftTo" />
          <ds-button type="submit" variant="secondary" size="sm" [disabled]="!draftValid()">
            {{ 'timeReport.apply' | translate }}
          </ds-button>
        </form>
      }
    </div>
  `,
  styles: [`
    .tp { display: flex; flex-direction: column; gap: 0.5rem; }
    .tp__seg { max-width: 34rem; }
    .tp__custom { display: grid; grid-template-columns: 1fr 1fr; gap: 0.5rem; align-items: end; }
    .tp__custom ds-button { grid-column: 1 / -1; justify-self: start; }
    @media (min-width: 768px) {
      .tp__custom { grid-template-columns: 11rem 11rem auto; }
      .tp__custom ds-button { grid-column: auto; }
    }
  `],
})
export class TimePeriodComponent {
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  readonly period = input.required<TimePeriod>();
  readonly periodChange = output<TimePeriod>();

  /** The pressed segment. Custom stays pressed while the fields are edited,
   *  even before the typed period is applied. */
  protected readonly preset = linkedSignal<PeriodPreset>(() => presetOf(this.period(), new Date()));

  protected draftFrom = '';
  protected draftTo = '';

  protected readonly options = computed<DsSegOption<PeriodPreset>[]>(() => {
    this.i18n.lang(); // re-translate on language switch
    return PERIOD_PRESETS.map((p) => ({ value: p, icon: PRESET_ICONS[p], label: this.translate.instant(`timeReport.presets.${p}`) }));
  });

  protected draftValid(): boolean {
    return validPeriod({ from: this.draftFrom, to: this.draftTo });
  }

  protected pick(p: PeriodPreset): void {
    this.preset.set(p);
    if (p === 'custom') {
      this.draftFrom = this.period().from;
      this.draftTo = this.period().to;
      return;
    }
    this.periodChange.emit(presetPeriod(p, new Date()));
  }

  protected apply(): void {
    if (this.draftValid()) this.periodChange.emit({ from: this.draftFrom, to: this.draftTo });
  }
}
