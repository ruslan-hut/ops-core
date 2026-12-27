import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { projectAccessOptions, projectAccessValue } from '../../shared/access';
import { Project } from '../../shared/models';

/** Says who sees a project when that isn't the default, the same way on its card
 *  and its page. Nothing for a project at the default level. */
@Component({
  selector: 'op-project-access-chip',
  standalone: true,
  imports: [TranslateModule, ChipComponent, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (option(); as o) {
      <ds-chip [variant]="o.closed ? 'access' : 'neutral'" [token]="o.closed ? 'restricted' : undefined" size="sm"
               [attr.title]="o.hintKey | translate">
        <ds-icon [name]="o.icon" [size]="12" />
        {{ o.labelKey | translate }}
      </ds-chip>
    }
  `,
})
export class ProjectAccessChipComponent {
  readonly project = input.required<Pick<Project, 'restricted' | 'visibility'>>();
  protected readonly option = computed(() => {
    const value = projectAccessValue(this.project());
    return value ? projectAccessOptions().find((o) => o.value === value) : undefined;
  });
}
