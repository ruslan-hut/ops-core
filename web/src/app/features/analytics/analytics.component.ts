import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { DecimalPipe, PercentPipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { TranslationService } from '../../core/i18n/translation.service';

import { AnalyticsStore } from '../../state/analytics.store';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';

import { CardComponent } from '../../../ui/primitives/card.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { PreviewPipe } from '../../../ui/pipes/preview.pipe';
import { ShowMoreComponent } from '../../../ui/primitives/show-more.component';
import { MeetingProtocolModalComponent } from './meeting-protocol.modal';
import { DeadlineSlipsComponent } from './deadline-slips.component';
import { TaskChangesComponent } from './task-changes.component';

@Component({
  selector: 'op-analytics',
  standalone: true,
  imports: [
    DecimalPipe, PercentPipe, RouterLink, TranslateModule,
    CardComponent, SectionComponent, IconComponent, ChipComponent, EyebrowComponent,
    ButtonComponent, MeetingProtocolModalComponent, PreviewPipe, ShowMoreComponent, DeadlineSlipsComponent,
    TaskChangesComponent
  ],
  template: `
    <div class="anl">
      <header class="anl__head">
        <div>
          <ds-eyebrow domain="manage" labelKey="analytics.eyebrow" />
          <h1 class="ds-h1 anl__title">{{ 'analytics.title' | translate }}</h1>
        </div>
        <ds-button variant="secondary" (click)="openProtocol()">
          <ds-icon name="picture_as_pdf" [size]="18" />
          {{ 'analytics.meetingProtocol.button' | translate }}
        </ds-button>
      </header>

      <op-meeting-protocol-modal [open]="protocolOpen()" (closed)="closeProtocol()" />


      @if (store.loading() && !store.exec()) {
        <p class="anl__muted">{{ 'common.loading' | translate }}</p>
      }
      @if (store.error()) {
        <ds-card padding="md">
          <p class="anl__error">
            <ds-icon name="error" [size]="20" />
            {{ errorKey(store.error()!) | translate }}
          </p>
        </ds-card>
      }

      @if (store.exec(); as e) {
        <!-- Headline metrics -->
        <div class="anl__metrics">
          <ds-card padding="md">
            <div class="ds-caption">{{ 'analytics.metrics.completionRate' | translate: { days: e.windowDays } }}</div>
            <div class="ds-metric anl__metric anl__metric--good">
              {{ e.taskCompletionRate30d | percent:'1.0-0' }}
            </div>
          </ds-card>
          <ds-card padding="md">
            <div class="ds-caption">{{ 'analytics.metrics.avgTimeToClose' | translate: { days: e.windowDays } }}</div>
            <div class="ds-metric anl__metric">
              {{ e.avgTimeToCloseDays | number:'1.1-1' }}
              <span class="anl__metric-unit">{{ 'analytics.units.days' | translate }}</span>
            </div>
          </ds-card>
          <ds-card padding="md">
            <div class="ds-caption">{{ 'analytics.metrics.activeEscalations' | translate }}</div>
            <div class="anl__esc">
              <span class="anl__esc-cell" [class.anl__esc-cell--warn]="e.activeEscalations.l1 > 0">
                <span class="ds-tabular">{{ e.activeEscalations.l1 }}</span>
                <span class="ds-caption">L1</span>
              </span>
              <span class="anl__esc-cell" [class.anl__esc-cell--warn]="e.activeEscalations.l2 > 0">
                <span class="ds-tabular">{{ e.activeEscalations.l2 }}</span>
                <span class="ds-caption">L2</span>
              </span>
              <span class="anl__esc-cell" [class.anl__esc-cell--bad]="e.activeEscalations.l3 > 0">
                <span class="ds-tabular">{{ e.activeEscalations.l3 }}</span>
                <span class="ds-caption">L3</span>
              </span>
            </div>
          </ds-card>
        </div>

        <div class="anl__body">
          <!-- How much deadlines move -->
          @if (e.deadlineSlips; as slips) {
            <ds-section [heading]="'analytics.sections.deadlineSlips' | translate" class="anl__span2">
              <op-deadline-slips [data]="slips" [windowDays]="e.windowDays" />
            </ds-section>
          }

          <!-- How much tasks change after they are set: fields, deadline,
               people — who changes them, at which status, over a period. -->
          <ds-section [heading]="'analytics.sections.taskChanges' | translate" class="anl__span2">
            <op-task-changes />
          </ds-section>

          <!-- Cockpit: 6-month trends -->
          @if (store.trends(); as t) {
            <ds-section [heading]="'analytics.sections.trends' | translate" class="anl__span2">
              <ds-card padding="md">
                <p class="anl__hint ds-hint">
                  {{ 'analytics.trends.hint' | translate: { months: t.windowMonths } }}
                  ·
                  {{ (t.isTopExec ? 'analytics.workload.scopeAll' : 'analytics.workload.scopeZone') | translate }}
                </p>
                <div class="anl__trends">
                  @for (chart of trendCharts(); track chart.key) {
                    <div class="anl__trend">
                      <div class="anl__trend-head">
                        <span class="ds-caption">{{ chart.label | translate }}</span>
                        <span class="ds-tabular anl__trend-latest">{{ chart.latest }}</span>
                      </div>
                      <svg class="anl__trend-svg" viewBox="0 0 240 60" preserveAspectRatio="none">
                        @for (bar of chart.bars; track $index) {
                          <rect [attr.x]="bar.x" [attr.y]="bar.y"
                                [attr.width]="bar.w" [attr.height]="bar.h"
                                [attr.class]="'anl__trend-bar anl__trend-bar--' + chart.tone" />
                        }
                      </svg>
                      <div class="anl__trend-axis">
                        @for (m of t.months; track m; let i = $index) {
                          <span [class.anl__trend-axis-now]="i === t.months.length - 1">{{ formatMonthShort(m) }}</span>
                        }
                      </div>
                    </div>
                  }
                </div>
              </ds-card>
            </ds-section>
          }

          <!-- Cockpit: Workload heatmap (current load per person) -->
          @if (store.workload(); as w) {
            <ds-section [heading]="'analytics.sections.workload' | translate" class="anl__span2">
              <ds-card padding="md">
                <p class="anl__hint ds-hint">
                  {{ (w.isTopExec ? 'analytics.workload.scopeAll' : 'analytics.workload.scopeZone') | translate }}
                </p>
                @if (w.rows.length === 0) {
                  <p class="anl__empty">
                    <ds-icon name="hourglass_empty" [size]="32" />
                    <span>{{ 'analytics.workload.empty' | translate }}</span>
                  </p>
                } @else {
                  <ul class="anl__load">
                    @for (p of w.rows | preview: expanded.workload(); track p.email) {
                      <li class="anl__load-row" [class]="loadToneClass(p, w.rows)">
                        <div class="anl__load-head">
                          <a class="anl__load-name anl__load-link" [routerLink]="['/people', p.email]">
                            <span>{{ p.name || p.email }}</span>
                            @if (p.position) {
                              <span class="ds-caption anl__load-pos">{{ p.position }}</span>
                            }
                          </a>
                        </div>
                        <div class="anl__load-bar">
                          <div class="anl__load-fill" [style.width.%]="loadPct(p, w.rows)"></div>
                        </div>
                        <div class="anl__load-counts">
                          <span class="anl__load-count">
                            <span class="ds-tabular">{{ p.openCount }}</span>
                            <span class="ds-caption">{{ 'analytics.workload.open' | translate }}</span>
                          </span>
                          @if (p.overdueCount > 0) {
                            <span class="anl__load-count anl__load-count--bad">
                              <span class="ds-tabular">{{ p.overdueCount }}</span>
                              <span class="ds-caption">{{ 'analytics.workload.overdue' | translate }}</span>
                            </span>
                          }
                          @if (p.dueThisWeek > 0) {
                            <span class="anl__load-count anl__load-count--warn">
                              <span class="ds-tabular">{{ p.dueThisWeek }}</span>
                              <span class="ds-caption">{{ 'analytics.workload.dueSoon' | translate }}</span>
                            </span>
                          }
                          @if (p.criticalOpen > 0) {
                            <span class="anl__load-count anl__load-count--bad">
                              <span class="ds-tabular">{{ p.criticalOpen }}</span>
                              <span class="ds-caption">{{ 'analytics.workload.critical' | translate }}</span>
                            </span>
                          }
                          @if (p.blockedOpen > 0) {
                            <span class="anl__load-count anl__load-count--warn">
                              <span class="ds-tabular">{{ p.blockedOpen }}</span>
                              <span class="ds-caption">{{ 'analytics.workload.blocked' | translate }}</span>
                            </span>
                          }
                        </div>
                      </li>
                    }
                  </ul>
                }
              </ds-card>
              <ds-show-more [total]="w.rows.length" [(expanded)]="expanded.workload" />
            </ds-section>
          }

          <!-- Cockpit: Performance ranking (rolling window) -->
          @if (store.performance(); as p) {
            <ds-section [heading]="'analytics.sections.performance' | translate" class="anl__span2">
              <ds-card padding="none">
                <div class="anl__perf-head">
                  <p class="anl__hint ds-hint">
                    {{ 'analytics.performance.window' | translate: { days: p.windowDays } }}
                    ·
                    {{ (p.isTopExec ? 'analytics.workload.scopeAll' : 'analytics.workload.scopeZone') | translate }}
                  </p>
                </div>
                @if (p.rows.length === 0) {
                  <p class="anl__empty">
                    <ds-icon name="trending_flat" [size]="32" />
                    <span>{{ 'analytics.performance.empty' | translate }}</span>
                  </p>
                } @else {
                  <!-- Desktop table -->
                  <div class="anl__desktop">
                    <table class="anl__table anl__table--compact">
                      <thead>
                        <tr>
                          <th>{{ 'analytics.performance.col.person' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.performance.col.completed' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.performance.col.onTime' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.performance.col.avgClose' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.performance.col.escalations' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.performance.col.reopened' | translate }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (r of p.rows | preview: expanded.performance(); track r.email) {
                          <tr [class.anl__perf-low]="r.sampleSize === 0">
                            <td>
                              <a class="anl__load-link anl__perf-name" [routerLink]="['/people', r.email]">{{ r.name || r.email }}</a>
                              @if (r.position) {
                                <div class="ds-caption">{{ r.position }}</div>
                              }
                            </td>
                            <td class="anl__table-num ds-tabular">{{ r.completed }}</td>
                            <td class="anl__table-num ds-tabular"
                                [class.anl__table-good]="r.sampleSize > 0 && r.onTimeRate >= 0.9"
                                [class.anl__table-warn]="r.sampleSize > 0 && r.onTimeRate < 0.9 && r.onTimeRate >= 0.7"
                                [class.anl__table-bad]="r.sampleSize > 0 && r.onTimeRate < 0.7">
                              @if (r.sampleSize === 0) { — }
                              @else { {{ r.onTimeRate | percent:'1.0-0' }} }
                            </td>
                            <td class="anl__table-num ds-tabular">
                              @if (r.sampleSize === 0) { — }
                              @else { {{ r.avgTimeToCloseDays | number:'1.1-1' }}{{ 'analytics.units.daysShort' | translate }} }
                            </td>
                            <td class="anl__table-num ds-tabular">{{ r.escalationsRaised }}</td>
                            <td class="anl__table-num ds-tabular"
                                [class.anl__table-bad]="r.reopenedCount > 0">{{ r.reopenedCount }}</td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </div>
                  <!-- Mobile card variant -->
                  <ul class="anl__mobile anl__perf-mobile">
                    @for (r of p.rows | preview: expanded.performance(); track r.email) {
                      <li>
                        <ds-card padding="md">
                          <a class="anl__load-link anl__perf-name" [routerLink]="['/people', r.email]">{{ r.name || r.email }}</a>
                          @if (r.position) {
                            <div class="ds-caption anl__perf-sub">{{ r.position }}</div>
                          }
                          <dl class="anl__perf-dl">
                            <dt>{{ 'analytics.performance.col.completed' | translate }}</dt>
                            <dd class="ds-tabular">{{ r.completed }}</dd>
                            <dt>{{ 'analytics.performance.col.onTime' | translate }}</dt>
                            <dd class="ds-tabular">
                              @if (r.sampleSize === 0) { — }
                              @else { {{ r.onTimeRate | percent:'1.0-0' }} }
                            </dd>
                            <dt>{{ 'analytics.performance.col.avgClose' | translate }}</dt>
                            <dd class="ds-tabular">
                              @if (r.sampleSize === 0) { — }
                              @else { {{ r.avgTimeToCloseDays | number:'1.1-1' }}{{ 'analytics.units.daysShort' | translate }} }
                            </dd>
                            <dt>{{ 'analytics.performance.col.escalations' | translate }}</dt>
                            <dd class="ds-tabular">{{ r.escalationsRaised }}</dd>
                            <dt>{{ 'analytics.performance.col.reopened' | translate }}</dt>
                            <dd class="ds-tabular">{{ r.reopenedCount }}</dd>
                          </dl>
                        </ds-card>
                      </li>
                    }
                  </ul>
                }
              </ds-card>
              <ds-show-more [total]="p.rows.length" [(expanded)]="expanded.performance" />
            </ds-section>
          }

          <!-- BP score distribution -->
          <ds-section [heading]="'analytics.sections.bpScores' | translate">
            <ds-card padding="md">
              <div class="anl__bars">
                @for (b of bpBars(); track b.label) {
                  <div class="anl__bar-row">
                    <div class="anl__bar-label">
                      <ds-chip variant="neutral" size="sm">{{ b.label }}</ds-chip>
                      <span class="anl__bar-meta">{{ b.help | translate }}</span>
                    </div>
                    <div class="anl__bar">
                      <div class="anl__bar-fill"
                           [class.anl__bar-fill--good]="b.tone === 'good'"
                           [class.anl__bar-fill--warn]="b.tone === 'warn'"
                           [class.anl__bar-fill--bad]="b.tone === 'bad'"
                           [style.width.%]="b.pct"></div>
                    </div>
                    <div class="anl__bar-value ds-tabular">{{ b.count }}</div>
                  </div>
                }
                @if (bpTotal() === 0) {
                  <p class="anl__muted">{{ 'common.noData' | translate }}</p>
                }
              </div>
            </ds-card>
          </ds-section>

          <!-- Overdue by department -->
          <ds-section [heading]="'analytics.sections.overdueByUnit' | translate">
            <ds-card padding="none">
              @if (e.overdueByUnit.length === 0) {
                <p class="anl__empty">
                  <ds-icon name="event_available" [size]="32" />
                  <span>{{ 'analytics.empty.overdue' | translate }}</span>
                </p>
              } @else {
                <table class="anl__table">
                  <thead>
                    <tr>
                      <th>{{ 'dashboard.fields.unit' | translate }}</th>
                      <th class="anl__table-num">{{ 'dashboard.metrics.overdue' | translate }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (r of e.overdueByUnit | preview: expanded.overdue(); track r.unitId) {
                      <tr>
                        <td>{{ unitLabel(r.unitId) }}</td>
                        <td class="anl__table-num ds-tabular anl__table-bad">{{ r.overdue }}</td>
                      </tr>
                    }
                  </tbody>
                </table>
              }
            </ds-card>
            <ds-show-more [total]="e.overdueByUnit.length" [(expanded)]="expanded.overdue" />
          </ds-section>

          <!-- Management health (admin only) -->
          @if (isAdmin() && store.management(); as h) {
            <ds-section [heading]="'analytics.sections.managementHealth' | translate"
                        [eyebrow]="('analytics.managementHealth.eyebrow' | translate: { days: h.windowDays, bpDays: h.bpCreatedWindowDays })"
                        class="anl__span2">
              <ds-card padding="none">
                @if (h.managers.length === 0) {
                  <p class="anl__empty">
                    <ds-icon name="manage_accounts" [size]="32" />
                    <span>{{ 'analytics.empty.managers' | translate }}</span>
                  </p>
                } @else {
                  <div class="anl__mh-wrap anl__mh-desktop">
                    <table class="anl__mh">
                      <thead>
                        <tr>
                          <th>{{ 'analytics.managementHealth.cols.manager' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.managementHealth.cols.unpack' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.managementHealth.cols.checkins' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.managementHealth.cols.overdueNoAction' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.managementHealth.cols.split' | translate }}</th>
                          <th class="anl__table-num">{{ 'analytics.managementHealth.cols.bps' | translate }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (m of h.managers | preview: expanded.managers(); track m.email) {
                          <tr>
                            <td class="anl__mh-mgr">
                              <div class="anl__mh-name">{{ m.name || m.email }}</div>
                              <div class="anl__mh-meta">
                                @if (m.systemRole === 'admin') {
                                  <ds-chip variant="priority" token="critical" size="sm">
                                    {{ 'role.system.admin' | translate }}
                                  </ds-chip>
                                }
                                <ds-chip variant="neutral" size="sm">{{ ('role.org.' + m.orgRole) | translate }}</ds-chip>
                                <span>{{ m.email }}</span>
                              </div>
                            </td>
                            <td class="anl__table-num ds-tabular">
                              @if (m.createdTaskCount > 0) {
                                <span [class.anl__table-good]="m.unpackRate >= 0.8"
                                      [class.anl__table-bad]="m.unpackRate < 0.5">
                                  {{ m.unpackRate | percent:'1.0-0' }}
                                </span>
                                <span class="anl__mh-denom">/ {{ m.createdTaskCount }}</span>
                              } @else {
                                <span class="anl__table-muted">—</span>
                              }
                            </td>
                            <td class="anl__table-num ds-tabular">
                              {{ m.avgCheckinsPerWeek | number:'1.1-1' }}
                            </td>
                            <td class="anl__table-num ds-tabular">
                              @if (m.overdueResponsible > 0) {
                                <span [class.anl__table-bad]="m.overdueWithoutAction >= 0.5"
                                      [class.anl__table-warn]="m.overdueWithoutAction >= 0.25 && m.overdueWithoutAction < 0.5">
                                  {{ m.overdueWithoutAction | percent:'1.0-0' }}
                                </span>
                                <span class="anl__mh-denom">/ {{ m.overdueResponsible }}</span>
                              } @else {
                                <span class="anl__table-good">{{ 'analytics.managementHealth.noOverdue' | translate }}</span>
                              }
                            </td>
                            <td class="anl__table-num ds-tabular">
                              {{ m.selfCreated }} / {{ m.received }}
                            </td>
                            <td class="anl__table-num ds-tabular">
                              <span [class.anl__table-good]="m.bpsCreated90d >= h.bpCadenceTarget"
                                    [class.anl__table-warn]="m.bpsCreated90d * 2 >= h.bpCadenceTarget && m.bpsCreated90d < h.bpCadenceTarget"
                                    [class.anl__table-bad]="m.bpsCreated90d * 2 < h.bpCadenceTarget">
                                {{ m.bpsCreated90d }}
                              </span>
                              <span class="anl__mh-denom">/ {{ h.bpCadenceTarget }}</span>
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </div>
                  <div class="anl__mh-mobile">
                    @for (m of h.managers | preview: expanded.managers(); track m.email) {
                      <div class="anl__mh-card">
                        <div class="anl__mh-name">{{ m.name || m.email }}</div>
                        <div class="anl__mh-meta">
                          @if (m.systemRole === 'admin') {
                            <ds-chip variant="priority" token="critical" size="sm">{{ 'role.system.admin' | translate }}</ds-chip>
                          }
                          <ds-chip variant="neutral" size="sm">{{ ('role.org.' + m.orgRole) | translate }}</ds-chip>
                        </div>
                        <div class="anl__mh-email">{{ m.email }}</div>
                        <dl class="anl__mh-grid">
                          <dt>{{ 'analytics.managementHealth.cols.unpack' | translate }}</dt>
                          <dd class="ds-tabular">
                            @if (m.createdTaskCount > 0) {
                              <span [class.anl__table-good]="m.unpackRate >= 0.8"
                                    [class.anl__table-bad]="m.unpackRate < 0.5">
                                {{ m.unpackRate | percent:'1.0-0' }}
                              </span>
                              <span class="anl__mh-denom">/ {{ m.createdTaskCount }}</span>
                            } @else {
                              <span class="anl__table-muted">—</span>
                            }
                          </dd>
                          <dt>{{ 'analytics.managementHealth.cols.checkins' | translate }}</dt>
                          <dd class="ds-tabular">{{ m.avgCheckinsPerWeek | number:'1.1-1' }}</dd>
                          <dt>{{ 'analytics.managementHealth.cols.overdueNoAction' | translate }}</dt>
                          <dd class="ds-tabular">
                            @if (m.overdueResponsible > 0) {
                              <span [class.anl__table-bad]="m.overdueWithoutAction >= 0.5"
                                    [class.anl__table-warn]="m.overdueWithoutAction >= 0.25 && m.overdueWithoutAction < 0.5">
                                {{ m.overdueWithoutAction | percent:'1.0-0' }}
                              </span>
                              <span class="anl__mh-denom">/ {{ m.overdueResponsible }}</span>
                            } @else {
                              <span class="anl__table-good">{{ 'analytics.managementHealth.noOverdue' | translate }}</span>
                            }
                          </dd>
                          <dt>{{ 'analytics.managementHealth.cols.split' | translate }}</dt>
                          <dd class="ds-tabular">{{ m.selfCreated }} / {{ m.received }}</dd>
                          <dt>{{ 'analytics.managementHealth.cols.bps' | translate }}</dt>
                          <dd class="ds-tabular">
                            <span [class.anl__table-good]="m.bpsCreated90d >= h.bpCadenceTarget"
                                  [class.anl__table-warn]="m.bpsCreated90d * 2 >= h.bpCadenceTarget && m.bpsCreated90d < h.bpCadenceTarget"
                                  [class.anl__table-bad]="m.bpsCreated90d * 2 < h.bpCadenceTarget">
                              {{ m.bpsCreated90d }}
                            </span>
                            <span class="anl__mh-denom">/ {{ h.bpCadenceTarget }}</span>
                          </dd>
                        </dl>
                      </div>
                    }
                  </div>
                  <p class="anl__mh-legend">
                    {{ 'analytics.managementHealth.legend' | translate }}
                  </p>
                }
              </ds-card>
              <ds-show-more [total]="h.managers.length" [(expanded)]="expanded.managers" />
            </ds-section>
          }

          <!-- Cross-functional bonuses (admin / manager) -->
          @if (store.bonuses(); as b) {
            @if (b.recent.length > 0) {
              <ds-section [heading]="'analytics.sections.bonuses' | translate"
                          [eyebrow]="b.period"
                          class="anl__span2">
                <ds-card padding="md">
                  <div class="anl__bonus-head">
                    <div class="anl__bonus-total ds-tabular">
                      \${{ b.grandTotal | number:'1.2-2' }}
                    </div>
                    <p class="ds-hint anl__bonus-hint">
                      {{ 'analytics.bonuses.hint' | translate }}
                    </p>
                  </div>
                  <table class="anl__table">
                    <thead>
                      <tr>
                        <th>{{ 'analytics.bonuses.cols.user' | translate }}</th>
                        <th class="anl__table-num">{{ 'analytics.bonuses.cols.records' | translate }}</th>
                        <th class="anl__table-num">{{ 'analytics.bonuses.cols.total' | translate }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (u of b.perUser | preview: expanded.bonuses(); track u.userEmail) {
                        <tr>
                          <td>{{ u.userName || u.userEmail }}</td>
                          <td class="anl__table-num ds-tabular">{{ u.records }}</td>
                          <td class="anl__table-num ds-tabular anl__table-good">
                            \${{ u.total | number:'1.2-2' }}
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </ds-card>
                <ds-show-more [total]="b.perUser.length" [(expanded)]="expanded.bonuses" />
              </ds-section>
            }
          }

          <!-- Kudos leaderboard (admin / manager) -->
          @if (store.kudosBoard(); as k) {
            @if (k.entries.length > 0) {
              <ds-section [heading]="'analytics.sections.kudosLeaderboard' | translate"
                          [eyebrow]="k.period"
                          class="anl__span2">
                <ds-card padding="md">
                  <div class="anl__bonus-head">
                    <div class="anl__bonus-total ds-tabular">{{ k.total }}</div>
                    <p class="ds-hint anl__bonus-hint">
                      {{ 'analytics.kudosLeaderboard.hint' | translate }}
                    </p>
                  </div>
                  <table class="anl__table">
                    <thead>
                      <tr>
                        <th class="anl__table-num">#</th>
                        <th>{{ 'analytics.kudosLeaderboard.cols.user' | translate }}</th>
                        <th class="anl__table-num">{{ 'analytics.kudosLeaderboard.cols.received' | translate }}</th>
                        <th class="anl__table-num">{{ 'analytics.kudosLeaderboard.cols.givers' | translate }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (u of k.entries | preview: expanded.kudos(); track u.userEmail; let idx = $index) {
                        <tr>
                          <td class="anl__table-num ds-tabular ds-caption">{{ idx + 1 }}</td>
                          <td>{{ u.userName || u.userEmail }}</td>
                          <td class="anl__table-num ds-tabular anl__table-good">{{ u.received }}</td>
                          <td class="anl__table-num ds-tabular">{{ u.givers }}</td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </ds-card>
                <ds-show-more [total]="k.entries.length" [(expanded)]="expanded.kudos" />
              </ds-section>
            }
          }

          <!-- Top blockers -->
          <ds-section [heading]="'analytics.sections.topBlockers' | translate" class="anl__span2">
            <ds-card padding="none">
              @if (e.topBlockers.length === 0) {
                <p class="anl__empty">
                  <ds-icon name="block" [size]="32" />
                  <span>{{ 'analytics.empty.blockers' | translate }}</span>
                </p>
              } @else {
                <ul class="anl__list">
                  @for (b of e.topBlockers | preview: expanded.blockers(); track b.taskId) {
                    <li>
                      <div class="anl__list-row">
                        <ds-icon name="block" [size]="18" class="anl__list-icon" />
                        <div class="anl__list-main">
                          <div class="anl__list-title">{{ b.title }}</div>
                          @if (b.unitId) {
                            <div class="anl__list-meta">{{ org.pathOf(b.unitId) }}</div>
                          }
                        </div>
                        <div class="anl__list-deadline ds-tabular">
                          {{ formatDuration(b.blockedSeconds) }}
                        </div>
                      </div>
                    </li>
                  }
                </ul>
              }
            </ds-card>
            <ds-show-more [total]="e.topBlockers.length" [(expanded)]="expanded.blockers" />
          </ds-section>
        </div>
      }
    </div>
  `,
  styles: [`
    .anl {
      padding: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 1.5rem;
      max-width: 1400px; width: 100%; margin-inline: auto;
    }
    @media (min-width: 768px) { .anl { padding: 2rem; } }
    .anl__head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.75rem 1rem; }
    .anl__title { margin: 0.125rem 0 0; }
    .anl__muted { color: var(--text-muted); }
    .anl__error {
      display: flex; align-items: center; gap: 0.5rem;
      color: var(--status-blocked-fg);
    }

    .anl__metrics {
      display: grid;
      grid-template-columns: 1fr;
      gap: 0.75rem;
    }
    @media (min-width: 640px)  { .anl__metrics { grid-template-columns: repeat(3, 1fr); } }
    .anl__metric {
      margin-top: 0.5rem;
      color: var(--text-primary);
    }
    .anl__metric--good { color: var(--status-done-fg); }
    .anl__metric-unit {
      font-size: 0.75rem;
      color: var(--text-muted);
      margin-left: 0.25rem;
      font-family: var(--font-sans);
      font-weight: 400;
    }

    .anl__esc {
      display: flex;
      gap: 0.75rem;
      margin-top: 0.5rem;
    }
    .anl__esc-cell {
      flex: 1;
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 0.125rem;
      padding: 0.5rem 0.625rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 1.125rem;
      color: var(--text-secondary);
    }
    .anl__esc-cell--warn { color: var(--status-review-fg); background: var(--status-review-bg); }
    .anl__esc-cell--bad  { color: var(--status-blocked-fg); background: var(--status-blocked-bg); }

    /* minmax(0, 1fr): a bare 1fr keeps an auto minimum, so nowrap content
       inside a section would push the page wider than the viewport. */
    .anl__body {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 1.5rem;
    }
    @media (min-width: 1024px) { .anl__body { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
    .anl__span2 { grid-column: 1 / -1; }

    /* Bonus section styling */
    .anl__bonus-head {
      display: flex; align-items: baseline; gap: 0.875rem;
      margin-bottom: 0.75rem;
    }
    .anl__bonus-total {
      font-family: var(--font-display);
      font-weight: 700; font-size: 2rem;
      color: var(--accent);
    }
    .anl__bonus-hint { color: var(--text-muted); margin: 0; }

    /* Bars */
    .anl__bars { display: flex; flex-direction: column; gap: 0.75rem; }
    .anl__bar-row {
      display: grid;
      grid-template-columns: 1fr 2.5rem;
      grid-template-areas: "label value" "bar bar";
      align-items: center;
      gap: 0.5rem 0.75rem;
    }
    .anl__bar-row .anl__bar-label { grid-area: label; }
    .anl__bar-row .anl__bar-value { grid-area: value; }
    .anl__bar-row .anl__bar { grid-area: bar; }
    @media (min-width: 640px) {
      .anl__bar-row {
        grid-template-columns: 11rem 1fr 3rem;
        grid-template-areas: "label bar value";
        gap: 0.75rem;
      }
    }
    .anl__bar-label {
      display: flex;
      flex-direction: column;
      gap: 0.125rem;
    }
    .anl__bar-meta { font-size: 0.6875rem; color: var(--text-muted); }
    .anl__bar {
      height: 8px;
      background: var(--surface-sunken);
      border-radius: var(--radius-pill);
      overflow: hidden;
    }
    .anl__bar-fill {
      height: 100%;
      background: var(--text-secondary);
      transition: width var(--motion-base) var(--motion-ease);
    }
    .anl__bar-fill--good { background: var(--status-done-fg); }
    .anl__bar-fill--warn { background: var(--status-review-fg); }
    .anl__bar-fill--bad  { background: var(--status-blocked-fg); }
    .anl__bar-value {
      text-align: right;
      font-family: var(--font-display);
      font-weight: 600;
      font-size: 0.8125rem;
      color: var(--text-primary);
    }

    /* Tables / lists shared with dashboard look */
    .anl__table {
      width: 100%;
      border-collapse: collapse;
      font-size: 0.8125rem;
    }
    .anl__table td { overflow-wrap: anywhere; }
    .anl__table thead th {
      text-align: left;
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.6875rem;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
    }
    .anl__table tbody td {
      padding: 0.5rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .anl__table tbody tr:last-child > * { border-bottom: none; }
    .anl__table tbody tr:last-child td { border-bottom: none; }
    .anl__table-num { text-align: right; }
    .anl__table-bad { color: var(--status-blocked-fg); font-weight: 500; }
    .anl__table-warn { color: var(--status-review-fg); font-weight: 500; }
    .anl__table-good { color: var(--status-done-fg); font-weight: 500; }
    .anl__table-muted { color: var(--text-muted); }

    /* Management-health table */
    .anl__mh-wrap { overflow-x: auto; }
    .anl__mh {
      width: 100%;
      border-collapse: collapse;
      font-size: 0.8125rem;
    }
    .anl__mh thead th {
      text-align: right;
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.6875rem;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      color: var(--text-muted);
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
      white-space: nowrap;
    }
    .anl__mh thead th:first-child { text-align: left; }
    .anl__mh tbody td {
      padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      vertical-align: top;
    }
    .anl__mh tbody tr:last-child > * { border-bottom: none; }
    .anl__mh tbody tr:last-child td { border-bottom: none; }
    .anl__mh-mgr { min-width: 14rem; }
    .anl__mh-name {
      font-size: 0.8125rem;
      font-weight: 500;
      color: var(--text-primary);
    }
    .anl__mh-meta {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      margin-top: 0.25rem;
      font-size: 0.6875rem;
      color: var(--text-muted);
    }
    .anl__mh-denom {
      margin-left: 0.25rem;
      font-size: 0.6875rem;
      color: var(--text-muted);
    }
    .anl__mh-legend {
      padding: 0.5rem 0.875rem 0.625rem;
      margin: 0;
      font-size: 0.6875rem;
      color: var(--text-muted);
      background: var(--surface-sunken);
    }

    .anl__list { list-style: none; margin: 0; padding: 0; }
    .anl__list li + li { border-top: 1px solid var(--border-subtle); }
    .anl__list-row {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      padding: 0.625rem 0.875rem;
    }
    .anl__list-icon { color: var(--status-blocked-fg); flex-shrink: 0; }
    .anl__list-main { flex: 1; min-width: 0; }
    .anl__list-title {
      font-size: 0.8125rem;
      font-weight: 500;
      color: var(--text-primary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .anl__list-meta { font-size: 0.6875rem; color: var(--text-muted); }
    .anl__list-deadline {
      font-size: 0.75rem;
      color: var(--text-secondary);
      white-space: nowrap;
      flex-shrink: 0;
    }

    .anl__mh-desktop { display: none; }
    .anl__mh-mobile { display: flex; flex-direction: column; gap: 0; }
    @media (min-width: 768px) {
      .anl__mh-desktop { display: block; }
      .anl__mh-mobile { display: none; }
    }
    .anl__mh-card {
      padding: 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .anl__mh-card:last-child { border-bottom: none; }
    .anl__mh-card:last-child { border-bottom: none; }
    .anl__mh-card .anl__mh-meta { margin-top: 0.375rem; flex-wrap: wrap; }
    .anl__mh-email {
      font-size: 0.75rem; color: var(--text-muted);
      margin-top: 0.25rem; word-break: break-all;
    }
    .anl__mh-grid {
      display: grid; grid-template-columns: 1fr auto; gap: 0.375rem 0.75rem;
      margin: 0.75rem 0 0; font-size: 0.8125rem;
    }
    .anl__mh-grid dt {
      color: var(--text-muted); font-size: 0.6875rem; text-transform: uppercase;
      letter-spacing: 0.06em; align-self: center;
      font-family: var(--font-compact-narrow);
    }
    .anl__mh-grid dd { margin: 0; text-align: right; color: var(--text-primary); }

    .anl__empty {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 0.5rem;
      padding: 2rem 1rem;
      color: var(--text-muted);
      font-size: 0.8125rem;
    }

    /* ── Cockpit: workload heatmap ─────────────────────────────── */
    .anl__hint { margin: 0 0 0.75rem; color: var(--text-muted); }
    .anl__load { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.5rem; }
    /* Two levels, on every width: who and their numbers on top, the gauge
       on its own full-width line below. The bar used to be a middle column
       between the name and the counters, and every row is its own grid — so
       the counters column, which is content-sized and holds one to three
       numbers depending on the person, moved the bar's start and end from
       row to row and the gauges could not be read against each other. */
    .anl__load-row {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      grid-template-areas:
        "head"
        "counts"
        "bar";
      gap: 0.375rem;
      padding: 0.625rem 0.75rem;
      border-radius: var(--radius-md);
      background: var(--surface-canvas);
    }
    .anl__load-head   { grid-area: head; }
    .anl__load-counts { grid-area: counts; }
    .anl__load-bar    { grid-area: bar; }
    @media (min-width: 768px) {
      .anl__load-row {
        grid-template-columns: minmax(0, 1fr) auto;
        grid-template-areas:
          "head counts"
          "bar  bar";
        align-items: center;
        gap: 0.5rem 0.75rem;
      }
    }
    .anl__load-row--warn { background: var(--status-review-bg); }
    .anl__load-row--bad  { background: var(--status-blocked-bg); }
    .anl__load-head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; min-width: 0; }
    .anl__load-name { display: flex; flex-direction: column; min-width: 0; flex: 1; }
    .anl__load-name > span:first-child {
      font-weight: 500; color: var(--text-primary);
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .anl__load-link {
      text-decoration: none; color: inherit;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .anl__load-link:hover { color: var(--accent); }
    .anl__load-link:hover > span:first-child { color: var(--accent); }
    .anl__load-pos { color: var(--text-muted); }
    .anl__load-bar {
      height: 8px;
      background: var(--surface-sunken);
      border-radius: 999px;
      overflow: hidden;
    }
    .anl__load-fill {
      height: 100%;
      background: var(--accent);
      transition: width var(--motion-base) var(--motion-ease);
    }
    .anl__load-row--warn .anl__load-fill { background: var(--status-review-fg); }
    .anl__load-row--bad  .anl__load-fill { background: var(--status-blocked-fg); }
    .anl__load-counts {
      display: inline-flex; flex-wrap: wrap; gap: 0.5rem 0.875rem;
      align-items: center; justify-content: flex-end;
    }
    .anl__load-count { display: inline-flex; flex-direction: column; align-items: flex-end; gap: 0.0625rem; }
    .anl__load-count > .ds-tabular { font-weight: 600; color: var(--text-primary); }
    .anl__load-count > .ds-caption { color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.04em; }
    .anl__load-count--warn > .ds-tabular { color: var(--status-review-fg); }
    .anl__load-count--bad  > .ds-tabular { color: var(--status-blocked-fg); }

    /* ── Cockpit: performance ranking ───────────────────────────── */
    .anl__perf-head { padding: 0.75rem 0.875rem 0.25rem; }
    .anl__table--compact th, .anl__table--compact td { padding: 0.5rem 0.75rem; }
    .anl__perf-name { font-weight: 500; color: var(--text-primary); }
    .anl__perf-low td { opacity: 0.5; }
    .anl__perf-mobile { list-style: none; margin: 0; padding: 0.5rem; display: flex; flex-direction: column; gap: 0.5rem; }
    .anl__perf-mobile dl.anl__perf-dl {
      margin: 0.5rem 0 0;
      display: grid; grid-template-columns: auto 1fr;
      gap: 0.25rem 0.75rem;
      font-size: 0.8125rem;
    }
    .anl__perf-mobile dl.anl__perf-dl dt { color: var(--text-muted); }
    .anl__perf-mobile dl.anl__perf-dl dd { margin: 0; text-align: right; color: var(--text-primary); }
    .anl__perf-sub { color: var(--text-muted); }
    .anl__desktop { display: none; }
    .anl__mobile { display: block; }
    @media (min-width: 768px) {
      .anl__desktop { display: block; overflow-x: auto; }
      .anl__mobile { display: none; }
    }

    /* ── Cockpit: 6-month trends ─────────────────────────────────── */
    .anl__trends {
      display: grid;
      grid-template-columns: 1fr;
      gap: 0.875rem 1rem;
    }
    @media (min-width: 640px) {
      .anl__trends { grid-template-columns: repeat(2, 1fr); }
    }
    @media (min-width: 1024px) {
      .anl__trends { grid-template-columns: repeat(5, 1fr); }
    }
    .anl__trend {
      display: flex; flex-direction: column; gap: 0.25rem;
      padding: 0.625rem;
      background: var(--surface-canvas);
      border-radius: var(--radius-sm);
      min-width: 0;
    }
    .anl__trend-head {
      display: flex; align-items: baseline; justify-content: space-between;
      gap: 0.5rem;
    }
    .anl__trend-head > .ds-caption { color: var(--text-muted); }
    .anl__trend-latest {
      font-weight: 600; font-size: 0.9375rem; color: var(--text-primary);
    }
    .anl__trend-svg {
      width: 100%; height: 56px;
      display: block;
    }
    .anl__trend-bar {
      transition: opacity var(--motion-fast) var(--motion-ease);
    }
    .anl__trend-bar--good    { fill: var(--status-done-fg); }
    .anl__trend-bar--neutral { fill: var(--text-secondary); opacity: 0.6; }
    .anl__trend-bar--bad     { fill: var(--status-blocked-fg); }
    .anl__trend-axis {
      display: grid;
      grid-template-columns: repeat(var(--n, 6), 1fr);
      font-size: 0.6875rem;
      color: var(--text-muted);
      text-align: center;
      letter-spacing: 0.04em;
      text-transform: uppercase;
    }
    .anl__trend-axis > span { white-space: nowrap; overflow: hidden; }
    .anl__trend-axis-now { color: var(--accent); font-weight: 600; }
  `]
})
export class AnalyticsComponent implements OnInit {
  readonly store = inject(AnalyticsStore);
  readonly org = inject(OrgStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  /** Server error codes with a dictionary entry; anything else falls back to
   *  the generic message instead of rendering a raw i18n key. */
  private static readonly KNOWN_ERRORS = new Set(['load_failed']);
  protected errorKey(code: string): string {
    return 'analytics.errors.' + (AnalyticsComponent.KNOWN_ERRORS.has(code) ? code : 'load_failed');
  }
  private readonly session = inject(SessionStore);

  readonly isAdmin = computed(() => this.session.isSystemAdmin());

  protected readonly protocolOpen = signal(false);
  protected readonly expanded = {
    workload: signal(false),
    performance: signal(false),
    overdue: signal(false),
    managers: signal(false),
    bonuses: signal(false),
    kudos: signal(false),
    blockers: signal(false),
  };
  protected openProtocol(): void { this.protocolOpen.set(true); }
  protected closeProtocol(): void { this.protocolOpen.set(false); }

  readonly bpTotal = computed(() => {
    const e = this.store.exec();
    if (!e) return 0;
    const b = e.bpScoreDistribution;
    return b['0_3'] + b['4_6'] + b['7'];
  });

  readonly bpBars = computed(() => {
    const e = this.store.exec();
    if (!e) return [];
    const b = e.bpScoreDistribution;
    const total = Math.max(1, this.bpTotal());
    const buckets = [
      { label: '7 / 7', help: 'analytics.bpHelp.full',    count: b['7'],   tone: 'good' as const },
      { label: '4–6',  help: 'analytics.bpHelp.partial', count: b['4_6'], tone: 'warn' as const },
      { label: '0–3',  help: 'analytics.bpHelp.thin',    count: b['0_3'], tone: 'bad'  as const }
    ];
    return buckets.map((row) => ({ ...row, pct: (row.count / total) * 100 }));
  });

  /** A department name for a bucket id, or the "unassigned" label for the empty
   *  bucket — tasks with no owning department, which is a number worth seeing
   *  rather than dropping from the chart. */
  unitLabel(unitId: string): string {
    return unitId ? this.org.pathOf(unitId) : this.translate.instant('analytics.unassignedUnit');
  }

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe();
    this.store.loadExec().subscribe();
    if (this.isAdmin()) {
      this.store.loadManagement().subscribe({ error: () => {/* server is authoritative; failure leaves the section empty */} });
    }
    // Bonuses are admin/manager-gated server-side. Silent on error so a
    // dev environment without the collection just hides the section.
    this.store.loadBonuses().subscribe({ error: () => {/* hide silently */} });
    this.store.loadKudosBoard().subscribe({ error: () => {/* hide silently */} });
    // Cockpit views — server filters per-person rows by visibility.
    this.store.loadWorkload().subscribe({ error: () => {/* hide silently */} });
    this.store.loadPerformance().subscribe({ error: () => {/* hide silently */} });
    this.store.loadTrends().subscribe({ error: () => {/* hide silently */} });
  }

  /** Renderable bar+latest tuples for the 5 trend charts. Each chart
   *  auto-scales to its own max so closures (count) and on-time rate
   *  (0..1) both fill the box. Empty months render as a tiny floor
   *  bar so the axis stays readable. */
  protected readonly trendCharts = computed(() => {
    this.i18n.lang(); // the "days" suffix is translated below
    const t = this.store.trends();
    if (!t) return [];
    return [
      { key: 'closures',     label: 'analytics.trends.closures',    tone: 'good' as const, values: t.closures,     format: 'count'   as const },
      { key: 'onTimeRate',   label: 'analytics.trends.onTime',      tone: 'good' as const, values: t.onTimeRate,   format: 'percent' as const },
      { key: 'avgClose',     label: 'analytics.trends.avgClose',    tone: 'neutral' as const, values: t.avgCloseDays, format: 'days'  as const },
      { key: 'escalations',  label: 'analytics.trends.escalations', tone: 'bad'  as const, values: t.escalations,  format: 'count'   as const },
      { key: 'reopened',     label: 'analytics.trends.reopened',    tone: 'bad'  as const, values: t.reopened,     format: 'count'   as const },
    ].map((c) => {
      const max = Math.max(0.0001, ...c.values);
      const n = c.values.length;
      // viewBox is 240×60; leave 2px gutters on x-axis, 4px floor.
      const innerW = 240;
      const slot = innerW / Math.max(1, n);
      const barW = Math.max(4, slot - 4);
      const bars = c.values.map((v, i) => {
        const ratio = v / max;
        const h = Math.max(2, Math.round(ratio * 52));
        const y = 56 - h;
        const x = Math.round(i * slot + (slot - barW) / 2);
        return { x, y, w: Math.round(barW), h };
      });
      const last = c.values[c.values.length - 1] ?? 0;
      let latest = '—';
      if (n > 0) {
        if (c.format === 'percent') latest = `${Math.round(last * 100)}%`;
        else if (c.format === 'days') latest = this.translate.instant('common.duration.days', { n: last.toFixed(1) });
        else latest = String(last);
      }
      return { key: c.key, label: c.label, tone: c.tone, bars, latest };
    });
  });

  /** Render "2026-04" as "Apr". Uses the user's locale via Intl;
   *  matches what Angular's date pipe does for 'MMM' but works on a
   *  bare YYYY-MM string without re-parsing as a full date. */
  protected formatMonthShort(ym: string): string {
    const [y, m] = ym.split('-').map(Number);
    if (!y || !m) return ym;
    return new Date(y, m - 1, 1).toLocaleString(undefined, { month: 'short' });
  }

  /** Workload bar fill — relative to the most-loaded peer so the
   *  heatmap stays meaningful for both small and big teams. Returns
   *  a number in [4, 100]; the floor keeps an empty bar from being
   *  invisible on a "no work yet" row. */
  protected loadPct(p: { loadScore: number }, all: { loadScore: number }[]): number {
    const max = Math.max(1, ...all.map((x) => x.loadScore));
    const pct = (p.loadScore / max) * 100;
    return Math.max(4, Math.round(pct));
  }

  /** Tone class for a workload row — top quartile = bad, second = warn,
   *  rest = neutral. Pure visual; the LoadScore itself is hidden. */
  protected loadToneClass(p: { loadScore: number }, all: { loadScore: number }[]): string {
    if (all.length === 0) return '';
    const max = Math.max(1, ...all.map((x) => x.loadScore));
    const ratio = p.loadScore / max;
    if (ratio >= 0.75) return 'anl__load-row--bad';
    if (ratio >= 0.5)  return 'anl__load-row--warn';
    return '';
  }

  /** Compact human-friendly duration: "3 d 4 h", "5 h 12 min", "47 min".
   *  Caller passes seconds. Units come from common.duration.*. */
  formatDuration(seconds: number): string {
    const t = (k: string, n: number) => this.translate.instant('common.duration.' + k, { n });
    if (!seconds || seconds < 60) return this.translate.instant('common.duration.underMinute');
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const mins = Math.floor((seconds % 3600) / 60);
    if (days > 0) return `${t('days', days)} ${t('hours', hours)}`;
    if (hours > 0) return `${t('hours', hours)} ${t('minutes', mins)}`;
    return t('minutes', mins);
  }
}
