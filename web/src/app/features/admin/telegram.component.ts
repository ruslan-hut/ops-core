import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { bindQueryParams } from '../../core/list-query';
import { TranslationService } from '../../core/i18n/translation.service';
import { AuthUser } from '../../shared/models';
import { AdminStore, TelegramPatch } from '../../state/admin.store';
import { UsersStore } from '../../state/users.store';
import {
  ButtonComponent, ConfirmService, PageComponent, IconComponent, SearchBoxComponent, SectionComponent,
  SelectComponent, StatusDotComponent, ToastService, matchesQuery,
} from '../../../ui';
import { DsHealth } from '../../../ui/primitives/status-dot.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { POLL_STALE_MS } from './overview';

/** Which people the subscriber table shows. */
type TgFilter = 'linked' | 'paused' | 'unlinked' | 'all';

/**
 * The Telegram bot in one place: is it receiving, what failed last, how it is
 * configured, and everyone who can sign in with their link — linked, paused
 * or not linked yet — with pause and unlink in the row. The settings come
 * from the server's configuration and are shown, not edited, here.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-telegram',
  imports: [
    AdminReadComponent, DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, SearchBoxComponent, SectionComponent, SelectComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminOverview.tiles.telegram' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading() || saving() || !!busy()">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
      </ds-button>

      <op-admin-read [read]="systemRead" source="adminTelegram.bot.title" />
      <ds-section [heading]="'adminTelegram.bot.title' | translate">
        @if (systemRead.state() === 'ready' && bot(); as b) {
          @if (!b.enabled) {
            <p class="tgp__muted"><ds-status-dot state="off" /> {{ 'adminTelegram.bot.disabled' | translate }}</p>
          } @else {
            <div class="ds-table-wrap">
              <table class="ds-table">
                <tbody>
                  <tr>
                    <th scope="row">{{ 'adminTelegram.bot.state' | translate }}</th>
                    <td>
                      <span class="tgp__state">
                        <ds-status-dot [state]="botState()" />
                        {{ 'adminTelegram.bot.states.' + botState() | translate }}
                      </span>
                    </td>
                  </tr>
                  <tr>
                    <th scope="row">{{ 'adminTelegram.bot.name' | translate }}</th>
                    <td class="ds-mono">&#64;{{ b.username }}</td>
                  </tr>
                  <tr>
                    <th scope="row">{{ 'adminTelegram.bot.lastPoll' | translate }}</th>
                    <td class="ds-tabular">{{ b.lastPollAt ? (b.lastPollAt | date: 'dd.MM.yyyy HH:mm:ss') : '—' }}</td>
                  </tr>
                  <tr>
                    <th scope="row">{{ 'adminTelegram.bot.failures' | translate }}</th>
                    <td class="ds-tabular">{{ b.failures24h }}</td>
                  </tr>
                  <tr>
                    <th scope="row">{{ 'adminTelegram.bot.lastError' | translate }}</th>
                    <td>
                      @if (b.lastError) {
                        <span class="ds-mono tgp__error">{{ b.lastErrorMethod }}: {{ b.lastError }}</span>
                        <span class="ds-table__sub ds-tabular">{{ b.lastErrorAt | date: 'dd.MM.yyyy HH:mm:ss' }}</span>
                      } @else {
                        <span class="tgp__muted">—</span>
                      }
                    </td>
                  </tr>
                  <tr>
                    <th scope="row">{{ 'adminTelegram.bot.since' | translate }}</th>
                    <td class="ds-tabular">{{ b.since | date: 'dd.MM.yyyy HH:mm' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p class="tgp__note ds-hide-phone">{{ 'adminTelegram.bot.note' | translate }}</p>
          }
        }
      </ds-section>

      @if (systemRead.state() === 'ready' && bot()?.enabled && bot(); as b) {
        <ds-section [heading]="'adminTelegram.settings.title' | translate">
          <div class="ds-table-wrap">
            <table class="ds-table">
              <tbody>
                <tr>
                  <th scope="row">
                    {{ 'adminTelegram.bot.mentionPush' | translate }}
                    <span class="ds-table__sub">{{ 'adminTelegram.settings.mentionHint' | translate }}</span>
                  </th>
                  <td>
                    <span class="tgp__state">
                      <ds-status-dot [state]="b.mentionPush ? 'ok' : 'off'" />
                      {{ 'adminTelegram.bot.' + (b.mentionPush ? 'on' : 'off') | translate }}
                    </span>
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving()" (click)="saveTelegram({ mentionPush: !b.mentionPush })">
                      {{ (b.mentionPush ? 'integrations.settings.welcomeMail.turnOff' : 'integrations.settings.welcomeMail.turnOn') | translate }}
                    </ds-button>
                  </td>
                </tr>
                <tr>
                  <th scope="row">
                    {{ 'adminTelegram.bot.quiet' | translate }}
                    <span class="ds-table__sub">{{ 'adminTelegram.settings.quietHint' | translate }}</span>
                  </th>
                  <td class="ds-tabular">
                    <span class="tgp__phone">{{ quietLabel(b.quietFrom, b.quietTo) }}</span>
                    <span class="tgp__hours ds-hide-phone">
                      <ds-select [disabled]="saving()" class="tgp__hour" [options]="hourOptions" [ngModel]="'' + (draftFrom() ?? b.quietFrom)"
                                 (valueChange)="draftFrom.set(+$event)" [ariaLabel]="'adminTelegram.settings.from' | translate" />
                      <span>–</span>
                      <ds-select [disabled]="saving()" class="tgp__hour" [options]="hourOptions" [ngModel]="'' + (draftTo() ?? b.quietTo)"
                                 (valueChange)="draftTo.set(+$event)" [ariaLabel]="'adminTelegram.settings.to' | translate" />
                    </span>
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="primary" size="sm" [disabled]="saving() || !quietDirty()" (click)="saveQuiet()">
                      {{ 'integrations.guide.save' | translate }}
                    </ds-button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="tgp__source">
            @if (b.custom) {
              <span>
                {{ 'adminTelegram.settings.custom' | translate: {
                  mention: ('adminTelegram.bot.' + (b.defaults.mentionPush ? 'on' : 'off') | translate),
                  quiet: quietLabel(b.defaults.quietFrom, b.defaults.quietTo)
                } }}
              </span>
              <ds-button class="ds-hide-phone" variant="ghost" size="sm" [disabled]="saving() || quietDirty()" (click)="saveTelegram({ reset: true })">
                <ds-icon ds-button-leading name="settings_backup_restore" [size]="16" />
                {{ 'adminTelegram.settings.reset' | translate }}
              </ds-button>
            } @else {
              <span>{{ 'adminTelegram.settings.fromConfig' | translate }}</span>
            }
          </div>
        </ds-section>
      }

      <ds-section [heading]="'adminTelegram.people.title' | translate">
        <op-admin-read [read]="peopleRead" source="adminTelegram.people.title" />
        @if (peopleRead.state() === 'ready') {
          <div class="tgp__toolbar">
            <ds-search-box class="tgp__search" [value]="q()" (valueChange)="q.set($event)"
                           [placeholder]="'adminTelegram.people.search' | translate" />
            <ds-select class="tgp__filter" [options]="filterOptions()" [ngModel]="show()" (valueChange)="show.set($any($event))"
                       [ariaLabel]="'adminTelegram.people.filter' | translate" />
            <span class="tgp__counts ds-tabular">
              {{ 'adminTelegram.people.counts' | translate: { linked: counts().linked, paused: counts().paused, unlinked: counts().unlinked } }}
            </span>
          </div>
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th class="ds-table__sticky">{{ 'adminAccess.col.person' | translate }}</th>
                  <th class="ds-hide-phone">{{ 'adminAccess.col.department' | translate }}</th>
                  <th>{{ 'adminOverview.tiles.telegram' | translate }}</th>
                  <th>{{ 'adminTelegram.people.chat' | translate }}</th>
                  <th>{{ 'adminTelegram.people.state' | translate }}</th>
                  <th class="ds-hide-phone"><span class="tgp__sr">{{ 'adminAccess.col.actions' | translate }}</span></th>
                </tr>
              </thead>
              <tbody>
                @for (u of rows(); track u.id) {
                  <tr>
                    <td class="ds-table__sticky">
                      <a class="tgp__name" [routerLink]="['/admin/users', u.id]">{{ u.name || u.email }}</a>
                      <span class="ds-table__sub">{{ u.email }}</span>
                    </td>
                    <td class="ds-hide-phone tgp__dept">{{ u.departmentName || '—' }}</td>
                    <td class="ds-mono">{{ u.telegramUsername ? '@' + u.telegramUsername : '' }}</td>
                    <td class="ds-mono tgp__dim">{{ u.telegramChatId ?? '' }}</td>
                    <td>
                      <span class="tgp__state">
                        <ds-status-dot [state]="personState(u)" />
                        {{ 'adminTelegram.people.states.' + personKey(u) | translate }}
                      </span>
                      @if (u.telegramChatId && u.telegramBlockedAt) {
                        <span class="ds-table__sub ds-tabular">{{ 'adminTelegram.people.blockedAt' | translate: { date: (u.telegramBlockedAt | date: 'dd.MM.yyyy HH:mm') } }}</span>
                      }
                    </td>
                    <td class="ds-table__mark ds-hide-phone">
                      @if (u.telegramChatId) {
                        <button type="button" class="tgp__icon-btn" [disabled]="busy() !== null" (click)="togglePause(u)"
                                [attr.aria-label]="(u.telegramPaused ? 'adminTelegram.people.resume' : 'adminTelegram.people.pause') | translate"
                                [title]="(u.telegramPaused ? 'adminTelegram.people.resume' : 'adminTelegram.people.pause') | translate">
                          <ds-icon [name]="u.telegramPaused ? 'play_circle' : 'pause_circle'" [size]="18" />
                        </button>
                        <button type="button" class="tgp__icon-btn" [disabled]="busy() !== null" (click)="unlink(u)"
                                [attr.aria-label]="'adminTelegram.people.unlink' | translate"
                                [title]="'adminTelegram.people.unlink' | translate">
                          <ds-icon name="link_off" [size]="18" />
                        </button>
                      }
                    </td>
                  </tr>
                } @empty {
                  <tr><td colspan="6" class="tgp__dim">{{ 'adminAccess.empty' | translate }}</td></tr>
                }
              </tbody>
            </table>
          </div>
        }
      </ds-section>
    </ds-page>
  `,
  styles: [`
    .tgp__muted { display: inline-flex; align-items: center; gap: 0.375rem; margin: 0; color: var(--text-muted); }
    .tgp__dim { color: var(--text-muted); }
    .tgp__hours { display: inline-flex; align-items: center; gap: 0.5rem; }
    .tgp__hour { width: 6rem; }
    .tgp__source { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1rem; margin-top: 0.5rem; color: var(--text-muted); font-size: 0.75rem; }
    @media (min-width: 768px) { .tgp__phone { display: none; } }
    .tgp__note { margin: 0.5rem 0 0; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
    .tgp__state { display: inline-flex; align-items: center; gap: 0.375rem; white-space: nowrap; }
    .tgp__error { color: var(--status-blocked-fg); overflow-wrap: anywhere; }
    .tgp__sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }

    .tgp__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; margin-bottom: 0.75rem; }
    .tgp__search { flex: 1 1 14rem; max-width: 22rem; }
    .tgp__filter { flex: 0 1 14rem; min-width: 11rem; }
    .tgp__counts { margin-left: auto; color: var(--text-muted); font-size: 0.75rem; }
    .tgp__name { color: var(--text-primary); text-decoration: none; font-weight: 600; }
    .tgp__name:hover { color: var(--accent); }
    .tgp__dept { color: var(--text-secondary); }
    .tgp__icon-btn {
      display: inline-flex; align-items: center; justify-content: center;
      width: 2rem; height: 2rem; border: 0; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary); cursor: pointer;
    }
    .tgp__icon-btn:hover:not(:disabled) { background: var(--surface-raised); color: var(--text-primary); }
    .tgp__icon-btn:disabled { opacity: 0.5; cursor: default; }
    .tgp__icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
  `]
})
export class TelegramComponent implements OnInit {
  private readonly admin = inject(AdminStore);
  private readonly users = inject(UsersStore);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly systemRead = new AdminRead();
  protected readonly peopleRead = new AdminRead();
  protected readonly loading = computed(() => this.systemRead.state() === 'loading' || this.peopleRead.state() === 'loading');
  protected readonly guard = new AdminDraft(() => this.quietDirty(), () => this.saving() || !!this.busy());
  protected readonly busy = signal<string | null>(null);
  protected readonly q = signal('');
  protected readonly show = signal<TgFilter>('linked');
  private readonly loadedAt = signal(new Date());

  protected readonly bot = computed(() => this.admin.system()?.telegram ?? null);

  protected readonly saving = signal(false);
  /** Quiet hours being picked; null = showing the ones in force. */
  protected readonly draftFrom = signal<number | null>(null);
  protected readonly draftTo = signal<number | null>(null);
  protected readonly hourOptions: DsSelectOption[] = Array.from({ length: 24 }, (_, h) => ({
    value: String(h), label: String(h).padStart(2, '0') + ':00',
  }));
  protected readonly quietDirty = computed(() => {
    const b = this.bot();
    if (!b) return false;
    const from = this.draftFrom();
    const to = this.draftTo();
    return (from !== null && from !== b.quietFrom) || (to !== null && to !== b.quietTo);
  });

  /** People who can sign in — the ones a link is for. */
  private readonly people = computed(() =>
    this.users.users()
      .filter((u) => (u.accountState ?? 'active') === 'active' && u.systemRole !== 'agent')
      .sort((a, b) => (a.name || a.email).localeCompare(b.name || b.email, 'uk')));

  protected readonly counts = computed(() => {
    const p = this.people();
    const linked = p.filter((u) => u.telegramChatId);
    return { linked: linked.length, paused: linked.filter((u) => u.telegramPaused).length, unlinked: p.length - linked.length };
  });

  protected readonly rows = computed(() => {
    const show = this.show();
    const q = this.q();
    return this.people().filter((u) => {
      const ok = show === 'all'
        || (show === 'linked' && !!u.telegramChatId)
        || (show === 'paused' && !!u.telegramChatId && !!u.telegramPaused)
        || (show === 'unlinked' && !u.telegramChatId);
      return ok && matchesQuery(q, u.name, u.email, u.departmentName, u.telegramUsername, u.telegramChatId);
    });
  });

  protected readonly filterOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return (['linked', 'paused', 'unlinked', 'all'] as const).map((v) => ({
      value: v, label: this.translate.instant('adminTelegram.people.show.' + v),
    }));
  });

  /** Receiving, failing or silent — the same reading as the status board. */
  protected readonly botState = computed<DsHealth>(() => {
    const b = this.bot();
    if (!b?.enabled) return 'off';
    const now = this.loadedAt().getTime();
    const poll = b.lastPollAt ? Date.parse(b.lastPollAt) : NaN;
    if (Number.isNaN(poll)) {
      const since = b.since ? Date.parse(b.since) : NaN;
      return !Number.isNaN(since) && now - since < POLL_STALE_MS ? 'unknown' : 'fail';
    }
    if (now - poll > POLL_STALE_MS) return 'fail';
    return b.failures24h > 0 ? 'warn' : 'ok';
  });

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.q(), set: (v) => this.q.set(v) },
      { key: 'show', get: () => this.show(), set: (v) => this.show.set((['linked', 'paused', 'unlinked', 'all'] as string[]).includes(v) ? v as TgFilter : 'linked') },
    ]);
  }

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  ngOnInit(): void { this.load(); }

  load(): void {
    if (this.saving() || !!this.busy()) return;
    this.refreshSystem();
    this.peopleRead.load(() => this.users.load(), () => {});
  }

  private refreshSystem(): void {
    this.systemRead.load(() => this.admin.loadSystem(), () => this.loadedAt.set(new Date()));
  }

  protected personKey(u: AuthUser): 'active' | 'paused' | 'blocked' | 'unlinked' {
    if (!u.telegramChatId) return 'unlinked';
    if (u.telegramBlockedAt) return 'blocked';
    return u.telegramPaused ? 'paused' : 'active';
  }

  protected personState(u: AuthUser): DsHealth {
    const k = this.personKey(u);
    return k === 'active' ? 'ok' : k === 'paused' || k === 'blocked' ? 'warn' : 'off';
  }

  protected quietLabel(from: number, to: number): string {
    if (from === to) return this.translate.instant('adminTelegram.bot.off');
    const pad = (h: number) => String(h).padStart(2, '0') + ':00';
    return `${pad(from)}–${pad(to)}`;
  }

  protected saveQuiet(): void {
    const b = this.bot();
    if (!b) return;
    this.saveTelegram({ quietFrom: this.draftFrom() ?? b.quietFrom, quietTo: this.draftTo() ?? b.quietTo });
  }

  /** Saves one change; the picked quiet hours are dropped only by a save
   *  that sent them or a reset. */
  protected saveTelegram(patch: TelegramPatch): void {
    this.saving.set(true);
    this.admin.patchTelegram(patch).subscribe({
      next: () => {
        this.saving.set(false);
        this.refreshSystem();
        if (patch.reset || patch.quietFrom !== undefined || patch.quietTo !== undefined) {
          this.draftFrom.set(null);
          this.draftTo.set(null);
        }
        this.toast.success(this.translate.instant('adminTelegram.settings.saved'));
      },
      error: () => {
        this.saving.set(false);
        this.toast.danger(this.translate.instant('integrations.toast.saveFailed'));
      },
    });
  }

  protected togglePause(u: AuthUser): void {
    const paused = !u.telegramPaused;
    this.busy.set(u.id);
    this.users.setTelegramPaused(u.id, paused).subscribe({
      next: () => {
        this.busy.set(null);
        this.toast.success(this.translate.instant(paused ? 'adminTelegram.people.paused' : 'adminTelegram.people.resumed', { name: u.name || u.email }));
      },
      error: () => { this.busy.set(null); this.toast.danger(this.translate.instant('integrations.toast.saveFailed')); },
    });
  }

  protected unlink(u: AuthUser): void {
    const name = u.name || u.email;
    void this.confirm.ask({
      title: this.translate.instant('adminTelegram.people.unlinkTitle'),
      message: this.translate.instant('adminTelegram.people.unlinkBody', { name }),
      confirmLabel: this.translate.instant('adminTelegram.people.unlink'),
      danger: true,
    }).then((ok) => {
      if (!ok) return;
      this.busy.set(u.id);
      this.users.unlinkTelegram(u.id).subscribe({
        next: () => {
          this.busy.set(null);
          this.toast.success(this.translate.instant('adminTelegram.people.unlinked', { name }));
        },
        error: () => { this.busy.set(null); this.toast.danger(this.translate.instant('integrations.toast.saveFailed')); },
      });
    });
  }
}
