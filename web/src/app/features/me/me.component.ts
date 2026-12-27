import { Component, OnInit, afterRenderEffect, computed, inject, signal } from '@angular/core';
import { DatePipe, DecimalPipe, PercentPipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { MeStore } from '../../state/me.store';
import { SessionStore } from '../../state/session.store';
import { VacationsStore } from '../../state/vacations.store';
import { TelegramStore } from '../../state/telegram.store';
import { AuthService } from '../../core/auth.service';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { ThemeService, ThemeMode } from '../../core/theme.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { Language, LANGUAGE_SHORT, SUPPORTED_LANGUAGES } from '../../core/i18n/language';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { LeaveBalanceComponent } from './leave-balance.component';
import { TelegramConnectComponent } from './telegram-connect.component';
import { TimeReportComponent } from '../time-report/time-report.component';

import { CardComponent } from '../../../ui/primitives/card.component';
import { scrollIntoView } from '../../../ui/scroll';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { FieldHelpService } from '../../../ui/primitives/field-help.service';

@Component({
  selector: 'op-me',
  standalone: true,
  imports: [
    DatePipe, DecimalPipe, PercentPipe, FormsModule, RouterLink, TranslateModule,
    CardComponent, ButtonComponent, ChipComponent, IconComponent, SectionComponent,
    EyebrowComponent, TaskPanelComponent, LeaveBalanceComponent, TelegramConnectComponent, TimeReportComponent
  ],
  template: `
<div class="me">
  @if (store.data(); as d) {

    <!-- ── Profile header ───────────────────────────────────── -->
    <header class="me__head">
      <div class="me__avatar" aria-hidden="true">{{ initials() }}</div>
      <div class="me__head-main">
        <ds-eyebrow domain="overview" scope="personal" />
        <h1 class="ds-h1 me__name">{{ d.profile.name }}</h1>
        <p class="me__email">{{ d.profile.email }}</p>
        <div class="me__chips">
          @if (d.profile.systemRole === 'admin') {
            <ds-chip variant="priority" token="critical" size="sm">
              {{ 'role.system.admin' | translate }}
            </ds-chip>
          }
        </div>
        <!-- Profile facts: sentence case with an icon each, the text in one
             span so a long post wraps as a paragraph next to its icon. -->
        @if (d.profile.position) {
          <div class="me__head-meta">
            <ds-icon name="work" [size]="16" />
            <span>{{ d.profile.position }}@if (d.profile.department) {<span class="me__head-dept"> · {{ d.profile.department }}</span>}</span>
          </div>
        } @else if (d.profile.department) {
          <div class="me__head-meta">
            <ds-icon name="apartment" [size]="16" />
            <span>{{ d.profile.department }}</span>
          </div>
        }
        @if (d.profile.managerName) {
          <div class="me__head-meta">
            <ds-icon name="supervisor_account" [size]="16" />
            <span>{{ 'me.manager' | translate }}: {{ d.profile.managerName }}</span>
          </div>
        }
        @if (d.profile.hireDate) {
          <div class="me__head-meta">
            <ds-icon name="event_available" [size]="16" />
            <span>{{ 'me.tenure' | translate: { years: tenureYears(d.profile.tenureDays), months: tenureMonths(d.profile.tenureDays) } }}<span class="me__head-sep"> · </span>{{ 'me.hiredAt' | translate }} {{ d.profile.hireDate | date:'d MMM yyyy' }}</span>
          </div>
        }
        @if (d.profile.birthDate) {
          <div class="me__head-meta">
            <ds-icon name="cake" [size]="16" />
            <span>{{ d.profile.birthDate | date:'d MMM' }}</span>
          </div>
        }
      </div>
      <div class="me__head-settings">
        <button type="button" class="me__settings-btn"
          (click)="settingsOpen.set(!settingsOpen())"
          [attr.aria-expanded]="settingsOpen()">
          <ds-icon [name]="settingsOpen() ? 'expand_less' : 'settings'" [size]="18" />
          {{ 'me.settings' | translate }}
        </button>
      </div>
    </header>

    @if (settingsOpen()) {
      <ds-card class="me__settings-card" padding="md">
        <div class="me__settings-row">
          <div>
            <div class="ds-caption">{{ 'theme.label' | translate }}</div>
            <div class="me__seg" role="radiogroup">
              @for (m of themeModes; track m) {
                <button type="button" role="radio"
                        [attr.aria-checked]="theme.mode() === m"
                        class="me__seg-btn"
                        [class.me__seg-btn--active]="theme.mode() === m"
                        (click)="theme.setMode(m)">
                  <ds-icon [name]="themeIcon(m)" [size]="14" />
                  {{ ('theme.' + m) | translate }}
                </button>
              }
            </div>
          </div>
          <div>
            <div class="ds-caption">{{ 'language.label' | translate }}</div>
            <div class="me__seg" role="radiogroup">
              @for (l of languages; track l) {
                <button type="button" role="radio"
                        [attr.aria-checked]="i18n.lang() === l"
                        class="me__seg-btn"
                        [class.me__seg-btn--active]="i18n.lang() === l"
                        (click)="i18n.setLang(l)">{{ langShort[l] }}</button>
              }
            </div>
          </div>
          <div>
            <div class="ds-caption">{{ 'fieldHints.label' | translate }}</div>
            <div class="me__seg" role="radiogroup">
              @for (on of hintModes; track on) {
                <button type="button" role="radio"
                        [attr.aria-checked]="fieldHelp.enabled() === on"
                        class="me__seg-btn"
                        [class.me__seg-btn--active]="fieldHelp.enabled() === on"
                        (click)="fieldHelp.setEnabled(on)">
                  <ds-icon [name]="on ? 'info' : 'block'" [size]="14" />
                  {{ (on ? 'fieldHints.on' : 'fieldHints.off') | translate }}
                </button>
              }
            </div>
          </div>
        </div>
        <div class="me__settings-row">
          <ds-button variant="secondary" size="sm" routerLink="/change-password">
            <ds-icon ds-button-leading name="lock_reset" [size]="16" />
            {{ 'me.changePassword' | translate }}
          </ds-button>
          <ds-button variant="ghost" size="sm" (click)="logout()">
            <ds-icon ds-button-leading name="logout" [size]="16" />
            {{ 'auth.logout' | translate }}
          </ds-button>
        </div>
      </ds-card>

      <!-- ── Telegram — hidden entirely when no bot is configured ── -->
      @if (tg.data()?.enabled) {
        <ds-section id="telegram" [heading]="'telegram.connect.heading' | translate">
          <op-telegram-connect [email]="d.profile.email" />
        </ds-section>
      }
    }

    <!-- ── Metrics tiles ────────────────────────────────────── -->
    <div class="me__tiles">
      <!-- A real anchor around the card, so the tile is focusable and
           announced as a link — a routerLink on <ds-card> is neither. -->
      <a class="me__tile-link" routerLink="/my-tasks">
        <ds-card class="me__tile" padding="sm">
          <div class="me__tile-label ds-caption">{{ 'me.metrics.inProgress' | translate }}</div>
          <div class="me__tile-value ds-metric ds-tabular">{{ d.metrics.openInProgress }}</div>
        </ds-card>
      </a>
      <ds-card class="me__tile" padding="sm">
        <div class="me__tile-label ds-caption">{{ 'me.metrics.inReview' | translate }}</div>
        <div class="me__tile-value ds-metric ds-tabular">{{ d.metrics.inReview }}</div>
      </ds-card>
      <ds-card class="me__tile" padding="sm" [class.me__tile--bad]="d.metrics.overdue > 0">
        <div class="me__tile-label ds-caption">{{ 'me.metrics.overdue' | translate }}</div>
        <div class="me__tile-value ds-metric ds-tabular">{{ d.metrics.overdue }}</div>
      </ds-card>
      <ds-card class="me__tile me__tile--good" padding="sm">
        <div class="me__tile-label ds-caption">{{ 'me.metrics.doneThisMonth' | translate }}</div>
        <div class="me__tile-value ds-metric ds-tabular">{{ d.metrics.doneThisMonth }}</div>
      </ds-card>
      @if (d.metrics.createdTaskCount > 0) {
        <ds-card class="me__tile" padding="sm">
          <div class="me__tile-label ds-caption">{{ 'me.metrics.unpackRate' | translate }}</div>
          <div class="me__tile-value ds-tabular">
            {{ d.metrics.unpackRate | percent:'1.0-0' }}
          </div>
          <div class="ds-caption me__tile-sub">/ {{ d.metrics.createdTaskCount }}</div>
        </ds-card>
      }
      <ds-card class="me__tile" padding="sm">
        <div class="me__tile-label ds-caption">{{ 'me.metrics.checkinsThisWeek' | translate }}</div>
        <div class="me__tile-value ds-metric ds-tabular">{{ d.metrics.checkinsThisWeek }}</div>
      </ds-card>
    </div>

    <!-- ── Time logged on tasks over a period ─────────────────── -->
    <op-time-report id="time" />

    <!-- ── Achievements ─────────────────────────────────────── -->
    @if (d.achievements.length) {
      <ds-section [heading]="'me.achievements.title' | translate">
        <ds-card>
          <p class="me__hint ds-hint">{{ 'me.achievements.hint' | translate }}</p>
          <div class="me__ach-grid">
            @for (a of d.achievements; track a.code) {
              <div class="me__ach"
                [class.me__ach--unlocked]="a.unlocked"
                [class.me__ach--bronze]="a.tier === 'bronze'"
                [class.me__ach--silver]="a.tier === 'silver'"
                [class.me__ach--gold]="a.tier === 'gold'"
                [title]="(a.titleKey | translate) + ' · ' + (('me.achievements.progress.' + (a.unit || 'count')) | translate: { progress: a.progress, target: a.target })">
                <div class="me__ach-icon">
                  <ds-icon [name]="a.icon" [size]="22" />
                </div>
                <div class="me__ach-title">{{ a.titleKey | translate }}</div>
                @if (a.unlocked) {
                  <div class="ds-caption me__ach-progress me__ach-progress--done">
                    {{ 'me.achievements.unlocked' | translate }}
                  </div>
                } @else {
                  <div class="ds-caption me__ach-progress ds-tabular">
                    {{ ('me.achievements.progress.' + (a.unit || 'count')) | translate: { progress: a.progress, target: a.target } }}
                  </div>
                }
              </div>
            }
          </div>
        </ds-card>
      </ds-section>
    }

    <!-- ── Kudos rank (this month) ─────────────────────────── -->
    @if (d.myKudos && d.myKudos.rank > 0) {
      <ds-section [heading]="'me.kudosRank.title' | translate">
        <ds-card>
          <div class="me__bonus-summary">
            <div class="me__bonus-total ds-tabular">#{{ d.myKudos.rank }}</div>
            <div class="ds-caption me__bonus-period">
              {{ 'me.kudosRank.among' | translate: { ranked: d.myKudos.ranked, period: d.myKudos.period } }}
            </div>
          </div>
          <p class="me__hint ds-hint">
            {{ 'me.kudosRank.detail' | translate: { received: d.myKudos.total, givers: d.myKudos.givers } }}
          </p>
        </ds-card>
      </ds-section>
    }

    <!-- ── Cross-functional bonuses (this month) ───────────── -->
    @if (d.bonuses && d.bonuses.entries.length > 0) {
      <ds-section [heading]="'me.bonuses.title' | translate">
        <ds-card>
          <p class="me__hint ds-hint">{{ 'me.bonuses.hint' | translate }}</p>
          <div class="me__bonus-summary">
            <div class="me__bonus-total ds-tabular">
              \${{ d.bonuses.total | number:'1.2-2' }}
            </div>
            <div class="ds-caption me__bonus-period">{{ d.bonuses.period }}</div>
          </div>
          <ul class="me__list me__list--compact">
            @for (b of d.bonuses.entries; track b.id) {
              <li>
                <div class="me__list-row">
                  <ds-icon name="paid" [size]="20" class="me__bonus-icon" />
                  <div class="me__list-main">
                    <div class="me__list-title">{{ b.taskTitle }}</div>
                    <div class="ds-hint me__list-meta">
                      \${{ b.baseBonus | number:'1.0-0' }}
                      ÷ {{ b.sharedAmong }}
                      × {{ b.multiplier | number:'1.2-2' }}
                      @if (b.zones.length > 0) {
                        · {{ b.zones.join(', ') }}
                      }
                      · {{ b.earnedAt | date:'d MMM' }}
                    </div>
                  </div>
                  <div class="me__bonus-amount ds-tabular">
                    +\${{ b.effective | number:'1.2-2' }}
                  </div>
                </div>
              </li>
            }
          </ul>
        </ds-card>
      </ds-section>
    }

    <!-- ── Two-column layout ───────────────────────────────── -->
    <div class="me__cols">

      <!-- LEFT COLUMN -->
      <div class="me__col">
        <!-- Upcoming deadlines -->
        <ds-section [heading]="'me.sections.upcoming' | translate">
          <ds-card>
            @if (d.upcomingDeadlines.length === 0) {
              <p class="me__empty">
                <ds-icon name="event_available" [size]="32" />
                <span>{{ 'me.empty.deadlines' | translate }}</span>
              </p>
            } @else {
              <ul class="me__list">
                @for (it of d.upcomingDeadlines; track it.taskId) {
                  <li>
                    <button type="button" class="me__list-row" (click)="openTask(it.taskId)">
                      <ds-chip variant="status" [token]="it.status" size="sm">
                        {{ ('task.status.' + it.status) | translate }}
                      </ds-chip>
                      <div class="me__list-main">
                        <div class="me__list-title">{{ it.title }}</div>
                      </div>
                      <div class="me__list-deadline ds-tabular"
                        [class.me__list-deadline--bad]="it.isOverdue">
                        {{ it.deadline | date:'d MMM' }}
                      </div>
                    </button>
                  </li>
                }
              </ul>
            }
          </ds-card>
        </ds-section>

        <!-- Vacation + sick balance + request/report flows. -->
        <op-me-leave />

        <!-- Birthdays this week — visible to all -->
        @if (d.birthdaysThisWeek.length > 0) {
          <ds-section [heading]="'me.sections.birthdays' | translate">
            <ds-card>
              <ul class="me__list me__list--compact">
                @for (b of d.birthdaysThisWeek; track b.email) {
                  <li>
                    <div class="me__list-row">
                      <ds-icon name="cake" [size]="16" class="me__bday-icon" />
                      <div class="me__list-main">
                        <div class="me__list-title">{{ b.name }}</div>
                        <div class="ds-hint me__list-meta">
                          {{ b.date | date:'d MMM' }}
                          <span class="me__head-sep">·</span>
                          @if (b.daysOff === 0) {
                            <strong class="me__bday-today">{{ 'me.bday.today' | translate }}</strong>
                          } @else if (b.daysOff === 1) {
                            {{ 'me.bday.tomorrow' | translate }}
                          } @else {
                            {{ 'me.bday.inDays' | translate: { days: b.daysOff } }}
                          }
                        </div>
                      </div>
                    </div>
                  </li>
                }
              </ul>
            </ds-card>
          </ds-section>
        }

        <!-- Recent kudos for me -->
        @if (d.recentKudos.length > 0) {
          <ds-section [heading]="'me.sections.kudos' | translate">
            <ds-card>
              <ul class="me__list">
                @for (k of d.recentKudos; track k.taskId + k.at) {
                  <li>
                    <div class="me__kudos-item">
                      <ds-icon name="favorite" [size]="14" class="me__kudos-icon" />
                      <div class="me__kudos-body">
                        <p class="me__kudos-text">{{ k.text }}</p>
                        <div class="ds-hint me__list-meta">
                          {{ k.authorName || k.author }}
                          <span class="me__head-sep">·</span>
                          <button type="button" class="me__link" (click)="openTask(k.taskId)">{{ k.taskTitle }}</button>
                          <span class="me__head-sep">·</span>
                          {{ k.at | date:'d MMM' }}
                        </div>
                      </div>
                    </div>
                  </li>
                }
              </ul>
            </ds-card>
          </ds-section>
        }
      </div>

      <!-- RIGHT COLUMN -->
      <div class="me__col">
        <!-- Manager zone (only when processRoles non-empty) -->
        @if (d.managerZone; as mz) {
          <ds-section [heading]="'me.sections.zone' | translate">
            <ds-card>
              <div class="me__zone-tiles">
                <div class="me__zone-tile">
                  <div class="ds-caption">{{ 'me.zone.open' | translate }}</div>
                  <div class="ds-metric ds-tabular">{{ mz.openInZone }}</div>
                </div>
                <div class="me__zone-tile" [class.me__tile--bad]="mz.overdueInZone > 0">
                  <div class="ds-caption">{{ 'me.zone.overdue' | translate }}</div>
                  <div class="ds-metric ds-tabular">{{ mz.overdueInZone }}</div>
                </div>
                <div class="me__zone-tile" [class.me__tile--warn]="mz.noCheckinInZone > 0">
                  <div class="ds-caption">{{ 'me.zone.noCheckin' | translate }}</div>
                  <div class="ds-metric ds-tabular">{{ mz.noCheckinInZone }}</div>
                </div>
              </div>

              @if (mz.zoneEmployees.length > 0) {
                <div class="me__zone-emp-list">
                  <div class="ds-caption me__zone-emp-title">{{ 'me.zone.team' | translate }}</div>
                  <ul class="me__list me__list--compact">
                    @for (e of mz.zoneEmployees; track e.email) {
                      <li>
                        <a class="me__list-row me__list-row--clickable"
                          [routerLink]="['/work', 'board']"
                          [queryParams]="{ q: e.email }">
                          <div class="me__list-main">
                            <div class="me__list-title">{{ e.name || e.email }}</div>
                            <div class="ds-hint me__list-meta">{{ e.email }}</div>
                          </div>
                          <div class="me__zone-emp-counts ds-tabular">
                            <span>{{ e.openTasks }}</span>
                            @if (e.overdueTasks > 0) {
                              <span class="me__zone-emp-overdue">{{ e.overdueTasks }}</span>
                            }
                          </div>
                        </a>
                      </li>
                    }
                  </ul>
                </div>
              }
            </ds-card>
          </ds-section>
        }

        <!-- My runs -->
        @if (d.myRuns.length > 0) {
          <ds-section [heading]="'me.sections.runs' | translate">
            <ds-card>
              <ul class="me__list">
                @for (r of d.myRuns; track r.id) {
                  <li>
                    <a class="me__list-row" [routerLink]="['/runs', r.id]">
                      <ds-chip variant="neutral" size="sm">
                        {{ ('playbooks.runs.status.' + r.status) | translate }}
                      </ds-chip>
                      <div class="me__list-main">
                        <div class="me__list-title">{{ r.name }}</div>
                        <div class="ds-hint me__list-meta">
                          {{ r.startDate | date:'d MMM' }}
                          <span class="me__head-sep">·</span>
                          {{ 'me.runs.myCount' | translate: { open: r.myOpen, done: r.myDone } }}
                        </div>
                      </div>
                    </a>
                  </li>
                }
              </ul>
            </ds-card>
          </ds-section>
        }

        <!-- Escalations -->
        @if (d.escalations.iInitiated.length > 0 || d.escalations.onMe.length > 0) {
          <ds-section [heading]="'me.sections.escalations' | translate">
            <ds-card>
              <p class="me__hint ds-hint">{{ 'me.escalations.hint' | translate }}</p>
              @if (d.escalations.onMe.length > 0) {
                <div class="ds-caption me__sub-title">{{ 'me.escalations.onMe' | translate }}</div>
                <p class="me__hint me__hint--sub ds-hint">{{ 'me.escalations.onMeHint' | translate }}</p>
                <ul class="me__list me__list--compact">
                  @for (e of d.escalations.onMe; track e.taskId + e.at) {
                    <li>
                      <button type="button" class="me__list-row" (click)="openTask(e.taskId)">
                        <ds-chip variant="status" token="blocked" size="sm"
                          [title]="('me.escalations.levelHint.L' + e.level) | translate">L{{ e.level }}</ds-chip>
                        <div class="me__list-main">
                          <div class="me__list-title">{{ e.taskTitle }}</div>
                          <div class="ds-hint me__list-meta">{{ e.reason }}</div>
                        </div>
                        <div class="ds-hint ds-tabular">{{ e.at | date:'d MMM' }}</div>
                      </button>
                    </li>
                  }
                </ul>
              }
              @if (d.escalations.iInitiated.length > 0) {
                <div class="ds-caption me__sub-title">{{ 'me.escalations.iInitiated' | translate }}</div>
                <p class="me__hint me__hint--sub ds-hint">{{ 'me.escalations.iInitiatedHint' | translate }}</p>
                <ul class="me__list me__list--compact">
                  @for (e of d.escalations.iInitiated; track e.taskId + e.at) {
                    <li>
                      <button type="button" class="me__list-row" (click)="openTask(e.taskId)">
                        <ds-chip variant="neutral" size="sm"
                          [title]="('me.escalations.levelHint.L' + e.level) | translate">L{{ e.level }}</ds-chip>
                        <div class="me__list-main">
                          <div class="me__list-title">{{ e.taskTitle }}</div>
                          <div class="ds-hint me__list-meta">{{ e.reason }}</div>
                        </div>
                        <div class="ds-hint ds-tabular">{{ e.at | date:'d MMM' }}</div>
                      </button>
                    </li>
                  }
                </ul>
              }
            </ds-card>
          </ds-section>
        }

        <!-- My learning notes -->
        @if (d.myLearnings.length > 0) {
          <ds-section [heading]="'me.sections.learnings' | translate">
            <ds-card>
              <ul class="me__list">
                @for (l of d.myLearnings; track l.taskId) {
                  <li>
                    <button type="button" class="me__list-row" (click)="openTask(l.taskId)">
                      <ds-icon name="school" [size]="16" class="me__learn-icon" />
                      <div class="me__list-main">
                        <div class="me__list-title">{{ l.note }}</div>
                        <div class="ds-hint me__list-meta">
                          {{ l.taskTitle }}
                          <span class="me__head-sep">·</span>
                          {{ l.at | date:'d MMM' }}
                        </div>
                      </div>
                    </button>
                  </li>
                }
              </ul>
            </ds-card>
          </ds-section>
        }
      </div>
    </div>

  } @else if (store.loading()) {
    <div class="me__loading">
      <ds-icon name="hourglass_empty" [size]="32" />
    </div>
  } @else if (store.error()) {
    <ds-card padding="none">
      <div class="me__error">
        <ds-icon name="error_outline" [size]="32" />
        <p>{{ 'me.loadError' | translate }}</p>
        <ds-button variant="secondary" size="sm" (click)="store.load().subscribe()">
          <ds-icon ds-button-leading name="refresh" [size]="16" />
          {{ 'common.retry' | translate }}
        </ds-button>
      </div>
    </ds-card>
  }
</div>

@if (openTaskId()) {
  <op-task-panel [taskId]="openTaskId()!" (close)="panel.close()" />
}
  `,
  styles: [`
    .me { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.25rem; min-height: 100%; }
    @media (min-width: 768px) { .me { padding: 2rem; } }

    .me__loading {
      display: flex; justify-content: center; padding: 4rem;
      color: var(--text-muted);
    }
    .me__error {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      padding: 2.5rem 1.5rem;
      color: var(--text-muted);
      text-align: center;
    }
    .me__error p { margin: 0; color: var(--text-secondary); font-size: 0.875rem; }

    /* Header */
    .me__head {
      display: flex; flex-wrap: wrap; align-items: flex-start; gap: 1rem;
      padding: 1rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
    }
    .me__avatar {
      width: 56px; height: 56px;
      flex-shrink: 0;
      display: flex; align-items: center; justify-content: center;
      border-radius: var(--radius-pill);
      background: var(--accent);
      color: var(--accent-fg);
      font-family: var(--font-compact-narrow);
      font-weight: 700;
      font-size: 1.25rem;
      text-transform: uppercase;
    }
    .me__head-main { flex: 1 1 12rem; min-width: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .me__name { margin: 0; }
    .me__email { margin: 0; color: var(--text-muted); font-size: 0.875rem; overflow-wrap: anywhere; }
    .me__chips { display: flex; gap: 0.25rem; flex-wrap: wrap; margin-top: 0.25rem; }
    .me__head-meta {
      display: flex; align-items: flex-start; gap: 0.375rem;
      font-size: 0.8125rem; line-height: 1.4;
      color: var(--text-secondary);
    }
    .me__head-meta ds-icon { flex: none; margin-top: 0.0625rem; color: var(--text-muted); }
    .me__head-meta > span { min-width: 0; }
    .me__head-dept { color: var(--text-muted); }
    .me__head-sep { color: var(--text-muted); }
    .me__head-settings { flex-shrink: 0; }
    .me__settings-btn {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.5rem 0.75rem;
      background: transparent;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      font: inherit; font-size: 0.8125rem;
      color: var(--text-secondary);
      cursor: pointer;
    }
    .me__settings-btn:hover { background: var(--surface-sunken); color: var(--text-primary); }

    /* Settings card */
    .me__settings-row { display: flex; gap: 1rem; flex-wrap: wrap; align-items: center; }
    .me__settings-row + .me__settings-row { margin-top: 0.75rem; padding-top: 0.75rem; border-top: 1px solid var(--border-subtle); }
    .me__seg {
      display: inline-flex;
      gap: 0.25rem;
      padding: 0.1875rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
      margin-top: 0.25rem;
    }
    .me__seg-btn {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.25rem 0.5rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-sm);
      font: inherit; font-size: 0.75rem;
      color: var(--text-secondary);
      cursor: pointer;
    }
    .me__seg-btn:hover { color: var(--text-primary); }
    .me__seg-btn--active {
      background: var(--surface-raised);
      color: var(--text-primary);
      box-shadow: var(--shadow-1);
    }

    /* Tiles */
    .me__tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 0.75rem; }
    .me__tile {
      cursor: default;
      transition: transform var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
    }
    .me__tile-link { display: block; color: inherit; text-decoration: none; border-radius: var(--radius-md); }
    .me__tile-link .me__tile { cursor: pointer; height: 100%; }
    .me__tile-link:hover .me__tile { transform: translateY(-1px); box-shadow: var(--shadow-2); }
    .me__tile-link:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
    .me__tile-label { color: var(--text-muted); margin-bottom: 0.25rem; }
    .me__tile-value { font-size: 1.5rem; font-weight: 700; color: var(--text-primary); }
    .me__tile-sub { color: var(--text-muted); margin-top: 0.125rem; }
    /* Severity colours target .ds-metric so both metric tiles and
       zone tiles (which only carry .ds-metric, not .me__tile-value) recolour. */
    .me__tile--good .ds-metric { color: var(--status-done-fg); }
    .me__tile--bad .ds-metric { color: var(--status-blocked-fg); }
    .me__tile--warn .ds-metric { color: var(--status-review-fg); }

    /* Two-column layout */
    /* Achievements grid (Phase: gamification MVP) */
    .me__ach-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
      gap: 0.625rem;
    }
    .me__ach {
      display: flex; flex-direction: column; align-items: center; gap: 0.25rem;
      padding: 0.875rem 0.5rem;
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      text-align: center;
      transition: transform var(--motion-fast) var(--motion-ease),
                  background var(--motion-fast) var(--motion-ease);
      /* Locked badges fade out so the eye lands on unlocked first. */
      opacity: 0.45;
      filter: grayscale(1);
    }
    .me__ach:hover { transform: translateY(-1px); }
    .me__ach--unlocked { opacity: 1; filter: none; }
    .me__ach-icon {
      width: 44px; height: 44px;
      display: flex; align-items: center; justify-content: center;
      border-radius: 50%;
      background: var(--surface-canvas);
      color: var(--text-secondary);
    }
    .me__ach--unlocked.me__ach--bronze .me__ach-icon { background: var(--medal-bronze-bg); color: var(--medal-bronze-fg); }
    .me__ach--unlocked.me__ach--silver .me__ach-icon { background: var(--medal-silver-bg); color: var(--medal-silver-fg); }
    .me__ach--unlocked.me__ach--gold   .me__ach-icon { background: var(--accent); color: var(--accent-fg); }
    .me__ach-title {
      font-size: 0.8125rem; font-weight: 600;
      color: var(--text-primary); line-height: 1.2;
    }
    .me__ach-progress { color: var(--text-muted); font-size: 0.6875rem; }
    .me__ach-progress--done { color: var(--status-done-fg); font-weight: 600; }

    /* Cross-functional bonus block (this month) */
    .me__bonus-summary {
      display: flex; align-items: baseline; gap: 0.5rem;
      padding: 0 0 0.625rem;
      margin-bottom: 0.5rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .me__bonus-total {
      font-family: var(--font-display);
      font-weight: 700; font-size: 1.75rem;
      color: var(--accent);
    }
    .me__bonus-period {
      color: var(--text-muted);
      letter-spacing: 0.06em; text-transform: uppercase;
    }
    .me__bonus-icon { color: var(--accent); flex-shrink: 0; }
    .me__bonus-amount {
      font-weight: 600; color: var(--status-done-fg);
      flex-shrink: 0;
    }

    /* minmax(0, 1fr): a bare 1fr track has an auto minimum, so a nowrap
       task title would widen the column past the viewport. */
    .me__cols { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.25rem; }
    @media (min-width: 1024px) { .me__cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
    .me__col { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }

    /* Lists */
    .me__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .me__list--compact { gap: 0.125rem; }
    .me__list-row {
      display: flex; align-items: center; gap: 0.625rem;
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-sm);
      text-align: left;
      cursor: pointer;
      color: inherit;
      text-decoration: none;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .me__list-row:hover { background: var(--surface-sunken); }
    .me__list-main { flex: 1; min-width: 0; }
    .me__list-title {
      font-size: 0.875rem; color: var(--text-primary); font-weight: 500;
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .me__list-meta {
      color: var(--text-muted);
      display: inline-flex; align-items: center; gap: 0.25rem; flex-wrap: wrap;
    }
    .me__list-deadline { color: var(--text-secondary); font-size: 0.8125rem; }
    .me__list-deadline--bad { color: var(--status-blocked-fg); font-weight: 500; }
    .me__sub-title {
      color: var(--text-muted); margin: 0.5rem 0 0.25rem;
      letter-spacing: 0.06em; text-transform: uppercase;
    }
    .me__sub-title:first-child { margin-top: 0; }
    .me__hint {
      color: var(--text-muted); margin: 0 0 0.5rem;
      font-size: 0.75rem; line-height: 1.4;
    }
    .me__hint--sub { margin-top: -0.125rem; margin-bottom: 0.375rem; }
    .me__empty {
      display: flex; flex-direction: column; align-items: center;
      gap: 0.5rem; padding: 1.5rem;
      color: var(--text-muted); font-size: 0.875rem;
    }
    .me__link {
      padding: 0; border: none; background: none;
      font: inherit; text-align: left;
      color: var(--accent); cursor: pointer;
    }
    .me__link:hover { text-decoration: underline; }

    /* Birthdays */
    .me__bday-icon { color: var(--accent); flex-shrink: 0; }
    .me__bday-today { color: var(--accent); }

    /* Kudos */
    .me__kudos-item {
      display: flex; gap: 0.5rem;
      padding: 0.625rem 0.75rem;
      background: var(--accent-soft);
      border-radius: var(--radius-md);
    }
    .me__kudos-icon { color: var(--accent); flex-shrink: 0; margin-top: 0.125rem; }
    .me__kudos-body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .me__kudos-text { margin: 0; font-size: 0.875rem; color: var(--text-primary); }

    /* Manager zone */
    .me__zone-tiles { display: grid; grid-template-columns: 1fr; gap: 0.5rem; }
    @media (min-width: 768px) {
      .me__zone-tiles { grid-template-columns: repeat(3, 1fr); }
    }
    .me__zone-tile {
      display: flex; flex-direction: column; gap: 0.125rem;
      padding: 0.5rem 0.75rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
    }
    .me__zone-emp-list { margin-top: 0.5rem; }
    .me__zone-emp-title { color: var(--text-muted); margin: 0 0 0.25rem; letter-spacing: 0.06em; text-transform: uppercase; }
    .me__zone-emp-counts { display: inline-flex; align-items: center; gap: 0.5rem; font-size: 0.8125rem; color: var(--text-secondary); }
    .me__zone-emp-overdue { color: var(--status-blocked-fg); font-weight: 600; }

    /* Learn icon */
    .me__learn-icon { color: var(--status-review-fg); flex-shrink: 0; }
  `]
})
export class MeComponent implements OnInit {
  protected readonly store = inject(MeStore);
  private readonly session = inject(SessionStore);
  private readonly auth = inject(AuthService);
  protected readonly theme = inject(ThemeService);
  protected readonly i18n = inject(TranslationService);
  protected readonly fieldHelp = inject(FieldHelpService);
  // VacationsStore is loaded here (not in op-me-leave) so that the manager
  // queue + history are populated on /me load; op-me-leave reads the same
  // signals via the providedIn:'root' instance.
  private readonly vacationsStore = inject(VacationsStore);
  protected readonly tg = inject(TelegramStore);
  private readonly route = inject(ActivatedRoute);
  private scrolledToFragment = false;

  // /me#telegram links straight at the connect card, which now lives behind
  // the settings disclosure — so open it when that is where we were sent.
  protected readonly settingsOpen = signal(this.route.snapshot.fragment === 'telegram');
  protected readonly panel = taskPanelUrlState();
  protected readonly openTaskId = this.panel.openTaskId;

  protected readonly themeModes: readonly ThemeMode[] = ['system', 'light', 'dark'];
  protected readonly languages: readonly Language[] = SUPPORTED_LANGUAGES;
  protected readonly langShort = LANGUAGE_SHORT;
  protected readonly hintModes: readonly boolean[] = [true, false];

  protected readonly initials = computed(() => {
    const name = this.store.data()?.profile.name ?? this.session.user()?.name ?? '';
    const parts = name.trim().split(/\s+/).slice(0, 2);
    return parts.map((p) => p[0] ?? '').join('') || '?';
  });

  constructor() {
    // /me#telegram (the Today banner, the bot's reply) lands on the connect
    // card. The router's anchor scrolling is off app-wide, and the section
    // only exists once both /me and /telegram have loaded — so scroll here,
    // once, when it first renders.
    afterRenderEffect(() => {
      if (this.scrolledToFragment || !this.store.data() || !this.tg.data()?.enabled) return;
      if (this.route.snapshot.fragment !== 'telegram') return;
      this.scrolledToFragment = true;
      scrollIntoView(document.getElementById('telegram'), 'start');
    });
  }

  ngOnInit(): void {
    this.store.load().subscribe();
    this.tg.refresh();
    // Vacation + sick lists live in VacationsStore so they update without a
    // full /me refetch. Errors are silent — a failed call leaves the
    // section empty, the rest of the page still renders.
    this.vacationsStore.load().subscribe({ error: () => {/* silent */} });
    this.vacationsStore.loadSicks().subscribe({ error: () => {/* silent */} });
  }

  protected openTask(id: string): void { this.panel.open(id); }

  protected themeIcon(mode: ThemeMode): string {
    return mode === 'system' ? 'desktop_windows' : mode === 'light' ? 'light_mode' : 'dark_mode';
  }

  protected logout(): void { this.auth.logout(); }

  /** Whole years of tenure derived from days. */
  protected tenureYears(days: number): number {
    return Math.floor(days / 365);
  }

  /** Months remainder after subtracting whole years. */
  protected tenureMonths(days: number): number {
    return Math.floor((days % 365) / 30);
  }
}
