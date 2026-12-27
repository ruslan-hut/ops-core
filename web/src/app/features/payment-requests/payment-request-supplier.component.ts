import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { catchError, of, switchMap } from 'rxjs';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { SelectComponent } from '../../../ui/primitives/select.component';
import { TranslationService } from '../../core/i18n/translation.service';
import { ChoiceItem, NewSupplier, Pick, SupplierCheck } from '../../shared/payment-request-draft';
import { PaymentRequestDraftsStore } from '../../state/payment-request-drafts.store';

/** What the author chose instead of a new supplier: a counterparty 1C has, and an IBAN to add to it. */
export interface ExistingSupplier {
  counterparty: Pick;
  iban?: string;
}

/**
 * A supplier not in 1C yet, typed by the author. Which codes a type shows and
 * requires comes from 1C (supplier_fields); 1C creates the card when the
 * request is sent. The check against 1C lives in the form, which also decides
 * whether Send is allowed; this only shows its answer.
 */
@Component({
  selector: 'op-payment-request-supplier',
  imports: [FormsModule, TranslateModule, ButtonComponent, IconComponent, InputComponent, SelectComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="prs">
      <div class="prs__head">
        <span class="prs__title">{{ 'paymentRequests.supplier.title' | translate }}</span>
        @if (editable()) {
          <ds-button variant="link" size="sm" (click)="cancel.emit()">{{ 'paymentRequests.supplier.back' | translate }}</ds-button>
        }
      </div>

      <div class="prs__row">
        <ds-select [label]="'paymentRequests.supplier.type' | translate" [options]="typeOptions()"
                   [disabled]="!editable()" [invalid]="!!errors()['supplier.type']"
                   [placeholder]="'paymentRequests.form.pick' | translate"
                   [ngModel]="value().type?.ref ?? ''" (ngModelChange)="pickType($event)" />
        <ds-select [label]="'paymentRequests.supplier.kind' | translate" [options]="kindOptions()"
                   [disabled]="!editable()" [invalid]="!!errors()['supplier.kind']"
                   [placeholder]="'paymentRequests.form.pick' | translate"
                   [ngModel]="value().kind?.ref ?? ''" (ngModelChange)="pickKind($event)" />
      </div>
      @if (errors()['supplier.type']; as e) { <p class="prs__error">{{ e }}</p> }
      @if (errors()['supplier.kind']; as e) { <p class="prs__error">{{ e }}</p> }

      <ds-input [label]="'paymentRequests.supplier.name' | translate" [readonly]="!editable()"
                [invalid]="!!errors()['supplier.name']" [error]="errors()['supplier.name']"
                [ngModel]="value().name ?? ''" (ngModelChange)="patch({ name: $event })" />
      <ds-input [label]="'paymentRequests.supplier.fullName' | translate" [readonly]="!editable()"
                [hint]="'paymentRequests.supplier.fullNameHint' | translate"
                [invalid]="!!errors()['supplier.full_name']" [error]="errors()['supplier.full_name']"
                [ngModel]="value().fullName ?? ''" (ngModelChange)="patch({ fullName: $event })" />

      @if (codeField(); as f) {
        <ds-input inputmode="numeric" autocomplete="off" [readonly]="!editable()"
                  [label]="(f.title || ('paymentRequests.supplier.code' | translate)) + (f.required ? ' *' : '')"
                  [hint]="f.hint" [placeholder]="f.placeholder ?? ''"
                  [invalid]="!!codeError()" [error]="codeError()"
                  [ngModel]="value().code ?? ''" (ngModelChange)="patch({ code: $event })" />
      }
      @if (innField(); as f) {
        <ds-input inputmode="numeric" autocomplete="off" [readonly]="!editable()"
                  [label]="(f.title || ('paymentRequests.supplier.inn' | translate)) + (f.required ? ' *' : '')"
                  [hint]="f.hint" [placeholder]="f.placeholder ?? ''"
                  [invalid]="!!errors()['supplier.inn']" [error]="errors()['supplier.inn']"
                  [ngModel]="value().inn ?? ''" (ngModelChange)="patch({ inn: $event })" />
      }

      <ds-input autocomplete="off" [readonly]="!editable()"
                [label]="('paymentRequests.supplier.iban' | translate) + ' *'"
                [placeholder]="'UA00 0000 0000 0000 0000 0000 0000 0'"
                [invalid]="!!ibanError()" [error]="ibanError()"
                [ngModel]="value().iban ?? ''" (ngModelChange)="patch({ iban: $event })" />
      <ds-input inputmode="tel" autocomplete="off" [readonly]="!editable()"
                [label]="'paymentRequests.supplier.phone' | translate"
                [hint]="'paymentRequests.supplier.phoneHint' | translate"
                [invalid]="!!errors()['supplier.phone']" [error]="errors()['supplier.phone']"
                [ngModel]="value().phone ?? ''" (ngModelChange)="patch({ phone: $event })" />

      @if (checkFailed()) {
        <p class="prs__muted">{{ 'paymentRequests.supplier.checkFailed' | translate }}</p>
      }
      @if (check(); as c) {
        @switch (c.outcome) {
          @case ('existing') {
            <div class="prs__note prs__note--info" role="status">
              <ds-icon name="info" [size]="18" />
              <div class="prs__note-text">
                <span>{{ 'paymentRequests.supplier.existing' | translate: { name: c.counterparty?.name ?? '' } }}</span>
                @if (editable() && c.counterparty) {
                  <ds-button variant="secondary" size="sm" (click)="use(c.counterparty, false)">
                    {{ 'paymentRequests.supplier.useIt' | translate }}
                  </ds-button>
                }
              </div>
            </div>
          }
          @case ('add_account') {
            <div class="prs__note prs__note--info" role="status">
              <ds-icon name="info" [size]="18" />
              <div class="prs__note-text">
                <span>{{ 'paymentRequests.supplier.addAccount' | translate: { name: c.counterparty?.name ?? '' } }}</span>
                @if (editable() && c.counterparty) {
                  <ds-button variant="secondary" size="sm" (click)="use(c.counterparty, true)">
                    {{ 'paymentRequests.supplier.useItWithAccount' | translate }}
                  </ds-button>
                }
              </div>
            </div>
          }
          @case ('conflict') {
            <div class="prs__note prs__note--error" role="alert">
              <ds-icon name="block" [size]="18" />
              <span class="prs__note-text">{{ 'paymentRequests.supplier.conflict' | translate }}</span>
            </div>
          }
          @case ('candidates') {
            <div class="prs__note prs__note--warn" role="status">
              <ds-icon name="help" [size]="18" />
              <div class="prs__note-text">
                <span>{{ 'paymentRequests.supplier.candidates' | translate }}</span>
                <span class="prs__candidates">
                  @for (p of c.candidates ?? []; track p.ref) {
                    <ds-button variant="secondary" size="sm" [disabled]="!editable()" (click)="use(p, false)">{{ p.name }}</ds-button>
                  }
                </span>
                <span class="prs__muted">{{ 'paymentRequests.supplier.candidatesHint' | translate }}</span>
              </div>
            </div>
          }
          @case ('new') {
            <p class="prs__muted">{{ 'paymentRequests.supplier.new' | translate }}</p>
          }
        }
      }
    </div>
  `,
  styles: [`
    .prs {
      display: flex; flex-direction: column; gap: 0.875rem; padding: 0.875rem 1rem;
      border: 1px solid var(--border-default); border-radius: var(--radius-md); background: var(--surface-sunken);
    }
    .prs__head { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; }
    .prs__title { font-size: 0.875rem; font-weight: 600; }
    .prs__row { display: grid; grid-template-columns: 1fr; gap: 0.875rem; }
    @media (min-width: 600px) { .prs__row { grid-template-columns: 1fr 1fr; } }
    .prs__error { margin: 0; font-size: 0.8125rem; color: var(--status-blocked-fg); }
    .prs__muted { margin: 0; font-size: 0.8125rem; color: var(--text-secondary); }
    .prs__note { display: flex; align-items: flex-start; gap: 0.625rem; padding: 0.625rem 0.75rem; border-radius: var(--radius-md); border: 1px solid; }
    .prs__note-text { display: flex; flex-direction: column; align-items: flex-start; gap: 0.5rem; flex: 1; min-width: 0; font-size: 0.875rem; }
    .prs__note--info { background: var(--status-ready-bg); border-color: var(--status-ready-border); }
    .prs__note--info > ds-icon { color: var(--status-ready-fg); }
    .prs__note--warn { background: var(--status-review-bg); border-color: var(--status-review-border); }
    .prs__note--warn > ds-icon { color: var(--status-review-fg); }
    .prs__note--error { background: var(--status-blocked-bg); border-color: var(--status-blocked-border); }
    .prs__note--error > ds-icon { color: var(--status-blocked-fg); }
    .prs__candidates { display: flex; flex-wrap: wrap; gap: 0.375rem; }
  `],
})
export class PaymentRequestSupplierComponent {
  private readonly store = inject(PaymentRequestDraftsStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  readonly value = input.required<NewSupplier>();
  readonly editable = input(true);
  /** Error text by field ("supplier.code"), already translated. */
  readonly errors = input<Record<string, string>>({});
  /** The form's check of the typed values against 1C; null while none ran. */
  readonly check = input<SupplierCheck | null>(null);
  /** The check could not reach 1C. */
  readonly checkFailed = input(false);

  readonly valueChange = output<NewSupplier>();
  readonly useExisting = output<ExistingSupplier>();
  readonly cancel = output<void>();

  private readonly types = toSignal(this.store.choices('enterprise_type').pipe(catchError(() => of([]))), { initialValue: [] });
  private readonly kinds = toSignal(this.store.choices('supplier_kind').pipe(catchError(() => of([]))), { initialValue: [] });
  private readonly fields = toSignal(
    toObservable(computed(() => this.value().type?.ref ?? '')).pipe(
      switchMap((type) => (type
        ? this.store.choices('supplier_fields', { owner: type }).pipe(catchError(() => of([] as ChoiceItem[])))
        : of([] as ChoiceItem[]))),
    ),
    { initialValue: [] as ChoiceItem[] },
  );

  protected readonly typeOptions = computed(() => this.types().map((t) => ({ value: t.ref ?? '', label: t.name })));
  protected readonly kindOptions = computed(() => this.kinds().map((k) => ({ value: k.ref ?? '', label: k.name })));
  protected readonly codeField = computed(() => this.fields().find((f) => f.field === 'code'));
  protected readonly innField = computed(() => this.fields().find((f) => f.field === 'inn'));

  /** A failed checksum shows as soon as the check answers, before any Save. */
  protected readonly codeError = computed(() => this.errors()['supplier.code'] || this.checksum(this.check()?.code));
  protected readonly ibanError = computed(() => this.errors()['supplier.iban'] || this.checksum(this.check()?.iban));

  private checksum(c: string | undefined): string {
    this.i18n.lang();
    return c === 'failed' ? this.translate.instant('paymentRequests.form.error.checksum') : '';
  }

  protected patch(change: Partial<NewSupplier>): void {
    this.valueChange.emit({ ...this.value(), ...change });
  }

  protected pickType(ref: string): void {
    const t = this.types().find((x) => x.ref === ref);
    if (t?.ref === this.value().type?.ref) return;
    // Another type shows other codes: a hidden one must not ride along.
    this.patch({ type: t?.ref ? { ref: t.ref, name: t.name } : undefined, code: undefined, inn: undefined });
  }

  protected pickKind(ref: string): void {
    const k = this.kinds().find((x) => x.ref === ref);
    this.patch({ kind: k?.ref ? { ref: k.ref, name: k.name } : undefined });
  }

  protected use(counterparty: Pick, withAccount: boolean): void {
    this.useExisting.emit({ counterparty, iban: withAccount ? this.value().iban : undefined });
  }
}
