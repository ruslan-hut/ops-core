import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { NoticeType, NoticesStore } from '../../state/notices.store';
import { PeopleStore } from '../../state/people.store';
import {
  ButtonComponent, DsPerson, DsPersonRef, PageComponent, IconComponent, PersonPickerComponent,
  SectionComponent, StatusDotComponent, ToastService,
} from '../../../ui';

const NO_ONE: DsPersonRef[] = [];

/**
 * Notices 1C raises for the team (`POST /integrations/onec/notifications`):
 * who receives each type — an inbox row each, and Telegram where the bot is
 * linked — and the trace of what came in, repeats counted. Nobody is set by
 * default; a type with nobody delivers nothing.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-notices',
  imports: [
    AdminReadComponent, DatePipe, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, PersonPickerComponent, SectionComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminNotices.title' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading() || saving()">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
      </ds-button>
      <op-admin-read [read]="typesRead" source="adminNotices.title" />
      <op-admin-read class="ds-hide-phone" [read]="peopleRead" source="users.title" />
      @if (typesRead.state() === 'ready') {
        <p class="nt__note ds-hide-phone">{{ 'adminNotices.intro' | translate: { hours: store.windowHours() } }}</p>

        @for (t of store.types(); track t.type) {
          <ds-section [heading]="'adminNotices.types.' + t.type + '.label' | translate">
            <p class="nt__note">{{ 'adminNotices.types.' + t.type + '.hint' | translate }}</p>
            @if (t.recipients.length === 0) {
              <p class="nt__muted">{{ 'adminNotices.nobody' | translate }}</p>
            } @else {
              <div class="ds-table-wrap">
                <table class="ds-table">
                  <thead>
                    <tr>
                      <th scope="col">{{ 'adminNotices.cols.person' | translate }}</th>
                      <th scope="col">{{ 'adminNotices.cols.telegram' | translate }}</th>
                      <th scope="col" class="ds-table__mark ds-hide-phone" [attr.aria-label]="'common.remove' | translate"></th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (p of t.recipients; track p.id) {
                      <tr>
                        <td>
                          {{ p.name || p.email || p.id }}
                          <span class="ds-table__sub">
                            {{ p.email }}
                            @if (!p.active) { · {{ 'adminNotices.inactive' | translate }} }
                          </span>
                        </td>
                        <td>
                          <span class="nt__state">
                            <ds-status-dot [state]="p.telegram ? 'ok' : 'off'" />
                            {{ (p.telegram ? 'adminNotices.telegramOn' : 'adminNotices.telegramOff') | translate }}
                          </span>
                        </td>
                        <td class="ds-table__mark ds-hide-phone">
                          <ds-button variant="ghost" size="icon" [disabled]="saving()"
                                     [attr.aria-label]="'common.remove' | translate" (click)="remove(t, p.id)">
                            <ds-icon name="close" [size]="16" />
                          </ds-button>
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </div>
            }
            <div class="nt__add ds-hide-phone">
              <ds-person-picker [people]="candidates()[t.type]" [value]="none" [disabled]="saving() || peopleRead.state() !== 'ready'"
                                [placeholder]="'adminNotices.add' | translate"
                                (valueChange)="add(t, $event)" />
            </div>
          </ds-section>
        }
      }
      <ds-section [heading]="'adminNotices.eventsTitle' | translate">
        <op-admin-read [read]="eventsRead" source="adminNotices.eventsTitle" />
        @if (eventsRead.state() === 'ready' && !store.events().length) {
          <p class="nt__muted">{{ 'adminNotices.eventsEmpty' | translate }}</p>
        } @else if (eventsRead.state() === 'ready') {
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th scope="col">{{ 'adminNotices.cols.seen' | translate }}</th>
                  <th scope="col">{{ 'adminNotices.cols.subject' | translate }}</th>
                  <th scope="col" class="ds-hide-phone">{{ 'adminNotices.cols.key' | translate }}</th>
                  <th scope="col" class="ds-table__num">{{ 'adminNotices.cols.delivered' | translate }}</th>
                  <th scope="col" class="ds-table__num">{{ 'adminNotices.cols.repeats' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (e of store.events(); track e.dedupKey) {
                  <tr>
                    <td class="ds-tabular nt__nowrap">{{ e.seenAt | date: 'dd.MM HH:mm' }}</td>
                    <td>
                      {{ e.subject }}
                      <span class="ds-table__sub">
                        {{ 'adminNotices.types.' + e.type + '.label' | translate }}
                        @if (e.objectKey) { · <span class="ds-mono">{{ e.objectKey }}</span> }
                      </span>
                    </td>
                    <td class="ds-mono ds-hide-phone nt__key">{{ e.dedupKey }}</td>
                    <td class="ds-table__num ds-tabular">
                      {{ e.delivered }}
                      <span class="ds-table__sub">{{ e.lastAt | date: 'dd.MM HH:mm' }}</span>
                    </td>
                    <td class="ds-table__num ds-tabular">{{ e.repeats || 0 }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      </ds-section>
    </ds-page>
  `,
  styles: [`
    .nt__note { margin: 0 0 0.75rem; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
    .nt__muted { margin: 0; color: var(--text-muted); }
    .nt__state { display: inline-flex; align-items: center; gap: 0.375rem; }
    .nt__add { margin-top: 0.75rem; max-width: 28rem; }
    .nt__nowrap { white-space: nowrap; }
    .nt__key { font-size: 0.75rem; overflow-wrap: anywhere; }
  `],
})
export class NoticesComponent implements OnInit {
  protected readonly store = inject(NoticesStore);
  private readonly peopleStore = inject(PeopleStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly none = NO_ONE;
  protected readonly typesRead = new AdminRead();
  protected readonly eventsRead = new AdminRead();
  protected readonly peopleRead = new AdminRead();
  protected readonly loading = computed(() => [this.typesRead, this.eventsRead, this.peopleRead].some((r) => r.state() === 'loading'));
  protected readonly guard = new AdminDraft(() => false, () => this.saving());
  protected readonly saving = signal(false);

  /** Per type, the directory without the people already on it. */
  protected readonly candidates = computed<Record<string, DsPerson[]>>(() => {
    const all = this.peopleStore.options();
    const out: Record<string, DsPerson[]> = {};
    for (const t of this.store.types()) {
      const on = new Set(t.recipients.map((r) => r.email.toLowerCase()));
      out[t.type] = all.filter((p) => !on.has(p.email.toLowerCase()));
    }
    return out;
  });

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  ngOnInit(): void { this.load(); }

  load(): void {
    if (this.saving()) return;
    this.typesRead.load(() => this.store.load(), () => {});
    this.eventsRead.load(() => this.store.loadEvents(), () => {});
    this.peopleRead.load(() => this.peopleStore.ensureLoaded(), () => {});
  }

  protected add(t: NoticeType, picked: DsPersonRef[]): void {
    const email = picked[0]?.email;
    if (!email) return;
    this.save(t, [...this.emails(t), email]);
  }

  protected remove(t: NoticeType, id: string): void {
    this.save(t, this.emails(t, id));
  }

  /** The type's recipients to keep. A removed or inactive account has nothing
   *  to receive with, and the server refuses it, so any save drops it. */
  private emails(t: NoticeType, except = ''): string[] {
    return t.recipients.filter((r) => r.id !== except && r.email && r.active).map((r) => r.email);
  }

  private save(t: NoticeType, emails: string[]): void {
    this.saving.set(true);
    this.store.setRecipients(t.type, emails).subscribe({
      next: () => {
        this.saving.set(false);
        this.toast.success(this.translate.instant('adminNotices.saved'));
      },
      error: (e) => {
        this.saving.set(false);
        const code = e?.error?.code;
        const key = code === 'unknown_user' || code === 'user_inactive' ? 'adminNotices.errors.' + code : 'integrations.toast.saveFailed';
        this.toast.danger(this.translate.instant(key, { email: e?.error?.details?.email ?? '' }));
      },
    });
  }
}
