import { ChangeDetectionStrategy, Component, ViewEncapsulation, computed, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

/**
 * Bare priority mark for dense cards, where a labelled chip is too loud.
 * The level is carried by shape, so it survives colour blindness and the
 * light theme: low is a ring, medium renders nothing (it is the norm, and
 * a mark on every card would drown the ones that matter), high is a filled
 * dot, critical a larger dot with a halo. The host keeps a fixed 12px box,
 * so neighbours do not shift between levels.
 *
 *   <ds-prio-dot [priority]="task.priority" />
 */
@Component({
  selector: 'ds-prio-dot',
  imports: [TranslateModule],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'ds-prio-dot', '[attr.data-priority]': 'priority()' },
  template: `
    @if (marked()) {
      <span class="ds-prio-dot__mark" role="img"
            [attr.title]="('task.fields.priority' | translate) + ': ' + ('task.priority.' + priority() | translate)"
            [attr.aria-label]="('task.fields.priority' | translate) + ': ' + ('task.priority.' + priority() | translate)"></span>
    }
  `,
  styles: [`
    .ds-prio-dot {
      display: inline-flex; align-items: center; justify-content: center;
      flex: none; width: 12px; height: 12px;
    }
    .ds-prio-dot__mark { display: block; border-radius: 50%; box-sizing: border-box; }
    .ds-prio-dot[data-priority="low"] .ds-prio-dot__mark {
      width: 10px; height: 10px; border: 2px solid var(--priority-low-dot);
    }
    .ds-prio-dot[data-priority="high"] .ds-prio-dot__mark {
      width: 10px; height: 10px; background: var(--priority-high-dot);
    }
    .ds-prio-dot[data-priority="critical"] .ds-prio-dot__mark {
      width: 12px; height: 12px; background: var(--priority-critical-dot);
      box-shadow: 0 0 0 3px var(--priority-critical-bg);
    }
  `]
})
export class PrioDotComponent {
  readonly priority = input<string | null | undefined>(null);

  protected readonly marked = computed(() => {
    const p = this.priority();
    return p === 'low' || p === 'high' || p === 'critical';
  });
}
