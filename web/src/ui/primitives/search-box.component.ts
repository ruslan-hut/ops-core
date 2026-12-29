import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from './icon.component';

/**
 * <ds-search-box> — the toolbar search field of a list page (users, projects,
 * templates). One look and one behaviour everywhere: a magnifier, the typed
 * text two-way bound through `[(value)]`, and a clear button once there is
 * something to clear. Matching itself is the caller's, through the shared
 * rule in `ui/search.ts` (`matchesQuery`), so every list finds by the same
 * words a picker would.
 *
 *   <ds-search-box [(value)]="query" [placeholder]="'projects.search' | translate" />
 */
@Component({
  selector: 'ds-search-box',
  standalone: true,
  imports: [TranslateModule, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'ds-search-box' },
  template: `
    <label class="ds-sb" [class.ds-sb--toolbar]="size() === 'toolbar'">
      <ds-icon name="search" [size]="16" />
      <input type="search" class="ds-sb__input"
             [value]="value()" (input)="value.set($any($event.target).value)"
             (keydown.escape)="onEscape($event)"
             [placeholder]="placeholder()"
             [attr.aria-label]="placeholder()"
             autocomplete="off" spellcheck="false" />
      @if (value()) {
        <button type="button" class="ds-sb__clear" (click)="value.set('')"
                [attr.aria-label]="'common.clear' | translate">
          <ds-icon name="close" [size]="16" />
        </button>
      }
    </label>
  `,
  styles: [`
    :host { display: block; min-width: 0; }
    .ds-sb {
      display: flex; align-items: center; gap: 0.375rem;
      height: 40px; padding: 0 0.25rem 0 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-muted);
      transition: border-color var(--motion-fast) var(--motion-ease), box-shadow var(--motion-fast) var(--motion-ease);
    }
    .ds-sb:focus-within { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .ds-sb__input {
      flex: 1; min-width: 0; height: 100%;
      border: none; outline: none; background: transparent;
      color: var(--text-primary); font: inherit; font-size: 0.875rem;
    }
    .ds-sb__input::-webkit-search-cancel-button { display: none; }
    .ds-sb__clear {
      flex: none; display: inline-flex; align-items: center; justify-content: center;
      width: 32px; height: 32px; border: none; border-radius: var(--radius-sm);
      background: transparent; color: var(--text-muted); cursor: pointer;
    }
    .ds-sb__clear:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .ds-sb__clear:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    @media (min-width: 768px) {
      .ds-sb { height: 36px; }
      .ds-sb--toolbar { height: 32px; }
      .ds-sb--toolbar .ds-sb__clear { width: 28px; height: 28px; }
    }
  `],
})
export class SearchBoxComponent {
  readonly value = model('');
  readonly placeholder = input('');
  /** `toolbar`: 32px from 768px, the height of the toolbar's buttons. */
  readonly size = input<'md' | 'toolbar'>('md');

  /** Esc clears the box first; with nothing to clear it bubbles, so the
   *  sheet or dialog around the search still closes. */
  protected onEscape(e: Event): void {
    if (!this.value()) return;
    e.stopPropagation();
    this.value.set('');
  }
}
