import { ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent, InputComponent, ToastService } from '../../../ui';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import {
  Country, INFLUENCE_CURRENCIES, InfluenceDirectoryStore, Plan, PlanRow,
} from '../../state/influence.store';
import { CountryCardComponent } from './country-card.component';
import { InfluenceDrawerComponent } from './drawer.component';
import { countryName } from './ad-table';
import { monthOptions } from './month-options';
import { InfluenceHeadComponent } from './head.component';

/**
 * Marketing · countries and the month's plan. The two are one screen because
 * a plan row *is* a country's goal for that month: splitting them would mean
 * typing the same list of markets twice.
 *
 * The country's own fields (start of work, partners, representative) are few
 * and are edited in place; adding a market is one field, its ISO-2 code.
 */
@Component({
  selector: 'op-influence-countries',
  standalone: true,
  imports: [
    FormsModule, TranslateModule,
    ButtonComponent, InputComponent, SelectComponent, InfluenceHeadComponent, CountryCardComponent, RouterLink, InfluenceDrawerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="co">
      <div class="inf-filters">
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.countries.month' | translate }}</span>
          <ds-select class="co__month" [options]="monthOptions()"
                     [ariaLabel]="'influence.countries.month' | translate"
                     [ngModel]="month()" (ngModelChange)="setMonth($event)" />
        </div>
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.countries.currency' | translate }}</span>
          <ds-select class="co__cur" [options]="currencyOptions()" [clearable]="true"
                     [placeholder]="'influence.countries.currency' | translate"
                     [(ngModel)]="planCurrency" />
        </div>
        <span class="inf-grow"></span>
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.countries.codeLabel' | translate }}</span>
          <ds-input class="co__new" [ngModel]="newCode()" (ngModelChange)="newCode.set($event)"
                    [placeholder]="'influence.countries.addPlaceholder' | translate"
                    [ariaLabel]="'influence.countries.add' | translate" />
        </div>
        <ds-button size="sm" variant="secondary" (click)="add()">{{ 'influence.countries.add' | translate }}</ds-button>
        <ds-button size="sm" variant="primary" (click)="savePlan()">{{ 'influence.countries.savePlan' | translate }}</ds-button>
      </div>

      <section class="inf-band">
        <op-inf-head icon="flag" label="influence.countries.blockTitle"
                     [labelArgs]="{ n: rows().length }" sub="influence.countries.sub" />
      @if (rows().length === 0) {
        <div class="inf-empty">
          <h2>{{ 'influence.countries.emptyTitle' | translate }}</h2>
          <p>{{ 'influence.countries.empty' | translate }}</p>
        </div>
      } @else {
          <div class="inf-wrap">
          <table class="inf-tbl">
            <thead>
              <tr>
                <th>{{ 'influence.countries.field.code' | translate }}</th>
                <th class="inf-num">{{ 'influence.countries.field.bloggers' | translate }}</th>
                <th>{{ 'influence.countries.field.startAt' | translate }}</th>
                <th>{{ 'influence.countries.field.partnersNotifiedAt' | translate }}</th>
                <th>{{ 'influence.countries.field.partnerUrl' | translate }}</th>
                <th class="inf-num">{{ 'influence.countries.field.reach' | translate }}</th>
                <th class="inf-num">{{ 'influence.countries.field.budget' | translate }}</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              @for (c of rows(); track c.code) {
                <tr>
                  <td><button type="button" class="inf-btn inf-btn--ghost co__code" [title]="'influence.countryCard.open' | translate" (click)="open.set(c.code)">{{ c.code }}</button></td>
                  <td class="inf-num">{{ c.bloggers || 0 }}</td>
                  <td><ds-input type="date" size="sm" [(ngModel)]="c.startAt" [ariaLabel]="'influence.countries.field.startAt' | translate" /></td>
                  <td><ds-input type="date" size="sm" [(ngModel)]="c.partnersNotifiedAt" [ariaLabel]="'influence.countries.field.partnersNotifiedAt' | translate" /></td>
                  <td><ds-input size="sm" [(ngModel)]="c.partnerUrl" [ariaLabel]="'influence.countries.field.partnerUrl' | translate" /></td>
                  <td class="inf-num">
                    <ds-input type="number" size="sm" [ngModel]="row(c.code).reach"
                              (ngModelChange)="setRow(c.code, 'reach', $event)"
                              [ariaLabel]="'influence.countries.field.reach' | translate" />
                  </td>
                  <td class="inf-num">
                    <ds-input type="number" size="sm" [ngModel]="row(c.code).budget"
                              (ngModelChange)="setRow(c.code, 'budget', $event)"
                              [ariaLabel]="'influence.countries.field.budget' | translate" />
                  </td>
                  <td>
                    <ds-button variant="ghost" size="sm" (click)="saveCountry(c)">{{ 'common.save' | translate }}</ds-button>
                  </td>
                </tr>
              }
            </tbody>
          </table>
          </div>
      }
      </section>
      @if (open(); as code) {
        <op-inf-drawer [heading]="cname(code) + ' · ' + code" (closed)="open.set('')" (save)="card.save()">
          <op-country-card #card [country]="code" (saved)="onCardSaved($event)" />
          <ng-container drawerFoot>
            <button type="button" class="inf-btn inf-btn--solid" [disabled]="card.saving()" (click)="card.save()">{{ 'common.save' | translate }}</button>
            <button type="button" class="inf-btn inf-btn--acc" [title]="'influence.drawer.newWindow' | translate" (click)="card.newBlogger()">{{ 'influence.bloggers.add' | translate }}</button>
            <a class="inf-btn inf-btn--ghost" routerLink="/influence/bloggers" [queryParams]="{ country: code }">{{ 'influence.countryCard.allBloggers' | translate }}</a>
          </ng-container>
        </op-inf-drawer>
      }
    </div>
  `,
  styles: [`
    .co { display: flex; flex-direction: column; gap: 20px; }
    .co__month { width: 10rem; }
    .co__cur { width: 8rem; }
    .co__new { width: 7rem; }
    .co__code { font-weight: 700; color: var(--text-primary); }
  `]
})
export class InfluenceCountriesComponent implements OnInit {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  // plan is a plain object that ngModel writes into; an OnPush view needs
  // telling when a fetch replaced it.
  private readonly cdr = inject(ChangeDetectorRef);

  protected readonly rows = signal<Country[]>([]);
  protected readonly open = signal('');
  protected readonly cname = countryName;
  protected readonly month = signal(thisMonth());
  protected readonly newCode = signal('');
  protected plan: Plan = { month: thisMonth(), rows: {} };
  protected planCurrency = '';

  protected readonly currencyOptions: () => DsSelectOption[] = () =>
    INFLUENCE_CURRENCIES.map((c) => ({ value: c, label: c }));

  /** The period list is ours, not the browser's — see month-options.ts. */
  private readonly lang = signal(this.translate.currentLang || 'uk');
  protected readonly monthOptions = computed(() => monthOptions(this.lang(), this.month()));

  ngOnInit(): void {
    this.translate.onLangChange
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe(({ lang }) => this.lang.set(lang));
    this.loadCountries();
    this.loadPlan();
  }

  protected row(code: string): PlanRow {
    return this.plan.rows?.[code] ?? {};
  }

  protected setRow(code: string, field: 'reach' | 'budget', value: number): void {
    this.plan.rows = { ...(this.plan.rows ?? {}), [code]: { ...this.row(code), [field]: value } };
  }

  protected setMonth(m: string): void {
    this.month.set(m);
    this.loadPlan();
  }

  protected add(): void {
    const code = this.newCode().trim().toUpperCase();
    if (!/^[A-Z]{2}$/.test(code)) {
      this.toast.danger(this.translate.instant('influence.countries.errors.invalid_country'));
      return;
    }
    this.store.saveCountry(code, { focus: true }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.newCode.set(''); this.loadCountries(); },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  protected saveCountry(c: Country): void {
    this.store.saveCountry(c.code, {
      startAt: c.startAt, partnersNotifiedAt: c.partnersNotifiedAt,
      partnerUrl: c.partnerUrl, notes: c.notes, focus: c.focus,
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.toast.success(this.translate.instant('influence.countries.saved')),
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  /** Only this row changes: the others may hold edits not saved yet. */
  protected onCardSaved(c: Country): void {
    this.rows.update((rows) => rows.map((r) => r.code === c.code
      ? { ...c, bloggers: r.bloggers, startAt: day(c.startAt), partnersNotifiedAt: day(c.partnersNotifiedAt) } : r));
    this.open.set('');
  }

  protected savePlan(): void {
    this.store.savePlan(this.month(), {
      currency: this.planCurrency, rows: this.plan.rows, goals: this.plan.goals,
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (p) => { this.plan = p; this.toast.success(this.translate.instant('influence.countries.planSaved')); },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  private loadCountries(): void {
    this.store.listCountries().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (rows) => this.rows.set(rows.map((c) => ({ ...c, startAt: day(c.startAt), partnersNotifiedAt: day(c.partnersNotifiedAt) }))),
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  private loadPlan(): void {
    this.store.getPlan(this.month()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (p) => { this.plan = { ...p, rows: p.rows ?? {} }; this.planCurrency = p.currency ?? ''; this.cdr.markForCheck(); },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }
}

/** The current month as YYYY-MM, which is what a plan is keyed by. */
function thisMonth(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
}

/** A date input takes YYYY-MM-DD; the API answers with a full timestamp. */
function day(v?: string): string | undefined {
  return v ? v.slice(0, 10) : v;
}
