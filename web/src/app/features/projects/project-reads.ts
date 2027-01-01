import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CreationReads } from '../tasks/task-creation';

@Component({
  selector: 'op-project-reads',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[hidden]': '!reads().failed().length' },
  imports: [ButtonComponent, TranslateModule],
  styles: [`[role="alert"] { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }`],
  template: `
    @if (reads().failed().length) {
      <div role="alert" class="ds-body-sm">
        {{ 'createTask.readFailed' | translate }}
        @for (key of reads().failed(); track key) {
          <span>{{ ('createTask.source.' + key) | translate }}</span>
        }
        <ds-button type="button" size="sm" variant="secondary" (click)="reads().retry()">{{ 'common.retry' | translate }}</ds-button>
      </div>
    }
  `,
})
export class ProjectReadsComponent {
  readonly reads = input.required<CreationReads>();
}
