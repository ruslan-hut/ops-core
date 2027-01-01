import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

@Component({
  selector: 'ds-progress',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div [class]="ring() ? 'dsp-ring' : 'dsp'"
         role="progressbar" [attr.aria-label]="ariaLabel() || null"
         [attr.aria-valuenow]="value()"
         [attr.aria-valuemin]="0"
         [attr.aria-valuemax]="max()">
      @if (ring()) {
        <svg viewBox="0 0 48 48" aria-hidden="true" fill="none" stroke-width="4">
          <circle cx="24" cy="24" r="21" stroke="var(--surface-lane)" />
          @if (pct() > 0) {
            <circle cx="24" cy="24" r="21" pathLength="100" stroke="var(--accent)"
                    transform="rotate(-90 24 24)" stroke-linecap="round"
                    stroke-dasharray="100" [attr.stroke-dashoffset]="100 - pct()" />
          }
        </svg>
        <span class="ds-tabular">{{ rounded() }}%</span>
      } @else {
        <div class="dsp__fill" [style.width.%]="pct()"></div>
      }
    </div>
  `,
  styles: [`
    .dsp-ring {
      display: grid; place-items: center; width: 3rem;
      font: 600 0.75rem/1 var(--font-compact); color: var(--text-primary);
    }
    .dsp-ring > * { grid-area: 1 / 1; }
    .dsp-ring svg { width: 100%; }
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
  readonly ariaLabel = input<string>();
  readonly value = input(0);
  readonly max = input(100);
  readonly ring = input(false);
  protected readonly pct = computed(() => this.max() <= 0 ? 0 :
    Math.min(100, Math.max(0, this.value() / this.max() * 100)));
  protected readonly rounded = computed(() => Math.round(this.pct()));
}
