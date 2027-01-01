import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable } from 'rxjs';

import { AdminMail, AdminStore, MailPatch } from '../../state/admin.store';
import { IntegrationsStore } from '../../state/integrations.store';
import {
  ButtonComponent, PageComponent, IconComponent, InputComponent, SectionComponent, StatusDotComponent, ToastService,
} from '../../../ui';

/** The sender fields as being typed; null = showing the ones in force. */
interface SenderDraft {
  senderEmail: string;
  senderName: string;
  replyTo: string;
}

/**
 * Outgoing mail: whether it goes out, through what key, from whom — set here
 * over the server configuration (mailer.*), which stays the default. The
 * Brevo key is write-only: the page says where it comes from, never what it
 * is. A test message to oneself checks the whole chain. The welcome-mail
 * switch lives with the 1C feed that triggers it.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-mail',
  imports: [
    AdminReadComponent, DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, InputComponent, SectionComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminOverview.tiles.mail' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading() || saving() || testing()">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
      </ds-button>

      <op-admin-read [read]="systemRead" source="adminOverview.tiles.mail" />
      @if (systemRead.state() === 'ready' && mail(); as m) {
        <ds-section [heading]="'adminMail.stateTitle' | translate">
          <div class="ds-table-wrap">
            <table class="ds-table">
              <tbody>
                <tr>
                  <th scope="row">{{ 'adminMail.state' | translate }}</th>
                  <td>
                    <span class="ml__state">
                      <ds-status-dot [state]="m.enabled ? 'ok' : m.switch ? 'warn' : 'off'" />
                      {{ (m.enabled ? 'adminMail.on' : m.switch ? 'adminMail.noKey' : 'adminMail.off') | translate }}
                    </span>
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving()" (click)="patch({ enabled: !m.switch })">
                      {{ (m.switch ? 'integrations.settings.welcomeMail.turnOff' : 'integrations.settings.welcomeMail.turnOn') | translate }}
                    </ds-button>
                  </td>
                </tr>
                <tr>
                  <th scope="row">{{ 'adminMail.provider' | translate }}</th>
                  <td class="ds-mono" colspan="2">{{ m.provider || '—' }}</td>
                </tr>
                <tr>
                  <th scope="row">{{ 'adminMail.key' | translate }}</th>
                  <td>
                    {{ 'adminMail.keySource.' + m.keySource | translate }}
                    @if (m.keySource === 'portal' && m.keySetBy) {
                      <span class="ds-table__sub">{{ m.keySetBy }} · {{ m.keySetAt | date: 'dd.MM.yyyy HH:mm' }}</span>
                    }
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    @if (m.keySource === 'portal') {
                      <ds-button variant="ghost" size="sm" [disabled]="saving()" (click)="setKey('')">
                        {{ (m.defaults.keySet ? 'adminMail.keyToConfig' : 'adminMail.keyRemove') | translate }}
                      </ds-button>
                    }
                  </td>
                </tr>
                <tr>
                  <th scope="row">{{ 'adminMail.welcome' | translate }}</th>
                  <td colspan="2">
                    <op-admin-read [read]="welcomeRead" source="adminMail.welcome" />
                    @if (welcomeRead.state() === 'ready') {
                      <span class="ml__state">
                        <ds-status-dot [state]="welcomeState()" />
                        {{ 'integrations.settings.welcomeMail.' + (welcome() ? 'on' : 'off') | translate }}
                      </span>
                    }
                    <a class="ml__link" routerLink="/admin/integrations/onec">{{ 'adminMail.welcomeWhere' | translate }}</a>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="ml__actions ds-hide-phone">
            <ds-button variant="secondary" size="sm" [disabled]="!m.enabled || testing()" [loading]="testing()" (click)="test()">
              <ds-icon ds-button-leading name="forward_to_inbox" [size]="16" />
              {{ 'adminMail.test' | translate }}
            </ds-button>
          </div>
        </ds-section>

        <ds-section class="ds-hide-phone" [heading]="'adminMail.senderTitle' | translate">
          <div class="ml__form" [attr.inert]="saving() ? '' : null">
            <ds-input [label]="'adminMail.sender' | translate" [help]="'adminMail.senderHelp' | translate"
                      [ngModel]="draft().senderEmail" (valueChange)="edit('senderEmail', $event)" />
            <ds-input [label]="'adminMail.senderName' | translate"
                      [ngModel]="draft().senderName" (valueChange)="edit('senderName', $event)" />
            <ds-input [label]="'adminMail.replyTo' | translate" [help]="'adminMail.replyToHelp' | translate"
                      [ngModel]="draft().replyTo" (valueChange)="edit('replyTo', $event)" />
          </div>
          <div class="ml__actions">
            <ds-button variant="primary" size="sm" [disabled]="saving() || !senderDirty()" (click)="saveSender()">
              {{ 'integrations.guide.save' | translate }}
            </ds-button>
          </div>

          <div class="ml__key">
            <ds-input [disabled]="saving()" type="password" [label]="'adminMail.newKey' | translate" [help]="'adminMail.newKeyHelp' | translate"
                      [placeholder]="'adminMail.newKeyPlaceholder' | translate"
                      [ngModel]="keyInput()" (valueChange)="keyInput.set($event)" />
            <ds-button variant="secondary" size="sm" [disabled]="saving() || !keyInput().trim()" (click)="setKey(keyInput())">
              <ds-icon ds-button-leading name="key" [size]="16" />
              {{ 'adminMail.saveKey' | translate }}
            </ds-button>
          </div>
        </ds-section>

        <div class="ml__source">
          @if (m.custom) {
            <span>{{ 'adminMail.custom' | translate: { state: (m.defaults.enabled ? 'adminMail.on' : 'adminMail.off') | translate, sender: m.defaults.sender || '—' } }}</span>
            <ds-button class="ds-hide-phone" variant="ghost" size="sm" [disabled]="saving() || senderDirty() || !!keyInput()" (click)="patch({ reset: true })">
              <ds-icon ds-button-leading name="settings_backup_restore" [size]="16" />
              {{ 'adminTelegram.settings.reset' | translate }}
            </ds-button>
          } @else {
            <span>{{ 'adminTelegram.settings.fromConfig' | translate }}</span>
          }
        </div>
        <p class="ml__note">{{ 'adminMail.note' | translate }}</p>
      }
    </ds-page>
  `,
  styles: [`
    .ml__state { display: inline-flex; align-items: center; gap: 0.375rem; }
    .ml__link { margin-left: 0.75rem; color: var(--accent); font-size: 0.75rem; }
    .ml__actions { display: flex; flex-wrap: wrap; gap: 0.5rem; margin-top: 0.75rem; }
    .ml__form { display: grid; grid-template-columns: 1fr; gap: 0.75rem; max-width: 56rem; }
    @media (min-width: 1024px) { .ml__form { grid-template-columns: repeat(3, 1fr); } }
    .ml__key { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 0.75rem; margin-top: 1.25rem; max-width: 36rem; }
    .ml__key ds-input { flex: 1 1 18rem; }
    .ml__source { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1rem; color: var(--text-muted); font-size: 0.75rem; }
    .ml__note { margin: 0; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
    .ml__muted { margin: 0; color: var(--text-muted); }
  `]
})
export class MailComponent implements OnInit {
  private readonly admin = inject(AdminStore);
  private readonly integrations = inject(IntegrationsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly systemRead = new AdminRead();
  protected readonly welcomeRead = new AdminRead();
  protected readonly loading = computed(() => this.systemRead.state() === 'loading' || this.welcomeRead.state() === 'loading');
  protected readonly guard = new AdminDraft(() => this.senderDirty() || !!this.keyInput(), () => this.saving() || this.testing());
  protected readonly saving = signal(false);
  protected readonly testing = signal(false);
  protected readonly keyInput = signal('');
  private readonly senderDraft = signal<Partial<SenderDraft> | null>(null);

  protected readonly mail = computed(() => this.admin.system()?.mail ?? null);
  protected readonly welcome = computed(() => this.integrations.settings()?.onecWelcomeMail ?? false);
  /** A welcome mail switched on with no mail going out is mail lost. */
  protected readonly welcomeState = computed(() =>
    !this.welcome() ? 'off' : this.mail()?.enabled ? 'ok' : 'warn');

  protected readonly draft = computed<SenderDraft>(() => ({ ...this.inForce(this.mail()), ...this.senderDraft() }));
  protected readonly senderDirty = computed(() => {
    const d = this.draft();
    const f = this.inForce(this.mail());
    return d.senderEmail.trim() !== f.senderEmail || d.senderName.trim() !== f.senderName || d.replyTo.trim() !== f.replyTo;
  });

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  ngOnInit(): void { this.load(); }

  load(): void {
    if (this.saving() || this.testing()) return;
    this.refreshSystem();
    this.welcomeRead.load(() => this.integrations.loadSettings(), () => {});
  }

  private refreshSystem(): void {
    this.systemRead.load(() => this.admin.loadSystem(), () => {});
  }

  private inForce(m: AdminMail | null): SenderDraft {
    return { senderEmail: m?.sender ?? '', senderName: m?.senderName ?? '', replyTo: m?.replyTo ?? '' };
  }

  protected edit(field: keyof SenderDraft, value: string): void {
    const edits = { ...this.senderDraft(), [field]: value };
    if (value === this.inForce(this.mail())[field]) delete edits[field];
    this.senderDraft.set(edits);
  }

  protected saveSender(): void {
    const d = this.draft();
    this.run(this.admin.patchMail({ senderEmail: d.senderEmail, senderName: d.senderName, replyTo: d.replyTo }),
      'adminMail.saved', () => this.senderDraft.set(null));
  }

  /** A switch or a reset: a reset also drops what is being typed. */
  protected patch(p: MailPatch): void {
    this.run(this.admin.patchMail(p), 'adminMail.saved', () => {
      if (p.reset) {
        this.senderDraft.set(null);
        this.keyInput.set('');
      }
    });
  }

  protected setKey(key: string): void {
    this.run(this.admin.setMailKey(key.trim()), key.trim() ? 'adminMail.keySaved' : 'adminMail.keyRemoved',
      () => this.keyInput.set(''));
  }

  /** Runs one save; on success clears only what that save sent. */
  private run(op: Observable<unknown>, okKey: string, clear: () => void): void {
    this.saving.set(true);
    op.subscribe({
      next: () => {
        this.saving.set(false);
        this.refreshSystem();
        clear();
        this.toast.success(this.translate.instant(okKey));
      },
      error: (e) => {
        this.saving.set(false);
        this.toast.danger(this.errorText(e));
      },
    });
  }

  /** The server names the field it refused; an unknown one reads as a plain failure. */
  private errorText(e: any): string {
    const field = e?.error?.details?.field;
    const key = field ? 'adminMail.invalid.' + field : e?.error?.code === 'invalid_key' ? 'adminMail.invalid.key' : '';
    const text = key ? this.translate.instant(key) : key;
    return key && text !== key ? text : this.translate.instant('integrations.toast.saveFailed');
  }

  protected test(): void {
    this.testing.set(true);
    this.admin.testMail().subscribe({
      next: (r) => {
        this.testing.set(false);
        this.toast.success(this.translate.instant('adminMail.testSent', { to: r.sentTo }));
      },
      error: (e) => {
        this.testing.set(false);
        this.toast.danger(this.translate.instant('adminMail.testFailed', { reason: e?.error?.message ?? '' }));
      },
    });
  }
}
