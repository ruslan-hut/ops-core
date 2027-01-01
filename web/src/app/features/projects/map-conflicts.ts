import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { ChipComponent } from '../../../ui';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { ProjectConflicts, ProjectMap } from '../../shared/models';
import { shortTaskRef, taskRefPath } from '../../shared/task-ref';
import { TasksStore } from '../../state/tasks.store';

const levels = ['high', 'medium', 'low'] as const;

/** What the project map found wrong, closed until the reader opens it: the
 *  counts are the news, the list can be longer than the map itself. */
@Component({
  selector: 'op-map-conflicts',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, TranslateModule, LiveDatePipe, ChipComponent],
  template: `
    @if (items().length) {
      <details>
        <summary>
          <h2>{{ 'projects.map.attention' | translate }}</h2>
          @for (level of counts(); track level.severity) {
            <ds-chip variant="priority" [token]="level.severity" size="md">
              {{ ('projects.map.' + level.severity) | translate }}: {{ level.count }}
            </ds-chip>
          }
        </summary>
        <ul>
          @for (c of items(); track $index) {
            <li>
              <ds-chip variant="priority" [token]="c.severity">{{ ('projects.map.' + c.severity) | translate }}</ds-chip>
              <div>
                <p>
                  {{ ('projects.map.' + (c.kind === 'milestone_late_task' && !c.taskIds?.length ? 'overdue' : c.kind))
                      | translate: { person: people().get(c.person ?? '') || c.person, count: c.count, week: (c.weekStart | date:'d MMM y') } }}
                  @for (key of c.missing; track key) { {{ ('projects.map.missing.' + key) | translate }}{{ $last ? '.' : ',' }} }
                </p>
                @if (c.decisionId && decisions().get(c.decisionId); as title) { <p>{{ title }}</p> }
                @for (id of c.projectIds; track id; let i = $index) {
                  <p>
                    <a [routerLink]="['/projects', id]">{{ names().get(id) || id }}</a>
                    @if (milestones().get(c.milestoneIds?.[i] ?? ''); as m) {
                      <span>{{ m.title }}, {{ m.date.slice(0, 10) | date:'d MMM y' }}</span>
                    }
                  </p>
                }
                @if (c.kind !== 'overload') {
                  @for (id of c.taskIds; track id) {
                    <p><a [routerLink]="taskPath(id)">{{ tasks.byId(id)?.title || shortRef(id) }}</a></p>
                  }
                }
              </div>
            </li>
          }
        </ul>
      </details>
    }
  `,
  styles: [`
    :host { display: block; overflow-wrap: anywhere; }
    details { background: var(--surface-raised); }
    summary { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; min-height: 44px; padding: .5rem .75rem; cursor: pointer; }
    summary::before { content: ''; width: .5rem; height: .5rem; margin-inline: .25rem; border: solid var(--text-secondary);
      border-width: 0 2px 2px 0; rotate: -45deg; }
    details[open] > summary::before { rotate: 45deg; }
    summary::-webkit-details-marker { display: none; }
    summary:hover { background: var(--surface-sunken); }
    h2 { font-family: var(--font-display); font-weight: 600; }
    li { display: grid; grid-template-columns: minmax(0, 1fr); gap: .25rem .75rem; padding: .75rem;
      border-top: 1px solid var(--border-subtle); }
    p { max-width: 48rem; }
    a { display: inline-block; padding-block: .25rem; color: var(--accent-soft-fg); text-decoration: underline; text-underline-offset: .15em; }
    p > span { display: block; color: var(--text-secondary); }
    @media (min-width: 768px) {
      li { grid-template-columns: 4.5rem minmax(0, 1fr); padding-block: .5rem; }
      p > span { display: inline; margin-inline-start: .5rem; }
    }
  `],
})
export class MapConflictsComponent {
  protected readonly tasks = inject(TasksStore);
  readonly response = input.required<ProjectConflicts>();
  readonly map = input.required<ProjectMap>();
  /** The projects left by the filters, null when nothing is filtered. */
  readonly only = input<ReadonlySet<string> | null>(null);

  protected readonly items = computed(() => {
    const only = this.only();
    return this.response().items
      .filter(c => !only || c.projectIds.some(id => only.has(id)))
      .sort((a, b) => levels.indexOf(a.severity) - levels.indexOf(b.severity));
  });
  protected readonly counts = computed(() => levels
    .map(severity => ({ severity, count: this.items().filter(c => c.severity === severity).length }))
    .filter(level => level.count));
  protected readonly names = computed(() => new Map(this.map().projects.map(p => [p.id, p.name])));
  protected readonly milestones = computed(() => new Map(this.map().projects.flatMap(p =>
    (p.milestones ?? []).map(m => [m.id, m] as const))));
  protected readonly decisions = computed(() => new Map(this.map().decisions.map(d => [d.id, d.title])));
  protected readonly people = computed(() => new Map(this.map().projects.flatMap(p =>
    [...(p.responsible ?? []), ...(p.participants ?? [])].map(person => [person.email?.toLowerCase() ?? '', person.name] as const))));
  protected readonly taskPath = taskRefPath;
  protected readonly shortRef = shortTaskRef;
}
