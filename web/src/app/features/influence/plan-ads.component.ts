import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { HttpErrorResponse } from '@angular/common/http';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ToastService } from '../../../ui';
import { Blogger, InfluenceDirectoryStore, PlanAdsAnswer, PlanAdsCountry } from '../../state/influence.store';
import { countryName, fmtN, fmtSum, pluralUk } from './ad-table';
import { parseHandle } from './ad-card.component';
import { orderRows } from './goals';
import { InfluenceHeadComponent } from './head.component';

/** The pill a work format wears in the pult's planAdsBand. */
const DEAL_PILL: Record<string, string> = { barter: 'inf-pill--warn', referral: 'inf-pill--acc' };

/**
 * Marketing · "ads by country" under the plan table — the pult's
 * planAdsBand of 15.12.2026 (spec DC57553e3a §4): the plan's countries,
 * folded; a click on one lists the bloggers of the period with their page,
 * followers, work format, average reach and pay; a click on a line opens the
 * ad. "+ add blogger" under a country adds an ad for a handle at once and,
 * for a handle the base hasn't got, asks before it makes the card
 * (POST /influence/ads/quick). The figures are the server's.
 */
@Component({
  selector: 'op-influence-plan-ads',
  imports: [TranslateModule, InfluenceHeadComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (rows().length > 0) {
      <section class="inf-band">
        <op-inf-head icon="box" label="influence.pads.title" [labelArgs]="{ month: monthName() }" sub="influence.pads.sub" />
        <div class="pads">
          @for (c of rows(); track c.country) {
            <div class="pads__c">
              <button type="button" class="pads__h" [attr.aria-expanded]="isOpen(c.country)" (click)="toggle(c.country)">
                <span class="pads__tw" aria-hidden="true">{{ isOpen(c.country) ? '▾' : '▸' }}</span>
                <span class="pads__cc">{{ c.country }}</span>
                <b>{{ cname(c.country) }} · {{ monthName() }}</b>
                <span class="inf-grow"></span>
                <span class="inf-sub">{{ headSub(c) }}</span>
              </button>
              @if (isOpen(c.country)) {
                @if (c.bloggers.length > 0) {
                  <div class="inf-wrap pads__wrap">
                    <table class="inf-tbl">
                      <thead>
                        <tr>
                          <th scope="col" class="inf-num">{{ 'influence.pads.col.n' | translate }}</th>
                          <th scope="col">{{ 'influence.pads.col.blogger' | translate }}</th>
                          <th scope="col" class="inf-num">{{ 'influence.pads.col.followers' | translate }}</th>
                          <th scope="col">{{ 'influence.pads.col.deal' | translate }}</th>
                          <th scope="col" class="inf-num">{{ 'influence.pads.col.reach' | translate }}</th>
                          <th scope="col" class="inf-num">{{ 'influence.pads.col.pay' | translate: { base: base() } }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (b of c.bloggers; track b.bloggerId; let k = $index) {
                          <tr class="inf-click" [title]="'influence.pads.openAd' | translate" (click)="openAd.emit(b.adId)">
                            <td class="inf-num inf-muted">{{ k + 1 }}</td>
                            <td>
                              <div class="pads__who">
                                <a [href]="ig(b.handle)" target="_blank" rel="noopener" (click)="$event.stopPropagation()">&#64;{{ b.handle }}</a>
                                @if (b.name) { <span>{{ b.name }}</span> }
                                @if (b.ads > 1) { <span>{{ b.ads }} {{ 'influence.who.rek.' + plural(b.ads) | translate }}</span> }
                              </div>
                            </td>
                            <td class="inf-num">
                              @if (b.followers) { {{ n(b.followers) }} } @else { <span class="inf-na">—</span> }
                            </td>
                            <td>
                              @if (b.deal) {
                                <span class="inf-pill" [class]="pill(b.deal)">{{ 'influence.pads.deal.' + b.deal | translate }}</span>
                              } @else { <span class="inf-na">—</span> }
                            </td>
                            <td class="inf-num">
                              @if (b.avgViews) { {{ n(b.avgViews) }} } @else { <span class="inf-na">—</span> }
                            </td>
                            <td class="inf-num">
                              @if (b.pay > 0) { <b>{{ sum(b.pay) }}</b> } @else { <span class="inf-na">{{ b.deal === 'barter' ? '0' : '—' }}</span> }
                            </td>
                          </tr>
                        }
                      </tbody>
                      <tfoot>
                        <tr>
                          <td></td>
                          <td><b>{{ 'influence.pads.total' | translate }}</b></td>
                          <td></td><td></td><td></td>
                          <td class="inf-num"><b>{{ sum(c.pay) }}</b></td>
                        </tr>
                      </tfoot>
                    </table>
                  </div>
                } @else {
                  <p class="inf-muted pads__empty">{{ 'influence.pads.empty' | translate }}</p>
                }
                @if (editable()) {
                  <div class="pads__add">
                    <input class="pads__in" [attr.list]="'padl-' + c.country" autocomplete="off"
                           [placeholder]="'influence.pads.ph' | translate" [attr.aria-label]="'influence.pads.ph' | translate"
                           [value]="typed()[c.country] ?? ''" (input)="type(c.country, $event)" (keydown.enter)="add(c.country)" />
                    <datalist [id]="'padl-' + c.country">
                      @for (o of options(c.country); track o.id) { <option [value]="o.handle" [label]="o.name ?? ''"></option> }
                    </datalist>
                    @if (asking() === c.country) {
                      <span class="pads__ask">{{ 'influence.pads.ask' | translate: { h: pending() } }}
                        <button type="button" class="inf-btn inf-btn--acc" (click)="createCard(c.country)">{{ 'common.yes' | translate }}</button>
                        <button type="button" class="inf-btn" (click)="asking.set('')">{{ 'common.no' | translate }}</button>
                      </span>
                    } @else {
                      <button type="button" class="inf-btn inf-btn--acc" [disabled]="busy()" (click)="add(c.country)">{{ 'influence.pads.add' | translate }}</button>
                    }
                    <span class="inf-tiny">{{ hint(c.country) }}</span>
                  </div>
                }
              }
            </div>
          }
        </div>
      </section>
    }
  `,
  styles: [`
    :host { display: contents; }
    .pads { display: flex; flex-direction: column; gap: 10px; }
    .pads__c { border-radius: 20px; background: #FFFFFF; box-shadow: var(--mk-lift); overflow: hidden; }
    .pads__h {
      display: flex; align-items: center; gap: 8px; width: 100%; padding: 12px 16px;
      border: 0; background: none; text-align: left; cursor: pointer; font: inherit; color: #000000;
    }
    .pads__tw { width: 12px; color: var(--text-secondary); }
    .pads__cc {
      display: inline-block; min-width: 26px; padding: 0 5px; border-radius: 6px;
      font-size: 10px; font-weight: 700; line-height: 1.7; letter-spacing: 0.06em; text-align: center;
      background: #EDEDED; color: var(--text-secondary); box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
    .pads__wrap { margin: 0 12px 12px; }
    .pads__who { display: flex; flex-direction: column; gap: 2px; }
    .pads__who span { font-size: 11.5px; color: var(--text-secondary); }
    .pads__empty { margin: 0 16px 12px; }
    .pads__add { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 0 16px 14px; }
    .pads__in {
      width: 260px; padding: 8px 12px; border-radius: 12px; border: 1px solid rgba(0, 0, 0, 0.2);
      background: #F6F6F6; color: #000000; font: 300 13px/18px var(--font-sans);
    }
    .pads__ask { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; }
  `],
})
export class InfluencePlanAdsComponent {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  readonly data = input<PlanAdsAnswer | null>(null);
  readonly month = input.required<string>();
  readonly monthName = input.required<string>();
  readonly editable = input(true);
  readonly bloggers = input<readonly Blogger[]>([]);
  /** A click on a line: the ad to open. */
  readonly openAd = output<string>();
  /** A card was made: the blogger to open, as the pult does. */
  readonly created = output<string>();
  readonly changed = output<void>();

  /** The countries unfolded — kept across reloads, as the pult's PADS_OPEN. */
  private readonly open = signal<ReadonlySet<string>>(new Set());
  protected readonly typed = signal<Record<string, string>>({});
  protected readonly asking = signal('');
  protected readonly pending = signal('');
  protected readonly busy = signal(false);

  protected readonly rows = computed<PlanAdsCountry[]>(() => {
    const d = this.data();
    return d ? orderRows(d.countries, d.order, countryName) : [];
  });
  protected readonly base = computed(() => this.data()?.currency ?? 'UAH');

  protected cname(c: string): string { return countryName(c); }
  protected n(v: number): string { return fmtN(Math.round(v)); }
  protected sum(v: number): string { return fmtSum(Math.round(v * 100) / 100); }
  protected plural(n: number): string { return pluralUk(n); }
  protected pill(deal: string): string { return 'inf-pill ' + (DEAL_PILL[deal] ?? 'inf-pill--dark'); }
  protected ig(h: string): string { return `https://www.instagram.com/${h}/`; }
  protected isOpen(c: string): boolean { return this.open().has(c); }

  protected toggle(c: string): void {
    this.open.update((s) => { const n = new Set(s); if (!n.delete(c)) n.add(c); return n; });
  }

  protected headSub(c: PlanAdsCountry): string {
    if (!c.bloggers.length) return this.translate.instant('influence.pads.none');
    return this.translate.instant('influence.pads.head', {
      bloggers: this.translate.instant(`influence.who.tot.bloggers.${pluralUk(c.bloggers.length)}`, { n: c.bloggers.length }),
      ads: `${c.ads} ${this.translate.instant('influence.who.rek.' + pluralUk(c.ads))}`,
      pay: this.sum(c.pay), base: this.base(),
    });
  }

  /** The base's bloggers of the country, not stopped: the input's hints. */
  protected options(c: string): Blogger[] {
    return this.bloggers().filter((b) => b.country === c && b.status !== 'stop' && !b.archived)
      .sort((a, b) => a.handle.localeCompare(b.handle));
  }

  protected hint(c: string): string {
    const n = this.options(c).length;
    return n ? this.translate.instant('influence.pads.hint', { n }) : this.translate.instant('influence.pads.hintNone');
  }

  protected type(c: string, ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    this.typed.update((t) => ({ ...t, [c]: v }));
    if (this.asking() === c) this.asking.set('');
  }

  protected add(c: string): void {
    const h = parseHandle(this.typed()[c] ?? '');
    if (!h) { this.toast.danger(this.translate.instant('influence.pads.needHandle')); return; }
    this.send(c, h, false);
  }

  protected createCard(c: string): void {
    this.asking.set('');
    this.send(c, this.pending(), true);
  }

  private send(c: string, handle: string, create: boolean): void {
    this.busy.set(true);
    this.store.quickAd({ handle, country: c, month: this.month(), create })
      .pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
        next: (r) => {
          this.busy.set(false);
          this.open.update((s) => new Set(s).add(c));
          this.typed.update((t) => ({ ...t, [c]: '' }));
          this.toast.success(this.translate.instant('influence.who.form.added', { h: r.blogger.handle, month: this.monthName().toLowerCase() }));
          this.changed.emit();
          if (r.created) this.created.emit(r.blogger.id);
        },
        error: (e: unknown) => {
          this.busy.set(false);
          if (e instanceof HttpErrorResponse && e.status === 404) {
            this.pending.set(handle);
            this.asking.set(c);
            return;
          }
          this.toast.danger(this.translate.instant('common.error'));
        },
      });
  }
}
