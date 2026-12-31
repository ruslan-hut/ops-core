import { DatePipe, NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, signal, untracked } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { map } from 'rxjs';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { matchesQuery } from '../../../ui/search';
import { bindQueryParams } from '../../core/list-query';
import { AUDIT_TYPES, NextStep, OneCAuditStore, QueueRow, REPORT_STAGES } from '../../state/onec-audit.store';
import { statusToken, tooLong, waitsForOwner } from './audit-view';

/**
 * The 1C audit section (/onec-audit): the agent's queue of configuration objects, the
 * ones waiting for the owner first, and the step the agent takes next. Only
 * the section's people get here — the route guard and the server's gate.
 */
@Component({
  selector: 'op-audit-list',
  imports: [
    DatePipe, FormsModule, NgTemplateOutlet, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, InputComponent,
    ModalComponent, PageComponent, SearchBoxComponent, SelectComponent, ToolbarComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'onecAudit.title' | translate">
      <ds-button ngProjectAs="[ds-page-actions]" variant="primary" size="toolbar" (click)="openAdd()"
                 [ariaLabel]="'onecAudit.add.title' | translate">
        <ds-icon ds-button-leading name="add" [size]="18" />
        <span class="ds-label-wide">{{ 'onecAudit.add.button' | translate }}</span>
      </ds-button>

      <ds-toolbar>
        <ds-search-box size="toolbar" [value]="q()" (valueChange)="search($event)"
                       [placeholder]="'onecAudit.search' | translate" />
      </ds-toolbar>

      <div class="au__results">
      @if (loading() && rows().length === 0) {
        <p class="au__state">{{ 'common.loading' | translate }}</p>
      } @else if (failed()) {
        <ds-card padding="lg">
          <div class="au__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'onecAudit.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else {
        <p class="au__next">
          <ds-icon name="smart_toy" [size]="16" />
          @if (next(); as n) {
            @if (n.kind === 'idle') {
              {{ 'onecAudit.next.idle' | translate }}
            } @else {
              @if (n.kind === 'check') {
                {{ 'onecAudit.next.check' | translate }}
              } @else {
                {{ 'onecAudit.next.writes' | translate }}
                <span class="au__stage au__stage--next ds-tabular" aria-hidden="true">{{ n.kind.replace('stage', '') }}</span>
                <strong>{{ ('onecAudit.stageName.' + n.kind.replace('stage', '')) | translate }}</strong>
                {{ 'onecAudit.next.for' | translate }}
              }
              @if (n.object) { <a class="au__link" [routerLink]="['/onec-audit', n.objectId]" [queryParams]="queueQuery()">{{ n.object }}</a> }
            }
          }
        </p>

        @if (rows().length === 0) {
          <ds-card padding="lg">
            <div class="au__state">
              <ds-icon name="fact_check" [size]="32" />
              <span>{{ (q() ? 'onecAudit.emptyFiltered' : 'onecAudit.empty') | translate }}</span>
            </div>
          </ds-card>
        } @else if (active().length) {
          <ng-container [ngTemplateOutlet]="listTpl" [ngTemplateOutletContext]="{ $implicit: active() }" />
        }
        @if (dropped().length > 0) {
          <ds-button class="au__dropped-toggle" variant="ghost" size="sm" (click)="showDropped.set(!showDropped())">
            <ds-icon [name]="showDropped() ? 'expand_less' : 'expand_more'" [size]="16" />
            {{ showDropped() ? ('onecAudit.dropped.hide' | translate) : ('onecAudit.dropped.show' | translate: { count: dropped().length }) }}
          </ds-button>
          @if (showDropped()) {
            <ng-container [ngTemplateOutletContext]="{ $implicit: dropped() }" [ngTemplateOutlet]="listTpl" />
          }
        }
      }
      </div>
    </ds-page>

    <ng-template #listTpl let-list>
      <div class="ds-table-wrap ds-table-wrap--fit au__desktop">
        <table class="ds-table au__table">
          <thead>
            <tr>
              <th>{{ 'onecAudit.col.object' | translate }}</th>
              <th>{{ 'onecAudit.col.status' | translate }}</th>
              <th class="ds-table__p2">{{ 'onecAudit.col.stages' | translate }}</th>
              <th>5 · {{ 'onecAudit.col.checks' | translate }}</th>
              <th class="ds-table__num ds-table__p3">{{ 'onecAudit.col.priority' | translate }}</th>
              <th class="ds-table__num ds-table__p2">{{ 'onecAudit.col.updated' | translate }}</th>
            </tr>
          </thead>
          <tbody>
            @for (r of list; track r.id) {
              <tr [class.au__row--wait]="waits(r)">
                <td>
                  <a class="au__link" [routerLink]="['/onec-audit', r.id]" [queryParams]="queueQuery()">{{ r.metaName }}</a>
                  <div class="au__sub">{{ r.metaType }}@if (r.origin.kind === 'found') {, {{ 'onecAudit.origin.found' | translate }} }</div>
                  @if (r.drop) { <div class="au__sub au__reason">{{ r.drop.reason }}</div> }
                </td>
                <td><ds-chip variant="status" [token]="token(r)">{{ ('onecAudit.status.' + r.status) | translate }}</ds-chip></td>
                <td class="ds-table__p2">
                  <span class="au__stages">
                    @for (s of stages; track s) {
                      <span class="au__stage ds-tabular" role="img" [class.au__stage--done]="r.stagesDone.includes(s)"
                            [attr.aria-label]="stageLabel(r, s)" [title]="stageLabel(r, s)">
                        {{ s }}<ds-icon [name]="r.stagesDone.includes(s) ? 'check' : 'remove'" [size]="12" />
                      </span>
                    }
                  </span>
                </td>
                <td class="au__sub ds-tabular">{{ lines()[r.id] || '—' }}</td>
                <td class="ds-table__num ds-table__p3">{{ r.priority }}</td>
                <td class="ds-table__num ds-table__p2 au__sub">{{ r.updatedAt | date: 'd MMM, HH:mm' }}</td>
              </tr>
            }
          </tbody>
        </table>
      </div>

      <ul class="au__mobile">
        @for (r of list; track r.id) {
          <li>
            <a class="au__card" [class.au__row--wait]="waits(r)" [routerLink]="['/onec-audit', r.id]" [queryParams]="queueQuery()">
              <span class="au__card-head">
                <span class="au__card-title">{{ r.metaName }}</span>
                <ds-chip variant="status" [token]="token(r)">{{ ('onecAudit.status.' + r.status) | translate }}</ds-chip>
              </span>
              <span class="au__sub">{{ r.metaType }} · {{ 'onecAudit.col.priority' | translate }} {{ r.priority }}</span>
              @if (lines()[r.id]; as line) { <span class="au__sub">5 · {{ 'onecAudit.col.checks' | translate }} · {{ line }}</span> }
              @if (r.drop) { <span class="au__sub">{{ r.drop.reason }}</span> }
            </a>
          </li>
        }
      </ul>
    </ng-template>

    <ds-modal [open]="adding()" (closed)="closeAdd()" [ariaLabel]="'onecAudit.add.title' | translate">
      <div class="ds-modal__header"><h2 class="ds-h3">{{ 'onecAudit.add.title' | translate }}</h2></div>
      <div class="ds-modal__body au__form" [attr.inert]="saving() ? '' : null">
        <ds-select [label]="'onecAudit.add.type' | translate" [help]="'fieldHelp.onecAudit.type' | translate"
                   [options]="typeOptions" [ngModel]="addType()" (ngModelChange)="addType.set($event)" />
        <ds-input [label]="'onecAudit.add.name' | translate" [help]="'fieldHelp.onecAudit.name' | translate"
                  [placeholder]="'onecAudit.add.namePlaceholder' | translate"
                  [ngModel]="addName()" (ngModelChange)="addName.set($event)" />
        <ds-input [label]="'onecAudit.add.reason' | translate" [help]="'fieldHelp.onecAudit.reason' | translate"
                  [multiline]="true" [rows]="3" [error]="tooLong(addReason()) ? ('onecAudit.tooLong' | translate) : undefined" [ngModel]="addReason()" (ngModelChange)="addReason.set($event)" />
        <ds-input [label]="'onecAudit.add.priority' | translate" [help]="'fieldHelp.onecAudit.priority' | translate"
                  type="number" [error]="invalidPriority() ? ('onecAudit.range' | translate) : undefined" [ngModel]="addPriority()" (ngModelChange)="addPriority.set($event)" />
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" [disabled]="saving()" (click)="closeAdd()">{{ 'common.cancel' | translate }}</ds-button>
        <ds-button variant="primary" [loading]="saving()" [disabled]="!addName().trim() || invalidPriority() || tooLong(addReason())" (click)="add()">
          {{ 'onecAudit.add.submit' | translate }}
        </ds-button>
      </div>
    </ds-modal>
  `,
  styles: [`
    .au__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .au__next { margin-bottom: .75rem; display: flex; align-items: center; flex-wrap: wrap; gap: 0.375rem; font-size: 0.875rem; color: var(--text-secondary); }
    .au__link { color: var(--accent-soft-fg); font-weight: 600; text-decoration: none; }
    .au__link:hover { text-decoration: underline; }
    .au__link:focus-visible, .au__card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .au__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .au__table td { vertical-align: top; }
    .au__row--wait td:first-child { box-shadow: inset 3px 0 0 var(--status-review-fg); }
    .au__stages { display: inline-flex; gap: 0.25rem; }
    .au__stage {
      display: inline-flex; align-items: center; justify-content: center; min-width: 1.625rem; height: 1.25rem; border-radius: var(--radius-sm);
      font-family: var(--font-compact-narrow); font-size: 0.75rem;
      background: var(--surface-sunken); color: var(--text-muted);
    }
    .au__stage--done { background: var(--status-done-bg); color: var(--status-done-fg); }
    .au__stage--next { background: var(--accent-soft); color: var(--accent); }
    .au__desktop { display: none; }
    .au__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .au__card {
      display: flex; flex-direction: column; gap: 0.375rem; padding: 0.875rem 1rem; font-size: 0.875rem;
      color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card);
    }
    .au__card.au__row--wait { box-shadow: inset 3px 0 0 var(--status-review-fg), var(--shadow-card); }
    .au__card-head { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; }
    .au__card-title { font-weight: 500; color: var(--accent); }
    .au__reason { overflow-wrap: anywhere; }
    .au__dropped-toggle { align-self: flex-start; }
    .au__form { display: flex; flex-direction: column; gap: 0.875rem; }
    .au__results { container-type: inline-size; }
    .au__link { overflow-wrap: anywhere; }
    @container (min-width: 52rem) {
      .au__desktop { display: block; }
      .au__mobile { display: none; }
    }
  `],
})
export class AuditListComponent {
  private readonly store = inject(OneCAuditStore);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly stages = REPORT_STAGES;
  protected readonly q = signal('');
  protected readonly all = signal<QueueRow[]>([]);
  protected readonly next = signal<NextStep | null>(null);
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);

  protected readonly rows = computed(() => {
    const q = this.q();
    return q ? this.all().filter((r) => matchesQuery(q, r.key, r.origin.reason)) : this.all();
  });

  /** The owner's dropped objects sit apart, below the queue, folded. */
  protected readonly active = computed(() => this.rows().filter((r) => r.status !== 'dropped'));
  protected readonly dropped = computed(() => this.rows().filter((r) => r.status === 'dropped'));
  protected readonly showDropped = signal(false);

  protected readonly adding = signal(false);
  protected readonly saving = signal(false);
  protected readonly addType = signal<string>('Document');
  protected readonly addName = signal('');
  protected readonly addReason = signal('');
  protected readonly addPriority = signal<number | string>(50);
  protected readonly tooLong = tooLong;
  protected readonly invalidPriority = computed(() => {
    const n = Number(this.addPriority());
    return !Number.isInteger(n) || n < 1 || n > 99;
  });
  protected readonly queueQuery = computed(() => ({ q: this.q() || null, dropped: this.showDropped() ? '1' : '0' }));
  protected readonly typeOptions: DsSelectOption[] = AUDIT_TYPES.map((t) => ({ value: t, label: t }));

  /** Re-read on a language switch: the check lines are translated in code. */
  private readonly lang = toSignal(this.translate.onLangChange.pipe(map((e) => e.lang)),
    { initialValue: this.translate.currentLang });

  /** Each row's checks in words, empty while it has none. */
  protected readonly lines = computed<Record<string, string>>(() => {
    this.lang();
    const out: Record<string, string> = {};
    for (const r of this.all()) {
      const c = r.checks;
      const done = c.done ?? 0;
      const planned = (c.approved ?? 0) + done;
      const parts: string[] = [];
      if (planned > 0) parts.push(this.translate.instant('onecAudit.checksDone', { done, planned }));
      if (c.proposed) parts.push(this.translate.instant('onecAudit.checksToDecide', { count: c.proposed }));
      out[r.id] = parts.join(', ');
    }
    return out;
  });

  private loadSeq = 0;

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.q(), set: v => this.search(v) },
      { key: 'dropped', get: () => this.showDropped() ? '1' : '0', set: v => this.showDropped.set(v === '1') },
    ]);
    this.load();
    // The store keeps its last event; only one arriving after we opened counts.
    const opened = this.store.changed()?.seq;
    effect(() => {
      const ch = this.store.changed();
      if (ch && ch.seq !== opened) untracked(() => this.load());
    });
  }

  load(): void {
    const n = ++this.loadSeq;
    this.loading.set(true);
    this.failed.set(false);
    this.store.queue().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        if (n !== this.loadSeq) return;
        this.all.set(r.objects);
        this.next.set(r.next);
        this.loading.set(false);
      },
      error: () => {
        if (n !== this.loadSeq) return;
        this.failed.set(true);
        this.loading.set(false);
      },
    });
  }

  protected search(value: string): void {
    this.q.set(value);
    this.showDropped.set(!!value.trim());
  }

  protected stageLabel(row: QueueRow, stage: number): string {
    const key = row.stagesDone.includes(stage) ? 'stageDone' : 'stageMissing';
    return this.translate.instant('onecAudit.' + key, { stage }) + ' · ' + this.translate.instant('onecAudit.stageName.' + stage);
  }

  protected token(r: QueueRow): string {
    return statusToken(r.status);
  }

  protected waits(r: QueueRow): boolean {
    return waitsForOwner(r.status);
  }

  protected closeAdd(): void {
    if (!this.saving()) this.adding.set(false);
  }

  protected openAdd(): void {
    this.addName.set('');
    this.addReason.set('');
    this.addPriority.set(50);
    this.adding.set(true);
  }

  protected add(): void {
    if (this.saving() || !this.addName().trim() || this.invalidPriority() || tooLong(this.addReason())) return;
    const priority = Number(this.addPriority());
    this.saving.set(true);
    this.store.enqueue({ type: this.addType(), name: this.addName().trim(), reason: this.addReason().trim(), priority }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        this.saving.set(false);
        this.adding.set(false);
        if (r.dropped) this.toast.warning(this.translate.instant('onecAudit.add.dropped'));
        else if (!r.created) this.toast.show(this.translate.instant('onecAudit.add.exists'));
        this.router.navigate(['/onec-audit', r.object.id], { queryParams: this.queueQuery() });
      },
      error: (err) => {
        this.saving.set(false);
        this.toast.danger(this.translate.instant(err.status === 0 ? 'onecAudit.network' : 'onecAudit.add.failed'));
      },
    });
  }
}
