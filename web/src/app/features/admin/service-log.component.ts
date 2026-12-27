import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { ServiceEvent } from '../../state/service-access.store';
import { IconComponent, StatusDotComponent } from '../../../ui';

/** The service-access journal as a table: when, who, which service, what
 *  happened. `names` maps a client_id to the service's name; with
 *  `hideService` the column is dropped (on a service's own card). */
@Component({
  selector: 'op-service-log',
  imports: [DatePipe, TranslateModule, IconComponent, StatusDotComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (events().length === 0) {
      <p class="sl__muted">{{ 'adminServices.logEmpty' | translate }}</p>
    } @else {
      <div class="ds-table-wrap">
        <table class="ds-table">
          <thead>
            <tr>
              <th scope="col">{{ 'adminServices.logCols.at' | translate }}</th>
              <th scope="col">{{ 'adminServices.logCols.person' | translate }}</th>
              @if (!hideService()) {
                <th scope="col">{{ 'adminServices.logCols.service' | translate }}</th>
              }
              <th scope="col">{{ 'adminServices.logCols.event' | translate }}</th>
              <th scope="col" class="ds-hide-phone">{{ 'adminServices.logCols.by' | translate }}</th>
            </tr>
          </thead>
          <tbody>
            @for (e of events(); track e.id) {
              <tr>
                <td class="ds-tabular sl__nowrap">{{ e.at | date: 'dd.MM.yy HH:mm' }}</td>
                <td>{{ e.userName || e.userId }}</td>
                @if (!hideService()) {
                  <td>{{ names().get(e.clientId) || e.clientId }}</td>
                }
                <td>
                  @if (e.kind === 'login') {
                    <span class="sl__state">
                      <ds-status-dot [state]="e.result === 'ok' ? 'ok' : 'warn'" />
                      {{ 'adminServices.login.' + (e.result ?? 'ok') | translate }}
                    </span>
                  } @else {
                    {{ 'adminServices.kind.' + e.kind | translate }}
                    @if (e.kind === 'role_change') {
                      <span class="ds-mono sl__change">{{ e.prevRole }} <ds-icon name="arrow_forward" [size]="12" /> {{ e.role }}</span>
                    } @else {
                      <span class="ds-mono">{{ e.role || e.prevRole }}</span>
                    }
                  }
                </td>
                <td class="ds-hide-phone">{{ e.actorName }}</td>
              </tr>
            }
          </tbody>
        </table>
      </div>
    }
  `,
  styles: [`
    .sl__muted { margin: 0; color: var(--text-muted); }
    .sl__state { display: inline-flex; align-items: center; gap: 0.375rem; }
    .sl__nowrap { white-space: nowrap; }
    .sl__change { display: inline-flex; align-items: center; gap: 0.25rem; }
  `],
})
export class ServiceLogComponent {
  readonly events = input.required<ServiceEvent[]>();
  readonly names = input<ReadonlyMap<string, string>>(new Map());
  readonly hideService = input(false);
}
