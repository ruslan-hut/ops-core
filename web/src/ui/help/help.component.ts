import {
  ChangeDetectionStrategy, Component, ViewEncapsulation, computed, input, model
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { IconComponent } from '../primitives/icon.component';
import { ButtonComponent } from '../primitives/button.component';
import { ModalComponent } from '../primitives/modal.component';
import { HELP_TOPICS } from './help.registry';

/**
 * <ds-help topic="..."> — a small "?" trigger that reveals the action
 * sequence for the current screen: what to fill in, what comes next, how to
 * finish or cancel. Content is resolved from HELP_TOPICS + i18n; an unknown
 * topic renders nothing (fails silent so a typo never breaks a page).
 */
@Component({
  selector: 'ds-help',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  imports: [TranslateModule, RouterLink, IconComponent, ButtonComponent, ModalComponent],
  template: `
    @if (view(); as v) {
      @if (trigger()) {
      <button type="button" class="ds-help__trigger"
              (click)="open.set(true)"
              [attr.aria-label]="'help.open' | translate">
        <ds-icon name="help" [size]="size()" />
      </button>
      }
      <ds-modal [open]="open()" size="md" (closed)="open.set(false)">
        <header class="ds-modal__header ds-help__header">
          <div class="ds-help__title">
            <span class="ds-help__title-icon"><ds-icon [name]="v.icon" [size]="22" /></span>
            <div>
              <div class="ds-caption">{{ 'help.eyebrow' | translate }}</div>
              <h2 class="ds-h3">{{ v.titleKey | translate }}</h2>
            </div>
          </div>
          <button type="button" class="ds-help__x" (click)="open.set(false)"
                  [attr.aria-label]="'common.close' | translate">
            <ds-icon name="close" [size]="20" />
          </button>
        </header>

        <div class="ds-modal__body ds-help__body">
          <p class="ds-help__intro">{{ v.introKey | translate }}</p>
          <ol class="ds-help__steps">
            @for (s of v.steps; track s.titleKey) {
              <li class="ds-help__step">
                <span class="ds-help__num ds-tabular">{{ s.n }}</span>
                <div class="ds-help__step-main">
                  <div class="ds-help__step-head">
                    <ds-icon [name]="s.icon" [size]="16" />
                    <span class="ds-help__step-title">{{ s.titleKey | translate }}</span>
                  </div>
                  <p class="ds-help__step-body">{{ s.bodyKey | translate }}</p>
                </div>
              </li>
            }
          </ol>
        </div>

        @if (v.wikiSlug) {
          <footer class="ds-modal__footer ds-help__footer">
            <ds-button variant="link" size="sm"
                       [routerLink]="['/wiki', v.wikiSlug]" (click)="open.set(false)">
              <ds-icon ds-button-leading name="menu_book" [size]="16" />
              {{ 'help.fullGuide' | translate }}
            </ds-button>
          </footer>
        }
      </ds-modal>
    }
  `,
  styles: [`
    .ds-help__trigger {
      display: inline-flex; align-items: center; justify-content: center;
      width: 1.75rem; height: 1.75rem;
      padding: 0;
      border-radius: var(--radius-pill);
      border: 1px solid var(--border-subtle);
      background: var(--surface-sunken);
      color: var(--text-muted);
      cursor: pointer;
      transition:
        color var(--motion-base) var(--motion-ease),
        border-color var(--motion-base) var(--motion-ease),
        background var(--motion-base) var(--motion-ease);
    }
    .ds-help__trigger:hover {
      color: var(--accent);
      border-color: var(--accent);
      background: var(--surface-raised);
    }
    .ds-help__trigger:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }

    .ds-help__header { align-items: flex-start; }
    .ds-help__title { display: flex; align-items: flex-start; gap: 0.75rem; }
    .ds-help__title-icon {
      display: inline-flex; align-items: center; justify-content: center;
      width: 2.25rem; height: 2.25rem; flex: none;
      border-radius: var(--radius-md);
      background: var(--accent-soft);
      color: var(--accent);
    }
    .ds-help__title h2 { margin: 0; }
    .ds-help__x {
      flex: none;
      display: inline-flex; align-items: center; justify-content: center;
      width: 2rem; height: 2rem; padding: 0;
      border: none; background: transparent; cursor: pointer;
      color: var(--text-muted); border-radius: var(--radius-sm);
      transition: color var(--motion-base) var(--motion-ease),
                  background var(--motion-base) var(--motion-ease);
    }
    .ds-help__x:hover { color: var(--text-primary); background: var(--surface-sunken); }

    .ds-help__intro {
      margin: 0 0 1rem;
      color: var(--text-secondary);
      line-height: 1.5;
    }

    .ds-help__steps { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.875rem; }
    .ds-help__step { display: flex; align-items: flex-start; gap: 0.75rem; }
    .ds-help__num {
      flex: none;
      display: inline-flex; align-items: center; justify-content: center;
      width: 1.5rem; height: 1.5rem; margin-top: 0.0625rem;
      border-radius: var(--radius-pill);
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      color: var(--text-secondary);
      font-size: 0.8125rem; font-weight: 600;
    }
    .ds-help__step-main { min-width: 0; }
    .ds-help__step-head {
      display: flex; align-items: center; gap: 0.4375rem;
      color: var(--text-primary);
    }
    .ds-help__step-title { font-weight: 600; }
    .ds-help__step-body {
      margin: 0.1875rem 0 0;
      color: var(--text-secondary);
      line-height: 1.5;
      font-size: 0.9375rem;
    }

    .ds-help__footer { justify-content: flex-start; }
  `]
})
export class HelpComponent {
  /** Registry topic id. Unknown ids render nothing. */
  readonly topic = input.required<string>();
  /** Trigger icon size. Default tuned for dense headers. */
  readonly size = input(18);

  /** Whether the guide is showing. Two-way, so a host that can't hold the
   *  trigger where the modal may render (an overlay with a transform clips a
   *  fixed child) can drive it from its own button. */
  readonly open = model(false);
  /** False renders the modal only — the host supplies the trigger. */
  readonly trigger = input(true);

  /** Resolved render model: derived i18n keys + step numbering, or null. */
  protected readonly view = computed(() => {
    const spec = HELP_TOPICS[this.topic()];
    if (!spec) return null;
    const base = `help.topics.${spec.id}`;
    return {
      icon: spec.icon,
      titleKey: `${base}.title`,
      introKey: `${base}.intro`,
      wikiSlug: spec.wikiSlug,
      steps: spec.steps.map((s, i) => ({
        n: i + 1,
        icon: s.icon,
        titleKey: `${base}.steps.${s.id}.title`,
        bodyKey: `${base}.steps.${s.id}.body`,
      })),
    };
  });
}
