import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { AdminMcp, AdminStore, McpGroups, McpPatch, OAuthClient } from '../../state/admin.store';
import { copyText } from '../../shared/clipboard';
import { ButtonComponent, PageComponent, IconComponent, SectionComponent, StatusDotComponent, ToastService } from '../../../ui';

/** A switch of the MCP endpoint, in the order the server checks them. */
interface McpSwitch {
  key: keyof AdminMcp;
  /** The yaml key that sets it, for whoever changes the configuration. */
  config: string;
}

const SWITCHES: readonly McpSwitch[] = [
  { key: 'enabled', config: 'mcp.enabled' },
  { key: 'workTasks', config: 'mcp.work_tasks' },
  { key: 'workTasksWrite', config: 'mcp.work_tasks_write' },
  { key: 'materials', config: 'mcp.materials' },
  { key: 'materialsWrite', config: 'mcp.materials_write' },
  { key: 'graphWrite', config: 'mcp.graph_write' },
];

/**
 * The MCP endpoint for outside AI agents: the address a connector is given,
 * which tool groups are switched on (server configuration, shown here), and
 * every OAuth client that has registered — registration is open, so the list
 * only grows and is worth a look now and then.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-mcp',
  imports: [AdminReadComponent, DatePipe, TranslateModule, ButtonComponent, PageComponent, IconComponent, SectionComponent, StatusDotComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminOverview.tiles.mcp' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading() || saving()">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
      </ds-button>

      <op-admin-read [read]="systemRead" source="adminOverview.tiles.mcp" />
      @if (systemRead.state() === 'ready' && mcp(); as m) {
        <ds-section [heading]="'adminMcp.switches' | translate">
          <div class="ds-table-wrap">
            <table class="ds-table">
              <tbody>
                @if (m.endpoint) {
                  <tr>
                    <th scope="row">{{ 'adminMcp.endpoint' | translate }}</th>
                    <td colspan="2">
                      <span class="ds-mono mc__url">{{ m.endpoint }}</span>
                      <button type="button" class="mc__icon-btn" (click)="copy(m.endpoint)"
                              [attr.aria-label]="'adminMcp.copy' | translate" [title]="'adminMcp.copy' | translate">
                        <ds-icon name="content_copy" [size]="16" />
                      </button>
                    </td>
                  </tr>
                }
                @for (s of switches; track s.key) {
                  <tr>
                    <th scope="row">
                      {{ 'adminMcp.flags.' + s.key | translate }}
                      <span class="ds-table__sub ds-mono">{{ s.config }}</span>
                    </th>
                    <td>
                      <span class="mc__state">
                        <ds-status-dot [state]="m[s.key] ? 'ok' : 'off'" />
                        {{ (m[s.key] ? 'adminMcp.on' : 'adminMcp.off') | translate }}
                      </span>
                    </td>
                    <td class="ds-table__mark ds-hide-phone">
                      @if (s.key !== 'enabled' && m.enabled) {
                        <ds-button variant="secondary" size="sm" [disabled]="saving() || needsRead(m, s.key)" (click)="toggle(s.key, !m[s.key])"
                                   [title]="needsRead(m, s.key) ? ('adminMcp.needsRead' | translate) : ''">
                          {{ (m[s.key] ? 'integrations.settings.welcomeMail.turnOff' : 'integrations.settings.welcomeMail.turnOn') | translate }}
                        </ds-button>
                      }
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <div class="mc__source">
            @if (m.custom) {
              <span>{{ 'adminMcp.custom' | translate: { groups: defaultsText(m) } }}</span>
              <ds-button class="ds-hide-phone" variant="ghost" size="sm" [disabled]="saving()" (click)="patch({ reset: true })">
                <ds-icon ds-button-leading name="settings_backup_restore" [size]="16" />
                {{ 'adminTelegram.settings.reset' | translate }}
              </ds-button>
            } @else {
              <span>{{ 'adminTelegram.settings.fromConfig' | translate }}</span>
            }
          </div>
          <p class="mc__note">{{ 'adminMcp.note' | translate }}</p>
        </ds-section>
      }

      <ds-section [heading]="('adminMcp.clients' | translate) + (clientsRead.state() === 'ready' ? ' · ' + clients().length : '')">
        <op-admin-read [read]="clientsRead" source="adminMcp.clients" />
        @if (clientsRead.state() === 'ready' && !clients().length) {
          <p class="mc__muted">{{ 'adminMcp.noClients' | translate }}</p>
        } @else if (clientsRead.state() === 'ready') {
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'adminMcp.col.name' | translate }}</th>
                  <th>{{ 'adminMcp.col.redirects' | translate }}</th>
                  <th>{{ 'adminMcp.col.registered' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (c of clients(); track c.id) {
                  <tr>
                    <td>
                      {{ c.name || ('adminMcp.unnamed' | translate) }}
                      <span class="ds-table__sub ds-mono">{{ c.id }}</span>
                    </td>
                    <td>
                      <div class="mc__uris">
                        @for (u of c.redirectUris; track u) {
                          <span class="ds-mono">{{ u }}</span>
                        }
                      </div>
                    </td>
                    <td class="ds-tabular">{{ c.createdAt | date: 'dd.MM.yyyy HH:mm' }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <p class="mc__note">{{ 'adminMcp.clientsNote' | translate }}</p>
        }
      </ds-section>
    </ds-page>
  `,
  styles: [`
    .mc__state { display: inline-flex; align-items: center; gap: 0.375rem; }
    .mc__url { overflow-wrap: anywhere; }
    .mc__uris { display: flex; flex-direction: column; gap: 0.125rem; font-size: 0.75rem; overflow-wrap: anywhere; }
    .mc__source { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1rem; margin-top: 0.5rem; color: var(--text-muted); font-size: 0.75rem; }
    .mc__note { margin: 0.5rem 0 0; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
    .mc__muted { margin: 0; color: var(--text-muted); }
    .mc__icon-btn {
      display: inline-flex; align-items: center; justify-content: center; vertical-align: middle;
      width: 2rem; height: 2rem; margin-left: 0.25rem; border: 0; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary); cursor: pointer;
    }
    .mc__icon-btn:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .mc__icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
  `]
})
export class McpComponent implements OnInit {
  private readonly admin = inject(AdminStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly switches = SWITCHES;
  protected readonly systemRead = new AdminRead();
  protected readonly clientsRead = new AdminRead();
  protected readonly loading = computed(() => this.systemRead.state() === 'loading' || this.clientsRead.state() === 'loading');
  protected readonly guard = new AdminDraft(() => false, () => this.saving());
  protected readonly clients = signal<OAuthClient[]>([]);
  protected readonly mcp = computed(() => this.admin.system()?.mcp ?? null);

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  ngOnInit(): void { this.load(); }

  load(): void {
    if (this.saving()) return;
    this.refreshSystem();
    this.clientsRead.load(() => this.admin.loadOAuthClients(), (clients) => this.clients.set(clients));
  }

  private refreshSystem(): void {
    this.systemRead.load(() => this.admin.loadSystem(), () => {});
  }

  protected readonly saving = signal(false);

  /** A write group can't be switched on while its read group is off. */
  protected needsRead(m: AdminMcp, key: keyof AdminMcp): boolean {
    return (key === 'workTasksWrite' && !m.workTasks && !m.workTasksWrite)
      || (key === 'materialsWrite' && !m.materials && !m.materialsWrite);
  }

  protected toggle(key: keyof AdminMcp, on: boolean): void {
    this.patch({ [key]: on } as McpPatch);
  }

  protected patch(p: McpPatch): void {
    this.saving.set(true);
    this.admin.patchMcp(p).subscribe({
      next: () => {
        this.saving.set(false);
        this.refreshSystem();
        this.toast.success(this.translate.instant('adminMcp.saved'));
      },
      error: () => {
        this.saving.set(false);
        this.toast.danger(this.translate.instant('integrations.toast.saveFailed'));
      },
    });
  }

  /** The configuration's groups that are on, named. */
  protected defaultsText(m: AdminMcp): string {
    const on = (Object.keys(m.defaults) as (keyof McpGroups)[]).filter((k) => m.defaults[k]);
    return on.length ? on.map((k) => this.translate.instant('adminMcp.flags.' + k)).join(', ') : this.translate.instant('adminMcp.none');
  }

  protected copy(text: string): void {
    copyText(text).then((ok) => ok
      ? this.toast.success(this.translate.instant('adminMcp.copied'))
      : this.toast.warning(this.translate.instant('integrations.toast.copyFailed')));
  }
}
