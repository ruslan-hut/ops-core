import {
  ChangeDetectionStrategy, Component, ElementRef, Injector, OnInit, Signal,
  afterNextRender, computed, inject, linkedSignal, viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NgTemplateOutlet } from '@angular/common';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore, queryTasks } from '../../state/tasks.store';
import { PermissionService } from '../../core/permissions.service';
import { SessionStore } from '../../state/session.store';
import { NotificationsStore } from '../../state/notifications.store';
import { ResponsibilityStore } from '../../state/responsibility.store';
import { TaskSummary, awaitsAcceptanceBy, isClosedStatus, returnedTo } from '../../shared/models';
import { awaitsSignOffBy, taskIsMine } from '../../shared/task-mine';
import { taskSnoozeDue, taskSnoozed } from '../../shared/task-snooze';
import { deadlineOnDoer, overdueForDoer, reviewOverdue } from '../../shared/task-overdue';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TriageBucket, buildTriageBuckets } from './triage.buckets';
import { liveNow } from './today.clock';
import { TodayLens, lensFromParam, lensQueryParams } from './today.lens';
import { MORE_LIMIT, blockExpansion, toggleBlock, visibleRows } from './today.more';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { HelpComponent } from '../../../ui/help/help.component';
import { TelegramNudgeComponent } from './telegram-nudge.component';
import { PlanDay, dayFromParam, noStartThisWeek, planCount, planFor, planWeek } from './today.plan';
import { StartPickComponent } from '../work/start-pick.component';
import { taskColumns } from '../work/task-columns';
import { TaskPaneHost } from '../work/task-pane';
import { taskPanelUrlState } from '../../core/task-panel-url';

/** One attention bucket on the Today screen, in display order. */
export interface TodayBucket {
  kind: 'acceptMine' | 'returnedMine' | 'overdue' | 'dueToday' | 'snoozeDue'
      | 'reviewMine' | 'blocked' | 'startReady' | 'snoozed';
  icon: string;
  tone: 'danger' | 'warn' | 'info';
  tasks: TaskSummary[];
}

/**
 * buildTodayBuckets — the pure heart of the Today screen, extracted so
 * it's testable without TestBed. Buckets are personal and disjoint in
 * intent (a task can appear in at most one): the most urgent claim on
 * the viewer's attention wins, top to bottom.
 *
 *   acceptMine — it was sent to me and waits for me to accept or return it
 *   returnedMine — a draft of mine sent back to me for rework
 *   overdue    — I'm responsible, the work is still mine (not handed in for
 *                review — shared/task-overdue.ts), deadline passed
 *   dueToday   — I'm responsible, the work is still mine, deadline later today
 *   snoozeDue  — I deferred it (or it's mine and somebody did) and the date came
 *   reviewMine — it awaits MY review decision (a review waiting past its due
 *                time is marked on the row, reviewOverdue)
 *   blocked    — I'm responsible and it's stuck
 *   startReady — I'm responsible and it awaits my start
 *   snoozed    — mine, asleep: what I've put off, and until when
 *
 * A snooze silences the nudges, never the commitments. A sleeping task is
 * kept out of `blocked` and `startReady` — the buckets that say "nothing is
 * forcing this, but look at it" — and shown at the bottom in `snoozed`
 * instead. It stays in `overdue`, `dueToday`, `acceptMine`, `returnedMine`
 * and `reviewMine`: a deadline is a promise to somebody else, and so is a
 * colleague waiting on your decision. You cannot defer those by deciding to.
 */
export function buildTodayBuckets(all: TaskSummary[], meEmail: string, now: number): TodayBucket[] {
  const me = meEmail.toLowerCase();
  if (!me) return [];

  const respMine = (t: TaskSummary) => t.responsible?.some((p) => p.email.toLowerCase() === me) ?? false;
  const open = (t: TaskSummary) => t.status !== 'closed' && t.status !== 'archived';
  const byDeadline = (a: TaskSummary, b: TaskSummary) =>
    (a.deadline ? new Date(a.deadline).getTime() : Infinity) -
    (b.deadline ? new Date(b.deadline).getTime() : Infinity);
  // The snooze buckets sort on the date the task was promised back, not on
  // its deadline: that date is what the row is about.
  const bySnoozedUntil = (a: TaskSummary, b: TaskSummary) =>
    (a.snoozedUntil ? new Date(a.snoozedUntil).getTime() : Infinity) -
    (b.snoozedUntil ? new Date(b.snoozedUntil).getTime() : Infinity);

  const endOfDay = new Date(now);
  endOfDay.setHours(23, 59, 59, 999);
  const eod = endOfDay.getTime();

  const taken = new Set<string>();
  const claim = (ts: TaskSummary[]): TaskSummary[] => {
    const out = ts.filter((t) => !taken.has(t.id));
    out.forEach((t) => taken.add(t.id));
    return out;
  };

  // Claimed first: until it is accepted the work isn't mine, whatever its
  // deadline says — the decision is what is due.
  const acceptMine = claim(all
    .filter((t) => awaitsAcceptanceBy(t, me))
    .sort(byDeadline));

  const returnedMine = claim(all
    .filter((t) => returnedTo(t, me))
    .sort(byDeadline));

  const overdue = claim(all
    .filter((t) => respMine(t) && overdueForDoer(t, now))
    .sort(byDeadline));

  const dueToday = claim(all
    .filter((t) => deadlineOnDoer(t) && respMine(t) && t.deadline) // overdue already claimed
    .filter((t) => {
      const d = new Date(t.deadline!).getTime();
      return d >= now && d <= eod;
    })
    .sort(byDeadline));

  // Came back: the date I deferred it to has passed. Claimed before review
  // and the stuck/ready nudges because it is a decision I already promised
  // to make today, and it keeps claiming until I answer it.
  const snoozeDue = claim(all
    .filter((t) => open(t) && respMine(t) && taskSnoozeDue(t, now))
    .sort(bySnoozedUntil));

  const reviewMine = claim(all
    .filter((t) => awaitsSignOffBy(t, me))
    .sort(byDeadline));

  const blocked = claim(all
    .filter((t) => t.status === 'blocked' && respMine(t) && !taskSnoozed(t, now))
    .sort(byDeadline));

  const startReady = claim(all
    .filter((t) => t.status === 'awaiting_start' && respMine(t) && !taskSnoozed(t, now))
    .sort(byDeadline));

  // What I've put off, and until when. Last, and claimed last, so a sleeping
  // task that is also overdue reads as overdue.
  const snoozed = claim(all
    .filter((t) => open(t) && respMine(t) && taskSnoozed(t, now))
    .sort(bySnoozedUntil));

  const buckets: TodayBucket[] = [
    { kind: 'acceptMine', icon: 'how_to_reg',  tone: 'warn',   tasks: acceptMine },
    { kind: 'returnedMine', icon: 'undo',      tone: 'warn',   tasks: returnedMine },
    { kind: 'overdue',    icon: 'event_busy',  tone: 'danger', tasks: overdue },
    { kind: 'dueToday',   icon: 'today',       tone: 'warn',   tasks: dueToday },
    { kind: 'snoozeDue',  icon: 'alarm_on',    tone: 'warn',   tasks: snoozeDue },
    { kind: 'reviewMine', icon: 'rate_review', tone: 'warn',   tasks: reviewMine },
    { kind: 'blocked',    icon: 'block',       tone: 'danger', tasks: blocked },
    { kind: 'startReady', icon: 'play_circle', tone: 'info',   tasks: startReady },
    { kind: 'snoozed',    icon: 'bedtime',     tone: 'info',   tasks: snoozed },
  ];
  return buckets.filter((b) => b.tasks.length > 0);
}

/** Tasks I'm responsible for, still mine to do (not handed in for review),
 *  with a deadline in the next 7 days,
 *  excluding anything already claimed by an attention bucket. */
export function buildWeekAhead(all: TaskSummary[], meEmail: string, now: number, claimed: Set<string>): TaskSummary[] {
  const me = meEmail.toLowerCase();
  if (!me) return [];
  const horizon = now + 7 * 86_400_000;
  return all
    .filter((t) =>
      deadlineOnDoer(t) &&
      (t.responsible?.some((p) => p.email.toLowerCase() === me) ?? false) &&
      !claimed.has(t.id) &&
      t.deadline &&
      new Date(t.deadline).getTime() > now &&
      new Date(t.deadline).getTime() <= horizon)
    .sort((a, b) => new Date(a.deadline!).getTime() - new Date(b.deadline!).getTime());
}

/**
 * MoodCount is how many phrases `today.mood.*` holds in each dictionary.
 * CI checks this number against both JSON files — a mismatch would render a
 * raw key next to the date.
 */
export const MoodCount = 150;

/**
 * moodKeyFor picks the day's phrase for the line under the heading: a plain
 * cycle over the pool keyed on the local calendar day, so it is the same for
 * everyone on a given day, changes at midnight, and repeats only once every
 * MoodCount days. No state, no request — the pool ships in the dictionaries.
 */
export function moodKeyFor(now: number): string {
  const d = new Date(now);
  const localDay = Math.floor(
    Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 86_400_000);
  return `today.mood.${((localDay % MoodCount) + MoodCount) % MoodCount}`;
}

/**
 * Today — the landing screen, and the one place "what needs attention" is
 * answered.
 *
 * Two lenses over the same tasks. **Mine** is the personal column (Things-3
 * posture): what is late, due, waiting on my review, stuck, or ready to
 * start, then the week ahead. **Team** is what used to be the separate
 * /triage screen: work in a unit the caller runs that nobody has routed yet.
 *
 * They merged because they were one shape wearing two names — the same
 * bucketed list over the same tasks, differing only in which gap they looked
 * for. The lens chip renders only for a chief, so an employee sees no control
 * at all, just their own buckets. Org-wide numbers still live on /dashboard.
 */
@Component({
  selector: 'op-today',
  standalone: true,
  imports: [
    LiveDatePipe, HelpComponent, NgTemplateOutlet, RouterLink, TranslateModule, StartPickComponent,
    TaskPanelComponent,
    ButtonComponent, TooltipDirective, CardComponent, ChipComponent, IconComponent, PageComponent, SegComponent,
    FieldHelpDirective, HelpTipComponent, TelegramNudgeComponent,
  ],
  template: `
    <ds-page #frame="dsPage" [heading]="'today.title' | translate" [pane]="openTaskId()">
    <ds-help topic="today" />
    <p ngProjectAs="[ds-page-meta]" class="ds-hint td__date">
      @if (lens() === 'team') {
        {{ 'triage.subtitle' | translate }}
      } @else {
        {{ now() | date:'EEEE, d MMMM' }}
        <span class="td__mood">· {{ moodKey() | translate }}</span>
      }
    </p>
    <!-- Beside an open task the row has no room for it; the bell has the count. -->
    @if (notif.unread() > 0 && !frame.docked()) {
      <a ngProjectAs="[ds-page-actions]" routerLink="/notifications" class="td__inbox ds-hide-phone">
        <ds-icon name="notifications" [size]="18" />
        <span>{{ 'today.inbox' | translate: { count: notif.unread() } }}</span>
        <ds-icon name="arrow_forward" [size]="16" />
      </a>
    }

    <div class="td">
      @if (lens() === 'mine') {
        <op-telegram-nudge />
      }

      <!-- One control row: the team lens (a chief's) and, on my own lens,
           the day switch — today's attention list, tomorrow's plan, the week. -->
      <div class="td__switch-row">
        @if (canSeeTeam()) {
          <div class="td__lens-row" [dsFieldHelp]="'fieldHelp.team.todayLens' | translate">
            <ds-seg class="td__lens"
                    [inline]="true"
                    iconOnly="mobile"
                    [options]="lensOptions()"
                    [value]="lens()"
                    [ariaLabel]="'today.lens.label' | translate"
                    (change)="setLens($any($event))" />
            <ds-help-tip />
          </div>
        }
        @if (lens() === 'mine') {
          <ds-seg class="td__lens"
                  [inline]="true"
                  [iconOnly]="canSeeTeam() ? 'mobile-rest' : false"
                  [options]="dayOptions()"
                  [value]="day()"
                  [ariaLabel]="'today.day.label' | translate"
                  (change)="setDay($any($event))" />
        }
      </div>

      @if (tasks.loadFailed() && tasks.tasks().length === 0) {

        <!-- Checked before either lens, because both of them end in an
             "all clear" card. With nothing loaded those cards state the
             opposite of the truth: this screen is the one people trust to
             tell them whether anything needs them today. Before loading too:
             the card stays through a retry, its button showing the wait. -->
        <ds-card padding="lg">
          <div class="td__failed" role="alert">
            <ds-icon name="cloud_off" [size]="40" />
            <h2 class="ds-h3">{{ 'today.loadFailed' | translate }}</h2>
            <p class="ds-hint">{{ 'today.loadFailedHint' | translate }}</p>
            <ds-button variant="secondary" size="sm" [loading]="tasks.loading()" (click)="retryLoad()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>

      } @else if (tasks.loading() && tasks.tasks().length === 0) {
        <p class="ds-body-sm td__loading" role="status">{{ 'common.loading' | translate }}</p>
      } @else if (lens() === 'team') {

        <!-- Team lens: work that exists but nobody has routed. Same bucket
             card as the personal lens — one visual language for "needs
             attention" — plus the per-bucket hint that says what to do. -->
        @if (teamBuckets().length === 0) {
          <ds-card padding="lg">
            <div class="td__clear">
              <ds-icon name="task_alt" [size]="40" />
              <h2 class="ds-h3">{{ 'triage.allClear' | translate }}</h2>
              <p class="ds-hint">{{ 'triage.allClearHint' | translate }}</p>
            </div>
          </ds-card>
        }
        @for (b of teamBuckets(); track b.kind; let bi = $index) {
          <ds-card padding="none" class="td__bucket"
                   [attr.data-tone]="b.tone"
                   [style.animation-delay]="(bi * 40) + 'ms'">
            <header class="td__bucket-head">
              <ds-icon [name]="b.icon" [size]="18" />
              <h2 class="td__bucket-title">
                {{ ('triage.buckets.' + b.kind) | translate }}
              </h2>
              <span class="td__bucket-count ds-tabular">{{ b.tasks.length }}</span>
            </header>
            <p class="ds-hint td__bucket-hint ds-hide-phone">
              {{ ('triage.hints.' + b.kind) | translate }}
            </p>
            <ul class="td__list">
              @for (t of visibleRows(b.tasks, moreLimit.team, openBlocks().has(b.kind)); track t.id) {
                <li class="td__li" [class.td__li--current]="isCurrent(t.id, frame.docked())" [attr.data-record]="t.id">
                  <button type="button" class="td__row" [attr.aria-current]="isCurrent(t.id, frame.docked()) ? 'true' : null" (click)="panel.open(t.id)">
                    <ds-chip variant="status" [token]="t.status" size="sm">
                      {{ ('task.status.' + t.status) | translate }}
                    </ds-chip>
                    <span class="td__row-title">{{ t.title }}</span>
                    <ng-container *ngTemplateOutlet="side; context: { $implicit: t }" />
                    <span class="td__row-deadline ds-tabular">
                      {{ t.createdAt | date:'d MMM' }}
                    </span>
                  </button>
                </li>
              }
              @if (b.tasks.length > moreLimit.team) {
                <li class="td__more ds-caption">
                  <ds-button variant="link" size="sm" class="td__more-toggle"
                             [ariaExpanded]="openBlocks().has(b.kind)"
                             (click)="toggleBlock(b.kind)">
                    {{ openBlocks().has(b.kind)
                      ? ('triage.collapse' | translate)
                      : ('triage.more' | translate: { count: b.tasks.length - moreLimit.team }) }}
                  </ds-button>
                  <a routerLink="/work/board" class="td__more-link">
                    {{ 'triage.openKanban' | translate }}
                  </a>
                </li>
              }
            </ul>
          </ds-card>
        }

      } @else if (day() === 'tomorrow') {

        <!-- Tomorrow: what to pick up, what to hand in. -->
        @let tp = tomorrowPlan();
        @if (planCount(tp) === 0) {
          <ds-card padding="lg">
            <div class="td__clear">
              <ds-icon name="event_available" [size]="40" />
              <h2 class="ds-h3">{{ 'today.plan.tomorrowFree' | translate }}</h2>
              <p class="ds-hint">{{ 'today.plan.tomorrowFreeHint' | translate }}</p>
            </div>
          </ds-card>
        }
        @for (g of [{ kind: 'start', list: tp.start }, { kind: 'due', list: tp.due }]; track g.kind) {
          @if (g.list.length > 0) {
            <ds-card padding="none" class="td__bucket" [attr.data-tone]="g.kind === 'due' ? 'warn' : 'info'">
              <header class="td__bucket-head">
                <ds-icon [name]="g.kind === 'due' ? 'flag' : 'play_circle'" [size]="18" />
                <h2 class="td__bucket-title">{{ ('today.plan.' + g.kind + 'Tomorrow') | translate }}</h2>
                <span class="td__bucket-count ds-tabular">{{ g.list.length }}</span>
              </header>
              <p class="ds-hint td__bucket-hint ds-hide-phone">{{ ('today.hints.' + g.kind + 'Tomorrow') | translate }}</p>
              <ul class="td__list">
                @for (t of g.list; track t.id) {
                  <ng-container *ngTemplateOutlet="planRow; context: { $implicit: t, kind: g.kind }" />
                }
              </ul>
            </ds-card>
          }
        }
        <ng-container *ngTemplateOutlet="noStartCard" />

      } @else if (day() === 'week') {

        <!-- The week, day by day: each day's pick-ups and hand-ins. -->
        <ng-container *ngTemplateOutlet="noStartCard" />
        @for (d of weekPlan(); track d.day.getTime(); let i = $index) {
          <ds-card padding="none" class="td__bucket td__day" [class.td__day--today]="i === 0">
            <header class="td__bucket-head">
              <ds-icon [name]="i === 0 ? 'today' : 'calendar_today'" [size]="18" />
              <h2 class="td__bucket-title">
                {{ d.day | date:'EEEE, dd.MM' }}
                @if (i === 0) { · {{ 'today.day.today' | translate }} }
                @if (i === 1) { · {{ 'today.day.tomorrow' | translate }} }
              </h2>
              <span class="td__bucket-count ds-tabular">{{ planCount(d) }}</span>
            </header>
            @if (planCount(d) === 0) {
              <p class="ds-hint td__bucket-hint td__day-free">{{ 'today.plan.dayFree' | translate }}</p>
            } @else {
              <ul class="td__list">
                @for (t of d.start; track t.id) {
                  <ng-container *ngTemplateOutlet="planRow; context: { $implicit: t, kind: 'start' }" />
                }
                @for (t of d.due; track t.id) {
                  <ng-container *ngTemplateOutlet="planRow; context: { $implicit: t, kind: 'due' }" />
                }
              </ul>
            }
          </ds-card>
        }

      } @else {
        @if (buckets().length === 0) {
          <ds-card padding="lg">
            <div class="td__clear">
              <ds-icon name="task_alt" [size]="40" />
              <h2 class="ds-h3">{{ 'today.allClear' | translate }}</h2>
              <p class="ds-hint">{{ 'today.allClearHint' | translate }}</p>
            </div>
          </ds-card>
        }

        @if (focusTasks().length > 0) {
          <ds-card padding="none" class="td__bucket td__bucket--focus">
            <header class="td__bucket-head">
              <ds-icon name="target" [size]="18" />
              <h2 class="td__bucket-title">{{ 'today.focus.title' | translate }}</h2>
              <span class="td__bucket-count ds-tabular">{{ focusTasks().length }}/5</span>
            </header>
            <p class="ds-hint td__bucket-hint ds-hide-phone">{{ 'today.hints.focus' | translate }}</p>
            <ul class="td__list">
              @for (t of focusTasks(); track t.id; let fi = $index) {
                <li class="td__li" [class.td__li--current]="isCurrent(t.id, frame.docked())" [attr.data-record]="t.id">
                  <button type="button" class="td__row" [attr.aria-current]="isCurrent(t.id, frame.docked()) ? 'true' : null" (click)="panel.open(t.id)">
                    <ds-chip variant="status" [token]="t.status" size="sm">
                      {{ ('task.status.' + t.status) | translate }}
                    </ds-chip>
                    <span class="td__row-title">{{ t.title }}</span>
                    <ng-container *ngTemplateOutlet="side; context: { $implicit: t }" />
                    @if (t.deadline) {
                      <span class="td__row-deadline ds-tabular">{{ t.deadline | date:'d MMM, HH:mm' }}</span>
                    }
                  </button>
                  <button type="button" class="td__focus-btn td__focus-btn--on"
                          (click)="removeFocus(t.id, fi)"
                          [attr.aria-label]="'today.focus.remove' | translate"
                          [title]="'today.focus.remove' | translate">
                    <ds-icon name="close" [size]="14" />
                  </button>
                </li>
              }
            </ul>
          </ds-card>
        }

        @if (startToday().length > 0) {
          <ds-card padding="none" class="td__bucket" data-tone="info">
            <header class="td__bucket-head">
              <ds-icon name="play_circle" [size]="18" />
              <h2 class="td__bucket-title">{{ 'today.plan.startToday' | translate }}</h2>
              <span class="td__bucket-count ds-tabular">{{ startToday().length }}</span>
            </header>
            <p class="ds-hint td__bucket-hint ds-hide-phone">{{ 'today.hints.startToday' | translate }}</p>
            <ul class="td__list">
              @for (t of startToday(); track t.id) {
                <ng-container *ngTemplateOutlet="planRow; context: { $implicit: t, kind: 'start' }" />
              }
            </ul>
          </ds-card>
        }

        @for (b of buckets(); track b.kind; let bi = $index) {
          <ds-card padding="none" class="td__bucket"
                   [attr.data-tone]="b.tone" [attr.data-kind]="b.kind"
                   [style.animation-delay]="(bi * 40) + 'ms'">
            <header class="td__bucket-head">
              <ds-icon [name]="b.icon" [size]="18" />
              <h2 class="td__bucket-title">
                {{ ('today.buckets.' + b.kind) | translate }}
              </h2>
              <span class="td__bucket-count ds-tabular">{{ b.tasks.length }}</span>
            </header>
            <p class="ds-hint td__bucket-hint ds-hide-phone">{{ ('today.hints.' + b.kind) | translate }}</p>
            <ul class="td__list">
              @for (t of visibleRows(b.tasks, moreLimit.mine, openBlocks().has(b.kind)); track t.id) {
                <li class="td__li" [class.td__li--current]="isCurrent(t.id, frame.docked())" [attr.data-record]="t.id">
                  <button type="button" class="td__row" [attr.aria-current]="isCurrent(t.id, frame.docked()) ? 'true' : null" (click)="panel.open(t.id)">
                    <ds-chip variant="priority" [token]="t.priority" size="sm">
                      {{ ('task.priority.' + t.priority) | translate }}
                    </ds-chip>
                    <span class="td__row-title">{{ t.title }}</span>
                    <!-- A review past its due time is the reviewer's to
                         answer: marked on their row, never the doer's. -->
                    @if (b.kind === 'reviewMine' && t.deadline && isReviewLate(t)) {
                      <ds-chip variant="status" token="blocked" size="sm"
                               [dsTooltip]="'today.reviewLateHint' | translate">
                        <ds-icon name="hourglass_bottom" [size]="12" />
                        {{ 'today.reviewLate' | translate }}
                      </ds-chip>
                    }
                    <ng-container *ngTemplateOutlet="side; context: { $implicit: t }" />
                    <!-- In the snooze buckets the date that matters is the
                         one the task was promised back on, not its deadline:
                         that date is what the row is about. -->
                    @if (b.kind === 'snoozed' || b.kind === 'snoozeDue') {
                      <span class="td__row-deadline ds-tabular">
                        <ds-icon [name]="b.kind === 'snoozed' ? 'bedtime' : 'alarm_on'" [size]="12" />
                        {{ t.snoozedUntil | date:'d MMM, HH:mm' }}
                      </span>
                    } @else if (t.deadline) {
                      <span class="td__row-deadline ds-tabular"
                            [class.td__row-deadline--bad]="b.kind === 'overdue'">
                        {{ t.deadline | date:'d MMM, HH:mm' }}
                      </span>
                    }
                  </button>
                  <button type="button" class="td__focus-btn" [attr.data-task]="t.id"
                          [class.td__focus-btn--on]="isFocused(t.id)"
                          [disabled]="!isFocused(t.id) && focusFull()"
                          [dsTooltip]="!isFocused(t.id) && focusFull() ? ('disabledReason.focusFull' | translate: { max: focusMax }) : null"
                          (click)="toggleFocus(t.id)"
                          [attr.aria-label]="(isFocused(t.id) ? 'today.focus.remove' : 'today.focus.add') | translate"
                          [title]="(isFocused(t.id) ? 'today.focus.remove' : 'today.focus.add') | translate">
                    <ds-icon [name]="isFocused(t.id) ? 'target' : 'add_circle'" [size]="15" />
                  </button>
                </li>
              }
              @if (b.tasks.length > moreLimit.mine) {
                <li class="td__more ds-caption">
                  <ds-button variant="link" size="sm" class="td__more-toggle"
                             [ariaExpanded]="openBlocks().has(b.kind)"
                             (click)="toggleBlock(b.kind)">
                    {{ openBlocks().has(b.kind)
                      ? ('today.collapse' | translate)
                      : ('today.more' | translate: { count: b.tasks.length - moreLimit.mine }) }}
                  </ds-button>
                </li>
              }
            </ul>
          </ds-card>
        }

        <!-- What comes next sits one tap away rather than at the bottom of
             this list: the switch above carries the counts. -->
        @if (planCount(tomorrowPlan()) + weekCount() > 0) {
          <button type="button" class="td__next" (click)="setDay('tomorrow')">
            <ds-icon name="event_upcoming" [size]="18" />
            <span>{{ 'today.plan.next' | translate:{ tomorrow: planCount(tomorrowPlan()), week: weekCount() } }}</span>
            <ds-icon name="arrow_forward" [size]="16" />
          </button>
        }

      }

      <!-- One row of a day's plan: what it is about (start or due), the task,
           when to start it (set it right here), the deadline. -->
      <ng-template #planRow let-t let-kind="kind">
        <li class="td__li td__plan-li" [class.td__li--current]="isCurrent(t.id, frame.docked())" [attr.data-record]="t.id">
          <span class="td__tag" [attr.data-kind]="kind">
            <ds-icon [name]="kind === 'due' ? 'flag' : 'play_circle'" [size]="12" />
            {{ ('today.plan.tag.' + kind) | translate }}
          </span>
          <button type="button" class="td__plan-title" [attr.aria-current]="isCurrent(t.id, frame.docked()) ? 'true' : null" (click)="panel.open(t.id)">{{ t.title }}</button>
          <ng-container *ngTemplateOutlet="side; context: { $implicit: t }" />
          <span class="td__plan-meta">
            <op-start-pick [task]="t" />
            @if (t.deadline) {
              <span class="td__row-deadline ds-tabular">
                <ds-icon name="flag" [size]="12" /> {{ t.deadline | date:'EEE dd.MM, HH:mm' }}
              </span>
            }
          </span>
        </li>
      </ng-template>

      <!-- Tasks due this week with nobody knowing when they start. -->
      <ng-template #noStartCard>
        @if (noStart().length > 0) {
          <ds-card padding="none" class="td__bucket" data-tone="warn">
            <header class="td__bucket-head">
              <ds-icon name="help" [size]="18" />
              <h2 class="td__bucket-title">{{ 'today.plan.noStart' | translate }}</h2>
              <span class="td__bucket-count ds-tabular">{{ noStart().length }}</span>
            </header>
            <p class="ds-hint td__bucket-hint ds-hide-phone">{{ 'today.hints.noStart' | translate }}</p>
            <ul class="td__list">
              @for (t of noStart(); track t.id) {
                <ng-container *ngTemplateOutlet="planRow; context: { $implicit: t, kind: 'due' }" />
              }
            </ul>
          </ds-card>
        }
      </ng-template>

      <!-- What a wide list has room for beside the title. -->
      <ng-template #side let-t>
        @if (anyProject()) { <span class="td__side td__side--project">{{ cells.project(t) }}</span> }
        <span class="td__side td__side--who">{{ cells.who(t) }}</span>
      </ng-template>
    </div>

    <div ngProjectAs="[ds-page-pane]" class="td__pane">
      @if (frame.measured()) {
        @for (id of openTaskId() ? [openTaskId()!] : []; track id) {
          <op-task-panel [taskId]="id" [embedded]="true" [docked]="frame.docked()" [siblings]="visibleIds()"
                         (close)="panel.close()" (switchTo)="panel.open($event)" />
        }
      }
    </div>
    </ds-page>
  `,
  styles: [`
    .td {
      display: flex; flex-direction: column; gap: 1rem; min-width: 0;
      container: today / inline-size;
    }
    op-telegram-nudge:empty { display: none; }
    .td__pane { display: contents; }
    .td__date { color: var(--text-muted); margin: 0; }
    /* The locale writes the weekday in lower case; it opens the line here. */
    .td__date::first-letter { text-transform: uppercase; }
    .td__inbox {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.375rem 0.75rem;
      background: var(--accent-soft); color: var(--accent-soft-fg);
      border-radius: var(--radius-pill);
      font-size: 0.8125rem; font-weight: 500;
      text-decoration: none;
      transition: filter var(--motion-fast) var(--motion-ease);
    }
    .td__inbox:hover { filter: brightness(0.96); }

    .td__loading { color: var(--text-muted); }
    .td__clear {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 3rem 1rem; text-align: center; color: var(--text-muted);
      animation: td-clear-in var(--motion-slow) var(--motion-ease) backwards;
    }
    .td__clear ds-icon { color: var(--status-done-fg); }
    .td__failed {
      display: flex; flex-direction: column; align-items: center;
      text-align: center; gap: 0.5rem;
    }
    .td__failed ds-icon { color: var(--text-muted); }
    .td__failed .ds-hint { max-width: 44ch; }
    @keyframes td-clear-in {
      from { opacity: 0; transform: scale(0.96); }
      to   { opacity: 1; transform: scale(1); }
    }

    /* Staggered first-paint reveal — buckets cascade in (40ms apart,
       delay set inline). fill-mode backwards keeps each card invisible
       until its delay elapses. */
    .td__bucket { animation: td-bucket-in var(--motion-slow) var(--motion-ease) backwards; }
    @keyframes td-bucket-in {
      from { opacity: 0; transform: translateY(6px); }
      to   { opacity: 1; transform: translateY(0); }
    }

    /* Reviews waiting on me get the heaviest visual weight — someone
       else is blocked on this decision. */
    .td__bucket[data-kind="reviewMine"] .td__bucket-head {
      background: var(--status-review-bg);
    }

    /* Focus card — the 3-5 things I chose for today. */
    .td__bucket--focus .td__bucket-head, .td__day--today .td__bucket-head {
      background: var(--accent-soft);
      color: var(--accent-soft-fg);
    }

    .td__li {
      display: flex; align-items: center;
      border-bottom: 1px solid var(--border-subtle);
    }
    .td__li:last-of-type { border-bottom: none; }
    .td__li--current, .td__li--current .td__row:hover { background: var(--accent-soft); }
    .td__side { display: none; }
    /* The other side of the task first; its project once there is still more. */
    @container today (min-width: 900px) {
      .td__side {
        flex: 0 0 13rem; min-width: 0;
        overflow: hidden; white-space: nowrap; text-overflow: ellipsis;
        font-size: 0.8125rem; color: var(--text-secondary);
      }
      .td__side--who { display: block; }
      .td__row > ds-chip:first-child { flex: 0 0 7.5rem; }
      .td__row > .td__row-deadline { flex: 0 0 7rem; text-align: right; }
      .td__li.td__plan-li { grid-template-columns: 6rem minmax(0, 1fr) 13rem 20rem; }
      .td__li .td__plan-meta { flex-wrap: nowrap; }
    }
    @container today (min-width: 1300px) {
      .td__side--project { display: block; }
      .td__li.td__plan-li:has(> .td__side--project) { grid-template-columns: 6rem minmax(0, 1fr) 13rem 13rem 20rem; }
    }
    .td__focus-btn {
      flex-shrink: 0;
      display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px;
      margin-right: 0.5rem;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted);
      border-radius: var(--radius-sm);
      opacity: 0;
      transition: opacity var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .td__li:hover .td__focus-btn, .td__focus-btn--on, .td__focus-btn:focus-visible { opacity: 1; }
    .td__focus-btn:hover { color: var(--accent); background: var(--surface-sunken); }
    .td__focus-btn--on { color: var(--accent); }
    /* Disabled (focus list full) stays visible but dimmed — it carries the
       tooltip that explains why, and a hidden control can't explain anything. */
    .td__li:hover .td__focus-btn:disabled { opacity: 0.4; cursor: not-allowed; background: transparent; color: var(--text-muted); }
    /* Touch has no hover — the verb must stay visible. */
    @media (hover: none) {
      .td__focus-btn { opacity: 1; }
      .td__focus-btn:disabled { opacity: 0.4; }
    }
    @media (pointer: coarse) {
      .td__focus-btn { width: 40px; height: 40px; margin-right: 0.25rem; }
      .td__more-toggle, .td__more-link { min-height: 32px; }
    }

    .td__bucket-head {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.875rem;
      border-radius: var(--radius-md) var(--radius-md) 0 0;
      background: var(--surface-sunken);
      border-bottom: 1px solid var(--border-subtle);
      color: var(--text-secondary);
    }
    .td__bucket[data-tone="danger"] .td__bucket-head { color: var(--status-blocked-fg); }
    .td__bucket[data-tone="warn"]   .td__bucket-head { color: var(--status-review-fg); }
    .td__bucket-title {
      flex: 1; margin: 0;
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.8125rem;
      letter-spacing: 0.04em; text-transform: uppercase;
    }
    .td__bucket-count { font-size: 0.8125rem; }

    .td__list { list-style: none; margin: 0; padding: 0; }
    .td__row {
      display: flex; flex-wrap: wrap;
      gap: 0.25rem 0.625rem; align-items: center;
      flex: 1; min-width: 0;
      padding: var(--density-row-y) 0.875rem;
      background: transparent; border: none;
      cursor: pointer; text-align: left;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .td__row:hover { background: var(--surface-sunken); }
    /* On a phone the title takes the full width, above its chip and date. */
    .td__row-title {
      order: -1; flex: 1 1 100%; min-width: 0;
      font-size: 0.875rem; color: var(--text-primary);
      overflow-wrap: anywhere;
      display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden;
    }
    @media (min-width: 768px) {
      .td__row { flex-wrap: nowrap; }
      .td__row-title {
        order: 0; flex: 1 1 0; display: block;
        white-space: nowrap; text-overflow: ellipsis;
      }
    }
    .td__row-deadline { font-size: 0.75rem; color: var(--text-muted); }
    .td__row-deadline--bad { color: var(--status-blocked-fg); font-weight: 600; }
    .td__more {
      display: flex; justify-content: space-between; align-items: center;
      padding: 0.5rem 0.875rem; color: var(--text-muted);
    }
    .td__more-toggle, .td__more-link { display: inline-flex; align-items: center; }
    .td__more-link { color: var(--accent); text-decoration: none; }
    .td__more-link:hover { text-decoration: underline; }

    /* Team lens. The chip sits under the header rather than inside it so it
       lines up with the bucket cards it governs. */
    .td__lens-row { align-self: flex-start; display: flex; align-items: center; max-width: 100%; }
    .td__lens { min-width: 0; max-width: 100%; overflow-x: auto; }
    .td__switch-row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .td__bucket[data-tone="info"] .td__bucket-head { color: var(--status-in-progress-fg); }
    .td__day-free { border-bottom: none; font-style: italic; }
    .td__plan-li {
      display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center;
      gap: 0.25rem 0.625rem; padding: 0.5rem 0.875rem;
    }
    .td__plan-title {
      border: none; background: none; padding: 0; text-align: left; cursor: pointer;
      font: inherit; font-size: 0.875rem; color: var(--text-primary); min-width: 0;
      overflow-wrap: anywhere;
      display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden;
    }
    .td__plan-title:hover { color: var(--accent); }
    .td__plan-meta { grid-column: 2; display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.75rem; }
    @media (min-width: 768px) {
      .td__plan-li { grid-template-columns: 6rem minmax(0, 1fr) auto; }
      .td__plan-meta { grid-column: auto; justify-content: flex-end; }
      .td__plan-title { display: block; white-space: nowrap; text-overflow: ellipsis; }
    }
    .td__tag {
      display: inline-flex; align-items: center; gap: 0.1875rem; justify-self: start;
      padding: 0.0625rem 0.4375rem; border-radius: var(--radius-pill);
      font-size: 0.6875rem; font-weight: 600; white-space: nowrap;
      background: var(--status-in-progress-bg); color: var(--status-in-progress-fg);
    }
    .td__tag[data-kind="due"] { background: var(--status-review-bg); color: var(--status-review-fg); }
    .td__row-deadline ds-icon { vertical-align: -2px; }
    .td__next {
      display: flex; align-items: center; gap: 0.5rem; width: 100%;
      padding: 0.75rem 0.875rem; border: 1px dashed var(--border-default); border-radius: var(--radius-md);
      background: none; color: var(--text-secondary); font: inherit; font-size: 0.875rem; cursor: pointer; text-align: left;
    }
    .td__next span { flex: 1; }
    .td__next:hover { border-color: var(--accent); color: var(--accent); }
    .td__bucket-hint {
      margin: 0; padding: 0.4375rem 0.875rem;
      color: var(--text-muted);
      border-bottom: 1px solid var(--border-subtle);
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TodayComponent implements OnInit, TaskPaneHost {
  protected readonly tasks = inject(TasksStore);
  protected readonly notif = inject(NotificationsStore);
  private readonly session = inject(SessionStore);
  private readonly perms = inject(PermissionService);
  private readonly resp = inject(ResponsibilityStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly now = liveNow();
  /** The local calendar day, so what belongs to a day changes with it. */
  private readonly today = computed(() => dateKey(new Date(this.now())));
  protected readonly moodKey = computed(() => moodKeyFor(this.now()));
  private readonly taskPanel = viewChild(TaskPanelComponent);
  hasUnsaved(): boolean { return !!this.taskPanel()?.hasUnsaved(); }
  protected readonly panel = taskPanelUrlState();
  protected readonly openTaskId = this.panel.openTaskId;
  /** Names for the columns a wide list has room for. */
  protected readonly cells = taskColumns();
  protected isCurrent(id: string, docked: boolean): boolean { return docked && id === this.openTaskId(); }

  // ── Lens ────────────────────────────────────────────────────────────

  /** Whoever heads a unit or leads a subdivision has a team to route; nobody
   *  else does. */
  protected readonly canSeeTeam = computed(() =>
    this.session.isSystemAdmin() || this.session.leadsPeople());

  /** The lens, read from `?lens=`. The URL is the authority so the state
   *  survives a reload, a back button and a shared link — and so the old
   *  /triage address can redirect straight onto the team lens. */
  private readonly lensParam = toSignal(
    this.route.queryParamMap.pipe(map((q) => q.get('lens'))),
    { initialValue: this.route.snapshot.queryParamMap.get('lens') },
  );
  protected readonly lens = computed<TodayLens>(() =>
    lensFromParam(this.lensParam(), this.canSeeTeam()));

  protected readonly lensOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang(); // re-translate on language switch
    const pending = this.teamBuckets().reduce((n, b) => n + b.tasks.length, 0);
    return [
      { value: 'mine', label: this.translate.instant('today.lens.mine'), icon: 'person' },
      {
        value: 'team',
        // The count is the whole reason a chief would look: without it the
        // chip is a question they have to remember to ask.
        label: pending > 0
          ? `${this.translate.instant('today.lens.team')} (${pending})`
          : this.translate.instant('today.lens.team'),
        icon: 'groups',
      },
    ];
  });

  protected setLens(lens: TodayLens): void {
    // merge, not replace: `?open=` may be holding a task panel open, and
    // switching lens should not close it.
    this.router.navigate([], {
      relativeTo: this.route,
      queryParams: lensQueryParams(lens),
      queryParamsHandling: 'merge',
    });
  }

  /** Zone macro names — the macros where the caller is the configured owner.
   *  TRANSITIONAL, like everywhere else the legacy macro axis survives: the
   *  org tree answers first and this only covers what it cannot. */
  private readonly zoneMacros = computed<ReadonlySet<string>>(() => {
    const map = this.resp.data();
    const myCodes = new Set(this.session.scope());
    const out = new Set<string>();
    if (!map || myCodes.size === 0) return out;
    for (const [name, macro] of Object.entries(map.macros)) {
      if (macro?.owner && myCodes.has(macro.owner)) out.add(name);
    }
    return out;
  });

  /** What this screen reads: the caller's open work and, for whoever routes a
   *  team, every open task in reach — from the server once the shared window
   *  is capped (queryTasks), so neither lens is cut to the newest tasks. */
  private readonly list = this.openTasks();

  private openTasks(): Signal<TaskSummary[]> {
    const me = (this.session.user()?.email ?? '').toLowerCase();
    const team = this.canSeeTeam();
    const params: Record<string, string>[] = [{ lens: 'mine', open: '1' }];
    if (team) params.push({ open: '1' });
    return queryTasks(params, (t) => !isClosedStatus(t.status) && (team || taskIsMine(t, me)));
  }

  /** Nobody's column stands empty: the project shows once a task has one. */
  protected readonly anyProject = computed(() => this.list().some((t) => !!t.linkedProjectId));

  protected readonly teamBuckets = computed<TriageBucket[]>(() => {
    // Computed even on the personal lens, because the chip's count is what
    // tells a chief there is anything to look at. Cheap: a filter over the
    // task list already in the store.
    if (!this.canSeeTeam()) return [];
    return buildTriageBuckets(
      this.list(),
      this.zoneMacros(),
      this.session.isSystemAdmin(),
      this.now(),
      // The work the caller manages: units they head, and those they lead.
      new Set([...this.session.scope(), ...this.session.lead()]),
    );
  });

  // ── Day switch: today / tomorrow / week (`?day=`) ───────────────────
  private readonly dayParam = toSignal(
    this.route.queryParamMap.pipe(map((q) => q.get('day'))),
    { initialValue: this.route.snapshot.queryParamMap.get('day') },
  );
  protected readonly day = computed<PlanDay>(() => dayFromParam(this.dayParam()));
  private readonly me = computed(() => this.session.user()?.email ?? '');
  protected readonly planCount = planCount;
  protected readonly todayPlan = computed(() => planFor(this.list(), this.me(), new Date(this.now())));
  protected readonly tomorrowPlan = computed(() => {
    const d = new Date(this.now()); d.setDate(d.getDate() + 1);
    return planFor(this.list(), this.me(), d);
  });
  protected readonly weekPlan = computed(() => planWeek(this.list(), this.me(), new Date(this.now())));
  protected readonly weekCount = computed(() => planCount(this.weekPlan()));
  /** Only what the caller may date: the card asks for a start date, and a task
   *  they can't edit has no control to give it one. */
  protected readonly noStart = computed(() =>
    noStartThisWeek(this.list(), this.me(), new Date(this.now())).filter((t) => this.perms.canEditTask(t)));
  /** Starting today, and not already in an attention bucket below. */
  protected readonly startToday = computed(() => {
    const claimed = new Set<string>();
    for (const b of this.buckets()) for (const t of b.tasks) claimed.add(t.id);
    return this.todayPlan().start.filter((t) => !claimed.has(t.id));
  });
  protected readonly dayOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    const n = (k: string, c: number) => c > 0 ? `${this.translate.instant(k)} (${c})` : this.translate.instant(k);
    return [
      { value: 'today', label: this.translate.instant('today.day.today'), icon: 'today' },
      { value: 'tomorrow', label: n('today.day.tomorrow', planCount(this.tomorrowPlan())), icon: 'event_upcoming' },
      { value: 'week', label: n('today.day.week', this.weekCount()), icon: 'date_range' },
    ];
  });
  protected setDay(day: PlanDay): void {
    this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { day: day === 'today' ? null : day },
      queryParamsHandling: 'merge',
    });
  }

  // ── "…and N more": open per bucket, closed again on a lens or day switch ──
  protected readonly moreLimit = MORE_LIMIT;
  protected readonly visibleRows = visibleRows;
  protected readonly openBlocks = blockExpansion(() => `${this.lens()}|${this.day()}`);
  protected toggleBlock(kind: string): void {
    this.openBlocks.update((open) => toggleBlock(open, kind));
  }

  protected readonly buckets = computed<TodayBucket[]>(() =>
    buildTodayBuckets(this.list(), this.session.user()?.email ?? '', this.now()));


  // ── Daily focus (Sunsama ritual, scoped to one device + one day) ────
  //
  // Up to 5 task ids the user picked as "today's work", stored in
  // localStorage keyed by calendar date — tomorrow starts with a clean
  // slate. Pure UI state: the tasks themselves live on the server.

  private static readonly FOCUS_KEY = 'today.focus';
  private static readonly FOCUS_MAX = 5;

  protected readonly focusIds = linkedSignal<string[]>(() => loadFocusIds(this.today()));

  protected readonly focusTasks = computed<TaskSummary[]>(() => {
    const byId = new Map(this.list().map((t) => [t.id, t]));
    return this.focusIds()
      .map((id) => byId.get(id))
      .filter((t): t is TaskSummary => !!t && t.status !== 'closed' && t.status !== 'archived');
  });

  /** The rows on screen, in order and each task once: what previous / next
   *  in the docked panel walk. */
  protected readonly visibleIds = computed<string[]>(() => {
    const open = this.openBlocks();
    const shown = (bs: { kind: string; tasks: TaskSummary[] }[], limit: number) =>
      bs.flatMap((b) => visibleRows(b.tasks, limit, open.has(b.kind)));
    const rows = (): TaskSummary[] => {
      if (this.lens() === 'team') return shown(this.teamBuckets(), MORE_LIMIT.team);
      if (this.day() === 'tomorrow') {
        return [...this.tomorrowPlan().start, ...this.tomorrowPlan().due, ...this.noStart()];
      }
      if (this.day() === 'week') {
        return [...this.noStart(), ...this.weekPlan().flatMap((d) => [...d.start, ...d.due])];
      }
      return [...this.focusTasks(), ...this.startToday(), ...shown(this.buckets(), MORE_LIMIT.mine)];
    };
    return [...new Set(rows().map((t) => t.id))];
  });

  protected isFocused(id: string): boolean { return this.focusIds().includes(id); }

  /** The review has waited past max(deadline, handed in + a working day). */
  protected isReviewLate(t: TaskSummary): boolean { return reviewOverdue(t); }
  protected readonly focusMax = TodayComponent.FOCUS_MAX;
  protected focusFull(): boolean { return this.focusIds().length >= TodayComponent.FOCUS_MAX; }

  protected toggleFocus(id: string): void {
    this.focusIds.update((cur) => {
      if (cur.includes(id)) return cur.filter((x) => x !== id);
      if (cur.length >= TodayComponent.FOCUS_MAX) return cur;
      return [...cur, id];
    });
    try {
      localStorage.setItem(TodayComponent.FOCUS_KEY,
        JSON.stringify({ date: this.today(), ids: this.focusIds() }));
    } catch { /* private mode — focus just won't survive reload */ }
  }

  /** Takes a task off the focus card. Its button goes with it, so the keyboard
   *  moves to the next one there, else to the task's own row, else to the title. */
  protected removeFocus(id: string, index: number): void {
    this.toggleFocus(id);
    afterNextRender(() => {
      const root = this.host.nativeElement;
      const left = root.querySelectorAll<HTMLElement>('.td__bucket--focus .td__focus-btn');
      const target = left[Math.min(index, left.length - 1)]
        ?? root.querySelector<HTMLElement>(`.td__focus-btn[data-task="${CSS.escape(id)}"]`)
        ?? root.querySelector<HTMLElement>('.ds-page__title');
      target?.focus({ preventScroll: true });
    }, { injector: this.injector });
  }

  /** The store records the failure; `loadFailed()` is what the template reads.
   *  Retry is disabled while it waits, which drops the keyboard to the page: a
   *  pressed retry that failed hands it back. */
  retryLoad(pressed = true): void {
    this.tasks.load().subscribe({ error: () => { if (pressed) this.refocusRetry(); } });
  }

  private refocusRetry(): void {
    const root = this.host.nativeElement;
    afterNextRender(() => {
      if (root.ownerDocument.activeElement === root.ownerDocument.body) {
        root.querySelector<HTMLElement>('.td__failed button')?.focus({ preventScroll: true });
      }
    }, { injector: this.injector });
  }

  ngOnInit(): void {
    if (this.tasks.tasks().length === 0) {
      this.retryLoad(false);
    }
    // Only a chief can act on the team lens, so only a chief pays for the
    // map it needs. On failure the zone stays empty and the org tree carries
    // the lens on its own.
    if (this.canSeeTeam()) {
      this.resp.load().subscribe({ error: () => {/* zone stays empty */} });
    }
  }
}

function dateKey(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Yesterday's plan doesn't carry over — the ritual is picking anew. */
function loadFocusIds(today: string): string[] {
  try {
    const raw = localStorage.getItem('today.focus');
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (parsed?.date !== today || !Array.isArray(parsed.ids)) return [];
    return parsed.ids.filter((x: unknown): x is string => typeof x === 'string').slice(0, 5);
  } catch {
    return [];
  }
}
