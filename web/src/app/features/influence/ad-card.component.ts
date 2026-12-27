import {
  ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, OnInit, computed, inject, input, output, signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import {
  AD_STAGES, Ad, Blogger, InfluenceFormulaSettings, INFLUENCE_CURRENCIES, InfluenceDirectoryStore,
} from '../../state/influence.store';
import { AppConfigService } from '../../core/app-config.service';
import { AD_KINDS, kindLabelKey } from './ad-kind';
import { countryName, fmtN, numOnly } from './ad-table';

/** What the card hands back: the fields of the ad's save. */
export type AdCardChange = Record<string, unknown>;

interface Draft {
  blogger: string;
  planFrom: string;
  planTo: string;
  stage: string;
  pub: string;
  url: string;
  page: string;
  kind: string;
  country: string;
  deal: string;
  price: string;
  currency: string;
  exp: string;
  promo: string;
  promoRes: string;
  sales: string;
  notes: string;
  refProfit: string;
  refFrom: string;
  refTo: string;
  refMin: string;
  refPaid: string;
  materials: string;
  ttn: string;
  share: string;
  views: string;
  likes: string;
  comments: string;
  snapAt: string;
  snapViews: string;
  snapLikes: string;
  snapComments: string;
}

/**
 * Marketing · the ad's card — the pult's integration card (openIntegration),
 * field for field and in its order: the blogger, the plan window, the stage,
 * the day it came out and the link, the page to tag, the country and the deal;
 * the cost and expectations, the referral terms, materials and shipping, and
 * the publication, each in a light frame, labels beside their fields two pairs to
 * a row. It opens in the section's drawer from the «who does the ad» table, and
 * empty with the blogger filled in from the blogger's «+ Ad».
 *
 * Every figure it shows — the expected price per view, the referral payment,
 * where the post stands — is the server's; the card lays them out and sends
 * back what was typed. Two blocks the pult has not: the 14th day's likes and
 * comments and the ER-only snapshot, typed here because the agent that reads
 * them off Instagram is not running yet (T99c116e0).
 */
@Component({
  selector: 'op-ad-card',
  imports: [FormsModule, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <datalist id="adc-bloggers">
      @for (b of bloggers(); track b.id) {
        <option [value]="'@' + b.handle" [label]="bloggerHint(b)"></option>
      }
    </datalist>
    <div class="inf-form inf-form--inline">
      <div class="inf-form inf-form--inline inf-fbox inf-fbox--top">
        <label class="inf-w2" [class.inf-miss]="missBlogger()">
          <span>{{ 'influence.adCard.blogger' | translate }} *</span>
          <input list="adc-bloggers" autocomplete="off" [placeholder]="'influence.adCard.bloggerPh' | translate"
                 [(ngModel)]="d.blogger" (ngModelChange)="pickBlogger()" />
        </label>
        <div class="inf-w2 adc__bhint"></div>
        <label>
          <span>{{ 'influence.adCard.planFrom' | translate }}</span>
          <input type="date" [title]="'influence.adCard.planFromTitle' | translate" [(ngModel)]="d.planFrom" />
        </label>
        <label>
          <span>{{ 'influence.adCard.planTo' | translate }}</span>
          <input type="date" [title]="'influence.adCard.planToTitle' | translate" [(ngModel)]="d.planTo" />
        </label>
        <label>
          <span>{{ 'influence.adCard.stage' | translate }}</span>
          <select [(ngModel)]="d.stage">
            @for (s of stages; track s) { <option [value]="s">{{ 'influence.ads.stage.' + s | translate }}</option> }
          </select>
        </label>
        <label class="inf-w2" (click)="$event.preventDefault()">
          <span>{{ 'influence.adCard.publishedAt' | translate }}</span>
          <span class="inf-pubwrap">
            @if (pubEditing()) {
              <input type="date" [(ngModel)]="d.pub" />
            } @else {
              <span class="inf-roval" [title]="'influence.adCard.pubTitle' | translate">{{ pubText() }}</span>
              <button type="button" class="inf-btn inf-btn--ghost" (click)="editPub()">
                {{ (ad()?.publishedAt ? 'influence.adCard.pubEdit' : 'influence.adCard.pubAdd') | translate }}
              </button>
            }
          </span>
        </label>
        @if (lateText(); as t) { <div class="inf-w2 inf-mwarn">&#x2757; {{ t }}</div> } @else { <div></div> }
        <label class="inf-w2">
          <span>{{ 'influence.adCard.postUrl' | translate }}</span>
          <span class="inf-pubwrap">
            <input [placeholder]="'influence.adCard.postUrlPh' | translate" [(ngModel)]="d.url" />
            @if (ad()?.postUrl; as u) {
              <a class="inf-btn inf-btn--ghost" [href]="u" target="_blank" rel="noopener">{{ 'influence.adCard.open' | translate }}</a>
            }
          </span>
        </label>
        <label>
          <span>{{ 'influence.adCard.page' | translate }}</span>
          <select [(ngModel)]="d.page">
            <option value="">{{ pageDefault() | translate: pages() }}</option>
            <option [value]="pages().main">{{ 'influence.adCard.pageMain' | translate: pages() }}</option>
            <option [value]="pages().world">&#64;{{ pages().world }}</option>
          </select>
        </label>
        <label>
          <span>{{ 'influence.adCard.kind' | translate }}</span>
          <select [title]="'influence.adCard.kindTitle' | translate" [(ngModel)]="d.kind">
            @for (k of kinds; track k) { <option [value]="k">{{ 'influence.adCard.kinds.' + k | translate }}</option> }
          </select>
        </label>
        <label>
          <span>{{ 'influence.adCard.country' | translate }}</span>
          <select [(ngModel)]="d.country">
            <option value="">{{ 'influence.adCard.countryNone' | translate }}</option>
            @for (c of countryList(); track c) { <option [value]="c">{{ cname(c) }}</option> }
          </select>
        </label>
        <label>
          <span>{{ 'influence.adCard.deal' | translate }}</span>
          <select [(ngModel)]="d.deal" (ngModelChange)="onDeal()">
            <option value="">—</option>
            @for (k of deals; track k) { <option [value]="k">{{ 'influence.adCard.deals.' + k | translate }}</option> }
          </select>
        </label>
      </div>

      <div class="inf-form inf-form--inline inf-fbox">
        <div class="inf-sect">{{ 'influence.adCard.costSect' | translate }}</div>
        <label>
          <span>{{ 'influence.adCard.price' | translate }}</span>
          <input inputmode="decimal" [(ngModel)]="d.price" />
          @if (feeHint(); as h) { <span class="inf-hint">{{ h }}</span> }
        </label>
        <label>
          <span>{{ 'influence.adCard.currency' | translate }}</span>
          <select [(ngModel)]="d.currency">
            @for (c of currencies; track c) { <option [value]="c">{{ c }}</option> }
          </select>
        </label>
        <label>
          <span>{{ 'influence.adCard.avgViews' | translate }}</span>
          <span class="inf-roval" [title]="'influence.adCard.avgViewsTitle' | translate">{{ avgViews() }}</span>
        </label>
        <label>
          <span>{{ 'influence.adCard.expected' | translate }}</span>
          <input inputmode="numeric" [(ngModel)]="d.exp" />
        </label>
        <label>
          <span>{{ 'influence.adCard.expCpv' | translate }}</span>
          <span class="inf-roval">{{ ad()?.planCpv ? money(ad()!.planCpv) : '—' }}</span>
        </label>
        <label>
          <span>{{ 'influence.adCard.promo' | translate }}</span>
          <input [placeholder]="promoPh()" [(ngModel)]="d.promo" />
        </label>
        <label>
          <span>{{ 'influence.adCard.promoRes' | translate }}</span>
          <input [placeholder]="'influence.adCard.promoResPh' | translate" [(ngModel)]="d.promoRes" />
        </label>
        <label>
          <span>{{ 'influence.adCard.sales' | translate }}</span>
          <input inputmode="decimal" [title]="'influence.adCard.salesTitle' | translate: settings() ?? {}" [(ngModel)]="d.sales" />
        </label>
        <label class="inf-w2">
          <span>{{ 'influence.adCard.notes' | translate }}</span>
          <textarea [(ngModel)]="d.notes"></textarea>
        </label>
      </div>

      <div class="inf-form inf-form--inline inf-fbox">
        <div class="inf-sect">{{ 'influence.adCard.refSect' | translate }}</div>
        <label (click)="$event.preventDefault()">
          <span>{{ 'influence.adCard.refSect' | translate }}</span>
          <span class="inf-opts inf-opts--mini">
            <button type="button" class="inf-opt" [class.inf-opt--on]="refOn()" (click)="setRef(true)">{{ 'influence.adCard.yes' | translate }}</button>
            <button type="button" class="inf-opt" [class.inf-opt--on]="!refOn()" (click)="setRef(false)">{{ 'influence.adCard.no' | translate }}</button>
          </span>
        </label>
        @if (refOn()) {
          <div class="inf-w2 inf-form inf-form--inline">
            <label>
              <span>{{ 'influence.adCard.refProfit' | translate }}</span>
              <input inputmode="decimal" [title]="'influence.adCard.refProfitTitle' | translate" [(ngModel)]="d.refProfit" />
            </label>
            <label>
              <span>{{ 'influence.adCard.refFrom' | translate }}</span>
              <input type="date" [(ngModel)]="d.refFrom" />
            </label>
            <label>
              <span>{{ 'influence.adCard.refTo' | translate }}</span>
              <input type="date" [(ngModel)]="d.refTo" />
            </label>
            @if (ad()?.romi != null) {
              <div class="inf-w2">
                <div class="inf-romi" [class.inf-romi--pos]="ad()!.romi! >= 0" [class.inf-romi--neg]="ad()!.romi! < 0">ROMI {{ ad()!.romi! > 0 ? '+' : '' }}{{ n0(ad()!.romi!) }} %</div>
                <span class="inf-tiny"> — {{ 'influence.adCard.romiHint' | translate }}</span>
              </div>
            }
            <label>
              <span>{{ 'influence.adCard.refMin' | translate }}</span>
              <input inputmode="decimal" [title]="'influence.adCard.refMinTitle' | translate" [(ngModel)]="d.refMin" />
            </label>
            <label>
              <span>{{ 'influence.adCard.refPaid' | translate }}</span>
              <input type="date" [title]="'influence.adCard.refPaidTitle' | translate: settings() ?? {}" [(ngModel)]="d.refPaid" />
            </label>
            @if (ad()?.referral; as r) {
              <div class="inf-hint">{{ 'influence.adCard.refPay' | translate: { pay: n0(r.pay), due: r.due ? dmy(r.due) : '—' } }}</div>
            } @else { <div></div> }
          </div>
        }
      </div>

      <div class="inf-form inf-form--inline inf-fbox">
        <div class="inf-sect">{{ 'influence.adCard.matSect' | translate }}</div>
        <div class="inf-w2">
          <button type="button" class="inf-btn inf-btn--ghost" (click)="matOpen.set(!matOpen())">
            {{ (matOpen() ? 'influence.adCard.collapse' : 'influence.adCard.expand') | translate }}
          </button>
        </div>
        @if (matOpen()) {
          <div class="inf-w2 inf-form inf-form--inline">
            <label class="inf-w2">
              <span>{{ 'influence.adCard.materials' | translate }}</span>
              <textarea [(ngModel)]="d.materials"></textarea>
              <span class="inf-hint">{{ 'influence.adCard.materialsHint' | translate }}</span>
            </label>
            <label class="inf-w2">
              <span>{{ 'influence.adCard.ttn' | translate }}</span>
              <input [(ngModel)]="d.ttn" />
              <span class="inf-hint">{{ 'influence.adCard.ttnHint' | translate }}</span>
            </label>
            <label>
              <span>Share content</span>
              <select [class]="'adc__share adc__share--' + d.share" [title]="'influence.adCard.shareTitle' | translate" [(ngModel)]="d.share">
                <option value="no">{{ 'influence.adCard.no' | translate }}</option>
                <option value="yes">{{ 'influence.adCard.yes' | translate }}</option>
                <option value="na">&#x1F6AB;</option>
              </select>
            </label>
          </div>
        }
      </div>

      <div class="inf-form inf-form--inline inf-fbox">
        <div class="inf-sect">{{ 'influence.adCard.publication' | translate }}</div>
        @if (ad()?.track; as t) {
          <div class="inf-w2 adc__trk">
            <span [class]="'inf-pill inf-pill--' + (t.tone || 'none')">{{ trackText(t) }}</span>
            @if (t.state === 'day' && t.of) {
              <div class="adc__meter"><i [style.width.%]="(t.day ?? 0) / t.of * 100"></i></div>
            }
            @if (trackSub(t); as sub) { <span class="inf-tiny">{{ sub }}</span> }
          </div>
        } @else {
          <div class="inf-w2 inf-hint">{{ 'influence.adCard.searchHint' | translate: { main: pages().main, from: dmy(d.planFrom), to: dmy(d.planTo) } }}</div>
        }
        <label>
          <span>{{ 'influence.adCard.fact14' | translate: settings() ?? {} }}</span>
          <input inputmode="numeric" [placeholder]="ad()?.measuredFact?.views?.toString() ?? ''" [(ngModel)]="d.views" />
          @if (liveHint(); as h) { <span class="inf-hint">{{ h }}</span> }
        </label>
        <label>
          <span>{{ 'influence.adCard.evalDate' | translate }}</span>
          <span class="inf-roval">{{ ad()?.evalDate ? dmy(ad()!.evalDate!) : '—' }}</span>
          @if (!ad()?.publishedAt) { <span class="inf-hint">{{ 'influence.adCard.evalHint' | translate: settings() ?? {} }}</span> }
        </label>
        @if (ad(); as a) {
          <div class="inf-w2 inf-hint">
            @for (d of a.snapDays; track d) {
              <span>{{ 'influence.adCard.snapshot' | translate: { day: d, views: snapshotViews(a, d) } }} </span>
            }
          </div>
        }
        <label>
          <span>{{ 'influence.adCard.likes' | translate: settings() ?? {} }}</span>
          <input inputmode="numeric" [(ngModel)]="d.likes" />
        </label>
        <label>
          <span>{{ 'influence.adCard.comments' | translate: settings() ?? {} }}</span>
          <input inputmode="numeric" [(ngModel)]="d.comments" />
        </label>
        @if (ad()?.factCpv; as cpv) {
          <p class="inf-w2 adc__cpv">
            <b>{{ 'influence.adCard.cpv' | translate: { v: money(cpv) } }}</b>
            <span class="inf-muted"> · CPM {{ money(ad()!.cpm) }} · {{ 'influence.adCard.goal' | translate }} {{ money(ad()!.goalCpv) }} · </span>
            @if (ad()!.verdict; as v) {
              <span [class]="'inf-pill inf-pill--' + verdictTone(v)">{{ 'influence.adCard.verdict.' + v | translate }}</span>
            }
          </p>
        }
      </div>

      <div class="inf-form inf-form--inline inf-fbox">
        <div class="inf-sect">{{ 'influence.ads.erSnapEdit' | translate }}</div>
        <p class="inf-w2 inf-tiny adc__sub">{{ 'influence.ads.erSnapSub' | translate: settings() ?? {} }}</p>
        <label>
          <span>{{ 'influence.ads.erSnapAt' | translate }}</span>
          <input type="date" [(ngModel)]="d.snapAt" />
        </label>
        <label>
          <span>{{ 'influence.ads.erSnapViews' | translate }}</span>
          <input inputmode="numeric" [(ngModel)]="d.snapViews" />
        </label>
        <label>
          <span>{{ 'influence.ads.erSnapLikes' | translate }}</span>
          <input inputmode="numeric" [(ngModel)]="d.snapLikes" />
        </label>
        <label>
          <span>{{ 'influence.ads.erSnapComments' | translate }}</span>
          <input inputmode="numeric" [(ngModel)]="d.snapComments" />
        </label>
      </div>
    </div>
    @if (stampText(); as s) { <div class="inf-stamp">{{ s }}</div> }
    @if (msg(); as m) { <div class="inf-msg inf-msg--err" role="alert">{{ m }}</div> }
  `,
  styles: [`
    :host { display: block; }
    .adc__bhint { margin-top: -6px; }
    .adc__trk { display: flex; flex-direction: column; gap: 3px; min-width: 130px; }
    .adc__meter { position: relative; height: 5px; border-radius: 99px; background: rgba(0, 0, 0, 0.08); overflow: hidden; }
    .adc__meter i { position: absolute; inset: 0 auto 0 0; border-radius: 99px; background: #000000; }
    .adc__cpv { margin: 13px 0; font: 300 13px var(--font-sans); letter-spacing: 0; text-transform: none; color: #000000; }
    .adc__cpv b { font-weight: 800; }
    .adc__sub { margin: 0; text-transform: none; letter-spacing: 0; font-weight: 300; }
    .adc__share--no { color: #A71F1F !important; background: rgba(167, 31, 31, 0.09) !important; }
    .adc__share--yes { color: #1B6E34 !important; background: #E1F0E5 !important; }
  `],
})
export class AdCardComponent implements OnInit {
  /** The ad to edit; absent for a new one. */
  readonly settings = input<InfluenceFormulaSettings | null>(null);
  readonly ad = input<Ad | null>(null);
  /** The blogger a new ad is for — «+ Ad» on the blogger's card. */
  readonly bloggerId = input('');
  readonly changed = output<AdCardChange>();

  private readonly store = inject(InfluenceDirectoryStore);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly cdr = inject(ChangeDetectorRef);
  protected readonly pages = inject(AppConfigService).brandPages;

  protected readonly stages = AD_STAGES;
  protected readonly kinds = AD_KINDS;
  protected readonly deals = ['payment', 'barter', 'referral'] as const;
  protected readonly currencies = INFLUENCE_CURRENCIES;
  protected readonly bloggers = signal<readonly Blogger[]>([]);
  protected readonly countries = signal<string[]>([]);
  protected readonly pubEditing = signal(false);
  protected readonly refOn = signal(false);
  protected readonly matOpen = signal(false);
  protected readonly msg = signal('');
  protected readonly missBlogger = signal(false);
  /** The blogger picked in the field, as the list knows them. */
  protected readonly picked = signal<Blogger | null>(null);

  protected d: Draft = emptyDraft();

  protected readonly n0 = fmtN;
  /** The pult's fmtMoney: a price in the base currency. */
  protected money(v: number | null | undefined): string {
    return v == null ? '—' : `${numOnly(v)} ${this.settings()?.base ?? ''}`;
  }
  protected readonly cname = countryName;

  protected readonly countryList = computed(() => {
    const set = new Set(this.countries());
    const own = this.ad()?.country;
    if (own) set.add(own);
    return [...set].sort((a, b) => countryName(a).localeCompare(countryName(b), 'uk'));
  });

  ngOnInit(): void {
    const a = this.ad();
    this.d = a ? draftOf(a) : this.newDraft();
    this.refOn.set(a ? !!a.refShown : false);
    this.store.listBloggers({ limit: 2000 }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (bs) => {
        this.bloggers.set([...bs].sort((x, y) => x.handle.localeCompare(y.handle)));
        const id = a?.bloggerId || this.bloggerId();
        const b = bs.find((x) => x.id === id) ?? null;
        this.picked.set(b);
        if (b && !a) this.fill(b);
        if (b && !this.d.blogger) this.d.blogger = '@' + b.handle;
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
    this.store.listCountries().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (cs) => { this.countries.set(cs.map((c) => c.code)); this.cdr.markForCheck(); },
      error: () => undefined,
    });
  }

  /** A new ad as the pult opens one: planned, for the whole month that comes
   *  out by the 15th (its regulation), the blogger's country and currency. */
  private newDraft(): Draft {
    const t = new Date();
    const ym = (y: number, m: number) => `${y}-${String(m + 1).padStart(2, '0')}`;
    const m = t.getDate() >= 15
      ? ym(t.getMonth() === 11 ? t.getFullYear() + 1 : t.getFullYear(), (t.getMonth() + 1) % 12)
      : ym(t.getFullYear(), t.getMonth());
    const last = new Date(+m.slice(0, 4), +m.slice(5, 7), 0).getDate();
    return { ...emptyDraft(), planFrom: `${m}-01`, planTo: `${m}-${last}`, currency: this.settings()?.base ?? '' };
  }

  /** The blogger's own values fill an empty card, as the pult's fill() does. */
  private fill(b: Blogger): void {
    this.d.country = b.country ?? '';
    this.d.currency = b.currency || this.settings()?.base || '';
    if (!this.d.price && b.priceReels) this.d.price = fmtIn(b.priceReels);
    const views = b.avgViews || Math.round(b.claudeViews?.avg ?? 0);
    if (!this.d.exp && views) this.d.exp = fmtIn(views);
  }

  protected bloggerHint(b: Blogger): string {
    return [b.name, b.country ? countryName(b.country) : ''].filter(Boolean).join(' · ');
  }

  protected pickBlogger(): void {
    const h = parseHandle(this.d.blogger);
    const b = this.bloggers().find((x) => x.handle === h) ?? null;
    this.picked.set(b);
    this.missBlogger.set(false);
    if (b && !this.ad()) this.fill(b);
  }

  protected avgViews(): string {
    const b = this.picked();
    const v = b?.claudeViews?.avg || b?.avgViews || this.ad()?.bloggerAvgViews;
    return v ? fmtN(Math.round(v)) : '—';
  }

  protected promoPh(): string {
    const code = this.picked()?.promoCode || this.ad()?.bloggerPromo;
    return code
      ? this.translate.instant('influence.adCard.promoPhCode', { code })
      : this.translate.instant('influence.adCard.promoPh');
  }

  /** The saved quote at the current reporting rate. */
  protected feeHint(): string {
    const a = this.ad();
    if (!a || !this.d.currency || this.d.currency === a.base || a.feeBase == null || a.currency !== this.d.currency || a.price !== num(this.d.price)) return '';
    return this.translate.instant('influence.adCard.feeUah', { v: numOnly(a.feeBase), base: a.base });
  }

  /** The pult's "now … still growing": the latest snapshot while the fact
   *  is still ahead. */
  protected liveHint(): string {
    const v = this.ad()?.liveViews;
    return v && !num(this.d.views) ? this.translate.instant('influence.adCard.liveViews', { v: fmtN(v), evalDays: this.settings()?.evalDays }) : '';
  }

  protected pageDefault(): string {
    const c = this.d.country;
    return c === 'UA' ? 'influence.adCard.pageDefMain' : c ? 'influence.adCard.pageDefWorld' : 'influence.adCard.pagePick';
  }

  protected pubText(): string {
    const a = this.ad();
    if (!a?.publishedAt) return '—';
    const by = this.translate.instant(a.pubManual ? 'influence.adCard.byHand' : 'influence.adCard.byClaude');
    return `${this.dmy(a.publishedAt)} · ${by}`;
  }

  protected editPub(): void {
    this.pubEditing.set(true);
    setTimeout(() => document.querySelector<HTMLInputElement>('.inf-pubwrap input[type="date"]')?.focus());
  }

  protected lateText(): string {
    const a = this.ad();
    if (!a?.lateDays) return '';
    return this.translate.instant('influence.adCard.late', {
      from: a.planFromEff ? this.translate.instant('influence.adCard.lateFrom', { d: this.dmy(a.planFromEff) }) : '',
      to: this.dmy(a.planToEff ?? ''), n: a.lateDays,
    });
  }

  protected onDeal(): void {
    if (this.d.deal === 'referral' && !this.refOn()) this.refOn.set(true);
  }

  protected setRef(on: boolean): void {
    this.refOn.set(on);
    this.markDirty();
  }

  protected snapshotViews(a: Ad, day: number): string {
    const snap = a.snaps?.find(row => row.day === day);
    return snap?.hasViews ? fmtN(snap.views ?? 0) : '—';
  }

  protected trackText(t: NonNullable<Ad['track']>): string {
    if (t.state === 'evaluated') {
      return this.translate.instant('influence.adCard.verdict.' + (this.ad()?.verdict || 'no_goal'));
    }
    const kind = t.state === 'not_ad' ? kindLabelKey(this.ad()?.kind) : '';
    if (kind) return this.translate.instant(kind);
    return this.translate.instant('influence.adCard.track.' + t.state, {
      d: t.day ?? 0, of: t.of, n: t.late ?? 0, from: t.from ? this.ds(t.from) : '',
    });
  }

  protected trackSub(t: NonNullable<Ad['track']>): string {
    const key = 'influence.adCard.trackSub.' + t.state;
    const text = this.translate.instant(key, { d: t.day ?? 0, from: t.from ? this.ds(t.from) : '' });
    return text === key ? '' : text;
  }

  protected verdictTone(v: string): string {
    return v === 'effective' ? 'ok' : v === 'on_the_edge' ? 'warn' : v === 'expensive' ? 'bad' : 'none';
  }

  protected stampText(): string {
    const a = this.ad();
    if (!a?.updatedAt) return '';
    const at = new Date(a.updatedAt);
    const p = (n: number) => String(n).padStart(2, '0');
    const when = `${p(at.getDate())}.${p(at.getMonth() + 1)}.${at.getFullYear()} ${p(at.getHours())}:${p(at.getMinutes())}`;
    return this.translate.instant('influence.adCard.changed', { at: when }) + (a.updatedBy ? ' · ' + a.updatedBy : '');
  }

  protected dmy(iso: string): string {
    return iso && iso.length >= 10 ? `${iso.slice(8, 10)}.${iso.slice(5, 7)}.${iso.slice(0, 4)}` : '—';
  }

  private ds(iso: string): string {
    return iso && iso.length >= 10 ? `${iso.slice(8, 10)}.${iso.slice(5, 7)}` : '';
  }

  private markDirty(): void {
    // The drawer counts a change on any input event inside it; a switch is a
    // button, so it says so itself.
    document.querySelector('op-inf-drawer aside')?.dispatchEvent(new Event('input', { bubbles: true }));
  }

  /** Checks what the pult checks and hands the typed fields to the owner;
   *  the drawer's foot calls it. */
  submit(): void {
    this.msg.set('');
    const d = this.d;
    const b = this.picked();
    if (!parseHandle(d.blogger)) return this.fail('influence.adCard.err.pickBlogger', {}, true);
    if (!b) return this.fail('influence.adCard.err.noBlogger', { h: parseHandle(d.blogger) }, true);
    const a = this.ad();
    let from = d.planFrom, to = d.planTo;
    if (from && to && from > to) [from, to] = [to, from];
    const url = d.url.trim();
    if (url && url !== (a?.postUrl ?? '') && !d.pub) {
      this.pubEditing.set(true);
      return this.fail('influence.adCard.err.pubNeeded', {});
    }
    const reactions = d.likes !== '' || d.comments !== '';
    const snapReact = d.snapLikes !== '' || d.snapComments !== '';
    this.changed.emit({
      bloggerId: b.id,
      // An open ad's month is the server's to move (the pult's moveTo):
      // to the month it came out in, or the one its plan was moved into.
      month: a ? '' : (to || from).slice(0, 7),
      stage: d.stage,
      planFrom: from,
      plannedDate: to,
      publishedAt: d.pub,
      postUrl: url,
      brandPage: d.page,
      country: d.country,
      kind: d.kind,
      deal: d.deal,
      price: num(d.price) ?? 0,
      currency: d.currency,
      expectedViews: num(d.exp) ?? 0,
      promo: d.promo,
      promoResult: d.promoRes,
      promoSales: num(d.sales) ?? 0,
      note: d.notes,
      refOn: this.refOn(),
      promoProfit: num(d.refProfit) ?? 0,
      refFrom: d.refFrom,
      refTo: d.refTo,
      refMin: num(d.refMin) ?? 0,
      refPaidAt: d.refPaid,
      materials: d.materials,
      ttn: d.ttn,
      shareContent: d.share,
      views: num(d.views) ?? 0,
      likes: reactions ? num(d.likes) ?? 0 : undefined,
      comments: reactions ? num(d.comments) ?? 0 : undefined,
      erSnap: {
        at: d.snapAt, views: num(d.snapViews) ?? 0,
        likes: snapReact ? num(d.snapLikes) ?? 0 : undefined,
        comments: snapReact ? num(d.snapComments) ?? 0 : undefined,
      },
    });
  }

  /** The server's refusal, in the card's message line. */
  showError(code: string | undefined): void {
    const key = code ? 'influence.ads.errors.' + code : 'common.error';
    const text = this.translate.instant(key);
    this.msg.set(text === key ? this.translate.instant('common.error') : text);
    if (code === 'published_required') this.pubEditing.set(true);
    this.cdr.markForCheck();
  }

  private fail(key: string, params: Record<string, unknown>, blogger = false): void {
    this.msg.set(this.translate.instant(key, params));
    this.missBlogger.set(blogger);
    this.cdr.markForCheck();
  }
}

function emptyDraft(): Draft {
  return {
    blogger: '', planFrom: '', planTo: '', stage: 'planned', pub: '', url: '', page: '', kind: 'ad', country: '', deal: '',
    price: '', currency: '', exp: '', promo: '', promoRes: '', sales: '', notes: '',
    refProfit: '', refFrom: '', refTo: '', refMin: '', refPaid: '', materials: '', ttn: '', share: 'no',
    views: '', likes: '', comments: '', snapAt: '', snapViews: '', snapLikes: '', snapComments: '',
  };
}

function draftOf(a: Ad): Draft {
  const f = a.fact, s = a.erSnap;
  const counted = !!f && (!!f.reactions || (f.likes ?? 0) + (f.comments ?? 0) > 0);
  const cur = a.currency || 'UAH';
  const price = a.price || (cur === 'UAH' ? a.fee : 0);
  return {
    blogger: a.bloggerHandle ? '@' + a.bloggerHandle : '',
    planFrom: day(a.planFromEff ?? a.planFrom),
    planTo: day(a.planToEff ?? a.plannedDate),
    stage: a.stage,
    pub: day(a.publishedAt),
    url: a.postUrl ?? '',
    page: a.brandPage ?? '',
    kind: a.kind || 'ad',
    country: a.country ?? '',
    deal: a.deal ?? '',
    price: price ? fmtIn(price) : '',
    currency: cur,
    exp: a.expectedViews ? fmtIn(a.expectedViews) : '',
    promo: a.promo ?? '',
    promoRes: a.promoResult ?? '',
    sales: a.promoSales ? fmtIn(a.promoSales) : '',
    notes: a.note ?? '',
    refProfit: a.promoProfit ? fmtIn(a.promoProfit) : '',
    refFrom: day(a.refFrom),
    refTo: day(a.refTo),
    refMin: a.refMin ? fmtIn(a.refMin) : '',
    refPaid: day(a.refPaidAt),
    materials: a.materials ?? '',
    ttn: a.ttn ?? '',
    share: a.shareContent || 'no',
    views: f?.views ? fmtIn(f.views) : '',
    likes: counted ? String(f?.likes ?? 0) : '',
    comments: counted ? String(f?.comments ?? 0) : '',
    snapAt: day(s?.at),
    snapViews: s?.views ? fmtIn(s.views) : '',
    snapLikes: s?.reactions ? String(s.likes ?? 0) : '',
    snapComments: s?.reactions ? String(s.comments ?? 0) : '',
  };
}

const NF_IN = new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 2 });

/** A number as the pult puts it in a field: «1 170». */
function fmtIn(v: number): string {
  return NF_IN.format(v);
}

function day(v?: string): string {
  return v ? v.slice(0, 10) : '';
}

/** A number as typed: «1 170», «8,5»; empty is absent. */
export function num(v: unknown): number | undefined {
  if (v == null) return undefined;
  const s = String(v).replace(/[\s  ]/g, '').replace(',', '.');
  if (s === '') return undefined;
  const n = Number(s);
  return Number.isFinite(n) ? n : undefined;
}

/** «@nick», a profile link or a bare nick → the nick, as the pult's parseHandle. */
export function parseHandle(v: string): string {
  let s = (v || '').trim().toLowerCase();
  s = s.replace(/^https?:\/\//, '').replace(/^www\./, '').replace(/^instagram\.com\//, '').replace(/^@/, '');
  const cut = s.search(/[/?]/);
  return cut >= 0 ? s.slice(0, cut) : s;
}
