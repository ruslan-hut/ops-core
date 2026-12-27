import {
  ChangeDetectionStrategy, Component, ViewEncapsulation,
  input, model, output
} from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent } from './button.component';
import { IconComponent } from './icon.component';

export interface DsAiModelOption {
  id: string;
  label: string;
}

/**
 * "Draft it with AI" control: a model picker plus a run button. The single
 * entry point every form uses to offer an AI draft, so the affordance looks
 * and behaves the same everywhere.
 *
 * Presentational only — it emits `run` with the chosen model and the host
 * makes the request, shows the result, and offers undo. Hosts render it
 * only when the AI module is enabled.
 */
@Component({
  selector: 'ds-ai-assist',
  standalone: true,
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, ButtonComponent, IconComponent],
  template: `
    <div class="ds-ai">
      <div class="ds-ai__row">
        @if (models().length > 1) {
          <label class="ds-ai__model">
            <span class="ds-ai__sr">{{ 'ds.aiAssist.model' | translate }}</span>
            <select class="ds-ai__select"
                    [value]="value()"
                    [disabled]="loading() || disabled()"
                    (change)="value.set($any($event.target).value)">
              @for (m of models(); track m.id) {
                <option [value]="m.id" [selected]="m.id === value()">{{ m.label }}</option>
              }
            </select>
          </label>
        }
        <ds-button type="button" variant="secondary" size="sm"
                   [loading]="loading()" [disabled]="disabled()"
                   (click)="run.emit(value())">
          <ds-icon ds-button-leading name="auto_awesome" [size]="16" />
          {{ (loading() ? 'ds.aiAssist.running' : (label() || 'ds.aiAssist.run')) | translate }}
        </ds-button>
      </div>
      @if (hint()) {
        <p class="ds-ai__hint">{{ hint() }}</p>
      }
    </div>
  `,
  styles: [`
    .ds-ai { display: flex; flex-direction: column; gap: 0.375rem; }
    .ds-ai__row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .ds-ai__model { display: inline-flex; min-width: 0; }
    .ds-ai__select {
      height: 32px; max-width: 100%;
      padding: 0 0.5rem;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      color: var(--text-primary);
      font: inherit; font-size: 0.8125rem;
    }
    .ds-ai__select:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .ds-ai__hint { margin: 0; font-size: 0.75rem; color: var(--text-muted); }
    .ds-ai__sr {
      position: absolute; width: 1px; height: 1px; overflow: hidden;
      clip: rect(0 0 0 0); white-space: nowrap;
    }
  `],
})
export class AiAssistComponent {
  /** Allow-listed models. With one, the picker is hidden. */
  readonly models = input<DsAiModelOption[]>([]);
  /** The chosen model id; two-way bindable. */
  readonly value = model('');
  readonly loading = input(false);
  readonly disabled = input(false);
  /** Button text as an i18n key; defaults to "Draft with AI". */
  readonly label = input('');
  /** Optional muted line under the control (a translated string). */
  readonly hint = input('');
  readonly run = output<string>();
}
