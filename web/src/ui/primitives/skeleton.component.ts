import { Component, Input, ViewEncapsulation } from '@angular/core';

@Component({
  selector: 'ds-skeleton',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  template: `<span class="ds-skel" [style.width]="width" [style.height]="height"></span>`,
  styles: [`
    .ds-skel {
      display: block;
      border-radius: var(--radius-sm);
      background: linear-gradient(
        90deg,
        var(--surface-sunken) 0%,
        var(--border-subtle) 50%,
        var(--surface-sunken) 100%
      );
      background-size: 200% 100%;
      animation: ds-skel-shimmer 1.6s linear infinite;
    }
    @keyframes ds-skel-shimmer {
      0%   { background-position: 200% 0; }
      100% { background-position: -200% 0; }
    }
  `]
})
export class SkeletonComponent {
  @Input() width: string = '100%';
  @Input() height: string = '1rem';
}
