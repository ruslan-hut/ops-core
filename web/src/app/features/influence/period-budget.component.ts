import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ToastService } from '../../../ui';
import { parsePultNum } from '../../shared/pult-num';
import { InfluenceGoalsStore, PeriodBudget } from '../../state/influence-goals.store';
import { countryName, numOnly } from './ad-table';
import { PULT_COUNTRIES, budgetsNear, fmtK, fmtMoney, periodMonths, quarterStart, shiftMonth } from './goal-extras';
import { monthLabel } from './month-options';

/**
 * Marketing · a budget for a period (the pult's openQuarter): the period
 * budgets around this month and the form that adds one. The server divides
 * the sum and writes the months; here it is only typed. The same country and
 * period typed again replaces the old one — the pult has no delete either.
 */
@Component({
  selector: 'op-period-budget',
  imports: [FormsModule, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <p class="inf-muted">{{ 'influence.period.intro' | translate }}</p>
    @if (near().length > 0) {
      <div class="inf-wrap">
        <table class="inf-tbl">
          <thead>
            <tr>
              <th>{{ 'influence.period.col.country' | translate }}</th>
              <th>{{ 'influence.period.col.period' | translate }}</th>
              <th class="inf-num">{{ 'influence.period.col.total' | translate }}</th>
              <th class="inf-num">{{ 'influence.period.col.perMonth' | translate }}</th>
              <th class="inf-num">{{ 'influence.period.col.cpv' | translate }}</th>
              <th class="inf-num">{{ 'influence.period.col.views' | translate }}</th>
            </tr>
          </thead>
          <tbody>
            @for (q of near(); track q.id) {
              <tr [title]="q.note || ''">
                <td><span class="pb__cc">{{ q.country }}</span> {{ cname(q.country) }}</td>
                <td>{{ months(q) }}</td>
                <td class="inf-num">{{ money(q.total, q.currency) }}</td>
                <td class="inf-num"><b>{{ money(q.perMonth, q.currency) }}</b></td>
                <td class="inf-num">{{ q.goalCpv ? nf2.format(q.goalCpv) : '—' }}</td>
                <td class="inf-num">{{ q.monthViews ? k(q.monthViews) : '—' }}</td>
              </tr>
            }
          </tbody>
        </table>
      </div>
    } @else {
      <p class="inf-muted">{{ 'influence.period.none' | translate }}</p>
    }

    <div class="inf-form pb__form">
      <div class="pb__sect inf-w2">{{ 'influence.period.add' | translate }}</div>
      <label><span>{{ 'influence.period.field.country' | translate }}</span>
        <select [(ngModel)]="f.country">
          <option value="">{{ 'influence.period.field.pickCountry' | translate }}</option>
          @for (c of countries; track c) { <option [value]="c">{{ cname(c) }}</option> }
        </select>
      </label>
      <label><span>{{ 'influence.period.field.total' | translate }}</span>
        <input inputmode="decimal" [(ngModel)]="f.total" [placeholder]="'influence.period.field.totalPh' | translate" />
      </label>
      <label><span>{{ 'influence.period.field.from' | translate }}</span>
        <select [(ngModel)]="f.from">
          @for (m of choices(); track m) { <option [value]="m">{{ label(m) }}</option> }
        </select>
      </label>
      <label><span>{{ 'influence.period.field.to' | translate }}</span>
        <select [(ngModel)]="f.to">
          @for (m of choices(); track m) { <option [value]="m">{{ label(m) }}</option> }
        </select>
      </label>
      <label><span>{{ 'influence.period.field.cpv' | translate }}</span>
        <input inputmode="decimal" [(ngModel)]="f.cpv" [placeholder]="'influence.period.field.cpvPh' | translate" />
        <span class="inf-hint">{{ 'influence.period.field.cpvHint' | translate }}</span>
      </label>
      <label><span>{{ 'influence.period.field.views' | translate }}</span>
        <input inputmode="numeric" [(ngModel)]="f.views" />
      </label>
      <label class="inf-w2"><span>{{ 'influence.period.field.note' | translate }}</span>
        <input [(ngModel)]="f.note" [placeholder]="'influence.period.field.notePh' | translate" />
      </label>
    </div>
    @if (error()) { <div class="inf-msg inf-msg--err" role="alert">{{ error() | translate }}</div> }
  `,
  styles: [`
    .pb__form { margin-top: 14px; }
    .pb__sect { font: 800 11px var(--font-sans); letter-spacing: 0.08em; text-transform: uppercase; color: #000000; }
    .pb__cc {
      display: inline-block; min-width: 26px; padding: 0 5px; border-radius: 6px;
      font-size: 10px; font-weight: 700; line-height: 1.7; letter-spacing: 0.06em; text-align: center;
      background: #EDEDED; color: var(--text-secondary); box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
  `],
})
export class PeriodBudgetComponent implements OnInit {
  private readonly store = inject(InfluenceGoalsStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  readonly month = input.required<string>();
  /** The screen's country filter, taken as the form's first choice. */
  readonly country = input('');
  readonly saved = output<void>();

  protected readonly near = computed(() => budgetsNear(this.store.budgets(), this.month()));
  protected readonly choices = computed(() => periodMonths(this.month()));
  protected readonly countries = PULT_COUNTRIES;
  /** The form's message, an i18n key. */
  protected readonly error = signal('');
  protected f = { country: '', total: '', from: '', to: '', cpv: '', views: '', note: '' };
  private busy = false;

  protected readonly cname = countryName;
  protected readonly money = fmtMoney;
  protected readonly nf2 = new Intl.NumberFormat('uk-UA', { minimumFractionDigits: 2, maximumFractionDigits: 2 });

  ngOnInit(): void {
    this.f.country = this.country();
    this.f.from = quarterStart(this.month());
    this.f.to = shiftMonth(this.f.from, 2);
  }

  protected label(m: string): string { return monthLabel(m, this.translate.currentLang || 'uk'); }

  protected months(q: PeriodBudget): string {
    return q.months.map((m) => this.translate.instant('influence.period.ms.' + +m.slice(5))).join(', ');
  }

  protected k(v: number): string {
    return fmtK(v, {
      thousand: this.translate.instant('influence.bloggerCard.thousand'),
      mln: this.translate.instant('influence.bloggerCard.mln'),
    });
  }

  /** The drawer's button: the pult's checks, then the server's division. */
  submit(): void {
    if (this.busy) return;
    const total = parsePultNum(this.f.total);
    if (!this.f.country || !total || total <= 0) { this.error.set('influence.period.errors.need'); return; }
    if (this.f.to < this.f.from) { this.error.set('influence.period.errors.invalid_period'); return; }
    this.error.set('');
    this.busy = true;
    this.store.saveBudget({
      country: this.f.country, from: this.f.from, to: this.f.to, total,
      cpv: parsePultNum(this.f.cpv) ?? undefined, views: parsePultNum(this.f.views) ?? undefined, note: this.f.note,
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (q) => {
        this.busy = false;
        this.toast.success(this.translate.instant('influence.period.saved', {
          country: countryName(q.country), total: fmtMoney(q.total, q.currency), n: q.months.length,
          perMonth: `${numOnly(q.perMonth)} ${q.currency}`,
        }));
        this.saved.emit();
      },
      error: () => { this.busy = false; this.error.set('influence.period.errors.save'); },
    });
  }
}
