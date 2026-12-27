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
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { matchesQuery } from '../../../ui/search';
import { bindQueryParams } from '../../core/list-query';
import { AUDIT_TYPES, NextStep, OneCAuditStore, QueueRow, REPORT_STAGES } from '../../state/onec-audit.store';
import { statusToken, waitsForOwner } from './audit-view';

/**
 * The 1C audit section (/onec-audit): the agent's queue of configuration objects, the
 * ones waiting for the owner first, and the step the agent takes next. Only
 * the section's people get here — the route guard and the server's gate.
 */
@Component({
  selector: 'op-audit-list',
  imports: [
    DatePipe, FormsModule, NgTemplateOutlet, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, EyebrowComponent, IconComponent, InputComponent,
    ModalComponent, SearchBoxComponent, SelectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="au">
      <header class="au__head">
        <div class="au__titles">
          <ds-eyebrow class="ds-hide-phone" domain="process" />
          <h1 class="ds-h1 au__title">{{ 'onecAudit.title' | translate }}</h1>
        </div>
        <ds-button variant="primary" size="sm" (click)="openAdd()" [ariaLabel]="'onecAudit.add.title' | translate">
          <ds-icon name="add" [size]="16" /><span class="ds-label-wide">{{ 'onecAudit.add.button' | translate }}</span>
        </ds-button>
      </header>

      <div class="au__toolbar">
        <ds-search-box class="au__search" [value]="q()" (valueChange)="q.set($event)"
                       [placeholder]="'onecAudit.search' | translate" />
      </div>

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
              @if (n.object) { <a class="au__link" [routerLink]="['/onec-audit', n.objectId]">{{ n.object }}</a> }
            }
          }
        </p>

        @if (active().length === 0) {
          <ds-card padding="lg">
            <div class="au__state">
              <ds-icon name="fact_check" [size]="32" />
              <span>{{ (q() ? 'onecAudit.emptyFiltered' : 'onecAudit.empty') | translate }}</span>
            </div>
          </ds-card>
        } @else {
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

    <ng-template #listTpl let-list>
      <ds-card class="au__desktop" padding="none">
        <table class="ds-table au__table">
          <thead>
            <tr>
              <th>{{ 'onecAudit.col.object' | translate }}</th>
              <th>{{ 'onecAudit.col.status' | translate }}</th>
              <th>{{ 'onecAudit.col.stages' | translate }}</th>
              <th>{{ 'onecAudit.col.checks' | translate }}</th>
              <th class="au__num">{{ 'onecAudit.col.priority' | translate }}</th>
              <th class="au__num">{{ 'onecAudit.col.updated' | translate }}</th>
            </tr>
          </thead>
          <tbody>
            @for (r of list; track r.id) {
              <tr [class.au__row--wait]="waits(r)">
                <td>
                  <a class="au__link" [routerLink]="['/onec-audit', r.id]">{{ r.metaName }}</a>
                  <div class="au__sub">{{ r.metaType }}@if (r.origin.kind === 'found') {, {{ 'onecAudit.origin.found' | translate }} }</div>
                  @if (r.drop) { <div class="au__sub au__reason">{{ r.drop.reason }}</div> }
                </td>
                <td><ds-chip variant="status" [token]="token(r)">{{ ('onecAudit.status.' + r.status) | translate }}</ds-chip></td>
                <td>
                  <span class="au__stages">
                    @for (s of stages; track s) {
                      <span class="au__stage ds-tabular" [class.au__stage--done]="r.stagesDone.includes(s)"
                            [attr.aria-label]="(r.stagesDone.includes(s) ? 'onecAudit.stageDone' : 'onecAudit.stageMissing') | translate: { stage: s }"
                            [title]="(r.stagesDone.includes(s) ? 'onecAudit.stageDone' : 'onecAudit.stageMissing') | translate: { stage: s }">{{ s }}</span>
                    }
                  </span>
                </td>
                <td class="au__sub ds-tabular">{{ lines()[r.id] || '—' }}</td>
                <td class="au__num ds-tabular">{{ r.priority }}</td>
                <td class="au__num au__sub ds-tabular">{{ r.updatedAt | date: 'd MMM, HH:mm' }}</td>
              </tr>
            }
          </tbody>
        </table>
      </ds-card>

      <ul class="au__mobile">
        @for (r of list; track r.id) {
          <li>
            <a class="au__card" [class.au__row--wait]="waits(r)" [routerLink]="['/onec-audit', r.id]">
              <span class="au__card-head">
                <span class="au__card-title">{{ r.metaName }}</span>
                <ds-chip variant="status" [token]="token(r)">{{ ('onecAudit.status.' + r.status) | translate }}</ds-chip>
              </span>
              <span class="au__sub">{{ r.metaType }}@if (lines()[r.id]; as line) {, {{ line }}}</span>
            </a>
          </li>
        }
      </ul>
    </ng-template>

    <ds-modal [open]="adding()" (closed)="adding.set(false)" [ariaLabel]="'onecAudit.add.title' | translate">
      <div class="ds-modal__header"><h2 class="ds-h3">{{ 'onecAudit.add.title' | translate }}</h2></div>
      <div class="ds-modal__body au__form">
        <ds-select [label]="'onecAudit.add.type' | translate" [help]="'fieldHelp.onecAudit.type' | translate"
                   [options]="typeOptions" [ngModel]="addType()" (ngModelChange)="addType.set($event)" />
        <ds-input [label]="'onecAudit.add.name' | translate" [help]="'fieldHelp.onecAudit.name' | translate"
                  [placeholder]="'onecAudit.add.namePlaceholder' | translate"
                  [ngModel]="addName()" (ngModelChange)="addName.set($event)" />
        <ds-input [label]="'onecAudit.add.reason' | translate" [help]="'fieldHelp.onecAudit.reason' | translate"
                  [multiline]="true" [rows]="3" [ngModel]="addReason()" (ngModelChange)="addReason.set($event)" />
        <ds-input [label]="'onecAudit.add.priority' | translate" [help]="'fieldHelp.onecAudit.priority' | translate"
                  type="number" [ngModel]="addPriority()" (ngModelChange)="addPriority.set($event)" />
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" (click)="adding.set(false)">{{ 'common.cancel' | translate }}</ds-button>
        <ds-button variant="primary" [loading]="saving()" [disabled]="!addName().trim()" (click)="add()">
          {{ 'onecAudit.add.submit' | translate }}
        </ds-button>
      </div>
    </ds-modal>
  `,
  styles: [`
    .au { padding: 1rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1200px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .au { padding: 1.5rem 2rem; } }
    .au__head { display: flex; align-items: flex-end; justify-content: space-between; gap: 0.75rem; }
    .au__titles { display: flex; flex-direction: column; gap: 0.125rem; min-width: 0; }
    .au__title { margin: 0; }
    .au__toolbar { display: flex; align-items: center; gap: 0.5rem; }
    .au__search { flex: 1 1 0; min-width: 0; max-width: 32rem; }
    .au__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .au__next { display: flex; align-items: center; flex-wrap: wrap; gap: 0.375rem; margin: 0; font-size: 0.875rem; color: var(--text-secondary); }
    .au__link { color: var(--accent); font-weight: 500; text-decoration: none; }
    .au__link:hover { text-decoration: underline; }
    .au__link:focus-visible, .au__card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .au__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .au__num { text-align: right; white-space: nowrap; }
    .au__table td { vertical-align: top; }
    .au__row--wait td:first-child { box-shadow: inset 3px 0 0 var(--status-review-fg); }
    .au__stages { display: inline-flex; gap: 0.25rem; }
    .au__stage {
      display: inline-grid; place-items: center; width: 1.25rem; height: 1.25rem; border-radius: var(--radius-sm);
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
    @media (min-width: 768px) {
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
    bindQueryParams([{ key: 'q', get: () => this.q(), set: (v) => this.q.set(v) }]);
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

  protected token(r: QueueRow): string {
    return statusToken(r.status);
  }

  protected waits(r: QueueRow): boolean {
    return waitsForOwner(r.status);
  }

  protected openAdd(): void {
    this.addName.set('');
    this.addReason.set('');
    this.addPriority.set(50);
    this.adding.set(true);
  }

  protected add(): void {
    const priority = Number(this.addPriority()) || undefined;
    this.saving.set(true);
    this.store.enqueue({ type: this.addType(), name: this.addName().trim(), reason: this.addReason().trim(), priority }).subscribe({
      next: (r) => {
        this.saving.set(false);
        this.adding.set(false);
        if (r.dropped) this.toast.warning(this.translate.instant('onecAudit.add.dropped'));
        else if (!r.created) this.toast.show(this.translate.instant('onecAudit.add.exists'));
        this.router.navigate(['/onec-audit', r.object.id]);
      },
      error: () => {
        this.saving.set(false);
        this.toast.danger(this.translate.instant('onecAudit.add.failed'));
      },
    });
  }
}
