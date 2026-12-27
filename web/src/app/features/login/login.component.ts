import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { AuthService } from '../../core/auth.service';
import { BrandingService } from '../../core/branding.service';
import { ThemeService, ThemeMode } from '../../core/theme.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { Language, LANGUAGE_SHORT, SUPPORTED_LANGUAGES } from '../../core/i18n/language';

/**
 * Renders a Retry-After value (seconds) as a human duration. Bucketed coarsely
 * because the server-side schedule is bucketed (30s / 1m / 5m / 15m / 1h) —
 * showing exact seconds for a multi-minute lock is more anxious than helpful.
 */
function formatLockDuration(seconds: number, i18n: TranslationService): string {
  if (seconds <= 60) return i18n.t('common.duration.seconds', { n: Math.max(1, Math.round(seconds)) });
  const mins = Math.ceil(seconds / 60);
  if (mins < 60) return i18n.t('common.duration.minutes', { n: mins });
  const hours = Math.ceil(mins / 60);
  return i18n.t('common.duration.hours', { n: hours });
}

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';

@Component({
  selector: 'op-login',
  standalone: true,
  imports: [FormsModule, RouterLink, TranslateModule, ButtonComponent, IconComponent],
  template: `
    <div class="login">
      <!-- Decorative editorial background — single warm radial + grain -->
      <div class="login__bg" aria-hidden="true"></div>
      <div class="login__grain" aria-hidden="true"></div>

      <!-- Top utility bar (theme + language) -->
      <div class="login__topbar">
        <div class="login__seg" role="radiogroup" [attr.aria-label]="'theme.label' | translate">
          @for (m of themeModes; track m) {
            <button
              type="button"
              class="login__seg-btn"
              [class.login__seg-btn--active]="theme.mode() === m"
              [attr.aria-checked]="theme.mode() === m"
              [attr.aria-label]="('theme.' + m) | translate"
              role="radio"
              (click)="theme.setMode(m)"
            >
              <ds-icon [name]="themeIcon(m)" [size]="16" />
            </button>
          }
        </div>
        <div class="login__seg" role="radiogroup" [attr.aria-label]="'language.label' | translate">
          @for (l of languages; track l) {
            <button
              type="button"
              class="login__seg-btn login__seg-btn--lang"
              [class.login__seg-btn--active]="i18n.lang() === l"
              [attr.aria-checked]="i18n.lang() === l"
              role="radio"
              (click)="i18n.setLang(l)"
            >{{ langShort[l] }}</button>
          }
        </div>
      </div>

      <!-- Editorial wordmark column -->
      <section class="login__hero">
        <div class="login__brand">
          <img src="apple-touch-icon.png" alt="" class="login__brand-mark" aria-hidden="true" />
          <div>
            <div class="ds-display login__wordmark">{{ 'app.name' | translate }}</div>
            <div class="ds-caption login__tag">{{ company() === null ? '' : company() || ('app.tagline' | translate) }}</div>
          </div>
        </div>
        <p class="login__lede ds-body">{{ 'auth.login.subtitle' | translate }}</p>
      </section>

      <!-- Sign-in card -->
      <form (submit)="submit($event)" class="login__card" novalidate>
        <h1 class="ds-h1 login__form-title">{{ 'auth.login.title' | translate }}</h1>

        <label class="login__field">
          <span class="ds-caption login__field-label">{{ 'auth.login.emailLabel' | translate }}</span>
          <input
            type="email"
            autocomplete="username"
            required
            [(ngModel)]="email"
            name="email"
            class="login__input"
          />
        </label>

        <label class="login__field">
          <span class="ds-caption login__field-label">{{ 'auth.login.passwordLabel' | translate }}</span>
          <input
            type="password"
            autocomplete="current-password"
            required
            [(ngModel)]="password"
            name="password"
            class="login__input"
          />
        </label>

        @if (error()) {
          <div class="login__error">
            <ds-icon name="error" [size]="16" />
            <span>{{ error() }}</span>
          </div>
        }

        <ds-button type="submit" [block]="true" size="lg" [loading]="busy()" [disabled]="busy()">
          {{ (busy() ? 'auth.login.submitting' : 'auth.login.submit') | translate }}
        </ds-button>

        <a routerLink="/forgot-password" class="login__forgot">
          {{ 'auth.login.forgotLink' | translate }}
        </a>
      </form>
    </div>
  `,
  styles: [`
    .login {
      position: relative;
      min-height: 100dvh;
      display: grid;
      grid-template-columns: 1fr;
      grid-template-rows: auto 1fr auto;
      align-items: center;
      justify-items: center;
      padding: 4rem 1.25rem 2rem;
      background: var(--surface-canvas);
      overflow: hidden;
    }
    @media (min-width: 880px) {
      .login {
        grid-template-columns: 1.1fr 1fr;
        grid-template-rows: 1fr;
        gap: 4rem;
        padding: 4rem;
      }
    }

    /* ---------- Background flourish ---------- */
    .login__bg {
      position: absolute; inset: 0;
      background:
        radial-gradient(680px 480px at 18% 28%, var(--accent-soft), transparent 70%),
        radial-gradient(420px 320px at 85% 80%, var(--accent-soft), transparent 70%);
      pointer-events: none;
      z-index: 0;
    }
    .login__grain {
      position: absolute; inset: 0;
      pointer-events: none;
      opacity: 0.04;
      background-image: url("data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg' width='180' height='180'><filter id='n'><feTurbulence type='fractalNoise' baseFrequency='0.85' numOctaves='2' stitchTiles='stitch'/></filter><rect width='100%' height='100%' filter='url(%23n)'/></svg>");
      /* soft-light reads on both themes, so no per-theme override is needed. */
      mix-blend-mode: soft-light;
      z-index: 0;
    }

    /* ---------- Top utility bar ---------- */
    .login__topbar {
      position: absolute;
      top: 1rem; right: 1rem;
      z-index: 2;
      display: flex; gap: 0.5rem;
    }
    .login__seg {
      display: inline-flex;
      gap: 0.125rem;
      padding: 0.1875rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-1);
    }
    .login__seg-btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 28px;
      height: 24px;
      padding: 0 0.375rem;
      border: none;
      background: transparent;
      color: var(--text-muted);
      font: inherit;
      font-size: 0.6875rem;
      font-weight: 600;
      letter-spacing: 0.04em;
      border-radius: var(--radius-sm);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .login__seg-btn--lang { padding: 0 0.5rem; }
    .login__seg-btn:hover { color: var(--text-primary); }
    .login__seg-btn--active {
      background: var(--surface-sunken);
      color: var(--text-primary);
    }

    /* ---------- Editorial hero column ---------- */
    .login__hero {
      position: relative;
      z-index: 1;
      display: flex;
      flex-direction: column;
      gap: 1.5rem;
      max-width: 460px;
      animation: login-rise var(--motion-slow) var(--motion-ease);
    }
    .login__brand { display: flex; align-items: center; gap: 1rem; }
    .login__brand-mark {
      width: 64px; height: 64px;
      flex-shrink: 0;
      border-radius: var(--radius-lg);
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      box-shadow: var(--shadow-2);
      object-fit: cover;
      display: block;
    }
    .login__wordmark {
      margin: 0;
      font-size: clamp(2rem, 5vw, 3rem);
      line-height: 1;
    }
    .login__tag { color: var(--text-muted); margin-top: 0.25rem; }
    .login__lede {
      color: var(--text-secondary);
      max-width: 36ch;
      margin: 0;
    }

    /* ---------- Card ---------- */
    .login__card {
      position: relative;
      z-index: 1;
      width: 100%;
      max-width: 380px;
      display: flex;
      flex-direction: column;
      gap: 1.125rem;
      padding: 1.75rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-3);
      animation: login-rise var(--motion-slow) var(--motion-ease);
      animation-delay: 80ms;
      animation-fill-mode: backwards;
    }
    .login__form-title { margin: 0; }
    .login__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .login__field-label { color: var(--text-muted); }
    .login__input {
      width: 100%;
      height: 44px;
      padding: 0 0.875rem;
      background: var(--surface-canvas);
      color: var(--text-primary);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      font: inherit;
      font-size: 0.9375rem;
      outline: none;
      transition: border-color var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
    }
    .login__input:focus {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .login__error {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.75rem;
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
      border: 1px solid var(--status-blocked-border);
      border-radius: var(--radius-md);
      font-size: 0.8125rem;
    }

    .login__forgot {
      align-self: center;
      color: var(--text-muted);
      font-size: 0.8125rem;
      text-decoration: none;
      padding: 0.25rem 0.5rem;
      border-radius: var(--radius-sm);
    }
    .login__forgot:hover { color: var(--text-primary); text-decoration: underline; }

    @keyframes login-rise {
      from { opacity: 0; transform: translateY(10px); }
      to   { opacity: 1; transform: translateY(0); }
    }
  `]
})
export class LoginComponent {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  protected readonly theme = inject(ThemeService);
  protected readonly company = inject(BrandingService).companyName;
  protected readonly i18n = inject(TranslationService);

  email = '';
  password = '';
  readonly busy = signal(false);
  readonly error = signal<string | null>(null);

  protected readonly themeModes: readonly ThemeMode[] = ['system', 'light', 'dark'];
  protected readonly languages: readonly Language[] = SUPPORTED_LANGUAGES;
  protected readonly langShort = LANGUAGE_SHORT;

  protected themeIcon(m: ThemeMode): string {
    return m === 'system' ? 'desktop_windows' : m === 'light' ? 'light_mode' : 'dark_mode';
  }

  /** Where authGuard was sending the user before it bounced them here.
   *  Only same-app paths are honoured — "//host" or a full URL would turn
   *  the login page into an open redirect. */
  private returnUrl(): string {
    const raw = this.router.parseUrl(this.router.url).queryParams['returnUrl'];
    if (typeof raw === 'string' && raw.startsWith('/') && !raw.startsWith('//') && !raw.startsWith('/login')) {
      return raw;
    }
    return '/work';
  }

  submit(ev: Event): void {
    ev.preventDefault();
    this.error.set(null);
    this.busy.set(true);
    this.auth.login(this.email.trim().toLowerCase(), this.password).subscribe({
      next: (s) => {
        this.busy.set(false);
        if (s.user.mustChangePassword) {
          this.router.navigate(['/change-password']);
        } else {
          this.router.navigateByUrl(this.returnUrl());
        }
      },
      error: (err) => {
        this.busy.set(false);
        const code = err?.error?.code;
        if (code === 'account_locked') {
          const seconds = Number(err?.error?.details?.retryAfter) || 60;
          this.error.set(this.i18n.t('auth.login.locked', { duration: formatLockDuration(seconds, this.i18n) }));
          return;
        }
        this.error.set(err?.error?.error ?? this.i18n.t('auth.login.error'));
      }
    });
  }
}
