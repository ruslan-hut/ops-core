import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { forkJoin } from 'rxjs';

import { bindQueryParams } from '../../core/list-query';
import { TranslationService } from '../../core/i18n/translation.service';
import { AccessCell, AccessMatrix, AdminStore } from '../../state/admin.store';
import { SectionView, SectionsStore } from '../../state/sections.store';
import { UsersStore } from '../../state/users.store';
import {
  ButtonComponent, EyebrowComponent, IconComponent, SearchBoxComponent, SegComponent, SelectComponent,
} from '../../../ui';
import { DsSegOption } from '../../../ui/primitives/seg.component';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { AccessPersonPanelComponent } from './access-person-panel.component';
import { AccessRuleEditorComponent } from './access-rule-editor.component';
import { countByColumn, filterPeople, joinPeople } from './access-matrix';

type AccessView = 'rules' | 'people';

/** One row of the rules view: a section, a role or a grant. */
interface RuleRow {
  key: string;
  section?: SectionView;
  count: number;
}

/** Material Symbols per way in; the legend and the cells share it. */
const VIA_ICON: Record<string, string> = {
  role: 'shield_person',
  person: 'person',
  unit: 'account_tree',
  grant: 'key',
  onec: 'sync_alt',
  position: 'badge',
  approver: 'approval',
  view_all: 'visibility',
};

/**
 * Who may open what. Two views of one answer:
 *
 *  - rules: each section, role and grant with the rule behind it and how many
 *    people it lets in — the place a rule is changed;
 *  - people: everyone who can sign in against every column, each cell showing
 *    how the person came by it. Read-only: access through a unit cannot be
 *    taken away in a cell, so changes go through the rule or the person's
 *    access panel, opened from their name (`?person=`).
 *
 * Both come from `GET /admin/access`, which decides with the same gates the
 * server enforces.
 */
@Component({
  selector: 'op-admin-access',
  imports: [
    DatePipe, FormsModule, TranslateModule,
    ButtonComponent, EyebrowComponent, IconComponent, SearchBoxComponent, SegComponent, SelectComponent,
    AccessPersonPanelComponent, AccessRuleEditorComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ax">
      <header class="ax__head">
        <div class="ax__heading">
          <ds-eyebrow class="ds-hide-phone" domain="admin" scope="org" />
          <h1 class="ds-h1 ax__title">{{ 'adminAccess.title' | translate }}</h1>
        </div>
        <ds-seg [inline]="true" iconOnly="mobile"
                [options]="viewOptions()" [value]="view()"
                [ariaLabel]="'adminAccess.views.label' | translate"
                [style.--seg-accent]="'var(--domain-admin)'"
                [style.--seg-accent-soft]="'var(--domain-admin-soft)'"
                (change)="view.set($any($event))" />
        <ds-button variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading()">
          <ds-icon ds-button-leading name="refresh" [size]="18" />
          <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
        </ds-button>
      </header>

      @if (failed()) {
        <p class="ax__error"><ds-icon name="error" [size]="18" /> {{ 'accessSections.loadFailed' | translate }}</p>
      }

      @if (view() === 'rules') {
        <div class="ds-table-wrap">
          <table class="ds-table">
            <thead>
              <tr>
                <th>{{ 'adminAccess.col.what' | translate }}</th>
                <th>{{ 'adminAccess.col.rule' | translate }}</th>
                <th class="ds-table__num">{{ 'adminAccess.col.people' | translate }}</th>
                <th>{{ 'adminAccess.col.changed' | translate }}</th>
                <th class="ds-hide-phone"><span class="ax__sr">{{ 'adminAccess.col.actions' | translate }}</span></th>
              </tr>
            </thead>
            <tbody>
              @for (r of ruleRows(); track r.key) {
                <tr>
                  <td class="ax__what">{{ longName(r.key) }}</td>
                  <td class="ax__rule">
                    @if (r.section; as s) {
                      @if (s.managedByModule) {
                        <span class="ax__muted">{{ 'adminAccess.rule.module' | translate }}</span>
                      } @else {
                        @if (s.adminsIn) {
                          <span class="ax__tag ax__tag--role"><ds-icon name="shield_person" [size]="14" />{{ 'adminAccess.rule.adminsIn' | translate }}</span>
                        }
                        @for (u of s.units; track u.id) {
                          <span class="ax__tag" [class.ax__tag--gone]="u.missing"><ds-icon name="account_tree" [size]="14" />{{ u.name || u.id }}</span>
                        }
                        @for (p of s.users; track p.id) {
                          <span class="ax__tag" [class.ax__tag--gone]="p.missing"><ds-icon name="person" [size]="14" />{{ p.name || p.email || p.id }}</span>
                        }
                        @if (!s.adminsIn && s.units.length === 0 && s.users.length === 0) {
                          <span class="ax__warn">{{ 'adminAccess.rule.closed' | translate }}</span>
                        }
                      }
                    } @else {
                      <span class="ax__muted">{{ 'adminAccess.rule.' + (r.key === 'admin' ? 'role' : 'grant') | translate }}</span>
                    }
                  </td>
                  <td class="ds-table__num">
                    <button type="button" class="ax__count" (click)="showPeople(r.key)"
                            [attr.aria-label]="'adminAccess.showPeople' | translate: { n: r.count }">{{ r.count }}</button>
                  </td>
                  <td>
                    @if (r.section?.updatedBy) {
                      <span>{{ r.section!.updatedBy }}</span>
                      <span class="ds-table__sub ds-tabular">{{ r.section!.updatedAt | date: 'dd.MM.yyyy HH:mm' }}</span>
                    } @else {
                      <span class="ax__muted">—</span>
                    }
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    @if (r.section && !r.section.managedByModule) {
                      <button type="button" class="ax__icon-btn" (click)="editing.set(r.section)"
                              [attr.aria-label]="'adminAccess.edit' | translate" [title]="'adminAccess.edit' | translate">
                        <ds-icon name="edit" [size]="18" />
                      </button>
                    }
                  </td>
                </tr>
              }
            </tbody>
          </table>
        </div>
        <p class="ax__note ds-hide-phone">{{ 'adminAccess.rulesNote' | translate }}</p>
      } @else {
        <div class="ax__toolbar">
          <ds-search-box class="ax__search" [value]="q()" (valueChange)="q.set($event)"
                         [placeholder]="'adminAccess.search' | translate" />
          <ds-select class="ax__col" [options]="columnOptions()" [ngModel]="col()" (valueChange)="col.set($event)"
                     [ariaLabel]="'adminAccess.filterColumn' | translate" />
          <span class="ax__total ds-tabular">{{ 'adminAccess.total' | translate: { n: rows().length } }}</span>
        </div>
        <ul class="ax__legend">
          @for (v of legend; track v) {
            <li><ds-icon [name]="icon(v)" [size]="14" />{{ 'adminAccess.via.' + v | translate }}</li>
          }
        </ul>
        <div class="ds-table-wrap ax__matrix">
          <table class="ds-table">
            <thead>
              <tr>
                <th class="ds-table__sticky">{{ 'adminAccess.col.person' | translate }}</th>
                <th class="ds-hide-phone">{{ 'adminAccess.col.department' | translate }}</th>
                @for (c of columns(); track c) {
                  <th class="ds-table__mark" [title]="longName(c)" [attr.aria-label]="longName(c)">{{ 'adminAccess.short.' + c | translate }}</th>
                }
              </tr>
            </thead>
            <tbody>
              @for (p of rows(); track p.id) {
                <tr>
                  <td class="ds-table__sticky ax__person">
                    <button type="button" class="ax__name" (click)="personId.set(p.id)"
                            [attr.aria-label]="'adminAccess.person.open' | translate: { name: p.name }">{{ p.name }}</button>
                    <span class="ds-table__sub">{{ p.email }}</span>
                  </td>
                  <td class="ds-hide-phone ax__dept">{{ p.department || '—' }}</td>
                  @for (c of columns(); track c) {
                    <td class="ds-table__mark">
                      @if (p.access[c]; as cell) {
                        <span class="ax__cell" role="img" [attr.aria-label]="cellText(c, cell)" [title]="cellText(c, cell)">
                          @for (v of cell.via; track v) {
                            <ds-icon [name]="icon(v)" [size]="16" />
                          }
                        </span>
                      }
                    </td>
                  }
                </tr>
              } @empty {
                <tr><td class="ax__muted" [attr.colspan]="columns().length + 2">{{ 'adminAccess.empty' | translate }}</td></tr>
              }
            </tbody>
          </table>
        </div>
      }
    </div>

    <op-access-person-panel [person]="person()" [columns]="columns()" [sections]="sections()"
                            (changed)="reload()" (editRule)="editRuleOf($event)" (closed)="personId.set('')" />
    <op-access-rule-editor [section]="editing()" (saved)="onSaved($event)" (closed)="editing.set(null)" />
  `,
  styles: [`
    .ax { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1280px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .ax { padding: 2rem; } }
    .ax__head { display: flex; align-items: center; gap: 0.75rem; }
    .ax__heading { flex: 1 1 auto; min-width: 0; }
    @media (min-width: 768px) { .ax__head { align-items: flex-end; } }
    .ax__title { margin: 0.125rem 0 0; }
    .ax__error { display: flex; align-items: center; gap: 0.5rem; margin: 0; color: var(--status-blocked-fg); font-size: 0.875rem; }
    .ax__sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .ax__note { margin: 0; color: var(--text-muted); font-size: 0.75rem; max-width: 80ch; }
    .ax__muted { color: var(--text-muted); }
    .ax__warn { color: var(--status-review-fg); }

    .ax__what { font-weight: 600; white-space: nowrap; }
    .ax__rule { min-width: 16rem; }
    .ax__tag {
      display: inline-flex; align-items: center; gap: 0.25rem;
      margin: 0.125rem 0.25rem 0.125rem 0; padding: 0.0625rem 0.4375rem;
      border-radius: var(--radius-sm); background: var(--surface-sunken);
      font-size: 0.75rem; white-space: nowrap;
    }
    .ax__tag ds-icon { color: var(--text-muted); }
    .ax__tag--role { background: var(--domain-admin-soft); color: var(--domain-admin); }
    .ax__tag--role ds-icon { color: inherit; }
    .ax__tag--gone { text-decoration: line-through; color: var(--text-muted); }
    .ax__count { border: 0; padding: 0; background: none; font: inherit; color: var(--accent); font-weight: 600; cursor: pointer; }
    .ax__count:hover { text-decoration: underline; }
    .ax__icon-btn {
      display: inline-flex; align-items: center; justify-content: center;
      width: 2rem; height: 2rem; border: 0; border-radius: var(--radius-md);
      background: transparent; color: var(--text-secondary); cursor: pointer;
    }
    .ax__icon-btn:hover { background: var(--surface-raised); color: var(--text-primary); }
    .ax__icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }

    .ax__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .ax__search { flex: 1 1 14rem; max-width: 22rem; }
    .ax__col { flex: 0 1 16rem; min-width: 12rem; }
    .ax__total { margin-left: auto; color: var(--text-muted); font-size: 0.75rem; }
    .ax__legend {
      display: flex; flex-wrap: wrap; gap: 0.25rem 0.875rem; margin: 0; padding: 0; list-style: none;
      color: var(--text-muted); font-size: 0.75rem;
    }
    .ax__legend li { display: inline-flex; align-items: center; gap: 0.25rem; }
    .ax__matrix { max-height: calc(100dvh - 14rem); }
    .ax__person { min-width: 12rem; }
    .ax__name { border: 0; padding: 0; background: none; font: inherit; text-align: left; cursor: pointer; color: var(--text-primary); font-weight: 600; }
    .ax__name:hover { color: var(--accent); }
    .ax__name:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .ax__dept { color: var(--text-secondary); }
    .ax__cell { display: inline-flex; gap: 0.125rem; color: var(--domain-admin); }
  `],
})
export class AccessComponent implements OnInit {
  private readonly admin = inject(AdminStore);
  private readonly sectionsStore = inject(SectionsStore);
  private readonly users = inject(UsersStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly view = signal<AccessView>('rules');
  protected readonly q = signal('');
  protected readonly col = signal('');
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);
  protected readonly editing = signal<SectionView | null>(null);

  private readonly matrix = signal<AccessMatrix>({ columns: [], people: [] });
  protected readonly sections = signal<SectionView[]>([]);

  protected readonly legend = Object.keys(VIA_ICON);
  protected readonly columns = computed(() => this.matrix().columns);
  private readonly counts = computed(() => countByColumn(this.matrix()));
  private readonly people = computed(() => joinPeople(this.matrix(), this.users.users()));
  protected readonly rows = computed(() => filterPeople(this.people(), this.q(), this.col()));
  /** The person whose access panel is open (`?person=`), empty when none. */
  protected readonly personId = signal('');
  protected readonly person = computed(() => this.people().find((p) => p.id === this.personId()) ?? null);

  protected readonly ruleRows = computed<RuleRow[]>(() => {
    const counts = this.counts();
    const byKey = new Map(this.sections().map((s) => [s.key as string, s]));
    return this.columns().map((key) => ({ key, section: byKey.get(key), count: counts[key] ?? 0 }));
  });

  protected readonly viewOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'rules', label: this.translate.instant('adminAccess.views.rules'), icon: 'rule' },
      { value: 'people', label: this.translate.instant('adminAccess.views.people'), icon: 'group' },
    ];
  });

  protected readonly columnOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '', label: this.translate.instant('adminAccess.allColumns') },
      ...this.columns().map((c) => ({ value: c, label: this.longName(c) })),
    ];
  });

  constructor() {
    bindQueryParams([
      { key: 'view', get: () => this.view(), set: (v) => this.view.set(v === 'people' ? 'people' : 'rules') },
      { key: 'q', get: () => this.q(), set: (v) => this.q.set(v) },
      { key: 'col', get: () => this.col(), set: (v) => this.col.set(v) },
      { key: 'person', get: () => this.personId(), set: (v) => this.personId.set(v) },
    ]);
  }

  /** A switch on the person's panel changed who is in: matrix and rules are
   *  read again, the panel stays on the same person. */
  protected reload(): void {
    forkJoin({ matrix: this.admin.loadAccess(), sections: this.sectionsStore.list() }).subscribe({
      next: ({ matrix, sections }) => {
        this.matrix.set(matrix);
        this.sections.set(sections);
      },
      error: () => this.failed.set(true),
    });
  }

  /** "Change the rule" from a person's automatic line: the rule editor opens
   *  over the panel's place. */
  protected editRuleOf(key: string): void {
    const section = this.sections().find((s) => s.key === key);
    if (!section) return;
    this.personId.set('');
    this.editing.set(section);
  }

  ngOnInit(): void { this.load(); }

  load(): void {
    this.loading.set(true);
    this.failed.set(false);
    forkJoin({
      matrix: this.admin.loadAccess(),
      sections: this.sectionsStore.list(),
      users: this.users.load(),
      units: this.users.loadOrgUnits(),
    }).subscribe({
      next: ({ matrix, sections }) => {
        this.matrix.set(matrix);
        this.sections.set(sections);
        this.loading.set(false);
      },
      error: () => {
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  /** A saved rule changes who is in: the matrix is read again. */
  protected onSaved(stored: SectionView): void {
    this.editing.set(null);
    this.sections.update((all) => all.map((s) => (s.key === stored.key ? stored : s)));
    this.admin.loadAccess().subscribe({ next: (m) => this.matrix.set(m), error: () => this.failed.set(true) });
  }

  protected showPeople(column: string): void {
    this.col.set(column);
    this.q.set('');
    this.view.set('people');
  }

  protected longName(key: string): string {
    this.i18n.lang();
    const sectionKey = 'accessSections.names.' + key;
    const name = this.translate.instant(sectionKey);
    return name === sectionKey ? this.translate.instant('adminAccess.names.' + key) : name;
  }

  protected icon(via: string): string {
    return VIA_ICON[via] ?? 'check';
  }

  /** The cell in words, for the tooltip and screen readers. */
  protected cellText(column: string, cell: AccessCell): string {
    this.i18n.lang();
    const parts = cell.via.map((v) => {
      const label = this.translate.instant('adminAccess.via.' + v);
      if (v !== 'unit' || !cell.unit) return label;
      const unit = this.users.orgUnits().find((u) => u.id === cell.unit)?.name ?? cell.unit;
      return `${label}: ${unit}`;
    });
    return `${this.longName(column)} — ${parts.join(', ')}`;
  }
}
