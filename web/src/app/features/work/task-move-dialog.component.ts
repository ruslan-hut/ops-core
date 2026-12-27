import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { TaskStatus, TaskSummary } from '../../shared/models';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { MoveOption, TaskMovesService } from './task-moves.service';

/**
 * <op-task-move-dialog> — "Move to…" for a board card: every status, the ones
 * out of reach disabled with the reason. The keyboard's way to do what a drag
 * does with a mouse.
 */
@Component({
  selector: 'op-task-move-dialog',
  imports: [TranslateModule, ChipComponent, ModalComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-modal [open]="true" size="sm" ariaLabelledby="tmd-title" (closed)="closed.emit()">
      <div class="tmd">
        <h2 id="tmd-title" class="ds-h3 tmd__title">{{ 'taskMove.title' | translate }}</h2>
        <p class="tmd__task">{{ task().title }}</p>
        <div class="tmd__list">
          @for (o of options(); track o.to) {
            <button type="button" class="tmd__item" [disabled]="!!o.block" (click)="picked.emit(o.to)">
              <ds-chip variant="status" [token]="o.to" size="sm">{{ 'task.status.' + o.to | translate }}</ds-chip>
              <span class="tmd__hint">{{ hint(o) }}</span>
            </button>
          }
        </div>
      </div>
    </ds-modal>
  `,
  styles: [`
    .tmd { display: flex; flex-direction: column; gap: 0.5rem; padding: 1.25rem; }
    .tmd__title, .tmd__task { margin: 0; }
    .tmd__task { font-size: 0.875rem; color: var(--text-secondary); overflow-wrap: anywhere; }
    .tmd__list { display: flex; flex-direction: column; margin: 0.25rem -0.5rem 0; }
    .tmd__item {
      display: flex; align-items: center; gap: 0.5rem;
      min-height: 40px; padding: 0.25rem 0.5rem;
      border: none; border-radius: var(--radius-sm);
      background: transparent; color: var(--text-primary);
      font: inherit; text-align: left; cursor: pointer;
    }
    .tmd__item:hover:not(:disabled) { background: var(--surface-sunken); }
    .tmd__item:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .tmd__item:disabled { cursor: default; }
    .tmd__item:disabled ds-chip { opacity: 0.45; }
    .tmd__hint { margin-left: auto; font-size: 0.75rem; color: var(--text-secondary); text-align: right; }
  `],
})
export class TaskMoveDialogComponent {
  readonly task = input.required<TaskSummary>();
  readonly picked = output<TaskStatus>();
  readonly closed = output<void>();

  private readonly moves = inject(TaskMovesService);

  protected readonly options = computed(() => this.moves.options(this.task()));

  protected hint(o: MoveOption): string { return this.moves.optionHint(this.task(), o); }
}
