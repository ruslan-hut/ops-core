import { Component, Input } from '@angular/core';

@Component({
  selector: 'ds-progress',
  standalone: true,
  template: `
    <div class="dsp"
         role="progressbar" [attr.aria-label]="ariaLabel || null"
         [attr.aria-valuenow]="value"
         [attr.aria-valuemin]="0"
         [attr.aria-valuemax]="max">
      <div class="dsp__fill" [style.width.%]="pct()"></div>
    </div>
  `,
  styles: [`
    .dsp {
      height: 6px;
      background: var(--surface-sunken);
      border-radius: var(--radius-pill);
      overflow: hidden;
    }
    .dsp__fill {
      height: 100%;
      background: var(--accent);
      border-radius: var(--radius-pill);
      transition: width var(--motion-base) var(--motion-ease);
    }
  `]
})
export class ProgressComponent {
  @Input() ariaLabel?: string;
  @Input() value = 0;
  @Input() max = 100;

  pct(): number {
    if (this.max <= 0) return 0;
    return Math.min(100, Math.max(0, (this.value / this.max) * 100));
  }
}
