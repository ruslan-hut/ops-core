import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule } from '@ngx-translate/core';

import {
  ButtonComponent, ChipComponent, IconComponent,
} from '../../../ui';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { InfluenceProduct, InfluenceStore, SampleStatus, StockRow } from '../../state/influence.store';
import { InfluenceHeadComponent } from './head.component';

/**
 * Marketing · the catalogue 1C pushes in: what may be sent, to which markets,
 * what it costs us and what is on the shelf. Nothing here is editable — 1C
 * owns every row.
 *
 * One of the section's views; the page header belongs to the host screen
 * (influence.component.ts), so this renders none.
 */
@Component({
  selector: 'op-influence-products',
  standalone: true,
  imports: [
    DecimalPipe, TranslateModule, ButtonComponent, ChipComponent,
    IconComponent, SearchBoxComponent, InfluenceHeadComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="inf">
      <div class="inf-filters">
        <div class="inf-fblock inf__find">
          <span class="inf-flbl">{{ 'influence.filter.search' | translate }}</span>
          <ds-search-box class="inf__search" [value]="query()" (valueChange)="setQuery($event)"
                         [placeholder]="'influence.search' | translate" />
        </div>
        <ds-button size="sm" [variant]="marketingOnly() ? 'primary' : 'secondary'"
                   (click)="setMarketingOnly(!marketingOnly())">
          {{ 'influence.filter.marketing' | translate }}
        </ds-button>
        <span class="inf-grow"></span>
        <span class="inf-tiny inf-onpage">{{ 'influence.count' | translate: { n: products().length } }}</span>
      </div>

      @if (samples(); as s) {
        <div class="inf__samples inf-onpage">
          <ds-icon name="photo_camera" [size]="16" />
          @if (!s.configured) {
            <span>{{ 'influence.samples.off' | translate }}</span>
          } @else if (s.report?.error) {
            <span class="inf-bad">{{ 'influence.samples.failed' | translate: { reason: s.report.error } }}</span>
          } @else if (s.report?.at) {
            <span>{{ 'influence.samples.lastRun' | translate: { at: s.report.at } }}</span>
            @if (s.report.unmatchedTotal) {
              <span class="inf-bad">{{ 'influence.samples.unmatched' | translate: { n: s.report.unmatchedTotal } }}</span>
            }
          } @else {
            <span>{{ 'influence.samples.never' | translate }}</span>
          }
          @if (s.configured) {
            <ds-button variant="ghost" size="sm" [disabled]="syncing()" (click)="syncSamples()">
              {{ 'influence.samples.refresh' | translate }}
            </ds-button>
          }
        </div>
      }

      <section class="inf-band">
        <op-inf-head icon="box" label="influence.views.products" sub="influence.productsSub" />
      @if (store.loading() && products().length === 0) {
        <p class="inf-state">{{ 'common.loading' | translate }}</p>
      } @else if (store.failed() && products().length === 0) {
        <div class="inf-empty">
          <p>{{ 'influence.loadFailed' | translate }}</p>
          <div class="inf-empty__row">
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </div>
      } @else if (products().length === 0) {
        <div class="inf-empty">
          <h2>{{ 'influence.emptyTitle' | translate }}</h2>
          <p>{{ 'influence.empty' | translate }}</p>
        </div>
      } @else {
          <div class="inf-wrap">
          <table class="inf-tbl inf-tbl--top">
            <thead>
              <tr>
                <th>{{ 'influence.field.product' | translate }}</th>
                <th>{{ 'influence.field.group' | translate }}</th>
                <th>{{ 'influence.field.status' | translate }}</th>
                <th>{{ 'influence.field.markets' | translate }}</th>
                <th class="inf-num">{{ 'influence.field.cost' | translate }}</th>
                <th>{{ 'influence.field.stock' | translate }}</th>
                <th>{{ 'influence.field.ready' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (p of products(); track p.ref) {
                <tr>
                  <td>
                    <span class="inf__name">{{ p.name }}</span>
                    @if (p.code || p.article) {
                      <span class="inf__code">{{ p.article || p.code }}</span>
                    }
                  </td>
                  <td>{{ p.group || '—' }}</td>
                  <td>
                    <ds-chip variant="neutral" size="sm">{{ statusLabel(p.status) | translate }}</ds-chip>
                  </td>
                  <td>
                    <div class="inf__markets">
                      @for (m of p.markets ?? []; track m) {
                        <ds-chip variant="neutral" size="sm">{{ m }}</ds-chip>
                      } @empty {
                        <span class="inf-na">—</span>
                      }
                    </div>
                  </td>
                  <td class="inf-num">
                    @if (p.marketing && p.cost) {
                      {{ p.cost | number: '1.2-2' }}
                    } @else {
                      <span class="inf-na" [title]="'influence.costUnknown' | translate">—</span>
                    }
                  </td>
                  <td>
                    <div class="inf__stock">
                      @for (s of p.stock ?? []; track s.warehouseRef) {
                        <span class="inf__wh" [class.inf__wh--low]="low(s)"
                              [title]="'influence.threeWeeks' | translate: { n: s.threeWeeks }">
                          <span class="inf__wh-name">{{ s.warehouse || s.warehouseRef }}</span>
                          <span>{{ s.free | number: '1.0-2' }}</span>
                        </span>
                      } @empty {
                        <span class="inf-na">{{ 'influence.stockUnknown' | translate }}</span>
                      }
                    </div>
                  </td>
                  <td>
                    <div class="inf__ready">
                      @if (p.readyForContent) {
                        <ds-chip variant="neutral" size="sm">{{ 'influence.ready.content' | translate }}</ds-chip>
                      }
                      @if (p.readyForAds) {
                        <ds-chip variant="neutral" size="sm">{{ 'influence.ready.ads' | translate }}</ds-chip>
                      }
                      @if (!p.readyForContent && !p.readyForAds) {
                        <span class="inf-na">—</span>
                      }
                    </div>
                  </td>
                </tr>
              }
            </tbody>
          </table>
          </div>
      }
      </section>
    </div>
  `,
  styles: [`
    .inf { display: flex; flex-direction: column; gap: 20px; }
    .inf__find { flex: 1 1 18rem; max-width: 26rem; }
    .inf__search { flex: 1 1 auto; min-width: 0; }
    .inf__name { display: block; color: var(--text-primary); font-weight: 700; }
    .inf__code { display: block; font-size: 12px; color: var(--text-secondary); }
    /* These three live in a <div> inside the cell, never on the <td> itself:
       display:flex on a table cell takes it out of the row, and the row's
       bottom line is then drawn around the chips rather than across the row.
       That is what made the separators under the markets, cost and stock
       columns sit at their own heights while the rest of the row kept the
       right one. */
    .inf__markets, .inf__stock, .inf__ready { display: flex; flex-wrap: wrap; gap: 4px; }
    .inf__wh {
      display: inline-flex; gap: 6px; align-items: baseline;
      padding: 1px 8px; border-radius: var(--radius-pill);
      background: var(--surface-sunken); color: var(--text-secondary); font-size: 12px;
    }
    /* «Below three weeks» is the pult's red, not the app's blocked status. */
    .inf__wh--low { background: var(--accent-soft); color: var(--accent); font-weight: 700; }
    .inf__wh-name { color: var(--text-muted); font-weight: 400; }
    /* A full sentence, so not .ds-caption: that type class upper-cases, which
       reads as shouting at this length. */
    .inf__samples { display: flex; align-items: center; gap: 8px; font-size: 12px; }
  `]
})
export class InfluenceProductsComponent implements OnInit {
  protected readonly store = inject(InfluenceStore);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly query = signal('');
  protected readonly samples = signal<SampleStatus | null>(null);
  protected readonly syncing = signal(false);
  protected readonly marketingOnly = signal(false);
  protected readonly products = computed(() => this.store.products());

  ngOnInit(): void {
    this.load();
    this.loadSamples();
  }

  /** The flag lives in the product team's sheet; this is when we last read it. */
  protected loadSamples(): void {
    this.store.samples().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (s) => this.samples.set(s),
      error: () => this.samples.set(null),
    });
  }

  protected syncSamples(): void {
    this.syncing.set(true);
    this.store.syncSamples().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (s) => { this.samples.set(s); this.syncing.set(false); this.load(); },
      error: () => this.syncing.set(false),
    });
  }

  protected load(): void {
    this.store
      .loadProducts({ q: this.query() || undefined, marketing: this.marketingOnly() || undefined })
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({ error: () => undefined });
  }

  protected setQuery(v: string): void {
    this.query.set(v);
    this.load();
  }

  protected setMarketingOnly(v: boolean): void {
    this.marketingOnly.set(v);
    this.load();
  }

  /** A lifecycle code 1C adds before we do is shown as it came. */
  protected statusLabel(status: string): string {
    return KNOWN_STATUSES.includes(status) ? 'influence.status.' + status : status;
  }

  protected low(s: StockRow): boolean {
    return s.free < s.threeWeeks;
  }
}

const KNOWN_STATUSES = ['new', 'active', 'phasing_out', 'excluded'];

export type { InfluenceProduct };
