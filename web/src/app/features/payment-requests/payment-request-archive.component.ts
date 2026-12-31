import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy,Component, computed, inject, input, output, signal } from '@angular/core';
import { formatAmount } from '../../shared/payment-request-format';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { FileViewerComponent } from '../../../ui/primitives/file-viewer.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { DsViewerImage, ImageViewerComponent } from '../../../ui/primitives/image-viewer.component';
import { ProgressComponent } from '../../../ui/primitives/progress.component';
import { FileViewTarget } from '../../../ui/file-view';
import {
  ArchiveFile, ArchiveItem, ArchiveView, FileMark, fileMark, sourceNames,
} from '../../shared/payment-request-archive';

const MARK_ICON: Record<FileMark, string> = {
  reading: 'progress_activity', failed: 'error', duplicate: 'content_copy', notDocument: 'help',
  payment: 'payments', check: 'warning', ok: 'check_circle',
};

/**
 * What the request's files were read into: the ones a person attached and the
 * ones OpsCore laid out of ZIP archives, what it passed over and why,
 * and the goods and services with a total per currency. The list is for
 * control; its sums are the server's.
 */
@Component({
  selector: 'op-payment-request-archive',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, TranslateModule, ButtonComponent, ChipComponent, FileViewerComponent, IconComponent, ImageViewerComponent, ProgressComponent],
  host: { class: 'pra' },
  template: `
    @let v = view();
    <div class="pra__head">
      <span class="pra__title">{{ (v.zips.length > 0 ? 'paymentRequests.archive.title' : 'paymentRequests.archive.titleFiles') | translate }}</span>
      @if (v.files.length > 0) {
        <button type="button" class="pra__toggle" [attr.aria-expanded]="filesOpen()" (click)="filesChoice.set(!filesOpen())">
          <ds-chip variant="neutral" size="md">
            {{ 'paymentRequests.archive.files' | translate: { n: v.files.length } }}
            <ds-icon [name]="filesOpen() ? 'expand_less' : 'expand_more'" [size]="16" />
          </ds-chip>
        </button>
      }
      @if (v.progress.failed > 0) {
        <ds-chip class="pra__failed" variant="status" token="blocked" size="md">
          {{ 'paymentRequests.archive.failedCount' | translate: { n: v.progress.failed } }}
        </ds-chip>
      }
      @if (v.skipped.length > 0) {
        <button type="button" class="pra__toggle pra__toggle--skipped" [attr.aria-expanded]="skippedOpen()" (click)="skippedOpen.set(!skippedOpen())">
          <ds-chip variant="priority" token="high" size="md">
            {{ 'paymentRequests.archive.skipped' | translate: { n: v.skipped.length } }}
            <ds-icon [name]="skippedOpen() ? 'expand_less' : 'expand_more'" [size]="16" />
          </ds-chip>
        </button>
      }
      @if (editable() && v.progress.failed > 0 && !v.busy) {
        <ds-button class="pra__retry" variant="secondary" size="sm" (click)="retry.emit()">
          <ds-icon ds-button-leading name="refresh" [size]="16" />
          {{ 'paymentRequests.archive.retry' | translate }}
        </ds-button>
      }
    </div>

    @if (v.busy) {
      <div class="pra__progress" role="status">
        <span class="pra__muted">
          @if (unpacking()) {
            {{ 'paymentRequests.archive.unpacking' | translate }}
          } @else {
            {{ 'paymentRequests.archive.reading' | translate: { done: v.progress.done + v.progress.failed, total: v.progress.total } }}
          }
        </span>
        <ds-progress [value]="v.progress.done + v.progress.failed" [max]="v.progress.total || 1" />
      </div>
    }

    @for (z of refused(); track z.sha256) {
      <p class="pra__error" role="alert">
        {{ 'paymentRequests.archive.refused' | translate: { name: z.name } }}
        {{ 'paymentRequests.archive.zipError.' + z.error | translate }}
      </p>
    }
    @if (supplier() && v.sellers > 1 && !v.busy) {
      <p class="pra__error" role="alert">{{ 'paymentRequests.archive.severalSuppliers' | translate: { n: v.sellers } }}</p>
    }
    @if (v.delivery; as d) {
      @if (d.state === 'refused') {
        <p class="pra__error">{{ 'paymentRequests.archive.deliveryRefused' | translate: { code: d.error ?? '' } }}</p>
      } @else if (d.state === 'pending') {
        <p class="pra__muted">{{ 'paymentRequests.archive.delivering' | translate }}</p>
      }
    }
    @if (v.list; as l) {
      @if (l.state === 'refused') {
        <p class="pra__error">{{ 'paymentRequests.archive.listRefused' | translate: { code: l.error ?? '' } }}</p>
      } @else if (l.state === 'pending' && !v.busy) {
        <p class="pra__muted">{{ 'paymentRequests.archive.listDelivering' | translate }}</p>
      }
    }

    @if (v.files.length > 0 && filesOpen()) {
      <ul class="pra__list pra__list--files" [attr.aria-label]="'paymentRequests.archive.files' | translate: { n: v.files.length }">
        @for (f of v.files; track f.sha256) {
          <li class="pra__file">
            <ds-icon class="pra__mark" [class]="'pra__mark--' + mark(f)" [name]="markIcon(f)" [size]="18" />
            <div class="pra__file-body">
              <button type="button" class="pra__name" (click)="open(f)">{{ f.name }}</button>
              <span class="pra__meta">
                @if (f.origin !== 'manual') { <ds-chip variant="neutral">{{ 'paymentRequests.archive.auto' | translate }}</ds-chip> }
                @if (f.label && f.label !== f.name) { <span>{{ f.label }}</span> }
                @if (f.total && !f.duplicateOf) { <span class="ds-tabular">{{ f.total }} {{ f.doc?.currency }}</span> }
              </span>
              @switch (mark(f)) {
                @case ('failed') {
                  <span class="pra__bad">{{ failedText(f) | translate }}</span>
                }
                @case ('payment') {
                  <span class="pra__muted">{{ 'paymentRequests.archive.payment' | translate }}</span>
                }
                @case ('duplicate') {
                  <span class="pra__warn">{{ 'paymentRequests.archive.duplicate' | translate: { name: nameOf(f.duplicateOf!) } }}</span>
                }
                @case ('notDocument') {
                  <span class="pra__warn">{{ 'paymentRequests.archive.notDocument' | translate }}</span>
                }
                @case ('check') {
                  <span class="pra__warn">{{ 'paymentRequests.archive.check.' + f.check | translate }}</span>
                }
              }
            </div>
          </li>
        }
      </ul>
    }

    @if (v.skipped.length > 0 && skippedOpen()) {
      <ul class="pra__list pra__list--skipped" [attr.aria-label]="'paymentRequests.archive.skipped' | translate: { n: v.skipped.length }">
        @for (s of v.skipped; track $index) {
          <li class="pra__skip">
            <span class="pra__skip-name">{{ s.name }}</span>
            <span class="pra__muted">{{ 'paymentRequests.archive.skip.' + s.reason | translate }}</span>
          </li>
        }
      </ul>
    }

    @if (v.items.length > 0) {
      <div class="pra__items">
        <span class="pra__title">{{ 'paymentRequests.archive.items' | translate }}</span>
        <div class="ds-table-wrap pra__desktop">
          <table class="ds-table">
            <thead>
              <tr>
                <th>{{ 'paymentRequests.archive.col.name' | translate }}</th>
                <th class="pra__num">{{ 'paymentRequests.archive.col.quantity' | translate }}</th>
                <th class="pra__num">{{ 'paymentRequests.archive.col.amount' | translate }}</th>
                <th>{{ 'paymentRequests.archive.col.currency' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (it of v.items; track $index) {
                <tr [class.pra__diff]="it.difference" [class.pra__row]="it.files.length > 0"
                    [class.pra__on]="external() && picked() === it" (click)="pick(it)">
                  <td>
                    <ng-container [ngTemplateOutlet]="itemName" [ngTemplateOutletContext]="{ $implicit: it }" />
                    <span class="pra__src">{{ sources(it) }}</span>
                  </td>
                  <td class="pra__num ds-tabular">{{ it.quantity || '' }}</td>
                  <td class="pra__num ds-tabular">{{ amount(it.amount) }}</td>
                  <td>{{ it.currency }}</td>
                </tr>
              }
            </tbody>
            <tfoot>
              @for (t of v.totals; track t.currency) {
                <tr>
                  <th colspan="2">{{ 'paymentRequests.archive.total' | translate }}</th>
                  <th class="pra__num ds-tabular">{{ amount(t.amount) }}</th>
                  <th>{{ t.currency }}</th>
                </tr>
              }
            </tfoot>
          </table>
        </div>
        <ul class="pra__mobile">
          @for (it of v.items; track $index) {
            <li class="pra__card" [class.pra__diff]="it.difference" [class.pra__row]="it.files.length > 0"
                [class.pra__on]="external() && picked() === it" (click)="pick(it)">
              <ng-container [ngTemplateOutlet]="itemName" [ngTemplateOutletContext]="{ $implicit: it }" />
              <span class="pra__card-sum ds-tabular">
                @if (it.quantity) { <span class="pra__muted">{{ it.quantity }} ×</span> }
                {{ amount(it.amount) }} {{ it.currency }}
              </span>
              <span class="pra__src">{{ sources(it) }}</span>
            </li>
          }
          @for (t of v.totals; track t.currency) {
            <li class="pra__card pra__card--total">
              <span class="pra__item-name">{{ 'paymentRequests.archive.total' | translate }}</span>
              <span class="pra__card-sum ds-tabular">{{ amount(t.amount) }} {{ t.currency }}</span>
            </li>
          }
        </ul>
      </div>
    }

    <!-- The button is the keyboard's way in: its click bubbles to the row, which handles both. -->
    <ng-template #itemName let-it>
      @if (it.files.length > 0) {
        <button type="button" class="pra__pick pra__item-name" [attr.aria-pressed]="external() ? picked() === it : null">{{ it.name }}</button>
      } @else {
        <span class="pra__item-name">{{ it.name }}</span>
      }
    </ng-template>

    @if (viewing(); as f) {
      <ds-file-viewer [file]="f" (closed)="viewing.set(null)" />
    }
    @if (imagesOpen()) {
      <ds-image-viewer [images]="images()" [index]="imageAt()" [open]="true" (closed)="imagesOpen.set(false)" />
    }
  `,
  styles: [`
    :host { display: flex; flex-direction: column; gap: 0.75rem; }
    .pra__head { display: flex; align-items: center; gap: 0.25rem 0.5rem; flex-wrap: wrap; }
    .pra__retry { margin-left: auto; }
    .pra__toggle { all: unset; cursor: pointer; display: inline-flex; align-items: center; min-height: 2rem; border-radius: var(--radius-pill); }
    .pra__toggle:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .pra__title { font-weight: 600; }
    .pra__progress { display: flex; flex-direction: column; gap: 0.375rem; }
    .pra__muted { font-size: 0.8125rem; color: var(--text-muted); }
    .pra__error { margin: 0; font-size: 0.8125rem; color: var(--status-blocked-fg); }
    .pra__bad { font-size: 0.8125rem; color: var(--status-blocked-fg); }
    .pra__warn { font-size: 0.8125rem; color: var(--priority-high-fg); }
    .pra__list {
      list-style: none; margin: 0; padding: 0.5rem 0.75rem; display: flex; flex-direction: column; gap: 0.5rem;
      border-radius: var(--radius-md); background: var(--surface-sunken);
    }
    .pra__file { display: flex; gap: 0.5rem; align-items: flex-start; }
    .pra__file-body { display: flex; flex-direction: column; gap: 0.125rem; min-width: 0; }
    .pra__name {
      all: unset; cursor: pointer; color: var(--text-primary); text-decoration: underline; text-underline-offset: .15em; font-size: 0.875rem; overflow-wrap: anywhere;
    }
    .pra__name:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }
    .pra__meta { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; font-size: 0.8125rem; color: var(--text-secondary); }
    .pra__mark { flex: none; margin-top: 0.125rem; color: var(--text-muted); }
    .pra__mark--ok { color: var(--status-done-fg); }
    .pra__mark--failed { color: var(--status-blocked-fg); }
    .pra__mark--check, .pra__mark--duplicate, .pra__mark--notDocument { color: var(--priority-high-fg); }
    .pra__skip { display: flex; flex-direction: column; gap: 0.125rem; font-size: 0.875rem; }
    .pra__skip-name { overflow-wrap: anywhere; }
    .pra__items { container-type: inline-size; display: flex; flex-direction: column; gap: 0.5rem; }
    .pra__num { text-align: right; white-space: nowrap; }
    .pra__row { cursor: pointer; }
    .pra__pick { all: unset; cursor: pointer; }
    .pra__pick:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }
    .pra__item-name { display: block; overflow-wrap: anywhere; }
    .pra__src { display: block; font-size: 0.75rem; color: var(--text-muted); overflow-wrap: anywhere; }
    .pra__diff .pra__item-name { color: var(--priority-high-fg); }
    .pra__desktop { display: none; }
    .pra__mobile { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.5rem; }
    .pra__card {
      display: grid; grid-template-columns: 1fr auto; gap: 0.125rem 0.75rem; padding: 0.5rem 0.75rem;
      border-radius: var(--radius-md); background: var(--surface-sunken);
    }
    .ds-table tbody tr.pra__on td, .pra__card.pra__on { background: var(--accent-soft); }
    .pra__card .pra__src { grid-column: 1 / -1; }
    .pra__card-sum { white-space: nowrap; text-align: right; }
    .pra__card--total { font-weight: 600; }
    @container (max-width: 26rem) {
      .pra__card { grid-template-columns: minmax(0, 1fr); gap: .375rem; }
      .pra__card-sum { text-align: start; white-space: normal; overflow-wrap: anywhere; }
    }
    @container (min-width: 36rem) {
      .pra__desktop { display: block; }
      .pra__mobile { display: none; }
    }
  `],
})
export class PaymentRequestArchiveComponent {
  readonly view = input.required<ArchiveView>();
  /** Where a file's bytes are read, by its SHA-256. */
  readonly fileUrl = input.required<(sha: string) => string>();
  readonly editable = input(false);
  /** A supplier is paid for one supplier's documents. */
  readonly supplier = input(false);
  /** The page has a viewer of its own: a line's file goes to it (itemSelected) instead of opening here. */
  readonly external = input(false);
  readonly retry = output<void>();
  /** The SHA-256 of the first file of the line pressed, or of the attached file pressed. */
  readonly itemSelected = output<string>();

  protected readonly picked = signal<ArchiveItem | null>(null);

  /** What the reader pressed; until then a short list is open and a long one is not. */
  protected readonly filesChoice = signal<boolean | null>(null);
  protected readonly filesOpen = computed(() => this.filesChoice() ?? this.view().files.length <= 6);
  protected readonly skippedOpen = signal(false);

  protected readonly viewing = signal<FileViewTarget | null>(null);
  protected readonly imagesOpen = signal(false);
  protected readonly imageAt = signal(0);

  protected readonly unpacking = computed(() => this.view().zips.some((z) => z.state === 'unpacking'));
  protected readonly refused = computed(() => this.view().zips.filter((z) => z.state === 'refused'));
  protected readonly images = computed<DsViewerImage[]>(() =>
    this.view().files.filter((f) => f.mimeType.startsWith('image/') && !this.onPage(f)).map((f) => ({ id: f.sha256, name: f.name, url: this.fileUrl()(f.sha256) })));

  protected mark(f: ArchiveFile): FileMark {
    return fileMark(f);
  }

  protected markIcon(f: ArchiveFile): string {
    return MARK_ICON[fileMark(f)];
  }

  protected failedText(f: ArchiveFile): string {
    return f.error === 'ai_disabled' ? 'paymentRequests.archive.failed.aiOff' : 'paymentRequests.archive.failed.other';
  }

  protected nameOf(sha: string): string {
    return this.view().files.find((f) => f.sha256 === sha)?.name ?? '';
  }

  protected sources(it: ArchiveItem): string {
    return sourceNames(this.view(), it).join(', ');
  }

  private readonly translate = inject(TranslateService);

  protected amount(value: string): string {
    return formatAmount(value, this.translate.currentLang || 'uk');
  }

  clearSelection(): void {
    this.picked.set(null);
  }

  protected pick(it: ArchiveItem): void {
    const sha = it.files[0];
    if (!sha) return;
    if (this.external()) {
      this.picked.set(it);
      this.itemSelected.emit(sha);
      return;
    }
    const f = this.view().files.find((x) => x.sha256 === sha);
    if (f) this.open(f);
  }

  /** An attached file of a request in 1C is among the page's own files; its bytes are not kept here. */
  private onPage(f: ArchiveFile): boolean {
    return this.external() && f.origin === 'manual';
  }

  protected open(f: ArchiveFile): void {
    this.clearSelection();
    if (this.onPage(f)) {
      this.itemSelected.emit(f.sha256);
      return;
    }
    if (f.mimeType.startsWith('image/')) {
      this.imageAt.set(Math.max(0, this.images().findIndex((i) => i.id === f.sha256)));
      this.imagesOpen.set(true);
      return;
    }
    this.viewing.set({ id: f.sha256, name: f.name, mimeType: f.mimeType, sizeBytes: f.sizeBytes, url: this.fileUrl()(f.sha256) });
  }
}
