import { Component, OnInit, inject } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { taskPanelUrlState } from '../../core/task-panel-url';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TimeReportComponent } from '../time-report/time-report.component';

import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { MyTeamComponent } from './my-team.component';
import { OrgChartComponent } from './org-chart.component';
import { UsersStore } from '../../state/users.store';

/**
 * The management view of people.
 *
 * It used to stack three unrelated sources on one page: a hand-typed
 * `team_members` contact directory, an org chart built from the legacy
 * `managerEmail` field, and a card grid of the caller's tree-derived team with
 * no task information. Two of those were wrong axes — the directory drifted
 * from the 1C roster the moment anyone joined or left, and `managerEmail` is
 * not what authority derives from.
 *
 * What remains is the tree: who reports to the caller and what they are
 * carrying, above the structural chart.
 */
@Component({
  selector: 'op-team',
  standalone: true,
  imports: [TranslateModule, EyebrowComponent, MyTeamComponent, OrgChartComponent, TimeReportComponent, TaskPanelComponent],
  template: `
    <div class="team">
      <header class="team__head">
        <div>
          <ds-eyebrow domain="manage" scope="team" />
          <h1 class="ds-h1 team__title">{{ 'team.title' | translate }}</h1>
        </div>
      </header>

      <op-my-team />

      <op-time-report mode="team" />

      <op-org-chart />
    </div>

    @if (panel.openTaskId(); as id) {
      <op-task-panel [taskId]="id" (close)="panel.close()" />
    }
  `,
  styles: [`
    .team { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.25rem; max-width: 1100px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .team { padding: 2rem; } }
    .team__head { display: flex; align-items: flex-end; justify-content: space-between; gap: 1rem; }
    .team__title { margin: 0.125rem 0 0; }
  `]
})
export class TeamComponent implements OnInit {
  private readonly users = inject(UsersStore);
  /** A task opened from the time report's drill-down (?open=). */
  protected readonly panel = taskPanelUrlState();

  ngOnInit(): void {
    // The org chart renders from the user directory; My Team loads its own
    // data. Non-fatal either way.
    this.users.load().subscribe({ error: () => {} });
  }
}
