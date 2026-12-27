import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { TimeExportList } from '../../state/time-report.store';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';

/** The three .xlsx downloads of a time report: totals, tasks, entries. */
@Component({
  selector: 'op-time-export',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, IconComponent, ButtonComponent],
  template: `
    <div class="tx" role="group" [attr.aria-label]="'timeReport.export.label' | translate" [attr.aria-busy]="busy()">
      <ds-icon class="tx__icon" name="download" [size]="16" />
      @for (l of lists; track l) {
        <ds-button variant="secondary" size="sm" [disabled]="busy()" (click)="pick.emit(l)">
          {{ ('timeReport.export.' + l) | translate }}
        </ds-button>
      }
    </div>
  `,
  styles: [`
    .tx { display: inline-flex; align-items: center; gap: 0.25rem; flex-wrap: wrap; }
    .tx__icon { color: var(--text-muted); }
  `],
})
export class TimeExportComponent {
  readonly busy = input(false);
  readonly pick = output<TimeExportList>();
  protected readonly lists: readonly TimeExportList[] = ['summary', 'tasks', 'entries'];
}
