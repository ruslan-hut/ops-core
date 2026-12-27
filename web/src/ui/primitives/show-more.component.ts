import { ChangeDetectionStrategy, Component, ViewEncapsulation, input, model } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { ButtonComponent } from './button.component';
import { IconComponent } from './icon.component';

/** PREVIEW_ROWS is how many rows a long list shows before "Show all". */
export const PREVIEW_ROWS = 10;

/**
 * "Show all (N)" / "Show less" toggle under a long list, so sections further
 * down a page stay reachable without scrolling past every row. Renders
 * nothing when the list already fits. Pair with the `preview` pipe:
 *
 *   @for (r of rows | preview: open(); track r.id) { ... }
 *   <ds-show-more [total]="rows.length" [(expanded)]="open" />
 */
@Component({
  selector: 'ds-show-more',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, ButtonComponent, IconComponent],
  template: `
    @if (total() > limit()) {
      <ds-button variant="ghost" size="sm" class="ds-show-more" (click)="expanded.set(!expanded())">
        <ds-icon ds-button-leading [name]="expanded() ? 'expand_less' : 'expand_more'" [size]="18" />
        {{ expanded()
          ? ('common.showLess' | translate)
          : ('common.showAll' | translate:{ count: total() }) }}
      </ds-button>
    }
  `,
  styles: [`
    .ds-show-more { display: inline-block; margin: 0.5rem 0 0; }
  `]
})
export class ShowMoreComponent {
  readonly total = input.required<number>();
  readonly limit = input(PREVIEW_ROWS);
  readonly expanded = model(false);
}
