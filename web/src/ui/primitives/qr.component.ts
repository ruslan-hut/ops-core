import { ChangeDetectionStrategy, Component, ViewEncapsulation, computed, input } from '@angular/core';
import qrcode from 'qrcode-generator';

/** Quiet zone around the code, in modules. The spec asks for 4. */
const QUIET = 4;

/**
 * QR code for a short string (usually a URL), drawn as one SVG path.
 *
 * Always dark-on-light (`--qr-fg` on `--qr-bg`) in both themes — an
 * inverted code is unreadable for a fair share of phone scanners, so this
 * is the one place the dark theme deliberately does not flip.
 */
@Component({
  selector: 'ds-qr',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (matrix(); as m) {
      <svg class="ds-qr" role="img"
           [attr.aria-label]="label()"
           [attr.viewBox]="'0 0 ' + m.size + ' ' + m.size"
           [style.width.px]="size()" [style.height.px]="size()"
           shape-rendering="crispEdges">
        <rect class="ds-qr__bg" [attr.width]="m.size" [attr.height]="m.size" />
        <path class="ds-qr__fg" [attr.d]="m.path" />
      </svg>
    }
  `,
  styles: [`
    .ds-qr { display: block; border-radius: var(--radius-sm); }
    .ds-qr__bg { fill: var(--qr-bg); }
    .ds-qr__fg { fill: var(--qr-fg); }
  `]
})
export class QrComponent {
  readonly value = input.required<string>();
  /** Rendered edge length in CSS pixels. */
  readonly size = input(160);
  /** Accessible name — say what scanning it does, not "QR code". */
  readonly label = input('');

  protected readonly matrix = computed(() => {
    const v = this.value();
    if (!v) return null;
    const qr = qrcode(0, 'M');
    qr.addData(v);
    qr.make();
    const n = qr.getModuleCount();
    let path = '';
    for (let r = 0; r < n; r++) {
      for (let c = 0; c < n; c++) {
        if (qr.isDark(r, c)) path += `M${c + QUIET} ${r + QUIET}h1v1h-1z`;
      }
    }
    return { size: n + QUIET * 2, path };
  });
}
