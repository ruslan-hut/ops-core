import { ChangeDetectionStrategy, Component, ViewEncapsulation, computed, input } from '@angular/core';
import { TPipe } from '../pipes/t.pipe';

/** A logical block of OpsCore — drives the eyebrow hue + label. */
export type DsDomain = 'overview' | 'work' | 'process' | 'budget' | 'marketing' | 'manage' | 'admin';
/** The lens a screen is showing through — personal / team / company-wide. */
export type DsScope = 'personal' | 'team' | 'org';

/**
 * Page eyebrow that announces which workspace (domain) and lens (scope)
 * the current screen belongs to — the small coloured line above an
 * <h1 class="ds-h1">. Replaces the hand-rolled tagline caption so every
 * page reads e.g. "● WORK · PERSONAL".
 *
 *   <ds-eyebrow domain="work" scope="personal" />
 *   <ds-eyebrow domain="manage" />            // no scope line
 *
 * Domain labels resolve via `domain.{key}`, scope via `scope.{key}`.
 */
@Component({
  selector: 'ds-eyebrow',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TPipe],
  template: `
    <span class="ds-eyebrow" [style.--eb-hue]="hue()">
      <span class="ds-eyebrow__dot" aria-hidden="true"></span>
      <span class="ds-eyebrow__domain">{{ (labelKey() ?? 'domain.' + domain()) | t }}</span>
      @if (scope(); as s) {
        <span class="ds-eyebrow__sep" aria-hidden="true">/</span>
        <span class="ds-eyebrow__scope">{{ 'scope.' + s | t }}</span>
      }
    </span>
  `,
  styles: [`
    .ds-eyebrow {
      display: inline-flex;
      align-items: center;
      gap: 0.4375rem;
      font-family: var(--font-compact-narrow);
      font-size: 0.6875rem;
      font-weight: 600;
      letter-spacing: 0.08em;
      text-transform: uppercase;
      line-height: 1;
    }
    .ds-eyebrow__dot {
      width: 7px;
      height: 7px;
      border-radius: 2px;
      background: var(--eb-hue, var(--accent));
      flex-shrink: 0;
    }
    .ds-eyebrow__domain { color: var(--eb-hue, var(--accent)); }
    .ds-eyebrow__sep,
    .ds-eyebrow__scope { color: var(--text-muted); }
  `]
})
export class EyebrowComponent {
  readonly domain = input.required<DsDomain>();
  readonly scope = input<DsScope | undefined>(undefined);
  /** Override the domain label with a more specific i18n key (e.g.
   *  "analytics.eyebrow" → "Executive view") while keeping the hue + dot. */
  readonly labelKey = input<string | undefined>(undefined);

  protected readonly hue = computed(() => `var(--domain-${this.domain()})`);
}
