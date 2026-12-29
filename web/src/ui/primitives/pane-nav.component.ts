import { ChangeDetectionStrategy, Component, ViewEncapsulation, computed, input, output } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from './icon.component';

/**
 * Previous / next record of the list a docked record was opened from. `ids`
 * are the rows in the order they are shown; a record that is not among them
 * (a filter let it go) has no neighbours.
 */
@Component({
  selector: 'ds-pane-nav',
  imports: [TranslateModule, IconComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'ds-pane-nav' },
  template: `
    <button type="button" class="ds-pane-nav__btn" data-pane-step="prev" [disabled]="!prev()" (click)="go(prev())"
            [title]="'ds.pane.prev' | translate" [attr.aria-label]="'ds.pane.prev' | translate">
      <ds-icon name="keyboard_arrow_up" [size]="20" />
    </button>
    <button type="button" class="ds-pane-nav__btn" data-pane-step="next" [disabled]="!next()" (click)="go(next())"
            [title]="'ds.pane.next' | translate" [attr.aria-label]="'ds.pane.next' | translate">
      <ds-icon name="keyboard_arrow_down" [size]="20" />
    </button>
  `,
  styles: [`
    .ds-pane-nav { display: inline-flex; flex: none; }
    .ds-pane-nav__btn {
      display: inline-flex; align-items: center; justify-content: center; width: 32px; height: 32px;
      background: none; border: none; border-radius: var(--radius-sm); color: var(--text-secondary); cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .ds-pane-nav__btn:hover:not(:disabled) { background: var(--surface-sunken); color: var(--text-primary); }
    .ds-pane-nav__btn:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .ds-pane-nav__btn:disabled { opacity: 0.4; cursor: default; }
  `],
})
export class PaneNavComponent {
  readonly ids = input.required<readonly string[]>();
  readonly current = input.required<string>();
  readonly pick = output<string>();

  private readonly at = computed(() => this.ids().indexOf(this.current()));
  protected readonly prev = computed(() => (this.at() > 0 ? this.ids()[this.at() - 1] : null));
  protected readonly next = computed(() => (this.at() >= 0 ? this.ids()[this.at() + 1] ?? null : null));

  protected go(id: string | null): void {
    if (id) this.pick.emit(id);
  }
}
