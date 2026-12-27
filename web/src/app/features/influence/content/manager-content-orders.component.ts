import { Component, inject } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { ContentOrdersComponent } from './content-orders.component';
import { ContentStore } from '../../../state/influence-content/content.store';

/** Manager taskbook → content orders. Both entry points edit the Instagram list. */
@Component({
  selector: 'op-manager-content-orders', providers: [ContentStore], imports: [ContentOrdersComponent, TranslateModule],
  template: `
    @if(s.error()){<p role="alert">{{ 'influence.content.failed' | translate }}
      <button class="inf-opt" (click)="s.load()">{{ 'influence.content.retry' | translate }}</button></p>}
    <op-content-orders titleKey="managerOrders"/>`
})
export class ManagerContentOrdersComponent { readonly s = inject(ContentStore); }
