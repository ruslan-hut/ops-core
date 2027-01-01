import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { IntegrationsStore } from '../../state/integrations.store';
import { copyText } from '../../shared/clipboard';
import {
  ButtonComponent, PageComponent, IconComponent, ModalComponent, SectionComponent, StatusDotComponent, ToastService,
} from '../../../ui';

/**
 * The office PCs' cleanup reports: where the script posts, and its key —
 * a key of its own, not 1C's, since it sits in a file the PC's user can
 * read. Shown once on rotation, like the 1C key. The PCs themselves are in
 * the security section.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-workstations',
  imports: [
    AdminReadComponent, DatePipe, RouterLink, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, ModalComponent, SectionComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminWorkstations.title' | translate">

      <op-admin-read [read]="settingsRead" source="adminWorkstations.reports" />
      @if (settingsRead.state() === 'ready') {
        <ds-section [heading]="'adminWorkstations.reports' | translate">
          <div class="ds-table-wrap">
            <table class="ds-table">
              <tbody>
                <tr>
                  <td class="aw__setting">
                    {{ 'adminWorkstations.endpoint' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'adminWorkstations.endpointHint' | translate }}</span>
                  </td>
                  <td colspan="2"><span class="ds-mono aw__url">{{ endpoint }}</span></td>
                </tr>
                <tr>
                  <td class="aw__setting">
                    {{ 'adminWorkstations.key' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'adminWorkstations.keyHint' | translate }}</span>
                  </td>
                  <td>
                    <span class="aw__state">
                      <ds-status-dot [state]="keyConfigured() ? 'ok' : 'fail'" />
                      {{ (keyConfigured() ? 'integrations.settings.apiKey.set' : 'integrations.settings.apiKey.missing') | translate }}
                    </span>
                    @if (store.settings()?.workstationKeyRotatedBy) {
                      <span class="ds-table__sub">
                        {{ store.settings()?.workstationKeyRotatedBy }}
                        @if (store.settings()?.workstationKeyRotatedAt) { · {{ store.settings()?.workstationKeyRotatedAt | date: 'dd.MM.yyyy HH:mm' }} }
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
                  <td class="aw__setting">{{ 'adminWorkstations.notice' | translate }}</td>
                  <td colspan="2">
                    <a class="aw__link" routerLink="/admin/integrations/notices">{{ 'adminWorkstations.noticeLink' | translate }}</a>
                    <span class="ds-table__sub">{{ 'adminWorkstations.noticeHint' | translate }}</span>
                  </td>
                </tr>
                <tr>
                  <td class="aw__setting">{{ 'adminWorkstations.pcs' | translate }}</td>
                  <td colspan="2"><a class="aw__link" routerLink="/security">{{ 'adminWorkstations.pcsLink' | translate }}</a></td>
                </tr>
              </tbody>
            </table>
          </div>
        </ds-section>
      }
    </ds-page>

    <ds-modal [open]="confirmRotate()" size="sm" [ariaLabel]="'integrations.settings.apiKey.rotate' | translate"
              (closed)="!saving() && confirmRotate.set(false)">
      <div class="aw__modal">
        <h2 class="ds-h3 aw__modal-title">{{ 'integrations.settings.apiKey.confirmTitle' | translate }}</h2>
        <p class="aw__modal-body">
          {{ (keyConfigured() ? 'adminWorkstations.confirmRotate' : 'adminWorkstations.confirmGenerate') | translate }}
        </p>
        <div class="aw__modal-actions">
          <ds-button variant="ghost" size="sm" [disabled]="saving()" (click)="confirmRotate.set(false)">{{ 'common.cancel' | translate }}</ds-button>
          <ds-button variant="danger" size="sm" [disabled]="saving()" (click)="rotate()">
            {{ 'integrations.settings.apiKey.confirmAction' | translate }}
          </ds-button>
        </div>
      </div>
    </ds-modal>

    <ds-modal [open]="issuedKey() !== null" size="md" [closeOnScrim]="false"
              [ariaLabel]="'integrations.settings.apiKey.issuedTitle' | translate">
      <div class="aw__modal">
        <h2 class="ds-h3 aw__modal-title">{{ 'integrations.settings.apiKey.issuedTitle' | translate }}</h2>
        <p class="aw__modal-body">{{ 'adminWorkstations.issuedBody' | translate }}</p>
        <div class="aw__key ds-mono">{{ issuedKey() }}</div>
        <div class="aw__modal-actions">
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
      .aw__setting .ds-table__sub { display: none; }
      td.aw__setting { min-width: 6rem; }
      span.aw__state { white-space: normal; overflow-wrap: anywhere; }
    }
    .aw__state { display: inline-flex; align-items: center; gap: 0.375rem; white-space: nowrap; }
    .aw__setting { font-weight: 600; }
    .aw__setting .ds-table__sub { font-weight: 400; max-width: 70ch; }
    .aw__url { word-break: break-all; font-size: 0.8125rem; }
    .aw__link { color: var(--accent); text-decoration: none; }
    .aw__link:hover { text-decoration: underline; }
    .aw__modal { padding: 1.25rem; }
    .aw__modal-title { margin: 0 0 0.5rem; }
    .aw__modal-body { margin: 0 0 1rem; color: var(--text-secondary); font-size: 0.875rem; }
    .aw__modal-actions { display: flex; justify-content: flex-end; gap: 0.5rem; flex-wrap: wrap; }
    .aw__key {
      background: var(--surface-sunken); border-radius: var(--radius-md);
      padding: 0.75rem; margin-bottom: 1rem;
      font-size: 0.9375rem; word-break: break-all; user-select: all;
    }
  `]
})
export class WorkstationsAdminComponent implements OnInit {
  readonly store = inject(IntegrationsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  readonly endpoint = `${location.origin}/api/v1/integrations/workstations/cleanup-runs`;
  readonly confirmRotate = signal(false);
  readonly issuedKey = signal<string | null>(null);
  readonly saving = signal(false);
  readonly keyConfigured = computed(() => this.store.settings()?.workstationKeyConfigured ?? false);

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  readonly settingsRead = new AdminRead();
  protected readonly guard = new AdminDraft(
    () => false,
    () => this.saving() || this.issuedKey() !== null,
  );

  ngOnInit(): void {
    this.settingsRead.load(() => this.store.loadSettings(), () => {});
  }

  rotate(): void {
    if (this.settingsRead.state() !== 'ready' || this.saving() || this.issuedKey() !== null) return;
    this.saving.set(true);
    this.store.rotateWorkstationKey().subscribe({
      next: (r) => {
        this.saving.set(false);
        this.confirmRotate.set(false);
        this.issuedKey.set(r.apiKey);
      },
      error: () => { this.saving.set(false); this.failed(); }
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
