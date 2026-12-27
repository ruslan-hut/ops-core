import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { IconComponent } from '../../../ui/primitives/icon.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { ToastService } from '../../../ui/primitives/toast.service';
import { copyText } from '../../shared/clipboard';

/** A wiki reader's title with a copy-link button that shows on hover. */
@Component({
  selector: 'op-wiki-title',
  imports: [TranslateModule, IconComponent, TooltipDirective],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <h1 class="ds-h1 wt">
      <span>{{ title() }}</span>
      <button type="button" class="wt__copy"
              [attr.aria-label]="'materials.copyLink' | translate"
              [dsTooltip]="'materials.copyLink' | translate"
              (click)="copy()">
        <ds-icon name="link" [size]="20" />
      </button>
    </h1>
  `,
  styles: [`
    .wt { margin: 0.25rem 0 0; }
    .wt__copy {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 2rem;
      height: 2rem;
      margin-left: 0.25rem;
      vertical-align: middle;
      border: 0;
      border-radius: var(--radius-md);
      background: transparent;
      color: var(--text-muted);
      cursor: pointer;
      opacity: 0;
      transition: opacity var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .wt:hover .wt__copy,
    .wt__copy:focus-visible { opacity: 1; }
    .wt__copy:hover { color: var(--accent); background: var(--surface-sunken); }
    @media (hover: none) {
      .wt__copy { opacity: 1; }
    }
  `]
})
export class WikiTitleComponent {
  readonly title = input.required<string>();
  /** Path of the document inside the app, e.g. `/wiki/doc/DC…`. */
  readonly path = input.required<string>();

  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected copy(): void {
    const url = location.origin + this.path();
    copyText(url).then((ok) => ok
      ? this.toast.success(this.translate.instant('materials.linkCopied'))
      : this.toast.danger(this.translate.instant('common.error')));
  }
}
