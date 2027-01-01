import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { AdminRead, AdminReadComponent } from './admin-read';

import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { bindQueryParams } from '../../core/list-query';
import { TranslationService } from '../../core/i18n/translation.service';
import { AdminStore, AuditEntry } from '../../state/admin.store';
import { UsersStore } from '../../state/users.store';
import { ButtonComponent, PageComponent, IconComponent, SearchBoxComponent, SelectComponent } from '../../../ui';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { AUDIT_AREAS, AuditLookups, AuditRow, describeEntry, filterRows } from './audit-view';

/**
 * The administration journal: every change an admin made through the API,
 * newest first — who, when, what, on what, and what was sent (secrets masked).
 * The server journals the admin routes with one middleware, so nothing is
 * left out; this screen names the actions and the people and units they were
 * on. Kept a year.
 */
@Component({
  selector: 'op-admin-journal',
  imports: [AdminReadComponent, FilterSheetComponent, FilterToggleComponent, CardComponent, DatePipe, FormsModule, TranslateModule, ButtonComponent, PageComponent, IconComponent, SearchBoxComponent, SelectComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'adminJournal.title' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading()">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
      </ds-button>

      <div class="jr__toolbar">
        <ds-search-box class="jr__search" [value]="q()" (valueChange)="q.set($event)"
                       [placeholder]="'adminJournal.search' | translate" />
        <ds-filter-toggle [sheet]="sheet" />
        @if (read.state() === 'ready') {
          <span class="jr__total ds-tabular">{{ 'adminJournal.shown' | translate: { n: visible().length, total: rows().length } }}</span>
        }
      </div>
      <ds-filter-sheet #sheet="dsFilterSheet" [heading]="'ds.filterSheet.heading' | translate"
                       [count]="(area() ? 1 : 0) + (actor() ? 1 : 0)" (reset)="area.set(''); actor.set('')">
        <ds-select class="jr__filter" [options]="areaOptions()" [ngModel]="area()" (valueChange)="area.set($event)"
                   [ariaLabel]="'adminJournal.area' | translate" />
        <ds-select class="jr__filter" [options]="actorOptions()" [ngModel]="actor()" (valueChange)="actor.set($event)"
                   [ariaLabel]="'adminJournal.actor' | translate" />
      </ds-filter-sheet>

      <op-admin-read [read]="read" source="adminJournal.title" />
      <op-admin-read [read]="peopleRead" source="users.title" />
      <op-admin-read [read]="unitsRead" source="integrations.entity.units" />
      @if (read.state() === 'ready') {
        @if (!visible().length) {
          @if (peopleRead.state() !== 'loading' && unitsRead.state() !== 'loading') {
            <p role="status" class="jr__dim">{{ (q().trim() || actor() || area() ? 'adminRead.noMatches' : 'adminJournal.empty') | translate }}</p>
          }
        } @else {
          <div class="jr__results">
            <div class="jr__cards">
              @for (r of visible(); track r.entry.id) {
                <ds-card padding="md">
                  <div class="ds-caption">{{ r.entry.at | date: 'dd.MM.yyyy HH:mm:ss' }} · {{ r.entry.actor || '—' }}</div>
                  <strong>{{ label(r) }}</strong>
                  <div class="ds-caption">{{ 'adminJournal.areas.' + r.area | translate }}</div>
                  @if (r.target) { <div>{{ r.target }}</div> }
                  @for (d of r.details; track d.field) {
                    <div><span class="jr__field">{{ d.field }}</span> {{ d.value }}</div>
                  }
                </ds-card>
              }
            </div>
            <div class="ds-table-wrap jr__table">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th>{{ 'adminJournal.col.when' | translate }}</th>
                    <th>{{ 'adminJournal.col.who' | translate }}</th>
                    <th>{{ 'adminJournal.col.action' | translate }}</th>
                    <th>{{ 'adminJournal.col.target' | translate }}</th>
                    <th>{{ 'adminJournal.col.details' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (r of visible(); track r.entry.id) {
                    <tr>
                      <td class="jr__when">{{ r.entry.at | date: 'dd.MM.yyyy HH:mm:ss' }}</td>
                      <td class="jr__who">{{ r.entry.actor || '—' }}</td>
                      <td>
                        {{ label(r) }}
                        <span class="ds-table__sub">{{ 'adminJournal.areas.' + r.area | translate }}</span>
                      </td>
                      <td>{{ r.target || '—' }}</td>
                      <td class="jr__details">
                        @for (d of r.details; track d.field) {
                          <span class="jr__detail"><span class="jr__field">{{ d.field }}</span> {{ d.value }}</span>
                        } @empty {
                          <span class="jr__dim">—</span>
                        }
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          </div>
        }
        <op-admin-read [read]="olderRead" source="adminJournal.more" />
        @if (more() && olderRead.state() !== 'failed' && olderRead.state() !== 'loading') {
          <div class="jr__more">
            <ds-button variant="secondary" size="sm" (click)="loadMore()">
              {{ 'adminJournal.more' | translate }}
            </ds-button>
          </div>
        }
      }
      <p class="jr__note ds-hide-phone">{{ 'adminJournal.note' | translate }}</p>
    </ds-page>
  `,
  styles: [`
    .jr__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .jr__search { flex: 1 1 8rem; min-width: 0; max-width: 22rem; }
    .jr__filter { min-width: 0; max-width: 22rem; }
    .jr__total { margin-left: auto; color: var(--text-muted); font-size: 0.75rem; }
    .jr__results { container-type: inline-size; }
    .jr__cards { display: grid; gap: 0.5rem; overflow-wrap: anywhere; }
    .jr__table { display: none; max-height: calc(100dvh - 14rem); }
    @container (min-width: 52rem) {
      .jr__cards { display: none; }
      .jr__table { display: block; }
    }
    .jr__when { white-space: nowrap; font-variant-numeric: tabular-nums; }
    .jr__who { white-space: nowrap; color: var(--text-secondary); }
    .jr__details { min-width: 18rem; }
    .jr__detail { display: inline-block; margin: 0 0.75rem 0.125rem 0; overflow-wrap: anywhere; }
    .jr__field { color: var(--text-muted); }
    .jr__dim { color: var(--text-muted); }
    .jr__more { display: flex; justify-content: center; }
    .jr__note { margin: 0; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
  `]
})
export class JournalComponent implements OnInit {
  private readonly admin = inject(AdminStore);
  private readonly users = inject(UsersStore);
  protected readonly read = new AdminRead();
  protected readonly peopleRead = new AdminRead();
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly q = signal('');
  protected readonly area = signal('');
  protected readonly actor = signal('');
  protected readonly loading = computed(() => this.read.state() === 'loading');
  protected readonly olderRead = new AdminRead();
  protected readonly unitsRead = new AdminRead();
  protected readonly more = signal(false);
  private readonly entries = signal<AuditEntry[]>([]);

  private readonly lookups = computed<AuditLookups>(() => {
    const byId = new Map(this.users.users().map((u) => [u.id, u.name || u.email]));
    const units = new Map(this.users.orgUnits().map((u) => [u.id, u.name]));
    return {
      user: (id) => byId.get(id),
      unit: (id) => units.get(id),
      section: (key) => {
        const k = 'accessSections.names.' + key;
        const name = this.translate.instant(k);
        return name === k ? undefined : name;
      },
    };
  });

  protected readonly rows = computed(() => {
    this.i18n.lang();
    const names = this.lookups();
    return this.entries().map((e) => describeEntry(e, names));
  });

  protected readonly visible = computed(() => {
    this.i18n.lang();
    return filterRows(this.rows(), this.area(), this.actor(), this.q(), (r) => this.label(r));
  });

  protected readonly areaOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '', label: this.translate.instant('adminJournal.allAreas') },
      ...AUDIT_AREAS.map((a) => ({ value: a, label: this.translate.instant('adminJournal.areas.' + a) })),
    ];
  });

  protected readonly actorOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const actors = [...new Set(this.entries().map((e) => e.actor).filter(Boolean))].sort();
    return [
      { value: '', label: this.translate.instant('adminJournal.allActors') },
      ...actors.map((a) => ({ value: a, label: a })),
    ];
  });

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.q(), set: (v) => this.q.set(v) },
      { key: 'area', get: () => this.area(), set: (v) => this.area.set((AUDIT_AREAS as readonly string[]).includes(v) ? v : '') },
      { key: 'actor', get: () => this.actor(), set: (v) => this.actor.set(v) },
    ]);
  }

  ngOnInit(): void { this.load(); }

  load(): void {
    this.olderRead.clear();
    this.read.load(() => this.admin.loadAudit(), (page) => {
      this.entries.set(page.entries);
      this.more.set(page.more);
    });
    this.peopleRead.load(() => this.users.load(), () => {});
    this.unitsRead.load(() => this.users.loadOrgUnits(), () => {});
  }

  loadMore(): void {
    const last = this.entries().at(-1);
    if (!last || this.loading() || this.olderRead.state() === 'loading') return;
    this.olderRead.load(() => this.admin.loadAudit(last.id), (page) => {
      this.entries.update((cur) => [...cur, ...page.entries]);
      this.more.set(page.more);
    });
  }

  protected label(r: AuditRow): string {
    return r.actionKey
      ? this.translate.instant('adminJournal.actions.' + r.actionKey)
      : `${r.entry.method} ${r.entry.route}`;
  }
}
