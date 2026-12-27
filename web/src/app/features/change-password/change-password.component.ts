import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { AuthService } from '../../core/auth.service';
import { SessionStore } from '../../state/session.store';
import { ThemeService, ThemeMode } from '../../core/theme.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { Language, LANGUAGE_SHORT, SUPPORTED_LANGUAGES } from '../../core/i18n/language';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

const MIN_LEN = 8;

@Component({
  selector: 'op-change-password',
  standalone: true,
  imports: [FormsModule, TranslateModule, ButtonComponent, IconComponent, FieldHelpDirective, HelpTipComponent],
  template: `
    <div class="cpw">
      <div class="cpw__bg" aria-hidden="true"></div>

      <div class="cpw__topbar">
        <div class="cpw__seg" role="radiogroup" [attr.aria-label]="'theme.label' | translate">
          @for (m of themeModes; track m) {
            <button
              type="button"
              class="cpw__seg-btn"
              [class.cpw__seg-btn--active]="theme.mode() === m"
              [attr.aria-checked]="theme.mode() === m"
              [attr.aria-label]="('theme.' + m) | translate"
              role="radio"
              (click)="theme.setMode(m)"
            >
              <ds-icon [name]="themeIcon(m)" [size]="16" />
            </button>
          }
        </div>
        <div class="cpw__seg" role="radiogroup" [attr.aria-label]="'language.label' | translate">
          @for (l of languages; track l) {
            <button
              type="button"
              class="cpw__seg-btn cpw__seg-btn--lang"
              [class.cpw__seg-btn--active]="i18n.lang() === l"
              [attr.aria-checked]="i18n.lang() === l"
              role="radio"
              (click)="i18n.setLang(l)"
            >{{ langShort[l] }}</button>
          }
        </div>
      </div>

      <form (submit)="submit($event)" class="cpw__card" novalidate>
        <div>
          <div class="ds-caption">{{ 'auth.changePassword.eyebrow' | translate }}</div>
          <h1 class="ds-h1 cpw__title">{{ 'auth.changePassword.title' | translate }}</h1>
          <p class="ds-body cpw__lede">
            {{ 'auth.changePassword.subtitle' | translate: { email: email() } }}
          </p>
        </div>

        <label class="cpw__field" [dsFieldHelp]="'fieldHelp.auth.tempPassword' | translate">
          <span class="ds-caption cpw__field-label">{{ 'auth.changePassword.currentLabel' | translate }}<ds-help-tip /></span>
          <input
            type="password"
            autocomplete="current-password"
            required
            [(ngModel)]="current"
            name="current"
            class="cpw__input"
          />
        </label>

        <label class="cpw__field" [dsFieldHelp]="'fieldHelp.auth.newPasswordFirst' | translate: { min: minLen }">
          <span class="ds-caption cpw__field-label">{{ 'auth.changePassword.newLabel' | translate }}<ds-help-tip /></span>
          <input
            type="password"
            autocomplete="new-password"
            required
            [minlength]="minLen"
            [(ngModel)]="next"
            name="next"
            class="cpw__input"
          />
        </label>

        <label class="cpw__field" [dsFieldHelp]="'fieldHelp.auth.confirmPassword' | translate">
          <span class="ds-caption cpw__field-label">{{ 'auth.changePassword.confirmLabel' | translate }}<ds-help-tip /></span>
          <input
            type="password"
            autocomplete="new-password"
            required
            [minlength]="minLen"
            [(ngModel)]="confirm"
            name="confirm"
            class="cpw__input"
          />
        </label>

        <p class="ds-hint cpw__hint">{{ 'auth.changePassword.hint' | translate: { min: minLen } }}</p>

        @if (error()) {
          <div class="cpw__error">
            <ds-icon name="error" [size]="16" />
            <span>{{ error() }}</span>
          </div>
        }

        <ds-button type="submit" [block]="true" size="lg" [loading]="busy()" [disabled]="busy()">
          {{ (busy() ? 'auth.changePassword.submitting' : 'auth.changePassword.submit') | translate }}
        </ds-button>

        <button type="button" class="cpw__signout" (click)="signOut()">
          {{ 'auth.logout' | translate }}
        </button>
      </form>
    </div>
  `,
  styles: [`
    .cpw {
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
    .cpw__bg {
      position: absolute; inset: 0;
      background:
        radial-gradient(680px 480px at 18% 28%, var(--accent-soft), transparent 70%),
        radial-gradient(420px 320px at 85% 80%, var(--accent-soft), transparent 70%);
      pointer-events: none;
      z-index: 0;
    }
    .cpw__topbar {
      position: absolute; top: 1rem; right: 1rem; z-index: 2;
      display: flex; gap: 0.5rem;
    }
    .cpw__seg {
      display: inline-flex; gap: 0.125rem; padding: 0.1875rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-1);
    }
    .cpw__seg-btn {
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
    .cpw__seg-btn--lang { padding: 0 0.5rem; }
    .cpw__seg-btn:hover { color: var(--text-primary); }
    .cpw__seg-btn--active {
      background: var(--surface-sunken);
      color: var(--text-primary);
    }

    .cpw__card {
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
    .cpw__title { margin: 0.125rem 0 0; }
    .cpw__lede { color: var(--text-secondary); margin: 0.5rem 0 0; }
    .cpw__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .cpw__field-label { color: var(--text-muted); }
    .cpw__hint { color: var(--text-muted); margin: -0.25rem 0 0; }
    .cpw__input {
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
    .cpw__input:focus {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .cpw__error {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.75rem;
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
      border: 1px solid var(--status-blocked-border);
      border-radius: var(--radius-md);
      font-size: 0.8125rem;
    }
    .cpw__signout {
      align-self: center;
      background: transparent;
      border: none;
      color: var(--text-muted);
      font: inherit; font-size: 0.8125rem;
      cursor: pointer;
      padding: 0.25rem 0.5rem;
    }
    .cpw__signout:hover { color: var(--text-primary); text-decoration: underline; }
  `]
})
export class ChangePasswordComponent {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly session = inject(SessionStore);
  private readonly translate = inject(TranslateService);
  protected readonly theme = inject(ThemeService);
  protected readonly i18n = inject(TranslationService);

  readonly minLen = MIN_LEN;
  readonly email = () => this.session.user()?.email ?? '';

  current = '';
  next = '';
  confirm = '';
  readonly busy = signal(false);
  readonly error = signal<string | null>(null);

  protected readonly themeModes: readonly ThemeMode[] = ['system', 'light', 'dark'];
  protected readonly languages: readonly Language[] = SUPPORTED_LANGUAGES;
  protected readonly langShort = LANGUAGE_SHORT;

  protected themeIcon(m: ThemeMode): string {
    return m === 'system' ? 'desktop_windows' : m === 'light' ? 'light_mode' : 'dark_mode';
  }

  submit(ev: Event): void {
    ev.preventDefault();
    this.error.set(null);

    if (this.next.length < this.minLen) {
      this.error.set(this.translate.instant('auth.changePassword.errors.tooShort', { min: this.minLen }));
      return;
    }
    if (this.next !== this.confirm) {
      this.error.set(this.translate.instant('auth.changePassword.errors.mismatch'));
      return;
    }
    if (this.next === this.current) {
      this.error.set(this.translate.instant('auth.changePassword.errors.same'));
      return;
    }

    this.busy.set(true);
    this.auth.changePassword(this.current, this.next).subscribe({
      next: () => {
        this.busy.set(false);
        this.router.navigate(['/dashboard']);
      },
      error: (err) => {
        this.busy.set(false);
        const code = err?.error?.code;
        const msg = err?.error?.error;
        if (code === 'bad_credentials') {
          this.error.set(this.translate.instant('auth.changePassword.errors.wrongCurrent'));
        } else if (code === 'weak_password') {
          this.error.set(this.translate.instant('auth.changePassword.errors.tooShort', { min: this.minLen }));
        } else if (code === 'same_password') {
          this.error.set(this.translate.instant('auth.changePassword.errors.same'));
        } else {
          this.error.set(msg ?? this.translate.instant('common.error'));
        }
      }
    });
  }

  signOut(): void {
    this.auth.logout();
    this.router.navigate(['/login']);
  }
}
