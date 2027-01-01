import { AdminRead, AdminReadComponent } from './admin-read';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable } from 'rxjs';

import { TranslationService } from '../../core/i18n/translation.service';
import { AdminStore } from '../../state/admin.store';
import { SectionKey, SectionView, SectionsStore } from '../../state/sections.store';
import { UsersStore } from '../../state/users.store';
import { IconComponent, ModalComponent, ToastService } from '../../../ui';
import { MatrixPerson } from './access-matrix';
import { AutoLine, GrantKey, HistoryLine, ManualSwitch, autoLines, historyLines, manualSwitches } from './access-person';

/**
 * One person's access in one place, opened from their row of the matrix.
 *
 *  - "granted by hand": switches for what is held by the person themselves — the
 *    grants and their name in a section's rule. The matrix cells stay
 *    read-only; this is where an admin switches.
 *  - "automatic": what comes without a switch (system role, 1C posts, extra
 *    units, sections through a unit or the role, payment requests from 1C),
 *    each with its source and where it is changed instead.
 *  - "history": the person's access changes from both journals.
 *
 * Desktop-first like the rest of the console: below 768px the switches are
 * hidden and each line reads its state.
 */
@Component({
  selector: 'op-access-person-panel',
  imports: [AdminReadComponent, DatePipe, RouterLink, TranslateModule, IconComponent, ModalComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-modal [open]="!!person()" size="lg"
              [ariaLabel]="person() ? ('adminAccess.person.title' | translate: { name: person()!.name }) : ''"
              (closed)="closed.emit()">
      @if (person(); as p) {
        <div class="ap">
          <header class="ap__head">
            <h2 class="ds-h3 ap__title">{{ 'adminAccess.person.title' | translate: { name: p.name } }}</h2>
            <p class="ap__sub">
              {{ p.email }}@if (p.department) { · {{ p.department }} }
              · <a class="ap__link" [routerLink]="['/admin/users', p.id]" (click)="closed.emit()">{{ 'adminAccess.person.openCard' | translate }}</a>
            </p>
          </header>

          <section class="ap__block" aria-labelledby="ap-manual">
            <h3 id="ap-manual" class="ap__caption">{{ 'adminAccess.person.manual' | translate }}</h3>
            <p class="ap__hint ds-hide-phone">{{ 'adminAccess.person.manualHint' | translate }}</p>
            <ul class="ap__list">
              @for (s of switches(); track s.kind + s.key) {
                <li class="ap__row">
                  <label class="ap__switch-row">
                    <input type="checkbox" role="switch" class="ap__switch"
                           [checked]="s.on" [disabled]="busy() !== null"
                           (change)="toggle(s, $event)" />
                    <span class="ap__label">
                      <span class="ap__name">{{ name(s.key) }}</span>
                      @if (s.kind === 'section') {
                        <span class="ap__note">{{ 'adminAccess.person.namedInRule' | translate }}</span>
                      }
                      @if (s.alsoByRole) {
                        <span class="ap__note ap__note--warn">{{ 'adminAccess.person.alsoByRole' | translate }}</span>
                      }
                      @if (s.alsoByUnit) {
                        <span class="ap__note ap__note--warn">{{ 'adminAccess.person.alsoByUnit' | translate }}</span>
                      }
                    </span>
                    <span class="ap__state">{{ (s.on ? 'adminAccess.person.on' : 'adminAccess.person.off') | translate }}</span>
                  </label>
                </li>
              }
            </ul>
          </section>

          <section class="ap__block" aria-labelledby="ap-auto">
            <h3 id="ap-auto" class="ap__caption">{{ 'adminAccess.person.auto' | translate }}</h3>
            @if (auto().length === 0) {
              <p class="ap__muted">{{ 'adminAccess.person.autoNone' | translate }}</p>
            } @else {
              <ul class="ap__list">
                @for (l of auto(); track $index) {
                  <li class="ap__row ap__auto">
                    <ds-icon class="ap__auto-icon" [name]="autoIcon(l)" [size]="18" />
                    <span class="ap__label">
                      <span class="ap__name">{{ autoText(l) }}</span>
                      <span class="ap__note">
                        {{ 'adminAccess.person.where.' + l.where | translate }}
                        @if (l.kind === 'sectionUnit') {
                          · <button type="button" class="ap__link-btn" (click)="editRule.emit($any(l.section))">{{ 'adminAccess.edit' | translate }}</button>
                        }
                      </span>
                    </span>
                  </li>
                }
              </ul>
            }
          </section>

          <section class="ap__block" aria-labelledby="ap-history">
            <h3 id="ap-history" class="ap__caption">{{ 'adminAccess.person.history.title' | translate }}</h3>
            <op-admin-read [read]="historyRead" source="adminAccess.person.history.title" />
            @if (historyRead.state() === 'ready' && !history().length) {
              <p class="ap__muted">{{ 'adminAccess.person.history.empty' | translate }}</p>
            } @else {
              <ul class="ap__list ap__hist">
                @for (h of history(); track $index) {
                  <li class="ap__hist-row">
                    <span class="ap__hist-at ds-tabular">{{ h.at | date: 'dd.MM.yyyy HH:mm' }}</span>
                    <span class="ap__hist-what">{{ historyText(h) }}</span>
                    <span class="ap__hist-who">{{ h.actor }}</span>
                  </li>
                }
              </ul>
            }
            <p class="ap__hint ds-hide-phone">{{ 'adminAccess.person.history.note' | translate }}</p>
          </section>
        </div>
      }
    </ds-modal>
  `,
  styles: [`
    /* Content projected into ds-modal pads itself, like the rule editor. */
    .ap { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.25rem; }
    .ap__title { margin: 0; }
    .ap__sub { margin: 0.25rem 0 0; color: var(--text-secondary); font-size: 0.8125rem; }
    .ap__link { color: var(--accent); text-decoration: none; }
    .ap__link:hover { text-decoration: underline; }
    .ap__block { display: flex; flex-direction: column; gap: 0.5rem; }
    .ap__caption {
      margin: 0; font-family: var(--font-compact-narrow); font-size: 0.75rem; font-weight: 600;
      letter-spacing: 0.04em; text-transform: uppercase; color: var(--text-muted);
    }
    .ap__hint { margin: 0; color: var(--text-muted); font-size: 0.75rem; max-width: 70ch; }
    .ap__muted { margin: 0; color: var(--text-muted); font-size: 0.8125rem; display: flex; align-items: center; gap: 0.375rem; }
    .ap__list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; background: var(--surface-sunken); border-radius: var(--radius-md); }
    .ap__row { padding: 0.5rem 0.75rem; }
    .ap__switch-row { display: flex; align-items: center; gap: 0.75rem; cursor: pointer; min-height: 2rem; }
    .ap__label { flex: 1 1 auto; min-width: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.125rem 0.5rem; }
    .ap__name { font-weight: 600; font-size: 0.875rem; color: var(--text-primary); }
    .ap__note { font-size: 0.75rem; color: var(--text-muted); }
    .ap__note--warn { color: var(--status-review-fg); }
    .ap__state { font-size: 0.75rem; color: var(--text-secondary); }

    /* A switch: a control, so its edge is the affordance (E2). */
    .ap__switch {
      appearance: none; flex: 0 0 auto; position: relative; margin: 0;
      width: 2.25rem; height: 1.25rem; border-radius: 999px; cursor: pointer;
      background: var(--surface-raised); border: 1px solid var(--border-strong);
      transition: background var(--motion-base) var(--motion-ease), border-color var(--motion-base) var(--motion-ease);
    }
    .ap__switch::after {
      content: ''; position: absolute; top: 0.125rem; left: 0.125rem;
      width: 0.875rem; height: 0.875rem; border-radius: 50%; background: var(--text-muted);
      transition: transform var(--motion-base) var(--motion-ease), background var(--motion-base) var(--motion-ease);
    }
    .ap__switch:checked { background: var(--domain-admin); border-color: var(--domain-admin); }
    .ap__switch:checked::after { transform: translateX(1rem); background: var(--surface-raised); }
    .ap__switch:disabled { opacity: 0.5; cursor: progress; }
    .ap__switch:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

    .ap__auto { display: flex; align-items: flex-start; gap: 0.625rem; }
    .ap__auto-icon { color: var(--domain-admin); margin-top: 0.0625rem; }
    .ap__link-btn { border: 0; padding: 0; background: none; font: inherit; color: var(--accent); cursor: pointer; }
    .ap__link-btn:hover { text-decoration: underline; }

    .ap__hist-row { display: grid; grid-template-columns: 1fr; gap: 0.125rem; padding: 0.5rem 0.75rem; font-size: 0.8125rem; }
    .ap__hist-at { color: var(--text-muted); }
    .ap__hist-who { color: var(--text-secondary); }
    @media (min-width: 768px) {
      .ap__hist-row { grid-template-columns: 8.5rem 1fr auto; gap: 0.75rem; align-items: baseline; }
    }

    /* Desktop-first (DESIGN_POLICY / CLAUDE.md: administration): a phone reads. */
    @media (max-width: 767.98px) {
      .ap__switch { display: none; }
      .ap__switch-row { cursor: default; }
    }
    @media (min-width: 768px) {
      .ap__state { display: none; }
    }
  `],
})
export class AccessPersonPanelComponent {
  private readonly admin = inject(AdminStore);
  private readonly sectionsStore = inject(SectionsStore);
  private readonly users = inject(UsersStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toast = inject(ToastService);

  /** The person to show; null keeps the panel closed. */
  readonly person = input<MatrixPerson | null>(null);
  readonly columns = input<readonly string[]>([]);
  readonly sections = input<readonly SectionView[]>([]);

  /** A switch was stored: the host reads the matrix and the rules again. */
  readonly changed = output<void>();
  readonly editRule = output<SectionKey>();
  readonly closed = output<void>();

  protected readonly busy = signal<string | null>(null);
  private readonly rows = signal<HistoryLine[]>([]);
  protected readonly historyRead = new AdminRead();
  protected readonly history = this.rows.asReadonly();

  protected readonly switches = computed<ManualSwitch[]>(() => {
    const p = this.person();
    return p ? manualSwitches(p.id, p.access, this.sections()) : [];
  });

  protected readonly auto = computed<AutoLine[]>(() => {
    const p = this.person();
    return p ? autoLines(p.auto, p.access, this.columns()) : [];
  });

  constructor() {
    // The history follows the person shown, and every stored switch.
    effect(() => {
      const p = this.person();
      untracked(() => {
        this.rows.set([]);
        if (p) this.loadHistory(p.id);
        else this.historyRead.clear();
      });
    });
  }

  private loadHistory(id: string): void {
    this.historyRead.load(() => this.admin.loadAccessHistory(id), (rows) => this.rows.set(historyLines(rows)));
  }

  protected toggle(s: ManualSwitch, event: Event): void {
    const p = this.person();
    const input = event.target as HTMLInputElement;
    if (!p) return;
    const on = input.checked;
    this.busy.set(s.key);
    const call: Observable<unknown> = s.kind === 'section'
      ? this.sectionsStore.setPerson(s.key as SectionKey, p.id, on)
      : this.grantCall(s.key as GrantKey, p.id, on);
    call.subscribe({
      next: () => {
        this.busy.set(null);
        this.toast.success(this.translate.instant(on ? 'adminAccess.person.savedOn' : 'adminAccess.person.savedOff', { name: this.name(s.key) }));
        this.changed.emit();
        if (this.person()?.id === p.id) this.loadHistory(p.id);
      },
      error: () => {
        this.busy.set(null);
        input.checked = !on;
        this.toast.danger(this.translate.instant('adminAccess.person.saveFailed'));
      },
    });
  }

  private grantCall(key: GrantKey, id: string, on: boolean): Observable<unknown> {
    switch (key) {
      case 'graph_editor': return this.users.patch(id, { graphEditor: on });
      case 'matrix_editor': return this.users.patch(id, { matrixEditor: on });
      case 'wiki_editor': return this.users.setWikiEditor(id, on);
      case 'payment_requests': return this.users.setPaymentRequestGrant(id, on);
      case 'payment_view_all': return this.users.setPaymentRequestViewAll(id, on);
    }
  }

  /** A column, grant or section by its long name. */
  protected name(key: string): string {
    this.i18n.lang();
    for (const prefix of ['accessSections.names.', 'adminAccess.names.']) {
      const k = prefix + key;
      const v = this.translate.instant(k);
      if (v !== k) return v;
    }
    return key;
  }

  private unit(id: string): string {
    return this.users.orgUnits().find((u) => u.id === id)?.name ?? id;
  }

  protected autoIcon(l: AutoLine): string {
    switch (l.kind) {
      case 'admin': case 'sectionRole': return 'shield_person';
      case 'head': return 'badge';
      case 'lead': return 'groups';
      case 'extra': return 'add_business';
      case 'sectionUnit': return 'account_tree';
      case 'payment': return l.via === 'approver' ? 'approval' : 'sync_alt';
    }
  }

  protected autoText(l: AutoLine): string {
    this.i18n.lang();
    const t = (k: string, v?: Record<string, string>) => this.translate.instant('adminAccess.person.autoKind.' + k, v);
    switch (l.kind) {
      case 'admin': return t('admin');
      case 'head': return t('head', { unit: this.unit(l.unit) });
      case 'lead': return t('lead', { unit: this.unit(l.unit) });
      case 'extra': return t('extra', { unit: this.unit(l.unit) });
      case 'sectionUnit': return t('sectionUnit', { section: this.name(l.section), unit: this.unit(l.unit) });
      case 'sectionRole': return t('sectionRole', { section: this.name(l.section) });
      case 'payment': return t('payment_' + l.via);
    }
  }

  protected historyText(h: HistoryLine): string {
    this.i18n.lang();
    return this.translate.instant(h.textKey, {
      name: this.name(h.what),
      role: h.role ?? '',
      units: (h.units ?? []).map((u) => this.unit(u)).join(', '),
    });
  }
}
