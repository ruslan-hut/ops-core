import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { SectionComponent } from '../../../ui/primitives/section.component';
import { TimePeriod, periodLabel, presetPeriod } from '../../shared/time-period';
import { TimePeriodComponent } from './period-picker.component';
import { PersonTimeComponent } from './person-time.component';
import { TeamTimeComponent } from './team-time.component';

/**
 * The time section: the period (this month by default) in the heading, its
 * picker, and either the caller's own report or their team's.
 */
@Component({
  selector: 'op-time-report',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, SectionComponent, TimePeriodComponent, PersonTimeComponent, TeamTimeComponent],
  template: `
    <ds-section [heading]="((mode() === 'team' ? 'timeReport.teamHeading' : 'timeReport.heading') | translate) + ' · ' + label()">
      <div class="tr">
        <op-time-period [period]="period()" (periodChange)="period.set($event)" />
        @if (mode() === 'team') {
          <op-team-time [period]="period()" />
        } @else {
          <op-person-time [period]="period()" />
        }
      </div>
    </ds-section>
  `,
  styles: [`.tr { display: flex; flex-direction: column; gap: 1rem; }`],
})
export class TimeReportComponent {
  readonly mode = input<'person' | 'team'>('person');

  /** Equal by its days, so picking the period already shown reloads nothing. */
  protected readonly period = signal<TimePeriod>(presetPeriod('month', new Date()), {
    equal: (a, b) => a.from === b.from && a.to === b.to,
  });
  protected readonly label = computed(() => periodLabel(this.period()));
}
