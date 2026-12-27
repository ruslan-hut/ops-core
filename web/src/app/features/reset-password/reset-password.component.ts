import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { AuthService } from '../../core/auth.service';
import { ThemeService, ThemeMode } from '../../core/theme.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { Language, LANGUAGE_SHORT, SUPPORTED_LANGUAGES } from '../../core/i18n/language';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

const MIN_LEN = 8;

@Component({
  selector: 'op-reset-password',
  standalone: true,
  imports: [FormsModule, RouterLink, TranslateModule, ButtonComponent, IconComponent, FieldHelpDirective, HelpTipComponent],
  template: `
    <div class="rp">
      <div class="rp__bg" aria-hidden="true"></div>

      <div class="rp__topbar">
        <div class="rp__seg" role="radiogroup" [attr.aria-label]="'theme.label' | translate">
          @for (m of themeModes; track m) {
            <button
              type="button"
              class="rp__seg-btn"
              [class.rp__seg-btn--active]="theme.mode() === m"
              [attr.aria-checked]="theme.mode() === m"
              [attr.aria-label]="('theme.' + m) | translate"
              role="radio"
              (click)="theme.setMode(m)"
            >
              <ds-icon [name]="themeIcon(m)" [size]="16" />
            </button>
          }
        </div>
        <div class="rp__seg" role="radiogroup" [attr.aria-label]="'language.label' | translate">
          @for (l of languages; track l) {
            <button
              type="button"
              class="rp__seg-btn rp__seg-btn--lang"
              [class.rp__seg-btn--active]="i18n.lang() === l"
              [attr.aria-checked]="i18n.lang() === l"
              role="radio"
              (click)="i18n.setLang(l)"
            >{{ langShort[l] }}</button>
          }
        </div>
      </div>

      @if (done()) {
        <section class="rp__card" aria-live="polite">
          <ds-icon name="check_circle" [size]="32" class="rp__icon" />
          <h1 class="ds-h1 rp__title">{{ 'auth.resetPassword.successTitle' | translate }}</h1>
          <p class="ds-body rp__lede">{{ 'auth.resetPassword.successBody' | translate }}</p>
          <a routerLink="/login" class="rp__primary-link">
            {{ 'auth.resetPassword.goToLogin' | translate }}
          </a>
        </section>
      } @else {
        <form (submit)="submit($event)" class="rp__card" novalidate>
          <div>
            <h1 class="ds-h1 rp__title">{{ 'auth.resetPassword.title' | translate }}</h1>
            <p class="ds-body rp__lede">
              {{ 'auth.resetPassword.subtitleAnon' | translate }}
            </p>
          </div>

          <label class="rp__field" [dsFieldHelp]="'fieldHelp.auth.newPasswordReset' | translate: { min: minLen }">
            <span class="ds-caption rp__field-label">{{ 'auth.resetPassword.newLabel' | translate }}<ds-help-tip /></span>
            <input
              type="password"
              autocomplete="new-password"
              required
              [minlength]="minLen"
              [(ngModel)]="next"
              name="next"
              class="rp__input"
            />
          </label>

          <label class="rp__field" [dsFieldHelp]="'fieldHelp.auth.confirmPassword' | translate">
            <span class="ds-caption rp__field-label">{{ 'auth.resetPassword.confirmLabel' | translate }}<ds-help-tip /></span>
            <input
              type="password"
              autocomplete="new-password"
              required
              [minlength]="minLen"
              [(ngModel)]="confirm"
              name="confirm"
              class="rp__input"
            />
          </label>

          <p class="ds-hint rp__hint">{{ 'auth.resetPassword.hint' | translate: { min: minLen } }}</p>

          @if (error() || missingToken()) {
            <div class="rp__error">
              <ds-icon name="error" [size]="16" />
              <span>{{ error() ?? ('auth.resetPassword.missingToken' | translate) }}</span>
            </div>
          }

          <ds-button type="submit" [block]="true" size="lg" [loading]="busy()" [disabled]="busy() || !token()"
                     [disabledReason]="!token() ? ('disabledReason.resetLinkInvalid' | translate) : null">
            {{ (busy() ? 'auth.resetPassword.submitting' : 'auth.resetPassword.submit') | translate }}
          </ds-button>

          <a routerLink="/login" class="rp__back">{{ 'auth.forgotPassword.back' | translate }}</a>
        </form>
      }
    </div>
  `,
  styles: [`
    .rp {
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
    .rp__bg {
      position: absolute; inset: 0;
      background:
        radial-gradient(680px 480px at 18% 28%, var(--accent-soft), transparent 70%),
        radial-gradient(420px 320px at 85% 80%, var(--accent-soft), transparent 70%);
      pointer-events: none;
      z-index: 0;
    }
    .rp__topbar {
      position: absolute; top: 1rem; right: 1rem; z-index: 2;
      display: flex; gap: 0.5rem;
    }
    .rp__seg {
      display: inline-flex; gap: 0.125rem; padding: 0.1875rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-1);
    }
    .rp__seg-btn {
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
    .rp__seg-btn--lang { padding: 0 0.5rem; }
    .rp__seg-btn:hover { color: var(--text-primary); }
    .rp__seg-btn--active {
      background: var(--surface-sunken);
      color: var(--text-primary);
    }

    .rp__card {
      position: relative; z-index: 1;
      width: 100%;
      max-width: 420px;
      display: flex; flex-direction: column; gap: 1rem;
      padding: 1.75rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-3);
    }
    .rp__icon { color: var(--status-done-fg); align-self: flex-start; }
    .rp__title { margin: 0.125rem 0 0; }
    .rp__lede { color: var(--text-secondary); margin: 0.5rem 0 0; }
    .rp__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .rp__field-label { color: var(--text-muted); }
    .rp__hint { color: var(--text-muted); margin: -0.25rem 0 0; }
    .rp__input {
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
    .rp__input:focus {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .rp__error {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.75rem;
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
      border: 1px solid var(--status-blocked-border);
      border-radius: var(--radius-md);
      font-size: 0.8125rem;
    }
    .rp__back {
      align-self: center;
      color: var(--text-muted);
      font-size: 0.8125rem;
      text-decoration: none;
      padding: 0.25rem 0.5rem;
    }
    .rp__back:hover { color: var(--text-primary); text-decoration: underline; }
    .rp__primary-link {
      align-self: flex-start;
      color: var(--accent);
      font-weight: 600;
      text-decoration: none;
    }
    .rp__primary-link:hover { text-decoration: underline; }
  `]
})
export class ResetPasswordComponent {
  private readonly auth = inject(AuthService);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  protected readonly theme = inject(ThemeService);
  protected readonly i18n = inject(TranslationService);

  readonly minLen = MIN_LEN;
  readonly token = signal<string>('');
  readonly busy = signal(false);
  readonly done = signal(false);
  readonly error = signal<string | null>(null);
  /** Kept as a flag and translated in the template: translate.instant() in
   *  the constructor can run before the dictionary has loaded and would
   *  freeze the raw key. */
  readonly missingToken = signal(false);

  next = '';
  confirm = '';

  protected readonly themeModes: readonly ThemeMode[] = ['system', 'light', 'dark'];
  protected readonly languages: readonly Language[] = SUPPORTED_LANGUAGES;
  protected readonly langShort = LANGUAGE_SHORT;

  constructor() {
    const t = this.route.snapshot.queryParamMap.get('token') ?? '';
    this.token.set(t);
    this.missingToken.set(!t);
  }

  protected themeIcon(m: ThemeMode): string {
    return m === 'system' ? 'desktop_windows' : m === 'light' ? 'light_mode' : 'dark_mode';
  }

  submit(ev: Event): void {
    ev.preventDefault();
    this.error.set(null);
    if (!this.token()) return; // missingToken() already says so
    if (this.next.length < this.minLen) {
      this.error.set(this.translate.instant('auth.resetPassword.errors.tooShort', { min: this.minLen }));
      return;
    }
    if (this.next !== this.confirm) {
      this.error.set(this.translate.instant('auth.resetPassword.errors.mismatch'));
      return;
    }
    this.busy.set(true);
    this.auth.resetPassword(this.token(), this.next).subscribe({
      next: () => {
        this.busy.set(false);
        this.done.set(true);
      },
      error: (err) => {
        this.busy.set(false);
        const code = err?.error?.code;
        if (code === 'invalid_token') {
          this.error.set(this.translate.instant('auth.resetPassword.errors.invalid'));
        } else if (code === 'weak_password') {
          this.error.set(this.translate.instant('auth.resetPassword.errors.tooShort', { min: this.minLen }));
        } else {
          this.error.set(err?.error?.error ?? this.translate.instant('common.error'));
        }
      }
    });
  }
}
