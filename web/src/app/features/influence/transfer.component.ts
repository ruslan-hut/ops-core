import { ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent, ChipComponent, ToastService } from '../../../ui';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { InfluenceDirectoryStore, TransferEntity, TransferPlan } from '../../state/influence.store';
import { InfluenceTransferBundleComponent } from './transfer-bundle.component';
import { TRANSFER_LABEL, TRANSFER_ORDER, transferReasonKey } from './transfer-bundle';

/**
 * Marketing · moving the MVP's data in. The team exports the influence
 * dashboard page into a sheet; this screen reads that export, says what it
 * would do, and then does it.
 *
 * Preview and commit send the same file: the commit re-plans against the data
 * as it stands, so nothing is applied from a decision that has gone stale.
 * The screen is temporary by design — once the move is done the sheet is
 * closed and OpsCore is the only source (I9).
 */
@Component({
  selector: 'op-influence-transfer',
  standalone: true,
  imports: [
    TranslateModule, ButtonComponent, ChipComponent, SegComponent, InfluenceTransferBundleComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <op-influence-transfer-bundle />
    <details class="tr__single">
    <summary>{{ 'influence.transfer.bundle.single' | translate }}</summary>
    <div class="tr">
      <p class="inf-sub inf-onpage tr__hint">{{ 'influence.transfer.hint' | translate }}</p>

      <div class="inf-filters tr__bar">
        <ds-seg [manual]="true" [options]="entities()" [value]="entity()" (change)="setEntity($event)"
                [inline]="true" [ariaLabel]="'influence.transfer.entity' | translate" />
        <label class="tr__file">
          <input type="file" accept=".csv,.tsv,text/csv,text/tab-separated-values"
                 (change)="pick($event)" />
          <span>{{ file()?.name || ('influence.transfer.choose' | translate) }}</span>
        </label>
        <ds-button size="sm" variant="secondary" [disabled]="!file() || busy()" (click)="run(false)">
          {{ 'influence.transfer.preview' | translate }}
        </ds-button>
        <ds-button size="sm" variant="primary" [disabled]="!plan() || busy()" (click)="run(true)">
          {{ 'influence.transfer.commit' | translate }}
        </ds-button>
      </div>

      @if (plan(); as p) {
        <section class="inf-band">
          <div class="tr__counts">
            <span>{{ 'influence.transfer.counts.create' | translate: { n: p.create } }}</span>
            <span>{{ 'influence.transfer.counts.update' | translate: { n: p.update } }}</span>
            <span>{{ 'influence.transfer.counts.unchanged' | translate: { n: p.unchanged } }}</span>
            <span [class.inf-bad]="p.skipped > 0">{{ 'influence.transfer.counts.skipped' | translate: { n: p.skipped } }}</span>
            @if (p.delete) {
              <span class="inf-bad">{{ 'influence.transfer.counts.delete' | translate: { n: p.delete } }}</span>
            }
            @if (p.applied) {
              <span class="tr__applied">{{ 'influence.transfer.counts.applied' | translate: { n: p.applied } }}</span>
            }
          </div>
          @if (p.deletedFacts) {
            <p class="inf-bad">{{ 'influence.transfer.deletedFacts' | translate: { n: p.deletedFacts } }}</p>
          }
        </section>

        <section class="inf-band">
          <div class="inf-wrap">
          <table class="inf-tbl inf-tbl--top">
            <thead>
              <tr>
                <th>{{ 'influence.transfer.field.line' | translate }}</th>
                <th>{{ 'influence.transfer.field.key' | translate }}</th>
                <th>{{ 'influence.transfer.field.action' | translate }}</th>
                <th>{{ 'influence.transfer.field.fields' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (row of p.rows; track $index) {
                <tr>
                  <td class="inf-num">{{ row.line || '' }}</td>
                  <td>{{ row.key }}</td>
                  <td>
                    <ds-chip variant="neutral" size="sm">{{ 'influence.transfer.action.' + row.action | translate }}</ds-chip>
                  </td>
                  <td class="tr__fields">
                    @if (row.reason) {
                      <span class="inf-bad">{{ reasonKey(p.entity, row.reason) | translate }}</span>
                    } @else if (p.entity === 'countryPartners') {
                      <span class="inf-na">@for (field of row.fields; track field; let last = $last) {
                        {{ 'influence.countryPartners.' + field | translate }}{{ last ? '' : ', ' }}
                      }</span>
                    } @else {
                      <span class="inf-na">{{ (row.fields || []).join(', ') }}</span>
                    }
                  </td>
                </tr>
              }
            </tbody>
          </table>
          </div>
        </section>
      } @else {
        <div class="inf-empty">
          <p>{{ 'influence.transfer.empty' | translate }}</p>
        </div>
      }
    </div>
    </details>
  `,
  styles: [`
    .tr { display: flex; flex-direction: column; gap: 20px; }
    .tr__single { margin-top: 24px; }
    .tr__single summary { cursor: pointer; margin-bottom: 16px; color: var(--text-secondary); }
    .tr__hint { max-width: 60rem; }
    /* The picker holds three words; without this the flex row squeezes it to
       single letters. */
    .tr__bar ds-seg { flex: 0 0 auto; }
    .tr__file {
      display: inline-flex; align-items: center; gap: 8px; cursor: pointer;
      padding: 4px 12px; min-height: 32px;
      border: 1px solid var(--border-strong); border-radius: var(--radius-pill);
      background: var(--surface-sunken);
      color: var(--text-secondary); font-size: 13px;
    }
    .tr__file input { display: none; }
    .tr__counts { display: flex; gap: 16px; flex-wrap: wrap; color: var(--text-secondary); }
    .tr__applied { color: var(--accent); font-weight: 700; }
    .tr__fields { font-size: 12px; }
  `]
})
export class InfluenceTransferComponent {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly cdr = inject(ChangeDetectorRef);

  protected readonly entity = signal<TransferEntity>('bloggers');
  protected readonly file = signal<File | null>(null);
  protected readonly plan = signal<TransferPlan | null>(null);
  protected readonly busy = signal(false);

  protected readonly entities = (): DsSegOption[] =>
    TRANSFER_ORDER.map((value) => ({ value, label: this.translate.instant(TRANSFER_LABEL[value]) }));

  protected readonly reasonKey = transferReasonKey;

  protected setEntity(e: string): void {
    this.entity.set(e as TransferEntity);
    this.plan.set(null);
  }

  protected pick(event: Event): void {
    const input = event.target as HTMLInputElement;
    this.file.set(input.files?.[0] ?? null);
    this.plan.set(null);
  }

  protected run(commit: boolean): void {
    const file = this.file();
    if (!file) return;
    this.busy.set(true);
    this.store.transfer(this.entity(), file, commit)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (p) => {
          this.plan.set(p);
          this.busy.set(false);
          this.cdr.markForCheck();
          if (commit) {
            this.toast.success(this.translate.instant('influence.transfer.done', { n: p.applied ?? 0 }));
          }
        },
        error: (e: unknown) => {
          this.busy.set(false);
          this.cdr.markForCheck();
          const body = (e as { error?: { code?: string; details?: { looksLike?: string } } })?.error;
          const code = body?.code;
          const key = code ? 'influence.transfer.errors.' + code : 'common.error';
          const looksLike = this.entities().find((o) => o.value === body?.details?.looksLike);
          const text = this.translate.instant(key, { entity: looksLike?.label ?? '' });
          this.toast.danger(text === key ? this.translate.instant('common.error') : text);
        },
      });
  }
}
