import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { AuthService } from '../../core/auth.service';
import { ThemeService, ThemeMode } from '../../core/theme.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { Language, LANGUAGE_SHORT, SUPPORTED_LANGUAGES } from '../../core/i18n/language';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';

@Component({
  selector: 'op-forgot-password',
  standalone: true,
  imports: [FormsModule, RouterLink, TranslateModule, ButtonComponent, IconComponent],
  template: `
    <div class="fp">
      <div class="fp__bg" aria-hidden="true"></div>

      <div class="fp__topbar">
        <div class="fp__seg" role="radiogroup" [attr.aria-label]="'theme.label' | translate">
          @for (m of themeModes; track m) {
            <button
              type="button"
              class="fp__seg-btn"
              [class.fp__seg-btn--active]="theme.mode() === m"
              [attr.aria-checked]="theme.mode() === m"
              [attr.aria-label]="('theme.' + m) | translate"
              role="radio"
              (click)="theme.setMode(m)"
            >
              <ds-icon [name]="themeIcon(m)" [size]="16" />
            </button>
          }
        </div>
        <div class="fp__seg" role="radiogroup" [attr.aria-label]="'language.label' | translate">
          @for (l of languages; track l) {
            <button
              type="button"
              class="fp__seg-btn fp__seg-btn--lang"
              [class.fp__seg-btn--active]="i18n.lang() === l"
              [attr.aria-checked]="i18n.lang() === l"
              role="radio"
              (click)="i18n.setLang(l)"
            >{{ langShort[l] }}</button>
          }
        </div>
      </div>

      @if (sent()) {
        <section class="fp__card" aria-live="polite">
          <ds-icon name="mark_email_read" [size]="32" class="fp__icon" />
          <h1 class="ds-h1 fp__title">{{ 'auth.forgotPassword.sentTitle' | translate }}</h1>
          <p class="ds-body fp__lede">
            {{ 'auth.forgotPassword.sentBody' | translate: { email: submittedEmail() } }}
          </p>
          <a routerLink="/login" class="fp__back">{{ 'auth.forgotPassword.back' | translate }}</a>
        </section>
      } @else {
        <form (submit)="submit($event)" class="fp__card" novalidate>
          <div>
            <h1 class="ds-h1 fp__title">{{ 'auth.forgotPassword.title' | translate }}</h1>
            <p class="ds-body fp__lede">{{ 'auth.forgotPassword.subtitle' | translate }}</p>
          </div>

          <label class="fp__field">
            <span class="ds-caption fp__field-label">{{ 'auth.forgotPassword.emailLabel' | translate }}</span>
            <input
              type="email"
              autocomplete="username"
              required
              [(ngModel)]="email"
              name="email"
              class="fp__input"
            />
          </label>

          <ds-button type="submit" [block]="true" size="lg" [loading]="busy()" [disabled]="busy()">
            {{ (busy() ? 'auth.forgotPassword.submitting' : 'auth.forgotPassword.submit') | translate }}
          </ds-button>

          <a routerLink="/login" class="fp__back">{{ 'auth.forgotPassword.back' | translate }}</a>
        </form>
      }
    </div>
  `,
  styles: [`
    .fp {
      position: relative;
      min-height: 100dvh;
      display: flex;
      align-items: center;
      justify-content: center;
      /* 4rem top clears the absolute theme/language bar on short phones —
         same as /login. */
      padding: 4rem 1.25rem 2rem;
      background: var(--surface-canvas);
      overflow: hidden;
    }
    .fp__bg {
      position: absolute; inset: 0;
      background:
        radial-gradient(680px 480px at 18% 28%, var(--accent-soft), transparent 70%),
        radial-gradient(420px 320px at 85% 80%, var(--accent-soft), transparent 70%);
      pointer-events: none;
      z-index: 0;
    }
    .fp__topbar {
      position: absolute; top: 1rem; right: 1rem; z-index: 2;
      display: flex; gap: 0.5rem;
    }
    .fp__seg {
      display: inline-flex; gap: 0.125rem; padding: 0.1875rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-1);
    }
    .fp__seg-btn {
      display: inline-flex; align-items: center; justify-content: center;
      min-width: 28px; height: 24px; padding: 0 0.375rem;
      border: none; background: transparent;
      color: var(--text-muted);
      font: inherit; font-size: 0.6875rem; font-weight: 600; letter-spacing: 0.04em;
      border-radius: var(--radius-sm);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .fp__seg-btn--lang { padding: 0 0.5rem; }
    .fp__seg-btn:hover { color: var(--text-primary); }
    .fp__seg-btn--active {
      background: var(--surface-sunken);
      color: var(--text-primary);
    }

    .fp__card {
      position: relative; z-index: 1;
      width: 100%;
      max-width: 420px;
      display: flex; flex-direction: column; gap: 1rem;
      padding: 1.75rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-3);
      text-align: left;
    }
    .fp__icon { color: var(--accent); align-self: flex-start; }
    .fp__title { margin: 0; }
    .fp__lede { color: var(--text-secondary); margin: 0.5rem 0 0; }
    .fp__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .fp__field-label { color: var(--text-muted); }
    .fp__input {
      width: 100%;
      height: 44px;
      padding: 0 0.875rem;
      background: var(--surface-canvas);
      color: var(--text-primary);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      font: inherit; font-size: 0.9375rem;
      outline: none;
      transition: border-color var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
    }
    .fp__input:focus {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .fp__back {
      align-self: center;
      color: var(--text-muted);
      font-size: 0.8125rem;
      text-decoration: none;
      padding: 0.25rem 0.5rem;
    }
    .fp__back:hover { color: var(--text-primary); text-decoration: underline; }
  `]
})
export class ForgotPasswordComponent {
  private readonly auth = inject(AuthService);
  protected readonly theme = inject(ThemeService);
  protected readonly i18n = inject(TranslationService);

  email = '';
  readonly busy = signal(false);
  readonly sent = signal(false);
  readonly submittedEmail = signal('');

  protected readonly themeModes: readonly ThemeMode[] = ['system', 'light', 'dark'];
  protected readonly languages: readonly Language[] = SUPPORTED_LANGUAGES;
  protected readonly langShort = LANGUAGE_SHORT;

  protected themeIcon(m: ThemeMode): string {
    return m === 'system' ? 'desktop_windows' : m === 'light' ? 'light_mode' : 'dark_mode';
  }

  submit(ev: Event): void {
    ev.preventDefault();
    const email = this.email.trim().toLowerCase();
    if (!email) return;
    this.busy.set(true);
    // The server replies 204 regardless of whether the email exists, so we
    // also show the same "check your inbox" view either way — anything else
    // would leak account existence.
    this.auth.forgotPassword(email).subscribe({
      next: () => {
        this.busy.set(false);
        this.submittedEmail.set(email);
        this.sent.set(true);
      },
      error: () => {
        this.busy.set(false);
        this.submittedEmail.set(email);
        this.sent.set(true);
      }
    });
  }
}
