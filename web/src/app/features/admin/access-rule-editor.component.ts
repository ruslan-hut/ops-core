import { AdminRead, AdminReadComponent } from './admin-read';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, signal, untracked } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { SectionChange, SectionView, SectionsStore } from '../../state/sections.store';
import { UsersStore } from '../../state/users.store';
import {
  ButtonComponent, IconComponent, ModalComponent, MultiSelectComponent, PersonPickerComponent, ToastService,
} from '../../../ui';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { DsPerson, DsPersonRef } from '../../../ui/primitives/person-picker.component';

/**
 * Edits one restricted section's rule — org units (with everything beneath
 * them) and named people — in a dialog, with the rule's journal below it.
 * Opens on `section`; emits `saved` with the stored rule and `closed`.
 * Expects the directory and the org units to be loaded by the host.
 */
@Component({
  selector: 'op-access-rule-editor',
  imports: [AdminReadComponent, DatePipe, TranslateModule, ButtonComponent, IconComponent, ModalComponent, MultiSelectComponent, PersonPickerComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-modal #modal [open]="!!section()" size="md" [confirmClose]="edited() && !busy()"
              [ariaLabel]="section() ? ('accessSections.names.' + section()!.key | translate) : ''"
              (closed)="!busy() && closed.emit()">
      @if (section(); as s) {
        <div class="re">
          <h2 class="ds-h3 re__title">{{ 'accessSections.names.' + s.key | translate }}</h2>
          <p class="re__hint">{{ 'accessSections.descriptions.' + s.key | translate }}</p>

          <ds-multi-select
            [label]="'accessSections.units' | translate"
            [help]="'accessSections.unitsHint' | translate"
            [placeholder]="'accessSections.unitsPlaceholder' | translate"
            [options]="unitOptions()"
            [value]="unitIds()"
            [disabled]="busy()"
            (valueChange)="unitIds.set($event)" />
          <ds-person-picker
            [label]="'accessSections.people' | translate"
            [help]="'accessSections.peopleHint' | translate"
            [placeholder]="'accessSections.peoplePlaceholder' | translate"
            [people]="people()"
            [value]="pickedPeople()"
            [disabled]="busy()"
            (valueChange)="pickedPeople.set($event)" />

          @if (goneUsers() > 0) {
            <p class="re__hint re__hint--warn">{{ 'accessSections.goneUsers' | translate: { n: goneUsers() } }}</p>
          }
          @if (goneUnits() > 0) {
            <p class="re__hint re__hint--warn">{{ 'accessSections.goneUnits' | translate: { n: goneUnits() } }}</p>
          }
          @if (s.adminsIn) {
            <p class="re__hint">{{ 'accessSections.adminsIn' | translate }}</p>
          } @else if (unitIds().length === 0 && pickedPeople().length === 0) {
            <p class="re__hint re__hint--warn">{{ 'accessSections.closed' | translate }}</p>
          }

          <div class="re__actions">
            <ds-button variant="ghost" size="sm" (click)="toggleLog()">
              <ds-icon ds-button-leading [name]="logOpen() ? 'expand_less' : 'history'" [size]="16" />
              {{ 'accessSections.journal' | translate }}
            </ds-button>
            <span class="re__spacer"></span>
            <ds-button variant="ghost" size="sm" (click)="modal.requestClose()" [disabled]="busy()">
              {{ 'common.cancel' | translate }}
            </ds-button>
            <ds-button variant="primary" size="sm" (click)="save(s)" [disabled]="!canSave() || busy()" [loading]="busy()">
              {{ 'accessSections.save' | translate }}
            </ds-button>
          </div>

          @if (logOpen()) {
            <op-admin-read [read]="logRead" source="accessSections.journal" />
            @if (logRead.state() === 'ready' && !log().length) {
              <p class="re__meta">{{ 'accessSections.journalEmpty' | translate }}</p>
            } @else if (log().length) {
              <ul class="re__log">
                @for (row of log(); track $index) {
                  <li>
                    <span class="re__meta ds-tabular">{{ row.at | date: 'dd.MM.yyyy HH:mm' }} · {{ row.actor }}</span>
                    @for (line of describe(row); track $index) {
                      <span class="re__log-line">{{ line }}</span>
                    }
                  </li>
                }
              </ul>
            }
          }
        </div>
      }
    </ds-modal>
  `,
  styles: [`
    .re { padding: 1.25rem; display: flex; flex-direction: column; gap: 0.75rem; }
    .re__title { margin: 0; }
    .re__hint { margin: 0; color: var(--text-secondary); font-size: 0.8125rem; }
    .re__hint--warn { color: var(--status-review-fg); }
    .re__actions { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin-top: 0.25rem; }
    .re__spacer { flex: 1 1 auto; }
    .re__meta { margin: 0; color: var(--text-muted); font-size: 0.75rem; }
    .re__log { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.5rem; max-height: 40vh; overflow-y: auto; }
    .re__log li { display: flex; flex-direction: column; gap: 0.125rem; }
    .re__log-line { font-size: 0.8125rem; color: var(--text-primary); }
  `],
})
export class AccessRuleEditorComponent {
  private readonly store = inject(SectionsStore);
  private readonly users = inject(UsersStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  /** The section being edited; null keeps the dialog closed. */
  readonly section = input<SectionView | null>(null);
  readonly saved = output<SectionView>();
  readonly closed = output<void>();

  protected readonly unitIds = signal<string[]>([]);
  protected readonly pickedPeople = signal<DsPersonRef[]>([]);
  readonly busy = signal(false);
  protected readonly logRead = new AdminRead();
  protected readonly logOpen = signal(false);
  protected readonly log = signal<SectionChange[]>([]);

  constructor() {
    // A newly opened section starts from its stored rule. Units the tree no
    // longer holds grant nothing and the server refuses them on save, so the
    // draft leaves them out (goneUnits says so).
    effect(() => {
      const s = this.section();
      untracked(() => {
        this.unitIds.set(s ? s.units.filter((u) => !u.missing).map((u) => u.id) : []);
        this.pickedPeople.set(s ? s.users.filter((u) => !u.missing && u.email).map((u) => ({ email: u.email!, name: u.name || u.email! })) : []);
        this.logRead.clear();
        this.logOpen.set(false);
        this.log.set([]);
      });
    });
  }

  /** Everyone who can sign in, for the person picker. */
  protected readonly people = computed<DsPerson[]>(() =>
    this.users.users()
      .filter((u) => u.accountState !== 'inactive' && !!u.email)
      .map((u) => ({ email: u.email, name: u.name || u.email, hint: u.email })));

  /** The departments, plus any other unit of the tree the rule already names. */
  protected readonly unitOptions = computed<DsSelectOption[]>(() => {
    const s = this.section();
    const units = this.users.orgUnits();
    const opts: DsSelectOption[] = units.filter((u) => u.kind === 'department').map((u) => ({ value: u.id, label: u.name, hint: u.path }));
    for (const u of s?.units ?? []) {
      if (u.missing || opts.some((o) => o.value === u.id)) continue;
      const known = units.find((x) => x.id === u.id);
      opts.push({ value: u.id, label: known?.name || u.name || u.id, hint: known?.path });
    }
    return opts;
  });

  protected readonly goneUnits = computed(() => this.section()?.units.filter((u) => u.missing).length ?? 0);
  /** People of the rule the draft can't carry: gone from the directory, or
   *  without an email the picker could show. Saving drops them. */
  protected readonly goneUsers = computed(() => this.section()?.users.filter((u) => u.missing || !u.email).length ?? 0);

  private userIds(): string[] {
    const byEmail = new Map(this.users.users().map((u) => [u.email.toLowerCase(), u.id]));
    return this.pickedPeople().map((p) => byEmail.get(p.email.toLowerCase())).filter((id): id is string => !!id);
  }

  /** The admin changed something — what closing without saving would lose. */
  readonly edited = computed(() => {
    const s = this.section();
    if (!s) return false;
    const sameSet = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));
    const savedUnits = s.units.filter((u) => !u.missing).map((u) => u.id);
    const savedUsers = s.users.filter((u) => !u.missing && u.email).map((u) => u.id);
    return !sameSet(this.unitIds(), savedUnits) || !sameSet(this.userIds(), savedUsers);
  });

  /** Saving is worth it after an edit, or to drop the units and people the
   *  rule names but can no longer use. */
  protected readonly canSave = computed(() => this.edited() || this.goneUnits() > 0 || this.goneUsers() > 0);

  protected save(s: SectionView): void {
    this.busy.set(true);
    this.store.save(s.key, this.unitIds(), this.userIds()).subscribe({
      next: (stored) => {
        this.busy.set(false);
        this.toast.success(this.translate.instant('accessSections.saved'));
        // The admin may have opened or closed a section for themselves.
        this.store.refreshMine();
        this.saved.emit(stored);
      },
      error: () => {
        this.busy.set(false);
        this.toast.danger(this.translate.instant('accessSections.saveFailed'));
      },
    });
  }

  protected toggleLog(): void {
    const s = this.section();
    if (!s) return;
    if (this.logOpen()) {
      this.logOpen.set(false);
      return;
    }
    this.logOpen.set(true);
    this.log.set([]);
    this.logRead.load(() => this.store.log(s.key), (rows) => this.log.set(rows));
  }

  /** A journal row in words: which units and people were added or removed. */
  protected describe(row: SectionChange): string[] {
    const unit = (id: string) => this.users.orgUnits().find((u) => u.id === id)?.name ?? id;
    const user = (id: string) => this.users.byId(id)?.name ?? id;
    const out: string[] = [];
    const line = (key: string, ids: string[] | undefined, name: (id: string) => string) => {
      if (ids?.length) out.push(this.translate.instant(key) + ': ' + ids.map(name).join(', '));
    };
    line('accessSections.log.addedUnits', row.addedUnits, unit);
    line('accessSections.log.removedUnits', row.removedUnits, unit);
    line('accessSections.log.addedUsers', row.addedUsers, user);
    line('accessSections.log.removedUsers', row.removedUsers, user);
    return out;
  }
}
