import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent, InputComponent } from '../../../ui';
import { ProjectMilestone } from '../../shared/models';
import { PlanBlock, PlanBlockView } from './plan-block';
import { PlanTasks } from './plan-tasks';

type Draft = ProjectMilestone & { taskIds: string[] };

@Component({
  selector: 'op-project-milestones',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, FormsModule, TranslateModule, ButtonComponent, InputComponent, PlanBlockView, PlanTasks],
  styleUrl: './plan-block.css',
  template: `
    <op-plan-block [block]="this" [dirty]="dirty()" heading="projects.plan.milestones" addLabel="projects.plan.addMilestone"
                   [valid]="valid()" (add)="edit()" (save)="save()">
      @for (m of pending(); track m.id) {
        <ng-container [ngTemplateOutlet]="row" [ngTemplateOutletContext]="{ $implicit: m }" />
      } @empty {
        <p class="empty ds-hint">{{ 'projects.plan.noUpcoming' | translate }}</p>
      }
      @if (completed().length) {
        <details>
          <summary class="ds-body-sm">{{ 'projects.plan.completed' | translate }} ({{ completed().length }})</summary>
          @for (m of completed(); track m.id) {
            <ng-container [ngTemplateOutlet]="row" [ngTemplateOutletContext]="{ $implicit: m }" />
          }
        </details>
      }
      <ng-template #row let-m>
        <article>
          <time class="ds-caption ds-tabular">{{ m.date.slice(0, 10) }}</time>
          <strong>{{ m.title }}</strong>
          <op-plan-tasks [ids]="m.taskIds ?? []" [hiddenCount]="m.hiddenTasks" />
          @if (editable()) {
            <div class="actions">
              <ds-button size="sm" variant="secondary" [disabled]="busy()" (click)="toggle(m)">
                {{ (m.doneAt ? 'projects.plan.reopen' : 'projects.plan.finish') | translate }}
              </ds-button>
              <ds-button size="sm" variant="ghost" [disabled]="busy()" (click)="edit(m)">{{ 'common.edit' | translate }}</ds-button>
              <ds-button size="sm" variant="ghost" [disabled]="busy()" (click)="remove(m.title, store.deleteMilestone(project().id, m.id))">
                {{ 'common.delete' | translate }}
              </ds-button>
            </div>
          }
        </article>
      </ng-template>
      <div editor>
        @if (draft(); as d) {
          <ds-input [label]="'projects.plan.title' | translate" [help]="'projects.plan.pointHelp' | translate"
                    [maxlength]="200" [(ngModel)]="d.title" />
          <ds-input type="date" [label]="'projects.plan.date' | translate" [help]="'projects.plan.dateHelp' | translate"
                    [(ngModel)]="d.date" />
          <op-plan-tasks [editing]="true" [(ids)]="d.taskIds" [hiddenCount]="d.hiddenTasks" />
        }
      </div>
    </op-plan-block>
  `,
})
export class ProjectMilestones extends PlanBlock<Draft> {
  private readonly rows = computed(() => [...(this.project().milestones ?? [])].sort((a, b) => a.date.localeCompare(b.date)));
  readonly pending = computed(() => this.rows().filter(m => !m.doneAt));
  readonly completed = computed(() => this.rows().filter(m => m.doneAt));

  edit(m?: ProjectMilestone): void {
    this.start({ id: m?.id ?? '', title: m?.title ?? '', date: m?.date.slice(0, 10) ?? '',
      taskIds: [...(m?.taskIds ?? [])], hiddenTasks: m?.hiddenTasks });
  }

  valid(): boolean {
    const d = this.draft();
    return !!d?.title.trim() && !!d.date;
  }

  save(): void {
    const d = this.draft();
    if (!d || !this.valid()) return;
    const body = { title: d.title.trim(), date: d.date, taskIds: d.taskIds };
    this.write(d.id ? this.store.patchMilestone(this.project().id, d.id, body) : this.store.addMilestone(this.project().id, body));
  }

  toggle(m: ProjectMilestone): void {
    this.write(this.store.patchMilestone(this.project().id, m.id, { doneAt: m.doneAt ? '' : new Date().toISOString() }));
  }
}
