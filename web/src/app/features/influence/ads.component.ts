import { ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, ElementRef, OnInit, computed, inject, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ToastService } from '../../../ui';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { AD_STAGES, Ad, AdReferrals, AdDynamics, AdPackage, AdGoals, AdTotals, Blogger, InfluenceFormulaSettings, InfluenceDirectoryStore, PlanAdsAnswer, Recommendation } from '../../state/influence.store';
import { AdCardChange, AdCardComponent } from './ad-card.component';
import { countryName, fmt1, fmtDs, fmtN, fmtPct, fmtSum, numOnly, planWindow, pluralUk, scoreTone, stageTone, tableRows } from './ad-table';
import { isAdKind } from './ad-kind';
import { AD_SORT_KEYS, AdSortKey, adSortKey } from './ad-sort';
import { isQuarterPeriod, isSumPeriod, monthLabel, monthShort, periodOptions } from './month-options';
import { InfluenceHeadComponent } from './head.component';
import { InfluenceDrawerComponent } from './drawer.component';
import { PlanAddComponent, PlanAddRequest } from './plan-add.component';
import { planCandidates } from './plan-candidates';
import { InfluenceRecommendComponent } from './recommend.component';
import { GoalToolsComponent } from './goal-tools.component';
import { InfluenceGoalsComponent } from './goals.component';
import { InfluencePlanAdsComponent } from './plan-ads.component';
import { InfluenceReferralsComponent } from './referrals.component';
import { InfluenceBloggerEditComponent } from './blogger-edit.component';

/**
 * Marketing · plan against fact. The month's ads with what each was meant to
 * cost per view and what it actually cost, and the 0–10 the formulas give it.
 *
 * Every number in the right-hand half is computed by the server on each read
 * and stored nowhere: the references are the country's own ads and the
 * month's plan, and both move. A score saved last week would be a number
 * nobody could reproduce.
 */
@Component({
  selector: 'op-influence-ads',
  standalone: true,
  imports: [
    FormsModule, TranslateModule,
    SelectComponent, InfluenceHeadComponent, AdCardComponent, InfluenceDrawerComponent, PlanAddComponent,
    InfluenceRecommendComponent,
    GoalToolsComponent, InfluenceGoalsComponent, InfluencePlanAdsComponent, InfluenceReferralsComponent, InfluenceBloggerEditComponent,
  ],
  host: { '(document:click)': 'pop.set(null)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div #root class="ad">
      <div class="inf-filters">
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.ads.period' | translate }}</span>
          <ds-select class="ad__month" [options]="monthOptions()"
                     [ariaLabel]="'influence.ads.period' | translate"
                     [ngModel]="month()" (ngModelChange)="setMonth($event)" />
        </div>
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.ads.country' | translate }}</span>
          <ds-select class="ad__country" [options]="countryOptions()" [clearable]="true"
                     [placeholder]="'influence.ads.country' | translate"
                     [ngModel]="country()" (ngModelChange)="setCountry($event)" />
        </div>
        <span class="inf-grow"></span>
        @if (yearMode()) {
          <span class="inf-flbl">{{ (isQuarterPeriod(month()) ? 'influence.ads.quarterReadOnly' : 'influence.ads.yearReadOnly') | translate }}</span>
        }
      </div>

      <!-- The pult's goals block: every figure computed by the server
           (GET /influence/ads/goals), the screen only lays them out. -->
      <op-influence-goals [month]="month()" [monthName]="monthName()" [country]="country()" [goals]="goals()"
                          [inWork]="countryCodes()" (changed)="load()" (note)="gt.openNote($event)" (budget)="gt.openBudget()" />

      <!-- "Ads by country" (the pult's planAdsBand, spec §4): the
           plan's countries folded, the bloggers of the period under each. -->
      <op-influence-plan-ads [data]="planAds()" [month]="month()" [monthName]="monthName()" [editable]="!yearMode()"
                             [bloggers]="bloggers()" (openAd)="cardOpen.set($event)" (created)="newCard.set($event)" (changed)="load()" />

      <section class="inf-band ad__wide">
        <op-inf-head icon="funnel" label="influence.who.title">
          @if (ads().length > 0) {
            <div class="inf-sort">
              <span class="inf-flbl">{{ 'influence.ads.sort.label' | translate }}</span>
              <div class="inf-opts" role="group"
                   [attr.aria-label]="'influence.ads.sort.label' | translate">
                @for (k of sortKeys; track k) {
                  <button type="button" class="inf-opt" [class.inf-opt--on]="sort() === k"
                          [attr.aria-pressed]="sort() === k"
                          [title]="'influence.ads.sort.hint.' + k | translate"
                          (click)="setSort(k)">{{ 'influence.ads.sort.' + k | translate }}</button>
                }
              </div>
            </div>
          }
        </op-inf-head>
        @if (rows().length === 0) {
          <div class="inf-block">
            <span>{{ 'influence.ads.empty' | translate }}</span>
          </div>
        } @else {
          <!-- The pult's «who does the ad / report» table, column for column
               (Ta187cbf4): its nineteen columns, its order, its cell
               controls — native fields and selects painted as the pult
               paints them, because a cell control is a coloured pill there
               and no ds-* primitive is one. A row click opens the ad's card
               in the side drawer, as the pult does (Tc67db046). -->
          <div class="inf-wrap">
          <table class="inf-tbl whot">
            <thead>
              <tr>
                @for (c of whoCols; track c) {
                  <th>{{ 'influence.who.col.' + c | translate: { base: settings()?.base } }}</th>
                }
              </tr>
            </thead>
            <tbody>
              @for (r of rows(); track r.ad.id) {
                @let a = r.ad;
                @if (r.moved) {
                  <!-- Moved out of this month (decision of 03.11.2026): grey, at the
                       bottom of its country, counted where it went. -->
                  <tr class="inf-click whot__moved" [class.whot__grp]="r.groupStart"
                      [title]="'influence.who.moved.hint' | translate" (click)="toggleCard(a)">
                    <td class="whot__nn"></td>
                    <td>
                      <div class="whot__who">
                        <span class="whot__nick">
                          @if (a.country) { <span class="whot__cc" [title]="cname(a.country)">{{ a.country }}</span> }
                          <span>&#64;{{ a.bloggerHandle || a.bloggerId }}</span>
                        </span>
                        <span class="inf-tiny">{{ movedTag(a) }}</span>
                      </div>
                    </td>
                    <td colspan="17">{{ movedInfo(a) }}</td>
                  </tr>
                } @else {
                <tr class="inf-click" [class.whot__grp]="r.groupStart" [class.whot__on]="cardOpen() === a.id"
                    (click)="toggleCard(a)">
                  <td class="whot__nn">{{ r.n ?? '' }}</td>
                  <td>
                    <div class="whot__who">
                      <span class="whot__nick">
                        @if (a.country) {
                          <span class="whot__cc" [title]="cname(a.country)">{{ a.country }}</span>
                        } @else {
                          <span class="inf-na">—</span>
                        }
                        <a [href]="a.postUrl || igUrl(a)" target="_blank" rel="noopener"
                           (click)="$event.stopPropagation()">&#64;{{ a.bloggerHandle || a.bloggerId }}</a>
                      </span>
                      @if (a.bloggerName) { <span>{{ a.bloggerName }}</span> }
                      <!-- The pult's minTag: «at least one», «more than
                           planned» on the package's first ad, an extra's state. -->
                      @if (a.minOne) {
                        <span class="inf-tiny whot__mintag" [title]="minOneHint(a)">{{ 'influence.who.pkg.minOne' | translate: { d: ds(watchUntil(a)) } }}</span>
                      }
                      @if (a.package; as p) {
                        @if (p.extra > 0 && a.id === p.id) {
                          <span class="inf-tiny whot__mintag whot__overplan" [title]="overHint(p)">{{ 'influence.who.pkg.over' | translate: { n: p.extra, p: p.planned } }}</span>
                        }
                      }
                      @if (a.extra) {
                        @if (a.extraState === 'pending') {
                          <span class="inf-tiny whot__mintag">{{ 'influence.who.pkg.pending' | translate }}
                            @if (!yearMode()) {
                              <span class="whot__xbtns">
                                <button type="button" class="inf-btn inf-btn--solid whot__mini" [title]="'influence.who.pkg.confirmHint' | translate"
                                        (click)="decide($event, a, true)">{{ 'influence.who.pkg.confirm' | translate }}</button>
                                <button type="button" class="inf-btn inf-btn--ghost whot__mini" [title]="'influence.who.pkg.rejectHint' | translate"
                                        (click)="decide($event, a, false)">{{ 'influence.who.pkg.reject' | translate }}</button>
                              </span>
                            }
                          </span>
                        } @else {
                          <span class="inf-tiny whot__mintag" [title]="'influence.who.pkg.okHint' | translate">{{ 'influence.who.pkg.ok' | translate }}</span>
                        }
                      }
                    </div>
                  </td>
                  <td [title]="a.publishedAt ? '' : ('influence.who.planWin' | translate: { win: win(a) })">
                    @if (a.publishedAt) { <b>{{ ds(a.publishedAt) }}</b> } @else { <span class="inf-na">{{ win(a) }}</span> }
                    @if (a.lateDays) {
                      <button type="button" class="whot__issue" [title]="'influence.who.late.hint' | translate"
                              (click)="openPop($event, a, 'late')">!</button>
                    }
                    @if (a.pageIssue) {
                      <button type="button" class="whot__issue" [title]="'influence.who.page.hint' | translate"
                              (click)="openPop($event, a, 'page')">!</button>
                    }
                  </td>
                  <td>
                    @if (a.postUrl) {
                      <a class="whot__lnk" [href]="a.postUrl" target="_blank" rel="noopener"
                         (click)="$event.stopPropagation()">{{ 'influence.who.reel' | translate }}</a>
                    } @else { <span class="inf-na">—</span> }
                  </td>
                  <td [title]="costNote(a) || ('influence.who.hint.fee' | translate)">
                    @if (yearMode()) { {{ sum(a.feeBase) }} } @else {
                      <input class="whot__in" [class.whot__in--need]="!a.feeBase" inputmode="decimal" placeholder="—"
                             [value]="(a.price || a.fee) ? sum(a.price || a.fee) : ''" [attr.aria-label]="'influence.who.col.fee' | translate: { base: a.currency || 'UAH' }"
                             (click)="$event.stopPropagation()" (change)="onNum(a, 'fee', $event)" />
                      @if ((a.currency || 'UAH') !== a.base) {
                        <div class="inf-tiny">{{ a.currency || 'UAH' }} · {{ sum(a.feeBase) }} {{ a.base }}</div>
                      }
                    }
                  </td>
                  <td [title]="a.cost ? ('influence.who.hint.cost' | translate: { fee: sum(a.adCost), share: sum(a.parcelShare || 0) }) : ('influence.who.hint.noCost' | translate)">
                    @if (a.cost) { <b>{{ sum(a.cost) }}</b> } @else { <span class="inf-na">—</span> }
                    @if (a.parcelShare) {
                      <div class="inf-tiny">{{ 'influence.who.plusShip' | translate: { sum: sum(a.parcelShare) } }}</div>
                    }
                  </td>
                  <td>
                    @if (yearMode()) { {{ n0(a.expectedViews) }} } @else {
                      <input class="whot__in" [class.whot__in--need]="!a.expectedViews" inputmode="numeric" placeholder="—"
                             [value]="a.expectedViews ? n0(a.expectedViews) : ''" [title]="'influence.who.hint.need' | translate"
                             [attr.aria-label]="'influence.who.col.expected' | translate"
                             (click)="$event.stopPropagation()" (change)="onNum(a, 'expectedViews', $event)" />
                    }
                  </td>
                  <td>
                    @if (a.measuredFact?.views) {
                      <span class="whot__nw" [title]="a.expectedViews ? ('influence.who.hint.factPct' | translate) : ''"><b>{{ n0(a.measuredFact!.views) }}</b>@if (a.expectedViews) {<span class="whot__thin"> / {{ pct(a.measuredFact!.views! / a.expectedViews) }}</span>}</span>
                    } @else if (a.evalDate) {
                      <span class="whot__when" [title]="'influence.who.hint.factDay' | translate: { date: ds(a.evalDate), evalDays: settings()?.evalDays }">{{ ds(a.evalDate) }}</span>
                    } @else { <span class="inf-na">—</span> }
                  </td>
                  <td [title]="a.erFromSnap ? ('influence.ads.erSnapHint' | translate: { evalDays: settings()?.evalDays, date: day(a.erSnap?.at) || '—' }) : ''">
                    @if (a.erBroken) {
                      <span class="whot__erbad" [title]="'influence.ads.erBroken' | translate">❗</span>
                    } @else if (a.er) { {{ f1(a.er) }} % } @else { <span class="inf-na">—</span> }
                  </td>
                  <td>@if (a.planCpv) { {{ price(a.planCpv) }} } @else { <span class="inf-na">—</span> }</td>
                  <td>@if (a.factCpv) { {{ price(a.factCpv) }} } @else { <span class="inf-na">—</span> }</td>
                  <td>
                    @if (yearMode()) {
                      <span class="whot__pill" [class]="'whot__pill whot__pill--' + stageTone(a.stage)">{{ stageLabel(a.stage) }}</span>
                    } @else {
                      <select [class]="'whot__sel whot__stg whot__stg--' + stageTone(a.stage)" [value]="a.stage"
                              [attr.aria-label]="'influence.who.col.stage' | translate" [title]="'influence.who.hint.stage' | translate"
                              (click)="$event.stopPropagation()" (change)="onSel(a, 'stage', $event)">
                        @for (s of stages; track s) {
                          <option [value]="s" [selected]="s === a.stage">{{ stageLabel(s) }}</option>
                        }
                      </select>
                    }
                  </td>
                  <td>
                    @if (yearMode()) {
                      {{ a.waitContent ? ('influence.who.yesNo.' + a.waitContent | translate) : '' }}
                    } @else {
                      <select class="whot__sel whot__wc" [class.whot__wc--yes]="a.waitContent === 'yes'"
                              [attr.aria-label]="'influence.who.col.wait' | translate" [title]="'influence.who.hint.wait' | translate"
                              (click)="$event.stopPropagation()" (change)="onSel(a, 'waitContent', $event)">
                        <option value="" [selected]="!a.waitContent">&nbsp;</option>
                        <option value="yes" [selected]="a.waitContent === 'yes'">{{ 'influence.who.yesNo.yes' | translate }}</option>
                        <option value="no" [selected]="a.waitContent === 'no'">{{ 'influence.who.yesNo.no' | translate }}</option>
                      </select>
                    }
                  </td>
                  <td>
                    @if (yearMode()) {
                      @if (a.contentScore) { {{ a.contentScore }} ★ } @else { <span class="inf-na">—</span> }
                    } @else {
                      <select class="whot__sel whot__cs" [attr.aria-label]="'influence.who.col.content' | translate"
                              [title]="'influence.who.hint.content' | translate"
                              (click)="$event.stopPropagation()" (change)="onContent(a, $event)">
                        <option value="" [selected]="!a.contentScore">—</option>
                        @for (m of marks; track m) {
                          <option [value]="m" [selected]="a.contentScore === m">{{ m }} ★</option>
                        }
                      </select>
                    }
                  </td>
                  <td class="whot__nw">
                    @if (a.score && !a.score.why) {
                      <span [class]="'whot__pill whot__pill--' + tone(a.score.value)" [title]="scoreHint(a)">{{ a.score.preliminary ? '≈ ' : '' }}{{ f1(a.score.value) }} / 10</span>
                    } @else {
                      <span class="inf-na" [title]="a.score?.why ? ('influence.ads.why.' + a.score!.why | translate: { evalDays: settings()?.evalDays }) : ''">—</span>
                    }
                  </td>
                  <td>
                    @if (yearMode()) {
                      <span [class]="'whot__share whot__sh--' + share(a)">{{ 'influence.who.share.' + share(a) | translate }}</span>
                    } @else {
                      <select [class]="'whot__sel whot__sh whot__sh--' + share(a)"
                              [attr.aria-label]="'influence.who.col.share' | translate" [title]="'influence.who.hint.share' | translate"
                              (click)="$event.stopPropagation()" (change)="onSel(a, 'shareContent', $event)">
                        @for (v of shares; track v) {
                          <option [value]="v" [selected]="share(a) === v">{{ 'influence.who.share.' + v | translate }}</option>
                        }
                      </select>
                    }
                  </td>
                  <td [title]="'influence.who.hint.promo' | translate">
                    <input class="whot__in whot__in--txt" readonly placeholder="—" [value]="a.bloggerPromo || ''"
                           [attr.aria-label]="'influence.who.col.promo' | translate" (click)="$event.stopPropagation()" />
                  </td>
                  <td [title]="'influence.who.hint.sales' | translate">
                    @if (yearMode()) { {{ a.promoSales ? sum(a.promoSales) : '—' }} } @else {
                      <input class="whot__in" inputmode="decimal" placeholder="—"
                             [value]="a.promoSales ? sum(a.promoSales) : ''" [attr.aria-label]="'influence.who.col.sales' | translate"
                             (click)="$event.stopPropagation()" (change)="onNum(a, 'promoSales', $event)" />
                    }
                    @if (a.romi != null) {
                      <div class="inf-tiny whot__romi" [class.whot__romi--neg]="a.romi < 0">ROMI {{ a.romi > 0 ? '+' : '' }}{{ n0(a.romi) }} %</div>
                    }
                  </td>
                  <td class="whot__paid" [title]="a.payment?.paid ? payHint(a) : ('influence.who.hint.unpaid' | translate)">{{ a.payment?.paid ? '✅' : '❌' }}</td>
                </tr>
                }
              }
            </tbody>
            @if (table(); as t) {
              <tfoot>
                <tr class="whot__tot">
                  <td></td>
                  <td>
                    <b>{{ 'influence.who.tot.title' | translate }}</b>
                    <div class="inf-tiny">{{ plural('bloggers', t.bloggers) }} · {{ plural('ads', t.ads) }}</div>
                    <div class="inf-tiny">{{ country() ? cname(country()) : ('influence.allCountries' | translate) }}</div>
                  </td>
                  <td [title]="'influence.who.tot.hint.out' | translate">
                    <b>{{ 'influence.who.tot.of' | translate: { a: t.out, b: t.ads } }}</b>
                    <div class="inf-tiny">{{ 'influence.who.tot.out' | translate }}</div>
                  </td>
                  <td></td>
                  <td><b>{{ t.fee ? sum(t.fee) : '—' }}</b></td>
                  <td><b>{{ t.cost ? sum(t.cost) : '—' }}</b></td>
                  <td><b>{{ t.expected ? n0(t.expected) : '—' }}</b></td>
                  <td [title]="'influence.who.tot.hint.fact' | translate: { n: t.withFact, of: t.ads, evalDays: settings()?.evalDays }">
                    <b>{{ t.factViews ? n0(t.factViews) : '—' }}</b>
                    @if (t.factViews && t.factExpected) {
                      <div class="inf-tiny">{{ 'influence.who.tot.ofExpected' | translate: { pct: pct(t.factViews / t.factExpected) } }}</div>
                    }
                  </td>
                  <td><b>{{ t.er != null ? f1(t.er) + ' %' : '—' }}</b></td>
                  <td><b>{{ t.planCpv != null ? price(t.planCpv) : '—' }}</b></td>
                  <td><b>{{ t.factCpv != null ? price(t.factCpv) : '—' }}</b></td>
                  <td class="whot__stages">
                    <b>{{ 'influence.who.tot.of' | translate: { a: t.stages['evaluated'] || 0, b: t.ads } }}</b>
                    <div class="inf-tiny">{{ 'influence.who.tot.evaluated' | translate }}</div>
                    @for (s of totStages; track s) {
                      @if (t.stages[s]) { <div class="inf-tiny">{{ 'influence.who.tot.stage.' + s | translate }} · {{ t.stages[s] }}</div> }
                    }
                  </td>
                  <td>
                    <b>{{ t.waitYes }}</b>
                    <div class="inf-tiny">{{ (t.waitYes || t.waitNo ? 'influence.who.tot.waitNo' : 'influence.who.tot.wait') | translate: { n: t.waitNo } }}</div>
                  </td>
                  <td>
                    <b>{{ t.contentAvg != null ? f1(t.contentAvg) + ' ★' : '—' }}</b>
                    @if (t.contented) { <div class="inf-tiny">{{ 'influence.who.tot.contented' | translate: { n: t.contented, of: t.ads } }}</div> }
                  </td>
                  <td>
                    <b>{{ t.scoreAvg != null ? f1(t.scoreAvg) : '—' }}</b>
                    @if (t.scored) { <div class="inf-tiny">{{ 'influence.who.tot.scored' | translate: { n: t.scored } }}</div> }
                  </td>
                  <td>
                    <b>{{ 'influence.who.tot.of' | translate: { a: t.shareYes, b: t.ads - t.shareNa } }}</b>
                    <div class="inf-tiny">{{ 'influence.who.tot.shared' | translate }}@if (t.shareNa) { · 🚫 {{ t.shareNa }} }</div>
                  </td>
                  <td>
                    <b>{{ t.promo || '—' }}</b>
                    @if (t.promo) { <div class="inf-tiny">{{ 'influence.who.tot.promo' | translate }}</div> }
                  </td>
                  <td><b>{{ t.sales ? sum(t.sales) : '—' }}</b></td>
                  <td>
                    <b>{{ 'influence.who.tot.of' | translate: { a: t.paid, b: t.ads } }}</b>
                    <div class="inf-tiny">{{ 'influence.who.tot.paid' | translate }}</div>
                  </td>
                </tr>
              </tfoot>
            }
          </table>
          </div>
        }
        <!-- The pult adds under the table, not in the filter row: the
             blogger list follows the country picked above. -->
        @if (!yearMode()) {
          <div class="ad__add">
            <ds-select class="ad__blogger" [options]="addOptions()" [clearable]="true"
                       [placeholder]="'influence.ads.pickBlogger' | translate"
                       [ariaLabel]="'influence.ads.pickBlogger' | translate"
                       [(ngModel)]="newBlogger" />
            <button type="button" class="ad__addbtn" [disabled]="!newBlogger" (click)="openPlan()">
              {{ 'influence.who.addPlan' | translate }}
            </button>
            <span class="inf-sub">{{ country() ? ('influence.who.addHintCountry' | translate: { country: cname(country()) }) : ('influence.who.addHint' | translate) }}</span>
          </div>
        }
      </section>

      <!-- Referral payments of every month, under the ads as in the pult. -->
      <op-influence-referrals [data]="refs()" (openAd)="cardOpen.set($event)" />

      <!-- The pult's dynamics: always ONE country — the filter's, or with
           every country shown, the one picked here. Clean sums of published
           ads by month (GET /influence/ads/dynamics); a click on a month
           opens it. -->
      @if (dyn(); as d) {
        <section class="inf-band">
          <op-inf-head icon="chart" [label]="d.country ? 'influence.dyn.title' : 'influence.dyn.titleNone'"
                       [labelArgs]="{ country: d.country }" sub="influence.dyn.sub" />
          @if (!country() && d.countries.length > 1) {
            <div class="inf-filters">
              <div class="inf-fblock">
                <span class="inf-flbl">{{ 'influence.ads.country' | translate }}</span>
                <div class="inf-opts" role="group" [attr.aria-label]="'influence.ads.country' | translate">
                  @for (c of d.countries; track c) {
                    <button type="button" class="inf-opt" [class.inf-opt--on]="c === d.country"
                            [attr.aria-pressed]="c === d.country" (click)="pickDyn(c)">{{ c }}</button>
                  }
                </div>
              </div>
            </div>
          }
          @if (d.rows.length > 0) {
            <div class="inf-wrap">
              <table class="inf-tbl ad__dyn">
                <thead>
                  <tr>
                    <th scope="col">{{ 'influence.dyn.col.metric' | translate }}</th>
                    @for (r of d.rows; track r.month) {
                      <th scope="col" class="inf-num" [class.ad__dyn-m--on]="r.month === month()">
                        <button type="button" class="ad__dyn-m" [title]="'influence.dyn.pickMonth' | translate"
                                [attr.aria-current]="r.month === month() ? 'date' : null"
                                (click)="setMonth(r.month)">{{ short(r.month) }}</button>
                      </th>
                    }
                    <th scope="col" class="inf-num ad__dyn-total">{{ 'influence.dyn.col.total' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (k of dynRows; track k) {
                    <tr>
                      <td><b>{{ 'influence.dyn.row.' + k | translate: { base: d.currency } }}</b></td>
                      @for (r of d.rows; track r.month) {
                        <td class="inf-num" [class.ad__dyn-m--on]="r.month === month()">{{ dynCell(r, k) }}</td>
                      }
                      <td class="inf-num ad__dyn-total"><b>{{ dynCell(d.total, k) }}</b></td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          } @else {
            <div class="inf-block">
              <span>{{ (d.country ? 'influence.dyn.empty' : 'influence.dyn.emptyNone') | translate: { country: d.country } }}</span>
            </div>
          }
        </section>
      }

      <!-- Claude recommendations and their principles: the pick is the
           server's (GET /influence/ads/recommend). -->
      <op-influence-recommend [settings]="settings()" [month]="month()" [monthLower]="monthLower()" [yearMode]="yearMode()"
                              [recs]="recs()" (changed)="load()" />

      <!-- The pult's .cpop: what a «!» says, under it; a click elsewhere
           closes it. -->
      @if (pop(); as p) {
        <div class="whot__pop" [style.top.px]="p.top" [style.left.px]="p.left" (click)="$event.stopPropagation()">
          @if (p.kind === 'late') {
            <b>{{ 'influence.who.late.title' | translate }}</b>
            <div>{{ lateText(p.ad) }}</div>
          } @else {
            <b>{{ 'influence.who.page.found' | translate }}</b>
            <div>{{ pageText(p.ad) }}</div>
            @if (!yearMode()) {
              <div class="whot__pop-foot">
                <button type="button" class="inf-btn whot__okbtn" (click)="resolvePage(p.ad)">{{ 'influence.who.page.ok' | translate }}</button>
              </div>
            }
          }
        </div>
      }

      @if (newCard(); as id) {
        <op-inf-drawer [heading]="'@' + newHandle()" (closed)="newCard.set('')" (save)="bcard.save()">
          <op-influence-blogger-edit #bcard [bloggerId]="id" (saved)="newCard.set(''); load()" (archived)="newCard.set(''); load()" />
          <ng-container drawerFoot>
            <button type="button" class="inf-btn inf-btn--solid" [disabled]="bcard.saving()" (click)="bcard.save()">
              {{ 'common.save' | translate }}
            </button>
          </ng-container>
        </op-inf-drawer>
      }

      @if (planFor(); as b) {
        <op-inf-drawer #pdrawer [heading]="planTitle()" (closed)="planFor.set(null)" (save)="plan.submit()">
          <op-plan-add [base]="settings()?.base" #plan [blogger]="b" [month]="month()" (done)="addPlan($event)" />
          <ng-container drawerFoot>
            <button type="button" class="inf-btn inf-btn--solid" (click)="plan.submit()">{{ 'influence.who.form.done' | translate }}</button>
            <button type="button" class="inf-btn inf-btn--ghost" (click)="planFor.set(null)">{{ 'influence.who.form.cancel' | translate }}</button>
          </ng-container>
        </op-inf-drawer>
      }

      @if (cardOpen() === 'new' || cardAd()) {
        <op-inf-drawer #drawer [heading]="cardTitle()" (closed)="closeCard()" (save)="card.submit()">
          <op-ad-card [settings]="settings()" #card [ad]="cardAd()" [bloggerId]="cardNew()" (changed)="saveCard(card, $event)" />
          <ng-container drawerFoot>
            <button type="button" class="inf-btn inf-btn--solid" (click)="card.submit()">
              {{ (cardAd() ? 'common.save' : 'influence.adCard.add') | translate }}
            </button>
            @if (cardBlogger(); as bid) {
              <a class="inf-btn inf-btn--ghost" [href]="'/influence/bloggers?open=' + bid" target="_blank" rel="noopener"
                 [title]="'influence.drawer.newWindow' | translate">{{ 'influence.drawer.bloggerCard' | translate }}</a>
            }
            @if (cardAd(); as a) {
              @if (a.stage !== 'cancelled' && isAdKind(a.kind)) {
                <button type="button" class="inf-btn inf-btn--ghost" [title]="'influence.who.pkg.extraHint' | translate"
                        (click)="addExtra(a)">{{ 'influence.who.pkg.extra' | translate }}</button>
              }
              <button type="button" class="inf-btn inf-btn--danger inf-btn--end" (click)="askCancel(drawer, a)">
                {{ 'influence.drawer.delete' | translate }}
              </button>
            }
          </ng-container>
        </op-inf-drawer>
      }

      <op-goal-tools #gt [month]="month()" [country]="country()" (changed)="load()" />
    </div>
  `,
  styles: [`
    .ad { display: flex; flex-direction: column; gap: 20px; }
    .ad__month { width: 15rem; }
    .ad__dyn { width: auto; }
    .ad__dyn-m { border: 0; background: none; padding: 0; font: inherit; color: inherit; cursor: pointer; }
    .ad__dyn-m:hover { text-decoration: underline; }
    .ad__dyn-m--on { background: var(--surface-lane); }
    .ad__dyn-total { border-left: 2px solid rgba(0, 0, 0, 0.28); }
    .ad__country { width: 8rem; }
    .ad__blogger { width: 16rem; }
    .ad__add { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin-top: 12px; }
    /* The pult's .btn.solid: a black pill in capitals. */
    .ad__addbtn {
      padding: 8px 16px; border: 0; border-radius: 999px; cursor: pointer;
      background: #000000; color: #FFFFFF;
      font: inherit; font-size: 11px; font-weight: 700; letter-spacing: 0.06em; text-transform: uppercase;
    }
    .ad__addbtn:disabled { opacity: 0.4; cursor: default; }
    /* Thirteen columns of a spreadsheet: the panel scrolls, the page does
       not. */
    .ad__table { min-width: 64rem; }
    /* The «who does the ad / report» table — the pult's .tbl.whot (Ta187cbf4):
       the whole table on one screen down to «blogger paid», everything centred
       but the blogger, narrow cells, headers wrapping onto two lines. The
       colours are the pult's tokens (Z2); the weights are the section's
       400/700 for the pult's 300/800 (deviation 6). */
    /* The pult's .band.wideband: the block grows past the page column, up to
       the window, so the whole table reads without scrolling sideways. */
    .inf-band.ad__wide {
      width: max-content; min-width: 100%; max-width: calc(100vw - 32px);
      position: relative; left: 50%; transform: translateX(-50%);
    }
    .inf-tbl.whot { width: auto; }
    .inf-tbl.whot td:not(:nth-child(2)):not(:nth-child(3)) { white-space: nowrap; }
    .inf-tbl.whot td:nth-child(3) { max-width: 52px; }
    .inf-tbl.whot th, .inf-tbl.whot td { padding-left: 4px; padding-right: 4px; text-align: center; }
    .inf-tbl.whot th {
      white-space: pre-line; line-height: 1.25; max-width: 72px; vertical-align: bottom;
      padding-top: 8px; padding-bottom: 6px; font-size: 10.5px;
      /* Montserrat capitals run wider than the pult's Gilroy: tighter
         tracking keeps «waiting for content» to the pult's column width. */
      letter-spacing: 0.04em;
    }
    .inf-tbl.whot td { padding-top: 6px; padding-bottom: 6px; }
    .inf-tbl.whot th:nth-child(2), .inf-tbl.whot td:nth-child(2) { text-align: left; }
    .inf-tbl.whot td:nth-child(2) { padding-right: 12px; min-width: 150px; max-width: 170px; }
    .inf-tbl.whot td:nth-child(3) { padding-left: 8px; }
    .inf-tbl.whot tr.whot__grp > td { border-top: 2px solid rgba(0, 0, 0, 0.14); }
    .whot__nn { width: 22px; color: var(--text-secondary); font-variant-numeric: tabular-nums; }
    .whot__nw { white-space: nowrap; }
    .whot__who { display: flex; flex-direction: column; min-width: 0; }
    .whot__nick { display: flex; gap: 6px; align-items: center; }
    .whot__who a {
      font-weight: 700; color: inherit; text-decoration: none;
      white-space: normal; overflow-wrap: anywhere;
    }
    .whot__who a:hover { color: var(--accent); text-decoration: underline; }
    .whot__who > span:not(.whot__nick) { color: var(--text-secondary); font-size: 12px; white-space: normal; }
    .whot__cc {
      display: inline-block; min-width: 26px; padding: 0 5px; border-radius: 6px;
      font-size: 10px; font-weight: 700; line-height: 1.7; letter-spacing: 0.06em; text-align: center;
      background: #EDEDED; color: var(--text-secondary); box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
    .whot__lnk { font-size: 12px; white-space: nowrap; color: inherit; text-decoration: underline; }
    .whot__in {
      width: 58px; padding: 4px; text-align: center;
      border: 1px solid rgba(0, 0, 0, 0.14); border-radius: 10px; background: #F6F6F6;
      font: inherit; font-size: 12.5px; font-variant-numeric: tabular-nums; color: inherit;
    }
    .whot__in::placeholder { color: var(--text-muted); }
    .whot__in--txt { width: 60px; }
    .whot__in--need { border-color: var(--accent); background: #F6E1E1; }
    .whot__sel {
      max-width: 106px; padding: 4px 3px; cursor: pointer;
      border: 1px solid rgba(0, 0, 0, 0.14); border-radius: 10px; background: #F6F6F6;
      font: inherit; font-size: 12px; color: var(--text-primary);
    }
    .whot__stg { max-width: 104px; font-weight: 700; }
    .whot__stg--ok { color: #000000; background: rgba(0, 0, 0, 0.07); }
    .whot__stg--acc { color: var(--accent); background: rgba(167, 31, 31, 0.09); }
    .whot__stg--dark { color: #FFFFFF; background: #000000; }
    .whot__stg--none { color: var(--text-muted); font-weight: 400; }
    .whot__wc { max-width: 56px; }
    .whot__wc--yes { color: #1B6E34; font-weight: 700; }
    .whot__cs { max-width: 52px; }
    .whot__sh { max-width: 60px; }
    .whot__share { padding: 2px 8px; border-radius: 8px; }
    .whot__sh--no { color: var(--accent); background: rgba(167, 31, 31, 0.09); border-color: rgba(167, 31, 31, 0.25); }
    .whot__sh--yes { color: #1B6E34; background: #E1F0E5; border-color: rgba(27, 110, 52, 0.25); }
    .whot__sh--na { color: var(--text-secondary); background: #F6F6F6; }
    .whot__pill {
      display: inline-flex; align-items: center; padding: 2px 9px; border-radius: 999px;
      font-size: 11px; font-weight: 700; line-height: 1.6; white-space: nowrap;
      background: #EDEDED; color: var(--text-secondary);
    }
    .whot__pill--ok { background: rgba(0, 0, 0, 0.07); color: #000000; }
    .whot__pill--warn { background: rgba(216, 194, 182, 0.55); color: #6B635D; }
    .whot__pill--bad, .whot__pill--acc { background: rgba(167, 31, 31, 0.1); color: var(--accent); }
    .whot__pill--dark { background: #000000; color: #FFFFFF; }
    .whot__thin { font-weight: 400; color: var(--text-secondary); }
    .whot__when { font-size: 11.5px; color: var(--text-muted); }
    .whot__erbad { color: var(--accent); cursor: help; }
    .whot__romi { font-weight: 700; white-space: nowrap; color: #1B6E34; }
    .whot__romi--neg { color: var(--accent); }
    .whot__paid { font-size: 15px; }
    /* The pult's minTag (.mintag, .overplan, .xpend): red lines under the
       blogger; the confirm buttons sit at the end of the pending one. */
    .whot__who > span.whot__mintag { display: block; color: var(--accent); white-space: nowrap; font-size: 11.5px; }
    .whot__who > span.whot__overplan { font-weight: 800; }
    /* The pult's column grows to keep ✓ / ✕ beside the text; ours is held
       to the pult's on-screen width (§7 item 7), so they take the next line. */
    .whot__xbtns { display: flex; gap: 4px; margin-top: 3px; }
    .whot__xbtns .whot__mini { padding: 2px 8px; font-size: 10.5px; line-height: 14px; }
    /* The pult's .issue: a red circle with «!» beside the date. */
    .whot__issue {
      display: inline-flex; align-items: center; justify-content: center; width: 20px; height: 20px;
      margin-left: 5px; border: 0; border-radius: 50%; padding: 0; vertical-align: middle; cursor: pointer;
      background: var(--accent); color: #FFFFFF; font: 800 12px var(--font-sans);
    }
    .ad { position: relative; }
    /* The pult's .cpop. */
    .whot__pop {
      position: absolute; z-index: var(--z-popover); width: 280px;
      padding: 10px 12px; border-radius: 12px; background: #FFFFFF; color: #000000;
      box-shadow: 0 8px 28px rgba(0, 0, 0, 0.18), 0 0 0 1px rgba(0, 0, 0, 0.06);
      font: 300 12.5px/1.45 var(--font-sans); text-align: left;
    }
    .whot__pop b { display: block; margin-bottom: 4px; font-weight: 800; }
    .whot__pop div + div { margin-top: 4px; }
    .whot__pop .whot__pop-foot { margin-top: 10px; }
    .whot__pop .whot__okbtn { background: #E1F0E5; color: #1B6E34; border: 1px solid rgba(27, 110, 52, 0.3); box-shadow: none; }
    .inf-tbl.whot tfoot tr.whot__tot td { vertical-align: top; padding-top: 8px; padding-bottom: 8px; }
    /* 10.5px for the pult's 11.5: Montserrat runs as wide as Gilroy one size
       up, and these lines are what set the columns' width. */
    .whot__tot .inf-tiny { white-space: nowrap; font-size: 10.5px; }
    .inf-tbl.whot tr.whot__on > td { background: #F6F6F6; }
    /* Figures in Fira (--font-figures): the number, the date, the prices, views,
       ER, the price per view and the sales — and the fields that hold them. */
    .inf-tbl.whot td:is(:nth-child(1), :nth-child(3), :nth-child(n+5):nth-child(-n+11), :nth-child(18)),
    .inf-tbl.whot .whot__in { font-family: var(--font-figures, inherit); }
  `]
})
export class InfluenceAdsComponent implements OnInit {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly cdr = inject(ChangeDetectorRef);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);

  protected readonly settings = signal<InfluenceFormulaSettings | null>(null);
  protected readonly ads = signal<Ad[]>([]);
  /** The period's integrations that are not adverts: not in the table, but
   *  their cards open here from the blogger's card and the parcels. */
  private readonly other = signal<Ad[]>([]);
  /** The order the table is read in, the pult's four — see ad-sort.ts. */
  protected readonly sortKeys = AD_SORT_KEYS;
  protected readonly sort = signal<AdSortKey>(adSortKey(readStoredSort()));
  /** The table as the pult draws it: countries by name, bloggers numbered,
   *  cancelled ads left out — see ad-table.ts. */
  protected readonly rows = computed(() => tableRows(this.ads(), this.sort()));
  /** The totals row, as the server added it up. */
  protected readonly table = signal<AdTotals | null>(null);
  /** The card open in the drawer: an ad's id, «new», or none. */
  protected readonly cardOpen = signal('');
  /** The blogger a new ad's card is for. */
  protected readonly cardNew = signal('');
  protected readonly cardAd = computed(() => {
    const id = this.cardOpen();
    return id && id !== 'new' ? [...this.ads(), ...this.other(), ...(this.refs()?.ads ?? [])].find((a) => a.id === id) ?? null : null;
  });
  protected readonly cardBlogger = computed(() => this.cardAd()?.bloggerId || this.cardNew());

  /** The pult's nineteen columns, in its order. */
  protected readonly whoCols = WHO_COLS;
  protected readonly stages = AD_STAGES;
  protected readonly marks = [5, 4, 3, 2, 1];
  protected readonly shares = ['no', 'yes', 'na'] as const;
  /** The stages the totals row lists under «evaluated», in the pult's order. */
  protected readonly totStages = ['planned', 'agreed', 'brief', 'shipped', 'published'];
  /** The goals block, as the server computed it. */
  protected readonly goals = signal<AdGoals | null>(null);
  protected readonly planAds = signal<PlanAdsAnswer | null>(null);
  /** Referral payments: of every month, so a row may be outside the period. */
  protected readonly refs = signal<AdReferrals | null>(null);
  /** The card "+ add blogger" just made, open as the pult opens it. */
  protected readonly newCard = signal('');
  protected readonly recs = signal<Recommendation[]>([]);
  protected readonly month = signal(thisMonth());
  protected readonly country = signal('');
  protected readonly countryOptions = signal<DsSelectOption[]>([]);
  protected readonly bloggerOptions = signal<DsSelectOption[]>([]);
  /** Who can be added: the bloggers of the country picked above, as the pult offers. */
  protected readonly addOptions = computed(() => {
    const c = this.country();
    return c ? this.bloggerOptions().filter((o) => o.hint === c) : this.bloggerOptions();
  });
  protected newBlogger = '';
  /** The bloggers the add list offers, whole: the plan form reads their
   *  price and views. */
  protected readonly bloggers = signal<readonly Blogger[]>([]);
  /** The blogger the plan form is open for. */
  protected readonly planFor = signal<Blogger | null>(null);
  /** The open «!» text, placed under its button. */
  protected readonly pop = signal<{ kind: 'late' | 'page'; ad: Ad; top: number; left: number } | null>(null);
  private readonly root = viewChild<ElementRef<HTMLElement>>('root');


  /** The period list is ours, not the browser's — see month-options.ts.
   *  Past months come from the server (those with an ad or a plan). */
  private readonly lang = signal(this.translate.currentLang || 'uk');
  private readonly dataMonths = signal<string[]>([]);
  protected readonly monthOptions = computed(() => {
    return periodOptions(this.lang(), this.month(), this.dataMonths(), {
      year: (year) => this.translate.instant('influence.ads.year', { year }),
      now: this.translate.instant('influence.ads.now'),
      quarter: (q, year) => this.translate.instant('influence.ship.quarter', { q, year }),
    });
  });
  /** The dynamics block, as the server computed it. */
  protected readonly dyn = signal<AdDynamics | null>(null);
  protected readonly dynRows = DYN_ROWS;
  /** The month and country as the block headings name them. */
  protected readonly monthName = computed(() => {
    const p = this.month();
    if (isQuarterPeriod(p)) return this.translate.instant('influence.ship.quarter', { q: +p.slice(6), year: p.slice(0, 4) });
    return isSumPeriod(p) ? this.translate.instant('influence.ads.year', { year: p }) : monthLabel(p, this.lang());
  });
  /** A year or a quarter is the sum of its months and is read only, as in
   *  the pult (spec DC57553e3a §3): the goals are set per month, and an ad
   *  belongs to one. */
  protected readonly isQuarterPeriod = isQuarterPeriod;
  protected readonly yearMode = computed(() => isSumPeriod(this.month()));
  protected readonly countryCodes = computed(() => this.countryOptions().map((o) => String(o.value)));
  protected readonly countryName = computed(
    () => this.country() || this.translate.instant('influence.allCountries'));

  ngOnInit(): void {
    // A card asked for from another one opens here in a new window, as the
    // pult's openNew: ?ad=<id>&month=<YYYY-MM>, or ?newAd=<blogger id>.
    const q = this.route.snapshot.queryParamMap;
    const m = q.get('month');
    if (m && /^\d{4}(-\d{2}|-Q[1-4])?$/.test(m)) this.month.set(m);
    if (q.get('ad')) this.cardOpen.set(q.get('ad')!);
    else if (q.get('newAd')) { this.cardNew.set(q.get('newAd')!); this.cardOpen.set('new'); }
    // Taken, the request leaves the address, so a reload doesn't open it again.
    if (q.get('ad') || q.get('newAd')) {
      this.router.navigate([], { queryParams: { ad: null, newAd: null, month: null }, queryParamsHandling: 'merge', replaceUrl: true });
    }
    this.translate.onLangChange
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe(({ lang }) => this.lang.set(lang));
    this.load();
    this.store.adMonths().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => this.dataMonths.set(r.months ?? []),
      error: () => undefined,
    });
    this.store.listCountries().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (cs) => { this.countryOptions.set(cs.map((c) => ({ value: c.code, label: c.code }))); this.cdr.markForCheck(); },
      error: () => undefined,
    });
    this.store.listBloggers({ limit: 1000 }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (bs) => {
        const offered = planCandidates(bs);
        this.bloggers.set(offered);
        this.bloggerOptions.set(offered.map((b) => ({ value: b.id, label: '@' + b.handle, hint: b.country })));
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
  }

  protected load(): void {
    this.store.listAds({ month: this.month(), country: this.country() || undefined })
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (r) => {
          this.ads.set(r.ads ?? []);
          this.other.set(r.other ?? []);
          this.settings.set(r.settings);
          this.table.set(r.summary?.table && r.summary.table.ads > 0 ? r.summary.table : null);
          this.cdr.markForCheck();
        },
        error: () => this.toast.danger(this.translate.instant('common.error')),
      });
    this.store.adGoals(this.month())
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (g) => {
          if (g.month === this.month()) this.goals.set(g);
        },
        error: () => undefined,
      });
    const m = this.month();
    this.store.adPlanCountries(m)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (a) => { if (a.month === this.month()) this.planAds.set(a); },
        error: () => this.planAds.set(null),
      });
    this.loadRefs();
    this.loadDyn();
    this.loadRecs();
  }

  protected newHandle(): string {
    return this.bloggers().find((b) => b.id === this.newCard())?.handle ?? '';
  }

  /** A year has no recommendations: the pult asks for a month. The cards go
   *  in the pult's order, by the country's Ukrainian name. */
  private loadRecs(): void {
    const seq = ++this.recSeq;
    if (this.yearMode()) {
      this.recs.set([]);
      return;
    }
    this.store.adRecommend(this.month(), this.country() || undefined)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (r) => {
          if (seq !== this.recSeq) return;
          const list = [...(r.countries ?? [])];
          list.sort((a, b) => countryName(a.country).localeCompare(countryName(b.country), 'uk'));
          this.recs.set(list);
          this.cdr.markForCheck();
        },
        error: () => { if (seq === this.recSeq) { this.recs.set([]); this.cdr.markForCheck(); } },
      });
  }
  private recSeq = 0;

  private loadRefs(): void {
    const country = this.country();
    this.store.adReferrals(country || undefined).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => { if (country === this.country()) this.refs.set(r); },
      error: () => { if (country === this.country()) this.refs.set(null); },
    });
  }

  /** With a country in the filter the block is about it; otherwise about the
   *  one last picked here, which the server keeps only if it has data. */
  private loadDyn(): void {
    // Months and pills can be clicked faster than the server answers: only
    // the latest request may fill the block, and a failed one empties it
    // rather than leave another month's table under the new highlight.
    const seq = ++this.dynSeq;
    this.store.adDynamics(this.month(), this.country() || undefined, this.country() ? undefined : readStored(DYN_STORE) ?? undefined)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (d) => { if (seq === this.dynSeq) { this.dyn.set(d); this.cdr.markForCheck(); } },
        error: () => { if (seq === this.dynSeq) { this.dyn.set(null); this.cdr.markForCheck(); } },
      });
  }
  private dynSeq = 0;

  protected pickDyn(c: string): void {
    try { localStorage.setItem(DYN_STORE, c); } catch { /* private window: the pick still works for now */ }
    this.loadDyn();
  }

  protected short(m: string): string { return monthShort(m, this.lang()); }

  /** A cell of the dynamics table: whole numbers, money, the price per view. */
  protected dynCell(d: { ads: number; bloggers: number; views: number; spent: number | null; cpv?: number }, k: DynRow): string {
    const n = (v: number | null, digits = 0) => v ? new Intl.NumberFormat(this.lang(), { maximumFractionDigits: digits, minimumFractionDigits: digits }).format(v) : '\u2014';
    switch (k) {
      case 'ads': return n(d.ads);
      case 'bloggers': return n(d.bloggers);
      case 'views': return n(d.views);
      case 'spent': return n(d.spent);
      case 'cpv': return d.cpv ? n(d.cpv, 2) : '\u2014';
    }
  }

  /**
   * The chosen order outlives the visit: the manager reads the table the
   * same way every morning, and re-picking it each time is a chore the pult
   * does not ask of them either.
   */
  protected setSort(k: AdSortKey): void {
    this.sort.set(k);
    try { localStorage.setItem(AD_SORT_STORE, k); } catch { /* private window, quota: the order still works */ }
  }

  protected setMonth(m: string): void { this.month.set(m); this.load(); }
  protected setCountry(c: string): void { this.country.set(c ?? ''); this.load(); }

  protected day(v?: string): string { return v ? v.slice(0, 10) : ''; }

  protected stageLabel(stage: string): string {
    return this.translate.instant('influence.ads.stage.' + stage);
  }

  // The table's formatters — the pult's, see ad-table.ts.
  protected readonly n0 = fmtN;
  protected readonly f1 = fmt1;
  protected readonly sum = fmtSum;
  protected readonly price = numOnly;
  protected readonly pct = fmtPct;
  protected readonly ds = fmtDs;
  protected readonly tone = scoreTone;
  protected readonly stageTone = stageTone;
  protected readonly cname = countryName;
  protected readonly isAdKind = isAdKind;

  protected win(a: Ad): string { return planWindow(a.month, a.plannedDate, a.planFrom); }
  protected igUrl(a: Ad): string { return `https://www.instagram.com/${a.bloggerHandle || a.bloggerId}/`; }
  protected share(a: Ad): 'no' | 'yes' | 'na' { return a.shareContent || 'no'; }

  /** «12 bloggers», «3 ads»: the Ukrainian plural of the totals row. */
  protected plural(what: 'bloggers' | 'ads', n: number): string {
    return this.translate.instant(`influence.who.tot.${what}.${pluralUk(n)}`, { n });
  }

  protected toggleCard(a: Ad): void {
    if (this.yearMode()) return;
    this.cardOpen.set(a.id);
  }

  protected closeCard(): void {
    this.cardOpen.set('');
    this.cardNew.set('');
  }

  /** The pult's title for an ad's card: «@handle · 14.11.2026», or the
   *  month while it has no date; a new one is «new integration». */
  protected cardTitle(): string {
    const a = this.cardAd();
    if (!a) return this.translate.instant('influence.adCard.newTitle');
    const d = a.plannedDate?.slice(0, 10);
    const when = d ? `${d.slice(8, 10)}.${d.slice(5, 7)}.${d.slice(0, 4)}` : monthLabel(a.month, this.lang());
    return `@${a.bloggerHandle || a.bloggerId} · ${when}`;
  }

  /** The pult's «Delete» under the card, asked in the drawer's foot. The
   *  server cancels rather than deletes, which is the pult's own advice. */
  protected async askCancel(drawer: InfluenceDrawerComponent, a: Ad): Promise<void> {
    const ok = await drawer.ask(
      this.translate.instant('influence.drawer.deleteAdConfirm'),
      this.translate.instant('influence.drawer.delete'),
    );
    if (!ok) return;
    this.store.cancelAd(a.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.cardOpen.set(''); this.load(); },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  /** The card's save: a new ad is created, an open one saved whole. A
   *  refusal stays in the card, as the pult's message line does. */
  protected saveCard(card: AdCardComponent, change: AdCardChange): void {
    const a = this.cardAd();
    const req = a
      ? this.store.saveAd(a.id, { ...this.baseBody(a), ...change })
      : this.store.createAd(change as Partial<Ad> & { bloggerId: string });
    req.pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (saved) => {
        this.toast.success(this.translate.instant(a ? 'influence.bloggers.saved' : 'influence.adCard.added'));
        this.closeCard();
        if (!a && saved.month && saved.month !== this.month()) this.setMonth(saved.month);
        else this.load();
      },
      error: (e: unknown) => card.showError((e as { error?: { code?: string } })?.error?.code),
    });
  }

  /** A number typed in a cell, as the pult reads it: «1 170», «8,5». Empty is
   *  zero, which is what the field shows as «—». */
  protected onNum(a: Ad, field: 'fee' | 'expectedViews' | 'promoSales', ev: Event): void {
    const raw = (ev.target as HTMLInputElement).value.replace(/[\s\u00a0]/g, '').replace(',', '.');
    const v = raw === '' ? 0 : Number(raw);
    if (!Number.isFinite(v) || v < 0) {
      this.toast.danger(this.translate.instant('influence.who.badNumber'));
      (ev.target as HTMLInputElement).value = a[field] ? String(a[field]) : '';
      return;
    }
    if (field === 'fee') {
      if (v !== (a.price || a.fee || 0)) this.patch(a, { price: v, fee: a.currency && a.currency !== 'UAH' ? 0 : v });
      return;
    }
    if (v !== (a[field] ?? 0)) this.patch(a, { [field]: v });
  }

  protected onSel(a: Ad, field: 'stage' | 'waitContent' | 'shareContent', ev: Event): void {
    this.patch(a, { [field]: (ev.target as HTMLSelectElement).value });
  }

  /** The server moves «Share content» with the mark, as the pult's select does. */
  protected onContent(a: Ad, ev: Event): void {
    const v = (ev.target as HTMLSelectElement).value;
    this.patch(a, { contentScore: v ? +v : 0 });
  }

  /** Every edit is a whole save: the server recomputes the month's
   *  references, so a changed fee moves the country's planned price too. */
  protected patch(ad: Ad, change: Record<string, unknown>): void {
    const body = { ...this.baseBody(ad), ...change };
    this.store.saveAd(ad.id, body).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.load(),
      error: (e: unknown) => {
        const code = (e as { error?: { code?: string } })?.error?.code;
        const key = code ? 'influence.ads.errors.' + code : 'common.error';
        const text = this.translate.instant(key);
        this.toast.danger(text === key ? this.translate.instant('common.error') : text);
      },
    });
  }

  /** The ad as a save carries it: the fields the server's save replaces. */
  private baseBody(ad: Ad): Record<string, unknown> {
    return {
      bloggerId: ad.bloggerId,
      month: ad.month,
      stage: ad.stage,
      kind: ad.kind ?? '',
      deal: ad.deal ?? '',
      plannedDate: this.day(ad.plannedDate),
      publishedAt: this.day(ad.publishedAt),
      postUrl: ad.postUrl ?? '',
      fee: ad.fee ?? 0,
      barterValue: ad.barterValue ?? 0,
      shipmentId: ad.shipmentId ?? '',
      goodsCost: ad.goodsCost ?? 0,
      boxCost: ad.boxCost ?? 0,
      deliveryCost: ad.deliveryCost ?? 0,
      blockSize: ad.blockSize ?? 0,
      expectedViews: ad.expectedViews ?? 0,
      views: ad.fact?.views ?? 0,
      // Unmeasured reactions travel as absent, not as zero: the server
      // grades engagement only on counted likes and comments.
      likes: this.measured(ad) ? ad.fact?.likes ?? 0 : undefined,
      comments: this.measured(ad) ? ad.fact?.comments ?? 0 : undefined,
      contentScore: ad.contentScore ?? 0,
      waitContent: ad.waitContent ?? '',
      shareContent: ad.shareContent ?? '',
      promoSales: ad.promoSales ?? 0,
      promoProfit: ad.promoProfit ?? 0,
      note: ad.note ?? '',
    };
  }

  private measured(ad: Ad): boolean {
    const f = ad.fact;
    return !!f && (!!f.reactions || (f.likes ?? 0) + (f.comments ?? 0) > 0);
  }

  /** «+ add to plan» opens the pult's form for the blogger picked. */
  protected openPlan(): void {
    const b = this.bloggers().find((x) => x.id === this.newBlogger);
    if (b) this.planFor.set(b);
  }

  protected planTitle(): string {
    return PlanAddComponent.title(this.translate, this.country(), this.monthLower());
  }

  /** The form's ads go in one call; the server makes the package and
   *  divides its price. */
  protected addPlan(req: PlanAddRequest): void {
    const b = this.planFor();
    this.store.createAd(req).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (first) => {
        const n = req.minOne ? 1 : req.count ?? 1;
        let text = this.translate.instant('influence.who.form.added', { h: b?.handle ?? '', month: this.monthLower() });
        if (n > 1) {
          const rek = this.rek(n);
          text += req.packageTotal != null
            ? this.translate.instant('influence.who.form.addedEach', { n, rek, sum: fmtSum(first.price) })
            : this.translate.instant('influence.who.form.addedN', { n, rek });
        }
        this.toast.success(text);
        this.planFor.set(null);
        this.newBlogger = '';
        this.load();
      },
      error: (e: unknown) => this.toast.danger(this.errorText(e)),
    });
  }

  /** «+ extra ad» in the card: one more ad in its package. */
  protected addExtra(a: Ad): void {
    this.store.addExtraAd(a.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.toast.success(this.translate.instant('influence.who.pkg.extraAdded'));
        this.closeCard();
        this.load();
      },
      error: (e: unknown) => this.toast.danger(this.errorText(e)),
    });
  }

  /** ✓ / ✕ on a pending extra: the server divides the price again. */
  protected decide(ev: Event, a: Ad, ok: boolean): void {
    ev.stopPropagation();
    this.store.decideExtraAd(a.id, ok).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        let text = this.translate.instant(ok ? 'influence.who.pkg.confirmed' : 'influence.who.pkg.rejected');
        if (r.share != null) {
          text += this.translate.instant('influence.who.pkg.split', {
            n: r.package.counted, rek: this.rek(r.package.counted), sum: fmtSum(r.share), base: r.package.currency,
          });
        }
        this.toast.success(text);
        this.load();
      },
      error: (e: unknown) => this.toast.danger(this.errorText(e)),
    });
  }

  protected openPop(ev: Event, ad: Ad, kind: 'late' | 'page'): void {
    ev.stopPropagation();
    const cur = this.pop();
    if (cur && cur.ad.id === ad.id && cur.kind === kind) { this.pop.set(null); return; }
    const btn = (ev.currentTarget as HTMLElement).getBoundingClientRect();
    const box = this.root()?.nativeElement.getBoundingClientRect();
    if (!box) return;
    const width = 280;
    const left = Math.max(8, Math.min(btn.left - 120, document.documentElement.clientWidth - width - 16)) - box.left;
    this.pop.set({ kind, ad, top: btn.bottom - box.top + 6, left });
  }

  protected lateText(a: Ad): string {
    return this.translate.instant('influence.adCard.late', {
      from: a.planFromEff ? this.translate.instant('influence.adCard.lateFrom', { d: dmy(a.planFromEff) }) : '',
      to: dmy(a.planToEff ?? ''), n: a.lateDays ?? 0,
    });
  }

  protected pageText(a: Ad): string {
    const p = a.pageIssue;
    if (!p) return '';
    const key = !p.byDefault ? 'picked' : a.country === 'UA' ? 'defUa' : 'defWorld';
    const tagged = p.tagged.map((t) => '@' + t).join(this.translate.instant('influence.who.page.and'));
    return this.translate.instant('influence.who.page.' + key, { exp: p.expected, tagged });
  }

  protected resolvePage(a: Ad): void {
    this.store.resolveAdPage(a.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.pop.set(null);
        this.toast.success(this.translate.instant('influence.who.page.done'));
        this.load();
      },
      error: (e: unknown) => this.toast.danger(this.errorText(e)),
    });
  }

  /** «moved to December 2026 · out 02.12», in the pult's words. */
  protected movedTag(a: Ad): string {
    return this.translate.instant('influence.who.moved.tag', { month: this.monthLower(a.month) })
      + (a.publishedAt ? this.translate.instant('influence.who.moved.out', { d: fmtDs(a.publishedAt) }) : '');
  }

  protected movedInfo(a: Ad): string {
    return this.translate.instant(a.publishedAt ? 'influence.who.moved.infoOut' : 'influence.who.moved.infoMoved',
      { month: this.monthLower(a.month) });
  }

  /** Until when the page is watched: the package's own date, else the
   *  month's end + 15 days (the pult's minOneUntil). */
  protected watchUntil(a: Ad): string {
    if (a.watchUntil) return a.watchUntil;
    const [y, m] = a.month.split('-').map(Number);
    const d = new Date(Date.UTC(y, m, 15));
    return d.toISOString();
  }

  protected minOneHint(a: Ad): string {
    const total = a.package?.total;
    return this.translate.instant('influence.who.pkg.minOneHint', {
      d: dmy(this.watchUntil(a)), total: total != null ? fmtSum(total) + ' ' : '',
    });
  }

  protected overHint(p: AdPackage): string {
    let t = this.translate.instant('influence.who.pkg.overHint', { p: p.planned, rek: this.rek(p.planned), ads: p.ads });
    if (p.pending) t += this.translate.instant('influence.who.pkg.overPending', { n: p.pending });
    if (p.total != null) t += this.translate.instant('influence.who.pkg.overTotal', { sum: fmtSum(p.total), n: p.counted, base: p.currency });
    return t;
  }

  /** The price cell's note on a package's ad (the pult's costNote). N is the
   *  number the price was last divided over (the pult's keep.length), read off
   *  the ad's own fee: a cancelled ad moves no price, so it moves no note. */
  protected costNote(a: Ad): string {
    const p = a.package;
    const n = a.splitCount;
    if (p?.total == null || !n) return '';
    const args = { total: fmtN(p.total), n, rek: this.rek(n), p: p.planned };
    return this.translate.instant(n === p.planned ? 'influence.who.pkg.note' : 'influence.who.pkg.noteFact', args);
  }

  private rek(n: number): string {
    return this.translate.instant('influence.who.rek.' + pluralUk(n));
  }

  /** The month in lower case, as the pult writes a month inside a sentence. */
  protected monthLower(m = this.month()): string {
    return monthLabel(m, this.lang()).toLowerCase();
  }

  private errorText(e: unknown): string {
    const code = (e as { error?: { code?: string } })?.error?.code;
    const key = code ? 'influence.ads.errors.' + code : 'common.error';
    const text = this.translate.instant(key);
    return text === key ? this.translate.instant('common.error') : text;
  }

  /** The payment in words: the document it stands on, and what was paid. */
  protected payHint(ad: Ad): string {
    const p = ad.payment;
    if (!p) return '';
    const parts: string[] = [];
    if (p.basisNumber) {
      parts.push(this.translate.instant('influence.ads.pay.basis', {
        kind: p.basisKind ?? '', number: p.basisNumber,
      }));
    }
    if (p.paid) {
      parts.push(this.translate.instant('influence.ads.pay.sum', {
        sum: Math.round(p.paidUah ?? 0), at: (p.paidAt ?? '').slice(0, 10),
      }));
      if ((p.shared ?? 1) > 1) {
        parts.push(this.translate.instant('influence.ads.pay.shared', { n: p.shared }));
      }
    } else if (p.status) {
      parts.push(p.status);
    }
    return parts.join(' · ');
  }

  /** The score's components in words — what the MVP showed on a click. */
  protected scoreHint(ad: Ad): string {
    const parts = ad.score?.parts ?? [];
    return parts
      .map((p) => `${this.translate.instant('influence.ads.part.' + p.key)}: ${p.points} / ${p.max}` +
        (p.detail ? ` (${p.detail})` : ''))
      .join(' · ');
  }
}

/** The current month as YYYY-MM. */
/** Where the chosen order is kept between visits. */
const AD_SORT_STORE = 'influence.adSort';

function readStoredSort(): string | null {
  return readStored(AD_SORT_STORE);
}

function readStored(key: string): string | null {
  try { return localStorage.getItem(key); } catch { return null; }
}

/** Where the dynamics block's country pick is kept, as the pult kept it. */
const DYN_STORE = 'influence.dynCountry';

/** The «who does the ad / report» table: the pult's columns, in its order. */
const WHO_COLS = [
  'nn', 'blogger', 'date', 'link', 'fee', 'cost', 'expected', 'views', 'er', 'planCpv', 'factCpv',
  'stage', 'wait', 'content', 'score', 'share', 'promo', 'sales', 'paid',
] as const;

/** The dynamics table's rows, the pult's five, in its order. */
const DYN_ROWS = ['ads', 'bloggers', 'views', 'spent', 'cpv'] as const;
type DynRow = (typeof DYN_ROWS)[number];

/** A date as the pult writes one in a sentence: dd.mm.yyyy. */
function dmy(iso: string): string {
  return iso && iso.length >= 10 ? `${iso.slice(8, 10)}.${iso.slice(5, 7)}.${iso.slice(0, 4)}` : '—';
}

function thisMonth(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
}
