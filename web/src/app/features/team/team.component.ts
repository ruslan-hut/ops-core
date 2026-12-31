import { Component } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { taskPanelUrlState } from '../../core/task-panel-url';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TimeReportComponent } from '../time-report/time-report.component';

import { PageComponent } from '../../../ui/primitives/page.component';
import { MyTeamComponent } from './my-team.component';
import { OrgChartComponent } from './org-chart.component';
import { scrollIntoView } from '../../../ui/scroll';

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
      <nav ds-page-views class="team-nav" [attr.aria-label]="'team.title' | translate">
        <button type="button" (click)="jump(people)">{{ 'team.jump.people' | translate }}</button>
        <button type="button" (click)="jump(time)">{{ 'team.jump.time' | translate }}</button>
        <button type="button" (click)="jump(chart)">{{ 'team.jump.chart' | translate }}</button>
      </nav>
      <section #people tabindex="-1"><op-my-team /></section>
      <section #time tabindex="-1"><op-time-report mode="team" /></section>
      <section #chart tabindex="-1"><op-org-chart /></section>
    </ds-page>

    @if (panel.openTaskId(); as id) {
      <op-task-panel [taskId]="id" (close)="panel.close()" />
    }
  `,
  styles: [`
    .team-nav { display: flex; gap: 0.25rem; flex-wrap: wrap; }
    .team-nav button {
      background: transparent; color: var(--accent-soft-fg); border: none; cursor: pointer;
      font: 500 0.875rem var(--font-compact); min-height: 40px;
      padding-inline: 0.625rem; border-radius: var(--radius-md);
    }
    .team-nav button:hover { background: var(--accent-soft); }
    section { scroll-margin-top: calc(var(--page-head, 0px) + 0.75rem); }
  `],
})
export class TeamComponent {
  /** A task opened from the time report's drill-down (?open=). */
  protected readonly panel = taskPanelUrlState();

  protected jump(section: HTMLElement): void {
    section.focus({ preventScroll: true });
    scrollIntoView(section, 'start');
  }
}
