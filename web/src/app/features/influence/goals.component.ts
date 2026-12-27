import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, input, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Observable } from 'rxjs';
import { NgTemplateOutlet } from '@angular/common';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ToastService } from '../../../ui';
import { AdGoals, GoalRow, InfluenceDirectoryStore, PlanCell, PlanFormat } from '../../state/influence.store';
import { countryName, fmtN } from './ad-table';
import { PULT_COUNTRIES, fmtDT, fmtMoney } from './goal-extras';
import { GoalBudgetHintComponent, GoalNoteComponent, GoalNoteOpen } from './goal-note.component';
import { fmtCpv2, moveCountry, orderRows, parseNum, pctCell } from './goals';
import { InfluenceHeadComponent } from './head.component';
import { isSumPeriod, isQuarterPeriod } from './month-options';

const FORMATS: readonly PlanFormat[] = ['paid', 'barter', 'mixed'];

/**
 * Marketing · the pult's plan table since 15.12.2026 (spec DC57553e3a §2):
 * the plan, "planned so far" typed by hand, the fact typed or greyed from
 * the published ads, with "% done"; up / down reorder the countries and x
 * takes one out of the month. Every cell saves itself; every figure is the
 * server's. A quarter or a year only adds its months up and is read only.
 */
@Component({
  selector: 'op-influence-goals',
  imports: [NgTemplateOutlet, TranslateModule, GoalBudgetHintComponent, GoalNoteComponent, InfluenceHeadComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="inf-band">
      <op-inf-head icon="target" label="influence.goals.title" [labelArgs]="{ month: monthName() }"
                   [sub]="sumMode() ? (quarterMode() ? 'influence.goals.subQuarter' : 'influence.goals.subYear') : 'influence.goals.sub'" />
      @if (rows().length) {
        <div class="inf-wrap">
          <table class="inf-tbl gl">
            <thead>
              <tr>
                <th rowspan="2" scope="col">{{ col + 'country' | translate }}</th>
                <th colspan="4" scope="colgroup" class="gl__grp gl__b">{{ col + 'plan' | translate }}</th>
                <th colspan="5" scope="colgroup" class="gl__grp gl__b gl__s" [title]="col + 'plannedHint' | translate">{{ col + 'planned' | translate }}</th>
                <th colspan="7" scope="colgroup" class="gl__grp gl__b gl__f" [title]="col + 'factHint' | translate">{{ col + 'fact' | translate }}</th>
                <th rowspan="2" scope="col" class="gl__b" [title]="'influence.notes.colTitle' | translate">{{ 'influence.notes.col' | translate }}</th>
              </tr>
              <tr>
                <th scope="col" class="inf-num gl__b">{{ col + 'bloggers' | translate }}</th>
                <th scope="col" class="inf-num">{{ col + 'views' | translate }}</th>
                <th scope="col" class="inf-num">{{ col + 'budget' | translate: { base: planCurrency() } }}</th>
                <th scope="col" class="inf-num">{{ col + 'cpv' | translate: { base: planCurrency() } }}</th>
                <th scope="col" class="inf-num gl__b gl__s">{{ col + 'bloggers' | translate }}</th>
                <th scope="col" class="inf-num gl__s">{{ col + 'views' | translate }}</th>
                <th scope="col" class="inf-num gl__s">{{ col + 'format' | translate }}</th>
                <th scope="col" class="inf-num gl__s">{{ col + 'spend' | translate: { base: planCurrency() } }}</th>
                <th scope="col" class="inf-num gl__s">{{ col + 'cpv' | translate: { base: planCurrency() } }}</th>
                <th scope="col" class="inf-num gl__b gl__f">{{ col + 'bloggers' | translate }}</th>
                <th scope="col" class="inf-num gl__f">{{ col + 'pct' | translate }}</th>
                <th scope="col" class="inf-num gl__f">{{ col + 'views' | translate }}</th>
                <th scope="col" class="inf-num gl__f">{{ col + 'pct' | translate }}</th>
                <th scope="col" class="inf-num gl__f">{{ col + 'spent' | translate: { base: planCurrency() } }}</th>
                <th scope="col" class="inf-num gl__f">{{ col + 'cpv' | translate: { base: base() } }}</th>
                <th scope="col" class="inf-num gl__f">{{ col + 'pct' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (g of rows(); track g.country; let k = $index) {
                @let c = g.country!;
                <tr>
                  <td class="gl__country">
                    @if (confirmDel() === c) {
                      <span class="gl__conf">{{ 'influence.goals.delAsk' | translate }}
                        <button type="button" class="inf-btn gl__mini gl__yes" (click)="remove(c)">{{ 'common.yes' | translate }}</button>
                        <button type="button" class="inf-btn gl__mini" (click)="confirmDel.set('')">{{ 'common.no' | translate }}</button>
                      </span>
                    } @else {
                      <span class="gl__cc">{{ c }}</span> <b>{{ cname(c) }}</b>
                      @if (editable()) {
                        <span class="gl__act">
                          @if (!country()) {
                            <button type="button" [title]="'influence.goals.up' | translate" [disabled]="k === 0" (click)="move(c, -1)">&#9650;</button>
                            <button type="button" [title]="'influence.goals.down' | translate" [disabled]="k === rows().length - 1" (click)="move(c, 1)">&#9660;</button>
                          }
                          <button type="button" class="gl__del" [title]="'influence.goals.delTitle' | translate" (click)="confirmDel.set(c)">&times;</button>
                        </span>
                      }
                    }
                  </td>
                  <td class="inf-num gl__b" [title]="col + 'countHint' | translate">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'count', sm: true, ph: (ph + 'count' | translate) }" />
                  </td>
                  <td class="inf-num">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'reach', ph: (ph + 'views' | translate) }" />
                  </td>
                  <td class="inf-num">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'budget', ph: planCurrency() }" />
                    <op-goal-budget-hint [month]="month()" [country]="c" />
                  </td>
                  <td class="inf-num" [title]="col + 'cpvHint' | translate">{{ g.planCpv ? cpv2(g.planCpv) : '—' }}</td>

                  <td class="inf-num gl__b gl__s" [title]="(col + 'sCountHint' | translate) + (g.bloggers ? (col + 'sCountAds' | translate: { n: g.bloggers }) : '')">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'sCount', sm: true, ph: (ph + 'count' | translate) }" />
                  </td>
                  <td class="inf-num gl__s" [title]="col + 'sReachHint' | translate">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'sReach', ph: (ph + 'views' | translate) }" />
                  </td>
                  <td class="inf-num gl__s">
                    @if (editable()) {
                      <select class="gl__sel" [title]="col + 'formatHint' | translate" (change)="saveFmt(g, $any($event.target))"
                              [attr.aria-label]="cname(c) + ': ' + (col + 'format' | translate)">
                        <option value="" [selected]="!g.sFmt">—</option>
                        @for (f of formats; track f) {
                          <option [value]="f" [selected]="g.sFmt === f">{{ 'influence.goals.fmt.' + f | translate }}</option>
                        }
                      </select>
                    } @else if (g.sFmt) {
                      {{ 'influence.goals.fmt.' + g.sFmt | translate }}
                    } @else { <span class="inf-na">—</span> }
                  </td>
                  <td class="inf-num gl__s" [title]="col + 'sBudgetHint' | translate">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'sBudget', ph: planCurrency() }" />
                  </td>
                  <td class="inf-num gl__s" [title]="col + 'sCpvHint' | translate">
                    @if (g.sCpv) { {{ cpv2(g.sCpv) }} } @else { <span class="inf-na">—</span> }
                  </td>

                  <td class="inf-num gl__b gl__f" [title]="(col + 'fCountHint' | translate) + (g.outBloggers ? (col + 'fCountAds' | translate: { n: g.outBloggers }) : '')">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'fCount', sm: true, ph: g.outBloggers ? '' + g.outBloggers : (ph + 'count' | translate) }" />
                  </td>
                  <ng-container [ngTemplateOutlet]="pctT" [ngTemplateOutletContext]="{ v: g.pctBloggers, cost: false, what: 'bloggers', f: g.factBloggers, p: g.count }" />
                  <td class="inf-num gl__f" [title]="(col + 'fReachHint' | translate) + (g.outViews ? (col + 'fReachAds' | translate: { n: n0(g.outViews) }) : '')">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'fReach', ph: g.outViews ? n0(g.outViews) : (ph + 'views' | translate) }" />
                  </td>
                  <ng-container [ngTemplateOutlet]="pctT" [ngTemplateOutletContext]="{ v: g.pctViews, cost: false, what: 'views', f: g.factReach, p: g.goalViews }" />
                  <td class="inf-num gl__f" [title]="(col + 'fBudgetHint' | translate) + (g.spentBudget ? (col + 'fBudgetAds' | translate: { n: n0r(g.spentBudget) }) : '')">
                    <ng-container [ngTemplateOutlet]="cellT" [ngTemplateOutletContext]="{ g, f: 'fBudget', ph: g.spentBudget ? n0r(g.spentBudget) : planCurrency() }" />
                  </td>
                  <td class="inf-num gl__f" [title]="g.factCpvRow ? (col + 'fCpvHint' | translate: { spent: n0r(g.factSpent), base: base(), views: n0(g.factReach) }) : (col + 'fCpvNone' | translate)">
                    @if (g.factCpvRow) { {{ cpv2(g.factCpvRow) }} } @else { <span class="inf-na">—</span> }
                    <div class="inf-tiny">{{ col + 'auto' | translate }}</div>
                  </td>
                  <ng-container [ngTemplateOutlet]="pctT" [ngTemplateOutletContext]="{ v: g.pctCpv, cost: true, what: 'cpv' }" />
                  <td class="gl__b"><op-goal-note [month]="month()" [country]="c" (pressed)="note.emit($event)" /></td>
                </tr>
              }
            </tbody>
            @if (total(); as t) {
              <tfoot>
                <tr>
                  <td>{{ 'influence.goals.totalN' | translate: { n: rows().length } }}</td>
                  <td class="inf-num gl__b">{{ n0(t.count) }}</td>
                  <td class="inf-num">{{ n0(t.goalViews) }}</td>
                  <td class="inf-num">{{ t.planBudget ? money(t.planBudget, planCurrency()) : '—' }}</td>
                  <td></td>
                  <td class="inf-num gl__b gl__s">{{ n0(t.sCount) }}</td>
                  <td class="inf-num gl__s">{{ n0(t.sReach) }}</td>
                  <td class="gl__s"></td>
                  <td class="inf-num gl__s">{{ t.sBudget ? n0r(t.sBudget) : '—' }}</td>
                  <td class="inf-num gl__s">{{ t.sCpv ? cpv2(t.sCpv) : '—' }}</td>
                  <td class="inf-num gl__b gl__f">{{ n0(t.factBloggers) }}</td>
                  <ng-container [ngTemplateOutlet]="pctT" [ngTemplateOutletContext]="{ v: t.pctBloggers, cost: false, what: 'bloggers', f: t.factBloggers, p: t.count }" />
                  <td class="inf-num gl__f">{{ n0(t.factReach) }}</td>
                  <ng-container [ngTemplateOutlet]="pctT" [ngTemplateOutletContext]="{ v: t.pctViews, cost: false, what: 'views', f: t.factReach, p: t.goalViews }" />
                  <td class="inf-num gl__f">{{ t.factSpent ? n0r(t.factSpent) : '—' }}</td>
                  <td class="inf-num gl__f">{{ t.factCpvRow ? cpv2(t.factCpvRow) : '—' }}</td>
                  <td class="gl__f"></td>
                  <td class="gl__b"></td>
                </tr>
              </tfoot>
            }
          </table>
        </div>
      } @else {
        <div class="inf-empty">
          <h2>{{ 'influence.goals.emptyTitle' | translate: { month: monthName() } }}</h2>
          <p>{{ (sumMode() ? 'influence.goals.emptyYear' : 'influence.goals.emptyHint') | translate }}</p>
        </div>
      }
      @if (editable()) {
        <div class="inf-filters gl__foot">
          <label class="inf-fblock">
            <span class="inf-flbl">{{ col + 'country' | translate }}</span>
            <select class="gl__add" (change)="add($any($event.target))">
              <option value="">{{ 'influence.goals.add' | translate }}</option>
              @for (c of addable(); track c) { <option [value]="c">{{ cname(c) }}</option> }
            </select>
          </label>
          <button type="button" class="inf-btn inf-btn--acc" (click)="budget.emit()">{{ 'influence.period.title' | translate }}</button>
          <span class="inf-grow"></span>
          @if (goals()?.updatedAt; as at) { <span class="inf-tiny">{{ 'influence.goals.savedAt' | translate: { at: dt(at) } }}</span> }
        </div>
      }
    </section>

    <!-- A typed cell: an input in a month, the figure in a quarter or a year. -->
    <ng-template #cellT let-g="g" let-f="f" let-sm="sm" let-ph="ph">
      @if (editable()) {
        <input class="gl__in" [class.gl__in--sm]="sm" inputmode="decimal" [value]="cell(val(g, f))" [placeholder]="ph"
               [attr.aria-label]="cname(g.country) + ': ' + (col + 'aria.' + f | translate)"
               (change)="save(g, f, $any($event.target))" />
      } @else if (val(g, f) > 0) { {{ n0(val(g, f)) }} } @else { <span class="inf-na">—</span> }
    </ng-template>

    <!-- "% done", the pult's pctTd. -->
    <ng-template #pctT let-v="v" let-cost="cost" let-what="what" let-f="f" let-p="p">
      @let pc = pct(v, cost);
      <td class="inf-num gl__f"
          [title]="pc.text ? (cost ? (col + (pc.tone === 'dn' ? 'pctCpvOver' : 'pctCpvIn') | translate) : (col + 'pctHint' | translate: { what: (col + 'pctWhat.' + what | translate), f: n0z(f), p: n0(p) })) : (cost ? '' : (col + 'pctNoPlan' | translate))">
        @if (pc.text) {
          <span class="gl__pct" [class.gl__pct--up]="pc.tone === 'up'" [class.gl__pct--dn]="pc.tone === 'dn'">{{ pc.text }}</span>
        } @else { <span class="inf-na">—</span> }
      </td>
    </ng-template>
  `,
  styles: [`
    /* The pult's .tbl.compact.sep.goals: grey head and first column, a line
       between columns and a thicker one between the blocks. Under .inf-wrap
       to outweigh the section's own .infh .inf-tbl rules. "Planned so
       far" sits on light yellow, the fact on light green (spec §2). */
    .inf-wrap .gl.inf-tbl th { white-space: normal; line-height: 1.25; padding: 8px 8px 6px; max-width: 96px; vertical-align: bottom; background: #F6F6F6; }
    .inf-wrap .gl.inf-tbl th + th, .inf-wrap .gl.inf-tbl td + td { border-left: 1px solid rgba(0, 0, 0, 0.1); }
    .inf-wrap .gl.inf-tbl td { padding: 6px 8px; }
    .inf-wrap .gl.inf-tbl tbody tr:last-child td { border-bottom: 1px solid var(--border-subtle); }
    .inf-wrap .gl.inf-tbl td:first-child { background: #F6F6F6; }
    .inf-wrap .gl.inf-tbl .gl__s { background: #FFF7D6; }
    .inf-wrap .gl.inf-tbl .gl__f { background: #E9F5EC; }
    .inf-wrap .gl.inf-tbl th.gl__b, .inf-wrap .gl.inf-tbl th + th.gl__b, .inf-wrap .gl.inf-tbl td + td.gl__b { border-left: 2px solid rgba(0, 0, 0, 0.28); }
    .inf-wrap .gl.inf-tbl th.gl__grp { max-width: none; text-align: center; padding-bottom: 4px; border-bottom: 1px solid rgba(0, 0, 0, 0.14); }
    .inf-wrap .gl.inf-tbl tfoot td { border-top: 0; white-space: nowrap; }
    .inf-wrap .gl.inf-tbl tfoot td:not(.gl__s):not(.gl__f) { background: transparent; }
    .inf-wrap .gl.inf-tbl tfoot td:first-child { background: #F6F6F6; }
    .gl__country { white-space: nowrap; }
    .gl__cc {
      display: inline-block; min-width: 26px; margin-right: 4px; padding: 0 5px; border-radius: 6px; text-align: center;
      font: 800 10px/1.7 var(--font-sans); letter-spacing: 0.06em; color: var(--text-secondary);
      background: #EDEDED; box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
    .gl__act { margin-left: 6px; white-space: nowrap; }
    .gl__act button {
      border: 0; background: transparent; padding: 0 3px; color: var(--text-muted); font: inherit; font-size: 10px; cursor: pointer;
    }
    .gl__act button:hover:not(:disabled) { color: #000000; }
    .gl__act button:disabled { opacity: 0.3; cursor: default; }
    .gl__act .gl__del { font-size: 14px; line-height: 1; }
    .gl__act .gl__del:hover { color: #A71F1F; }
    .gl__conf { font-size: 12px; }
    .gl__mini { padding: 2px 8px; font-size: 11px; margin-left: 4px; }
    .gl__yes { background: #A71F1F; color: #FFFFFF; }
    .gl__in {
      width: 84px; padding: 4px 7px; border: 1px solid rgba(0, 0, 0, 0.14); border-radius: 10px;
      background: #F6F6F6; color: #000000; font: inherit; text-align: right;
    }
    .gl__in--sm { width: 52px; }
    .gl__in::placeholder { color: var(--text-muted); }
    .gl__sel { border: 1px solid rgba(0, 0, 0, 0.14); border-radius: 10px; padding: 4px 6px; background: #F6F6F6; color: #000000; font: inherit; }
    .gl__pct--up { color: #1B6E34; font-weight: 800; }
    .gl__pct--dn { color: #A71F1F; font-weight: 800; }
    .gl__foot { margin-top: 10px; align-items: center; }
    .gl__add { border: 0; border-radius: 999px; padding: 6px 10px; background: #F6F6F6; color: #000000; font: inherit; }
  `],
})
export class InfluenceGoalsComponent {
  readonly month = input.required<string>();
  readonly monthName = input('');
  readonly country = input('');
  /** Countries in work: first in the «add» list. */
  readonly inWork = input<readonly string[]>([]);
  readonly goals = input<AdGoals | null>(null);
  /** A cell was saved: what depends on it has moved. */
  readonly changed = output<void>();
  readonly note = output<GoalNoteOpen>();
  readonly budget = output<void>();

  private readonly store = inject(InfluenceDirectoryStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly col = 'influence.goals.col.';
  protected readonly ph = 'influence.goals.ph.';
  protected readonly formats = FORMATS;
  protected readonly cname = countryName;
  protected readonly money = fmtMoney;
  protected readonly dt = fmtDT;
  protected readonly cpv2 = fmtCpv2;
  protected readonly pct = pctCell;
  protected readonly n0 = (v?: number | null) => fmtN(v || null);
  protected readonly n0z = (v?: number | null) => fmtN(v ?? 0);
  protected readonly n0r = (v?: number | null) => fmtN(v ? Math.round(v) : null);
  protected readonly cell = (v?: number | null) => (v ? fmtN(v) : '');

  /** Countries added here that hold no row yet. */
  private readonly extra = signal<readonly string[]>([]);
  /** The country whose x asks whether to take it out of the plan. */
  protected readonly confirmDel = signal('');
  protected readonly sumMode = computed(() => isSumPeriod(this.month()));
  protected readonly quarterMode = computed(() => isQuarterPeriod(this.month()));
  protected readonly editable = computed(() => !this.sumMode());
  protected readonly base = computed(() => this.goals()?.currency || 'UAH');
  protected readonly planCurrency = computed(() => this.goals()?.planCurrency || this.base());

  /** Every country of the plan, in its order: what ▲ ▼ reorder. */
  private readonly all = computed<GoalRow[]>(() => {
    const stored = this.goals()?.rows ?? [];
    const added = this.extra().filter((c) => !stored.some((r) => r.country === c)).map((c) => emptyRow(this.month(), c));
    return orderRows([...stored, ...added], this.goals()?.order, countryName);
  });
  protected readonly rows = computed(() => this.all().filter((r) => !this.country() || r.country === this.country()));
  protected readonly total = computed(() => (this.rows().length > 1 ? this.goals()?.total ?? null : null));
  protected readonly addable = computed(() => {
    const has = new Set(this.all().map((r) => r.country));
    return [...new Set([...this.inWork(), ...PULT_COUNTRIES])].filter((c) => !has.has(c));
  });

  constructor() {
    effect(() => { this.month(); this.extra.set([]); this.confirmDel.set(''); });
  }

  protected add(select: HTMLSelectElement): void {
    const c = select.value;
    select.value = '';
    if (c) this.extra.update((list) => [...list, c]);
  }

  /** A typed cell's value as the row carries it. */
  protected val(g: GoalRow, f: PlanCell): number {
    return (f === 'budget' ? g.planBudget : f === 'reach' ? g.goalViews : g[f]) ?? 0;
  }

  protected save(g: GoalRow, field: PlanCell, el: HTMLInputElement): void {
    const old = this.val(g, field) || null;
    const v = parseNum(el.value);
    // What is not a number goes back to what was there, not to an empty cell.
    if (v === undefined || v === old) { el.value = this.cell(old); return; }
    el.value = this.cell(v);
    this.write(this.store.saveGoal(this.month(), g.country!, { [field]: v }), () => { el.value = this.cell(old); });
  }

  protected saveFmt(g: GoalRow, el: HTMLSelectElement): void {
    const v = (el.value || null) as PlanFormat | null;
    el.blur();
    this.write(this.store.saveGoal(this.month(), g.country!, { sFmt: v }), () => { el.value = g.sFmt ?? ''; });
  }

  protected move(c: string, dir: -1 | 1): void {
    const order = moveCountry(this.all().map((r) => r.country!), c, dir);
    if (order) this.write(this.store.setGoalOrder(this.month(), order));
  }

  protected remove(c: string): void {
    this.confirmDel.set('');
    const stored = (this.goals()?.rows ?? []).some((r) => r.country === c);
    this.extra.update((list) => list.filter((x) => x !== c));
    if (!stored) return;
    this.write(this.store.deleteGoal(this.month(), c), undefined,
      () => this.toast.show(this.translate.instant('influence.goals.removed', { country: countryName(c), month: this.monthName().toLowerCase() })));
  }

  private write(req: Observable<unknown>, undo?: () => void, done?: () => void): void {
    req.pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { done?.(); this.changed.emit(); },
      error: () => { undo?.(); this.toast.danger(this.translate.instant('common.error')); },
    });
  }
}

function emptyRow(month: string, country: string): GoalRow {
  return {
    month, country, plannedBudget: 0, spentBudget: 0, plannedViews: 0, factViews: 0,
    ads: 0, published: 0, withFact: 0, bloggers: 0, outBloggers: 0,
    factBloggers: 0, factReach: 0, factSpent: 0,
  };
}
