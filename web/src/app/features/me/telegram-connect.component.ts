import { Component, OnInit, inject, input, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TelegramStore } from '../../state/telegram.store';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { QrComponent } from '../../../ui/primitives/qr.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { copyText } from '../../shared/clipboard';

/**
 * The caller's own Telegram connection on /me: where the bot is, how to
 * link, the code when they chose "show it in OpsCore", and pause/unlink
 * once linked. Renders nothing when no bot is configured.
 */
@Component({
  selector: 'op-telegram-connect',
  standalone: true,
  imports: [DatePipe, TranslateModule, CardComponent, ButtonComponent, IconComponent, QrComponent],
  template: `
    @if (store.data(); as d) {
      @if (d.enabled) {
        <ds-card padding="md" class="tgc">
          @if (d.pending.length) {
            <div class="tgc__codes" role="status">
              @for (p of d.pending; track p.code) {
                <div class="tgc__code-row">
                  <div class="ds-caption">{{ 'telegram.connect.codeLabel' | translate }}</div>
                  <div class="tgc__code-line">
                    <div class="tgc__code ds-metric ds-tabular ds-mono">{{ spaced(p.code) }}</div>
                    <ds-button variant="secondary" size="sm" (click)="copyCode(p.code)">
                      <ds-icon ds-button-leading name="content_copy" [size]="16" />
                      {{ 'telegram.connect.copyCode' | translate }}
                    </ds-button>
                  </div>
                  <div class="ds-caption tgc__muted">
                    @if (p.requester) {
                      {{ 'telegram.connect.requestedBy' | translate: { who: p.requester } }} ·
                    }
                    {{ 'telegram.connect.validUntil' | translate: { time: (p.expiresAt | date:'HH:mm') } }}
                  </div>
                </div>
              }
              <p class="ds-hint tgc__muted tgc__warn">
                <ds-icon name="shield" [size]="14" />
                {{ 'telegram.connect.codeWarning' | translate }}
              </p>
            </div>
          }

          @if (!d.linked) {
            <div class="tgc__grid">
              <div class="tgc__main">
                <p class="tgc__lead">{{ 'telegram.connect.lead' | translate }}</p>
                <div class="tgc__handle">
                  <span class="ds-mono">&#64;{{ d.username }}</span>
                  <ds-button variant="ghost" size="sm" (click)="copy(d.username!)"
                             [ariaLabel]="'telegram.connect.copy' | translate">
                    <ds-icon ds-button-leading name="content_copy" [size]="16" />
                  </ds-button>
                </div>
                <ol class="tgc__steps">
                  <li>{{ 'telegram.connect.step1' | translate }}</li>
                  <li>
                    {{ 'telegram.connect.step2' | translate }}
                    <span class="tgc__email">
                      <span class="ds-mono">{{ email() }}</span>
                      <ds-button variant="ghost" size="sm" (click)="copyEmail()"
                                 [ariaLabel]="'telegram.connect.copyEmail' | translate">
                        <ds-icon ds-button-leading name="content_copy" [size]="14" />
                      </ds-button>
                    </span>
                  </li>
                  <li>{{ 'telegram.connect.step3' | translate }}</li>
                  <li>{{ 'telegram.connect.step4' | translate }}</li>
                </ol>
                <ds-button variant="primary" size="sm" [href]="d.link">
                  <ds-icon ds-button-leading name="open_in_new" [size]="16" />
                  {{ 'telegram.connect.open' | translate: { bot: '@' + d.username } }}
                </ds-button>
              </div>
              <figure class="tgc__qr">
                <ds-qr [value]="d.link!" [size]="148"
                       [label]="'telegram.connect.qrLabel' | translate: { bot: '@' + d.username }" />
                <figcaption class="ds-caption tgc__muted">{{ 'telegram.connect.qrHint' | translate }}</figcaption>
              </figure>
            </div>
          } @else {
            <div class="tgc__linked">
              <span class="tgc__state" [class.tgc__state--paused]="d.paused">
                <ds-icon [name]="d.paused ? 'pause_circle' : 'check_circle'" [size]="18" />
                {{ (d.paused ? 'telegram.connect.paused' : 'telegram.connect.active') | translate: { bot: '@' + d.username } }}
              </span>
              <p class="ds-hint tgc__muted">
                {{ (d.paused ? 'telegram.connect.pausedHint' : 'telegram.connect.activeHint') | translate }}
              </p>
              <div class="tgc__actions">
                <ds-button variant="secondary" size="sm" [href]="'https://t.me/' + d.username">
                  <ds-icon ds-button-leading name="open_in_new" [size]="16" />
                  {{ 'telegram.connect.openChat' | translate }}
                </ds-button>
                <ds-button variant="secondary" size="sm" [loading]="busy()" (click)="setPaused(!d.paused)">
                  <ds-icon ds-button-leading [name]="d.paused ? 'play_arrow' : 'pause'" [size]="16" />
                  {{ (d.paused ? 'telegram.connect.resume' : 'telegram.connect.pause') | translate }}
                </ds-button>
                <ds-button variant="ghost" size="sm" [disabled]="busy()" (click)="unlink()">
                  <ds-icon ds-button-leading name="link_off" [size]="16" />
                  {{ 'telegram.connect.unlink' | translate }}
                </ds-button>
              </div>
            </div>
          }
        </ds-card>
      }
    }
  `,
  styles: [`
    .tgc__codes {
      display: flex; flex-direction: column; gap: 0.75rem;
      padding: 0.875rem 1rem; margin-bottom: 1rem;
      background: var(--accent-soft);
      border: 1px solid var(--accent);
      border-radius: var(--radius-md);
    }
    .tgc__email { display: inline-flex; align-items: center; gap: 0.125rem; color: var(--text-primary); }
    .tgc__code-line { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1rem; }
    .tgc__code { font-size: 2rem; letter-spacing: 0.08em; color: var(--text-primary); user-select: all; }
    .tgc__warn { display: flex; gap: 0.375rem; align-items: flex-start; margin: 0; }
    .tgc__muted { color: var(--text-muted); }
    .tgc__grid { display: flex; flex-direction: column; gap: 1rem; }
    .tgc__lead { margin: 0 0 0.5rem; color: var(--text-secondary); }
    .tgc__handle {
      display: inline-flex; align-items: center; gap: 0.25rem;
      font-size: 1.125rem; font-weight: 600; color: var(--text-primary);
    }
    .tgc__steps {
      margin: 0.5rem 0 1rem; padding-left: 1.25rem;
      display: flex; flex-direction: column; gap: 0.25rem;
      color: var(--text-secondary); font-size: 0.875rem;
    }
    /* On a phone the button is the way in — you can't scan your own screen. */
    .tgc__qr { display: none; margin: 0; }
    .tgc__qr figcaption { margin-top: 0.375rem; text-align: center; max-width: 148px; }
    .tgc__state {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-weight: 500; color: var(--status-done-fg);
    }
    .tgc__state--paused { color: var(--text-muted); }
    .tgc__linked .tgc__muted { margin: 0.25rem 0 0.75rem; }
    .tgc__actions { display: flex; flex-wrap: wrap; gap: 0.5rem; }

    @media (min-width: 768px) {
      .tgc__grid { flex-direction: row; justify-content: space-between; align-items: flex-start; }
      .tgc__qr { display: block; flex: none; }
    }
  `]
})
export class TelegramConnectComponent implements OnInit {
  protected readonly store = inject(TelegramStore);
  private readonly translate = inject(TranslateService);
  private readonly confirm = inject(ConfirmService);
  private readonly toast = inject(ToastService);

  /** The caller's email, quoted in the "send your email" step. */
  readonly email = input('');
  protected readonly busy = signal(false);

  ngOnInit(): void {
    // Always refetch on open: a code may have been issued while the page
    // was closed and the realtime push was missed.
    this.store.refresh();
  }

  /** "123456" → "123 456" — easier to read off the screen. */
  protected spaced(code: string): string {
    return code.length === 6 ? code.slice(0, 3) + ' ' + code.slice(3) : code;
  }

  protected copy(username: string): void {
    this.copyWith('@' + username, 'telegram.connect.copied');
  }

  protected copyEmail(): void {
    const email = this.email();
    if (!email) return;
    this.copyWith(email, 'telegram.connect.emailCopied');
  }

  /** Copies the bare digits — the space in the display is only for reading. */
  protected copyCode(code: string): void {
    this.copyWith(code, 'telegram.connect.codeCopied');
  }

  private copyWith(text: string, doneKey: string): void {
    copyText(text).then((ok) => {
      if (ok) this.toast.success(this.translate.instant(doneKey));
    });
  }

  protected setPaused(paused: boolean): void {
    this.busy.set(true);
    this.store.setPaused(paused).subscribe({
      next: () => {
        this.busy.set(false);
        this.toast.success(this.translate.instant(paused ? 'telegram.connect.pausedToast' : 'telegram.connect.resumedToast'));
      },
      error: () => {
        this.busy.set(false);
        this.toast.danger(this.translate.instant('telegram.connect.error'));
      },
    });
  }

  protected async unlink(): Promise<void> {
    const ok = await this.confirm.ask({
      title: this.translate.instant('telegram.connect.unlinkTitle'),
      message: this.translate.instant('telegram.connect.unlinkBody'),
      confirmLabel: this.translate.instant('telegram.connect.unlink'),
      danger: true,
    });
    if (!ok) return;
    this.busy.set(true);
    this.store.unlink().subscribe({
      next: () => {
        this.busy.set(false);
        this.toast.success(this.translate.instant('telegram.connect.unlinkedToast'));
      },
      error: () => {
        this.busy.set(false);
        this.toast.danger(this.translate.instant('telegram.connect.error'));
      },
    });
  }
}
