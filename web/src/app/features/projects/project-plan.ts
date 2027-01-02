import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, input, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Project } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';
import { TasksStore } from '../../state/tasks.store';
import { ReadState } from './plan-block';
import { ProjectDecisions } from './project-decisions';
import { OPENS_IN_PANEL } from './project-link';
import { ProjectMilestones } from './project-milestones';
import { ProjectRelations } from './project-relations';

@Component({
  selector: 'op-project-plan',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ProjectMilestones, ProjectRelations, ProjectDecisions],
  styles: [`:host { display: grid; gap: 1rem; min-width: 0; }`],
  template: `
    <op-project-milestones [project]="current()" [editable]="editable()" />
    <op-project-relations [project]="current()" [editable]="editable()" [state]="state()" (retry)="load()" />
    <op-project-decisions [project]="current()" [editable]="editable()" [state]="state()" (retry)="load()" />
  `,
})
export class ProjectPlan implements OnInit {
  readonly project = input.required<Project>();
  readonly editable = input.required<boolean>();
  private readonly store = inject(ProjectsStore);
  private readonly tasks = inject(TasksStore);
  private readonly destroyRef = inject(DestroyRef);
  private readonly inPanel = inject(OPENS_IN_PANEL, { optional: true });
  readonly state = signal<ReadState>('loading');
  readonly current = computed(() => this.store.map()?.projects.find(p => p.id === this.project().id)
    ?? this.store.byId(this.project().id) ?? this.project());
  readonly milestones = viewChild.required(ProjectMilestones);
  readonly relations = viewChild.required(ProjectRelations);
  readonly decisions = viewChild.required(ProjectDecisions);

  dirty(): boolean {
    return this.milestones().dirty() || this.relations().dirty() || this.decisions().dirty();
  }

  busy(): boolean {
    return this.milestones().busy() || this.relations().busy() || this.decisions().busy();
  }

  ngOnInit(): void {
    this.store.removed$.pipe(takeUntilDestroyed(this.destroyRef)).subscribe(id => {
      const link = this.relations().draft();
      if (link && (link.from === id || link.to === id)) this.relations().draft.set(null);
      const decision = this.decisions().draft();
      if (decision && (decision.others.includes(id) ||
          this.store.map()?.decisions.some(d => d.id === decision.id && d.projectIds.includes(id)))) {
        this.decisions().draft.set(null);
      }
    });
    // In a panel over the map the map is already here, and events keep it fresh.
    if (this.inPanel && this.store.map()) this.state.set('ready'); else this.load();
    // The linked tasks are named from the list. Without it they show their references.
    if (!this.tasks.tasks().length && !this.tasks.loading()) this.tasks.load().subscribe({ error: () => undefined });
  }

  load(): void {
    this.state.set('loading');
    this.store.loadMap().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.state.set('ready'),
      error: () => this.state.set('failed'),
    });
  }
}
