import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { catchError, of, switchMap } from 'rxjs';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ServiceAccessStore, UserServiceGrant, roleName } from '../../state/service-access.store';
import { CardComponent, SectionComponent } from '../../../ui';

/** A person's access to services, on their admin card: each service with the
 *  role they have there. Granting and revoking happen on the service's card,
 *  where the roles are. A failed read hides the block. */
@Component({
  selector: 'op-user-services',
  imports: [DatePipe, RouterLink, TranslateModule, CardComponent, SectionComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (grants(); as list) {
      <ds-section [heading]="'adminServices.userSection' | translate">
        <ds-card padding="md">
          @if (list.length === 0) {
            <p class="us__muted">{{ 'adminServices.userNone' | translate }}</p>
          } @else {
            <ul class="us__list">
              @for (g of list; track g.clientId) {
                <li class="us__row">
                  <a class="us__link" [routerLink]="['/admin/services', g.clientId]">{{ g.serviceName || g.clientId }}</a>
                  <span>{{ role(g) }}</span>
                  <span class="us__muted ds-tabular">{{ g.grantedAt | date: 'dd.MM.yyyy' }} · {{ g.grantedByName }}</span>
                </li>
              }
            </ul>
          }
        </ds-card>
      </ds-section>
    }
  `,
  styles: [`
    .us__muted { margin: 0; color: var(--text-muted); font-size: 0.875rem; }
    .us__list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.5rem; }
    .us__row { display: flex; flex-wrap: wrap; gap: 0.25rem 1rem; align-items: baseline; }
    .us__link { color: var(--accent); text-decoration: none; font-weight: 500; }
    .us__link:hover { text-decoration: underline; }
  `],
})
export class UserServicesComponent {
  readonly userId = input.required<string>();

  private readonly store = inject(ServiceAccessStore);
  private readonly translate = inject(TranslateService);
  protected readonly grants = toSignal(
    toObservable(this.userId).pipe(
      switchMap((id) => this.store.userGrants(id).pipe(catchError(() => of(null)))),
    ),
    { initialValue: null },
  );

  protected role(g: UserServiceGrant): string {
    return roleName(g.roles ?? [], g.role, this.translate.currentLang);
  }
}
