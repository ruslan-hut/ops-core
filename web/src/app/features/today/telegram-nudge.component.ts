import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { TelegramStore } from '../../state/telegram.store';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';

/** Per-device snooze, like theme and density. Stored as an epoch ms. */
const SNOOZE_KEY = 'telegramNudge.snoozedAt';
/** Long enough not to nag, short enough that "later" still means later. */
const SNOOZE_MS = 14 * 24 * 60 * 60 * 1000;

/**
 * One-line prompt on Today for anyone whose Telegram isn't linked yet —
 * the bot is where the morning digest and escalations land, and people
 * who never open /me would otherwise never learn it exists. Hidden when
 * no bot is configured, once linked, or for two weeks after "Later".
 */
@Component({
  selector: 'op-telegram-nudge',
  standalone: true,
  imports: [RouterLink, TranslateModule, ButtonComponent, IconComponent],
  template: `
    @if (visible()) {
      <aside class="tgn" [attr.aria-label]="'telegram.nudge.label' | translate">
        <ds-icon class="tgn__icon" name="notifications_active" [size]="20" />
        <p class="tgn__text">
          {{ 'telegram.nudge.text' | translate }}
          <strong class="ds-mono">&#64;{{ store.data()?.username }}</strong>
        </p>
        <div class="tgn__actions">
          <ds-button variant="primary" size="sm" [href]="store.data()?.link">
            <ds-icon ds-button-leading name="open_in_new" [size]="16" />
            {{ 'telegram.nudge.open' | translate }}
          </ds-button>
          <a class="tgn__how" routerLink="/me" fragment="telegram">{{ 'telegram.nudge.how' | translate }}</a>
          <ds-button variant="ghost" size="sm" (click)="snooze()">
            {{ 'telegram.nudge.later' | translate }}
          </ds-button>
        </div>
      </aside>
    }
  `,
  styles: [`
    .tgn {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem;
      padding: 0.75rem 1rem; margin-bottom: 1rem;
      background: var(--accent-soft);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
    }
    .tgn__icon { color: var(--accent); flex: none; }
    .tgn__text { margin: 0; flex: 1 1 14rem; color: var(--text-primary); font-size: 0.875rem; }
    .tgn__actions { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .tgn__how { color: var(--accent-soft-fg); font-size: 0.875rem; }
    .tgn__how:hover { text-decoration: underline; }
  `]
})
export class TelegramNudgeComponent implements OnInit {
  protected readonly store = inject(TelegramStore);
  private readonly snoozed = signal(readSnoozed());

  protected readonly visible = computed(() => this.store.needsLinking() && !this.snoozed());

  ngOnInit(): void {
    this.store.ensureLoaded();
  }

  protected snooze(): void {
    try { localStorage.setItem(SNOOZE_KEY, String(Date.now())); } catch { /* private mode */ }
    this.snoozed.set(true);
  }
}

function readSnoozed(): boolean {
  try {
    const at = Number(localStorage.getItem(SNOOZE_KEY));
    return !!at && Date.now() - at < SNOOZE_MS;
  } catch {
    return false;
  }
}
