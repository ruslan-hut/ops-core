import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { ProjectMap } from '../../shared/models';
import { LiveDatePipe } from '../../core/i18n/date.pipe';

interface Conflict {
  kind: 'milestone_order' | 'milestone_late_task' | 'retiring_work' | 'plan_gap' | 'decision_not_reviewed' | 'overload';
  severity: 'high' | 'medium' | 'low';
  projectIds: string[];
  relationId?: string;
  milestoneIds?: string[];
  decisionId?: string;
  taskIds?: string[];
  person?: string;
  weekStart?: string;
  count?: number;
  missing?: string[];
}

export interface ProjectConflicts {
  items: Conflict[];
  generatedAt: string;
}

const rank = { high: 0, medium: 1, low: 2 };

@Component({
  selector: 'op-map-conflicts',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, TranslateModule, LiveDatePipe],
  template: `
    @if (items().length) {
      <h2 class="ds-h3">{{ 'projects.map.attention' | translate }}</h2>
      @for (c of items(); track c) {
        <article>
          <strong [class.high]="c.severity === 'high'">{{ ('projects.map.' + c.severity) | translate }}</strong>
          {{ ('projects.map.' + (c.kind === 'milestone_late_task' && !c.taskIds?.length ? 'overdue' : c.kind))
              | translate: { person: c.person, count: c.count, week: (c.weekStart | date) } }}
          @for (key of c.missing; track key) { <span>{{ ('projects.map.missing.' + key) | translate }}</span> }
          @for (id of c.projectIds; track id) {
            <a [routerLink]="['/projects', id]">{{ names().get(id) || id }}</a>
          }
          @for (id of c.milestoneIds; track id) { <span>{{ milestones().get(id) || id }}</span> }
          @for (id of c.taskIds; track id) {
            <a routerLink="/work/list" [queryParams]="{ open: id }">{{ id }}</a>
          }
          @if (c.decisionId && decisions().get(c.decisionId); as d) {
            <details><summary>{{ d.title }}</summary>{{ d.text }}</details>
          }
        </article>
      }
    }
  `,
  styles: [`
    article { padding-block: .5rem; overflow-wrap: anywhere; }
    a, span { margin-inline-start: .5rem; }
    a { text-decoration: underline; }
    summary { cursor: pointer; }
    .high { color: var(--status-blocked-fg); }
  `],
})
export class MapConflictsComponent {
  readonly response = input.required<ProjectConflicts>();
  readonly map = input.required<ProjectMap>();
  protected readonly items = computed(() => [...this.response().items].sort((a, b) => rank[a.severity] - rank[b.severity]));
  protected readonly names = computed(() => new Map(this.map().projects.map(p => [p.id, p.name])));
  protected readonly milestones = computed(() => new Map(this.map().projects.flatMap(p =>
    (p.milestones ?? []).map(m => [m.id, m.title] as const))));
  protected readonly decisions = computed(() => new Map(this.map().decisions.map(d => [d.id, d])));
}
