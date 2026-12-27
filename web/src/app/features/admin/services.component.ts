import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { catchError, forkJoin, of } from 'rxjs';

import { ServiceAccessStore, ServiceEvent, ServiceRow, ServiceSetup } from '../../state/service-access.store';
import {
  ButtonComponent, EyebrowComponent, IconComponent, SectionComponent, StatusDotComponent, ToastService,
} from '../../../ui';
import { ServiceLogComponent } from './service-log.component';

/**
 * Access to services: the company's own services that sign people in through
 * OpsCore (OpenID Connect), how many people hold each, and the journal of
 * grants and sign-ins across them. A service is opened on its own card.
 */
@Component({
  selector: 'op-admin-services',
  imports: [
    DatePipe, RouterLink, TranslateModule,
    ButtonComponent, EyebrowComponent, IconComponent, SectionComponent, StatusDotComponent, ServiceLogComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sv">
      <header class="sv__head">
        <div>
          <ds-eyebrow class="ds-hide-phone" domain="admin" scope="org" />
          <h1 class="ds-h1 sv__title">{{ 'adminServices.title' | translate }}</h1>
        </div>
        <ds-button class="ds-hide-phone" variant="primary" size="sm" routerLink="/admin/services/new">
          <ds-icon ds-button-leading name="add" [size]="18" />
          {{ 'adminServices.new' | translate }}
        </ds-button>
      </header>
      <p class="sv__note ds-hide-phone">{{ 'adminServices.intro' | translate }}</p>
      @if (setup(); as s) {
        @if (!s.ready) {
          <p class="sv__warn">
            <ds-status-dot state="warn" />
            {{ 'adminServices.notReady' | translate }}
          </p>
        }
      }

      <ds-section [heading]="'adminServices.listTitle' | translate">
        @if (services().length === 0) {
          <p class="sv__muted">{{ (loading() ? 'common.loading' : 'adminServices.empty') | translate }}</p>
        } @else {
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th scope="col">{{ 'adminServices.cols.service' | translate }}</th>
                  <th scope="col" class="ds-hide-phone">{{ 'adminServices.cols.roles' | translate }}</th>
                  <th scope="col" class="ds-table__num">{{ 'adminServices.cols.people' | translate }}</th>
                  <th scope="col">{{ 'adminServices.cols.state' | translate }}</th>
                  <th scope="col" class="ds-hide-phone">{{ 'adminServices.cols.secret' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (s of services(); track s.id) {
                  <tr>
                    <td>
                      <a class="sv__link" [routerLink]="['/admin/services', s.id]">{{ s.name }}</a>
                      <span class="ds-table__sub ds-mono">{{ s.id }}</span>
                    </td>
                    <td class="ds-hide-phone">
                      @for (r of s.roles; track r.code; let last = $last) {
                        <span class="ds-mono">{{ r.code }}</span>@if (!last) {, }
                      }
                    </td>
                    <td class="ds-table__num ds-tabular">{{ s.people }}</td>
                    <td>
                      <span class="sv__state">
                        <ds-status-dot [state]="s.active ? 'ok' : 'off'" />
                        {{ (s.active ? 'adminServices.active' : 'adminServices.inactive') | translate }}
                      </span>
                    </td>
                    <td class="ds-hide-phone ds-tabular sv__nowrap">{{ s.secretRotatedAt | date: 'dd.MM.yyyy' }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      </ds-section>

      <ds-section [heading]="'adminServices.logTitle' | translate">
        <op-service-log [events]="events()" [names]="names()" />
      </ds-section>
    </div>
  `,
  styles: [`
    .sv { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1280px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .sv { padding: 2rem; } }
    .sv__head { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
    @media (min-width: 768px) { .sv__head { align-items: flex-end; } }
    .sv__title { margin: 0.125rem 0 0; }
    .sv__note { margin: 0; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
    .sv__warn { margin: 0; display: flex; align-items: center; gap: 0.5rem; color: var(--text-secondary); }
    .sv__muted { margin: 0; color: var(--text-muted); }
    .sv__state { display: inline-flex; align-items: center; gap: 0.375rem; }
    .sv__link { color: var(--accent); text-decoration: none; font-weight: 500; }
    .sv__link:hover { text-decoration: underline; }
    .sv__nowrap { white-space: nowrap; }
  `],
})
export class ServicesComponent implements OnInit {
  private readonly store = inject(ServiceAccessStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly loading = signal(false);
  protected readonly services = signal<ServiceRow[]>([]);
  protected readonly setup = signal<ServiceSetup | null>(null);
  protected readonly events = signal<ServiceEvent[]>([]);
  protected readonly names = computed(() => new Map(this.services().map((s) => [s.id, s.name])));

  ngOnInit(): void {
    this.loading.set(true);
    forkJoin({
      list: this.store.list(),
      events: this.store.log({ limit: 50 }).pipe(catchError(() => of([] as ServiceEvent[]))),
    }).subscribe({
      next: ({ list, events }) => {
        this.services.set(list.services);
        this.setup.set(list.setup);
        this.events.set(events);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.toast.danger(this.translate.instant('adminServices.loadFailed'));
      },
    });
  }
}
