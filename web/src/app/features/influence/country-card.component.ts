import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, inject, input, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { finalize } from 'rxjs';

import { ToastService } from '../../../ui';
import { Country, CountryBlogger, CountryCard, InfluenceDirectoryStore } from '../../state/influence.store';
import { fmtN, numOnly } from './ad-table';
import { CountryPartnersComponent } from './country-partners.component';

type CountryForm = Required<Pick<Country, 'startAt' | 'partnersNotifiedAt' | 'partnerUrl' | 'notes'>>;

/**
 * Marketing · a country's card, the pult's openCountry: the two counts, the
 * market's bloggers, the start of work, then its partners and the market
 * analysis. Partners save themselves; the form saves by the drawer's button.
 */
@Component({
  selector: 'op-country-card',
  imports: [FormsModule, TranslateModule, CountryPartnersComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (card(); as c) {
      <div class="inf-kpis cc__kpis">
        <div class="inf-kpi"><div class="k">{{ key + 'inBase' | translate }}</div><div class="v">{{ c.bloggers.length }}</div></div>
        <div class="inf-kpi"><div class="k">{{ key + 'worked' | translate }}</div><div class="v">{{ c.worked }}</div></div>
      </div>

      <h3>{{ key + 'bloggers' | translate }} · {{ c.bloggers.length }}</h3>
      @if (c.bloggers.length) {
        <div class="inf-wrap cc__list">
          <table class="inf-tbl">
            <thead><tr>
              <th>{{ key + 'blogger' | translate }}</th><th>{{ key + 'status' | translate }}</th>
              <th class="inf-num">{{ key + 'followers' | translate }}</th><th class="inf-num">{{ key + 'views' | translate }}</th>
              <th class="inf-num">{{ key + 'price' | translate }}</th><th class="inf-num">{{ key + 'ads' | translate }}</th>
            </tr></thead>
            <tbody>
              @for (b of c.bloggers; track b.id) {
                <tr class="inf-click" [title]="'influence.drawer.newWindow' | translate" (click)="openBlogger(b)">
                  <td><a class="cc__handle" [href]="'https://www.instagram.com/' + b.handle + '/'" target="_blank" rel="noopener"
                         (click)="$event.stopPropagation()">&#64;{{ b.handle }}</a></td>
                  <td><span class="inf-pill" [class.inf-pill--ok]="b.status === 'active'" [class.inf-pill--warn]="b.status === 'talks'"
                            [class.inf-pill--bad]="b.status === 'stop'">{{ statusKey(b) | translate }}</span></td>
                  <td class="inf-num">{{ n0(b.followers) }}</td>
                  <td class="inf-num">{{ views(b.avgViews || b.claudeAvg) }}@if (b.claudeAvg) { <div class="inf-tiny">Claude {{ views(b.claudeAvg) }}</div> }</td>
                  <td class="inf-num">
                    @if (b.price; as p) {
                      <span [title]="key + (p.source === 'ad' ? 'priceFromAd' : 'priceManual') | translate: { date: dmy(p.at) }">{{ price(p.value) }} {{ p.currency }}</span>
                      @if (b.barter) { <span class="inf-tiny cc__line">{{ key + 'barter' | translate }}</span> }
                    } @else {
                      <span class="inf-na" [title]="b.barter ? (key + 'barterNoPrice' | translate) : ''">—</span>
                    }
                  </td>
                  <td class="inf-num" [class.inf-na]="!b.ads">{{ b.ads }}</td>
                </tr>
              }
            </tbody>
          </table>
        </div>
      } @else {
        <p class="inf-tiny">{{ key + 'noBloggers' | translate }}</p>
      }

      <div class="inf-form cc__form">
        <h3 class="inf-w2">{{ key + 'start' | translate }}</h3>
        @if (!form.startAt) { <p class="inf-w2 cc__warn">{{ key + 'startMissing' | translate }}</p> }
        <label [class.inf-miss]="!form.startAt">
          <span>{{ key + 'startAt' | translate }} *</span>
          <input type="date" name="startAt" [(ngModel)]="form.startAt" />
          <span class="inf-hint">{{ key + 'startHint' | translate }}</span>
        </label>
        <label>
          <span>{{ key + 'notifiedAt' | translate }}</span>
          <input type="date" name="notifiedAt" [(ngModel)]="form.partnersNotifiedAt" />
          <span class="inf-hint">{{ key + 'notifiedHint' | translate }}</span>
        </label>
        <label>
          <span>{{ key + 'partnerUrl' | translate }}</span>
          <input name="partnerUrl" [placeholder]="key + 'partnerUrlPh' | translate" [(ngModel)]="form.partnerUrl" />
        </label>
        <label class="inf-w2">
          <span>{{ key + 'notes' | translate }}</span>
          <textarea name="notes" [(ngModel)]="form.notes"></textarea>
        </label>
      </div>

      <op-country-partners [country]="country()" />

      <h3>{{ key + 'analysis' | translate }}</h3>
      <p class="inf-tiny">{{ key + 'analysisEmpty' | translate }}</p>
    } @else if (failed()) {
      <button type="button" class="inf-btn" (click)="load()">{{ 'common.retry' | translate }}</button>
    } @else { <span class="inf-tiny">{{ 'common.loading' | translate }}</span> }
  `,
  styles: [`
    h3 { margin: 14px 0 8px; border-top: 1px solid var(--border-subtle); padding-top: 12px;
         font-size: 11px; letter-spacing: .08em; text-transform: uppercase; }
    .cc__kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .cc__list { max-height: 360px; overflow: auto; }
    .cc__handle { color: inherit; font-weight: 700; }
    .cc__line { display: block; }
    .cc__form { margin-top: 14px; }
    .cc__form h3 { margin-bottom: 0; }
    .cc__warn { margin: 0; color: #A71F1F; font-weight: 800; }
  `],
})
export class CountryCardComponent implements OnInit {
  readonly country = input.required<string>();
  /** The country as stored after a save. */
  readonly saved = output<Country>();

  protected readonly key = 'influence.countryCard.';
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly card = signal<CountryCard | null>(null);
  protected readonly failed = signal(false);
  readonly saving = signal(false);
  protected form: CountryForm = { startAt: '', partnersNotifiedAt: '', partnerUrl: '', notes: '' };
  protected readonly n0 = (v?: number) => fmtN(v || null);
  protected readonly price = numOnly;

  ngOnInit(): void { this.load(); }

  protected load(): void {
    this.failed.set(false);
    this.store.getCountryCard(this.country()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (c) => {
        this.form = {
          startAt: (c.country.startAt ?? '').slice(0, 10),
          partnersNotifiedAt: (c.country.partnersNotifiedAt ?? '').slice(0, 10),
          partnerUrl: c.country.partnerUrl ?? '',
          notes: c.country.notes ?? '',
        };
        this.card.set(c);
      },
      error: () => this.failed.set(true),
    });
  }

  /** As in the pult, a card without the start of work does not save. */
  save(): void {
    const c = this.card();
    if (!c || this.saving()) return;
    if (!this.form.startAt) {
      this.toast.danger(this.translate.instant(this.key + 'startRequired'));
      return;
    }
    this.saving.set(true);
    this.store.saveCountry(this.country(), { ...this.form, focus: c.country.focus })
      .pipe(takeUntilDestroyed(this.destroyRef), finalize(() => this.saving.set(false)))
      .subscribe({
        next: (stored) => {
          this.toast.success(this.translate.instant('influence.countries.saved'));
          this.saved.emit(stored);
        },
        error: () => this.toast.danger(this.translate.instant('common.error')),
      });
  }

  newBlogger(): void {
    window.open(`/influence/bloggers?open=new&country=${encodeURIComponent(this.country())}`, '_blank', 'noopener');
  }

  protected openBlogger(b: CountryBlogger): void {
    window.open(`/influence/bloggers?open=${encodeURIComponent(b.id)}`, '_blank', 'noopener');
  }

  protected statusKey(b: CountryBlogger): string {
    return b.status ? 'influence.bloggerCard.statuses.' + b.status : this.key + 'statusNone';
  }

  /** Views as the pult abbreviates them: thousands from ten, millions. */
  protected views(v?: number): string {
    if (!v) return fmtN(null);
    const f1 = (n: number) => new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 1 }).format(n);
    if (v >= 1e6) return f1(v / 1e6) + ' ' + this.translate.instant('influence.bloggerCard.mln');
    if (v >= 1e4) return f1(v / 1e3) + ' ' + this.translate.instant('influence.bloggerCard.thousand');
    return fmtN(v);
  }

  protected dmy(iso = ''): string {
    return iso.split('-').reverse().join('.');
  }
}
