import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { Ad, AdReferrals } from '../../state/influence.store';
import { fmtDs, fmtN, numOnly } from './ad-table';
import { InfluenceHeadComponent } from './head.component';

const STATUS_PILL: Record<string, string> = { paid: 'inf-pill--ok', late: 'inf-pill--bad', waiting: 'inf-pill--warn' };

/**
 * Marketing · referral payments, the pult's refBand: what each blogger on
 * referral terms is owed and by when, over every month. The rows, their order,
 * the sums and the status are the server's (GET /influence/ads/referrals);
 * with no rows there is no band. A click on a row opens the ad.
 */
@Component({
  selector: 'op-influence-referrals',
  imports: [TranslateModule, InfluenceHeadComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (data(); as d) {
      @if (d.ads.length > 0) {
        <section class="inf-band">
          <op-inf-head icon="pie" label="influence.refs.title" sub="influence.refs.sub"
                       [subArgs]="{ pct: d.refPct, days: d.refPayDays }" />
          <div class="inf-wrap">
            <table class="inf-tbl">
              <thead>
                <tr>
                  <th scope="col">{{ 'influence.refs.col.blogger' | translate }}</th>
                  <th scope="col">{{ 'influence.refs.col.promo' | translate }}</th>
                  <th scope="col">{{ 'influence.refs.col.out' | translate }}</th>
                  <th scope="col" class="inf-num">{{ 'influence.refs.col.sales' | translate }}</th>
                  <th scope="col" class="inf-num">ROMI</th>
                  <th scope="col" class="inf-num">{{ 'influence.refs.col.bonus' | translate }}</th>
                  <th scope="col" class="inf-num">{{ 'influence.refs.col.min' | translate }}</th>
                  <th scope="col" class="inf-num">{{ 'influence.refs.col.pay' | translate }}</th>
                  <th scope="col">{{ 'influence.refs.col.due' | translate }}</th>
                  <th scope="col">{{ 'influence.refs.col.status' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (a of d.ads; track a.id) {
                  @if (a.referral; as r) {
                    <tr class="inf-click" (click)="openAd.emit(a.id)">
                      <td>&#64;{{ a.bloggerHandle || a.bloggerId }}</td>
                      <td>{{ a.bloggerPromo || a.promo || '—' }}</td>
                      <td class="refs__day">{{ dmy(a.publishedAt || a.plannedDate) }}</td>
                      <td class="inf-num">{{ uah(r.sales) }}</td>
                      <td class="inf-num">
                        <div class="inf-romi" [class.inf-romi--pos]="a.romi != null && a.romi >= 0"
                             [class.inf-romi--neg]="a.romi != null && a.romi < 0"
                             [class.inf-romi--na]="a.romi == null" [title]="romiHint(a)">{{ romi(a) }}</div>
                      </td>
                      <td class="inf-num">{{ uah(r.bonus) }}</td>
                      <td class="inf-num">{{ uah(r.min) }}</td>
                      <td class="inf-num"><b>{{ uah(r.pay) }}</b></td>
                      <td class="refs__day">{{ dmy(r.due) }}</td>
                      <td>
                        <span class="inf-pill" [class]="pill(r.status)">{{ 'influence.refs.status.' + (r.status || 'waiting') | translate }}@if (r.paidAt) { {{ ds(r.paidAt) }}}</span>
                      </td>
                    </tr>
                  }
                }
              </tbody>
            </table>
          </div>
        </section>
      }
    }
  `,
  styles: [`.refs__day { white-space: nowrap; font-family: var(--font-figures, inherit); }`],
})
export class InfluenceReferralsComponent {
  private readonly translate = inject(TranslateService);

  readonly data = input<AdReferrals | null>(null);
  readonly openAd = output<string>();

  protected readonly ds = fmtDs;

  /** The referral block is in hryvnias whatever the reporting currency. */
  protected uah(n: number): string { return n ? `${numOnly(n)} UAH` : '—'; }

  protected dmy(iso?: string): string { return iso ? `${fmtDs(iso)}.${iso.slice(0, 4)}` : '—'; }

  protected pill(status?: string): string { return STATUS_PILL[status || 'waiting']; }

  protected romi(a: Ad): string {
    return a.romi == null ? 'ROMI —' : `ROMI ${a.romi > 0 ? '+' : ''}${fmtN(Math.round(a.romi))} %`;
  }

  /** The formula and the sales period, or what is missing for it. */
  protected romiHint(a: Ad): string {
    if (a.romi == null) return this.translate.instant(a.cost ? 'influence.refs.noProfit' : 'influence.refs.noCost');
    const hint = 'ROMI = ' + this.translate.instant('influence.adCard.romiHint');
    if (!a.refFrom && !a.refTo) return hint;
    const day = (v?: string) => (v ? this.dmy(v) : '…');
    return hint + this.translate.instant('influence.refs.period', { from: day(a.refFrom), to: day(a.refTo) });
  }
}
