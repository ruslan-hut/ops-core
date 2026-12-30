import { Component, OnInit, inject } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { taskPanelUrlState } from '../../core/task-panel-url';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TimeReportComponent } from '../time-report/time-report.component';

import { PageComponent } from '../../../ui/primitives/page.component';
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
  imports: [TranslateModule, PageComponent, MyTeamComponent, OrgChartComponent, TimeReportComponent, TaskPanelComponent],
  template: `
    <ds-page [heading]="'team.title' | translate">
      <op-my-team />

      <op-time-report mode="team" />

      <op-org-chart />
    </ds-page>

    @if (panel.openTaskId(); as id) {
      <op-task-panel [taskId]="id" (close)="panel.close()" />
    }
  `,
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
