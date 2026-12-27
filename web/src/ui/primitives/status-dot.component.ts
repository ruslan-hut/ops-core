import { ChangeDetectionStrategy, Component, ViewEncapsulation, input } from '@angular/core';

/** The health of a part of the system, at a glance. */
export type DsHealth = 'ok' | 'warn' | 'fail' | 'off' | 'unknown';

/**
 * A health mark for dense status views. Colour is backed by shape so it reads
 * without colour: ok is a dot, warn a dot with a soft halo, fail a larger dot
 * with a strong one, off a hollow ring, unknown a dashed ring. Always pair it
 * with a word nearby — the mark alone is not the label; `label` names it for
 * screen readers and the tooltip. Without a label (the word sits right beside
 * it) the mark is hidden from screen readers, so the state is read once.
 *
 *   <ds-status-dot state="warn" [label]="'adminOverview.state.warn' | translate" />
 */
@Component({
  selector: 'ds-status-dot',
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    class: 'ds-status-dot',
    '[attr.role]': "label() ? 'img' : null",
    '[attr.aria-hidden]': "label() ? null : 'true'",
    '[attr.data-state]': 'state()',
    '[attr.aria-label]': 'label() || null',
    '[attr.title]': 'label() || null',
  },
  template: `<span class="ds-status-dot__mark"></span>`,
  styles: [`
    .ds-status-dot {
      display: inline-flex; align-items: center; justify-content: center;
      flex: none; width: 14px; height: 14px;
    }
    .ds-status-dot__mark { display: block; border-radius: 50%; box-sizing: border-box; width: 8px; height: 8px; }
    .ds-status-dot[data-state="ok"] .ds-status-dot__mark { background: var(--status-done-fg); }
    .ds-status-dot[data-state="warn"] .ds-status-dot__mark {
      background: var(--status-review-fg);
      box-shadow: 0 0 0 3px var(--status-review-bg);
    }
    .ds-status-dot[data-state="fail"] .ds-status-dot__mark {
      width: 10px; height: 10px;
      background: var(--status-blocked-fg);
      box-shadow: 0 0 0 3px var(--status-blocked-bg);
    }
    .ds-status-dot[data-state="off"] .ds-status-dot__mark { border: 2px solid var(--text-muted); }
    .ds-status-dot[data-state="unknown"] .ds-status-dot__mark { border: 2px dashed var(--text-muted); width: 10px; height: 10px; }
  `]
})
export class StatusDotComponent {
  readonly state = input.required<DsHealth>();
  readonly label = input('');
}
