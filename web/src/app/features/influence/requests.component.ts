import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent, ChipComponent, ToastService } from '../../../ui';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { InfluenceDirectoryStore, ShipRow, ShipTotals, ShipmentRequest } from '../../state/influence.store';
import { countryName, fmtDs, fmtSum, stageTone } from './ad-table';
import { InfluenceHeadComponent } from './head.component';
import { isQuarterPeriod, isYearPeriod, monthKey, monthLabel, periodOptions } from './month-options';

/**
 * Marketing · shipments. First the pult's list: the period's bloggers from
 * the plan, one line per blogger and month, with a month, a quarter or a year
 * to pick (renderMaterials). Then the module's own parcels to 1C — one parcel
 * for one blogger, started by picking the blogger, because everything the
 * rules check afterwards depends on who it goes to.
 */
@Component({
  selector: 'op-influence-requests',
  standalone: true,
  imports: [
    DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, ChipComponent, SelectComponent, InfluenceHeadComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="rq">
      <div class="inf-filters">
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.ads.period' | translate }}</span>
          <ds-select class="rq__period" [options]="periodOpts()"
                     [ariaLabel]="'influence.ads.period' | translate"
                     [ngModel]="period()" (ngModelChange)="setPeriod($event)" />
        </div>
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.ads.country' | translate }}</span>
          <ds-select class="rq__country" [options]="countryOptions()" [clearable]="true"
                     [placeholder]="'influence.ads.country' | translate"
                     [ngModel]="country()" (ngModelChange)="setCountry($event)" />
        </div>
      </div>

      <section class="inf-band">
        <op-inf-head icon="flag" label="influence.views.requests" sub="influence.ship.sub" />
        @if (ships().length === 0) {
          <p class="inf-na">{{ 'influence.ship.empty' | translate }}</p>
        } @else {
          <div class="inf-wrap">
            <table class="inf-tbl rq__ships">
              <thead>
                <tr>
                  <th class="inf-num">{{ 'influence.ship.col.n' | translate }}</th>
                  <th>{{ 'influence.ship.col.date' | translate }}</th>
                  <th>{{ 'influence.ship.col.blogger' | translate }}</th>
                  <th>{{ 'influence.ship.col.country' | translate }}</th>
                  <th>{{ 'influence.ship.col.deal' | translate }}</th>
                  <th>{{ 'influence.ship.col.materials' | translate }}</th>
                  <th>{{ 'influence.ship.col.warehouse' | translate }}</th>
                  <th>{{ 'influence.ship.col.ttn' | translate }}</th>
                  <th class="inf-num">{{ 'influence.ship.col.ad' | translate }}</th>
                  <th class="inf-num">{{ 'influence.ship.col.goods' | translate }}</th>
                  <th class="inf-num">{{ 'influence.ship.col.delivery' | translate }}</th>
                  <th class="inf-num">{{ 'influence.ship.col.total' | translate }}</th>
                  <th>{{ 'influence.ship.col.stage' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (x of ships(); track x.month + x.bloggerId) {
                  <tr class="inf-click" [class.rq__grp]="x.grp" (click)="openShip(x)">
                    <td class="inf-num rq__nn" [title]="'influence.ship.nTitle' | translate">{{ x.n }}</td>
                    <td><b>{{ x.date ? ds(x.date) : mshort(x.month) }}</b></td>
                    <td>
                      <div class="rq__who">
                        <a [href]="'https://www.instagram.com/' + x.handle + '/'" target="_blank" rel="noopener"
                           (click)="$event.stopPropagation()">&#64;{{ x.handle || x.bloggerId }}</a>
                        @if (x.sub) { <span>{{ x.sub }}</span> }
                      </div>
                    </td>
                    <td>@if (x.country) { <span class="rq__cc" [title]="cname(x.country)">{{ x.country }}</span> } @else { <span class="inf-na">&mdash;</span> }</td>
                    <td>
                      @if (x.deal) { {{ 'influence.adCard.deals.' + x.deal | translate }} }
                      @else { <span class="inf-na">&mdash;</span> }
                    </td>
                    <td class="rq__mats">
                      @if (x.materials?.length) { <span>{{ x.materials!.join(' · ') }}</span> }
                      @else { <span class="inf-na">{{ 'influence.ship.noMaterials' | translate }}</span> }
                    </td>
                    <td>
                      @if (x.warehouse) { <span class="inf-pill">{{ x.warehouse }}</span> }
                      @else { <span class="inf-na">&mdash;</span> }
                    </td>
                    <td>
                      @if (x.ttns?.length) { {{ x.ttns!.join(', ') }} }
                      @else { <span class="inf-na">&mdash;</span> }
                    </td>
                    <td class="inf-num" [title]="'influence.ship.adHint' | translate">
                      {{ sum(x.adCost) }}
                    </td>
                    <td class="inf-num">@if (x.goods) { {{ sum(x.goods) }} } @else { <span class="inf-na">0</span> }</td>
                    <td class="inf-num">@if (x.delivery) { {{ sum(x.delivery) }} } @else { <span class="inf-na">0</span> }</td>
                    <td class="inf-num"><b>{{ sum(x.total) }}</b></td>
                    <td>
                      @if (!x.stage || x.stage === 'planned') { <span class="inf-na">&mdash;</span> }
                      @else { <span [class]="'inf-pill inf-pill--' + tone(x.stage)">{{ 'influence.ads.stage.' + x.stage | translate }}</span> }
                    </td>
                  </tr>
                }
              </tbody>
              @if (totals(); as t) {
                <tfoot>
                  <tr>
                    <td colspan="8"><b>{{ 'influence.ship.total' | translate: { period: periodLower() } }}</b> · {{ 'influence.ship.count' | translate: { n: t.count } }}</td>
                    <td class="inf-num"><b>{{ sum(t.adCost) }}</b></td>
                    <td class="inf-num"><b>{{ sum(t.goods) }}</b></td>
                    <td class="inf-num"><b>{{ sum(t.delivery) }}</b></td>
                    <td class="inf-num"><b>{{ sum(t.total) }}</b></td>
                    <td></td>
                  </tr>
                </tfoot>
              }
            </table>
          </div>
        }
      </section>

      <section class="inf-band">
        <op-inf-head icon="box" label="influence.ship.parcels" sub="influence.requests.sub" />
        <div class="inf-filters">
          <div class="inf-fblock rq__pick">
            <span class="inf-flbl">{{ 'influence.requests.pickBlogger' | translate }}</span>
            <ds-select class="rq__blogger" [options]="bloggerOptions()" [clearable]="true"
                       [placeholder]="'influence.requests.pickBlogger' | translate"
                       [(ngModel)]="newBlogger" />
          </div>
          <ds-button size="sm" variant="primary" [disabled]="!newBlogger || busy()" (click)="create()">
            {{ 'influence.requests.add' | translate }}
          </ds-button>
        </div>
      @if (rows().length === 0) {
        <div class="inf-empty">
          <h2>{{ 'influence.requests.emptyTitle' | translate }}</h2>
          <p>{{ 'influence.requests.empty' | translate }}</p>
        </div>
      } @else {
          <div class="inf-wrap">
          <table class="inf-tbl">
            <thead>
              <tr>
                <th>{{ 'influence.requests.field.number' | translate }}</th>
                <th>{{ 'influence.requests.field.blogger' | translate }}</th>
                <th>{{ 'influence.requests.field.status' | translate }}</th>
                <th class="inf-num">{{ 'influence.requests.field.items' | translate }}</th>
                <th>{{ 'influence.requests.field.warehouse' | translate }}</th>
                <th>{{ 'influence.requests.field.created' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (r of rows(); track r.id) {
                <tr class="inf-click" [routerLink]="['/influence/requests', r.id]">
                  <td><b>{{ r.id }}</b></td>
                  <td>&#64;{{ handleOf(r) }}</td>
                  <td>
                    <ds-chip variant="neutral" size="sm">{{ 'influence.requests.status.' + r.status | translate }}</ds-chip>
                  </td>
                  <td class="inf-num">{{ r.items.length }}</td>
                  <td>{{ r.warehouse || '—' }}</td>
                  <td>{{ r.createdAt | date: 'dd.MM.yyyy' }}</td>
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
    .rq { display: flex; flex-direction: column; gap: 20px; }
    .rq__pick { flex: 1 1 22rem; max-width: 30rem; }
    .rq__blogger { flex: 1 1 auto; min-width: 0; }
    .rq__period { min-width: 15rem; }
    .rq__country { min-width: 9rem; }
    .rq__ships td { vertical-align: middle; }
    .rq__ships tr.rq__grp > td { border-top: 2px solid rgba(0, 0, 0, 0.14); }
    .rq__nn { width: 22px; color: var(--text-secondary); font-variant-numeric: tabular-nums; }
    .rq__who { display: flex; flex-direction: column; min-width: 0; }
    .rq__who a { font-weight: 700; color: inherit; text-decoration: none; }
    .rq__who a:hover { color: var(--accent); text-decoration: underline; }
    .rq__who span { color: var(--text-secondary); font-size: 12px; }
    .rq__cc {
      display: inline-block; min-width: 26px; padding: 0 5px; border-radius: 6px;
      font-size: 10px; font-weight: 700; line-height: 1.7; letter-spacing: 0.06em; text-align: center;
      background: #EDEDED; color: var(--text-secondary); box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
    .rq__mats { min-width: 260px; max-width: 460px; }
  `]
})
export class InfluenceRequestsComponent implements OnInit {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly cdr = inject(ChangeDetectorRef);

  protected readonly rows = signal<ShipmentRequest[]>([]);
  protected readonly bloggerOptions = signal<DsSelectOption[]>([]);
  protected readonly busy = signal(false);
  protected newBlogger = '';

  private readonly handles = new Map<string, string>();

  /** The period, as in the pult: a month, a quarter or a year — the last
   *  two the sum of their months. Quarters are offered on this screen only. */
  protected readonly period = signal(monthKey(new Date()));
  protected readonly country = signal('');
  protected readonly countryOptions = signal<DsSelectOption[]>([]);
  private readonly lang = signal(this.translate.currentLang || 'uk');
  private readonly dataMonths = signal<string[]>([]);
  protected readonly periodOpts = computed(() => periodOptions(this.lang(), this.period(), this.dataMonths(), {
    year: (year) => this.translate.instant('influence.ads.year', { year }),
    now: this.translate.instant('influence.ads.now'),
    quarter: (q, year) => this.translate.instant('influence.ship.quarter', { q, year }),
  }));
  private readonly shipRows = signal<ShipRow[]>([]);
  protected readonly totals = signal<ShipTotals | null>(null);
  /** The pult's order and numbering: newest month first, then the country's
   *  name, the date and the handle; numbered within each month. */
  protected readonly ships = computed(() => {
    const rows = [...this.shipRows()].sort((a, b) =>
      b.month.localeCompare(a.month)
      || countryName(a.country ?? '').localeCompare(countryName(b.country ?? ''), 'uk')
      || (a.date ?? '').localeCompare(b.date ?? '')
      || (a.handle ?? '').localeCompare(b.handle ?? ''));
    const multi = new Set(rows.map((r) => r.month)).size > 1;
    const nOf = new Map<string, number>();
    return rows.map((r, k) => {
      const n = (nOf.get(r.month) ?? 0) + 1;
      nOf.set(r.month, n);
      const sub = [r.name ?? '', r.ads > 1 ? this.translate.instant('influence.ship.adsN', { n: r.ads }) : '']
        .filter(Boolean).join(' · ');
      return { ...r, n, sub, grp: multi && k > 0 && rows[k - 1].month !== r.month };
    });
  });
  protected readonly periodLower = computed(() => {
    const p = this.period();
    const label = isQuarterPeriod(p)
      ? this.translate.instant('influence.ship.quarter', { q: +p.slice(6), year: p.slice(0, 4) })
      : isYearPeriod(p) ? this.translate.instant('influence.ads.year', { year: p }) : monthLabel(p, this.lang());
    return label.toLowerCase();
  });
  private shipSeq = 0;

  protected readonly sum = fmtSum;
  protected readonly ds = fmtDs;
  protected readonly tone = stageTone;
  protected readonly cname = countryName;

  ngOnInit(): void {
    this.translate.onLangChange.pipe(takeUntilDestroyed(this.destroyRef)).subscribe(({ lang }) => this.lang.set(lang));
    this.loadShips();
    this.store.adMonths().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => this.dataMonths.set(r.months ?? []),
      error: () => undefined,
    });
    this.store.listCountries().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (cs) => this.countryOptions.set(cs.map((c) => ({ value: c.code, label: c.code }))),
      error: () => undefined,
    });
    this.store.listRequests().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (rows) => { this.rows.set(rows); this.cdr.markForCheck(); },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
    this.store.listBloggers({ status: 'active' }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (bs) => {
        this.handles.clear();
        for (const b of bs) this.handles.set(b.id, b.handle);
        this.bloggerOptions.set(bs.map((b) => ({ value: b.id, label: '@' + b.handle, hint: b.name })));
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
  }

  protected setPeriod(p: string): void { this.period.set(p); this.loadShips(); }
  protected setCountry(c: string | null): void { this.country.set(c ?? ''); this.loadShips(); }

  private loadShips(): void {
    const seq = ++this.shipSeq;
    this.store.shipments(this.period(), this.country()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        if (seq !== this.shipSeq) return;
        this.shipRows.set(r.rows);
        this.totals.set(r.rows.length ? r.total : null);
      },
      error: () => { if (seq === this.shipSeq) this.toast.danger(this.translate.instant('common.error')); },
    });
  }

  /** A month as the pult's MSHORT: the short name alone. */
  protected mshort(month: string): string {
    const [y, m] = month.split('-').map(Number);
    if (!y || !m) return month;
    return new Intl.DateTimeFormat(this.lang(), { month: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(y, m - 1, 1)));
  }

  /** The pult opens the shipment's card; ours is the parcel when there is
   *  one, else the ad's card on the plan screen. */
  protected openShip(x: ShipRow): void {
    if (x.requests?.length) this.router.navigate(['/influence/requests', x.requests[0]]);
    else this.router.navigate(['/influence/ads'], { queryParams: { ad: x.lead, month: x.month } });
  }

  protected handleOf(r: ShipmentRequest): string {
    return r.blogger?.handle ?? this.handles.get(r.bloggerId) ?? r.bloggerId;
  }

  protected create(): void {
    if (!this.newBlogger) return;
    this.busy.set(true);
    this.store.createRequest(this.newBlogger).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => this.router.navigate(['/influence/requests', r.id]),
      error: () => { this.busy.set(false); this.toast.danger(this.translate.instant('common.error')); },
    });
  }
}
