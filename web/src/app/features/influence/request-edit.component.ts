import { ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent, CardComponent, ChipComponent, ConfirmService, IconComponent, InputComponent, ToastService } from '../../../ui';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import {
  InfluenceDirectoryStore, InfluenceStore, RequestLine, ShipmentRequest, Warehouse,
} from '../../state/influence.store';

/** A line being edited on the screen; `reason` is what overrides its warnings. */
interface EditLine extends RequestLine {
  reason: string;
}

/**
 * Marketing · putting one parcel together. The screen shows what the rules
 * say about every product — on its way out, not certified for the blogger's
 * market, below the three-week stock on the shipping warehouse, sent to this
 * blogger before — and lets the manager send it anyway with a reason. The
 * server decides: it re-checks each line on save and refuses the ones nobody
 * explained, so the reasons that reach the warehouse are real.
 */
@Component({
  selector: 'op-influence-request-edit',
  standalone: true,
  imports: [
    FormsModule, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, InputComponent, SelectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="re">
      <div class="re__top">
        <ds-button variant="ghost" size="sm" (click)="back()">
          <ds-icon name="arrow_back" [size]="16" />
          {{ 'influence.requests.back' | translate }}
        </ds-button>
        <span class="re__id">{{ request()?.id }}</span>
        @if (request(); as r) {
          <ds-chip variant="neutral" size="sm">{{ 'influence.requests.status.' + r.status | translate }}</ds-chip>
          <span class="re__who">&#64;{{ r.blogger?.handle }} · {{ r.blogger?.market || '—' }}</span>
        }
        <span class="re__spacer"></span>
        @if (isDraft()) {
          <ds-button variant="secondary" size="sm" [disabled]="busy()" (click)="save()">{{ 'common.save' | translate }}</ds-button>
          <ds-button variant="primary" size="sm" [disabled]="busy()" (click)="ready()">{{ 'influence.requests.ready' | translate }}</ds-button>
          <ds-button variant="danger" size="sm" [disabled]="busy()" (click)="remove()">{{ 'common.delete' | translate }}</ds-button>
        }
      </div>

      @if (isDraft()) {
        <div class="re__bar">
          <ds-select class="re__wh" [options]="warehouseOptions()" [clearable]="true"
                     [placeholder]="'influence.requests.warehouse' | translate"
                     [ngModel]="warehouseRef()" (ngModelChange)="setWarehouse($event)" />
          <ds-select class="re__pick" [options]="productOptions()" [clearable]="true"
                     [placeholder]="'influence.requests.addProduct' | translate"
                     [ngModel]="''" (ngModelChange)="addProduct($event)" />
          <span class="re__hint">{{ 'influence.requests.boxHint' | translate }}</span>
        </div>
      }

      <section class="inf-band">
        <div class="inf-wrap">
        <table class="inf-tbl">
          <thead>
            <tr>
              <th>{{ 'influence.requests.field.product' | translate }}</th>
              <th class="inf-num">{{ 'influence.requests.field.qty' | translate }}</th>
              <th>{{ 'influence.requests.field.box' | translate }}</th>
              <th>{{ 'influence.requests.field.warnings' | translate }}</th>
              <th>{{ 'influence.requests.field.reason' | translate }}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            @for (line of lines(); track line.productRef) {
              <tr>
                <td>
                  <span class="re__name">{{ line.name || line.productRef }}</span>
                  @if (line.article) { <span class="re__art">{{ line.article }}</span> }
                </td>
                <td class="inf-num">
                  @if (isDraft()) {
                    <ds-input type="number" size="sm" [ngModel]="line.qty" (ngModelChange)="setQty(line, $event)"
                              [ariaLabel]="'influence.requests.field.qty' | translate" />
                  } @else {
                    <span>{{ line.qty }}</span>
                  }
                </td>
                <td>
                  @if (isDraft()) {
                    <ds-button variant="ghost" size="sm" (click)="toggleBox(line)">
                      <ds-icon [name]="line.box ? 'check_box' : 'check_box_outline_blank'" [size]="16" />
                    </ds-button>
                  } @else if (line.box) {
                    <ds-icon name="check_box" [size]="16" />
                  }
                </td>
                <td>
                  <div class="re__warn">
                    @for (w of line.warnings || []; track w.rule) {
                      <span class="inf-bad">
                        {{ 'influence.requests.rule.' + w.rule | translate }}
                        @if (w.detail) { <span class="inf-na">{{ w.detail }}</span> }
                      </span>
                    } @empty {
                      <span class="inf-na">—</span>
                    }
                  </div>
                </td>
                <td>
                  @if (isDraft() && (line.warnings || []).length) {
                    <ds-input size="sm" [ngModel]="line.reason" (ngModelChange)="setReason(line, $event)"
                              [invalid]="!line.reason"
                              [ariaLabel]="'influence.requests.field.reason' | translate" />
                  } @else {
                    <span class="inf-na">{{ line.reason || '' }}</span>
                  }
                </td>
                <td>
                  @if (isDraft()) {
                    <ds-button variant="ghost" size="sm" (click)="drop(line)">
                      <ds-icon name="close" [size]="16" />
                    </ds-button>
                  }
                </td>
              </tr>
            } @empty {
              <tr><td colspan="6" class="inf-state">{{ 'influence.requests.noItems' | translate }}</td></tr>
            }
          </tbody>
        </table>
        </div>
      </section>

      @if (request()?.rejectReason; as reason) {
        <ds-card padding="md">
          <div class="re__reject">
            <ds-icon name="undo" [size]="16" />
            <span>{{ 'influence.requests.rejected' | translate: { reason: reason } }}</span>
          </div>
        </ds-card>
      }

      @if (request()?.doc; as doc) {
        <ds-card padding="md">
          <div class="re__doc">
            <span class="re__doc-head">
              {{ 'influence.requests.doc.title' | translate: { number: doc.number || '' } }}
            </span>
            <ds-chip variant="neutral" size="sm">{{ doc.status }}</ds-chip>
            @if (!doc.posted) {
              <span class="inf-na">{{ 'influence.requests.doc.draft' | translate }}</span>
            }
            @if (doc.ttn) { <span>{{ doc.ttn }}</span> }
            <span class="inf-na">
              {{ 'influence.requests.doc.cost' | translate: { total: doc.costTotal || 0 } }}
            </span>
          </div>
          @if (doc.costNote) { <div class="inf-na">{{ doc.costNote }}</div> }
          <table class="inf-tbl">
            <tbody>
              @for (l of doc.lines || []; track l.productRef) {
                <tr>
                  <td>{{ l.name || l.productRef }}</td>
                  <td class="inf-na">{{ l.table }}</td>
                  <td class="inf-num">{{ l.qty }}</td>
                  <td class="inf-num">{{ l.cost || 0 }}</td>
                </tr>
              }
            </tbody>
          </table>
        </ds-card>
      }

      <ds-card padding="md">
        <ds-input [label]="'influence.requests.field.assemblyNote' | translate"
                  [readonly]="!isDraft()" [ngModel]="assemblyNote()" (ngModelChange)="assemblyNote.set($event)"
                  [help]="'influence.requests.help.assemblyNote' | translate" />
      </ds-card>
    </div>
  `,
  styles: [`
    .re { display: flex; flex-direction: column; gap: 20px; }
    .re__top { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
    .re__spacer { flex: 1 1 auto; }
    .re__id { color: var(--text-primary); font-weight: 700; }
    .re__who { color: var(--text-secondary); font-size: 12px; }
    .re__bar { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
    .re__wh { width: 16rem; }
    .re__pick { width: 24rem; max-width: 100%; }
    .re__hint { color: var(--text-secondary); font-size: 12px; }
    .re__name { display: block; }
    .re__art { display: block; font-size: 12px; color: var(--text-secondary); }
    .re__warn { display: flex; flex-direction: column; gap: 2px; font-size: 12px; }
    .re__reject { display: flex; align-items: center; gap: 8px; color: var(--accent); font-weight: 700; }
    .re__doc { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
    .re__doc-head { color: var(--text-primary); font-weight: 700; }
  `]
})
export class InfluenceRequestEditComponent implements OnInit {
  private readonly directory = inject(InfluenceDirectoryStore);
  private readonly catalogue = inject(InfluenceStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly cdr = inject(ChangeDetectorRef);

  protected readonly request = signal<ShipmentRequest | null>(null);
  protected readonly lines = signal<EditLine[]>([]);
  protected readonly warehouseRef = signal('');
  protected readonly assemblyNote = signal('');
  protected readonly busy = signal(false);
  protected readonly warehouses = signal<Warehouse[]>([]);
  protected readonly productOptions = signal<DsSelectOption[]>([]);

  protected readonly isDraft = computed(() => this.request()?.status === 'draft');
  protected readonly warehouseOptions = computed<DsSelectOption[]>(() =>
    this.warehouses().map((w) => ({ value: w.ref, label: w.name || w.ref })));

  ngOnInit(): void {
    const id = this.route.snapshot.paramMap.get('id') ?? '';
    this.load(id);
    this.directory.warehouses().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (ws) => { this.warehouses.set(ws); this.cdr.markForCheck(); },
      error: () => undefined,
    });
    this.catalogue.loadProducts().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (ps) => {
        this.productOptions.set(ps.map((p) => ({ value: p.ref, label: p.name, hint: p.article || p.code })));
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
  }

  private load(id: string): void {
    this.directory.getRequest(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => this.apply(r),
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  private apply(r: ShipmentRequest): void {
    this.request.set(r);
    this.warehouseRef.set(r.warehouseRef ?? '');
    this.assemblyNote.set(r.assemblyNote ?? '');
    this.lines.set((r.lines ?? []).map((l) => ({ ...l, reason: l.reason ?? '' })));
    this.busy.set(false);
    this.cdr.markForCheck();
  }

  protected setWarehouse(ref: string): void {
    this.warehouseRef.set(ref ?? '');
    // Stock is read against the shipping warehouse, so every line's warnings
    // change with it. The server answers that question; the screen only asks.
    for (const line of this.lines()) this.recheck(line);
  }

  protected addProduct(ref: string): void {
    if (!ref) return;
    if (this.lines().some((l) => l.productRef === ref)) return;
    const option = this.productOptions().find((o) => o.value === ref);
    const line: EditLine = { productRef: ref, qty: 1, name: option?.label, reason: '' };
    this.lines.set([...this.lines(), line]);
    // Ask what the rules say before the manager types anything: a product is
    // added knowing what is wrong with it, not after a refused save.
    this.recheck(line);
  }

  protected setQty(line: EditLine, qty: number): void {
    line.qty = Number(qty) || 0;
    // The quantity decides "less free than asked for", so it is re-checked.
    this.recheck(line);
  }

  /** Asks the server what the rules say about one line, as it stands now. */
  private recheck(line: EditLine): void {
    const r = this.request();
    if (!r?.blogger?.id) return;
    this.directory.checkProduct({
      blogger: r.blogger.id, product: line.productRef,
      warehouse: this.warehouseRef(), qty: line.qty, request: r.id,
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (c) => {
        line.warnings = c.warnings ?? [];
        line.recent = c.recent;
        if (!line.name) line.name = c.product?.name;
        line.article = line.article ?? c.product?.article;
        this.lines.set([...this.lines()]);
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
  }

  protected setReason(line: EditLine, reason: string): void {
    line.reason = reason;
  }

  protected toggleBox(line: EditLine): void {
    line.box = !line.box;
  }

  protected drop(line: EditLine): void {
    this.lines.set(this.lines().filter((l) => l.productRef !== line.productRef));
  }

  protected save(): void {
    const r = this.request();
    if (!r || r.status !== 'draft') return;
    this.busy.set(true);
    this.directory.saveRequest(r.id, {
      warehouseRef: this.warehouseRef(),
      warehouse: this.warehouses().find((w) => w.ref === this.warehouseRef())?.name,
      assemblyNote: this.assemblyNote(),
      items: this.lines().map((l) => ({ productRef: l.productRef, qty: l.qty, box: l.box, reason: l.reason })),
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (saved) => {
        this.apply(saved);
        this.toast.success(this.translate.instant('influence.requests.saved'));
      },
      error: (e: unknown) => {
        this.busy.set(false);
        this.cdr.markForCheck();
        const code = (e as { error?: { code?: string } })?.error?.code;
        if (code === 'reason_required') {
          // The refusal names the lines and the rules; marking them is what
          // turns "it would not save" into "these two want a word".
          this.markUnexplained(e);
          this.toast.warning(this.translate.instant('influence.requests.errors.reason_required'));
          return;
        }
        const key = code ? 'influence.requests.errors.' + code : 'common.error';
        const text = this.translate.instant(key);
        this.toast.danger(text === key ? this.translate.instant('common.error') : text);
      },
    });
  }

  /** Copies the server's refusal onto the lines it is about. */
  private markUnexplained(e: unknown): void {
    const items = (e as { error?: { details?: { items?: { productRef: string; rules: string[] }[] } } })
      ?.error?.details?.items ?? [];
    for (const item of items) {
      const line = this.lines().find((l) => l.productRef === item.productRef);
      if (line) line.warnings = item.rules.map((rule) => ({ rule }));
    }
    this.lines.set([...this.lines()]);
    this.cdr.markForCheck();
  }

  protected ready(): void {
    const r = this.request();
    if (!r) return;
    this.busy.set(true);
    this.directory.readyRequest(r.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (saved) => {
        this.apply(saved);
        this.toast.success(this.translate.instant('influence.requests.readyDone'));
      },
      error: (e: unknown) => {
        this.busy.set(false);
        this.cdr.markForCheck();
        const code = (e as { error?: { code?: string } })?.error?.code;
        const key = code ? 'influence.requests.errors.' + code : 'common.error';
        const text = this.translate.instant(key);
        this.toast.danger(text === key ? this.translate.instant('common.error') : text);
      },
    });
  }

  protected async remove(): Promise<void> {
    const r = this.request();
    if (!r) return;
    const ok = await this.confirm.ask({
      message: this.translate.instant('influence.requests.deleteConfirm', { id: r.id }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.directory.deleteRequest(r.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.router.navigate(['/influence/requests']),
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  protected back(): void {
    this.router.navigate(['/influence/requests']);
  }
}
