import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent, InputComponent, MultiSelectComponent, SelectComponent } from '../../../ui';
import { ProjectDecision } from '../../shared/models';
import { MapBlock, PlanBlockView } from './plan-block';
import { PlanTasks } from './plan-tasks';

interface Draft {
  id: string;
  title: string;
  date: string;
  text: string;
  others: string[];
  taskIds: string[];
  hiddenTasks?: number;
  successor: string;
  originalSuccessor: string;
}

@Component({
  selector: 'op-project-decisions',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, FormsModule, RouterLink, TranslateModule, ButtonComponent, InputComponent,
    MultiSelectComponent, SelectComponent, PlanBlockView, PlanTasks],
  styleUrl: './plan-block.css',
  template: `
    <op-plan-block [block]="this" [dirty]="dirty()" heading="projects.plan.decisions" addLabel="projects.plan.addDecision"
                   [state]="state()" (retry)="retry.emit()" [valid]="valid()" (add)="edit()" (save)="save()">
      @for (d of active(); track d.id) {
        <ng-container [ngTemplateOutlet]="row" [ngTemplateOutletContext]="{ $implicit: d }" />
      } @empty {
        <p class="empty ds-hint">{{ 'projects.plan.noDecisions' | translate }}</p>
      }
      @if (past().length) {
        <details>
          <summary class="ds-body-sm">{{ 'projects.plan.past' | translate }} ({{ past().length }})</summary>
          @for (d of past(); track d.id) {
            <ng-container [ngTemplateOutlet]="row" [ngTemplateOutletContext]="{ $implicit: d }" />
          }
        </details>
      }
      <ng-template #row let-d>
        <article>
          <time class="ds-caption ds-tabular">{{ d.date.slice(0, 10) }}</time>
          <strong>{{ d.title }}</strong>
          @if (d.text) { <p>{{ d.text }}</p> }
          <div class="actions ds-body-sm">
            @for (id of d.projectIds; track id) {
              @if (id === project().id) { <span>{{ project().name }}</span> }
              @else if (projects().has(id)) { <a [routerLink]="['/projects', id]">{{ projects().get(id)?.name }}</a> }
            }
          </div>
          <op-plan-tasks [ids]="d.taskIds ?? []" [hiddenCount]="d.hiddenTasks" />
          @if (d.reviewedAt) {
            <span class="ds-body-sm">{{ 'projects.plan.reviewed' | translate }} {{ d.reviewedAt.slice(0, 10) }} {{ d.reviewedBy }}</span>
          }
          @if (titles().get(d.supersededBy); as title) {
            <span class="ds-body-sm">{{ 'projects.plan.successor' | translate }}: {{ title }}</span>
          }
          @if (editable()) {
            <div class="actions">
              <ds-button size="sm" variant="secondary" [disabled]="busy()" (click)="review(d)">
                {{ (d.reviewedAt ? 'projects.plan.undoReview' : 'projects.plan.review') | translate }}
              </ds-button>
              <ds-button size="sm" variant="ghost" [disabled]="busy()" (click)="edit(d)">{{ 'common.edit' | translate }}</ds-button>
              <ds-button size="sm" variant="ghost" [disabled]="busy()" (click)="remove(d.title, store.deleteDecision(d.id))">
                {{ 'common.delete' | translate }}
              </ds-button>
            </div>
          }
        </article>
      </ng-template>
      <div editor>
        @if (draft(); as d) {
          <ds-input [label]="'projects.plan.title' | translate" [help]="'projects.plan.decisionHelp' | translate"
                    [maxlength]="200" [(ngModel)]="d.title" />
          <ds-input type="date" [label]="'projects.plan.date' | translate" [help]="'projects.plan.decidedHelp' | translate"
                    [(ngModel)]="d.date" />
          <ds-input [label]="'projects.plan.text' | translate" [help]="'projects.plan.textHelp' | translate"
                    [multiline]="true" [maxlength]="5000" [(ngModel)]="d.text" />
          <strong>{{ project().name }}</strong>
          <ds-multi-select [label]="'projects.plan.others' | translate" [help]="'projects.plan.othersHelp' | translate"
                           [options]="others()" [(value)]="d.others" />
          <op-plan-tasks [editing]="true" [(ids)]="d.taskIds" [hiddenCount]="d.hiddenTasks" />
          @if (d.id) {
            <ds-select [label]="'projects.plan.successor' | translate" [help]="'projects.plan.successorHelp' | translate"
                       [clearable]="true" [options]="successors()" [(ngModel)]="d.successor" />
          }
        }
      </div>
    </op-plan-block>
  `,
})
export class ProjectDecisions extends MapBlock<Draft> {
  private readonly all = computed(() => this.store.map()?.decisions ?? []);
  private readonly rows = computed(() => this.all().filter(d => d.projectIds.includes(this.project().id)));
  readonly active = computed(() => this.rows().filter(d => d.status === 'active'));
  readonly past = computed(() => this.rows().filter(d => d.status === 'superseded'));
  readonly titles = computed(() => new Map(this.all().map(d => [d.id, d.title])));
  readonly successors = computed(() => this.all().filter(d => d.id !== this.draft()?.id)
    .map(d => ({ value: d.id, label: d.title, hint: d.date.slice(0, 10) })));

  edit(d?: ProjectDecision): void {
    this.start({ id: d?.id ?? '', title: d?.title ?? '', date: d?.date.slice(0, 10) ?? '', text: d?.text ?? '',
      others: d?.projectIds.filter(id => id !== this.project().id) ?? [],
      taskIds: [...(d?.taskIds ?? [])], hiddenTasks: d?.hiddenTasks,
      successor: d?.supersededBy ?? '', originalSuccessor: d?.supersededBy ?? '' });
  }

  valid(): boolean {
    const d = this.draft();
    return !!d?.title.trim() && !!d.date;
  }

  save(): void {
    const d = this.draft();
    if (!d || !this.valid()) return;
    const body = { title: d.title.trim(), date: d.date, text: d.text.trim(),
      projectIds: [this.project().id, ...d.others], taskIds: d.taskIds };
    this.write(d.id ? this.store.patchDecision(d.id, {
      ...body, ...(d.successor !== d.originalSuccessor ? { supersededBy: d.successor } : {}),
    }) : this.store.addDecision(body));
  }

  review(d: ProjectDecision): void {
    this.write(this.store.patchDecision(d.id, { reviewed: !d.reviewedAt }));
  }
}
