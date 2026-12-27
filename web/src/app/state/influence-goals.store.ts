import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';

import { ApiService } from '../core/api.service';

/** One country's sum for several months; the server divides it into them. */
export interface PeriodBudget {
  id: string;
  country: string;
  months: string[];
  total: number;
  currency: string;
  cpv?: number;
  views?: number;
  note?: string;
  /** Computed by the server, unrounded: the plans hold the rounded ones. */
  perMonth: number;
  goalCpv?: number;
  monthViews?: number;
  updatedAt?: string;
}

/** What the «Бюджет на період» form sends. */
export interface PeriodBudgetReq {
  country: string;
  from: string;
  to: string;
  total: number;
  cpv?: number;
  views?: number;
  note?: string;
}

/** The team's comment on a country's month. */
export interface CountryNote {
  month: string;
  country: string;
  text: string;
  updatedAt?: string;
  updatedBy?: string;
}

/** What stands beside the goals: the period budgets and the comments. */
@Injectable({ providedIn: 'root' })
export class InfluenceGoalsStore {
  private readonly api = inject(ApiService);

  private readonly _budgets = signal<readonly PeriodBudget[]>([]);
  readonly budgets = this._budgets.asReadonly();
  private readonly _notes = signal<readonly CountryNote[]>([]);
  /** The comments of the period last loaded. */
  readonly notes = this._notes.asReadonly();
  /** Months are clicked faster than the server answers: only the latest
   *  request may fill the list. */
  private seq = 0;

  loadBudgets(): Observable<{ quarters: PeriodBudget[] }> {
    return this.api.get<{ quarters: PeriodBudget[] }>('/influence/quarters')
      .pipe(tap((r) => this._budgets.set(r?.quarters ?? [])));
  }

  saveBudget(body: PeriodBudgetReq): Observable<PeriodBudget> {
    return this.api.post<PeriodBudget>('/influence/quarters', body).pipe(
      tap((q) => this._budgets.update((list) =>
        [...list.filter((x) => x.id !== q.id), q].sort((a, b) => (a.id < b.id ? -1 : 1)))),
    );
  }

  /** A month's comments, or a year's. */
  loadNotes(period: string): Observable<{ notes: CountryNote[] }> {
    const seq = ++this.seq;
    this._notes.set([]);
    return this.api.get<{ notes: CountryNote[] }>('/influence/country-notes', { month: period })
      .pipe(tap((r) => { if (seq === this.seq) this._notes.set(r?.notes ?? []); }));
  }

  saveNote(month: string, country: string, text: string): Observable<CountryNote> {
    const path = `/influence/country-notes/${encodeURIComponent(month)}/${encodeURIComponent(country)}`;
    return this.api.put<CountryNote>(path, { text }).pipe(
      tap((n) => this._notes.update((list) =>
        [...list.filter((x) => x.month !== n.month || x.country !== n.country), n])),
    );
  }
}
