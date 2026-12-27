import { ChangeDetectionStrategy, ChangeDetectorRef, Component, OnInit, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { AppConfigService } from '../../core/app-config.service';
import { ToastService } from '../../../ui';
import { AdPackageReq, Blogger } from '../../state/influence.store';
import { num } from './ad-card.component';
import { countryName, fmtN, pluralUk } from './ad-table';

/** What the form hands its owner: a new ad and its package. */
export type PlanAddRequest = AdPackageReq & {
  bloggerId: string;
  price?: number;
  currency?: string;
  month: string;
  planFrom: string;
  plannedDate: string;
  brandPage: string;
  expectedViews?: number;
};

/**
 * Marketing · the pult's «+ add to plan» form (openPlanPicker → pick): how
 * many ads, the price of them all, the views expected of one, the window and
 * the page. «At least one» is the default; «exactly N» makes N rows. The
 * price is divided on the server — the form only sends what was typed.
 *
 * The pult picks the blogger in a list in this drawer; the module picks them
 * in the list beside the button (INFLUENCE_PULT_DESIGN.md § 7, item 7).
 */
@Component({
  selector: 'op-plan-add',
  imports: [FormsModule, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (blogger(); as b) {
      <div class="pa__who">
        @if (b.country) { <span class="pa__cc">{{ b.country }}</span> }
        <b>&#64;{{ b.handle }}</b>
        @if (b.name) { <span class="inf-muted">{{ b.name }}</span> }
      </div>
    }
    <div class="pa__form">
      <span class="pa__pl">{{ 'influence.who.form.count' | translate }}</span>
      <div class="inf-opts inf-opts--mini pa__cnt">
        <button type="button" class="inf-opt" [class.inf-opt--on]="count() === 0"
                [title]="'influence.who.form.minOneHint' | translate" (click)="count.set(0)">
          {{ 'influence.who.form.minOne' | translate }}
        </button>
        <select class="pa__in pa__sel" [title]="'influence.who.form.exactlyHint' | translate"
                [ngModel]="count() || ''" (ngModelChange)="count.set(+$event || 0)">
          <option value="">{{ 'influence.who.form.exactly' | translate }}</option>
          @for (n of counts; track n) {
            <option [value]="n">{{ n }} {{ 'influence.who.rek.' + plural(n) | translate }}</option>
          }
        </select>
      </div>

      <span class="pa__pl">{{ 'influence.who.form.price' | translate: { base: base() } }}</span>
      <input #sum class="pa__in" inputmode="decimal" [(ngModel)]="price"
             [placeholder]="pricePh()" [attr.aria-label]="'influence.who.form.price' | translate: { base: base() }" />

      <span class="pa__pl">{{ 'influence.who.form.expected' | translate }}</span>
      <input class="pa__in" inputmode="numeric" [(ngModel)]="expected"
             [placeholder]="expectedPh()" [attr.aria-label]="'influence.who.form.expected' | translate" />

      <span class="pa__pl">{{ 'influence.who.form.window' | translate }}</span>
      <div class="pa__dates">
        <input class="pa__in pa__date" type="date" [(ngModel)]="from" [attr.aria-label]="'influence.who.form.window' | translate" />
        <span class="inf-muted">—</span>
        <input class="pa__in pa__date" type="date" [(ngModel)]="to" [attr.aria-label]="'influence.who.form.window' | translate" />
      </div>

      <span class="pa__pl">{{ 'influence.who.form.page' | translate }}</span>
      <div class="inf-opts inf-opts--mini pa__page" [class.pa__need]="needPage()">
        <button type="button" class="inf-opt" [class.inf-opt--on]="page() === pages().main"
                (click)="pickPage(pages().main)">{{ 'influence.who.form.pageMain' | translate: pages() }}</button>
        <button type="button" class="inf-opt" [class.inf-opt--on]="page() === pages().world"
                (click)="pickPage(pages().world)">{{ 'influence.who.form.pageWorld' | translate: pages() }}</button>
      </div>
    </div>
  `,
  styles: [`
    .pa__who { display: flex; gap: 8px; align-items: center; margin-bottom: 12px; }
    .pa__cc {
      display: inline-block; min-width: 26px; padding: 0 5px; border-radius: 6px;
      font-size: 10px; font-weight: 700; line-height: 1.7; letter-spacing: 0.06em; text-align: center;
      background: #EDEDED; color: var(--text-secondary); box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
    /* The pult's .pform: a label on the left at 170px, the field beside it. */
    .pa__form { display: grid; grid-template-columns: 170px minmax(0, 1fr); gap: 8px 14px; align-items: center; }
    .pa__pl {
      font: 800 11px var(--font-sans); text-transform: uppercase; letter-spacing: 0.03em; color: var(--text-secondary);
    }
    .pa__in {
      width: 180px; min-width: 0; padding: 8px 10px; border-radius: 12px;
      border: 1px solid rgba(0, 0, 0, 0.2); background: #F6F6F6; color: #000000;
      font: 300 13px/18px var(--font-sans); letter-spacing: 0;
    }
    .pa__cnt, .pa__page { flex-wrap: nowrap; align-items: center; gap: 8px; }
    .pa__sel { width: 160px; flex: 0 0 auto; }
    .pa__dates { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
    .pa__date { width: 150px; }
    .pa__need { outline: 2px solid #A71F1F; outline-offset: 3px; border-radius: 12px; }
  `],
})
export class PlanAddComponent implements OnInit {
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly cdr = inject(ChangeDetectorRef);
  protected readonly pages = inject(AppConfigService).brandPages;

  readonly blogger = input.required<Blogger>();
  readonly base = input<string>();
  readonly month = input.required<string>();
  readonly done = output<PlanAddRequest>();

  protected readonly counts = [2, 3, 4, 5, 6, 7, 8, 9, 10];
  /** 0 is «at least one», 2–10 «exactly». */
  protected readonly count = signal(0);
  /** Empty until picked: the manager picks it (decision of 26.10.2026). */
  protected readonly page = signal<string>('');
  protected readonly needPage = signal(false);
  protected price = '';
  protected expected = '';
  protected from = '';
  protected to = '';

  ngOnInit(): void {
    // The window is the month planned in, its first day to its last.
    const m = this.month();
    const last = new Date(+m.slice(0, 4), +m.slice(5, 7), 0).getDate();
    this.from = `${m}-01`;
    this.to = `${m}-${String(last).padStart(2, '0')}`;
    setTimeout(() => document.querySelector<HTMLInputElement>('op-plan-add input')?.focus(), 30);
  }

  protected plural(n: number): string { return pluralUk(n); }

  protected pricePh(): string {
    const b = this.blogger();
    const p = !b.currency || b.currency === this.base() ? b.priceReels : undefined;
    return p ? this.translate.instant('influence.who.form.eg', { v: fmtN(Math.round(p)) })
      : this.translate.instant('influence.who.form.pricePh');
  }

  protected expectedPh(): string {
    const b = this.blogger();
    const v = b.claudeViews?.avg || b.avgViews;
    return v ? this.translate.instant('influence.who.form.eg', { v: fmtN(Math.round(v)) })
      : this.translate.instant('influence.who.form.expectedPh');
  }

  protected pickPage(p: string): void {
    this.page.set(p);
    this.needPage.set(false);
  }

  /** The drawer's «Done»: checks the page, as the pult does, and hands
   *  the form over. */
  submit(): void {
    if (!this.page()) {
      this.needPage.set(true);
      this.cdr.markForCheck();
      this.toast.danger(this.translate.instant('influence.who.form.pickPage', this.pages()));
      return;
    }
    let from = this.from || `${this.month()}-01`, to = this.to || from;
    if (from > to) [from, to] = [to, from];
    const n = this.count();
    const b = this.blogger();
    const total = num(this.price);
    // Left empty, the pult takes the blogger's own: the price of a reel (as
    // the price of each ad, in the card's currency) and the average views.
    const views = b.claudeViews?.avg || b.avgViews;
    const expected = num(this.expected) ?? (views ? Math.round(views) : undefined);
    this.done.emit({
      bloggerId: b.id, month: this.month(), planFrom: from, plannedDate: to,
      brandPage: this.page(), count: n || 1, minOne: n === 0,
      ...(total != null ? { packageTotal: total, currency: this.base() }
        : b.priceReels ? { price: b.priceReels, currency: b.currency || this.base() } : {}),
      ...(expected != null ? { expectedViews: expected } : {}),
    });
  }

  /** The drawer's title names the country and the month. */
  static title(t: TranslateService, country: string, month: string): string {
    return t.instant('influence.who.form.title', {
      country: country ? countryName(country) : t.instant('influence.who.form.allCountries'), month,
    });
  }
}
