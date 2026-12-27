import { Component, Input, ViewEncapsulation } from '@angular/core';

/**
 * Editorial section header with optional eyebrow + trailing slot.
 *   <ds-section eyebrow="dashboard.metrics.label" heading="Upcoming deadlines">
 *     <ng-container ds-section-trailing>
 *       <ds-button variant="ghost">View all</ds-button>
 *     </ng-container>
 *   </ds-section>
 */
@Component({
  selector: 'ds-section',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `
    <div class="ds-section">
      <header class="ds-section__head">
        <div>
          @if (eyebrow) { <div class="ds-caption ds-section__eyebrow">{{ eyebrow }}</div> }
          <h2 class="ds-h2 ds-section__heading">{{ heading }}</h2>
        </div>
        <div class="ds-section__trailing">
          <ng-content select="[ds-section-trailing]"></ng-content>
        </div>
      </header>
      <div class="ds-section__body">
        <ng-content></ng-content>
      </div>
    </div>
  `,
  styles: [`
    .ds-section { display: flex; flex-direction: column; gap: 0.75rem; }
    .ds-section__head {
      display: flex;
      align-items: flex-end;
      justify-content: space-between;
      gap: 1rem;
    }
    .ds-section__eyebrow { margin-bottom: 0.125rem; }
    .ds-section__heading { color: var(--text-primary); margin: 0; }
    .ds-section__trailing { display: flex; align-items: center; gap: 0.5rem; }
  `]
})
export class SectionComponent {
  @Input() eyebrow?: string;
  @Input({ required: true }) heading!: string;
}
