import { ChangeDetectionStrategy, Component, computed, input, model } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from './icon.component';

export interface DsAccessOption {
  value: string;
  icon: string;
  /** i18n keys. */
  labelKey: string;
  hintKey: string;
  /** A closed choice carries the access colour. */
  closed?: boolean;
}

let nextId = 0;

/**
 * <ds-access-block> — the one way to say who sees something. Its own block, set
 * apart from the fields around it, because who sees a thing is a different kind
 * of decision from what the thing is. For whoever may change it, a radio group;
 * for anyone else `[readonly]`, the same block with the current choice in words.
 *
 *   <ds-access-block [options]="options()" [(value)]="access" [readonly]="!mayChange" />
 *
 * The options say what this object allows; see shared/access.ts. The line under
 * them says what the current choice means, so the block needs no field help.
 */
@Component({
  selector: 'ds-access-block',
  standalone: true,
  imports: [TranslateModule, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="ds-ab" [attr.aria-labelledby]="showHeading() ? headingId : null"
             [attr.aria-label]="showHeading() ? null : ('access.heading' | translate)">
      @if (showHeading()) {
        <div class="ds-ab__head" [id]="headingId">
          <ds-icon name="visibility" [size]="16" />
          <span>{{ 'access.heading' | translate }}</span>
        </div>
      }
      @if (readonly()) {
        @if (current(); as o) {
          <div class="ds-ab__opt ds-ab__opt--static" [class.ds-ab__opt--closed]="o.closed">
            <ds-icon [name]="o.icon" [size]="18" />
            <span class="ds-ab__label">{{ o.labelKey | translate }}</span>
          </div>
        }
      } @else {
        <div class="ds-ab__opts" role="radiogroup" [attr.aria-labelledby]="showHeading() ? headingId : null"
             [attr.aria-label]="showHeading() ? null : ('access.heading' | translate)">
          @for (o of options(); track o.value) {
            <label class="ds-ab__opt" [class.ds-ab__opt--on]="o.value === value()"
                   [class.ds-ab__opt--closed]="o.closed && o.value === value()">
              <input type="radio" class="ds-ab__radio" [name]="headingId"
                     [checked]="o.value === value()" [disabled]="disabled()"
                     (change)="value.set(o.value)" />
              <ds-icon [name]="o.icon" [size]="18" />
              <span class="ds-ab__label">{{ o.labelKey | translate }}</span>
            </label>
          }
        </div>
      }
      <!-- What the current choice means, in one place: the options stay one line. -->
      @if (current(); as o) {
        <p class="ds-ab__meaning">{{ o.hintKey | translate }}</p>
      }
      @if (noteKey()) {
        <p class="ds-ab__note">{{ noteKey() | translate }}</p>
      }
      <!-- Who that actually is, when the host can say. -->
      <ng-content />
    </section>
  `,
  styles: [`
    :host { display: block; min-width: 0; }
    .ds-ab {
      display: flex; flex-direction: column; gap: 0.625rem;
      padding: 0.75rem;
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
    }
    .ds-ab__head {
      display: flex; align-items: center; gap: 0.375rem;
      font-size: 0.8125rem; font-weight: 600; color: var(--text-primary);
    }
    /* One column on every width: the options are steps from narrow to wide, and
       a grid loses that order. */
    .ds-ab__opts { display: flex; flex-direction: column; gap: 0.5rem; }
    .ds-ab__opt {
      position: relative;
      display: flex; align-items: center; gap: 0.5rem;
      min-height: 40px; padding: 0 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      color: var(--text-secondary);
      cursor: pointer;
      transition: border-color var(--motion-base), background var(--motion-base);
    }
    .ds-ab__opt:hover { border-color: var(--border-strong); }
    .ds-ab__opt:has(.ds-ab__radio:focus-visible) { outline: 2px solid var(--accent); outline-offset: 1px; }
    .ds-ab__opt--on { border-color: var(--accent); color: var(--accent); box-shadow: inset 0 0 0 1px var(--accent); }
    .ds-ab__opt--closed {
      background: var(--access-restricted-bg);
      border-color: var(--access-restricted-border);
      color: var(--access-restricted-fg);
      box-shadow: none;
    }
    .ds-ab__opt--static { cursor: default; }
    .ds-ab__opt--static:hover { border-color: var(--border-subtle); }
    .ds-ab__opt--static.ds-ab__opt--closed:hover { border-color: var(--access-restricted-border); }
    /* Stays in the tab order and keeps arrow-key movement; the row is the visual. */
    .ds-ab__radio { position: absolute; opacity: 0; width: 1px; height: 1px; }
    .ds-ab__label { font-size: 0.875rem; font-weight: 500; color: var(--text-primary); }
    .ds-ab__opt--closed .ds-ab__label { color: inherit; }
    .ds-ab__meaning { margin: 0; font-size: 0.75rem; line-height: 1.35; color: var(--text-secondary); }
    .ds-ab__note { margin: 0; font-size: 0.75rem; color: var(--text-muted); }
  `],
})
export class AccessBlockComponent {
  readonly options = input.required<DsAccessOption[]>();
  readonly value = model<string>('');
  readonly readonly = input(false);
  readonly disabled = input(false);
  /** Off where the block sits under a caption that already names it. */
  readonly showHeading = input(true);
  /** i18n key of a line under the options: why they are what they are. */
  readonly noteKey = input('');

  protected readonly headingId = `ds-ab-${nextId++}`;
  protected readonly current = computed(() => this.options().find((o) => o.value === this.value()));
}
