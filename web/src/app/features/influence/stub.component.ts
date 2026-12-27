import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule } from '@ngx-translate/core';

import { InfluenceHeadComponent } from './head.component';

/**
 * Marketing · a view the pult has and we do not, yet.
 *
 * The tab row is copied from the pult exactly — order and names included —
 * so the screens behind it have to answer before they are built. Appearance
 * comes first and the content follows, which is the decision on record; a
 * stub that says what belongs here and which task brings it is the honest
 * shape of that. A tab that does nothing when clicked is not.
 *
 * Everything it shows comes from the route's data, so adding a view to the
 * row costs one route entry and no code.
 */
@Component({
  selector: 'op-influence-stub',
  standalone: true,
  imports: [TranslateModule, InfluenceHeadComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="inf-band">
      <op-inf-head [mark]="mark()" [icon]="icon()" [label]="label()" />
      <div class="inf-block">
        <p class="st__line">{{ 'influence.stub.soon' | translate }}</p>
        @if (task(); as t) {
          <p class="st__line">{{ 'influence.stub.task' | translate: { task: t } }}</p>
        } @else {
          <p class="st__line">{{ 'influence.stub.noTask' | translate }}</p>
        }
      </div>
    </section>
  `,
  styles: [`
    .st__line { margin: 0; }
  `]
})
export class InfluenceStubComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly data = toSignal(this.route.data, { initialValue: this.route.snapshot.data });

  protected readonly mark = computed(() => String(this.data()['mark'] ?? ''));
  /** One of the pult's own icons, where the view exists there. */
  protected readonly icon = computed(() => String(this.data()['icon'] ?? ''));
  protected readonly label = computed(() => String(this.data()['label'] ?? ''));
  /** The OpsCore task that brings this view, when one exists. */
  protected readonly task = computed(() => (this.data()['task'] as string | undefined) || '');
}
