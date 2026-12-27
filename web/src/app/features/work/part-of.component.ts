import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { IconComponent } from '../../../ui/primitives/icon.component';

/**
 * <op-part-of [task]> — under a part's title in a list: "↳ part of «Stand for
 * Dark Day»", so a person's own piece never reads as a job of its own. Nothing
 * for a top-level task, or when the parent isn't in the loaded list.
 */
@Component({
  selector: 'op-part-of',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, IconComponent],
  template: `
    @if (parentTitle(); as title) {
      <span class="po"><ds-icon name="subdirectory_arrow_right" [size]="12" />{{ 'taskParts.partOf' | translate:{ title } }}</span>
    }
  `,
  styles: [`
    :host { display: block; min-width: 0; }
    .po { display: flex; align-items: center; gap: 0.1875rem; font-size: 0.75rem; color: var(--text-muted);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  `],
})
export class PartOfComponent {
  readonly task = input.required<TaskSummary>();
  private readonly tasks = inject(TasksStore);
  protected readonly parentTitle = computed(() => {
    const id = this.task().parentId;
    return id ? this.tasks.tasks().find((t) => t.id === id)?.title ?? '' : '';
  });
}
