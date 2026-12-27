import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from '../../../ui/primitives/icon.component';
import { FindingCounts } from '../../state/reviews.store';
import { REVIEW_MARK_ICON } from '../../shared/review';

/** A report's findings counted by severity: one pill per severity it has. */
@Component({
  selector: 'op-review-counts',
  imports: [TranslateModule, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (pills().length === 0) {
      <span class="rc__none">{{ 'review.noFindings' | translate }}</span>
    } @else {
      <span class="rc">
        @for (p of pills(); track p.key) {
          <span [class]="'rc__pill ds-tabular rc__pill--' + p.key"
                [attr.title]="('review.severity.' + p.key) | translate"
                [attr.aria-label]="(('review.severity.' + p.key) | translate) + ': ' + p.count">
            <ds-icon [name]="p.icon" [size]="14" />{{ p.count }}
          </span>
        }
      </span>
    }
  `,
  styles: [`
    .rc { display: inline-flex; flex-wrap: wrap; gap: 0.375rem; }
    .rc__pill {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.125rem 0.5rem; border-radius: var(--radius-pill);
      font-family: var(--font-compact); font-size: 0.75rem; font-weight: 500;
      background: var(--surface-sunken); color: var(--text-secondary);
    }
    .rc__pill--bug { background: var(--review-bug-bg); color: var(--review-bug-fg); }
    .rc__pill--risk { background: var(--review-risk-bg); color: var(--review-risk-fg); }
    .rc__pill--quality { background: var(--review-quality-bg); color: var(--review-quality-fg); }
    .rc__none { font-size: 0.8125rem; color: var(--text-muted); }
  `],
})
export class ReviewCountsComponent {
  readonly counts = input.required<FindingCounts>();

  protected readonly pills = computed(() => {
    const c = this.counts();
    return [
      { key: 'bug', icon: REVIEW_MARK_ICON.bug, count: c.bug },
      { key: 'risk', icon: REVIEW_MARK_ICON.risk, count: c.risk },
      { key: 'quality', icon: REVIEW_MARK_ICON.quality, count: c.quality },
      { key: 'other', icon: 'label', count: c.other },
    ].filter((p) => p.count > 0);
  });
}
