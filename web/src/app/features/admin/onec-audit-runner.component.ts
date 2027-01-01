import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { IntegrationsStore } from '../../state/integrations.store';
import { copyText } from '../../shared/clipboard';
import {
  ButtonComponent, PageComponent, IconComponent, InputComponent, ModalComponent, SectionComponent,
  StatusDotComponent, ToastService,
} from '../../../ui';

/**
 * The 1C audit agent's run journal as its server-side wrapper writes it:
 * the machine route, its own key (shown once on rotation, like the 1C key)
 * and the agent account the runs are written as.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-onec-audit-runner',
  imports: [
    AdminReadComponent, DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, InputComponent, ModalComponent, SectionComponent,
    StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminOnecAuditRunner.title' | translate">

      <op-admin-read [read]="settingsRead" source="adminOnecAuditRunner.runs" />
      @if (settingsRead.state() === 'ready') {
        <ds-section [heading]="'adminOnecAuditRunner.runs' | translate">
          <div class="ds-table-wrap">
            <table class="ds-table">
              <tbody>
                <tr>
                  <td class="ar__setting">
                    {{ 'adminOnecAuditRunner.endpoint' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'adminOnecAuditRunner.endpointHint' | translate }}</span>
                  </td>
                  <td colspan="2"><span class="ds-mono ar__url">{{ endpoint }}</span></td>
                </tr>
                <tr>
                  <td class="ar__setting">
                    {{ 'adminOnecAuditRunner.key' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'adminOnecAuditRunner.keyHint' | translate }}</span>
                  </td>
                  <td>
                    <span class="ar__state">
                      <ds-status-dot [state]="keyConfigured() ? 'ok' : 'fail'" />
                      {{ (keyConfigured() ? 'integrations.settings.apiKey.set' : 'integrations.settings.apiKey.missing') | translate }}
                    </span>
                    @if (store.settings()?.onecAuditRunnerKeyRotatedBy) {
                      <span class="ds-table__sub">
                        {{ store.settings()?.onecAuditRunnerKeyRotatedBy }}
                        @if (store.settings()?.onecAuditRunnerKeyRotatedAt) { · {{ store.settings()?.onecAuditRunnerKeyRotatedAt | date: 'dd.MM.yyyy HH:mm' }} }
                      </span>
                    }
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving()" (click)="confirmRotate.set(true)">
                      <ds-icon ds-button-leading name="key" [size]="16" />
                      {{ (keyConfigured() ? 'integrations.settings.apiKey.rotate' : 'integrations.settings.apiKey.generate') | translate }}
                    </ds-button>
                  </td>
                </tr>
                <tr>
                  <td class="ar__setting">
                    {{ 'adminOnecAuditRunner.account' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'adminOnecAuditRunner.accountHint' | translate }}</span>
                  </td>
                  <td>
                    <span class="ar__state">
                      <ds-status-dot [state]="account() ? 'ok' : 'fail'" />
                      @if (account()) {
                        <span class="ds-mono">{{ account() }}</span>
                      } @else {
                        {{ 'adminOnecAuditRunner.accountUnset' | translate }}
                      }
                    </span>
                    <div class="ar__edit ds-hide-phone">
                      <ds-input [disabled]="saving()" size="sm" type="email" autocomplete="off"
                                [ariaLabel]="'adminOnecAuditRunner.account' | translate"
                                [placeholder]="'adminOnecAuditRunner.accountPlaceholder' | translate"
                                [error]="accountError()"
                                [ngModel]="email()" (valueChange)="email.set($event); accountError.set('')" />
                    </div>
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving() || !emailDirty()" (click)="saveEmail()">
                      {{ 'adminOnecAuditRunner.save' | translate }}
                    </ds-button>
                  </td>
                </tr>
                <tr>
                  <td class="ar__setting">{{ 'adminOnecAuditRunner.section' | translate }}</td>
                  <td colspan="2"><a class="ar__link" routerLink="/onec-audit">{{ 'adminOnecAuditRunner.sectionLink' | translate }}</a></td>
                </tr>
              </tbody>
            </table>
          </div>
        </ds-section>
      }
    </ds-page>

    <ds-modal [open]="confirmRotate()" size="sm" [ariaLabel]="'integrations.settings.apiKey.rotate' | translate"
              (closed)="!saving() && confirmRotate.set(false)">
      <div class="ar__modal">
        <h2 class="ds-h3 ar__modal-title">{{ 'integrations.settings.apiKey.confirmTitle' | translate }}</h2>
        <p class="ar__modal-body">
          {{ (keyConfigured() ? 'adminOnecAuditRunner.confirmRotate' : 'adminOnecAuditRunner.confirmGenerate') | translate }}
        </p>
        <div class="ar__modal-actions">
          <ds-button variant="ghost" size="sm" [disabled]="saving()" (click)="confirmRotate.set(false)">{{ 'common.cancel' | translate }}</ds-button>
          <ds-button variant="danger" size="sm" [disabled]="saving()" (click)="rotate()">
            {{ 'integrations.settings.apiKey.confirmAction' | translate }}
          </ds-button>
        </div>
      </div>
    </ds-modal>

    <ds-modal [open]="issuedKey() !== null" size="md" [closeOnScrim]="false"
              [ariaLabel]="'integrations.settings.apiKey.issuedTitle' | translate">
      <div class="ar__modal">
        <h2 class="ds-h3 ar__modal-title">{{ 'integrations.settings.apiKey.issuedTitle' | translate }}</h2>
        <p class="ar__modal-body">{{ 'adminOnecAuditRunner.issuedBody' | translate }}</p>
        <div class="ar__key ds-mono">{{ issuedKey() }}</div>
        <div class="ar__modal-actions">
          <ds-button variant="secondary" size="sm" (click)="copyKey()">
            <ds-icon ds-button-leading name="content_copy" [size]="18" />
            {{ 'integrations.settings.apiKey.copy' | translate }}
          </ds-button>
          <ds-button variant="primary" size="sm" (click)="issuedKey.set(null)">
            {{ 'integrations.settings.apiKey.stored' | translate }}
          </ds-button>
        </div>
      </div>
    </ds-modal>
  `,
  styles: [`
    :host { display: block; container-type: inline-size; }
    @container (max-width: 44rem) {
      .ar__setting .ds-table__sub { display: none; }
      td.ar__setting { min-width: 6rem; }
      span.ar__state { white-space: normal; overflow-wrap: anywhere; }
    }
    .ar__state { display: inline-flex; align-items: center; gap: 0.375rem; white-space: nowrap; }
    .ar__setting { font-weight: 600; }
    .ar__setting .ds-table__sub { font-weight: 400; max-width: 70ch; }
    .ar__edit { margin-top: 0.5rem; max-width: 24rem; }
    .ar__url { word-break: break-all; font-size: 0.8125rem; }
    .ar__link { color: var(--accent); text-decoration: none; }
    .ar__link:hover { text-decoration: underline; }
    .ar__modal { padding: 1.25rem; }
    .ar__modal-title { margin: 0 0 0.5rem; }
    .ar__modal-body { margin: 0 0 1rem; color: var(--text-secondary); font-size: 0.875rem; }
    .ar__modal-actions { display: flex; justify-content: flex-end; gap: 0.5rem; flex-wrap: wrap; }
    .ar__key {
      background: var(--surface-sunken); border-radius: var(--radius-md);
      padding: 0.75rem; margin-bottom: 1rem;
      font-size: 0.9375rem; word-break: break-all; user-select: all;
    }
  `]
})
export class OnecAuditRunnerComponent implements OnInit {
  readonly store = inject(IntegrationsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  readonly endpoint = `${location.origin}/api/v1/integrations/onec-audit/runs`;
  readonly confirmRotate = signal(false);
  readonly issuedKey = signal<string | null>(null);
  readonly saving = signal(false);
  readonly email = signal('');
  readonly accountError = signal('');
  readonly keyConfigured = computed(() => this.store.settings()?.onecAuditRunnerKeyConfigured ?? false);
  readonly account = computed(() => this.store.settings()?.onecAuditRunnerEmail ?? '');
  readonly emailDirty = computed(() => this.email().trim().toLowerCase() !== this.account());

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  readonly settingsRead = new AdminRead();
  protected readonly guard = new AdminDraft(
    () => this.settingsRead.state() === 'ready' && this.emailDirty(),
    () => this.saving() || this.issuedKey() !== null,
  );

  ngOnInit(): void {
    this.settingsRead.load(() => this.store.loadSettings(), (s) => this.email.set(s.onecAuditRunnerEmail ?? ''));
  }

  rotate(): void {
    if (this.settingsRead.state() !== 'ready' || this.saving() || this.issuedKey() !== null) return;
    this.saving.set(true);
    this.store.rotateOnecAuditRunnerKey().subscribe({
      next: (r) => {
        this.saving.set(false);
        this.confirmRotate.set(false);
        this.issuedKey.set(r.apiKey);
      },
      error: () => { this.saving.set(false); this.failed(); }
    });
  }

  saveEmail(): void {
    if (this.settingsRead.state() !== 'ready' || this.saving() || !this.emailDirty()) return;
    this.saving.set(true);
    this.store.setOnecAuditRunnerEmail(this.email().trim()).subscribe({
      next: (s) => {
        this.saving.set(false);
        this.email.set(s.onecAuditRunnerEmail ?? '');
        this.toast.success(this.translate.instant('adminOnecAuditRunner.saved'));
      },
      error: (e: HttpErrorResponse) => {
        this.saving.set(false);
        if (e.status === 422) {
          this.accountError.set(this.translate.instant('adminOnecAuditRunner.invalidAccount'));
        } else {
          this.failed();
        }
      }
    });
  }

  copyKey(): void {
    const key = this.issuedKey();
    if (!key) return;
    copyText(key).then((ok) => ok
      ? this.toast.success(this.translate.instant('integrations.toast.copied'))
      : this.toast.warning(this.translate.instant('integrations.toast.copyFailed')));
  }

  private failed(): void {
    this.toast.danger(this.translate.instant('integrations.toast.saveFailed'));
  }
}
